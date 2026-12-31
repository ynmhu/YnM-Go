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
	"strings"
	"time"

	"git.ynm.hu/markus/YnM-Go/YnMIrC"
	"git.ynm.hu/markus/YnM-Go/YnMLang"
	"git.ynm.hu/markus/YnM-Go/internal/chanserv"
)

// Owner-only !register chan / !cs from a slave network (Márkus,
// 2026-12-31): the slave registers the channel with ChanServ/X
// under its own account and forwards allowlisted service
// commands on that network. The socket gate has already
// enforced owner level + 24h owner confirmation; re-checked
// here. Replies are always private; the service answer is
// forwarded privately to the owner. Passwords are never typed
// by the owner, logged, or shown in a channel.

func isSlaveChanServCommand(cmd string) bool {
	return cmd == "register" || cmd == "cs"
}

func (bm *BotManagerPlugin) slaveChanServKind(botName string) (chanserv.Kind, SlaveConfig) {
	var cfg SlaveConfig
	if bm.config != nil {
		bm.mutex.RLock()
		cfg = bm.config.Slaves[botName]
		bm.mutex.RUnlock()
	}
	return chanserv.Detect(cfg.Server, cfg.Network, botName), cfg
}

func (bm *BotManagerPlugin) sendChanServToSlave(botName, service, text string) {
	bm.sendCommandToSlave(botName, map[string]interface{}{
		"type": "command", "action": "chanserv", "bot_name": botName,
		"channel": service, "message": text,
	})
}

func (bm *BotManagerPlugin) handleSlaveChanServCommand(botName, channel, user, hostmask, message string) {
	langNick := bm.slaveLangNick(botName, user, hostmask)
	pick := func(hu, ro, en, ru string, de ...string) string {
		return YnMLang.PickForNick(langNick, hu, ro, en, ru, de...)
	}
	reply := func(text string) {
		bm.sendReplyToSlaveMode(botName, channel, user, YnMIrC.ReplyModePrivate, text)
	}
	if !bm.hasLevel(botName, user, hostmask, channel, 4) &&
		!bm.hasLevel(botName, user, hostmask, "", 4) {
		reply(pick(
			"⛔ Csak owner használhatja ezt a parancsot.",
			"⛔ Doar ownerul poate folosi această comandă.",
			"⛔ Only the owner can use this command.",
			"⛔ Только владелец может использовать эту команду.",
			"⛔ Nur der Eigentümer kann diesen Befehl verwenden."))
		return
	}
	kind, cfg := bm.slaveChanServKind(botName)
	current := ""
	if strings.HasPrefix(channel, "#") || strings.HasPrefix(channel, "&") {
		current = channel
	}
	cmd := parseCommand(message)
	if cmd == "register" {
		bm.handleSlaveRegisterChan(botName, channel, user, message, kind, cfg, current, pick, reply)
		return
	}
	bm.handleSlaveCSForward(botName, user, message, kind, current, pick, reply)
}

func (bm *BotManagerPlugin) handleSlaveRegisterChan(botName, channel, user, message string, kind chanserv.Kind, cfg SlaveConfig, current string, pick func(string, string, string, string, ...string) string, reply func(string)) {
	target := chanserv.ParseRegisterArgs(message, current)
	if target == "" {
		reply(pick(
			"Használat: !register chan (ebben a szobában) vagy !register chan #csatorna",
			"Utilizare: !register chan (în această cameră) sau !register chan #canal",
			"Usage: !register chan (in this room) or !register chan #channel",
			"Использование: !register chan (в этой комнате) или !register chan #канал",
			"Verwendung: !register chan (in diesem Raum) oder !register chan #channel"))
		return
	}
	if kind == chanserv.KindUndernet {
		reply(pick(
			"⛔ Underneten X nem tud csatornát regisztrálni IRC-n, az csak a CService weboldalon megy. !cs parancsokkal tudok X-et kezelni.",
			"⛔ Pe Undernet X nu poate înregistra canale prin IRC, doar pe site-ul CService. Pot gestiona X cu !cs.",
			"⛔ On Undernet, X cannot register channels over IRC, only via the CService website. I can manage X with !cs.",
			"⛔ На Undernet X не может регистрировать каналы через IRC, только на сайте CService. Управлять X можно через !cs.",
			"⛔ Auf Undernet kann X keine Channels über IRC registrieren, nur über die CService-Website. X verwalte ich mit !cs."))
		return
	}
	password := ""
	if kind.NeedsPassword() {
		network := cfg.Network
		if network == "" {
			network = cfg.Server
		}
		pw, err := chanserv.ChannelPassword(network, target)
		if err != nil {
			reply(pick(
				"🔴 A csatornajelszó tárolása sikertelen, nem regisztráltam.",
				"🔴 Stocarea parolei canalului a eșuat, nu am înregistrat.",
				"🔴 Storing the channel password failed, not registered.",
				"🔴 Не удалось сохранить пароль канала, регистрация не выполнена.",
				"🔴 Speichern des Channel-Passworts fehlgeschlagen, nicht registriert."))
			return
		}
		password = pw
	}
	text := chanserv.RegisterText(kind, target, password)
	chanserv.ExpectReply(botName, user, target, time.Now(), bm.chanServSummarySender(botName))
	// Join first when the slave is not in the channel yet, then
	// register after a short wait (ChanServ wants the bot in
	// the room, usually with op).
	known := false
	for _, ch := range cfg.Channels {
		if strings.EqualFold(ch.Name, target) {
			known = true
		}
	}
	if !known && !strings.EqualFold(current, target) {
		bm.sendCommandToSlave(botName, map[string]interface{}{
			"type": "command", "action": "join", "bot_name": botName,
			"channel": target, "user": user, "message": "",
		})
		go func() {
			time.Sleep(3 * time.Second)
			bm.sendChanServToSlave(botName, kind.ServiceNick(), text)
		}()
		reply(fmt.Sprintf(pick(
			"📝 Belépek a(z) %s szobába és regisztrálom magamnak ChanServnél (%s). A ChanServ válaszát privátban küldöm.",
			"📝 Intru în %s și înregistrez canalul la ChanServ (%s). Răspunsul ChanServ îl trimit în privat.",
			"📝 Joining %s and registering it with ChanServ (%s) under my account. I will forward ChanServ's answer privately.",
			"📝 Вхожу в %s и регистрирую канал у ChanServ (%s) на свой аккаунт. Ответ ChanServ перешлю лично.",
			"📝 Betrete %s und registriere den Channel bei ChanServ (%s) auf mein Konto. Die ChanServ-Antwort sende ich privat."),
			target, kind.ServiceNick()))
		return
	}
	bm.sendChanServToSlave(botName, kind.ServiceNick(), text)
	reply(fmt.Sprintf(pick(
		"📝 Regisztrálom a(z) %s szobát magamnak ChanServnél (%s). A ChanServ válaszát privátban küldöm.",
		"📝 Înregistrez canalul %s la ChanServ (%s). Răspunsul ChanServ îl trimit în privat.",
		"📝 Registering %s with ChanServ (%s) under my account. I will forward ChanServ's answer privately.",
		"📝 Регистрирую канал %s у ChanServ (%s) на свой аккаунт. Ответ ChanServ перешлю лично.",
		"📝 Registriere %s bei ChanServ (%s) auf mein Konto. Die ChanServ-Antwort sende ich privat."),
		target, kind.ServiceNick()))
}

func (bm *BotManagerPlugin) handleSlaveCSForward(botName, user, message string, kind chanserv.Kind, current string, pick func(string, string, string, string, ...string) string, reply func(string)) {
	fields := strings.Fields(strings.TrimSpace(message))
	args := ""
	if len(fields) > 1 {
		args = strings.Join(fields[1:], " ")
	}
	req, why := chanserv.ValidateCS(kind, args, current)
	switch why {
	case "password":
		reply(pick(
			"⛔ Jelszót nem küldök ChanServnek és nem is kérhetsz rajtam keresztül. Regisztráláshoz: !register chan",
			"⛔ Nu trimit parole către ChanServ și nu le poți cere prin mine. Pentru înregistrare: !register chan",
			"⛔ I do not send passwords to ChanServ and you cannot ask for them through me. To register: !register chan",
			"⛔ Я не отправляю пароли ChanServ и через меня их нельзя запросить. Для регистрации: !register chan",
			"⛔ Ich sende keine Passwörter an ChanServ und du kannst sie nicht über mich anfordern. Zum Registrieren: !register chan"))
		return
	case "notallowed":
		reply(pick(
			"⛔ Ez a ChanServ parancs nincs engedélyezve. Engedélyezett: info, set, access, flags, akick, op, voice, topic, mode, invite, unban, entrymsg, successor, drop/transfer kóddal.",
			"⛔ Această comandă ChanServ nu este permisă. Permise: info, set, access, flags, akick, op, voice, topic, mode, invite, unban, entrymsg, successor, drop/transfer cu cod.",
			"⛔ This ChanServ command is not allowed. Allowed: info, set, access, flags, akick, op, voice, topic, mode, invite, unban, entrymsg, successor, drop/transfer with a code.",
			"⛔ Эта команда ChanServ не разрешена. Разрешено: info, set, access, flags, akick, op, voice, topic, mode, invite, unban, entrymsg, successor, drop/transfer с кодом.",
			"⛔ Dieser ChanServ-Befehl ist nicht erlaubt. Erlaubt: info, set, access, flags, akick, op, voice, topic, mode, invite, unban, entrymsg, successor, drop/transfer mit Code."))
		return
	case "usage":
		reply(pick(
			"Használat: !cs <parancs> [argumentumok], pl. !cs info | !cs set #csatorna entrymsg Szia! | !cs access #csatorna list",
			"Utilizare: !cs <comandă> [argumente], ex. !cs info | !cs set #canal entrymsg Salut! | !cs access #canal list",
			"Usage: !cs <command> [arguments], e.g. !cs info | !cs set #channel entrymsg Hi! | !cs access #channel list",
			"Использование: !cs <команда> [аргументы], напр. !cs info | !cs set #канал entrymsg Привет! | !cs access #канал list",
			"Verwendung: !cs <Befehl> [Argumente], z. B. !cs info | !cs set #channel entrymsg Hallo! | !cs access #channel list"))
		return
	}
	if req.Dangerous {
		codeKey := botName + "|" + strings.ToLower(req.Args) + "|" + strings.ToLower(user)
		if req.Code == "" || !chanserv.CheckConfirmCode(codeKey, req.Code, time.Now()) {
			code := chanserv.NewConfirmCode(codeKey, time.Now())
			reply(fmt.Sprintf(pick(
				"⚠️ Veszélyes ChanServ parancs: %s. Megerősítéshez írd privátban 5 percen belül: !cs %s %s",
				"⚠️ Comandă ChanServ periculoasă: %s. Pentru confirmare scrie în privat în 5 minute: !cs %s %s",
				"⚠️ Dangerous ChanServ command: %s. To confirm, write privately within 5 minutes: !cs %s %s",
				"⚠️ Опасная команда ChanServ: %s. Для подтверждения напиши лично в течение 5 минут: !cs %s %s",
				"⚠️ Gefährlicher ChanServ-Befehl: %s. Zum Bestätigen privat innerhalb von 5 Minuten: !cs %s %s"),
				req.Args, req.Args, code))
			return
		}
	}
	channel := current
	for _, f := range strings.Fields(req.Args) {
		if chanserv.ValidChannel(f) {
			channel = f
			break
		}
	}
	chanserv.ExpectReply(botName, user, channel, time.Now(), bm.chanServSummarySender(botName))
	bm.sendChanServToSlave(botName, kind.ServiceNick(), req.Args)
	reply(fmt.Sprintf(pick(
		"📨 Elküldtem %s részére: %s — a választ privátban küldöm.",
		"📨 Trimis către %s: %s — răspunsul îl trimit în privat.",
		"📨 Sent to %s: %s — I will forward the answer privately.",
		"📨 Отправлено %s: %s — ответ перешлю лично.",
		"📨 An %s gesendet: %s — die Antwort sende ich privat."),
		kind.ServiceNick(), req.Args))
}

// chanServSummarySender delivers the one short ChanServ/X
// summary privately to the owner on that slave network.
func (bm *BotManagerPlugin) chanServSummarySender(botName string) func(string, string) {
	return func(requester, summary string) {
		if requester != "" {
			bm.sendReplyToSlaveMode(botName, requester, requester,
				YnMIrC.ReplyModePrivate, summary)
		}
	}
}

// forwardSlaveChanServReply: a private ChanServ/X answer on a
// slave network is collected for the summary. Returns true
// when consumed.
func (bm *BotManagerPlugin) forwardSlaveChanServReply(botName, channel, user, message string) bool {
	if !chanserv.IsServiceNick(user) {
		return false
	}
	if strings.HasPrefix(channel, "#") || strings.HasPrefix(channel, "&") {
		return false
	}
	// Collect, do not forward line by line (flood): one short
	// summary goes to the requester. Service private messages
	// are always consumed here, never dispatched as commands.
	chanserv.CollectReply(botName, user, message, time.Now())
	return true
}
