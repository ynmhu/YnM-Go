package ynm

// !fordit – HU/RO/EN fordítás kulcs nélküli MyMemory API-val,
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

var reLangPair = regexp.MustCompile(`^(hu|ro|en)\s*(?:->|>|-|/)\s*(hu|ro|en)\s+(.*)$`)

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

func (p *ForditPlugin) translate(src, dst, text string) (string, error) {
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
		return "", fmt.Errorf("fordító szolgáltatás nem elérhető")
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
		return "", fmt.Errorf("fordító szolgáltatás hibás választ adott")
	}
	result := strings.TrimSpace(data.ResponseData.TranslatedText)
	if strings.Contains(strings.ToUpper(result), "QUERY LENGTH LIMIT") ||
		strings.Contains(strings.ToUpper(result), "MYMEMORY WARNING") ||
		strings.Contains(strings.ToUpper(result), "INVALID") {
		return "", fmt.Errorf("fordítás nem sikerült (limit vagy érvénytelen kérés)")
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
		return ynmTr(msg.Nick, "🌐 Használat: !fordit ro->hu szöveg | !fordit hu->en szöveg | !fordit szöveg", "🌐 Utilizare: !fordit ro->hu text | !fordit hu->en text | !fordit text", "🌐 Usage: !fordit ro->hu text | !fordit hu->en text | !fordit text")
	}
	if len([]rune(args)) > 500 {
		return "🌐 Túl hosszú szöveg (max 500 karakter)."
	}
	nick := msg.Nick
	if nick == "" {
		nick = strings.Split(msg.Sender, "!")[0]
	}
	if !p.limiter.allow(strings.ToLower(nick)) {
		return "🌐 Lassabban, pár másodperc múlva próbáld újra."
	}
	src, dst, text := parseForditArgs(args)
	if src == dst {
		return "🌐 A forrás- és célnyelv ugyanaz."
	}
	result, err := p.translate(src, dst, text)
	if err != nil {
		return "🌐 " + err.Error() + ", próbáld később."
	}
	return fmt.Sprintf("🌐 %s→%s: %s", strings.ToUpper(src), strings.ToUpper(dst), result)
}
