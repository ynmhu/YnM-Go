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
	"time"

	"git.ynm.hu/markus/YnM-Go/YnMIrC"
	"git.ynm.hu/markus/YnM-Go/internal/chanserv"
)

// Owner-only !register chan / !cs (Márkus, 2026-12-31): the bot
// registers the channel with ChanServ under its own account and
// forwards allowlisted ChanServ commands, so Márkus does not
// register rooms himself. Only the owner may use these; the
// denial gate has already enforced owner level + 24h owner
// confirmation (dangerous commands), re-checked here. Replies
// are always private; the ChanServ answer is forwarded
// privately to the owner. Passwords are never typed by the
// owner, logged, or shown in a channel.

func isChanServCommand(cmd string) bool {
	return cmd == "register" || cmd == "cs"
}

func csPick(msg YnMIrC.Message, hu, ro, en, ru string, de ...string) string {
	return msgPick(msg, hu, ro, en, ru, de...)
}

func (pm *PluginManager) mainChanServKind() chanserv.Kind {
	server := ""
	if pm.cfg != nil {
		server = pm.cfg.Server
		if pm.cfg.TLSServerName != "" {
			server = pm.cfg.TLSServerName
		}
	}
	return chanserv.Detect(server, "", pm.BotNick())
}

func (pm *PluginManager) handleChanServCommand(msg YnMIrC.Message) string {
	if !msg.HasEffectiveLevel || msg.EffectiveLevel < 4 {
		return csPick(msg,
			"⛔ Csak owner használhatja ezt a parancsot.",
			"⛔ Doar ownerul poate folosi această comandă.",
			"⛔ Only the owner can use this command.",
			"⛔ Только владелец может использовать эту команду.",
			"⛔ Nur der Eigentümer kann diesen Befehl verwenden.")
	}
	if pm.client == nil {
		return csPick(msg,
			"⛔ Az IRC kapcsolat nem elérhető.",
			"⛔ Conexiunea IRC nu este disponibilă.",
			"⛔ The IRC connection is not available.",
			"⛔ IRC-соединение недоступно.",
			"⛔ Die IRC-Verbindung ist nicht verfügbar.")
	}
	kind := pm.mainChanServKind()
	current := ""
	if strings.HasPrefix(msg.Channel, "#") || strings.HasPrefix(msg.Channel, "&") {
		current = msg.Channel
	}
	if mainCommandName(msg.Text) == "register" {
		return pm.handleRegisterChan(msg, kind, current)
	}
	return pm.handleCSForward(msg, kind, current, "main", msg.Nick,
		func(service, text string) {
			pm.client.SendMessageDirect(service, text)
		})
}

func (pm *PluginManager) handleRegisterChan(msg YnMIrC.Message, kind chanserv.Kind, current string) string {
	channel := chanserv.ParseRegisterArgs(msg.Text, current)
	if channel == "" {
		return csPick(msg,
			"Használat: !register chan (ebben a szobában) vagy !register chan #csatorna",
			"Utilizare: !register chan (în această cameră) sau !register chan #canal",
			"Usage: !register chan (in this room) or !register chan #channel",
			"Использование: !register chan (в этой комнате) или !register chan #канал",
			"Verwendung: !register chan (in diesem Raum) oder !register chan #channel")
	}
	if kind == chanserv.KindUndernet {
		return csPick(msg,
			"⛔ Underneten X nem tud csatornát regisztrálni IRC-n, az csak a CService weboldalon megy. !cs parancsokkal tudok X-et kezelni.",
			"⛔ Pe Undernet X nu poate înregistra canale prin IRC, doar pe site-ul CService. Pot gestiona X cu !cs.",
			"⛔ On Undernet, X cannot register channels over IRC, only via the CService website. I can manage X with !cs.",
			"⛔ На Undernet X не может регистрировать каналы через IRC, только на сайте CService. Управлять X можно через !cs.",
			"⛔ Auf Undernet kann X keine Channels über IRC registrieren, nur über die CService-Website. X verwalte ich mit !cs.")
	}
	password := ""
	if kind.NeedsPassword() {
		pw, err := chanserv.ChannelPassword("main", channel)
		if err != nil {
			return csPick(msg,
				"🔴 A csatornajelszó tárolása sikertelen, nem regisztráltam.",
				"🔴 Stocarea parolei canalului a eșuat, nu am înregistrat.",
				"🔴 Storing the channel password failed, not registered.",
				"🔴 Не удалось сохранить пароль канала, регистрация не выполнена.",
				"🔴 Speichern des Channel-Passworts fehlgeschlagen, nicht registriert.")
		}
		password = pw
	}
	text := chanserv.RegisterText(kind, channel, password)
	inChannel := false
	for _, ch := range pm.client.GetChannels() {
		if strings.EqualFold(ch, channel) {
			inChannel = true
		}
	}
	chanserv.ExpectReply("main", msg.Nick, channel, time.Now(), pm.sendChanServSummary)
	if !inChannel {
		pm.client.Join(channel)
		go func() {
			time.Sleep(3 * time.Second)
			pm.client.SendMessageDirect(kind.ServiceNick(), text)
		}()
		return fmt.Sprintf(csPick(msg,
			"📝 Belépek a(z) %s szobába és regisztrálom magamnak ChanServnél (%s). A ChanServ válaszát privátban küldöm.",
			"📝 Intru în %s și înregistrez canalul la ChanServ (%s). Răspunsul ChanServ îl trimit în privat.",
			"📝 Joining %s and registering it with ChanServ (%s) under my account. I will forward ChanServ's answer privately.",
			"📝 Вхожу в %s и регистрирую канал у ChanServ (%s) на свой аккаунт. Ответ ChanServ перешлю лично.",
			"📝 Betrete %s und registriere den Channel bei ChanServ (%s) auf mein Konto. Die ChanServ-Antwort sende ich privat."),
			channel, kind.ServiceNick())
	}
	pm.client.SendMessageDirect(kind.ServiceNick(), text)
	return fmt.Sprintf(csPick(msg,
		"📝 Regisztrálom a(z) %s szobát magamnak ChanServnél (%s). A ChanServ válaszát privátban küldöm.",
		"📝 Înregistrez canalul %s la ChanServ (%s). Răspunsul ChanServ îl trimit în privat.",
		"📝 Registering %s with ChanServ (%s) under my account. I will forward ChanServ's answer privately.",
		"📝 Регистрирую канал %s у ChanServ (%s) на свой аккаунт. Ответ ChanServ перешлю лично.",
		"📝 Registriere %s bei ChanServ (%s) auf mein Konto. Die ChanServ-Antwort sende ich privat."),
		channel, kind.ServiceNick())
}

// handleCSForward validates and forwards one !cs command.
// send delivers to the service nick on the right network.
func (pm *PluginManager) handleCSForward(msg YnMIrC.Message, kind chanserv.Kind, current, key, requester string, send func(service, text string)) string {
	fields := strings.Fields(strings.TrimSpace(msg.Text))
	args := ""
	if len(fields) > 1 {
		args = strings.Join(fields[1:], " ")
	}
	req, why := chanserv.ValidateCS(kind, args, current)
	switch why {
	case "password":
		return csPick(msg,
			"⛔ Jelszót nem küldök ChanServnek és nem is kérhetsz rajtam keresztül. Regisztráláshoz: !register chan",
			"⛔ Nu trimit parole către ChanServ și nu le poți cere prin mine. Pentru înregistrare: !register chan",
			"⛔ I do not send passwords to ChanServ and you cannot ask for them through me. To register: !register chan",
			"⛔ Я не отправляю пароли ChanServ и через меня их нельзя запросить. Для регистрации: !register chan",
			"⛔ Ich sende keine Passwörter an ChanServ und du kannst sie nicht über mich anfordern. Zum Registrieren: !register chan")
	case "notallowed":
		return csPick(msg,
			"⛔ Ez a ChanServ parancs nincs engedélyezve. Engedélyezett: info, set, access, flags, akick, op, voice, topic, mode, invite, unban, entrymsg, successor, drop/transfer kóddal.",
			"⛔ Această comandă ChanServ nu este permisă. Permise: info, set, access, flags, akick, op, voice, topic, mode, invite, unban, entrymsg, successor, drop/transfer cu cod.",
			"⛔ This ChanServ command is not allowed. Allowed: info, set, access, flags, akick, op, voice, topic, mode, invite, unban, entrymsg, successor, drop/transfer with a code.",
			"⛔ Эта команда ChanServ не разрешена. Разрешено: info, set, access, flags, akick, op, voice, topic, mode, invite, unban, entrymsg, successor, drop/transfer с кодом.",
			"⛔ Dieser ChanServ-Befehl ist nicht erlaubt. Erlaubt: info, set, access, flags, akick, op, voice, topic, mode, invite, unban, entrymsg, successor, drop/transfer mit Code.")
	case "usage":
		return csPick(msg,
			"Használat: !cs <parancs> [argumentumok], pl. !cs info | !cs set #csatorna entrymsg Szia! | !cs access #csatorna list",
			"Utilizare: !cs <comandă> [argumente], ex. !cs info | !cs set #canal entrymsg Salut! | !cs access #canal list",
			"Usage: !cs <command> [arguments], e.g. !cs info | !cs set #channel entrymsg Hi! | !cs access #channel list",
			"Использование: !cs <команда> [аргументы], напр. !cs info | !cs set #канал entrymsg Привет! | !cs access #канал list",
			"Verwendung: !cs <Befehl> [Argumente], z. B. !cs info | !cs set #channel entrymsg Hallo! | !cs access #channel list")
	}
	if req.Dangerous {
		codeKey := key + "|" + strings.ToLower(req.Args) + "|" + strings.ToLower(requester)
		if req.Code == "" || !chanserv.CheckConfirmCode(codeKey, req.Code, time.Now()) {
			code := chanserv.NewConfirmCode(codeKey, time.Now())
			return fmt.Sprintf(csPick(msg,
				"⚠️ Veszélyes ChanServ parancs: %s. Megerősítéshez írd privátban 5 percen belül: !cs %s %s",
				"⚠️ Comandă ChanServ periculoasă: %s. Pentru confirmare scrie în privat în 5 minute: !cs %s %s",
				"⚠️ Dangerous ChanServ command: %s. To confirm, write privately within 5 minutes: !cs %s %s",
				"⚠️ Опасная команда ChanServ: %s. Для подтверждения напиши лично в течение 5 минут: !cs %s %s",
				"⚠️ Gefährlicher ChanServ-Befehl: %s. Zum Bestätigen privat innerhalb von 5 Minuten: !cs %s %s"),
				req.Args, req.Args, code)
		}
	}
	channel := current
	for _, f := range strings.Fields(req.Args) {
		if chanserv.ValidChannel(f) {
			channel = f
			break
		}
	}
	chanserv.ExpectReply(key, requester, channel, time.Now(), pm.sendChanServSummary)
	send(kind.ServiceNick(), req.Args)
	return fmt.Sprintf(csPick(msg,
		"📨 Elküldtem %s részére: %s — a választ privátban küldöm.",
		"📨 Trimis către %s: %s — răspunsul îl trimit în privat.",
		"📨 Sent to %s: %s — I will forward the answer privately.",
		"📨 Отправлено %s: %s — ответ перешлю лично.",
		"📨 An %s gesendet: %s — die Antwort sende ich privat."),
		kind.ServiceNick(), req.Args)
}

// sendChanServSummary delivers the one short ChanServ/X
// summary privately to the owner who asked.
func (pm *PluginManager) sendChanServSummary(requester, summary string) {
	if pm.client != nil && requester != "" {
		pm.client.SendMessageDirect(requester, summary)
	}
}

// forwardChanServReply: a private ChanServ/X answer on the main
// network is collected for the summary. Returns true when the
// message was consumed.
func (pm *PluginManager) forwardChanServReply(msg YnMIrC.Message) bool {
	if msg.Source == "whatsapp" || !chanserv.IsServiceNick(msg.Nick) {
		return false
	}
	if strings.HasPrefix(msg.Channel, "#") || strings.HasPrefix(msg.Channel, "&") {
		return false
	}
	// Collect, do not forward line by line (flood): one short
	// summary goes to the requester. Service private messages
	// are always consumed here, never dispatched as commands.
	chanserv.CollectReply("main", msg.Nick, msg.Text, time.Now())
	return true
}
