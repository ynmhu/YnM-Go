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
	log.Printf("📤 Válasz átadva slave-nek [%s/%s/%s -> %s]: %s",
		botName, channel, replyMsg["reply_mode"], user, reply)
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
	if isBillCommand(text) {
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
		Account:   account,
		ReplyMode: mode,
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
	if isBillCommand(text) {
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
