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
	"encoding/json"
	"fmt"
	"log"
	"os"
	"strconv"
	"strings"
	//   "syscall"
	"net"
	"time"

	"git.ynm.hu/markus/YnM-Go/YnMLang"
)

// cycleTargetChannel: "!cycle #szoba" cycles that channel (also
// from private); bare "!cycle" cycles the issuing channel, and in
// private without a channel argument it is a usage error ("").
func cycleTargetChannel(channel, message string) string {
	// "!cycle 5 #szoba" formában a csatorna nem az első argumentum.
	for _, arg := range strings.Fields(strings.TrimSpace(message))[1:] {
		if strings.HasPrefix(arg, "#") || strings.HasPrefix(arg, "&") {
			return arg
		}
	}
	if strings.HasPrefix(channel, "#") || strings.HasPrefix(channel, "&") {
		return channel
	}
	return ""
}

// parseCycleDelaySeconds extracts the optional wait from
// "!cycle 5", "!cycle #szoba 10" or "!cycle 10 #szoba".
// 0 = no parameter (old immediate cycle); ok=false on bad input.
func parseCycleDelaySeconds(message string) (delay int, ok bool) {
	fields := strings.Fields(strings.TrimSpace(message))
	seen := false
	for _, arg := range fields[1:] {
		if strings.HasPrefix(arg, "#") || strings.HasPrefix(arg, "&") {
			continue
		}
		n, err := strconv.Atoi(arg)
		if err != nil || seen || n < 0 || n > 300 {
			return 0, false
		}
		seen = true
		delay = n
	}
	return delay, true
}

func (bm *BotManagerPlugin) handleCycleCommand(botName, channel, user, hostmask, message string) {
	delay, ok := parseCycleDelaySeconds(message)
	if !ok {
		bm.sendUserReply(botName, channel, user, hostmask, "❌ Használat: !cycle [másodperc] [#csatorna] (max 300 másodperc)")
		return
	}
	target := cycleTargetChannel(channel, message)
	if target == "" {
		bm.sendUserReply(botName, channel, user, hostmask, "❌ Használat privátban: !cycle #csatorna [másodperc]")
		return
	}
	channel = target
	log.Printf("🔄 [BOTMANAGER] Cycle command received, forwarding to slave: %s", botName)

	bm.mutex.RLock()
	slave, exists := bm.slaves[botName]
	bm.mutex.RUnlock()

	if !exists || slave.Conn == nil {
		log.Printf("❌ Cannot send cycle command: %s (no connection)", botName)
		return
	}

	// ✅ PARANCS KÜLDÉSE A SLAVE BOTNAK
	commandMsg := map[string]interface{}{
		"type":          "command",
		"action":        "cycle",
		"bot_name":      botName,
		"channel":       channel,
		"user":          user,
		"delay_seconds": delay,
	}

	log.Printf("📤 Sending CYCLE command to slave %s for channel %s", botName, channel)

	data, err := json.Marshal(commandMsg)
	if err != nil {
		log.Printf("❌ Cycle command JSON error: %v", err)
		return
	}

	data = append(data, '\n')
	_, err = bm.writeConn(slave.Conn, data)
	if err != nil {
		log.Printf("❌ Cycle command send error (%s): %v", botName, err)
		slave.Conn.Close()
		slave.Conn = nil
	} else {
		log.Printf("✅ Cycle command sent to slave %s", botName)
	}
}

// parseSlaveMsgCommand splits canonical "!msg <nick> <text>".
// The body is never logged anywhere on this path.
func parseSlaveMsgCommand(message string) (target, body string, ok bool) {
	fields := strings.Fields(strings.TrimSpace(message))
	if len(fields) < 3 || parseCommand(message) != "msg" {
		return "", "", false
	}
	target = fields[1]
	if target == "" || len(target) > 64 ||
		strings.HasPrefix(target, "#") || strings.HasPrefix(target, "&") ||
		strings.HasPrefix(target, ":") || strings.HasPrefix(target, "+") ||
		strings.HasPrefix(target, "!") || strings.Contains(target, ",") {
		return "", "", false
	}
	rest := strings.TrimSpace(message)
	rest = strings.TrimSpace(rest[len(fields[0]):])
	rest = strings.TrimSpace(rest[len(target):])
	body = strings.TrimSpace(strings.NewReplacer("\r", " ", "\n", " ").Replace(rest))
	if body == "" {
		return "", "", false
	}
	return target, body, true
}

func (bm *BotManagerPlugin) slaveLangNick(botName, user, hostmask string) string {
	if account, _ := bm.identity(botName, user, hostmask); account != "" {
		return account
	}
	return user
}

// handleSlaveMsgCommand: owner !msg from a slave room/private. The
// message leaves from the slave nick on that network, reusing the
// existing reply channel (private mode = PRIVMSG <nick>), so no
// slave binary change is needed for this part. The socket gate has
// already enforced owner level; this re-checks as defence in depth.
func (bm *BotManagerPlugin) handleSlaveMsgCommand(botName, channel, user, hostmask, message string) {
	langNick := bm.slaveLangNick(botName, user, hostmask)
	pick := func(hu, ro, en, ru string, de ...string) string {
		return YnMLang.PickForNick(langNick, hu, ro, en, ru, de...)
	}
	if !bm.hasLevel(botName, user, hostmask, channel, 4) &&
		!bm.hasLevel(botName, user, hostmask, "", 4) {
		bm.sendUserReply(botName, channel, user, hostmask, pick(
			"⛔ !msg: csak owner használhatja.",
			"⛔ !msg: doar ownerul îl poate folosi.",
			"⛔ !msg: only the owner can use this.",
			"⛔ !msg: только владелец может это использовать.", "⛔ !msg: nur der Eigentümer kann das verwenden."))
		return
	}
	target, body, ok := parseSlaveMsgCommand(message)
	if !ok {
		bm.sendUserReply(botName, channel, user, hostmask, pick(
			"Használat: !msg <nick> <szöveg>",
			"Utilizare: !msg <nick> <text>",
			"Usage: !msg <nick> <text>",
			"Использование: !msg <ник> <текст>", "Verwendung: !msg <nick> <Text>"))
		return
	}
	bm.sendReplyToSlaveMode(botName, target, target, "private", body)
	bm.sendUserReply(botName, channel, user, hostmask, fmt.Sprintf(pick(
		"✉️ Üzenet elküldve %s részére.",
		"✉️ Mesaj trimis către %s.",
		"✉️ Message sent to %s.",
		"✉️ Сообщение отправлено %s.", "✉️ Nachricht an %s gesendet."), target))
}

// handleSlaveJoinCommand: owner "!join #channel [key]" from a slave
// room/private — the slave bot joins that channel on its own
// network (runtime join; the configured channel list is unchanged).
func (bm *BotManagerPlugin) handleSlaveJoinCommand(botName, channel, user, hostmask, message string) {
	langNick := bm.slaveLangNick(botName, user, hostmask)
	pick := func(hu, ro, en, ru string, de ...string) string {
		return YnMLang.PickForNick(langNick, hu, ro, en, ru, de...)
	}
	target := explicitSlaveChannelArg(message)
	if target == "" {
		return
	}
	if !bm.hasLevel(botName, user, hostmask, channel, 4) &&
		!bm.hasLevel(botName, user, hostmask, "", 4) {
		bm.sendUserReply(botName, channel, user, hostmask, pick(
			"⛔ !join #csatorna: csak owner használhatja.",
			"⛔ !join #canal: doar ownerul îl poate folosi.",
			"⛔ !join #channel: only the owner can use this.",
			"⛔ !join #канал: только владелец может это использовать.", "⛔ !join #channel: nur der Eigentümer kann das verwenden."))
		return
	}
	key := ""
	if fields := strings.Fields(message); len(fields) >= 3 {
		key = fields[2]
	}
	bm.sendCommandToSlave(botName, map[string]interface{}{
		"type": "command", "action": "join", "bot_name": botName,
		"channel": target, "user": user, "message": key,
	})
	bm.sendUserReply(botName, channel, user, hostmask, fmt.Sprintf(pick(
		"✅ Belépek a(z) %s csatornába.",
		"✅ Intru în canalul %s.",
		"✅ Joining %s.",
		"✅ Вхожу в канал %s.", "✅ Betrete %s."), target))
}

func (bm *BotManagerPlugin) handleOpCommand(botName, channel, user, hostmask, message string) {
	parts := strings.Fields(message)
	if len(parts) < 2 {
		return
	}

	targetUser := parts[1]

	commandMsg := map[string]interface{}{
		"type":     "command",
		"action":   "op",
		"bot_name": botName,
		"channel":  channel,
		"user":     targetUser,
	}

	bm.sendCommandToSlave(botName, commandMsg)
}

func (bm *BotManagerPlugin) handleVoiceCommand(botName, channel, user, hostmask, message string) {
	log.Printf("🔊 Voice command from %s: %s", user, message)

	parts := strings.Fields(message)
	if len(parts) < 2 {
		log.Printf("❌ Voice command missing target user")
		return
	}

	targetUser := parts[1]

	// ✅ JOGOSULTSÁG ELLENŐRZÉS owner PLUGINNAL
	if bm.adminPlugin != nil {
		hasAccess := bm.adminPlugin.HasAccessWithSession(hostmask, "voice")
		if !hasAccess {
			log.Printf("❌ No permission for voice command: %s", hostmask)
			bm.sendUserReply(botName, channel, user, hostmask, "❌ Nincs jogosultságod a voice parancshoz!")
			return
		}
	}

	// ✅ PARANCS KÜLDÉSE A SLAVE BOTNAK
	commandMsg := map[string]interface{}{
		"type":     "command",
		"action":   "voice",
		"bot_name": botName,
		"channel":  channel,
		"user":     targetUser,
	}

	bm.sendCommandToSlave(botName, commandMsg)
	log.Printf("📤 Voice command sent to slave %s: %s -> %s", botName, targetUser, channel)
}

// sendCommandToSlave - Általános parancs küldés
func (bm *BotManagerPlugin) sendCommandToSlave(botName string, commandMsg map[string]interface{}) {
	_ = bm.sendCommandToSlaveErr(botName, commandMsg)
}

func (bm *BotManagerPlugin) sendCommandToSlaveErr(botName string, commandMsg map[string]interface{}) error {
	bm.mutex.RLock()
	slave, exists := bm.slaves[botName]
	bm.mutex.RUnlock()

	if !exists || slave == nil || slave.Conn == nil {
		return fmt.Errorf("slave nem fut vagy nincs socket kapcsolat")
	}

	data, err := json.Marshal(commandMsg)
	if err != nil {
		return err
	}

	data = append(data, '\n')
	_, err = bm.writeConn(slave.Conn, data)
	return err
}
func (bm *BotManagerPlugin) processSessionMessage(conn net.Conn, msg map[string]interface{}) {
	action := msg["action"].(string)
	botName := msg["bot_name"].(string)
	hostmask := msg["hostmask"].(string)
	channel := msg["channel"].(string)

	log.Printf("🔐 Session request from %s: %s for %s", botName, action, hostmask)

	switch action {
	case "get":
		// Session lekérése
		bm.handleGetSession(conn, botName, hostmask, channel)

	default:
		log.Printf("⚠️ Ismeretlen session action: %s", action)
	}
}
func (bm *BotManagerPlugin) handleGetSession(conn net.Conn, botName, hostmask, channel string) {
	log.Printf("🔐 Get session for %s (hostmask: %s)", botName, hostmask)

	var hasSession bool
	var username string

	if session, exists := bm.getSession(botName, hostmask); exists {
		hasSession = true
		username = session.Username
	} else if u, _ := bm.identity(botName, "", hostmask); u != "" {
		hasSession = true
		username = u
	}

	// ✅ VÁLASZ KÜLDÉSE A SLAVE BOTNAK
	responseMsg := map[string]interface{}{
		"type":     "session",
		"action":   "get_response",
		"bot_name": botName,
		"hostmask": hostmask,
		"channel":  channel,
		"data": map[string]interface{}{
			"has_session": hasSession,
			"username":    username,
			"logged_in":   hasSession,
		},
	}

	data, err := json.Marshal(responseMsg)
	if err != nil {
		log.Printf("❌ Session response JSON marshal hiba: %v", err)
		return
	}

	data = append(data, '\n')
	_, err = bm.writeConn(conn, data)
	if err != nil {
		log.Printf("❌ Session response küldési hiba (%s): %v", botName, err)
	} else {
		log.Printf("📤 Session response sent to %s: has_session=%v", botName, hasSession)
	}
}

// command.go - helyettesítsd a handleSlaveUptimeCommand függvényt ezzel:

func (bm *BotManagerPlugin) handleSlaveUptimeCommand(botName, channel, user, hostmask string) {
	bm.mutex.RLock()
	slave, exists := bm.slaves[botName]
	bm.mutex.RUnlock()

	if !exists {
		log.Printf("❌ Unknown slave bot: %s", botName)
		bm.sendUserReply(botName, channel, user, hostmask, "❌ Ismeretlen slave bot")
		return
	}

	// 1. SLAVE UPTIME
	slaveUptime := time.Since(slave.StartedAt).Round(time.Second)
	socketStatus := "❌"
	if slave.Conn != nil {
		socketStatus = "✅"
	}

	// 2. MASTER UPTIME (kérdezzük az UptimePlugin-től)
	// Ehhez a master startTime-ja kell, ami az UptimePlugin-ben van
	// Egyszerűsítés: a master uptime-ja az BotManager startTime-ja
	masterUptime := time.Since(bm.startTime).Round(time.Second)

	// 3. SLAVE RAM HASZNÁLAT (kérdezzük a slave processztől)
	slaveRAM := bm.getSlaveRAMUsage(slave.PID)

	// 4. SLAVE PID ÉS PATH
	slavePID := slave.PID
	slavePath := bm.getSlavePath(slave.PID)

	// Sorok
	line1 := fmt.Sprintf("🤖 Slave Bot: %s", botName)
	line2 := fmt.Sprintf("🕒 Slave Uptime: %s | 🔌 Socket: %s", slaveUptime, socketStatus)
	line3 := fmt.Sprintf("👑 Master: ✅ Online | 🕒 Uptime: %s", masterUptime)
	line4 := fmt.Sprintf("📊 RAM: %s | 🔢 PID: %d", slaveRAM, slavePID)
	line5 := fmt.Sprintf("📍 Path: %s", slavePath)

	// Küldés
	fullResponse := fmt.Sprintf("%s\n%s\n%s\n%s\n%s",
		line1, line2, line3, line4, line5)

	_, replyMode := bm.resolveReplyContext(botName, user, hostmask)
	bm.sendMultiLineResponseMode(botName, channel, user, replyMode, fullResponse)
}

// Helper függvények:
func (bm *BotManagerPlugin) getSlaveRAMUsage(pid int) string {
	if pid <= 0 {
		return "unknown"
	}

	// Linux: /proc/[pid]/statm
	statmPath := fmt.Sprintf("/proc/%d/statm", pid)
	data, err := os.ReadFile(statmPath)
	if err != nil {
		return "unknown"
	}

	fields := strings.Fields(string(data))
	if len(fields) < 2 {
		return "unknown"
	}

	// page size * pages (általában 4096 bytes/page)
	pages, _ := strconv.ParseInt(fields[1], 10, 64)
	ramKB := (pages * 4) // 4KB per page

	return fmt.Sprintf("%dKB", ramKB)
}

func (bm *BotManagerPlugin) getSlavePath(pid int) string {
	if pid <= 0 {
		return "unknown"
	}

	procPath := fmt.Sprintf("/proc/%d/exe", pid)
	path, err := os.Readlink(procPath)
	if err != nil {
		return "unknown"
	}

	return path
}

// sendMultiLineResponse is the legacy channel path; user command replies
// use sendMultiLineResponseMode.
func (bm *BotManagerPlugin) sendMultiLineResponse(botName, channel, user, response string) {
	bm.sendMultiLineResponseMode(botName, channel, user, "channel", response)
}
