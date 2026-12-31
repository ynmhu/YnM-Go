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

	"git.ynm.hu/markus/YnM-Go/YnMConfig"
	"git.ynm.hu/markus/YnM-Go/YnMIrC"
	"git.ynm.hu/markus/YnM-Go/internal/invite"
)

// Owner-only !meghivo (Márkus, 2026-12-31): creates a single-use
// Authentik registration invitation (7 days).
//   !meghivo                 -> code+link privately to the owner
//   !meghivo valaki@mail.hu  -> invitation e-mail to that address
//   !meghivo Nick            -> link privately to that IRC nick
// Aliases: !invite, !meghívó. The denial gate has already enforced
// owner level + 24h owner confirmation (dangerous command); the
// reply is always private (alwaysPrivateCommands + WhatsApp DM).
// The code/link and the e-mail target are never logged.

func isInviteCommand(cmd string) bool {
	switch cmd {
	case "meghivo", "meghívó", "invite":
		return true
	}
	return false
}

// inviteCreate / inviteDelete / inviteMail are injectable for tests.
var (
	inviteCreate = invite.Create
	inviteDelete = invite.Delete
	inviteMail   = invite.SendInviteEmail
)

func invitePick(msg YnMIrC.Message, hu, ro, en, ru string, de ...string) string {
	return msgPick(msg, hu, ro, en, ru, de...)
}

func inviteExpiryText(t time.Time) string {
	return t.Format("2006-01-02 15:04 UTC")
}

// handleInviteCommand runs !meghivo on the main bot / WhatsApp.
// sendPrivate delivers an IRC private message (nil on WhatsApp:
// nick targets then go from the main IRC bot, like !msg).
// nickKnown reports whether a nick is online/known on main IRC.
func (pm *PluginManager) handleInviteCommand(msg YnMIrC.Message) string {
	if !msg.HasEffectiveLevel || msg.EffectiveLevel < 4 {
		return invitePick(msg,
			"⛔ !meghivo: csak owner használhatja.",
			"⛔ !meghivo: doar ownerul îl poate folosi.",
			"⛔ !meghivo: only the owner can use this.",
			"⛔ !meghivo: только владелец может это использовать.",
			"⛔ !meghivo: nur der Eigentümer kann das verwenden.")
	}
	fields := strings.Fields(strings.TrimSpace(msg.Text))
	target := ""
	if len(fields) == 2 {
		target = fields[1]
	} else if len(fields) > 2 {
		return invitePick(msg,
			"Használat: !meghivo | !meghivo <email> | !meghivo <nick>",
			"Utilizare: !meghivo | !meghivo <email> | !meghivo <nick>",
			"Usage: !meghivo | !meghivo <email> | !meghivo <nick>",
			"Использование: !meghivo | !meghivo <email> | !meghivo <ник>",
			"Verwendung: !meghivo | !meghivo <E-Mail> | !meghivo <Nick>")
	}
	isEmail := target != "" && strings.Contains(target, "@")
	if isEmail && !invite.ValidEmail(target) {
		return invitePick(msg,
			"⛔ Hibás e-mail cím, meghívó nem készült.",
			"⛔ Adresă de e-mail greșită, nu s-a creat invitație.",
			"⛔ Invalid e-mail address, no invitation created.",
			"⛔ Неверный e-mail, приглашение не создано.",
			"⛔ Ungültige E-Mail-Adresse, keine Einladung erstellt.")
	}
	if target != "" && !isEmail {
		if !validMsgTarget(target) {
			return invitePick(msg,
				"⛔ Hibás nick, meghívó nem készült.",
				"⛔ Nick greșit, nu s-a creat invitație.",
				"⛔ Invalid nick, no invitation created.",
				"⛔ Неверный ник, приглашение не создано.",
				"⛔ Ungültiger Nick, keine Einladung erstellt.")
		}
		if pm.client == nil || !pm.inviteNickKnown(target) {
			return fmt.Sprintf(invitePick(msg,
				"⛔ %s nincs fent / nem ismert ezen a hálózaton, meghívó nem készült.",
				"⛔ %s nu este online / cunoscut pe această rețea, nu s-a creat invitație.",
				"⛔ %s is not online/known on this network, no invitation created.",
				"⛔ %s не в сети / не известен в этой сети, приглашение не создано.",
				"⛔ %s ist in diesem Netzwerk nicht online/bekannt, keine Einladung erstellt."), target)
		}
	}

	res, err := inviteCreate()
	if err == invite.ErrRateLimited {
		return invitePick(msg,
			"⛔ Túl sok meghívó az elmúlt órában, várj egy kicsit.",
			"⛔ Prea multe invitații în ultima oră, așteaptă puțin.",
			"⛔ Too many invitations in the last hour, wait a bit.",
			"⛔ Слишком много приглашений за последний час, подожди.",
			"⛔ Zu viele Einladungen in der letzten Stunde, warte kurz.")
	}
	if err != nil || res == nil {
		return invitePick(msg,
			"🔴 Meghívó készítése sikertelen (Authentik API).",
			"🔴 Crearea invitației a eșuat (API Authentik).",
			"🔴 Creating the invitation failed (Authentik API).",
			"🔴 Не удалось создать приглашение (API Authentik).",
			"🔴 Einladung konnte nicht erstellt werden (Authentik API).")
	}
	exp := inviteExpiryText(res.Expires)

	switch {
	case target == "":
		return fmt.Sprintf(invitePick(msg,
			"✉️ Meghívó kész (egyszer használatos, lejár %s):\nKód: %s\nLink: %s",
			"✉️ Invitație creată (o singură folosire, expiră %s):\nCod: %s\nLink: %s",
			"✉️ Invitation created (single use, expires %s):\nCode: %s\nLink: %s",
			"✉️ Приглашение создано (одноразовое, истекает %s):\nКод: %s\nСсылка: %s",
			"✉️ Einladung erstellt (einmalig, läuft ab %s):\nCode: %s\nLink: %s"), exp, res.Code, res.Link)
	case isEmail:
		var cfg = pm.inviteSMTPConfig()
		if err := inviteMail(cfg, target, res); err != nil {
			_ = inviteDelete(res.Code)
			return invitePick(msg,
				"🔴 E-mail küldése sikertelen, a meghívót érvénytelenítettem.",
				"🔴 Trimiterea e-mailului a eșuat, invitația a fost invalidată.",
				"🔴 Sending the e-mail failed, the invitation was invalidated.",
				"🔴 Отправка e-mail не удалась, приглашение аннулировано.",
				"🔴 E-Mail-Versand fehlgeschlagen, Einladung wurde ungültig gemacht.")
		}
		return fmt.Sprintf(invitePick(msg,
			"✉️ Meghívó e-mail elküldve (egyszer használatos, lejár %s).",
			"✉️ E-mail cu invitație trimis (o singură folosire, expiră %s).",
			"✉️ Invitation e-mail sent (single use, expires %s).",
			"✉️ Письмо с приглашением отправлено (одноразовое, истекает %s).",
			"✉️ Einladungs-E-Mail gesendet (einmalig, läuft ab %s)."), exp)
	default: // nick target, private IRC message
		text := fmt.Sprintf(invitePick(msg,
			"✉️ Meghívót kaptál az YnM rendszerbe (egyszer használatos, lejár %s): %s",
			"✉️ Ai primit o invitație în YnM (o singură folosire, expiră %s): %s",
			"✉️ You have been invited to YnM (single use, expires %s): %s",
			"✉️ Ты получил приглашение в YnM (одноразовое, истекает %s): %s",
			"✉️ Du wurdest zu YnM eingeladen (einmalig, läuft ab %s): %s"), exp, res.Link)
		pm.client.SendMessageDirect(target, text)
		return fmt.Sprintf(invitePick(msg,
			"✉️ Meghívó elküldve privátban %s részére (egyszer használatos, lejár %s).",
			"✉️ Invitație trimisă în privat către %s (o singură folosire, expiră %s).",
			"✉️ Invitation sent privately to %s (single use, expires %s).",
			"✉️ Приглашение отправлено лично %s (одноразовое, истекает %s).",
			"✉️ Einladung privat an %s gesendet (einmalig, läuft ab %s)."), target, exp)
	}
}

// inviteNickKnown: nick seen in a joined channel or a known
// bot account.
func (pm *PluginManager) inviteNickKnown(nick string) bool {
	if pm.client != nil {
		for _, ch := range pm.client.GetChannels() {
			for _, user := range pm.client.GetChannelUsers(ch) {
				if strings.EqualFold(strings.TrimLeft(user, "@%+~&"), nick) {
					return true
				}
			}
		}
	}
	if pm.adminDB != nil {
		if exists, err := pm.adminDB.UserExists(nick); err == nil && exists {
			return true
		}
	}
	return false
}

func (pm *PluginManager) inviteSMTPConfig() *YnMConfig.Config {
	if pm.adminPlugin != nil {
		return pm.adminPlugin.Cfg
	}
	return nil
}
