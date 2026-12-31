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

	"git.ynm.hu/markus/YnM-Go/YnMConfig"
	"git.ynm.hu/markus/YnM-Go/YnMIrC"
	"git.ynm.hu/markus/YnM-Go/YnMLang"
	"git.ynm.hu/markus/YnM-Go/internal/invite"
)

// Owner-only !meghivo from a slave network (Márkus, 2026-12-31):
// same forms as the main bot; a nick target is messaged privately
// from the slave nick on that network. The socket gate has already
// enforced owner level + 24h owner confirmation; re-checked here.
// Code/link and e-mail target are never logged; the owner reply
// always goes privately (sendUserReply private mode for this cmd
// via reply_mode.go).

var (
	slaveInviteCreate = invite.Create
	slaveInviteDelete = invite.Delete
	slaveInviteMail   = invite.SendInviteEmail
)

func isSlaveInviteCommand(cmd string) bool {
	switch cmd {
	case "meghivo", "meghívó", "invite":
		return true
	}
	return false
}

// slaveNickKnown: nick seen in any channel on this slave network,
// or a known bot account.
func (bm *BotManagerPlugin) slaveNickKnown(botName, nick string) bool {
	slavePresenceMu.Lock()
	for key, chans := range slavePresence {
		if !strings.HasPrefix(key, strings.ToLower(botName)+"|") {
			continue
		}
		for _, seen := range chans {
			if strings.EqualFold(seen, nick) {
				slavePresenceMu.Unlock()
				return true
			}
		}
	}
	slavePresenceMu.Unlock()
	if bm.adminPlugin != nil && bm.adminPlugin.Db != nil {
		if exists, err := bm.adminPlugin.Db.UserExists(nick); err == nil && exists {
			return true
		}
	}
	return false
}

func (bm *BotManagerPlugin) handleSlaveInviteCommand(botName, channel, user, hostmask, message string) {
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
			"⛔ !meghivo: csak owner használhatja.",
			"⛔ !meghivo: doar ownerul îl poate folosi.",
			"⛔ !meghivo: only the owner can use this.",
			"⛔ !meghivo: только владелец может это использовать.",
			"⛔ !meghivo: nur der Eigentümer kann das verwenden."))
		return
	}
	fields := strings.Fields(strings.TrimSpace(message))
	target := ""
	if len(fields) == 2 {
		target = fields[1]
	} else if len(fields) > 2 {
		reply(pick(
			"Használat: !meghivo | !meghivo <email> | !meghivo <nick>",
			"Utilizare: !meghivo | !meghivo <email> | !meghivo <nick>",
			"Usage: !meghivo | !meghivo <email> | !meghivo <nick>",
			"Использование: !meghivo | !meghivo <email> | !meghivo <ник>",
			"Verwendung: !meghivo | !meghivo <E-Mail> | !meghivo <Nick>"))
		return
	}
	isEmail := target != "" && strings.Contains(target, "@")
	if isEmail && !invite.ValidEmail(target) {
		reply(pick(
			"⛔ Hibás e-mail cím, meghívó nem készült.",
			"⛔ Adresă de e-mail greșită, nu s-a creat invitație.",
			"⛔ Invalid e-mail address, no invitation created.",
			"⛔ Неверный e-mail, приглашение не создано.",
			"⛔ Ungültige E-Mail-Adresse, keine Einladung erstellt."))
		return
	}
	if target != "" && !isEmail {
		if strings.HasPrefix(target, "#") || strings.HasPrefix(target, "&") ||
			strings.Contains(target, ",") || len(target) > 64 {
			reply(pick(
				"⛔ Hibás nick, meghívó nem készült.",
				"⛔ Nick greșit, nu s-a creat invitație.",
				"⛔ Invalid nick, no invitation created.",
				"⛔ Неверный ник, приглашение не создано.",
				"⛔ Ungültiger Nick, keine Einladung erstellt."))
			return
		}
		if !bm.slaveNickKnown(botName, target) {
			reply(fmt.Sprintf(pick(
				"⛔ %s nincs fent / nem ismert ezen a hálózaton, meghívó nem készült.",
				"⛔ %s nu este online / cunoscut pe această rețea, nu s-a creat invitație.",
				"⛔ %s is not online/known on this network, no invitation created.",
				"⛔ %s не в сети / не известен в этой сети, приглашение не создано.",
				"⛔ %s ist in diesem Netzwerk nicht online/bekannt, keine Einladung erstellt."), target))
			return
		}
	}

	res, err := slaveInviteCreate()
	if err == invite.ErrRateLimited {
		reply(pick(
			"⛔ Túl sok meghívó az elmúlt órában, várj egy kicsit.",
			"⛔ Prea multe invitații în ultima oră, așteaptă puțin.",
			"⛔ Too many invitations in the last hour, wait a bit.",
			"⛔ Слишком много приглашений за последний час, подожди.",
			"⛔ Zu viele Einladungen in der letzten Stunde, warte kurz."))
		return
	}
	if err != nil || res == nil {
		reply(pick(
			"🔴 Meghívó készítése sikertelen (Authentik API).",
			"🔴 Crearea invitației a eșuat (API Authentik).",
			"🔴 Creating the invitation failed (Authentik API).",
			"🔴 Не удалось создать приглашение (API Authentik).",
			"🔴 Einladung konnte nicht erstellt werden (Authentik API)."))
		return
	}
	exp := res.Expires.Format("2006-01-02 15:04 UTC")

	switch {
	case target == "":
		reply(fmt.Sprintf(pick(
			"✉️ Meghívó kész (egyszer használatos, lejár %s):\nKód: %s\nLink: %s",
			"✉️ Invitație creată (o singură folosire, expiră %s):\nCod: %s\nLink: %s",
			"✉️ Invitation created (single use, expires %s):\nCode: %s\nLink: %s",
			"✉️ Приглашение создано (одноразовое, истекает %s):\nКод: %s\nСсылка: %s",
			"✉️ Einladung erstellt (einmalig, läuft ab %s):\nCode: %s\nLink: %s"), exp, res.Code, res.Link))
	case isEmail:
		var cfg *YnMConfig.Config
		if bm.adminPlugin != nil {
			cfg = bm.adminPlugin.Cfg
		}
		if err := slaveInviteMail(cfg, target, res); err != nil {
			_ = slaveInviteDelete(res.Code)
			reply(pick(
				"🔴 E-mail küldése sikertelen, a meghívót érvénytelenítettem.",
				"🔴 Trimiterea e-mailului a eșuat, invitația a fost invalidată.",
				"🔴 Sending the e-mail failed, the invitation was invalidated.",
				"🔴 Отправка e-mail не удалась, приглашение аннулировано.",
				"🔴 E-Mail-Versand fehlgeschlagen, Einladung wurde ungültig gemacht."))
			return
		}
		reply(fmt.Sprintf(pick(
			"✉️ Meghívó e-mail elküldve (egyszer használatos, lejár %s).",
			"✉️ E-mail cu invitație trimis (o singură folosire, expiră %s).",
			"✉️ Invitation e-mail sent (single use, expires %s).",
			"✉️ Письмо с приглашением отправлено (одноразовое, истекает %s).",
			"✉️ Einladungs-E-Mail gesendet (einmalig, läuft ab %s)."), exp))
	default:
		text := fmt.Sprintf(pick(
			"✉️ Meghívót kaptál az YnM rendszerbe (egyszer használatos, lejár %s): %s",
			"✉️ Ai primit o invitație în YnM (o singură folosire, expiră %s): %s",
			"✉️ You have been invited to YnM (single use, expires %s): %s",
			"✉️ Ты получил приглашение в YnM (одноразовое, истекает %s): %s",
			"✉️ Du wurdest zu YnM eingeladen (einmalig, läuft ab %s): %s"), exp, res.Link)
		bm.sendReplyToSlaveMode(botName, target, target, "private", text)
		reply(fmt.Sprintf(pick(
			"✉️ Meghívó elküldve privátban %s részére (egyszer használatos, lejár %s).",
			"✉️ Invitație trimisă în privat către %s (o singură folosire, expiră %s).",
			"✉️ Invitation sent privately to %s (single use, expires %s).",
			"✉️ Приглашение отправлено лично %s (одноразовое, истекает %s).",
			"✉️ Einladung privat an %s gesendet (einmalig, läuft ab %s)."), target, exp))
	}
}
