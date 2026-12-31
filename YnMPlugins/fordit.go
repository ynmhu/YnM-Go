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

// !fordit – HU/RO/EN/RU/DE fordítás kulcs nélküli MyMemory API-val,
// cache-sel és rate limittel. WhatsApp hídról is működik.
//   !fordit ro->hu szöveg
//   !fordit hu->en szöveg
//   !fordit szöveg        – automatikus nyelvfelismerés

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	owner "git.ynm.hu/markus/YnM-Go/YnMAdmin"
	"git.ynm.hu/markus/YnM-Go/YnMIrC"
)

type ForditPlugin struct {
	bot     *YnMIrC.Client
	admin   *owner.YnmAdminPlugin
	client  *http.Client
	limiter *ynmRateLimiter
	baseURL string

	mu    sync.Mutex
	cache map[string]string
}

func NewForditPlugin(bot *YnMIrC.Client, admin *owner.YnmAdminPlugin) *ForditPlugin {
	return &ForditPlugin{
		bot: bot, admin: admin,
		client:  &http.Client{Timeout: 12 * time.Second},
		limiter: newYnmRateLimiter(5 * time.Second),
		baseURL: "https://api.mymemory.translated.net/get",
		cache:   make(map[string]string),
	}
}

func (p *ForditPlugin) Name() string             { return "Fordit" }
func (p *ForditPlugin) OnTick() []YnMIrC.Message { return nil }
func (p *ForditPlugin) Start()                   {}
func (p *ForditPlugin) Stop()                    {}

var reLangPair = regexp.MustCompile(`^(hu|ro|en|ru|de)\s*(?:->|>|-|/)\s*(hu|ro|en|ru|de)\s+(.*)$`)

// detectLang egyszerű HU/RO/EN felismerés ékezetek és gyakori szavak alapján.
func detectLang(text string) string {
	lower := strings.ToLower(text)
	roScore, huScore := 0, 0
	for _, r := range lower {
		switch r {
		case 'ă', 'â', 'î', 'ș', 'ş', 'ț', 'ţ':
			roScore += 3
		case 'ő', 'ű':
			huScore += 3
		case 'á', 'é', 'í', 'ó', 'ö', 'ú', 'ü':
			huScore++
		}
	}
	words := strings.Fields(foldHU(text))
	roWords := map[string]bool{"si": true, "este": true, "nu": true, "la": true,
		"pe": true, "cu": true, "un": true, "o": true, "multumesc": true, "buna": true}
	huWords := map[string]bool{"es": true, "van": true, "nem": true, "a": true,
		"az": true, "hogy": true, "koszonom": true, "szia": true, "meg": true}
	for _, w := range words {
		if roWords[w] {
			roScore++
		}
		if huWords[w] {
			huScore++
		}
	}
	if roScore > huScore && roScore > 0 {
		return "ro"
	}
	if huScore > 0 {
		return "hu"
	}
	return "en"
}

// parseForditArgs a nyelvpárt és a szöveget bontja fel.
func parseForditArgs(args string) (src, dst, text string) {
	trimmed := strings.TrimSpace(args)
	if m := reLangPair.FindStringSubmatch(strings.ToLower(trimmed)); m != nil {
		// Az eredeti szövegrészt az eredeti args-ból vesszük.
		probe := m[3]
		if len(probe) > 10 {
			probe = probe[:10]
		}
		idx := strings.Index(strings.ToLower(trimmed), probe)
		if idx >= 0 {
			text = strings.TrimSpace(trimmed[idx:])
		} else {
			text = m[3]
		}
		return m[1], m[2], text
	}
	src = detectLang(trimmed)
	dst = "hu"
	if src == "hu" {
		dst = "en"
	}
	return src, dst, trimmed
}

func (p *ForditPlugin) translate(src, dst, text, lang string) (string, error) {
	key := src + "|" + dst + "|" + text
	p.mu.Lock()
	if cached, ok := p.cache[key]; ok {
		p.mu.Unlock()
		return cached, nil
	}
	p.mu.Unlock()

	u := p.baseURL + "?q=" + url.QueryEscape(text) + "&langpair=" + src + "|" + dst
	req, err := http.NewRequest(http.MethodGet, u, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "YnM-Go-Fordit/1.0 (+https://ynm-go.ynm.hu)")
	resp, err := p.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("%s", ynmPickLang(lang, "fordító szolgáltatás nem elérhető", "serviciul de traducere nu este disponibil", "translation service unavailable", "сервис перевода недоступен", "Übersetzungsdienst nicht verfügbar"))
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var data struct {
		ResponseData struct {
			TranslatedText string `json:"translatedText"`
		} `json:"responseData"`
		ResponseStatus interface{} `json:"responseStatus"`
	}
	if err := json.Unmarshal(body, &data); err != nil || data.ResponseData.TranslatedText == "" {
		return "", fmt.Errorf("%s", ynmPickLang(lang, "fordító szolgáltatás hibás választ adott", "serviciul de traducere a dat un răspuns invalid", "translation service gave an invalid response", "сервис перевода дал неверный ответ", "Übersetzungsdienst gab eine ungültige Antwort"))
	}
	result := strings.TrimSpace(data.ResponseData.TranslatedText)
	if strings.Contains(strings.ToUpper(result), "QUERY LENGTH LIMIT") ||
		strings.Contains(strings.ToUpper(result), "MYMEMORY WARNING") ||
		strings.Contains(strings.ToUpper(result), "INVALID") {
		return "", fmt.Errorf("%s", ynmPickLang(lang, "fordítás nem sikerült (limit vagy érvénytelen kérés)", "traducerea a eșuat (limită sau cerere invalidă)", "translation failed (limit or invalid request)", "перевод не удался (лимит или неверный запрос)", "Übersetzung fehlgeschlagen (Limit oder ungültige Anfrage)"))
	}
	p.mu.Lock()
	if len(p.cache) > 500 {
		p.cache = make(map[string]string)
	}
	p.cache[key] = result
	p.mu.Unlock()
	return result, nil
}

func (p *ForditPlugin) HandleMessage(msg YnMIrC.Message) string {
	cmd, args, ok := parseBotCommand(msg.Text, ynmCmdPrefix(p.admin, msg))
	if !ok || cmd != "fordit" {
		return ""
	}
	if strings.TrimSpace(args) == "" {
		return ynmPick(ynmMsgNick(msg), "🌐 Használat: !fordit ro->hu szöveg | !fordit hu->en szöveg | !fordit szöveg", "🌐 Utilizare: !fordit ro->hu text | !fordit hu->en text | !fordit text", "🌐 Usage: !fordit ro->hu text | !fordit hu->en text | !fordit text", "🌐 Использование: !fordit ro->hu текст | !fordit hu->en текст | !fordit текст", "🌐 Verwendung: !fordit ro->hu text | !fordit hu->en text | !fordit text")
	}
	if len([]rune(args)) > 500 {
		return ynmPick(ynmMsgNick(msg), "🌐 Túl hosszú szöveg (max 500 karakter).", "🌐 Text prea lung (max 500 de caractere).", "🌐 Text too long (max 500 characters).", "🌐 Текст слишком длинный (макс. 500 символов).", "🌐 Text zu lang (max. 500 Zeichen).")
	}
	nick := msg.Nick
	if nick == "" {
		nick = strings.Split(msg.Sender, "!")[0]
	}
	if !p.limiter.allow(strings.ToLower(nick)) {
		return ynmPick(nick, "🌐 Lassabban, pár másodperc múlva próbáld újra.", "🌐 Mai încet, încearcă din nou peste câteva secunde.", "🌐 Slow down, try again in a few seconds.", "🌐 Помедленнее, попробуйте снова через несколько секунд.", "🌐 Langsam, versuche es in ein paar Sekunden erneut.")
	}
	src, dst, text := parseForditArgs(args)
	if src == dst {
		return ynmPick(nick, "🌐 A forrás- és célnyelv ugyanaz.", "🌐 Limba sursă și cea țintă sunt aceleași.", "🌐 Source and target language are the same.", "🌐 Исходный и целевой языки одинаковы.", "🌐 Quell- und Zielsprache sind gleich.")
	}
	result, err := p.translate(src, dst, text, ynmLang(nick))
	if err != nil {
		return "🌐 " + err.Error() + ynmPick(nick, ", próbáld később.", ", încearcă mai târziu.", ", try later.", ", попробуйте позже.", ", versuche es später.")
	}
	return fmt.Sprintf("🌐 %s→%s: %s", strings.ToUpper(src), strings.ToUpper(dst), result)
}
