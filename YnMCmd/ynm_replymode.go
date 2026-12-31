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

package YnMCmd

import (
	"fmt"
	"strings"

	"git.ynm.hu/markus/YnM-Go/YnMAdmin"
	"git.ynm.hu/markus/YnM-Go/YnMIrC"
	"git.ynm.hu/markus/YnM-Go/YnMModule"
)

// ReplyModePlugin: !replymode private|notice|channel
// The setting lives in users.reply_mode and is the same one shown in the
// panel profile. Default is private.
type ReplyModePlugin struct {
	adminPlugin *owner.YnmAdminPlugin
}

func NewReplyModePlugin(adminPlugin *owner.YnmAdminPlugin) *ReplyModePlugin {
	return &ReplyModePlugin{adminPlugin: adminPlugin}
}

func isReplyModeCommand(field string) bool {
	switch strings.ToLower(field) {
	case "!replymode", "!reply", "!valaszmod", "!válaszmód", ".replymode", "-replymode":
		return true
	default:
		return false
	}
}

// accountForReplyMode resolves the central account whose profile holds the
// setting. On slave networks only the BotManager-resolved account counts
// (scoped login session or linked host); a foreign host is never turned
// into a central account row.
func (p *ReplyModePlugin) accountForReplyMode(msg YnMIrC.Message, create bool) string {
	if p.adminPlugin == nil || p.adminPlugin.Db == nil {
		return ""
	}
	if msg.Account != "" {
		if info, err := p.adminPlugin.Db.GetUserInfoByNick(msg.Account); err == nil && info != nil {
			return info.Nick
		}
		return msg.Account
	}
	if msg.OriginBot != "" {
		return ""
	}
	if msg.Sender != "" {
		effNick, effHost := YnMModule.GetEffectiveNickAndHost(p.adminPlugin, msg.Sender)
		if info, err := p.adminPlugin.Db.GetUserInfoByHost(effHost); err == nil && info != nil {
			return info.Nick
		}
		if create && effNick != "" && effHost != "" {
			if info, err := p.adminPlugin.Db.GetOrCreateUserByHost(effNick, effHost); err == nil && info != nil {
				return info.Nick
			}
		}
		return ""
	}
	if msg.Nick != "" {
		if info, err := p.adminPlugin.Db.GetUserByDiscordID(msg.Nick); err == nil && info != nil {
			return info.Nick
		}
	}
	return ""
}

func replyModeText(lang, key, nick, mode string) string {
	texts := map[string]map[string]string{
		"hu": {
			"current": "%s: 💬 Válasz mód: %s (alap: private). Állítás: !replymode private|notice|channel",
			"set":     "%s: ✅ Válasz mód beállítva: %s",
			"invalid": "%s: ❌ Ismeretlen válasz mód. Használat: !replymode private|notice|channel",
			"login":   "%s: 🔐 A válasz mód mentéséhez jelentkezz be privátban a botnak: login <felhasználónév> <jelszó>",
			"error":   "%s: ❌ A válasz mód mentése nem sikerült.",
		},
		"ro": {
			"current": "%s: 💬 Mod de răspuns: %s (implicit: private). Setare: !replymode private|notice|channel",
			"set":     "%s: ✅ Mod de răspuns setat: %s",
			"invalid": "%s: ❌ Mod de răspuns necunoscut. Folosește: !replymode private|notice|channel",
			"login":   "%s: 🔐 Pentru salvarea modului de răspuns autentifică-te în privat: login <utilizator> <parolă>",
			"error":   "%s: ❌ Salvarea modului de răspuns a eșuat.",
		},
		"en": {
			"current": "%s: 💬 Reply mode: %s (default: private). Set: !replymode private|notice|channel",
			"set":     "%s: ✅ Reply mode set: %s",
			"invalid": "%s: ❌ Unknown reply mode. Use: !replymode private|notice|channel",
			"login":   "%s: 🔐 Log in privately to save your reply mode: login <username> <password>",
			"error":   "%s: ❌ Could not save the reply mode.",
		},
		"ru": {
			"current": "%s: 💬 Режим ответа: %s (по умолчанию: private). Установка: !replymode private|notice|channel",
			"set":     "%s: ✅ Режим ответа установлен: %s",
			"invalid": "%s: ❌ Неизвестный режим ответа. Используйте: !replymode private|notice|channel",
			"login":   "%s: 🔐 Войдите в личном сообщении, чтобы сохранить режим ответа: login <имя> <пароль>",
			"error":   "%s: ❌ Не удалось сохранить режим ответа.",
		},
		"de": {
			"current": "%s: 💬 Antwortmodus: %s (Standard: private). Einstellen: !replymode private|notice|channel",
			"set":     "%s: ✅ Antwortmodus eingestellt: %s",
			"invalid": "%s: ❌ Unbekannter Antwortmodus. Verwendung: !replymode private|notice|channel",
			"login":   "%s: 🔐 Melde dich privat an, um deinen Antwortmodus zu speichern: login <Benutzername> <Passwort>",
			"error":   "%s: ❌ Antwortmodus konnte nicht gespeichert werden.",
		},
	}
	byKey, ok := texts[lang]
	if !ok {
		byKey = texts["en"]
	}
	format := byKey[key]
	if strings.Count(format, "%s") >= 2 {
		return fmt.Sprintf(format, nick, mode)
	}
	return fmt.Sprintf(format, nick)
}

func (p *ReplyModePlugin) HandleMessage(msg YnMIrC.Message) string {
	if msg.Sender != "" && (YnMModule.IsServerMessage(msg.Sender) || YnMModule.IsServerHostmask(msg.Sender)) {
		return ""
	}
	fields := strings.Fields(strings.TrimSpace(msg.Text))
	if len(fields) == 0 || !isReplyModeCommand(fields[0]) {
		return ""
	}
	nick := msg.Nick
	if nick == "" && msg.Sender != "" {
		nick = strings.Split(msg.Sender, "!")[0]
	}
	if nick == "" {
		return ""
	}
	lang := userLangForMessage(p.adminPlugin, msg)

	if len(fields) < 2 {
		mode := YnMIrC.ReplyModeOrDefault(msg.ReplyMode)
		if account := p.accountForReplyMode(msg, false); account != "" && p.adminPlugin != nil && p.adminPlugin.Db != nil {
			mode = p.adminPlugin.Db.GetReplyModeByNick(account)
		}
		return replyModeText(lang, "current", nick, mode)
	}

	mode := YnMIrC.NormalizeReplyMode(fields[1])
	if mode == "" {
		return replyModeText(lang, "invalid", nick, "")
	}
	account := p.accountForReplyMode(msg, true)
	if account == "" || p.adminPlugin == nil || p.adminPlugin.Db == nil {
		return replyModeText(lang, "login", nick, "")
	}
	if err := p.adminPlugin.Db.UpdateReplyModeByNick(account, mode); err != nil {
		return replyModeText(lang, "error", nick, "")
	}
	return replyModeText(lang, "set", nick, mode)
}

func (p *ReplyModePlugin) OnTick() []YnMIrC.Message {
	return nil
}
