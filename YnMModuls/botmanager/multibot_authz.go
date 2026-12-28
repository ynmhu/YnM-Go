package botmanager

import (
	"fmt"
	"strings"
	"time"

	"git.ynm.hu/markus/YnM-Go/YnMModule"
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
	case "mod":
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
	"xp": "xp", "rank": "xp", "topxp": "xp", "xptop": "xp", "ranks": "xp", "stats": "xp",
	"ido": "weather", "weather": "weather", "horoszkop": "horoscope",
	"nevnap": "nameday", "quote": "quote", "idezet": "quote", "idézet": "quote",
	"ma": "onthisday", "onthisday": "onthisday", "seen": "seen", "sms": "sms",
	"kell": "media", "info": "media", "film": "media", "jf": "media", "jfstatus": "media",
	"keresek": "media", "ok": "media", "del": "media",
	"gpt": "chatgpt", "imdb": "imdb", "dns": "dns", "nslookup": "dns", "ip": "ip",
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
	"o": 2, "op": 2, "h": 2, "halfop": 2, "v": 1, "voice": 1, "t": 1,
	"mode": 3, "cycle": 4, "topic": 4,
	"kell": 1, "info": 1, "film": 1, "jf": 1, "jfstatus": 1, "keresek": 2,
	"ok": 3, "del": 3, "gpt": 1, "imdb": 1, "dns": 1, "nslookup": 1, "ip": 1,
	"seen": 1, "ora": 1, "orak": 1, "vicc": 1, "uptime": 1, "status": 1,
	"ynmstatus": 1, "web": 1, "ping": 3, "learn": 4,
}

func parseCommand(text string) string {
	fields := strings.Fields(strings.TrimSpace(text))
	if len(fields) == 0 || !strings.HasPrefix(fields[0], "!") {
		return ""
	}
	return strings.ToLower(strings.TrimPrefix(fields[0], "!"))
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

// pluginAllowed: channel switch wins over bot switch; command switch wins
// over plugin switch. No switch anywhere = allowed (legacy configs), except
// master-only commands which are always denied on child networks.
func (bm *BotManagerPlugin) pluginAllowed(botName, channel, text string) (bool, string) {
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
	if v, found := switchValue([]map[string]bool{channelCommands, cfg.Commands}, cmd); found {
		if !v {
			return false, fmt.Sprintf("⛔ !%s ki van kapcsolva itt.", cmd)
		}
		return true, ""
	}
	if v, found := switchValue([]map[string]bool{channelPlugins, cfg.Plugins}, group, cmd); found && !v {
		return false, fmt.Sprintf("⛔ A(z) %s plugin ki van kapcsolva itt.", group)
	}
	return true, ""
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
	return true
}

// redactLogin hides credentials from logs.
func redactLogin(text string) string {
	low := strings.ToLower(strings.TrimSpace(text))
	if strings.HasPrefix(low, "login ") || strings.HasPrefix(low, "!login") {
		return "login ***"
	}
	return text
}
