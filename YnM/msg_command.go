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

package YnM

import (
	"fmt"
	"strings"

	"git.ynm.hu/markus/YnM-Go/YnMIrC"
	"git.ynm.hu/markus/YnM-Go/YnMLang"
)

// Owner-only !msg and the IRC channel form of !join (Márkus,
// 2026-12-30). Both work in a channel and in private, with every
// prefix (!msg / -msg / .msg / "Botnick msg" / bare "msg" in DM);
// prepareMainMessage has already normalized the text to canonical
// "!cmd ..." form by the time these handlers run.
//
// !msg <nick> <text>: the bot sends <text> as a private IRC message
// to <nick>. The text is never logged. From a slave network the
// botmanager intercepts the command and sends it from the slave
// nick on that network, so it must never reach this handler with
// OriginBot set; from WhatsApp the owner command is sent from the
// main IRC bot (documented behaviour). Discord has no resolved
// owner identity here, so it is denied.
//
// !join #channel [key]: the main bot joins that IRC channel (and
// remembers it, like addchan). The WhatsApp join-request form
// (!join list/approve/reject/status, admin/owner) is unchanged and
// still handled by the whatsapp plugin; only the #-channel form is
// intercepted here, and it is owner-only.

// redactSensitiveCommand hides the body of !msg (and login
// credentials) from every log, in every prefix/nick-addressed/
// bare form. The command name itself may be logged.
func redactSensitiveCommand(text string) string {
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
	case "apitoken":
		return "!apitoken ***"
	case "meghivo", "meghívó", "invite":
		return "!meghivo ***"
	case "register", "cs":
		return "!" + cmd + " ***"
	case "login", "setpass", "chgpass", "owner", "forgetpass":
		return cmd + " ***"
	}
	return text
}

func msgLangNick(msg YnMIrC.Message) string {
	if msg.Account != "" {
		return msg.Account
	}
	return msg.Nick
}

func msgPick(msg YnMIrC.Message, hu, ro, en, ru string, de ...string) string {
	return YnMLang.PickForNick(msgLangNick(msg), hu, ro, en, ru, de...)
}

// parseMsgCommand splits canonical "!msg <nick> <text>".
// ok=false means usage error (missing nick or text, or a target
// that is not a plain nick).
func parseMsgCommand(text string) (target, body string, ok bool) {
	fields := strings.Fields(strings.TrimSpace(text))
	if len(fields) < 3 || mainCommandName(text) != "msg" {
		return "", "", false
	}
	target = fields[1]
	if !validMsgTarget(target) {
		return "", "", false
	}
	// Body is everything after "!msg <nick>", preserving spacing
	// inside the text; CR/LF are flattened so a multi-line
	// WhatsApp text can never inject a raw IRC line.
	rest := strings.TrimSpace(text)
	rest = strings.TrimSpace(rest[len(fields[0]):])
	rest = strings.TrimSpace(rest[len(target):])
	body = strings.NewReplacer("\r", " ", "\n", " ").Replace(rest)
	body = strings.TrimSpace(body)
	if body == "" {
		return "", "", false
	}
	return target, body, true
}

func validMsgTarget(target string) bool {
	if target == "" || len(target) > 64 {
		return false
	}
	if strings.HasPrefix(target, "#") || strings.HasPrefix(target, "&") ||
		strings.HasPrefix(target, ":") || strings.HasPrefix(target, "+") ||
		strings.HasPrefix(target, "!") {
		return false
	}
	for _, r := range target {
		if r <= ' ' || r == ',' || r == '\x7f' {
			return false
		}
	}
	return true
}

// handleMsgCommand runs !msg. send delivers the private message on
// the correct connection (main IRC here); it is a parameter so the
// owner/usage rules are unit-testable without a live client.
func handleMsgCommand(msg YnMIrC.Message, send func(target, text string)) string {
	if !msg.HasEffectiveLevel || msg.EffectiveLevel < 4 {
		return msgPick(msg,
			"⛔ !msg: csak owner használhatja.",
			"⛔ !msg: doar ownerul îl poate folosi.",
			"⛔ !msg: only the owner can use this.",
			"⛔ !msg: только владелец может это использовать.", "⛔ !msg: nur der Eigentümer kann das verwenden.")
	}
	target, body, ok := parseMsgCommand(msg.Text)
	if !ok {
		return msgPick(msg,
			"Használat: !msg <nick> <szöveg>",
			"Utilizare: !msg <nick> <text>",
			"Usage: !msg <nick> <text>",
			"Использование: !msg <ник> <текст>", "Verwendung: !msg <nick> <Text>")
	}
	if send == nil {
		return msgPick(msg,
			"⛔ !msg: az IRC kapcsolat nem elérhető.",
			"⛔ !msg: conexiunea IRC nu este disponibilă.",
			"⛔ !msg: the IRC connection is not available.",
			"⛔ !msg: соединение IRC недоступно.", "⛔ !msg: die IRC-Verbindung ist nicht verfügbar.")
	}
	send(target, body)
	return fmt.Sprintf(msgPick(msg,
		"✉️ Üzenet elküldve %s részére.",
		"✉️ Mesaj trimis către %s.",
		"✉️ Message sent to %s.",
		"✉️ Сообщение отправлено %s.", "✉️ Nachricht an %s gesendet."), target)
}

// joinChannelArg returns the #channel (and optional key) of the
// IRC form "!join #channel [key]", or "" for the WhatsApp
// join-request forms.
func joinChannelArg(text string) (channel, key string) {
	fields := strings.Fields(strings.TrimSpace(text))
	if len(fields) < 2 || mainCommandName(text) != "join" {
		return "", ""
	}
	if !validChannelName(fields[1]) {
		return "", ""
	}
	if len(fields) >= 3 {
		key = fields[2]
	}
	return fields[1], key
}

func validChannelName(name string) bool {
	if len(name) < 2 || len(name) > 64 {
		return false
	}
	if name[0] != '#' && name[0] != '&' {
		return false
	}
	for _, r := range name {
		if r <= ' ' || r == ',' || r == '\x7f' {
			return false
		}
	}
	return true
}

// explicitChannelArg is the first #channel argument of a command,
// used in DM to scope plugin activation and the permission level
// to the channel the command explicitly refers to.
func explicitChannelArg(text string) string {
	fields := strings.Fields(strings.TrimSpace(text))
	if len(fields) < 2 {
		return ""
	}
	if validChannelName(fields[1]) {
		return fields[1]
	}
	return ""
}

// handleJoinChannelCommand runs "!join #channel [key]" on the main
// bot. join performs the actual JOIN; remember persists the
// channel (may be nil). Owner-only, stricter than the admin-level
// WhatsApp join-request form.
func handleJoinChannelCommand(msg YnMIrC.Message, alreadyIn bool, join func(channel, key string), remember func(channel string) error) string {
	channel, key := joinChannelArg(msg.Text)
	if channel == "" {
		return ""
	}
	if !msg.HasEffectiveLevel || msg.EffectiveLevel < 4 {
		return msgPick(msg,
			"⛔ !join #csatorna: csak owner használhatja.",
			"⛔ !join #canal: doar ownerul îl poate folosi.",
			"⛔ !join #channel: only the owner can use this.",
			"⛔ !join #канал: только владелец может это использовать.", "⛔ !join #channel: nur der Eigentümer kann das verwenden.")
	}
	if alreadyIn {
		return fmt.Sprintf(msgPick(msg,
			"ℹ️ Már bent vagyok a(z) %s csatornában.",
			"ℹ️ Sunt deja în canalul %s.",
			"ℹ️ I am already in %s.",
			"ℹ️ Я уже в канале %s.", "ℹ️ Ich bin bereits in %s."), channel)
	}
	if join == nil {
		return msgPick(msg,
			"⛔ !join: az IRC kapcsolat nem elérhető.",
			"⛔ !join: conexiunea IRC nu este disponibilă.",
			"⛔ !join: the IRC connection is not available.",
			"⛔ !join: соединение IRC недоступно.", "⛔ !join: die IRC-Verbindung ist nicht verfügbar.")
	}
	join(channel, key)
	if remember != nil {
		_ = remember(channel)
	}
	return fmt.Sprintf(msgPick(msg,
		"✅ Belépek a(z) %s csatornába.",
		"✅ Intru în canalul %s.",
		"✅ Joining %s.",
		"✅ Вхожу в канал %s.", "✅ Betrete %s."), channel)
}

// interceptOwnerCommand handles !msg and !join #channel before the
// plugin chain, so no plugin can double-handle them and the reply
// route capture never swallows the outgoing private message.
// handled=false lets normal dispatch continue.
func (pm *PluginManager) interceptOwnerCommand(msg YnMIrC.Message) (string, bool) {
	if isChanServCommand(mainCommandName(msg.Text)) {
		if msg.OriginBot != "" {
			// Slave-origin !register/!cs is handled by the
			// botmanager on that network (ChanServ there).
			return csPick(msg,
				"⛔ Slave hálózatról nem küldhető a fő botról.",
				"⛔ Nu se poate trimite de pe botul principal pentru o rețea slave.",
				"⛔ Cannot send from the main bot for a slave network.",
				"⛔ Нельзя отправить с основного бота для slave-сети.",
				"⛔ Kann vom Haupt-Bot aus nicht für ein Slave-Netzwerk senden."), true
		}
		return pm.handleChanServCommand(msg), true
	}
	if isInviteCommand(mainCommandName(msg.Text)) {
		if msg.OriginBot != "" {
			// Slave-origin !meghivo is handled by the botmanager on
			// that network (nick target must leave from the slave).
			return invitePick(msg,
				"⛔ !meghivo: slave hálózatról nem küldhető a fő botról.",
				"⛔ !meghivo: de pe rețeaua slave nu se trimite de pe botul principal.",
				"⛔ !meghivo: cannot send from the main bot for a slave network.",
				"⛔ !meghivo: нельзя отправить с основного бота для slave-сети.",
				"⛔ !meghivo: kann vom Haupt-Bot aus nicht für ein Slave-Netzwerk senden."), true
		}
		return pm.handleInviteCommand(msg), true
	}
	switch mainCommandName(msg.Text) {
	case "msg":
		if msg.OriginBot != "" {
			// Slave-origin !msg is sent by the botmanager from the
			// slave nick; reaching here would send on the wrong
			// network, so refuse instead of leaking to main IRC.
			return msgPick(msg,
				"⛔ !msg: slave hálózatról nem küldhető a fő botról.",
				"⛔ !msg: de pe rețeaua slave nu se trimite de pe botul principal.",
				"⛔ !msg: cannot send from the main bot for a slave network.",
				"⛔ !msg: нельзя отправить с основного бота для slave-сети.", "⛔ !msg: kann vom Haupt-Bot aus nicht für ein Slave-Netzwerk senden."), true
		}
		var send func(target, text string)
		if pm.client != nil {
			// Direct: bypass reply-route capture and the WhatsApp
			// outgoing relay (private target never relays anyway).
			send = pm.client.SendMessageDirect
		}
		return handleMsgCommand(msg, send), true
	case "join":
		if channel, _ := joinChannelArg(msg.Text); channel != "" {
			if msg.OriginBot != "" {
				return msgPick(msg,
					"⛔ !join #csatorna: slave hálózatról nem küldhető a fő botról.",
					"⛔ !join #canal: de pe rețeaua slave nu se trimite de pe botul principal.",
					"⛔ !join #channel: cannot join from the main bot for a slave network.",
					"⛔ !join #канал: нельзя войти с основного бота для slave-сети.", "⛔ !join #channel: kann vom Haupt-Bot aus nicht für ein Slave-Netzwerk beitreten."), true
			}
			alreadyIn := false
			var join func(channel, key string)
			if pm.client != nil {
				for _, ch := range pm.client.GetChannels() {
					if strings.EqualFold(ch, channel) {
						alreadyIn = true
					}
				}
				join = func(channel, key string) {
					if key != "" {
						pm.client.SendRaw("JOIN " + channel + " " + key)
					} else {
						pm.client.Join(channel)
					}
				}
			}
			var remember func(channel string) error
			if pm.adminDB != nil {
				remember = func(channel string) error {
					if pm.adminDB.ChannelExists(channel) {
						return nil
					}
					host := msg.Hostmask
					if host == "" {
						host = msg.Sender
					}
					return pm.adminDB.AddChannel(strings.ToLower(channel), msg.Nick, host, host)
				}
			}
			return handleJoinChannelCommand(msg, alreadyIn, join, remember), true
		}
	}
	return "", false
}
