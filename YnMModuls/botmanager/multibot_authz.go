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

package botmanager

import (
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"git.ynm.hu/markus/YnM-Go/YnMLang"
	"git.ynm.hu/markus/YnM-Go/YnMModule"
	"git.ynm.hu/markus/YnM-Go/internal/command"
)

type multiBotSession struct {
	BotName   string
	Network   string
	Username  string
	Nick      string
	Hostmask  string // simplified *!*@host
	LoginTime time.Time
	ExpiresAt time.Time
}

func roleLevel(role string) int {
	switch strings.ToLower(strings.TrimSpace(role)) {
	case "owner":
		return 4
	case "admin":
		return 3
	case "mod", "operator":
		return 2
	case "vip":
		return 1
	default:
		return 0
	}
}
func levelRole(level int) string {
	switch level {
	case 4:
		return "owner"
	case 3:
		return "admin"
	case 2:
		return "mod"
	case 1:
		return "vip"
	default:
		return ""
	}
}

func sessionKey(botName, hostmask string) string {
	return strings.ToLower(botName) + "|" + strings.ToLower(YnMModule.SimplifyHostmask(hostmask))
}

func (bm *BotManagerPlugin) setSession(botName, network, username, nick, hostmask string) {
	bm.sessionsMu.Lock()
	defer bm.sessionsMu.Unlock()
	if bm.sessions == nil {
		bm.sessions = make(map[string]*multiBotSession)
	}
	bm.sessions[sessionKey(botName, hostmask)] = &multiBotSession{
		BotName: botName, Network: network, Username: username, Nick: nick,
		Hostmask: YnMModule.SimplifyHostmask(hostmask), LoginTime: time.Now(),
		ExpiresAt: time.Now().Add(24 * time.Hour),
	}
}

func (bm *BotManagerPlugin) getSession(botName, hostmask string) (*multiBotSession, bool) {
	bm.sessionsMu.RLock()
	s, ok := bm.sessions[sessionKey(botName, hostmask)]
	bm.sessionsMu.RUnlock()
	if !ok || s == nil {
		return nil, false
	}
	if time.Now().After(s.ExpiresAt) {
		bm.deleteSession(botName, hostmask)
		return nil, false
	}
	cp := *s
	return &cp, true
}

func (bm *BotManagerPlugin) deleteSession(botName, hostmask string) bool {
	bm.sessionsMu.Lock()
	defer bm.sessionsMu.Unlock()
	key := sessionKey(botName, hostmask)
	_, ok := bm.sessions[key]
	delete(bm.sessions, key)
	return ok
}

// identity resolves who this IRC user is in the central YnM account DB:
//  1. an explicit login session scoped to this bot/network, else
//  2. a previously linked host (users.hostmask contains this host).
//
// Nick alone is never trusted across networks.
func (bm *BotManagerPlugin) identity(botName, nick, hostmask string) (username string, globalRole string) {
	if bm.adminPlugin == nil || bm.adminPlugin.Db == nil {
		return "", ""
	}
	if s, ok := bm.getSession(botName, hostmask); ok {
		if info, err := bm.adminPlugin.Db.GetUserInfoByNick(s.Username); err == nil && info != nil {
			return info.Nick, strings.ToLower(info.Role)
		}
		return s.Username, ""
	}
	if info, err := bm.adminPlugin.Db.GetUserInfoByHost(YnMModule.SimplifyHostmask(hostmask)); err == nil && info != nil {
		return info.Nick, strings.ToLower(info.Role)
	}
	return "", ""
}

// effectiveRole = max(global users.role,
//
//	server-global grant for this bot (any channel),
//	channel grant for this bot+channel).
//
// Legacy channel_users roles are deliberately NOT applied on child
// networks: #Magyar rights on YnM IRC must not leak to #Magyar elsewhere.
func (bm *BotManagerPlugin) effectiveRole(botName, nick, hostmask, channel string) (username, role string, level int) {
	username, globalRole := bm.identity(botName, nick, hostmask)
	level = roleLevel(globalRole)
	if bm.adminPlugin != nil && bm.adminPlugin.Db != nil {
		if scoped, err := bm.adminPlugin.Db.MultiBotScopedRole(username, hostmask, botName, channel); err == nil {
			if l := roleLevel(scoped); l > level {
				level = l
			}
		}
	}
	return username, levelRole(level), level
}

// vipAutoVoiceMode a slave autovoice tiszta döntése (Márkus, 2026-12-30):
// a scope-ok (global / server-global / channel) közül a legmagasabb szint
// számít; VIP+ (szint >= 1) esetén +v, különben -v (a slave csak akkor
// hajtja végre, ha op és a mód tényleg változik).
func vipAutoVoiceMode(levels ...int) string {
	best := 0
	for _, l := range levels {
		if l > best {
			best = l
		}
	}
	if best >= 1 {
		return "+v"
	}
	return "-v"
}

// Slave jelenlét (join/WHO alapján), hogy login/logout után a master a
// user minden ismert csatornájára újra tudjon dönteni autovoice-ról.
// Kulcs: bot|egyszerűsített hostmask -> csatorna (kisbetű) -> nick.
var (
	slavePresenceMu sync.Mutex
	slavePresence   = make(map[string]map[string]string)
)

func recordSlavePresence(botName, channel, nick, hostmask string) {
	if !isChannelName(channel) || nick == "" {
		return
	}
	key := sessionKey(botName, hostmask)
	slavePresenceMu.Lock()
	defer slavePresenceMu.Unlock()
	if slavePresence[key] == nil {
		slavePresence[key] = make(map[string]string)
	}
	slavePresence[key][strings.ToLower(channel)] = nick
}

// slavePresenceHost reverse-looks-up the real hostmask of a nick seen
// in a channel on this slave (join/WHO). "" when unknown.
func slavePresenceHost(botName, channel, nick string) string {
	slavePresenceMu.Lock()
	defer slavePresenceMu.Unlock()
	prefix := strings.ToLower(botName) + "|"
	for key, chans := range slavePresence {
		if !strings.HasPrefix(key, prefix) {
			continue
		}
		if n, ok := chans[strings.ToLower(channel)]; ok && strings.EqualFold(n, nick) {
			return strings.TrimPrefix(key, prefix)
		}
	}
	return ""
}

func slavePresenceChannels(botName, hostmask string) map[string]string {
	slavePresenceMu.Lock()
	defer slavePresenceMu.Unlock()
	out := make(map[string]string)
	for ch, nick := range slavePresence[sessionKey(botName, hostmask)] {
		out[ch] = nick
	}
	return out
}

// applySlaveAutoVoice egy csatornára dönt és a meglévő master->slave
// mode üzenettel küldi a slave-nek (type=command, action=mode,
// message="+v"/"-v"); a végrehajtás op-ellenőrzése a slave oldalon van.
func slaveAutomodeRank(mode string) int {
	return map[string]int{"+v": 1, "+h": 2, "+o": 3}[mode]
}

// slaveAutomodeLevel: distinct ladder vip1 < mod2 < operator3 <
// admin4 < owner5 (granting: admin->operator/mod/vip,
// operator->mod/vip, mod->vip, vip->nobody else).
func slaveAutomodeLevel(role string) int {
	switch strings.ToLower(strings.TrimSpace(role)) {
	case "owner":
		return 5
	case "admin":
		return 4
	case "operator":
		return 3
	case "mod":
		return 2
	case "vip":
		return 1
	default:
		return 0
	}
}

// Default on join: VIP +v, mod +h, operator +o, admin/owner +v
// (admin/owner may set anything for themselves up to +o).
func slaveRoleDefaultAutomode(role string) string {
	switch strings.ToLower(role) {
	case "vip", "admin", "owner":
		return "+v"
	case "mod":
		return "+h"
	case "operator":
		return "+o"
	default:
		return "off"
	}
}

func slaveRoleMaxAutomode(role string) string {
	switch strings.ToLower(role) {
	case "vip":
		return "+v"
	case "mod":
		return "+h"
	case "operator", "admin", "owner":
		return "+o"
	default:
		return "off"
	}
}

func (bm *BotManagerPlugin) slaveServer(botName string) string {
	bm.mutex.RLock()
	defer bm.mutex.RUnlock()
	if bm.config != nil {
		if cfg, ok := bm.config.Slaves[botName]; ok {
			return strings.ToLower(cfg.Server)
		}
	}
	return strings.ToLower(botName)
}

func (bm *BotManagerPlugin) effectiveRoleExact(botName, nick, hostmask, channel string) (string, string, int) {
	username, globalRole := bm.identity(botName, nick, hostmask)
	role, level := globalRole, roleLevel(globalRole)
	if bm.adminPlugin != nil && bm.adminPlugin.Db != nil {
		if scoped, err := bm.adminPlugin.Db.MultiBotScopedRole(username, hostmask, botName, channel); err == nil && roleLevel(scoped) > level {
			role, level = strings.ToLower(scoped), roleLevel(scoped)
		}
	}
	return username, role, level
}

func (bm *BotManagerPlugin) applySlaveAutoVoice(botName, channel, user, hostmask string) {
	if !isChannelName(channel) || user == "" {
		return
	}
	_, role, level := bm.effectiveRoleExact(botName, user, hostmask, channel)
	desired := slaveRoleDefaultAutomode(role)
	if bm.adminPlugin != nil && bm.adminPlugin.Db != nil {
		if setting, err := bm.adminPlugin.Db.GetAutomodeSetting(bm.slaveServer(botName), channel, user); err == nil && setting != nil {
			if setting.Hostmask == "" || strings.EqualFold(YnMModule.SimplifyHostmask(setting.Hostmask), YnMModule.SimplifyHostmask(hostmask)) {
				ownerSet := false
				if info, err := bm.adminPlugin.Db.GetUserInfoByNick(setting.UpdatedBy); err == nil && info != nil && strings.EqualFold(info.Role, "owner") {
					ownerSet = true
				}
				if setting.Mode == "off" {
					desired = "off"
				} else if ownerSet || slaveAutomodeRank(setting.Mode) <= slaveAutomodeRank(slaveRoleMaxAutomode(role)) {
					desired = setting.Mode
				}
			}
		}
	}
	// Automode only ever grants (Markus, 2026-12-31): an existing
	// @/%/+ is never removed from anyone on a slave either.
	if desired != "off" {
		bm.sendCommandToSlave(botName, map[string]interface{}{
			"type": "command", "action": "mode", "bot_name": botName,
			"channel": channel, "user": user, "message": desired,
		})
	}
	log.Printf("[AUTOMODE] %s %s/%s %s (role=%q level=%d)", desired, botName, channel, user, role, level)
}

// handleSlaveAutomodeCommand: !automode [#channel] [nick] +o|+h|+v|on|off|list
// on a slave network. Default automatic by rank; self or higher rank
// can switch off/on; nobody grants above their own mode.
func (bm *BotManagerPlugin) handleSlaveAutomodeCommand(botName, replyChannel, nick, hostmask, text string) {
	fields := strings.Fields(text)
	if len(fields) > 0 {
		fields = fields[1:]
	}
	channel := replyChannel
	rest := []string{}
	for _, f := range fields {
		if strings.HasPrefix(f, "#") && !strings.HasPrefix(channel, "#") {
			channel = f
		} else {
			rest = append(rest, f)
		}
	}
	reply := func(msg string) { bm.sendUserReply(botName, replyChannel, nick, hostmask, msg) }
	if !strings.HasPrefix(channel, "#") || bm.adminPlugin == nil || bm.adminPlugin.Db == nil {
		reply(YnMLang.PickForNick(nick, "Használat: !automode #csatorna [nick] +o|+h|+v|on|off", "Utilizare: !automode #canal [nick] +o|+h|+v|on|off", "Usage: !automode #channel [nick] +o|+h|+v|on|off", "Использование: !automode #канал [ник] +o|+h|+v|on|off", "Verwendung: !automode #channel [nick] +o|+h|+v|on|off"))
		return
	}
	actorUser, actorRole, _ := bm.effectiveRoleExact(botName, nick, hostmask, channel)
	actorLevel := slaveAutomodeLevel(actorRole)
	if len(rest) == 1 && strings.EqualFold(rest[0], "list") {
		if actorLevel < 2 {
			reply("❌ Automode list: mod+")
			return
		}
		settings, _ := bm.adminPlugin.Db.ListAutomodeSettings(bm.slaveServer(botName), channel)
		parts := []string{}
		for _, s := range settings {
			parts = append(parts, s.Nick+"="+s.Mode)
		}
		if len(parts) == 0 {
			parts = append(parts, YnMLang.PickForNick(nick, "nincs külön beállítás, jog után automatikus", "fără setare separată, automat după rang", "no separate setting, automatic by rank", "нет отдельной настройки, автоматически по рангу", "keine separate Einstellung, automatisch nach Rang"))
		}
		reply("Automode " + channel + ": " + strings.Join(parts, ", "))
		return
	}
	if len(rest) == 0 || len(rest) > 2 {
		reply(YnMLang.PickForNick(nick, "Használat: !automode [nick] +o|+h|+v|on|off | !automode list", "Utilizare: !automode [nick] +o|+h|+v|on|off | !automode list", "Usage: !automode [nick] +o|+h|+v|on|off | !automode list", "Использование: !automode [ник] +o|+h|+v|on|off | !automode list", "Verwendung: !automode [nick] +o|+h|+v|on|off | !automode list"))
		return
	}
	mode := strings.ToLower(rest[len(rest)-1])
	targetNick := nick
	if len(rest) == 2 {
		targetNick = rest[0]
	}
	if mode != "off" && mode != "on" && slaveAutomodeRank(mode) == 0 {
		reply("❌ Automode: +v, +h, +o, on, off")
		return
	}
	self := strings.EqualFold(targetNick, nick)
	targetHost := hostmask
	targetRole := actorRole
	if !self {
		// Real target identity: presence host first, then the known
		// account by nick. (The old fabricated nick@bot hostmask
		// never matched anyone, so every target looked rankless and
		// even the owner was rejected — 2026-12-31.)
		targetHost = slavePresenceHost(botName, channel, targetNick)
		if info, err := bm.adminPlugin.Db.GetUserInfoByNick(targetNick); err == nil && info != nil {
			if targetHost == "" {
				targetHost = info.Hostmask
			}
			targetRole = strings.ToLower(info.Role)
		}
		if _, scopedRole, _ := bm.effectiveRoleExact(botName, targetNick, targetHost, channel); slaveAutomodeLevel(scopedRole) > slaveAutomodeLevel(targetRole) {
			targetRole = scopedRole
		}
	}
	targetLevel := slaveAutomodeLevel(targetRole)
	// Owner: hierarchy does not apply — any target, any mode.
	if actorLevel < 5 && (targetLevel < 1 || actorLevel < 1 || (!self && actorLevel <= targetLevel) ||
		(mode != "off" && mode != "on" && slaveAutomodeRank(mode) > slaveAutomodeRank(slaveRoleMaxAutomode(targetRole)))) {
		reply(YnMLang.PickForNick(nick, "❌ Automode: csak magadnak vagy kisebb rangúnak, saját módodig.", "❌ Automode: doar pentru tine sau rang mai mic, până la modul tău.", "❌ Automode: only yourself or a lower rank, up to your own mode.", "❌ Automode: только себе или меньшему рангу, до вашего режима.", "❌ Automode: nur du selbst oder ein niedrigerer Rang, bis zu deinem eigenen Modus."))
		return
	}
	if strings.Contains(targetHost, ",") {
		targetHost = "" // grouped host list: nick-bound setting
	}
	var err error
	if mode == "on" {
		err = bm.adminPlugin.Db.DeleteAutomodeSetting(bm.slaveServer(botName), channel, targetNick)
	} else {
		updatedBy := actorUser
		if updatedBy == "" {
			updatedBy = nick
		}
		err = bm.adminPlugin.Db.SetAutomodeSetting(bm.slaveServer(botName), channel, targetNick, YnMModule.SimplifyHostmask(targetHost), mode, updatedBy)
	}
	if err != nil {
		reply("❌ Automode: " + err.Error())
		return
	}
	bm.applySlaveAutoVoice(botName, channel, targetNick, targetHost)
	if mode == "on" {
		mode = slaveRoleDefaultAutomode(targetRole)
	}
	reply(fmt.Sprintf("✅ Automode %s %s %s", channel, targetNick, mode))
}

// applySlaveAutoVoiceEverywhere login/logout (azonosítás változása) után:
// minden ismert csatornára, ahol a user jelen van ezen a slave-en.
func (bm *BotManagerPlugin) applySlaveAutoVoiceEverywhere(botName, user, hostmask string) {
	for channel, nick := range slavePresenceChannels(botName, hostmask) {
		if nick == "" {
			nick = user
		}
		bm.applySlaveAutoVoice(botName, channel, nick, hostmask)
	}
}

func (bm *BotManagerPlugin) hasLevel(botName, nick, hostmask, channel string, min int) bool {
	_, _, level := bm.effectiveRole(botName, nick, hostmask, channel)
	return level >= min
}

// loginRateLimited: max 5 failed logins / 10 min per bot+host.
func (bm *BotManagerPlugin) loginRateLimited(botName, hostmask string) bool {
	bm.loginMu.Lock()
	defer bm.loginMu.Unlock()
	key := sessionKey(botName, hostmask)
	cutoff := time.Now().Add(-10 * time.Minute)
	var kept []time.Time
	for _, t := range bm.loginFails[key] {
		if t.After(cutoff) {
			kept = append(kept, t)
		}
	}
	bm.loginFails[key] = kept
	return len(kept) >= 5
}
func (bm *BotManagerPlugin) recordLoginFail(botName, hostmask string) {
	bm.loginMu.Lock()
	defer bm.loginMu.Unlock()
	if bm.loginFails == nil {
		bm.loginFails = make(map[string][]time.Time)
	}
	key := sessionKey(botName, hostmask)
	bm.loginFails[key] = append(bm.loginFails[key], time.Now())
}
func (bm *BotManagerPlugin) clearLoginFails(botName, hostmask string) {
	bm.loginMu.Lock()
	defer bm.loginMu.Unlock()
	delete(bm.loginFails, sessionKey(botName, hostmask))
}

// ---- denial notice: once, then silence ---------------------------------
//
// Márkus kérése (2026-12-28): ha egy slave botnál valakinek nincs joga
// egy parancshoz, a bot egyszer elküldi a "jog kell" üzenetet, utána
// semmilyen parancsra nem válaszol neki, amíg jogot nem kap (vagy
// privátban be nem jelentkezik). 24 óra után a némítás magától lejár,
// így legfeljebb naponta egyszer szól újra.

const denialNoticeTTL = 24 * time.Hour

func denialKey(botName, nick, hostmask string) string {
	host := strings.ToLower(YnMModule.SimplifyHostmask(hostmask))
	if host == "" {
		host = "nick:" + strings.ToLower(nick)
	}
	return strings.ToLower(botName) + "|" + host
}

// markDenialNotice records that this user was told once. It returns true
// only for the first denial (the caller should send the message); repeat
// denials within the TTL return false and must stay silent.
func (bm *BotManagerPlugin) markDenialNotice(botName, nick, hostmask string) bool {
	// Adatbázisba csak a hoszt kerül (*!*@...), scope a slave bot neve.
	if bm.adminPlugin != nil && bm.adminPlugin.Db != nil {
		if first, err := bm.adminPlugin.Db.MarkDenialNotice(botName, hostmask); err == nil {
			return first
		}
	}
	bm.denialMu.Lock()
	defer bm.denialMu.Unlock()
	if bm.denialNotices == nil {
		bm.denialNotices = make(map[string]time.Time)
	}
	now := time.Now()
	for k, t := range bm.denialNotices {
		if now.Sub(t) >= denialNoticeTTL {
			delete(bm.denialNotices, k)
		}
	}
	key := denialKey(botName, nick, hostmask)
	if _, seen := bm.denialNotices[key]; seen {
		return false
	}
	bm.denialNotices[key] = now
	return true
}

func (bm *BotManagerPlugin) clearDenialNotice(botName, nick, hostmask string) {
	if bm.adminPlugin != nil && bm.adminPlugin.Db != nil {
		_ = bm.adminPlugin.Db.ClearDenialNotice(botName, hostmask)
	}
	bm.denialMu.Lock()
	defer bm.denialMu.Unlock()
	delete(bm.denialNotices, denialKey(botName, nick, hostmask))
}

// denialSilenced reports whether commands from this user on this bot must
// be ignored because they were already told once that rights are needed.
// The silence lifts (and the mark is cleared) as soon as the user holds
// enough rights for the command they are trying — or any rights at all
// for commands without a minimum level.
func (bm *BotManagerPlugin) denialSilenced(botName, nick, hostmask, channel, cmdName string) bool {
	if slaveVisitorCommands[cmdName] {
		return false
	}
	if bm.adminPlugin != nil && bm.adminPlugin.Db != nil {
		if active, err := bm.adminPlugin.Db.DenialNoticeActive(botName, hostmask); err == nil && active {
			need := 1
			if min, known := commandMinLevel[cmdName]; known && min > 0 {
				need = min
			}
			if bm.hasLevel(botName, nick, hostmask, channel, need) {
				bm.clearDenialNotice(botName, nick, hostmask)
				return false
			}
			return true
		}
	}
	bm.denialMu.Lock()
	t, seen := bm.denialNotices[denialKey(botName, nick, hostmask)]
	if seen && time.Since(t) >= denialNoticeTTL {
		delete(bm.denialNotices, denialKey(botName, nick, hostmask))
		seen = false
	}
	bm.denialMu.Unlock()
	if !seen {
		return false
	}
	need := 1
	if min, known := commandMinLevel[cmdName]; known && min > 0 {
		need = min
	}
	if bm.hasLevel(botName, nick, hostmask, channel, need) {
		bm.clearDenialNotice(botName, nick, hostmask)
		return false
	}
	return true
}

// ---- plugin / command gating -------------------------------------------

// commandGroup maps a command to its plugin/group switch name. The same
// names are used in YAML plugins:/commands: and in the panel.
var commandGroups = map[string]string{
	"help": "help", "lang": "lang", "replymode": "profile", "reply": "profile",
	"valaszmod": "profile", "válaszmód": "profile",
	"o": "admin", "op": "admin", "h": "admin", "halfop": "admin",
	"v": "admin", "voice": "admin", "t": "admin", "topic": "admin", "mode": "admin",
	"cycle": "admin", "whoami": "admin", "session": "admin", "auth": "admin",
	"msg": "admin", "join": "admin", "add": "admin", "fb": "facebook", "meghivo": "admin", "meghívó": "admin", "invite": "admin",
	"register": "admin", "cs": "admin",
	"xp": "xp", "rank": "xp", "topxp": "xp", "xptop": "xp", "ranks": "xp", "stats": "xp",
	"ido": "weather", "weather": "weather", "horoszkop": "horoscope",
	"nevnap": "nameday", "quote": "quote", "idezet": "quote", "idézet": "quote",
	"ma": "onthisday", "onthisday": "onthisday", "seen": "seen", "sms": "sms",
	"kell": "media", "info": "media", "film": "media", "jf": "media", "jfstatus": "media",
	"keresek": "media", "ok": "media", "del": "media",
	"gpt": "ai_providers", "muse": "ai_providers", "claude": "ai_providers", "deepseek": "ai_providers", "gemini": "ai_providers", "imdb": "imdb", "dns": "dns", "nslookup": "dns", "ip": "ip",
	"vicc": "joke", "uptime": "uptime", "status": "status", "ynmstatus": "status",
	"learn": "learn", "yt": "youtube", "youtube": "youtube", "git": "git",
	"checkgit": "git", "forum": "forum", "link": "link", "ora": "ora", "orak": "ora",
	"ping": "ping", "diskstatus": "disk", "jogvedelem": "copyright",
	"szekelyhon": "szekelyhon", "hirek": "hirek", "web": "web",
}

// masterOnlyCommands can never run from a child network, even if a plugin
// switch is on: they control the main bot/host or are host-dangerous.
var masterOnlyCommands = map[string]bool{
	"restart": true, "reboot": true, "die": true, "reload": true, "rebuild": true,
	"apitoken": true, "api": true,
	"rehash": true, "update": true, "upgrade": true, "bot": true,
	"service": true, "ssh": true, "nmap": true, "pinghost": true, "kapu": true,
	"debugsessions": true, "mp3scan": true, "mp3info": true, "mp3test": true,
	"mp3debug": true, "testacoustid": true, "tconfig": true, "monitor": true,
	"stopmonitor": true, "resourcestatus": true, "clearmode": true,
	"jfreset": true, "jfsuspend": true, "jfunsuspend": true, "delora": true,
	"ynm": true, "adduser": true, "deluser": true, "setpass": true, "setmail": true,
}

// commandMinLevel mirrors the help/permission audit for child networks.
var commandMinLevel = map[string]int{
	"o": 4, "op": 4, "h": 4, "halfop": 4, "v": 4, "voice": 4, "t": 4,
	"mode": 4, "cycle": 4, "topic": 4,
	"kell": 1, "info": 1, "film": 1, "jf": 1, "jfstatus": 1, "keresek": 2,
	"ok": 3, "del": 3, "gpt": 4, "muse": 4, "claude": 4, "deepseek": 4, "gemini": 4,
	"imdb": 1, "dns": 4, "nslookup": 4, "ip": 4,
	"seen": 1, "ora": 1, "orak": 1, "vicc": 1, "uptime": 4, "status": 4,
	"ynmstatus": 4, "web": 1, "learn": 4, "kapu": 1, "otthon": 1,
	"checkgit": 4, "diskstatus": 4, "jogvedelem": 4,
	"horoszkop": 1, "ido": 1, "nevnap": 1, "quote": 1, "ma": 1, "xp": 1,
	"rank": 1, "topxp": 1, "stats": 1, "sms": 1, "lista": 1,
	"emlekezteto": 1, "szavazas": 1, "fordit": 1, "nota": 1,
	"ssh": 4, "nmap": 4, "pinghost": 4, "service": 4, "monitor": 4,
	"version": 4, "update": 4, "upgrade": 4, "restart": 4, "die": 4,
	"reload": 4, "join": 3, "add": 4, "szamla": 1, "számlák": 1, "msg": 4, "fb": 4,
	"apitoken": 4, "api": 4, "owner": 4, "automode": 1, "meghivo": 4, "meghívó": 4, "invite": 4, "register": 4, "cs": 4,
}

// slaveVisitorCommands / slaveRegisteredCommands mirror the main
// gate: visitor only ping/help (+ account access), registered user
// own-account commands, VIP+ services, owner server commands.
var slaveVisitorCommands = map[string]bool{
	"ping": true, "lang": true, "login": true,
	"logout": true, "auth": true, "whoami": true, "session": true,
	"forgetpass": true,
}
var slaveRegisteredCommands = map[string]bool{
	"setpass": true, "chgpass": true, "setmail": true,
	"addhost": true, "delhost": true, "replymode": true,
	"reply": true, "valaszmod": true, "válaszmód": true,
}

func parseCommand(text string) string {
	fields := strings.Fields(strings.TrimSpace(text))
	if len(fields) == 0 {
		return ""
	}
	first := fields[0]
	if len(first) > 1 && (strings.HasPrefix(first, "!") || strings.HasPrefix(first, ".") || strings.HasPrefix(first, "-")) {
		return strings.ToLower(first[1:])
	}
	return ""
}

// normalizeSlaveText maps .cmd / -cmd / "Nick cmd" to canonical !cmd
// for slave-network traffic (Márkus, 2026-12-29).
func (bm *BotManagerPlugin) normalizeSlaveText(botName, text string) string {
	// Only the slave's own nick addresses it (no shared aliases).
	names := []string{}
	bm.mutex.RLock()
	if cfg, ok := bm.config.Slaves[botName]; ok && cfg.Nickname != "" {
		names = append(names, cfg.Nickname)
	}
	bm.mutex.RUnlock()
	if canon, ok := command.Normalize(text, names, func(cmd string) bool {
		_, inGroups := commandGroups[cmd]
		_, inLevels := commandMinLevel[cmd]
		return inGroups || inLevels || masterOnlyCommands[cmd] ||
			command.PluginFor(cmd) != "" ||
			cmd == "help" || cmd == "lang" || cmd == "mode" || cmd == "cycle" ||
			cmd == "uptime" || cmd == "op" || cmd == "halfop" || cmd == "voice"
	}); ok {
		return canon
	}
	return text
}

func switchValue(maps []map[string]bool, keys ...string) (bool, bool) {
	for _, m := range maps {
		for _, k := range keys {
			if v, ok := m[k]; ok {
				return v, true
			}
			if v, ok := m["enable_"+k]; ok {
				return v, true
			}
		}
	}
	return false, false
}

// Slave default (Márkus, 2026-12-30): a new slave / new slave room
// has EVERY plugin OFF for users - no command at all, not even
// ping/help. Only the owner may use anything; the owner switches
// plugins on per room (panel Rooms/Edit or slaves.yaml channel
// switches). Private login/logout stay reachable so the owner can
// authenticate on a foreign network. Rooms that already existed
// before this rule (legacy) keep working unchanged.

// slaveRoomPluginOn: server+room scoped activation (Márkus,
// 2026-12-31): room setting wins, then server setting (every
// room on that network), then a legacy Rooms/Edit row, default
// OFF. Explicit slaves.yaml switches still win above this.
func (bm *BotManagerPlugin) slaveRoomPluginOn(botName, channel, cmd string) bool {
	if bm.adminPlugin == nil || bm.adminPlugin.Db == nil {
		return false
	}
	key := command.PluginFor(cmd)
	if key == "" {
		key = "enable_" + commandGroups[cmd]
	}
	active, err := bm.adminPlugin.Db.PluginScopeActive(botName, channel, key)
	return err == nil && active
}

// slaveLegacyRoom: room existed before the all-off default.
func (bm *BotManagerPlugin) slaveLegacyRoom(botName, channel string) bool {
	if bm.adminPlugin == nil || bm.adminPlugin.Db == nil {
		return true // DB nélkül ne némuljon el minden
	}
	return bm.adminPlugin.Db.SlaveLegacyAllowed(botName, channel)
}

// slaveHasLegacyRoom: this slave already had rooms before the
// all-off default, so its DM behaviour stays as it was.
func (bm *BotManagerPlugin) slaveHasLegacyRoom(botName string, cfg SlaveConfig) bool {
	if bm.adminPlugin == nil || bm.adminPlugin.Db == nil {
		return true
	}
	if cfg.ConsoleChannel != "" && bm.adminPlugin.Db.SlaveLegacyAllowed(botName, cfg.ConsoleChannel) {
		return true
	}
	for _, ch := range cfg.Channels {
		if bm.adminPlugin.Db.SlaveLegacyAllowed(botName, ch.Name) {
			return true
		}
	}
	return false
}

// pluginAllowed is the non-owner view; pluginAllowedLevel knows
// the caller's level. Channel switch wins over bot switch; command
// switch wins over plugin switch. No switch anywhere = all-off
// default (Márkus, 2026-12-30): a non-owner reaches NO command in
// a new slave room (ping/help included) and no command in DM to a
// new slave, unless the owner switched that plugin/command on for
// the room/bot or the room predates the rule (legacy). The owner
// (level 4) may use everything except master-only commands.
// A default-off denial returns an empty reason: stay silent.
func (bm *BotManagerPlugin) pluginAllowed(botName, channel, text string) (bool, string) {
	return bm.pluginAllowedLevel(botName, channel, text, 0)
}

func (bm *BotManagerPlugin) pluginAllowedLevel(botName, channel, text string, level int) (bool, string) {
	cmd := parseCommand(text)
	if cmd == "" {
		return true, ""
	}
	if masterOnlyCommands[cmd] {
		return false, fmt.Sprintf("⛔ !%s csak a fő YnM-Go botnál használható.", cmd)
	}
	bm.mutex.RLock()
	cfg, ok := bm.config.Slaves[botName]
	bm.mutex.RUnlock()
	if !ok || !cfg.IsEnabled() {
		return false, "⛔ Ez a bot ki van kapcsolva."
	}
	group := commandGroups[cmd]
	if group == "" {
		group = cmd
	}
	var channelPlugins, channelCommands map[string]bool
	if ch, found := cfg.Channel(channel); found {
		if !ch.IsEnabled() {
			return false, "⛔ Ez a csatorna ki van kapcsolva ennél a botnál."
		}
		channelPlugins, channelCommands = ch.Plugins, ch.Commands
	}
	if level >= 4 {
		return true, "" // owner bármit (master-only fentebb tiltva)
	}
	if v, found := switchValue([]map[string]bool{channelCommands, cfg.Commands}, cmd); found {
		if !v {
			return false, fmt.Sprintf("⛔ !%s ki van kapcsolva itt.", cmd)
		}
		return true, ""
	}
	if v, found := switchValue([]map[string]bool{channelPlugins, cfg.Plugins}, group, cmd); found {
		if !v {
			return false, fmt.Sprintf("⛔ A(z) %s plugin ki van kapcsolva itt.", group)
		}
		return true, ""
	}
	// All-off default: new slave room, or DM to a slave with no
	// legacy room. Explicit on-switches above and panel Rooms/Edit
	// activation are the owner's way to open a plugin to users.
	if strings.HasPrefix(channel, "#") || strings.HasPrefix(channel, "&") {
		if bm.slaveRoomPluginOn(botName, channel, cmd) {
			return true, ""
		}
		return false, ""
	}
	if bm.slaveRoomPluginOn(botName, "", cmd) {
		return true, "" // szerver szinten bekapcsolt plugin DM-ben is megy
	}
	if bm.slaveHasLegacyRoom(botName, cfg) {
		return true, "" // meglévő slave DM viselkedése változatlan
	}
	return false, ""
}

func pluginCatalog() []string {
	seen := map[string]bool{}
	var out []string
	for _, g := range commandGroups {
		if !seen[g] {
			seen[g] = true
			out = append(out, g)
		}
	}
	// Stable order for the panel.
	for i := 0; i < len(out); i++ {
		for j := i + 1; j < len(out); j++ {
			if out[j] < out[i] {
				out[i], out[j] = out[j], out[i]
			}
		}
	}
	return out
}

// writeConn serializes master->child socket writes.
func (bm *BotManagerPlugin) writeConn(conn interface{ Write([]byte) (int, error) }, data []byte) (int, error) {
	bm.writeMu.Lock()
	defer bm.writeMu.Unlock()
	return conn.Write(data)
}

func (bm *BotManagerPlugin) pluginGroupAllowed(botName, channel, group string) bool {
	bm.mutex.RLock()
	cfg, ok := bm.config.Slaves[botName]
	bm.mutex.RUnlock()
	if !ok || !cfg.IsEnabled() {
		return false
	}
	var channelPlugins map[string]bool
	if ch, found := cfg.Channel(channel); found {
		if !ch.IsEnabled() {
			return false
		}
		channelPlugins = ch.Plugins
	}
	if v, found := switchValue([]map[string]bool{channelPlugins, cfg.Plugins}, group); found {
		return v
	}
	// All-off default: background groups (XP/chat) are off in a
	// new slave room unless switched on in panel Rooms/Edit or
	// the room predates the rule.
	if strings.HasPrefix(channel, "#") || strings.HasPrefix(channel, "&") {
		if bm.adminPlugin != nil && bm.adminPlugin.Db != nil {
			if active, err := bm.adminPlugin.Db.PluginScopeActive(botName, channel, "enable_"+group); err == nil && active {
				return true
			}
		}
		return false
	}
	return true
}

// redactLogin hides credentials and !msg bodies from logs, in
// every prefix/nick-addressed/bare form.
func redactLogin(text string) string {
	fields := strings.Fields(strings.TrimSpace(text))
	if len(fields) == 0 {
		return text
	}
	idx := 0
	first := strings.ToLower(strings.TrimSuffix(strings.TrimSuffix(strings.TrimPrefix(fields[0], "@"), ":"), ","))
	if (strings.HasPrefix(first, "ynm-") || first == "ynm") && len(fields) >= 2 {
		idx = 1
	}
	cmd := strings.ToLower(fields[idx])
	cmd = strings.TrimPrefix(cmd, "!")
	cmd = strings.TrimPrefix(cmd, ".")
	cmd = strings.TrimPrefix(cmd, "-")
	switch cmd {
	case "msg":
		return "!msg ***"
	case "fb":
		return "!fb ***"
	case "meghivo", "meghívó", "invite":
		return "!meghivo ***"
	case "register", "cs":
		return "!" + cmd + " ***"
	case "login", "setpass", "chgpass", "owner", "forgetpass":
		return cmd + " ***"
	}
	return text
}

// slaveKnownCommand: may this bare word be a command in a slave DM?
func slaveKnownCommand(cmd string) bool {
	cmd = strings.ToLower(strings.TrimSpace(cmd))
	if _, ok := commandGroups[cmd]; ok {
		return true
	}
	if _, ok := commandMinLevel[cmd]; ok {
		return true
	}
	return masterOnlyCommands[cmd] || command.PluginFor(cmd) != "" ||
		slaveVisitorCommands[cmd] || slaveRegisteredCommands[cmd]
}

// normalizeSlavePrivateBare: bare known command in a slave DM
// ("help", "msg Lajos Szia", "join #szoba") -> canonical !cmd.
// Bare account commands keep their form.
func normalizeSlavePrivateBare(text string) (string, bool) {
	trimmed := strings.TrimSpace(text)
	fields := strings.Fields(trimmed)
	if len(fields) == 0 {
		return text, false
	}
	first := strings.ToLower(fields[0])
	if strings.HasPrefix(first, "!") || strings.HasPrefix(first, ".") ||
		strings.HasPrefix(first, "-") || strings.HasPrefix(first, "??") {
		return text, false
	}
	switch first {
	case "login", "logout", "whoami", "auth", "session", "setpass",
		"chgpass", "forgetpass", "setmail", "addhost", "delhost", "owner":
		return text, false
	}
	if !slaveKnownCommand(first) {
		return text, false
	}
	if len(fields) == 1 {
		return "!" + first, true
	}
	return "!" + first + " " + strings.TrimSpace(trimmed[len(fields[0]):]), true
}

// explicitSlaveChannelArg is the first #channel argument, used to
// scope a DM command to that channel (activation + level).
func explicitSlaveChannelArg(text string) string {
	fields := strings.Fields(strings.TrimSpace(text))
	if len(fields) < 2 {
		return ""
	}
	arg := fields[1]
	if len(arg) < 2 || len(arg) > 64 || (arg[0] != '#' && arg[0] != '&') {
		return ""
	}
	for _, r := range arg {
		if r <= ' ' || r == ',' || r == '\x7f' {
			return ""
		}
	}
	return arg
}
