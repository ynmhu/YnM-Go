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

// Package ownerconfirm implements Márkus's owner confirmation
// (2026-12-30): host recognition alone is not enough for dangerous
// owner commands. The owner confirms user+password in private
// (!owner <user> <password>); the confirmation is valid 24 hours
// for that identity+transport, then the bot asks again. Passwords
// are never logged or relayed; a password typed in a channel/group
// revokes the confirmation and the owner is told to change it.
package ownerconfirm

import (
	"fmt"
	"strings"
	"time"

	"git.ynm.hu/markus/YnM-Go/YnMDb"
	"git.ynm.hu/markus/YnM-Go/YnMIrC"
	"git.ynm.hu/markus/YnM-Go/YnMLang"
	"git.ynm.hu/markus/YnM-Go/YnMModule"
)

// Dangerous owner commands that require a fresh (24h) user+pass
// confirmation on top of owner level. Read-only owner info
// (status/version/uptime/diskstatus...) is intentionally not here.
var dangerous = map[string]bool{
	// bot control / API / posting / private send
	"apitoken": true, "api": true, "die": true, "restart": true,
	"meghivo": true, "meghívó": true, "invite": true,
	"register": true, "cs": true,
	"reboot": true, "reload": true, "rebuild": true, "rehash": true,
	"update": true, "upgrade": true, "fb": true, "msg": true,
	// server / network tools
	"ssh": true, "nmap": true, "pinghost": true, "service": true,
	"monitor": true, "stopmonitor": true, "tconfig": true,
	// rights / channel control
	"add": true, "join": true, "cycle": true, "mode": true,
	"clearmode": true, "o": true, "op": true, "h": true,
	"halfop": true, "v": true, "voice": true, "t": true,
	"topic": true,
	// AI providers (own API keys / cost), debug and media admin
	"muse": true, "claude": true, "deepseek": true, "gpt": true,
	"gemini": true, "sessiondebug": true, "debugsession": true,
	"jfreset": true, "jfsuspend": true, "jfunsuspend": true,
	"mp3scan": true, "mp3debug": true, "testacoustid": true,
	"learn": true, "delora": true,
	"vicc_refresh": true, "vicc_test": true, "vicc_debug": true,
	"vicc_length": true,
}

// BotControl commands act on the bot process itself. In a channel
// they must be addressed to this bot's own nick, otherwise every
// bot in the channel would react (Docker bot restarted on
// "YnM-Beta restart", 2026-12-30).
var botControl = map[string]bool{
	"restart": true, "reboot": true, "die": true, "reload": true,
	"rebuild": true, "rehash": true, "update": true, "upgrade": true,
	"api": true, "apitoken": true,
}

func BotControl(cmd string) bool {
	return botControl[strings.ToLower(strings.TrimSpace(cmd))]
}

// Dangerous reports whether cmd needs owner confirmation.
func Dangerous(cmd string) bool {
	return dangerous[strings.ToLower(strings.TrimSpace(cmd))]
}

// Identity returns the transport and stable identity for a message.
// WhatsApp: phone identity; slave: bot name + host; main IRC: host.
// Only a hash of this is ever stored.
func Identity(msg YnMIrC.Message) (transport, identity string) {
	if msg.Source == "whatsapp" {
		id := msg.SourceID
		if id == "" {
			id = msg.Hostmask
		}
		return "whatsapp", id
	}
	host := msg.Hostmask
	if host == "" {
		host = msg.Sender
	}
	identity = YnMModule.SimplifyHostmask(host)
	if msg.OriginBot != "" {
		return "slave:" + strings.ToLower(msg.OriginBot), identity
	}
	return "irc", identity
}

// Account resolves the central account for a message (resolved
// account first, then host lookup; nick alone is not trusted).
func Account(db *YnMDb.AdminDB, msg YnMIrC.Message) string {
	if msg.Account != "" {
		return msg.Account
	}
	if db == nil {
		return ""
	}
	_, identity := Identity(msg)
	if msg.Source == "whatsapp" && msg.SourceID != "" {
		identity = "*!*@" + msg.SourceID + ".whatsapp"
	}
	if info, err := db.GetUserInfoByHost(identity); err == nil && info != nil {
		return info.Nick
	}
	return ""
}

// Confirmed reports a valid 24h confirmation for this message.
func Confirmed(db *YnMDb.AdminDB, msg YnMIrC.Message, now time.Time) bool {
	if db == nil {
		return false
	}
	account := Account(db, msg)
	if account == "" {
		return false
	}
	transport, identity := Identity(msg)
	return db.IsOwnerConfirmed(transport, identity, account, now)
}

// Prompt is the private instruction shown when confirmation is due.
func Prompt(msg YnMIrC.Message, cmd string) string {
	nick := msg.Nick
	if msg.Account != "" {
		nick = msg.Account
	}
	return YnMLang.PickForNick(nick,
		fmt.Sprintf("🔐 !%s veszélyes owner parancs. Te vagy az owner? Erősítsd meg PRIVÁTBA user + jelszóval: !owner <user> <jelszó> — 24 óráig érvényes, utána újra kérdezem.", cmd),
		fmt.Sprintf("🔐 !%s este comandă owner periculoasă. Ești ownerul? Confirmă ÎN PRIVAT cu user + parolă: !owner <user> <parolă> — valabil 24 de ore.", cmd),
		fmt.Sprintf("🔐 !%s is a dangerous owner command. Are you the owner? Confirm PRIVATELY with user + password: !owner <user> <password> — valid for 24 hours.", cmd),
		fmt.Sprintf("🔐 !%s — опасная команда владельца. Ты владелец? Подтверди ЛИЧНО user + пароль: !owner <user> <пароль> — действует 24 часа.", cmd), fmt.Sprintf("🔐 !%s ist ein gefährlicher Owner-Befehl. Bist du der Owner? Bestätige PRIVAT mit Benutzer + Passwort: !owner <user> <password> — gültig für 24 Stunden.", cmd))
}

func isChannel(channel string) bool {
	return strings.HasPrefix(channel, "#") || strings.HasPrefix(channel, "&") ||
		strings.HasSuffix(channel, "@g.us")
}

// InChannel reports a public channel/group message (exported for gates).
func InChannel(msg YnMIrC.Message) bool { return isChannel(msg.Channel) }

// HandleConfirm runs !owner <user> <password>. Caller has already
// checked owner level (host-recognized) where applicable; the
// password is verified against the named owner account, which must
// match the host-resolved account when one is known.
func HandleConfirm(db *YnMDb.AdminDB, msg YnMIrC.Message, now time.Time) string {
	nick := msg.Nick
	if msg.Account != "" {
		nick = msg.Account
	}
	pick := func(hu, ro, en, ru string, de ...string) string {
		return YnMLang.PickForNick(nick, hu, ro, en, ru, de...)
	}
	transport, identity := Identity(msg)
	account := Account(db, msg)

	fields := strings.Fields(strings.TrimSpace(msg.Text))
	// fields[0] is the command; user+pass follow. A password may
	// contain spaces only if it was set that way elsewhere; here
	// everything after the user is the password.
	var user, pass string
	if len(fields) >= 3 {
		user = fields[1]
		pass = strings.Join(fields[2:], " ")
	}

	if isChannel(msg.Channel) {
		// Password exposed in a channel/group: revoke EVERY
		// confirmation on every identity+transport and warn.
		// The password itself is never logged or echoed.
		_, _ = db.RevokeAllOwnerConfirmations()
		return pick(
			"⛔ Jelszót csatornába/csoportba írtál — minden megerősítés érvénytelenítve. Cseréld le a jelszavad privátban: chgpass <régi> <új> (email kódot küldök). Megerősítés csak privátban: !owner <user> <jelszó>",
			"⛔ Ai scris parola în canal/grup — toate confirmările au fost invalidate. Schimbă parola în privat: chgpass <veche> <nouă> (trimit cod pe e-mail). Confirmare doar în privat: !owner <user> <parolă>",
			"⛔ You typed the password in a channel/group — ALL confirmations revoked. Change your password privately: chgpass <old> <new> (I mail a code). Confirmation is private only: !owner <user> <password>",
			"⛔ Пароль написан в канал/группу — все подтверждения аннулированы. Смени пароль лично: chgpass <старый> <новый> (пришлю код на e-mail). Подтверждение только лично: !owner <user> <пароль>", "⛔ Du hast das Passwort in einen Kanal/eine Gruppe geschrieben — ALLE Bestätigungen widerrufen. Ändere dein Passwort privat: chgpass <alt> <neu> (ich sende einen Code per E-Mail). Bestätigung nur privat: !owner <user> <Passwort>")
	}
	if user == "" || pass == "" {
		return pick(
			"🔐 Használat privátban: !owner <user> <jelszó> — megerősítés 24 órára veszélyes owner parancsokhoz.",
			"🔐 Utilizare în privat: !owner <user> <parolă> — confirmare 24 de ore pentru comenzi owner periculoase.",
			"🔐 Usage privately: !owner <user> <password> — 24h confirmation for dangerous owner commands.",
			"🔐 Использование лично: !owner <user> <пароль> — подтверждение на 24 часа для опасных команд владельца.", "🔐 Verwendung privat: !owner <user> <Passwort> — 24h-Bestätigung für gefährliche Owner-Befehle.")
	}
	rateAccount := account
	if rateAccount == "" {
		rateAccount = user
	}
	if limited, wait := db.OwnerConfirmRateLimited(transport, identity, rateAccount, now); limited {
		mins := int(wait.Round(time.Minute).Minutes())
		if mins < 1 {
			mins = 1
		}
		return pick(
			fmt.Sprintf("⛔ Túl sok hibás megerősítés, várj kb. %d percet.", mins),
			fmt.Sprintf("⛔ Prea multe confirmări greșite, așteaptă aprox. %d minute.", mins),
			fmt.Sprintf("⛔ Too many failed confirmations, wait about %d minute(s).", mins),
			fmt.Sprintf("⛔ Слишком много неверных подтверждений, подожди примерно %d мин.", mins), fmt.Sprintf("⛔ Zu viele fehlgeschlagene Bestätigungen, warte etwa %d Minute(n).", mins))
	}
	fail := func() string {
		db.RecordOwnerConfirmFailure(transport, identity, rateAccount, now)
		return pick(
			"⛔ Hibás user vagy jelszó, megerősítés nem történt.",
			"⛔ User sau parolă greșită, confirmarea nu a reușit.",
			"⛔ Wrong user or password, not confirmed.",
			"⛔ Неверный user или пароль, не подтверждено.", "⛔ Falscher Benutzer oder falsches Passwort, nicht bestätigt.")
	}
	// The named user must be an owner account, and must match the
	// host-resolved account when the host is known.
	info, err := db.GetUserInfoByNick(user)
	if err != nil || info == nil || !strings.EqualFold(info.Role, "owner") {
		return fail()
	}
	if account != "" && !strings.EqualFold(account, info.Nick) {
		return fail()
	}
	valid, err := db.VerifyPassword(info.Nick, pass)
	if err != nil || !valid {
		return fail()
	}
	if err := db.SaveOwnerConfirmation(transport, identity, info.Nick, now); err != nil {
		return pick(
			"🔴 Megerősítés mentése sikertelen.",
			"🔴 Salvarea confirmării a eșuat.",
			"🔴 Saving the confirmation failed.",
			"🔴 Не удалось сохранить подтверждение.", "🔴 Speichern der Bestätigung fehlgeschlagen.")
	}
	return pick(
		"✅ Owner megerősítve 24 órára ezen az identitáson. Veszélyes parancsok most mennek, utána újra kérdezem.",
		"✅ Owner confirmat pentru 24 de ore pe această identitate. Comenzile periculoase merg acum.",
		"✅ Owner confirmed for 24 hours on this identity. Dangerous commands will run now; after that I ask again.",
		"✅ Владелец подтверждён на 24 часа для этой идентичности. Опасные команды теперь выполняются.", "✅ Owner für 24 Stunden für diese Identität bestätigt. Gefährliche Befehle laufen jetzt; danach frage ich erneut.")
}
