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

package ynm

// Facebook Page posting: !fb (OWNER ONLY, free Meta Page API, no
// ads/boost). Forms:
//
//	!fb <szöveg>                                   plain post
//	!fb frissites <cím> | <teljes leírás>
//	!fb uj-szolgaltatas <cím> | <leírás> | link: https://... | kep: https://...
//	!fb karbantartas <cím> | <leírás>
//	!fb forum <cím> | <leírás> | link: https://forum.ynm.hu/...
//	!fb <kód>  (privátban)                         confirm + publish
//
// The preview + one-time code always go privately (IRC private /
// WhatsApp DM), even when !fb is typed in a channel/group; the post
// text is never relayed and never logged. A code is only issued
// when the post is actually publishable (enabled + token + rate
// limits OK); otherwise the preview still arrives with the reason,
// so the owner can fix the panel setting and re-send. Config:
// private YnMConfig/facebook.yaml (0600, gitignored), panel →
// Facebook oldal (owner only).

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	owner "git.ynm.hu/markus/YnM-Go/YnMAdmin"
	"git.ynm.hu/markus/YnM-Go/YnMIrC"
	"git.ynm.hu/markus/YnM-Go/YnMLang"
	"git.ynm.hu/markus/YnM-Go/YnMModuls/facebook"
)

type FacebookPlugin struct {
	bot       *YnMIrC.Client
	admin     *owner.YnmAdminPlugin
	confirmer *facebook.Confirmer

	mu           sync.Mutex
	last190Token string // hash of token already warned about (190)
	now          func() time.Time
	publish      func(cfg *facebook.Config, post facebook.Post) (string, error)
	loadConfig   func() (*facebook.Config, error)
}

func NewFacebookPlugin(bot *YnMIrC.Client, adminPlugin *owner.YnmAdminPlugin) *FacebookPlugin {
	return &FacebookPlugin{
		bot: bot, admin: adminPlugin,
		confirmer:  facebook.NewConfirmer(),
		now:        time.Now,
		publish:    facebook.Publish,
		loadConfig: facebook.Load,
	}
}

func (p *FacebookPlugin) isOwner(msg YnMIrC.Message) bool {
	if msg.HasEffectiveLevel {
		return msg.EffectiveLevel >= 4
	}
	if hasLevel(p.admin, msg, 4) {
		return true
	}
	if p.admin != nil && p.admin.Db != nil && strings.TrimSpace(msg.Account) != "" {
		if info, err := p.admin.Db.GetUserInfoByNick(msg.Account); err == nil && info != nil {
			if role, err := p.admin.Db.GetUserRoleInChannel(info.Nick, info.Hostmask, ""); err == nil &&
				strings.EqualFold(strings.TrimSpace(role), "owner") {
				return true
			}
		}
	}
	return false
}

func fbLangNick(msg YnMIrC.Message) string {
	if msg.Account != "" {
		return msg.Account
	}
	return ynmMsgNick(msg)
}

func fbPick(msg YnMIrC.Message, hu, ro, en, ru string, de ...string) string {
	return YnMLang.PickForNick(fbLangNick(msg), hu, ro, en, ru, de...)
}

// fbIdentity binds a confirmation code to the owner identity +
// transport (main IRC / slave network / WhatsApp). The WhatsApp
// SourceID (phone) is only hashed into the binding.
func fbIdentity(msg YnMIrC.Message) string {
	who := msg.Account
	if who == "" {
		who = ynmMsgNick(msg)
	}
	host := msg.Hostmask
	if host == "" {
		host = msg.Sender
	}
	raw := strings.ToLower(who) + "|" + strings.ToLower(host) + "|" +
		msg.Source + "|" + msg.OriginBot + "|" + msg.Network
	if msg.SourceID != "" {
		raw += "|" + msg.SourceID
	}
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

func fbIsPrivate(msg YnMIrC.Message) bool {
	if msg.Source == "whatsapp" {
		return msg.Channel == ""
	}
	return !strings.HasPrefix(msg.Channel, "#") && !strings.HasPrefix(msg.Channel, "&")
}

func (p *FacebookPlugin) usage(msg YnMIrC.Message) string {
	return fbPick(msg,
		"📘 Használat (owner): !fb <szöveg> | !fb frissites <cím> | <teljes leírás> | !fb uj-szolgaltatas <cím> | <leírás> | link: https://... | kep: https://... | !fb karbantartas <cím> | <leírás> | !fb forum <cím> | <leírás>. Előnézet + kód privátban jön, megerősítés privátban: !fb <kód>. Beállítás: panel → Facebook oldal.",
		"📘 Utilizare (owner): !fb <text> | !fb frissites <titlu> | <descriere completă> | !fb uj-szolgaltatas <titlu> | <descriere> | link: https://... | kep: https://... | !fb karbantartas <titlu> | <descriere> | !fb forum <titlu> | <descriere>. Prevualizarea + codul vin în privat, confirmare în privat: !fb <cod>. Setări: panel → Facebook oldal.",
		"📘 Usage (owner): !fb <text> | !fb frissites <title> | <full description> | !fb uj-szolgaltatas <title> | <description> | link: https://... | kep: https://... | !fb karbantartas <title> | <description> | !fb forum <title> | <description>. Preview + code arrive privately, confirm privately: !fb <code>. Settings: panel → Facebook oldal.",
		"📘 Использование (owner): !fb <текст> | !fb frissites <заголовок> | <полное описание> | !fb uj-szolgaltatas <заголовок> | <описание> | link: https://... | kep: https://... | !fb karbantartas <заголовок> | <описание> | !fb forum <заголовок> | <описание>. Предпросмотр + код приходят лично, подтверждение лично: !fb <код>. Настройки: panel → Facebook oldal.", "📘 Verwendung (Owner): !fb <text> | !fb frissites <title> | <full description> | !fb uj-szolgaltatas <title> | <description> | link: https://... | kep: https://... | !fb karbantartas <title> | <description> | !fb forum <title> | <description>. Vorschau + Code kommen privat, bestätige privat: !fb <code>. Einstellungen: panel → Facebook oldal.")
}

// gateErrorText localizes a publish-gate failure.
func gateErrorText(msg YnMIrC.Message, err error) string {
	kind := ""
	if pe, ok := err.(*facebook.PublishError); ok {
		kind = pe.Kind
	}
	switch kind {
	case facebook.ErrDisabled:
		return fbPick(msg,
			"⛔ Facebook posztolás ki van kapcsolva. Panel → Facebook oldal → engedélyezés + összekötés.",
			"⛔ Postarea pe Facebook este dezactivată. Panel → Facebook oldal → activare + conectare.",
			"⛔ Facebook posting is disabled. Panel → Facebook oldal → enable + connect.",
			"⛔ Публикация в Facebook отключена. Panel → Facebook oldal → включить + подключить.", "⛔ Facebook-Posten ist deaktiviert. Panel → Facebook oldal → aktivieren + verbinden.")
	case facebook.ErrNoToken, facebook.ErrNoPage:
		return fbPick(msg,
			"⛔ Nincs Facebook oldal összekötve (Page token hiányzik). Panel → Facebook oldal → összekötés.",
			"⛔ Nicio pagină Facebook conectată (lipsește tokenul Page). Panel → Facebook oldal → conectare.",
			"⛔ No Facebook Page connected (Page token missing). Panel → Facebook oldal → connect.",
			"⛔ Страница Facebook не подключена (нет токена Page). Panel → Facebook oldal → подключить.", "⛔ Keine Facebook-Seite verbunden (Page-Token fehlt). Panel → Facebook oldal → verbinden.")
	case facebook.ErrRateDaily:
		return fbPick(msg,
			"⛔ Napi Facebook limit elérve, ma már nem posztolok többet.",
			"⛔ Limita zilnică Facebook atinsă, azi nu mai postez.",
			"⛔ Daily Facebook limit reached, no more posts today.",
			"⛔ Дневной лимит Facebook достигнут, сегодня больше не публикую.", "⛔ Tägliches Facebook-Limit erreicht, heute keine weiteren Beiträge.")
	case facebook.ErrRateInterval:
		return fbPick(msg,
			"⛔ Túl sűrű Facebook posztolás, várj a beállított intervallumig.",
			"⛔ Postare Facebook prea deasă, așteaptă intervalul setat.",
			"⛔ Facebook posts too frequent, wait for the configured interval.",
			"⛔ Слишком частые публикации в Facebook, подожди заданный интервал.", "⛔ Facebook-Beiträge zu häufig, warte das konfigurierte Intervall ab.")
	case facebook.ErrDuplicate:
		return fbPick(msg,
			"⛔ Ugyanez a poszt már kiment, duplikációt nem küldök.",
			"⛔ Aceeași postare a fost deja trimisă, nu trimit duplicat.",
			"⛔ The same post already went out, duplicates are blocked.",
			"⛔ Этот пост уже опубликован, дубликат не отправляю.", "⛔ Derselbe Beitrag ist bereits raus, Duplikate werden blockiert.")
	case facebook.ErrTokenExpired:
		return fbPick(msg,
			"🔴 Facebook token lejárt/érvénytelen (190). Kösd össze újra: panel → Facebook oldal.",
			"🔴 Tokenul Facebook a expirat/e invalid (190). Reconectează: panel → Facebook oldal.",
			"🔴 Facebook token expired/invalid (190). Reconnect: panel → Facebook oldal.",
			"🔴 Токен Facebook истёк/недействителен (190). Подключи заново: panel → Facebook oldal.", "🔴 Facebook-Token abgelaufen/ungültig (190). Neu verbinden: panel → Facebook oldal.")
	default:
		return "🔴 " + err.Error()
	}
}

func (p *FacebookPlugin) HandleMessage(msg YnMIrC.Message) string {
	text := strings.TrimSpace(msg.Text)
	fields := strings.Fields(text)
	if len(fields) == 0 {
		return ""
	}
	cmd := strings.ToLower(strings.TrimLeft(fields[0], "!.-"))
	if cmd != "fb" {
		return ""
	}
	if !strings.HasPrefix(fields[0], "!") && !strings.HasPrefix(fields[0], ".") &&
		!strings.HasPrefix(fields[0], "-") && !msg.IsCommand {
		return "" // plain chat word "fb"
	}
	nick := ynmMsgNick(msg)
	if !p.isOwner(msg) {
		return fbPick(msg,
			"⛔ !fb: csak owner használhatja.",
			"⛔ !fb: doar ownerul îl poate folosi.",
			"⛔ !fb: only the owner can use this.",
			"⛔ !fb: только владелец может это использовать.", "⛔ !fb: Nur der Owner kann dies verwenden.")
	}
	arg := strings.TrimSpace(text[len(fields[0]):])
	if arg == "" {
		return p.usage(msg)
	}

	// Confirmation code form: single code-shaped token.
	if facebook.IsCodeShape(arg) {
		return p.confirm(msg, nick, arg)
	}

	post, err := facebook.ParseCommand(arg)
	if err != nil {
		return "⛔ !fb: " + err.Error() + "\n" + p.usage(msg)
	}
	cfg, err := p.loadConfig()
	if err != nil {
		return "🔴 !fb config hiba: " + err.Error()
	}
	preview := fbPick(msg,
		"📘 Facebook előnézet", "📘 Prevualizare Facebook",
		"📘 Facebook preview", "📘 Предпросмотр Facebook", "📘 Facebook-Vorschau") +
		" (" + cfg.PageName + "):\n———\n" + post.Text + "\n———"
	if post.Image != "" {
		preview += "\n🖼️ " + post.Image
	}
	if cfg.DraftMode {
		preview += "\n" + fbPick(msg,
			"📝 Draft mód: nem nyilvános, az oldal piszkozatai közé megy.",
			"📝 Mod draft: nu e public, merge în ciornele paginii.",
			"📝 Draft mode: not public, goes to the Page drafts.",
			"📝 Режим черновика: не публично, попадёт в черновики страницы.", "📝 Entwurfsmodus: nicht öffentlich, geht in die Entwürfe der Seite.")
	}
	// Preview always; a code is only issued when publishable.
	if err := facebook.CheckGate(cfg, post); err != nil {
		return preview + "\n" + gateErrorText(msg, err)
	}
	code, err := p.confirmer.Issue(fbIdentity(msg), post)
	if err != nil {
		return preview + "\n" + fbPick(msg,
			"🔴 Nem sikerült megerősítő kódot készíteni, nem posztoltam.",
			"🔴 Nu s-a putut genera codul de confirmare, nu am postat.",
			"🔴 Could not generate a confirmation code, nothing was posted.",
			"🔴 Не удалось создать код подтверждения, ничего не опубликовано.", "🔴 Bestätigungscode konnte nicht erzeugt werden, es wurde nichts gepostet.")
	}
	return preview + "\n" + fmt.Sprintf(fbPick(msg,
		"✅ Megerősítés PRIVÁTBA %d percen belül: !fb %s",
		"✅ Confirmare ÎN PRIVAT în %d minute: !fb %s",
		"✅ Confirm PRIVATELY within %d minutes: !fb %s",
		"✅ Подтверждение ЛИЧНО в течение %d минут: !fb %s", "✅ Bestätige PRIVAT innerhalb von %d Minuten: !fb %s"),
		int(facebook.CodeTTL.Minutes()), code)
}

func (p *FacebookPlugin) confirm(msg YnMIrC.Message, nick, code string) string {
	// A code typed in a channel/group is exposed: burn it.
	if !fbIsPrivate(msg) {
		p.confirmer.Invalidate()
		return fbPick(msg,
			"⛔ A megerősítő kódot csak privátban fogadom el. A kód érvénytelenítve, kérj újat !fb paranccsal.",
			"⛔ Codul de confirmare este acceptat doar în privat. Codul a fost invalidat, cere unul nou cu !fb.",
			"⛔ The confirmation code is only accepted privately. The code was invalidated, request a new one with !fb.",
			"⛔ Код подтверждения принимается только лично. Код аннулирован, запроси новый командой !fb.", "⛔ Der Bestätigungscode wird nur privat akzeptiert. Der Code wurde ungültig gemacht, fordere mit !fb einen neuen an.")
	}
	post, result := p.confirmer.Confirm(fbIdentity(msg), code)
	switch result {
	case facebook.ConfirmOK:
		cfg, err := p.loadConfig()
		if err != nil {
			return "🔴 !fb config hiba: " + err.Error()
		}
		postID, err := p.publish(cfg, post)
		if err != nil {
			// Log: time, owner nick, failure kind only — never
			// the post text or the token.
			kind := facebook.ErrGraph
			if pe, ok := err.(*facebook.PublishError); ok {
				kind = pe.Kind
			}
			log.Printf("facebook: %s owner=%s publish failed kind=%s",
				p.now().Format("2006-01-02 15:04:05"), nick, kind)
			text := gateErrorText(msg, err)
			if kind == facebook.ErrTokenExpired {
				// One owner notice per token, not spam on retry.
				sum := sha256.Sum256([]byte(cfg.PageAccessToken))
				tokenHash := hex.EncodeToString(sum[:])
				p.mu.Lock()
				already := p.last190Token == tokenHash
				p.last190Token = tokenHash
				p.mu.Unlock()
				if already {
					text = fbPick(msg,
						"🔴 Facebook token továbbra is érvénytelen (190), nem posztoltam.",
						"🔴 Tokenul Facebook e tot invalid (190), nu am postat.",
						"🔴 Facebook token still invalid (190), nothing was posted.",
						"🔴 Токен Facebook всё ещё недействителен (190), ничего не опубликовано.", "🔴 Facebook-Token weiterhin ungültig (190), es wurde nichts gepostet.")
				}
			}
			return text
		}
		log.Printf("facebook: %s owner=%s published post_id=%s draft=%v",
			p.now().Format("2006-01-02 15:04:05"), nick, postID, cfg.DraftMode)
		if cfg.DraftMode {
			return fmt.Sprintf(fbPick(msg,
				"📝 Facebook draft létrehozva az oldalon. Poszt ID: %s",
				"📝 Draft Facebook creat pe pagină. ID postare: %s",
				"📝 Facebook draft created on the Page. Post ID: %s",
				"📝 Черновик Facebook создан на странице. ID поста: %s", "📝 Facebook-Entwurf auf der Seite erstellt. Post-ID: %s"), postID)
		}
		return fmt.Sprintf(fbPick(msg,
			"✅ Facebook poszt kiment. Poszt ID: %s",
			"✅ Postarea Facebook a fost publicată. ID: %s",
			"✅ Facebook post published. Post ID: %s",
			"✅ Пост в Facebook опубликован. ID: %s", "✅ Facebook-Beitrag veröffentlicht. Post-ID: %s"), postID)
	case facebook.ConfirmExpired:
		return fbPick(msg,
			"⏰ A megerősítő kód lejárt, nem posztoltam. Kérj újat: !fb <szöveg>",
			"⏰ Codul de confirmare a expirat, nu am postat. Cere unul nou: !fb <text>",
			"⏰ The confirmation code expired, nothing was posted. Request a new one: !fb <text>",
			"⏰ Код подтверждения истёк, ничего не опубликовано. Запроси новый: !fb <текст>", "⏰ Der Bestätigungscode ist abgelaufen, es wurde nichts gepostet. Fordere einen neuen an: !fb <text>")
	case facebook.ConfirmTooManyAttempts:
		return fbPick(msg,
			"⛔ Túl sok hibás kód, a kód érvénytelenítve. Nem posztoltam.",
			"⛔ Prea multe coduri greșite, codul a fost invalidat. Nu am postat.",
			"⛔ Too many wrong codes, the code was invalidated. Nothing was posted.",
			"⛔ Слишком много неверных кодов, код аннулирован. Ничего не опубликовано.", "⛔ Zu viele falsche Codes, der Code wurde ungültig gemacht. Es wurde nichts gepostet.")
	case facebook.ConfirmWrongCode:
		return fbPick(msg,
			"⛔ Hibás kód, nem posztoltam.",
			"⛔ Cod greșit, nu am postat.",
			"⛔ Wrong code, nothing was posted.",
			"⛔ Неверный код, ничего не опубликовано.", "⛔ Falscher Code, es wurde nichts gepostet.")
	default: // no pending / wrong identity: do not reveal which
		return fbPick(msg,
			"⛔ Nincs érvényes megerősítő kód. Előbb küldd: !fb <szöveg>",
			"⛔ Nu există cod de confirmare valid. Trimite mai întâi: !fb <text>",
			"⛔ No valid confirmation code. Send !fb <text> first.",
			"⛔ Нет действительного кода подтверждения. Сначала отправь: !fb <текст>", "⛔ Kein gültiger Bestätigungscode. Sende zuerst !fb <text>.")
	}
}

func (p *FacebookPlugin) OnTick() []YnMIrC.Message { return nil }
