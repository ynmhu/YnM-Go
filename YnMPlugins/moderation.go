// ╔══════════════════════════════════════════════════════════
// ║                      YnM-Go IRC Bot
// ║        Modern, többhálózatos IRC-bot Go nyelven
// ╠══════════════════════════════════════════════════════════
// ║  Szerzői jog © 2025–2026 Márkus (markus@ynm.hu)
// ║
// ║  🌐 https://ynm.hu        – YnM főoldal
// ║  🤖 https://ynm-go.ynm.hu – Bot oldala és dokumentáció
// ║  🐳 https://bot.ynm.hu    – Docker verzió panelje
// ║  🧪 https://demo.ynm.hu   – Online demo
// ║  📊 https://uptime.ynm.hu – Bot uptime rangsor
// ║  💬 https://forum.ynm.hu  – Hivatalos fórum
// ║  🗂️ https://git.ynm.hu/markus/YnM-Go – Forráskód
// ║
// ║  Az YnM-Go rendszert Márkus építette és irányítja,
// ║  AI-asszisztens segítségével. Ember áll a rendszer mögött.
// ║
// ║  Minden jog fenntartva. A kód Márkus tulajdona;
// ║  terjesztése vagy módosítása csak a szerző írásos
// ║  engedélyével engedélyezett.
// ╚══════════════════════════════════════════════════════════

package ynm

// Moderation plugin (Márkus, 2026-12-30): !ban/!unban/!kick/!kickban,
// ban list + search, timed/sticky bans, gag (+q), exempt (+e), invite
// exception (+I) and per-channel protections (flood, repeat, join/part
// flood, nick flood, badword, antipub, caps, clone scan, bad
// nick/ident/host) with a warn -> kick -> ban ladder. Own
// implementation; only the ideas come from classic Eggdrop/Sopel
// moderation, no GPL code was copied.
//
// Safety defaults: protections are OFF per channel until enabled on
// the panel; users with access (VIP+) and exempt-listed masks are
// never punished and cannot be banned; too-wide masks are rejected.

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	owner "git.ynm.hu/markus/YnM-Go/YnMAdmin"
	"git.ynm.hu/markus/YnM-Go/YnMDb"
	"git.ynm.hu/markus/YnM-Go/YnMIrC"
	"git.ynm.hu/markus/YnM-Go/YnMModule"
)

type ModerationPlugin struct {
	bot   *YnMIrC.Client
	admin *owner.YnmAdminPlugin
	db    *YnMDb.AdminDB

	mu         sync.Mutex
	msgTimes   map[string][]time.Time // chan|host -> message times
	lastText   map[string]string      // chan|host -> last normalized text
	repeatN    map[string]int
	joinTimes  map[string][]time.Time // chan -> join times (all users)
	cycleTimes map[string][]time.Time // chan|host -> join/part cycles
	nickTimes  map[string][]time.Time // host -> nick change times
	warnCool   map[string]time.Time   // chan|host -> last punishment (anti-spam)
	stickyCool map[string]time.Time   // chan|mask -> last sticky re-apply

	stopOnce sync.Once
	stop     chan struct{}
}

func NewModerationPlugin(bot *YnMIrC.Client, admin *owner.YnmAdminPlugin) *ModerationPlugin {
	p := &ModerationPlugin{
		bot: bot, admin: admin,
		msgTimes:   map[string][]time.Time{},
		lastText:   map[string]string{},
		repeatN:    map[string]int{},
		joinTimes:  map[string][]time.Time{},
		cycleTimes: map[string][]time.Time{},
		nickTimes:  map[string][]time.Time{},
		warnCool:   map[string]time.Time{},
		stickyCool: map[string]time.Time{},
		stop:       make(chan struct{}),
	}
	if admin != nil {
		p.db = admin.Db
	}
	return p
}

// Start begins the expiry ticker (auto-unban / auto-ungag).
func (p *ModerationPlugin) Start() {
	if p.db != nil {
		_ = p.db.EnsureModerationSchema()
	}
	go p.expiryLoop()
}

func (p *ModerationPlugin) Stop() {
	p.stopOnce.Do(func() { close(p.stop) })
}

func (p *ModerationPlugin) OnTick() []YnMIrC.Message { return nil }

func (p *ModerationPlugin) expiryLoop() {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	// First pass shortly after start so bans that expired while the
	// bot was down are lifted too.
	timer := time.NewTimer(20 * time.Second)
	defer timer.Stop()
	for {
		select {
		case <-p.stop:
			return
		case <-timer.C:
			p.expireOnce()
		case <-ticker.C:
			p.expireOnce()
		}
	}
}

func (p *ModerationPlugin) expireOnce() {
	if p.db == nil || p.bot == nil {
		return
	}
	if bans, err := p.db.ExpiredBans(); err == nil {
		for _, b := range bans {
			p.bot.SendRaw(fmt.Sprintf("MODE %s -b %s", b.Channel, b.Mask))
			_ = p.db.DeactivateBan(b.Channel, b.Mask)
			_ = p.db.AddBotLog("YnM-Go", "ban-expire", "", b.Mask, b.Channel, "!ban")
		}
	}
	if entries, err := p.db.ExpiredModListEntries(); err == nil {
		for _, e := range entries {
			if e.ListType == "gag" {
				p.bot.SendRaw(fmt.Sprintf("MODE %s -q %s", e.Channel, e.Mask))
			}
			_ = p.db.RemoveModListEntry(e.Channel, e.ListType, e.Mask)
		}
	}
}

// ---------- helpers ----------

func modIsChannel(s string) bool {
	return strings.HasPrefix(s, "#") || strings.HasPrefix(s, "&")
}

// modLevel resolves the sender level (dispatch value when present).
func (p *ModerationPlugin) modLevel(msg YnMIrC.Message, channel string) int {
	if msg.HasEffectiveLevel {
		return msg.EffectiveLevel
	}
	for lvl := 4; lvl >= 1; lvl-- {
		if hasLevel(p.admin, msg, lvl) {
			return lvl
		}
	}
	return 0
}

// hostLevel is the access level of an arbitrary nick/hostmask.
func (p *ModerationPlugin) hostLevel(nick, hostmask, channel string) int {
	if p.admin == nil || p.db == nil {
		return 0
	}
	for lvl := 4; lvl >= 1; lvl-- {
		if YnMModule.HasMinAdminLevelWithDB(p.db, nick, hostmask, channel, lvl) {
			return lvl
		}
	}
	return 0
}

// maskMatch is IRC glob matching (* and ?) case-insensitive.
func maskMatch(mask, hostmask string) bool {
	m := strings.ToLower(mask)
	h := strings.ToLower(hostmask)
	// Iterative wildcard match.
	mi, hi, star, mark := 0, 0, -1, 0
	for hi < len(h) {
		if mi < len(m) && (m[mi] == '?' || m[mi] == h[hi]) {
			mi++
			hi++
		} else if mi < len(m) && m[mi] == '*' {
			star = mi
			mark = hi
			mi++
		} else if star != -1 {
			mi = star + 1
			mark++
			hi = mark
		} else {
			return false
		}
	}
	for mi < len(m) && m[mi] == '*' {
		mi++
	}
	return mi == len(m)
}

// parseDurationToken parses 30m/12h/7d/2w/0 (0 = permanent).
func parseDurationToken(tok string) (time.Duration, bool) {
	tok = strings.ToLower(strings.TrimSpace(tok))
	if tok == "0" || tok == "perm" || tok == "permanent" {
		return 0, true
	}
	if len(tok) < 2 {
		return 0, false
	}
	n, err := strconv.Atoi(tok[:len(tok)-1])
	if err != nil || n <= 0 {
		return 0, false
	}
	switch tok[len(tok)-1] {
	case 'm':
		return time.Duration(n) * time.Minute, true
	case 'h':
		return time.Duration(n) * time.Hour, true
	case 'd':
		return time.Duration(n) * 24 * time.Hour, true
	case 'w':
		return time.Duration(n) * 7 * 24 * time.Hour, true
	}
	return 0, false
}

func formatDuration(d time.Duration) string {
	if d <= 0 {
		return "∞"
	}
	if d%(7*24*time.Hour) == 0 {
		return fmt.Sprintf("%dw", int(d/(7*24*time.Hour)))
	}
	if d%(24*time.Hour) == 0 {
		return fmt.Sprintf("%dd", int(d/(24*time.Hour)))
	}
	if d%time.Hour == 0 {
		return fmt.Sprintf("%dh", int(d/time.Hour))
	}
	return fmt.Sprintf("%dm", int(d/time.Minute))
}

// splitHostmask splits nick!ident@host (parts may be empty).
func splitHostmask(hm string) (nick, ident, host string) {
	rest := hm
	if i := strings.Index(rest, "!"); i >= 0 {
		nick = rest[:i]
		rest = rest[i+1:]
	}
	if i := strings.LastIndex(rest, "@"); i >= 0 {
		ident = rest[:i]
		host = rest[i+1:]
	} else if nick == "" {
		host = rest
	} else {
		ident = rest
	}
	return nick, ident, host
}

// buildMask builds a ban mask of the requested type from a hostmask.
// Types: host (default) *!*@host, ident *!ident@host,
// full nick!ident@host, nick nick!*@*, identonly *!ident@*.
func buildMask(hostmask, maskType string) string {
	nick, ident, host := splitHostmask(hostmask)
	if nick == "" {
		nick = "*"
	}
	if ident == "" {
		ident = "*"
	}
	if host == "" {
		host = "*"
	}
	switch maskType {
	case "ident":
		return "*!" + ident + "@" + host
	case "full":
		return nick + "!" + ident + "@" + host
	case "nick":
		return nick + "!*@*"
	case "identonly":
		return "*!" + ident + "@*"
	default: // host
		return "*!*@" + host
	}
}

var maskTypes = map[string]bool{
	"host": true, "ident": true, "full": true, "nick": true, "identonly": true,
}

// tooWideMask rejects masks that would catch (almost) everyone.
func tooWideMask(mask string) bool {
	nick, ident, host := splitHostmask(mask)
	if nick == "" {
		nick = "*"
	}
	if ident == "" {
		ident = "*"
	}
	if host == "" {
		host = "*"
	}
	if nick == "*" && ident == "*" && (host == "*" || host == "*.*") {
		return true
	}
	// *!*@*.tld style: single-label wildcard host is too wide.
	if strings.HasPrefix(host, "*.") && !strings.Contains(host[2:], ".") {
		return true
	}
	if host == "*" && nick == "*" {
		return true
	}
	return false
}

func looksLikeMask(s string) bool {
	return strings.Contains(s, "!") || strings.Contains(s, "@") || strings.Contains(s, "*")
}

// isExempt checks the exempt list for a hostmask.
func (p *ModerationPlugin) isExempt(channel, hostmask string) bool {
	if p.db == nil {
		return false
	}
	entries, err := p.db.ListModListEntries(channel, "exempt")
	if err != nil {
		return false
	}
	for _, e := range entries {
		if maskMatch(e.Mask, hostmask) {
			return true
		}
	}
	return false
}

// protectedTarget: access users and exempt masks are never punished.
func (p *ModerationPlugin) protectedTarget(channel, nick, hostmask string) bool {
	if p.bot != nil && strings.EqualFold(nick, p.bot.GetNick()) {
		return true
	}
	if YnMIrC.IsPuppetSender(hostmask) {
		return true
	}
	if p.isExempt(channel, hostmask) {
		return true
	}
	return p.hostLevel(nick, hostmask, channel) >= 1
}

func (p *ModerationPlugin) audit(msg YnMIrC.Message, action, channel, details, cmd string) {
	if p.db == nil {
		return
	}
	nick := ynmMsgNick(msg)
	host := msg.Hostmask
	if host == "" {
		host = msg.Sender
	}
	_ = p.db.AddBotLog(nick, action, host, details, channel, cmd)
}

// channelActive: per-channel plugin activation for protections.
// Unknown channel = inactive (same rule as command dispatch).
func (p *ModerationPlugin) channelActive(channel string) bool {
	if p.db == nil {
		return false
	}
	active, ok, err := p.db.ChannelPluginActive("enable_moderation", channel)
	if err != nil {
		return false
	}
	return ok && active
}

// ---------- commands ----------

var moderationCommands = map[string]bool{
	"ban": true, "unban": true, "kick": true, "kickban": true,
	"banlist": true, "bansearch": true, "sb": true,
	"gag": true, "ungag": true, "warn": true,
	"exempt": true, "unexempt": true, "invexempt": true, "uninvexempt": true,
}

type modArgs struct {
	channel  string
	target   string
	duration time.Duration
	hasDur   bool
	maskType string
	sticky   bool
	reason   string
}

// parseModArgs parses: [#channel] <target> [duration] [type] [sticky] [reason...]
func parseModArgs(args, msgChannel string) modArgs {
	out := modArgs{channel: msgChannel, maskType: "host"}
	fields := strings.Fields(args)
	i := 0
	if i < len(fields) && modIsChannel(fields[i]) {
		out.channel = fields[i]
		i++
	}
	if i < len(fields) {
		out.target = fields[i]
		i++
	}
	var reasonParts []string
	for ; i < len(fields); i++ {
		tok := fields[i]
		low := strings.ToLower(tok)
		if len(reasonParts) == 0 {
			if d, ok := parseDurationToken(tok); ok && !out.hasDur {
				out.duration = d
				out.hasDur = true
				continue
			}
			if maskTypes[low] {
				out.maskType = low
				continue
			}
			if low == "sticky" {
				out.sticky = true
				continue
			}
		}
		reasonParts = append(reasonParts, tok)
	}
	out.reason = strings.Join(reasonParts, " ")
	return out
}

// resolveTarget turns a nick or mask into (mask, nick, hostmask).
// hostmask is empty when the target is a raw mask not in the channel.
func (p *ModerationPlugin) resolveTarget(channel, target, maskType string) (mask, nick, hostmask string) {
	if looksLikeMask(target) {
		mask = target
		if !strings.Contains(mask, "!") {
			// bare host or *@host form
			if strings.HasPrefix(mask, "*@") {
				mask = "*!" + mask
			} else if strings.Contains(mask, "@") {
				mask = "*!" + mask
			} else {
				mask = "*!*@" + mask
			}
		}
		n, _, _ := splitHostmask(mask)
		if n != "*" {
			nick = n
		}
		return mask, nick, ""
	}
	nick = target
	if p.bot != nil {
		hm := p.bot.GetChannelUserHostmask(channel, target)
		if hm != "" && hm != target+"!*@*" {
			hostmask = hm
			return buildMask(hm, maskType), nick, hm
		}
	}
	// Not in the channel / unknown host: nick mask.
	return target + "!*@*", nick, ""
}

// maskCatchesProtected checks channel members against a mask:
// rejects when it would catch an access/exempt user or too many.
func (p *ModerationPlugin) maskCatchesProtected(channel, mask string) (bool, string) {
	if p.bot == nil {
		return false, ""
	}
	users := p.bot.GetChannelUsers(channel)
	matched := 0
	for _, u := range users {
		if strings.EqualFold(u, p.bot.GetNick()) {
			continue
		}
		hm := p.bot.GetChannelUserHostmask(channel, u)
		if hm == "" || hm == u+"!*@*" {
			hm = u + "!*@*"
		}
		if !maskMatch(mask, hm) {
			continue
		}
		matched++
		if p.protectedTarget(channel, u, hm) {
			return true, u
		}
	}
	if len(users) >= 6 && matched > len(users)/2 {
		return true, ""
	}
	return false, ""
}

func (p *ModerationPlugin) HandleMessage(msg YnMIrC.Message) string {
	if msg.Replay {
		return ""
	}
	switch msg.Command {
	case "JOIN":
		p.onJoin(msg)
		return ""
	case "PART", "QUIT":
		p.onPartQuit(msg)
		return ""
	case "NICK":
		p.onNickChange(msg)
		return ""
	case "MODE":
		p.onMode(msg)
		return ""
	}
	if msg.Source == "whatsapp" {
		// Ban/kick act on IRC; WhatsApp senders have no IRC hostmask
		// to ban safely. Commands still answer with an explanation.
	}
	prefix := ynmCmdPrefix(p.admin, msg)
	cmd, args, ok := parseBotCommand(msg.Text, prefix)
	if ok && moderationCommands[cmd] {
		return p.handleCommand(msg, cmd, args)
	}
	// Protections run on plain channel chat (commands excluded so a
	// mod typing commands never trips flood/repeat).
	if modIsChannel(msg.Channel) && msg.Command == "PRIVMSG" {
		p.checkProtections(msg)
	}
	return ""
}

func (p *ModerationPlugin) handleCommand(msg YnMIrC.Message, cmd, args string) string {
	nick := ynmMsgNick(msg)
	parsed := parseModArgs(args, msg.Channel)
	channel := parsed.channel
	if !modIsChannel(channel) {
		return ynmPick(nick,
			"Használat: !"+cmd+" [#csatorna] <nick|mask> [idő: 30m/12h/7d/0] [host|ident|full|nick] [sticky] [indok] — privátban csatornát is adj meg.",
			"Utilizare: !"+cmd+" [#canal] <nick|mască> [durată: 30m/12h/7d/0] [host|ident|full|nick] [sticky] [motiv] — în privat dă și canalul.",
			"Usage: !"+cmd+" [#channel] <nick|mask> [duration: 30m/12h/7d/0] [host|ident|full|nick] [sticky] [reason] — in private, give the channel too.",
			"Использование: !"+cmd+" [#канал] <ник|маска> [срок: 30m/12h/7d/0] [host|ident|full|nick] [sticky] [причина] — в привате укажи и канал.",
			"Verwendung: !"+cmd+" [#Kanal] <nick|mask> [Dauer: 30m/12h/7d/0] [host|ident|full|nick] [sticky] [Grund] — privat auch den Kanal angeben.")
	}
	if p.modLevel(msg, channel) < 2 {
		return ynmPick(nick,
			"Ehhez moderátor jog kell a(z) "+channel+" csatornán.",
			"Ai nevoie de drept de moderator pe "+channel+".",
			"You need moderator access on "+channel+".",
			"Нужны права модератора на "+channel+".", "Du brauchst Moderator-Zugriff auf "+channel+".")
	}
	switch cmd {
	case "ban", "kickban":
		return p.cmdBan(msg, parsed, cmd == "kickban")
	case "unban":
		return p.cmdUnban(msg, parsed)
	case "kick":
		return p.cmdKick(msg, parsed)
	case "banlist", "bansearch", "sb":
		return p.cmdBanlist(msg, parsed, args)
	case "gag":
		return p.cmdListAdd(msg, parsed, "gag", "+q")
	case "ungag":
		return p.cmdListRemove(msg, parsed, "gag", "-q")
	case "exempt":
		return p.cmdListAdd(msg, parsed, "exempt", "+e")
	case "unexempt":
		return p.cmdListRemove(msg, parsed, "exempt", "-e")
	case "invexempt":
		return p.cmdListAdd(msg, parsed, "invite", "+I")
	case "uninvexempt":
		return p.cmdListRemove(msg, parsed, "invite", "-I")
	case "warn":
		return p.cmdWarn(msg, parsed)
	}
	return ""
}

func (p *ModerationPlugin) cmdBan(msg YnMIrC.Message, a modArgs, kickToo bool) string {
	nick := ynmMsgNick(msg)
	if a.target == "" {
		return ynmPick(nick, "Kit bannoljak? !ban <nick|mask> [idő] [indok]",
			"Pe cine să banez? !ban <nick|mască> [durată] [motiv]",
			"Ban whom? !ban <nick|mask> [duration] [reason]",
			"Кого забанить? !ban <ник|маска> [срок] [причина]", "Wen bannen? !ban <nick|mask> [duration] [reason]")
	}
	mask, targetNick, hostmask := p.resolveTarget(a.channel, a.target, a.maskType)
	if tooWideMask(mask) {
		return ynmPick(nick, "Túl széles mask, elutasítva: "+mask,
			"Mască prea largă, respinsă: "+mask,
			"Mask too wide, rejected: "+mask,
			"Слишком широкая маска, отклонено: "+mask, "Maske zu weit, abgelehnt: "+mask)
	}
	if hostmask != "" && p.protectedTarget(a.channel, targetNick, hostmask) {
		return ynmPick(nick, targetNick+" hozzáféréssel rendelkezik vagy exempt, nem bannolható.",
			targetNick+" are acces sau este exempt, nu poate fi banat.",
			targetNick+" has access or is exempt and cannot be banned.",
			targetNick+" имеет доступ или exempt, бан невозможен.", targetNick+" hat Zugriff oder ist ausgenommen und kann nicht gebannt werden.")
	}
	if bad, who := p.maskCatchesProtected(a.channel, mask); bad {
		if who != "" {
			return ynmPick(nick, "A mask hozzáféréses usert is fogna ("+who+"), elutasítva.",
				"Masca ar prinde și un utilizator cu acces ("+who+"), respinsă.",
				"The mask would also catch an access user ("+who+"), rejected.",
				"Маска заденет пользователя с доступом ("+who+"), отклонено.", "Die Maske würde auch einen Benutzer mit Zugriff treffen ("+who+"), abgelehnt.")
		}
		return ynmPick(nick, "A mask a csatorna nagy részét fogná, elutasítva.",
			"Masca ar prinde mare parte din canal, respinsă.",
			"The mask would catch most of the channel, rejected.",
			"Маска заденет большую часть канала, отклонено.", "Die Maske würde den größten Teil des Kanals treffen, abgelehnt.")
	}
	reason := a.reason
	if reason == "" {
		reason = "ban"
	}
	var expires *time.Time
	dur := a.duration
	if !a.hasDur {
		dur = 0 // no duration given = permanent, like classic !ban
	}
	if dur > 0 {
		t := time.Now().Add(dur)
		expires = &t
	}
	id, err := p.db.AddModBan(a.channel, mask, nick, reason, expires, a.sticky, "ban")
	if err != nil {
		return ynmPick(nick, "DB hiba ban mentésekor.", "Eroare DB la salvarea banului.",
			"DB error saving the ban.", "Ошибка БД при сохранении бана.", "DB-Fehler beim Speichern des Bans.")
	}
	p.bot.SendRaw(fmt.Sprintf("MODE %s +b %s", a.channel, mask))
	if kickToo && targetNick != "" {
		p.bot.SendRaw(fmt.Sprintf("KICK %s %s :%s", a.channel, targetNick, reason))
	}
	p.audit(msg, "ban", a.channel, fmt.Sprintf("#%d %s %s sticky=%v %s", id, mask, formatDuration(dur), a.sticky, reason), "!ban")
	stickyTxt := ""
	if a.sticky {
		stickyTxt = " sticky"
	}
	return ynmPick(nick,
		fmt.Sprintf("🚫 Ban #%d: %s a(z) %s csatornán (%s%s) — %s", id, mask, a.channel, formatDuration(dur), stickyTxt, reason),
		fmt.Sprintf("🚫 Ban #%d: %s pe %s (%s%s) — %s", id, mask, a.channel, formatDuration(dur), stickyTxt, reason),
		fmt.Sprintf("🚫 Ban #%d: %s on %s (%s%s) — %s", id, mask, a.channel, formatDuration(dur), stickyTxt, reason),
		fmt.Sprintf("🚫 Бан #%d: %s на %s (%s%s) — %s", id, mask, a.channel, formatDuration(dur), stickyTxt, reason), fmt.Sprintf("🚫 Ban #%d: %s auf %s (%s%s) — %s", id, mask, a.channel, formatDuration(dur), stickyTxt, reason))
}

func (p *ModerationPlugin) cmdUnban(msg YnMIrC.Message, a modArgs) string {
	nick := ynmMsgNick(msg)
	if a.target == "" {
		return ynmPick(nick, "Melyik bant vegyem le? !unban <mask|#id|nick>",
			"Ce ban să scot? !unban <mască|#id|nick>",
			"Remove which ban? !unban <mask|#id|nick>",
			"Какой бан снять? !unban <маска|#id|ник>", "Welchen Ban entfernen? !unban <mask|#id|nick>")
	}
	// !unban 42 or !unban #42 by ID
	idStr := strings.TrimPrefix(a.target, "#")
	if id, err := strconv.Atoi(idStr); err == nil && id > 0 {
		ban, err := p.db.GetModBanByID(id)
		if err != nil || ban == nil {
			return ynmPick(nick, "Nincs ilyen ban ID.", "Nu există acest ID de ban.",
				"No such ban ID.", "Такого ID бана нет.", "Keine solche Ban-ID.")
		}
		p.bot.SendRaw(fmt.Sprintf("MODE %s -b %s", ban.Channel, ban.Mask))
		_ = p.db.DeactivateBan(ban.Channel, ban.Mask)
		p.audit(msg, "unban", ban.Channel, fmt.Sprintf("#%d %s", ban.ID, ban.Mask), "!unban")
		return ynmPick(nick, fmt.Sprintf("✅ Ban #%d levéve: %s (%s)", ban.ID, ban.Mask, ban.Channel),
			fmt.Sprintf("✅ Ban #%d scos: %s (%s)", ban.ID, ban.Mask, ban.Channel),
			fmt.Sprintf("✅ Ban #%d removed: %s (%s)", ban.ID, ban.Mask, ban.Channel),
			fmt.Sprintf("✅ Бан #%d снят: %s (%s)", ban.ID, ban.Mask, ban.Channel), fmt.Sprintf("✅ Ban #%d entfernt: %s (%s)", ban.ID, ban.Mask, ban.Channel))
	}
	mask, _, _ := p.resolveTarget(a.channel, a.target, a.maskType)
	p.bot.SendRaw(fmt.Sprintf("MODE %s -b %s", a.channel, mask))
	_ = p.db.DeactivateBan(a.channel, mask)
	p.audit(msg, "unban", a.channel, mask, "!unban")
	return ynmPick(nick, "✅ Unban: "+mask+" ("+a.channel+")",
		"✅ Unban: "+mask+" ("+a.channel+")",
		"✅ Unban: "+mask+" ("+a.channel+")",
		"✅ Разбан: "+mask+" ("+a.channel+")", "✅ Unban: "+mask+" ("+a.channel+")")
}

func (p *ModerationPlugin) cmdKick(msg YnMIrC.Message, a modArgs) string {
	nick := ynmMsgNick(msg)
	if a.target == "" || looksLikeMask(a.target) {
		return ynmPick(nick, "Kit rúgjak ki? !kick <nick> [indok]",
			"Pe cine să dau afară? !kick <nick> [motiv]",
			"Kick whom? !kick <nick> [reason]",
			"Кого кикнуть? !kick <ник> [причина]", "Wen kicken? !kick <nick> [reason]")
	}
	hm := p.bot.GetChannelUserHostmask(a.channel, a.target)
	if hm != "" && hm != a.target+"!*@*" && p.protectedTarget(a.channel, a.target, hm) {
		return ynmPick(nick, a.target+" hozzáféréssel rendelkezik vagy exempt, nem rúgható ki.",
			a.target+" are acces sau este exempt, nu poate fi dat afară.",
			a.target+" has access or is exempt and cannot be kicked.",
			a.target+" имеет доступ или exempt, кик невозможен.", a.target+" hat Zugriff oder ist ausgenommen und kann nicht gekickt werden.")
	}
	reason := a.reason
	if reason == "" {
		reason = "kick"
	}
	p.bot.SendRaw(fmt.Sprintf("KICK %s %s :%s", a.channel, a.target, reason))
	p.audit(msg, "kick", a.channel, a.target+" "+reason, "!kick")
	return ynmPick(nick, "👢 Kick: "+a.target+" ("+a.channel+") — "+reason,
		"👢 Kick: "+a.target+" ("+a.channel+") — "+reason,
		"👢 Kick: "+a.target+" ("+a.channel+") — "+reason,
		"👢 Кик: "+a.target+" ("+a.channel+") — "+reason, "👢 Kick: "+a.target+" ("+a.channel+") — "+reason)
}

func (p *ModerationPlugin) cmdBanlist(msg YnMIrC.Message, a modArgs, rawArgs string) string {
	nick := ynmMsgNick(msg)
	search := ""
	fields := strings.Fields(rawArgs)
	for _, f := range fields {
		if modIsChannel(f) {
			continue
		}
		search = f
		break
	}
	bans, err := p.db.ListModBans(a.channel, search, 15)
	if err != nil {
		return ynmPick(nick, "DB hiba banlista lekérésekor.", "Eroare DB la lista de banuri.",
			"DB error listing bans.", "Ошибка БД при списке банов.", "DB-Fehler beim Auflisten der Bans.")
	}
	if len(bans) == 0 {
		return ynmPick(nick, "Nincs aktív ban a(z) "+a.channel+" csatornán.",
			"Niciun ban activ pe "+a.channel+".",
			"No active bans on "+a.channel+".",
			"Нет активных банов на "+a.channel+".", "Keine aktiven Bans auf "+a.channel+".")
	}
	lines := []string{ynmPick(nick,
		fmt.Sprintf("🚫 Banlista %s (%d):", a.channel, len(bans)),
		fmt.Sprintf("🚫 Lista de banuri %s (%d):", a.channel, len(bans)),
		fmt.Sprintf("🚫 Ban list %s (%d):", a.channel, len(bans)),
		fmt.Sprintf("🚫 Список банов %s (%d):", a.channel, len(bans)), fmt.Sprintf("🚫 Ban-Liste %s (%d):", a.channel, len(bans)))}
	for _, b := range bans {
		exp := "∞"
		if b.ExpiresAt != nil {
			exp = b.ExpiresAt.Format("2006-01-02 15:04")
		}
		sticky := ""
		if b.Sticky {
			sticky = " sticky"
		}
		lines = append(lines, fmt.Sprintf("#%d %s — %s, %s, lejár: %s%s", b.ID, b.Mask, b.SetBy, b.Reason, exp, sticky))
	}
	return replyLines(p.bot, msg, lines)
}

func (p *ModerationPlugin) cmdListAdd(msg YnMIrC.Message, a modArgs, listType, mode string) string {
	nick := ynmMsgNick(msg)
	if a.target == "" {
		return ynmPick(nick, "Kit/mit adjak hozzá? !"+listType+" <nick|mask> [idő]",
			"Pe cine/ce să adaug? !"+listType+" <nick|mască> [durată]",
			"Add whom/what? !"+listType+" <nick|mask> [duration]",
			"Кого/что добавить? !"+listType+" <ник|маска> [срок]", "Wen/was hinzufügen? !"+listType+" <nick|mask> [duration]")
	}
	mask, targetNick, hostmask := p.resolveTarget(a.channel, a.target, a.maskType)
	if tooWideMask(mask) {
		return ynmPick(nick, "Túl széles mask, elutasítva: "+mask,
			"Mască prea largă, respinsă: "+mask,
			"Mask too wide, rejected: "+mask,
			"Слишком широкая маска, отклонено: "+mask, "Maske zu weit, abgelehnt: "+mask)
	}
	if listType == "gag" && hostmask != "" && p.protectedTarget(a.channel, targetNick, hostmask) {
		return ynmPick(nick, targetNick+" hozzáféréssel rendelkezik vagy exempt, nem némítható.",
			targetNick+" are acces sau este exempt, nu poate fi redus la tăcere.",
			targetNick+" has access or is exempt and cannot be gagged.",
			targetNick+" имеет доступ или exempt, заглушить нельзя.", targetNick+" hat Zugriff oder ist ausgenommen und kann nicht stummgeschaltet werden.")
	}
	var expires *time.Time
	if a.hasDur && a.duration > 0 {
		t := time.Now().Add(a.duration)
		expires = &t
	}
	if err := p.db.AddModListEntry(a.channel, listType, mask, nick, a.reason, expires); err != nil {
		return ynmPick(nick, "DB hiba mentéskor.", "Eroare DB la salvare.",
			"DB error saving.", "Ошибка БД при сохранении.", "DB-Fehler beim Speichern.")
	}
	p.bot.SendRaw(fmt.Sprintf("MODE %s %s %s", a.channel, mode, mask))
	p.audit(msg, listType+"-add", a.channel, mask, "!"+listType)
	return ynmPick(nick, "✅ "+listType+": "+mask+" ("+a.channel+")",
		"✅ "+listType+": "+mask+" ("+a.channel+")",
		"✅ "+listType+": "+mask+" ("+a.channel+")",
		"✅ "+listType+": "+mask+" ("+a.channel+")", "✅ "+listType+": "+mask+" ("+a.channel+")")
}

func (p *ModerationPlugin) cmdListRemove(msg YnMIrC.Message, a modArgs, listType, mode string) string {
	nick := ynmMsgNick(msg)
	if a.target == "" {
		return ynmPick(nick, "Melyiket vegyem le? <nick|mask>",
			"Pe care să-l scot? <nick|mască>",
			"Remove which? <nick|mask>",
			"Какой убрать? <ник|маска>", "Was entfernen? <nick|mask>")
	}
	mask, _, _ := p.resolveTarget(a.channel, a.target, a.maskType)
	p.bot.SendRaw(fmt.Sprintf("MODE %s %s %s", a.channel, mode, mask))
	_ = p.db.RemoveModListEntry(a.channel, listType, mask)
	p.audit(msg, listType+"-remove", a.channel, mask, "!un"+listType)
	return ynmPick(nick, "✅ "+listType+" levéve: "+mask+" ("+a.channel+")",
		"✅ "+listType+" scos: "+mask+" ("+a.channel+")",
		"✅ "+listType+" removed: "+mask+" ("+a.channel+")",
		"✅ "+listType+" убран: "+mask+" ("+a.channel+")", "✅ "+listType+" entfernt: "+mask+" ("+a.channel+")")
}

func (p *ModerationPlugin) cmdWarn(msg YnMIrC.Message, a modArgs) string {
	nick := ynmMsgNick(msg)
	if a.target == "" || looksLikeMask(a.target) {
		return ynmPick(nick, "Kit figyelmeztessek? !warn <nick> [indok]",
			"Pe cine să avertizez? !warn <nick> [motiv]",
			"Warn whom? !warn <nick> [reason]",
			"Кого предупредить? !warn <ник> [причина]", "Wen warnen? !warn <nick> [reason]")
	}
	hm := p.bot.GetChannelUserHostmask(a.channel, a.target)
	if hm == "" || hm == a.target+"!*@*" {
		hm = a.target + "!*@*"
	}
	reason := a.reason
	if reason == "" {
		reason = "warn"
	}
	settings, _ := p.db.GetProtectionSettings(a.channel)
	p.punish(a.channel, a.target, hm, reason, settings, msg)
	return ynmPick(nick, "⚠️ Figyelmeztetés: "+a.target+" ("+a.channel+") — "+reason,
		"⚠️ Avertisment: "+a.target+" ("+a.channel+") — "+reason,
		"⚠️ Warning: "+a.target+" ("+a.channel+") — "+reason,
		"⚠️ Предупреждение: "+a.target+" ("+a.channel+") — "+reason, "⚠️ Warnung: "+a.target+" ("+a.channel+") — "+reason)
}

// ---------- protections ----------

// punish applies the warn -> kick -> ban ladder. Strike 1 = warn,
// 2 = kick, 3+ = timed ban (settings.BanMinutes) + kick, then reset.
func (p *ModerationPlugin) punish(channel, nick, hostmask, reason string, settings YnMDb.ProtectionSettings, src YnMIrC.Message) {
	if p.protectedTarget(channel, nick, hostmask) {
		return
	}
	// Anti-spam: at most one punishment per user/channel per 20s,
	// so a flood burst cannot stack strikes instantly.
	key := strings.ToLower(channel) + "|" + strings.ToLower(hostmask)
	p.mu.Lock()
	if t, ok := p.warnCool[key]; ok && time.Since(t) < 20*time.Second {
		p.mu.Unlock()
		return
	}
	p.warnCool[key] = time.Now()
	p.mu.Unlock()

	count, err := p.db.AddStrike(channel, hostmask, nick, reason)
	if err != nil {
		count = 1
	}
	langNick := nick
	switch {
	case count <= 1:
		text := ynmPick(langNick,
			fmt.Sprintf("⚠️ %s: figyelmeztetés (%s). Következő: kick, utána ban.", nick, reason),
			fmt.Sprintf("⚠️ %s: avertisment (%s). Urmează kick, apoi ban.", nick, reason),
			fmt.Sprintf("⚠️ %s: warning (%s). Next: kick, then ban.", nick, reason),
			fmt.Sprintf("⚠️ %s: предупреждение (%s). Далее кик, затем бан.", nick, reason), fmt.Sprintf("⚠️ %s: Warnung (%s). Als Nächstes: Kick, dann Ban.", nick, reason))
		p.bot.SendMessage(channel, text)
		p.bot.SendNotice(nick, text)
	case count == 2:
		p.bot.SendRaw(fmt.Sprintf("KICK %s %s :%s (2. figyelmeztetés)", channel, nick, reason))
	default:
		mask := buildMask(hostmask, "host")
		if tooWideMask(mask) {
			mask = buildMask(hostmask, "full")
		}
		mins := settings.BanMinutes
		if mins <= 0 {
			mins = 60
		}
		expires := time.Now().Add(time.Duration(mins) * time.Minute)
		_, _ = p.db.AddModBan(channel, mask, "YnM-Go", reason, &expires, false, "protection")
		p.bot.SendRaw(fmt.Sprintf("MODE %s +b %s", channel, mask))
		p.bot.SendRaw(fmt.Sprintf("KICK %s %s :%s (ban %dm)", channel, nick, reason, mins))
		_ = p.db.ResetStrikes(channel, hostmask)
	}
	p.audit(src, "protection", channel, fmt.Sprintf("%s %s strike=%d %s", nick, hostmask, count, reason), "!warn")
}

var antipubURLRe = regexp.MustCompile(`(?i)(https?://|www\.)[^\s]+`)
var antipubChanRe = regexp.MustCompile(`(?i)(join|gyere|csatlakozz|intra|заходи)[^\n]{0,30}#[a-z0-9_-]+`)

func antipubHit(text string) bool {
	low := strings.ToLower(text)
	if antipubChanRe.MatchString(text) {
		return true
	}
	for _, u := range antipubURLRe.FindAllString(low, -1) {
		// Own sites are always allowed.
		if strings.Contains(u, "ynm.hu") || strings.Contains(u, "legszebbnotak.hu") {
			continue
		}
		return true
	}
	return false
}

func capsPercent(text string) (int, int) {
	letters, upper := 0, 0
	for _, r := range text {
		if unicode.IsLetter(r) {
			letters++
			if unicode.IsUpper(r) {
				upper++
			}
		}
	}
	if letters == 0 {
		return 0, 0
	}
	return upper * 100 / letters, letters
}

func splitPatterns(s string) []string {
	var out []string
	for _, part := range strings.FieldsFunc(s, func(r rune) bool {
		return r == ',' || r == ';' || r == '\n'
	}) {
		if p := strings.TrimSpace(part); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func (p *ModerationPlugin) settingsFor(channel string) (YnMDb.ProtectionSettings, bool) {
	if !p.channelActive(channel) {
		return YnMDb.ProtectionSettings{}, false
	}
	s, err := p.db.GetProtectionSettings(channel)
	if err != nil || !s.AnyEnabled() {
		return s, false
	}
	return s, true
}

// pruneTimes keeps timestamps inside the window, returns the count.
func pruneTimes(times []time.Time, window time.Duration, now time.Time) []time.Time {
	out := times[:0]
	for _, t := range times {
		if now.Sub(t) <= window {
			out = append(out, t)
		}
	}
	return out
}

func (p *ModerationPlugin) checkProtections(msg YnMIrC.Message) {
	channel := msg.Channel
	nick := ynmMsgNick(msg)
	hostmask := msg.Hostmask
	if hostmask == "" {
		hostmask = msg.Sender
	}
	if p.bot != nil && strings.EqualFold(nick, p.bot.GetNick()) {
		return
	}
	settings, ok := p.settingsFor(channel)
	if !ok {
		return
	}
	if p.protectedTarget(channel, nick, hostmask) {
		return
	}
	now := time.Now()
	key := strings.ToLower(channel) + "|" + strings.ToLower(hostmask)

	// Badword / antipub / caps are content checks.
	if settings.BadwordEnabled && settings.Badwords != "" {
		folded := foldHU(msg.Text)
		for _, w := range splitPatterns(settings.Badwords) {
			if strings.Contains(folded, foldHU(w)) {
				p.punish(channel, nick, hostmask, "badword", settings, msg)
				return
			}
		}
	}
	if settings.AntipubEnabled && antipubHit(msg.Text) {
		p.punish(channel, nick, hostmask, "antipub", settings, msg)
		return
	}
	if settings.CapsEnabled {
		if pct, letters := capsPercent(msg.Text); letters >= 12 && pct >= settings.CapsPercent {
			p.punish(channel, nick, hostmask, "caps", settings, msg)
			return
		}
	}

	p.mu.Lock()
	// Flood: N messages inside the window.
	if settings.FloodEnabled {
		times := pruneTimes(p.msgTimes[key], time.Duration(settings.FloodSeconds)*time.Second, now)
		times = append(times, now)
		p.msgTimes[key] = times
		if len(times) > settings.FloodCount {
			p.msgTimes[key] = nil
			p.mu.Unlock()
			p.punish(channel, nick, hostmask, "flood", settings, msg)
			return
		}
	}
	// Repeat: same text again and again.
	if settings.RepeatEnabled {
		norm := foldHU(msg.Text)
		if norm != "" && norm == p.lastText[key] {
			p.repeatN[key]++
		} else {
			p.lastText[key] = norm
			p.repeatN[key] = 1
		}
		if p.repeatN[key] >= settings.RepeatCount {
			p.repeatN[key] = 0
			p.lastText[key] = ""
			p.mu.Unlock()
			p.punish(channel, nick, hostmask, "repeat", settings, msg)
			return
		}
	}
	p.mu.Unlock()
}

func (p *ModerationPlugin) onJoin(msg YnMIrC.Message) {
	channel := msg.Channel
	nick := ynmMsgNick(msg)
	hostmask := msg.Hostmask
	if hostmask == "" {
		hostmask = msg.Sender
	}
	if p.bot != nil && strings.EqualFold(nick, p.bot.GetNick()) {
		return
	}
	settings, ok := p.settingsFor(channel)
	if !ok {
		return
	}
	if p.protectedTarget(channel, nick, hostmask) {
		return
	}
	now := time.Now()
	chanKey := strings.ToLower(channel)
	userKey := chanKey + "|" + strings.ToLower(hostmask)

	// Bad nick / ident / host patterns.
	if settings.BadnickEnabled {
		_, ident, host := splitHostmask(hostmask)
		for _, pat := range splitPatterns(settings.BadnickPatterns) {
			if maskMatch(pat, nick) || maskMatch(pat, ident) {
				p.punish(channel, nick, hostmask, "badnick", settings, msg)
				return
			}
		}
		for _, pat := range splitPatterns(settings.BadhostPatterns) {
			if maskMatch(pat, host) || maskMatch(pat, hostmask) {
				p.punish(channel, nick, hostmask, "badhost", settings, msg)
				return
			}
		}
	}

	// Clone scan: too many users from the same host.
	if settings.CloneEnabled && p.bot != nil {
		_, _, myHost := splitHostmask(hostmask)
		if myHost != "" && myHost != "*" {
			clones := 0
			for _, u := range p.bot.GetChannelUsers(channel) {
				hm := p.bot.GetChannelUserHostmask(channel, u)
				_, _, h := splitHostmask(hm)
				if strings.EqualFold(h, myHost) {
					clones++
				}
			}
			if clones > settings.CloneCount {
				p.punish(channel, nick, hostmask, "clone", settings, msg)
				return
			}
		}
	}

	if settings.JoinFloodEnabled {
		p.mu.Lock()
		joins := pruneTimes(p.joinTimes[chanKey], time.Duration(settings.JoinFloodSeconds)*time.Second, now)
		joins = append(joins, now)
		p.joinTimes[chanKey] = joins
		cycles := pruneTimes(p.cycleTimes[userKey], time.Duration(settings.JoinFloodSeconds)*time.Second, now)
		cycles = append(cycles, now)
		p.cycleTimes[userKey] = cycles
		// Per-user join/part cycling is punished; a channel-wide
		// join wave only punishes the newest joiner past the limit.
		over := len(cycles) > settings.JoinFloodCount || len(joins) > settings.JoinFloodCount*2
		if over {
			p.cycleTimes[userKey] = nil
		}
		p.mu.Unlock()
		if over {
			p.punish(channel, nick, hostmask, "joinflood", settings, msg)
		}
	}
}

func (p *ModerationPlugin) onPartQuit(msg YnMIrC.Message) {
	// Join/part cycling: a PART right after JOIN counts as a cycle.
	if msg.Command != "PART" || !modIsChannel(msg.Channel) {
		return
	}
	settings, ok := p.settingsFor(msg.Channel)
	if !ok || !settings.JoinFloodEnabled {
		return
	}
	hostmask := msg.Hostmask
	if hostmask == "" {
		hostmask = msg.Sender
	}
	nick := ynmMsgNick(msg)
	if p.protectedTarget(msg.Channel, nick, hostmask) {
		return
	}
	key := strings.ToLower(msg.Channel) + "|" + strings.ToLower(hostmask)
	now := time.Now()
	p.mu.Lock()
	cycles := pruneTimes(p.cycleTimes[key], time.Duration(settings.JoinFloodSeconds)*time.Second, now)
	cycles = append(cycles, now)
	p.cycleTimes[key] = cycles
	over := len(cycles) > settings.JoinFloodCount
	if over {
		p.cycleTimes[key] = nil
	}
	p.mu.Unlock()
	if over {
		p.punish(msg.Channel, nick, hostmask, "joinpartflood", settings, msg)
	}
}

func (p *ModerationPlugin) onNickChange(msg YnMIrC.Message) {
	// Nick flood: many nick changes from one hostmask. The channel
	// is unknown here, so apply in every channel the bot shares
	// where nickflood is enabled; punish in the first such channel.
	hostmask := msg.Hostmask
	if hostmask == "" {
		hostmask = msg.Sender
	}
	nick := ynmMsgNick(msg)
	if p.bot == nil || strings.EqualFold(nick, p.bot.GetNick()) {
		return
	}
	now := time.Now()
	key := strings.ToLower(hostmask)
	p.mu.Lock()
	times := pruneTimes(p.nickTimes[key], 60*time.Second, now)
	times = append(times, now)
	p.nickTimes[key] = times
	count := len(times)
	p.mu.Unlock()

	for _, channel := range p.bot.GetChannels() {
		settings, ok := p.settingsFor(channel)
		if !ok || !settings.NickFloodEnabled {
			continue
		}
		if count > settings.NickFloodCount {
			p.mu.Lock()
			p.nickTimes[key] = nil
			p.mu.Unlock()
			// New nick is in Params[0] when present.
			newNick := nick
			if len(msg.Params) > 0 && msg.Params[0] != "" {
				newNick = msg.Params[0]
			}
			p.punish(channel, newNick, hostmask, "nickflood", settings, msg)
		}
		return
	}
}

// onMode re-applies sticky bans when someone removes them.
func (p *ModerationPlugin) onMode(msg YnMIrC.Message) {
	if !modIsChannel(msg.Channel) || p.db == nil {
		return
	}
	nick := ynmMsgNick(msg)
	if p.bot != nil && strings.EqualFold(nick, p.bot.GetNick()) {
		return // our own mode changes
	}
	// Text is "<modes> <args>".
	fields := strings.Fields(msg.Text)
	if len(fields) < 2 {
		return
	}
	modes := fields[0]
	args := fields[1:]
	// Walk mode letters with their parameters (b/e/I/q/o/v/h take one).
	add := true
	argIdx := 0
	for _, m := range modes {
		switch m {
		case '+':
			add = true
		case '-':
			add = false
		case 'b', 'e', 'I', 'q', 'o', 'v', 'h', 'k':
			if argIdx >= len(args) {
				return
			}
			param := args[argIdx]
			argIdx++
			if m == 'b' && !add {
				p.maybeStickyReapply(msg.Channel, param)
			}
		}
	}
}

func (p *ModerationPlugin) maybeStickyReapply(channel, mask string) {
	ban, err := p.db.FindActiveBan(channel, mask)
	if err != nil || ban == nil || !ban.Sticky {
		return
	}
	key := strings.ToLower(channel) + "|" + strings.ToLower(mask)
	p.mu.Lock()
	if t, ok := p.stickyCool[key]; ok && time.Since(t) < 10*time.Second {
		p.mu.Unlock()
		return
	}
	p.stickyCool[key] = time.Now()
	p.mu.Unlock()
	go func() {
		time.Sleep(2 * time.Second)
		// Re-check: an owner/mod may have unbanned via !unban meanwhile
		// (that deactivates the DB row, so FindActiveBan returns nil).
		if b, err := p.db.FindActiveBan(channel, mask); err == nil && b != nil && b.Sticky {
			p.bot.SendRaw(fmt.Sprintf("MODE %s +b %s", channel, mask))
			_ = p.db.AddBotLog("YnM-Go", "ban-sticky", "", mask, channel, "!ban")
		}
	}()
}
