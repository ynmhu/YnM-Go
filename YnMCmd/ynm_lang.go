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
	"strings"

	"git.ynm.hu/markus/YnM-Go/YnMAdmin"
	"git.ynm.hu/markus/YnM-Go/YnMIrC"
	"git.ynm.hu/markus/YnM-Go/YnMLang"
	"git.ynm.hu/markus/YnM-Go/YnMModule"
)

// LangPlugin: !lang hu|ro|en|ru|de – a felhasználó nyelvének beállítása.
// A választás a data/user_lang.json fájlba mentődik, és ha a felhasználónak
// van DB sora, a users.lang mező is frissül (Hu/Ro/En). Közös alapnyelv:
// panel/API beállítás, ennek hiányában angol. Egyéni !lang ezt felülírja.
type LangPlugin struct {
	adminPlugin *owner.YnmAdminPlugin
}

func NewLangPlugin(adminPlugin *owner.YnmAdminPlugin) *LangPlugin {
	return &LangPlugin{adminPlugin: adminPlugin}
}

// userLangForMessage feloldja a küldő nyelvét (mentett érték, DB Hu/Ro,
// különben panel-alapnyelv/angol). A help plugin is ezt használja.
func userLangForMessage(adminPlugin *owner.YnmAdminPlugin, msg YnMIrC.Message) string {
	nick := msg.Nick
	dbLang := ""
	if adminPlugin != nil && adminPlugin.Db != nil {
		if msg.Sender != "" {
			effNick, effHost := YnMModule.GetEffectiveNickAndHost(adminPlugin, msg.Sender)
			if nick == "" {
				nick = effNick
			}
			if info, err := adminPlugin.Db.GetUserInfoByHost(effHost); err == nil && info != nil {
				dbLang = info.Lang
			}
		} else if nick != "" {
			// Discord: a Nick discord ID is lehet.
			if info, err := adminPlugin.Db.GetUserByDiscordID(nick); err == nil && info != nil {
				dbLang = info.Lang
			}
		}
	}
	return YnMLang.ResolveUserLang(nick, dbLang)
}

func (p *LangPlugin) HandleMessage(msg YnMIrC.Message) string {
	if msg.Sender != "" && (YnMModule.IsServerMessage(msg.Sender) || YnMModule.IsServerHostmask(msg.Sender)) {
		return ""
	}
	fields := strings.Fields(strings.TrimSpace(msg.Text))
	if len(fields) == 0 || !strings.EqualFold(fields[0], "!lang") {
		return ""
	}

	nick := msg.Nick
	if nick == "" && msg.Sender != "" {
		nick = strings.Split(msg.Sender, "!")[0]
	}
	if nick == "" {
		return ""
	}
	current := userLangForMessage(p.adminPlugin, msg)

	if len(fields) < 2 {
		return YnMLang.T(current, YnMLang.MsgLangCurrent, nick, current)
	}

	lang := YnMLang.NormalizeLang(fields[1])
	if lang == "" {
		return YnMLang.T(current, YnMLang.MsgLangInvalidCmd, nick, fields[1])
	}

	if err := YnMLang.SetUserLang(nick, lang); err != nil {
		return YnMLang.T(current, YnMLang.MsgLangInvalidCmd, nick, fields[1])
	}

	// DB users.lang szinkron, ha van ilyen felhasználó (nem kötelező:
	// a data/user_lang.json az elsődleges tároló).
	if p.adminPlugin != nil && p.adminPlugin.Db != nil && msg.Sender != "" {
		_, effHost := YnMModule.GetEffectiveNickAndHost(p.adminPlugin, msg.Sender)
		if info, err := p.adminPlugin.Db.GetUserInfoByHost(effHost); err == nil && info != nil {
			_ = p.adminPlugin.Db.UpdateUserFieldByHost(info.Hostmask, "lang", YnMLang.DBLangValue(lang))
		}
	}

	// A megerősítés már az új nyelven megy.
	return YnMLang.T(lang, YnMLang.MsgLangSet, nick)
}

func (p *LangPlugin) OnTick() []YnMIrC.Message {
	return nil
}
