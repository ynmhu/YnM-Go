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
	"log"
	"strings"
	"time"

	"git.ynm.hu/markus/YnM-Go/YnMIrC"
	"git.ynm.hu/markus/YnM-Go/YnMLang"
)

// resolveReplyContext returns the central account and its profile reply
// mode for a slave-network user. Guests get the default (private).
func (bm *BotManagerPlugin) resolveReplyContext(botName, user, hostmask string) (account, mode string) {
	mode = YnMIrC.DefaultReplyMode
	account, _ = bm.identity(botName, user, hostmask)
	if account != "" && bm.adminPlugin != nil && bm.adminPlugin.Db != nil {
		mode = bm.adminPlugin.Db.GetReplyModeByNick(account)
	}
	return account, YnMIrC.ReplyModeOrDefault(mode)
}

// sendReplyToSlaveMode hands one reply line to the slave bot, which writes
// it out on its own network in the given mode:
// private = PRIVMSG nick, notice = NOTICE nick, channel = PRIVMSG channel.
func (bm *BotManagerPlugin) sendReplyToSlaveMode(botName, channel, user, mode, reply string) {
	bm.mutex.RLock()
	slave, exists := bm.slaves[botName]
	bm.mutex.RUnlock()

	if !exists || slave.Conn == nil {
		log.Printf("⚠️ Nem lehet válaszolni: %s (nincs kapcsolat)", botName)
		return
	}

	replyMsg := map[string]string{
		"type":       "reply",
		"channel":    channel,
		"reply":      reply,
		"user":       user,
		"reply_mode": YnMIrC.ReplyModeOrDefault(mode),
	}
	data, err := json.Marshal(replyMsg)
	if err != nil {
		log.Printf("❌ Reply JSON marshal hiba: %v", err)
		return
	}
	if _, err = bm.writeConn(slave.Conn, append(data, '\n')); err != nil {
		log.Printf("❌ Reply küldési hiba (%s): %v", botName, err)
		slave.Conn.Close()
		slave.Conn = nil
		return
	}
	// !fb replies carry the post preview + confirmation code:
	// never write them to the log.
	logReply := reply
	if strings.Contains(reply, "Facebook előnézet") || strings.Contains(reply, "Facebook preview") {
		logReply = "!fb ***"
	}
	log.Printf("📤 Válasz átadva slave-nek [%s/%s/%s -> %s]: %s",
		botName, channel, replyMsg["reply_mode"], user, logReply)
}

// sendMultiLineResponseMode splits a response and hands every line to the
// slave in the user's reply mode.
func (bm *BotManagerPlugin) sendMultiLineResponseMode(botName, channel, user, mode, response string) {
	var lines []string
	if strings.Contains(response, "~~~") {
		lines = strings.Split(response, "~~~")
	} else {
		lines = strings.Split(response, "\n")
	}
	for i, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if i > 0 {
			time.Sleep(200 * time.Millisecond)
		}
		bm.sendReplyToSlaveMode(botName, channel, user, mode, line)
	}
}

// sendUserReply resolves the user's mode and sends one line through the slave.
func (bm *BotManagerPlugin) sendUserReply(botName, channel, user, hostmask, reply string) {
	_, mode := bm.resolveReplyContext(botName, user, hostmask)
	bm.sendReplyToSlaveMode(botName, channel, user, mode, reply)
}

// prepareSlaveMessage builds the plugin-dispatch message for slave-origin
// traffic, carrying origin, account, reply mode and the delayed-reply
// route back to this slave.
func (bm *BotManagerPlugin) prepareSlaveMessage(botName, channel, user, hostmask, text string, isCommand bool) YnMIrC.Message {
	account, mode := bm.resolveReplyContext(botName, user, hostmask)
	if isBillCommand(text) || parseCommand(text) == "msg" || parseCommand(text) == "fb" ||
		(!strings.HasPrefix(channel, "#") && !strings.HasPrefix(channel, "&")) {
		// Asked in private (or !msg/!fb): answered in private.
		mode = YnMIrC.ReplyModePrivate
	}
	msg := YnMIrC.Message{
		Nick:      user,
		Channel:   channel,
		Text:      text,
		Command:   "PRIVMSG",
		Sender:    hostmask,
		Hostmask:  hostmask,
		IsCommand: isCommand,
		OriginBot: botName,
		Network:   bm.slaveNetworkHost(botName),
		Account:   account,
		ReplyMode: mode,
	}
	username, _, lvl := bm.effectiveRole(botName, user, hostmask, channel)
	msg.EffectiveLevel = lvl
	msg.HasEffectiveLevel = true
	msg.Registered = username != "" || account != "" || lvl > 0
	if msg.Account == "" {
		msg.Account = username
	}
	if isCommand {
		msg.ReplyFunc = func(reply string) bool {
			bm.sendMultiLineResponseMode(botName, channel, user, mode, reply)
			return true
		}
	}
	return msg
}

// sendSlaveCommandResponse delivers a plugin response through the slave,
// with the channel announcement for multi-line help sent privately/by
// notice (the slave writes both, never the main bot).
func (bm *BotManagerPlugin) sendSlaveCommandResponse(botName, channel, user, hostmask, text, response string) {
	if response == "" {
		return
	}
	account, mode := bm.resolveReplyContext(botName, user, hostmask)
	if isBillCommand(text) || parseCommand(text) == "msg" || parseCommand(text) == "fb" ||
		(!strings.HasPrefix(channel, "#") && !strings.HasPrefix(channel, "&")) {
		mode = YnMIrC.ReplyModePrivate
	}
	isChannel := strings.HasPrefix(channel, "#") || strings.HasPrefix(channel, "&")
	if isChannel && parseCommand(text) == "help" && mode != YnMIrC.ReplyModeChannel &&
		strings.Contains(response, "\n") {
		lang := YnMLang.GlobalDefaultLang()
		if account != "" && bm.adminPlugin != nil && bm.adminPlugin.Db != nil {
			if info, err := bm.adminPlugin.Db.GetUserInfoByNick(account); err == nil && info != nil {
				lang = YnMLang.ResolveUserLang(user, info.Lang)
			}
		}
		key := YnMLang.MsgHelpSentPrivate
		if mode == YnMIrC.ReplyModeNotice {
			key = YnMLang.MsgHelpSentNotice
		}
		bm.sendReplyToSlaveMode(botName, channel, user, YnMIrC.ReplyModeChannel,
			YnMLang.T(lang, key, user, "!"))
	}
	bm.sendMultiLineResponseMode(botName, channel, user, mode, response)
}

// isBillCommand: számla parancsok slave hálózaton is mindig privátban
// válaszolnak, a felhasználó reply mode beállításától függetlenül.
func isBillCommand(text string) bool {
	fields := strings.Fields(strings.TrimSpace(text))
	if len(fields) == 0 {
		return false
	}
	cmd := strings.ToLower(strings.TrimPrefix(fields[0], "!"))
	switch cmd {
	case "szamla", "számla", "szamlak", "viz", "víz", "villany", "aram", "áram", "gaz", "gáz", "kesz", "kész":
		return true
	}
	return false
}

// slaveNetworkHost returns the public server host for stats scoping.
// Own-server slaves (LAN IP / ynm.hu) map to irc.ynm.hu so internal
// addresses never appear in public stats URLs.
func (bm *BotManagerPlugin) slaveNetworkHost(botName string) string {
	if bm.config != nil {
		if cfg, ok := bm.config.Slaves[botName]; ok {
			host := cfg.Server
			if host != "" && !YnMIrC.IsOwnServerHost(host) {
				return host
			}
			if host != "" {
				return "irc.ynm.hu"
			}
			return cfg.NetworkName(botName)
		}
	}
	return botName
}
