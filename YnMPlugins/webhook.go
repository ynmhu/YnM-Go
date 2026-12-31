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

import (
	"bytes"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"git.ynm.hu/markus/YnM-Go/YnMIrC"
	"git.ynm.hu/markus/YnM-Go/YnMModuls/discord"
	"gopkg.in/yaml.v2"
)

type MediaConfig struct {
	YnMMedia map[string][]string `yaml:"YnM_WebHook"` // lista minden eseményhez
}

type WebhookPlugin struct {
	bot           *YnMIrC.Client
	discordPlugin *discord.DiscordPlugin
	config        MediaConfig
	defaultChan   string
	aiChat        func(message string, history []map[string]string, songContext string) (string, error)
	aiChatStream  func(message string, history []map[string]string, songContext string, onChunk func(string) error) error
	httpServer    *http.Server
}

// --- Vendégkönyv értesítés dedupe ---
// Ugyanaz a bejegyzés (EventID/MessageID) csak egyszer értesít, webhook
// retry és bot restart után sem ismétlődik. ID nélküli (régi/teszt) payload
// esetén az üzenet hash-e a kulcs.
var guestbookSeenMu sync.Mutex

const guestbookSeenFile = "data/guestbook_seen.json"

// A 2026-12-30-i biztonsági webhook-teszt üzenete: már kiment, soha
// ne menjen ki újra (nincs mögötte valódi vendégkönyv-bejegyzés).
const guestbookSuppressedTestHash = "86c6b6ba6dc87a956d0716ba2146466ca9552dce4b400013e417af9f05fc110e"

func guestbookDedupeKey(data map[string]interface{}, msg string) string {
	if v, ok := data["EventID"].(string); ok && strings.TrimSpace(v) != "" {
		return "event:" + strings.TrimSpace(v)
	}
	switch v := data["MessageID"].(type) {
	case float64:
		if v > 0 {
			return fmt.Sprintf("guestbook:%d", int64(v))
		}
	case string:
		if strings.TrimSpace(v) != "" {
			return "guestbook:" + strings.TrimSpace(v)
		}
	}
	sum := sha256.Sum256([]byte(msg))
	return "hash:" + hex.EncodeToString(sum[:])
}

// claimGuestbookNotification: true, ha ez az első értesítés erre a kulcsra
// (és azonnal tartósan rögzíti); false duplikátumnál.
func claimGuestbookNotification(key string) bool {
	if key == "hash:"+guestbookSuppressedTestHash {
		return false
	}
	guestbookSeenMu.Lock()
	defer guestbookSeenMu.Unlock()
	seen := map[string]int64{}
	if raw, err := os.ReadFile(guestbookSeenFile); err == nil {
		_ = json.Unmarshal(raw, &seen)
	}
	if _, dup := seen[key]; dup {
		return false
	}
	seen[key] = time.Now().Unix()
	// Korlát: legfeljebb 5000 kulcs, legrégebbiek törlődnek.
	if len(seen) > 5000 {
		type kv struct {
			k string
			t int64
		}
		var all []kv
		for k, t := range seen {
			all = append(all, kv{k, t})
		}
		for i := 0; i < len(all); i++ {
			for j := i + 1; j < len(all); j++ {
				if all[j].t < all[i].t {
					all[i], all[j] = all[j], all[i]
				}
			}
		}
		for _, e := range all[:len(all)-5000] {
			delete(seen, e.k)
		}
	}
	if raw, err := json.Marshal(seen); err == nil {
		tmp := guestbookSeenFile + ".tmp"
		if err := os.MkdirAll(filepath.Dir(guestbookSeenFile), 0700); err == nil {
			if err := os.WriteFile(tmp, raw, 0600); err == nil {
				_ = os.Rename(tmp, guestbookSeenFile)
			}
		}
	}
	return true
}

func (p *WebhookPlugin) SetAIChat(f func(message string, history []map[string]string, songContext string) (string, error)) {
	p.aiChat = f
}

func (p *WebhookPlugin) SetAIChatStream(f func(message string, history []map[string]string, songContext string, onChunk func(string) error) error) {
	p.aiChatStream = f
}

// webhookToken: közös titok a webhook/ai-chat hívókhoz. Forrás, sorrendben:
// YNM_WEBHOOK_TOKEN env, data/.ynm_bot/webhook_token.txt (0600).
// Üres = fail-closed: minden POST elutasítva.
func webhookToken() string {
	if t := strings.TrimSpace(os.Getenv("YNM_WEBHOOK_TOKEN")); t != "" {
		return t
	}
	if data, err := os.ReadFile("data/.ynm_bot/webhook_token.txt"); err == nil {
		return strings.TrimSpace(string(data))
	}
	return ""
}

// webhookAuthorized: X-YnM-Token fejléc, constant-time. A hívók belső
// hálózaton vannak (CT100, host, CT101), de a port minden interfészen
// figyel, ezért token nélkül senki nem posztolhat IRC-re / AI-ra.
func webhookAuthorized(r *http.Request) bool {
	expected := webhookToken()
	got := strings.TrimSpace(r.Header.Get("X-YnM-Token"))
	if expected == "" || got == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(got), []byte(expected)) == 1
}

// claudeWebhookToken: külön, visszavonható token Muse számára.
// Forrás: YNM_CLAUDE_WEBHOOK_TOKEN env, vagy
// data/.ynm_bot/claude_webhook_token.txt (0600, gitignore alatt).
// Szűk scope: csak "Claude" típusú sima üzenet. IRC-eredet ->
// #Magyar [Muse] sor; WhatsApp-eredet -> ugyanabba a WhatsApp
// csoportba YnM-Muse néven (Group = opaque kulcs vagy alias),
// IRC-re soha.
// Az /ai-chat végpontra NEM érvényes (ott csak a fő token jó).
// Visszavonás: a fájl törlése (újraindítás nélkül is azonnal hat,
// mert minden kérésnél újra olvassuk).
// claudeWebhookChannel: Muse üzenetek egyetlen cél szobája.
const claudeWebhookChannel = "#Magyar"

func claudeWebhookToken() string {
	if t := strings.TrimSpace(os.Getenv("YNM_CLAUDE_WEBHOOK_TOKEN")); t != "" {
		return t
	}
	if data, err := os.ReadFile("data/.ynm_bot/claude_webhook_token.txt"); err == nil {
		return strings.TrimSpace(string(data))
	}
	return ""
}

func webhookTokenMatches(got, expected string) bool {
	return expected != "" && got != "" &&
		subtle.ConstantTimeCompare([]byte(got), []byte(expected)) == 1
}

// webhookAuthIdentity: /webhook POST azonosítása. "main" = fő token
// (minden típus), "claude" = Muse token (csak Claude típus, #Magyar).
// Az /ai-chat továbbra is webhookAuthReason-t használ: fő token only.
func webhookAuthIdentity(r *http.Request) (string, string) {
	if !webhookSourceAllowed(r) {
		return "", "source-not-allowed"
	}
	got := strings.TrimSpace(r.Header.Get("X-YnM-Token"))
	if got == "" {
		return "", "token-missing"
	}
	if webhookTokenMatches(got, webhookToken()) {
		return "main", ""
	}
	if webhookTokenMatches(got, claudeWebhookToken()) {
		return "claude", ""
	}
	if webhookToken() == "" && claudeWebhookToken() == "" {
		return "", "token-not-configured"
	}
	return "", "token-mismatch"
}

// Muse webhook rate limit: max 6 üzenet / perc.
// claudeWhatsAppHook sends a WhatsApp-origin Muse reply into the
// SAME group it came from, from the YnM-Muse account only
// (group = opaque key or magyar/csalad alias). Wired by the
// plugin manager; nil = send fails (never falls back to IRC/bot).
var (
	claudeWhatsAppMu   sync.Mutex
	claudeWhatsAppHook func(group, text string) bool
)

func SetClaudeWhatsAppHook(fn func(group, text string) bool) {
	claudeWhatsAppMu.Lock()
	claudeWhatsAppHook = fn
	claudeWhatsAppMu.Unlock()
}

func sendClaudeWhatsApp(group, text string) bool {
	claudeWhatsAppMu.Lock()
	fn := claudeWhatsAppHook
	claudeWhatsAppMu.Unlock()
	return fn != nil && fn(group, text)
}

// claudeReplyRoute: strict source routing (Markus 2026-12-31).
// IRC origin -> IRC only (bot nick YnM-Muse, no prefix), never
// WhatsApp. WhatsApp origin -> WhatsApp via YnM-Muse only.
// Default/unknown/both = IRC only (safe default, no cross-post;
// mixed batches must be sent separately per source).
func claudeReplyRoute(data map[string]interface{}) (irc, whatsapp bool) {
	src, _ := data["Source"].(string)
	switch strings.ToLower(strings.TrimSpace(src)) {
	case "whatsapp", "wa":
		return false, true
	}
	return true, false
}

var (
	claudeWebhookMu    sync.Mutex
	claudeWebhookTimes []time.Time
)

func claudeWebhookRateOK() bool {
	now := time.Now()
	cutoff := now.Add(-time.Minute)
	claudeWebhookMu.Lock()
	defer claudeWebhookMu.Unlock()
	kept := make([]time.Time, 0, len(claudeWebhookTimes))
	for _, t := range claudeWebhookTimes {
		if t.After(cutoff) {
			kept = append(kept, t)
		}
	}
	if len(kept) >= 6 {
		claudeWebhookTimes = kept
		return false
	}
	claudeWebhookTimes = append(kept, now)
	return true
}

// sanitizeClaudeWebhookMessage: egysoros, vezérlőkarakter-mentes,
// max 400 karakteres sima szöveg.
func sanitizeClaudeWebhookMessage(msg string) string {
	msg = strings.Map(func(r rune) rune {
		if r == '\n' || r == '\r' || r == '\t' {
			return ' '
		}
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, msg)
	msg = strings.Join(strings.Fields(msg), " ")
	if runes := []rune(msg); len(runes) > 400 {
		msg = string(runes[:400])
	}
	return msg
}

// webhookSourceAllowed: csak belső hálózat + loopback forrás.
// (A token az elsődleges védelem; ez második réteg.)
func webhookSourceAllowed(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	if ip == nil {
		return false
	}
	return ip.IsLoopback() || ip.IsPrivate()
}

// --- Webhook elutasítás naplókorlát ---
// Ugyanaz a jogosulatlan hívó nem floodolhatja a journal/debug csatornát:
// első alkalommal naplózunk fejlécnevekkel (értékek nélkül), utána
// percenként egy összefoglalóval.
type webhookRejectSeen struct {
	lastSent time.Time
	pending  int
}

var (
	webhookRejectMu        sync.Mutex
	webhookRejectSeenByKey = map[string]*webhookRejectSeen{}
)

func webhookAuthReason(r *http.Request) string {
	if !webhookSourceAllowed(r) {
		return "source-not-allowed"
	}
	expected := webhookToken()
	got := strings.TrimSpace(r.Header.Get("X-YnM-Token"))
	if expected == "" {
		return "token-not-configured"
	}
	if got == "" {
		return "token-missing"
	}
	if subtle.ConstantTimeCompare([]byte(got), []byte(expected)) != 1 {
		return "token-mismatch"
	}
	return ""
}

func logWebhookRateLimited(key, message string) {
	now := time.Now()
	webhookRejectMu.Lock()
	seen, ok := webhookRejectSeenByKey[key]
	if ok && now.Sub(seen.lastSent) < time.Minute {
		seen.pending++
		webhookRejectMu.Unlock()
		return
	}
	pending := 0
	if ok {
		pending = seen.pending
	}
	webhookRejectSeenByKey[key] = &webhookRejectSeen{lastSent: now}
	webhookRejectMu.Unlock()
	if pending > 0 {
		log.Printf("%s (ismétlődött %dx, összevonva)", message, pending)
		return
	}
	log.Print(message)
}

func logWebhookRejected(r *http.Request, reason string) {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	key := host + "|" + reason
	now := time.Now()
	webhookRejectMu.Lock()
	seen, ok := webhookRejectSeenByKey[key]
	if ok && now.Sub(seen.lastSent) < time.Minute {
		seen.pending++
		webhookRejectMu.Unlock()
		return
	}
	pending := 0
	if ok {
		pending = seen.pending
	}
	webhookRejectSeenByKey[key] = &webhookRejectSeen{lastSent: now}
	webhookRejectMu.Unlock()

	names := make([]string, 0, len(r.Header))
	for name := range r.Header {
		names = append(names, name)
	}
	sort.Strings(names)
	ua := strings.TrimSpace(r.UserAgent())
	if len(ua) > 80 {
		ua = ua[:80]
	}
	if pending > 0 {
		log.Printf("[WebhookPlugin] ⛔ Jogosulatlan webhook POST elutasítva (%s, ok: %s, ismétlődött %dx, összevonva, fejlécek: %s, UA: %s)", host, reason, pending, strings.Join(names, ","), ua)
		return
	}
	log.Printf("[WebhookPlugin] ⛔ Jogosulatlan webhook POST elutasítva (%s, ok: %s, fejlécek: %s, UA: %s)", host, reason, strings.Join(names, ","), ua)
}

// isAdultWebhookEvent: felnőtt tartalom címe/leírása soha ne menjen IRC-re.
func isAdultWebhookEvent(data map[string]interface{}) bool {
	for key := range data {
		if strings.EqualFold(key, "Provider_theporndb") {
			return true
		}
	}
	for _, key := range []string{"Path", "Genre", "LibraryName", "OfficialRating"} {
		v, _ := data[key].(string)
		lower := strings.ToLower(v)
		if strings.Contains(lower, "/x/") || strings.Contains(lower, "xxx") ||
			strings.Contains(lower, "adult") || strings.Contains(lower, "porn") ||
			lower == "x" || lower == "nc-17" {
			return true
		}
	}
	if genres, ok := data["Genres"].([]interface{}); ok {
		for _, genre := range genres {
			if s, ok := genre.(string); ok {
				lower := strings.ToLower(s)
				if strings.Contains(lower, "adult") || strings.Contains(lower, "porn") || strings.Contains(lower, "xxx") {
					return true
				}
			}
		}
	}
	return false
}

func (p *WebhookPlugin) handleAIChat(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		json.NewEncoder(w).Encode(map[string]string{"error": "POST kell"})
		return
	}
	if reason := webhookAuthReason(r); reason != "" {
		logWebhookRejected(r, reason)
		w.WriteHeader(http.StatusUnauthorized)
		json.NewEncoder(w).Encode(map[string]string{"error": "Unauthorized"})
		return
	}
	if p.aiChat == nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		json.NewEncoder(w).Encode(map[string]string{"error": "AI nem elerheto"})
		return
	}
	var req struct {
		Message string              `json:"message"`
		History []map[string]string `json:"history"`
		Stream  bool                `json:"stream"`
		Context string              `json:"context"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384)).Decode(&req); err != nil || strings.TrimSpace(req.Message) == "" {
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(map[string]string{"error": "Ures uzenet"})
		return
	}
	if len([]rune(req.Message)) > 1000 {
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(map[string]string{"error": "Tul hosszu uzenet (max 1000 karakter)"})
		return
	}
	if len(req.History) > 10 {
		req.History = req.History[len(req.History)-10:]
	}
	if req.Stream && p.aiChatStream != nil {
		flusher, ok := w.(http.Flusher)
		if !ok {
			w.WriteHeader(http.StatusInternalServerError)
			json.NewEncoder(w).Encode(map[string]string{"error": "streaming nem tamogatott"})
			return
		}
		w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("X-Accel-Buffering", "no")
		w.WriteHeader(http.StatusOK)
		flusher.Flush()
		sendEvent := func(v map[string]string) error {
			b, _ := json.Marshal(v)
			if _, err := fmt.Fprintf(w, "data: %s\n\n", b); err != nil {
				return err
			}
			flusher.Flush()
			return nil
		}
		err := p.aiChatStream(strings.TrimSpace(req.Message), req.History, req.Context, func(chunk string) error {
			return sendEvent(map[string]string{"delta": chunk})
		})
		if err != nil {
			log.Printf("[AIChat] stream hiba: %v", err)
			_ = sendEvent(map[string]string{"error": "Az AI most nem valaszol, probald ujra kesobb."})
			return
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
		flusher.Flush()
		return
	}
	answer, err := p.aiChat(strings.TrimSpace(req.Message), req.History, req.Context)
	if err != nil {
		log.Printf("[AIChat] hiba: %v", err)
		w.WriteHeader(http.StatusBadGateway)
		json.NewEncoder(w).Encode(map[string]string{"error": "Az AI most nem valaszol, probald ujra kesobb."})
		return
	}
	json.NewEncoder(w).Encode(map[string]string{"answer": answer})
}

func NewWebhookPlugin(bot *YnMIrC.Client, discordPlugin *discord.DiscordPlugin) *WebhookPlugin {
	config := loadMediaConfig("YnMConfig/ynm.yaml")
	defChan := "#YnM"
	if chans, ok := config.YnMMedia["default"]; ok && len(chans) > 0 {
		defChan = chans[0]
	}
	return &WebhookPlugin{
		bot:           bot,
		discordPlugin: discordPlugin,
		config:        config,
		defaultChan:   defChan,
	}
}

func loadMediaConfig(path string) MediaConfig {
	var cfg MediaConfig
	data, err := os.ReadFile(path)
	if err != nil {
		log.Printf("[WebhookPlugin] ⚠️ Nem sikerült betölteni a config fájlt (%s): %v", path, err)
		return cfg
	}
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		log.Printf("[WebhookPlugin] ⚠️ Hibás YAML fájl (%s): %v", path, err)
	}
	return cfg
}

func (p *WebhookPlugin) StartHTTP(port string) error {
	mux := http.NewServeMux()
	mux.HandleFunc("/webhook", p.handleWebhook)
	mux.HandleFunc("/ai-chat", p.handleAIChat)
	srv := &http.Server{
		Addr:              ":" + port,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		IdleTimeout:       60 * time.Second,
		// WriteTimeout szándékosan nincs: ai-chat SSE stream.
	}
	p.httpServer = srv
	ln, err := net.Listen("tcp", srv.Addr)
	if err != nil {
		return err
	}
	log.Printf("[WebhookPlugin] Webhook szerver elindult a :%s porton", port)
	go func() {
		if err := srv.Serve(ln); err != nil && err != http.ErrServerClosed {
			log.Printf("[WebhookPlugin] HTTP szerver hiba: %v", err)
		}
	}()
	return nil
}

func (p *WebhookPlugin) StopHTTP() {
	if p.httpServer != nil {
		_ = p.httpServer.Close()
		p.httpServer = nil
		log.Printf("[WebhookPlugin] Webhook szerver leállítva (hot reload)")
	}
}

func (p *WebhookPlugin) handleWebhook(w http.ResponseWriter, r *http.Request) {
	// 🔐 VERIFY TOKEN ELLENŐRZÉS - EZT ADD HOZZÁ!
	if r.Method == http.MethodGet {
		mode := r.URL.Query().Get("hub.mode")
		token := r.URL.Query().Get("hub.verify_token")
		challenge := r.URL.Query().Get("hub.challenge")

		expectedToken := os.Getenv("YNM_WEBHOOK_VERIFY_TOKEN")
		if expectedToken == "" {
			if data, err := os.ReadFile("data/.ynm_bot/webhook_verify_token.txt"); err == nil {
				expectedToken = strings.TrimSpace(string(data))
			}
		}

		if expectedToken != "" && mode == "subscribe" && subtle.ConstantTimeCompare([]byte(token), []byte(expectedToken)) == 1 {
			log.Printf("[WebhookPlugin] ✅ Webhook verified successfully!")
			w.WriteHeader(http.StatusOK)
			w.Write([]byte(challenge))
			return
		}
		log.Printf("[WebhookPlugin] ❌ Verification failed!")
		w.WriteHeader(http.StatusForbidden)
		return
	}

	// --- POST: token + belső forrás kötelező (fail-closed) ---
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	identity, reason := webhookAuthIdentity(r)
	if reason != "" {
		logWebhookRejected(r, reason)
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}
	defer r.Body.Close()

	// 1. Body kiolvasása méretkorláttal (nyers body nem naplózódik)
	bodyBytes, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 256<<10))
	if err != nil {
		log.Printf("[WebhookPlugin] ❌ Hiba a body olvasásánál: %v", err)
		http.Error(w, "Hiba a body olvasásánál", http.StatusBadRequest)
		return
	}

	// 2. Body visszaállítása a JSON dekódoláshoz
	r.Body = io.NopCloser(bytes.NewBuffer(bodyBytes))

	// 3. JSON dekódolás
	var data map[string]interface{}
	if err := json.NewDecoder(r.Body).Decode(&data); err != nil {
		log.Printf("[WebhookPlugin] ❌ Hibás JSON (%d bájt): %v", len(bodyBytes), err)
		http.Error(w, "Hibás JSON", http.StatusBadRequest)
		return
	}

	// --- Muse token scope + Claude típus ---
	// Muse tokennel CSAK Claude típusú sima üzenet mehet, rate
	// limittel, szigorú forrás-routinggal (config nem írhatja felül).
	// A fő token is küldhet Claude típust, ugyanebben a formátumban.
	claudeType, _ := data["NotificationType"].(string)
	if identity == "claude" && claudeType != "Claude" {
		logWebhookRateLimited("claude-scope", "[WebhookPlugin] \u26d4 Muse token csak Claude típusú üzenetet küldhet, elutasítva")
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	if claudeType == "Claude" {
		rawMsg, _ := data["Message"].(string)
		msg := sanitizeClaudeWebhookMessage(rawMsg)
		if msg == "" {
			http.Error(w, "Üres üzenet", http.StatusBadRequest)
			return
		}
		if !claudeWebhookRateOK() {
			http.Error(w, "Too Many Requests", http.StatusTooManyRequests)
			return
		}
		toIRC, toWhatsApp := claudeReplyRoute(data)
		wa := false
		group, _ := data["Group"].(string)
		group = strings.TrimSpace(group)
		if toWhatsApp {
			// Same group it came from, YnM-Muse account only.
			// Empty group = magyar alias (back-compat). A failed
			// WhatsApp send NEVER falls back to IRC or the bot.
			wa = sendClaudeWhatsApp(group, msg)
			if !wa {
				log.Printf("[WebhookPlugin] ⛔ Muse WhatsApp küldés sikertelen (group=%s, irc=false whatsapp=false)", group)
				http.Error(w, "WhatsApp küldés sikertelen", http.StatusBadGateway)
				return
			}
		}
		if toIRC {
			p.bot.SendMessageDirectNoRelay(claudeWebhookChannel, msg) // IRC-only: never relay to WhatsApp/Telegram
		}
		log.Printf("[WebhookPlugin] \u2705 Muse üzenet elküldve: %s group=%s (irc=%v whatsapp=%v)", claudeWebhookChannel, group, toIRC, wa)
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("Webhook feldolgozva"))
		return
	}

	// =================================================================
	// 📱 WhatsApp Webhook (Meta) kezelése
	// =================================================================
	if object, ok := data["object"].(string); ok && object == "whatsapp_business_account" {
		log.Printf("[WebhookPlugin] 📱 WhatsApp üzenet érkezett a Meta-tól")

		// Bejárjuk az entry-ket
		if entries, ok := data["entry"].([]interface{}); ok {
			for _, entry := range entries {
				if entryMap, ok := entry.(map[string]interface{}); ok {
					if changes, ok := entryMap["changes"].([]interface{}); ok {
						for _, change := range changes {
							if changeMap, ok := change.(map[string]interface{}); ok {
								if value, ok := changeMap["value"].(map[string]interface{}); ok {

									// ⭐ ITT A LÉNYEG: contacts és messages kezelése

									// 1. Feladó nevének kiolvasása a contacts tömbből
									senderName := "Ismeretlen"

									if contacts, ok := value["contacts"].([]interface{}); ok && len(contacts) > 0 {
										if contact, ok := contacts[0].(map[string]interface{}); ok {
											if profile, ok := contact["profile"].(map[string]interface{}); ok {
												if name, ok := profile["name"].(string); ok {
													senderName = name
												}
											}
										}
									}

									// 2. Üzenetek kiolvasása a messages tömbből
									if messages, ok := value["messages"].([]interface{}); ok && len(messages) > 0 {
										for _, msg := range messages {
											if msgMap, ok := msg.(map[string]interface{}); ok {
												messageText := ""

												// Üzenet típusának ellenőrzése
												if msgType, ok := msgMap["type"].(string); ok {
													switch msgType {
													case "text":
														if text, ok := msgMap["text"].(map[string]interface{}); ok {
															if body, ok := text["body"].(string); ok {
																messageText = body
															}
														}
													case "image":
														messageText = "📷 Kép"
													case "audio":
														messageText = "🎵 Hangüzenet"
													case "video":
														messageText = "🎥 Videó"
													case "document":
														messageText = "📄 Dokumentum"
													case "location":
														messageText = "📍 Helyzetmegosztás"
													case "contact":
														messageText = "📇 Névjegy"
													case "reaction":
														messageText = "😊 Reakció"
													case "interactive":
														messageText = "🔘 Interaktív üzenet"
													default:
														messageText = fmt.Sprintf("[%s típusú üzenet]", msgType)
													}
												}

												if messageText != "" {
													ircMessage := fmt.Sprintf("[%s] %s", senderName, messageText)
													// Itt használjuk a meglévő sendToAll funkciót
													channels := p.config.YnMMedia["Notify"]
													if len(channels) == 0 {
														channels = []string{p.defaultChan}
													}
													for _, ch := range channels {
														if strings.HasPrefix(ch, "#") {
															p.bot.SendMessage(ch, ircMessage)
														} else if len(ch) >= 17 && len(ch) <= 20 && p.discordPlugin != nil && p.discordPlugin.Adapter != nil {
															p.discordPlugin.Adapter.SendMessage(ch, ircMessage)
														}
													}
													log.Printf("[WebhookPlugin] ✅ WhatsApp üzenet továbbítva: %s", senderName)
												} else {
													log.Printf("[WebhookPlugin] ⚠️ WhatsApp üzenet érkezett, de nem sikerült kiolvasni a szöveget")
												}
											}
										}
									} else {
										log.Printf("[WebhookPlugin] ⚠️ Nincs 'messages' tömb az értékben")
									}
								}
							}
						}
					}
				}
			}
		} else {
			log.Printf("[WebhookPlugin] ⚠️ WhatsApp webhook, de nem található 'entry' mező")
		}

		// Sikeres válasz a Meta felé
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("WhatsApp webhook feldolgozva"))
		return
	}

	// ======================================================

	// 4. Bejövő adatok naplózása
	//log.Printf("")
	//log.Printf("═══════════════════════════════════════════════════════════")
	//log.Printf("[WebhookPlugin] 📥 ÚJ WEBBOOK ÉRKEZETT")
	//log.Printf("[WebhookPlugin] 📄 RAW JSON body:")
	//log.Printf("%s", bodyString)
	//log.Printf("[WebhookPlugin] 📊 Dekódolt JSON mezők:")
	//for key, value := range data {
	//log.Printf("[WebhookPlugin]   %s: %v (típus: %T)", key, value, value)
	//}

	getString := func(key string) string {
		if val, ok := data[key]; ok {
			if s, ok := val.(string); ok {
				return s
			}
		}
		return ""
	}

	notificationType := getString("NotificationType")
	if notificationType == "" {
		// Automatikus detektálás: ha van msg mező és nincs NotificationType, de van heartbeat vagy monitor
		if _, hasMsg := data["msg"]; hasMsg {
			if heartbeat, ok := data["heartbeat"].(map[string]interface{}); ok && heartbeat != nil {
				if monitor, ok := data["monitor"].(map[string]interface{}); ok && monitor != nil {
					notificationType = "Kuma"
					//log.Printf("[WebhookPlugin] 🐻 Uptime Kuma üzenet automatikusan detektálva")
				}
			}
		}

		if notificationType == "" {
			notificationType = "Notify"
		}
	}

	username := getString("NotificationUsername")
	device := getString("DeviceName")
	client := getString("Client")
	ip := getString("RemoteEndPoint")
	name := getString("Name")
	playbackPos := getString("PlaybackPosition")

	ircMessage := ""
	channels := p.config.YnMMedia[notificationType]
	if len(channels) == 0 {
		channels = []string{p.defaultChan}
	}

	sendToAll := func(msg string) {
		for _, ch := range channels {
			if strings.HasPrefix(ch, "#") {
				// IRC csatorna
				p.bot.SendMessage(ch, msg)
				//log.Printf("[IRC] ✅ Üzenet elküldve: %s", ch)
			} else if len(ch) >= 17 && len(ch) <= 20 {
				// Discord channel ID (általában 18-19 számjegy)
				if p.discordPlugin != nil && p.discordPlugin.Adapter != nil {
					err := p.discordPlugin.Adapter.SendMessage(ch, msg)
					if err != nil {
						log.Printf("[Discord] ❌ Hiba üzenetküldéskor (%s): %v", ch, err)
					} else {
						log.Printf("[Discord] ✅ Üzenet elküldve: %s", ch)
					}
				} else {
					log.Printf("[Discord] ⚠️ Discord plugin nincs inicializálva!")
				}
			} else {
				log.Printf("[sendToAll] ⚠️ Ismeretlen csatorna formátum: '%s'", ch)
			}
		}
	}

	if isAdultWebhookEvent(data) {
		logWebhookRateLimited("adult|"+notificationType, "[WebhookPlugin] 🔞 Felnőtt webhook esemény IRC-re nem továbbítva ("+notificationType+")")
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("Webhook feldolgozva"))
		return
	}
	if notificationType == "ItemDeleted" || notificationType == "SessionStart" {
		// Könyvtár-szkennelésnél százasával érkezhet; nem IRC-üzenet,
		// csak napló. Így nem floodolja a csatornát.
		logWebhookRateLimited("silent|"+notificationType, "[WebhookPlugin] ℹ️ "+notificationType+" esemény naplózva, IRC-re nem továbbítva")
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("Webhook feldolgozva"))
		return
	}

	switch notificationType {
	case "Notify":
		msg := getString("Message")

		// Ha nincs Message mező, de van msg (kisbetűs) mező, akkor azt használjuk
		if msg == "" {
			if rawMsg, ok := data["msg"].(string); ok && rawMsg != "" {
				msg = rawMsg
			}
		}

		if msg == "" {
			msg = "Üzenet érkezett, de üres volt."
		}

		ircMessage = fmt.Sprintf("[🤖] 🔔 %s", msg)
		sendToAll(ircMessage)

	case "Guestbook":
		msg := getString("Message")
		if msg == "" {
			msg = "Új vendégkönyv üzenet érkezett."
		}
		key := guestbookDedupeKey(data, msg)
		if !claimGuestbookNotification(key) {
			log.Printf("[WebhookPlugin] 📖 Vendégkönyv duplikátum kihagyva (%s)", key)
			break
		}
		ircMessage = fmt.Sprintf("[🤖] %s", msg)
		sendToAll(ircMessage)

	case "Kuma":
		//log.Printf("[WebhookPlugin] 🐻 Uptime Kuma webhook érkezett")

		var msg string
		monitorName := "Ismeretlen"
		statusText := "❓ Ismeretlen"

		if monitorData, ok := data["monitor"].(map[string]interface{}); ok && monitorData != nil {
			if name, ok := monitorData["name"].(string); ok {
				monitorName = name
			}
		}

		if heartbeatData, ok := data["heartbeat"].(map[string]interface{}); ok && heartbeatData != nil {
			if status, ok := heartbeatData["status"].(float64); ok {
				switch status {
				case 1:
					statusText = "✅ UP"
				case 0:
					statusText = "🔴 DOWN"
				case 2:
					statusText = "⚠️ PENDING"
				}
			}

			if hbMsg, ok := heartbeatData["msg"].(string); ok {
				msg = fmt.Sprintf("[YnM Status] %s - %s: %s", monitorName, statusText, hbMsg)
			} else {
				msg = fmt.Sprintf("[YnM Status] %s - %s", monitorName, statusText)
			}
		}

		if msg == "" {
			// Ha csak sima msg mező van
			if rawMsg, ok := data["msg"].(string); ok {
				msg = fmt.Sprintf("[YnM Status] %s", rawMsg)
			} else {
				msg = "[YnM Status] Állapotváltozás"
			}
		}

		//log.Printf("[WebhookPlugin] 🐻 Kuma üzenet: %s", msg)
		ircMessage = fmt.Sprintf("[🤖] 📊 %s - https://up.ynm.hu", msg)
		sendToAll(ircMessage)

	case "AuthenticationSuccess":
		lastLoginRaw := getString("LastLoginDate")
		lastActivityRaw := getString("LastActivityDate")
		lastLoginTime, err := time.Parse(time.RFC3339Nano, lastLoginRaw)
		if err != nil {
			lastLoginTime = time.Now()
		}
		lastActivityTime, err := time.Parse(time.RFC3339Nano, lastActivityRaw)
		if err != nil {
			lastActivityTime = time.Now()
		}
		lastLoginLocal := lastLoginTime.Local().Format("2006-01-02 15:04:05")
		lastActivityLocal := lastActivityTime.Local().Format("2006-01-02 15:04:05")
		ircMessage = fmt.Sprintf(
			"[YnM Media] 🔐 %s | 🖥️ %s | 💻 %s | 🌐 %s | ⏰ Bejelentkezés: %s | 🕓 Aktivitás: %s",
			username, device, client, ip, lastLoginLocal, lastActivityLocal)
		sendToAll(ircMessage)

	case "UserCreated":
		ircMessage = fmt.Sprintf("[YnM Media] 👤 Új felhasználó lett hozzáadva: %s", username)
		sendToAll(ircMessage)

	case "UserDeleted":
		ircMessage = fmt.Sprintf("[YnM Media] ❌ Felhasználó törölve: %s", username)
		sendToAll(ircMessage)

	case "UserPasswordChanged":
		ircMessage = fmt.Sprintf("[YnM Media] 🔑 %s jelszava megváltozott!", username)
		sendToAll(ircMessage)

	case "PlaybackStart":
		itemType, _ := data["ItemType"].(string)
		if strings.ToLower(itemType) == "audio" {
			//log.Printf("[WebhookPlugin] 🔊 Audio lejátszás, ignorálva")
			return
		}
		year := getString("Year")
		clientName := getString("ClientName")
		ircMessage = fmt.Sprintf("[YnM Media] ▶ Lejátszás indult: %s (%s) | Felhasználó: %s | Eszköz: %s | IP: %s | Kliens: %s",
			name, year, username, device, ip, clientName)
		sendToAll(ircMessage)

	case "PlaybackStop":
		itemType, _ := data["ItemType"].(string)
		if strings.ToLower(itemType) == "audio" {
			//log.Printf("[WebhookPlugin] 🔊 Audio lejátszás leállt, ignorálva")
			return
		}
		ircMessage = fmt.Sprintf("[YnM Media] ⏹️ Lejátszás leállt: %s | Felhasználó: %s | Eszköz: %s | IP: %s | Pozíció: %s",
			name, username, device, ip, playbackPos)
		sendToAll(ircMessage)

	case "ItemAdded":
		title := cleanTitle(getString("Name"))
		if title == "" {
			title = "Ismeretlen cím"
		}
		genre := getString("Genre")
		if genre == "" {
			genre = "Ismeretlen"
		}
		timestamp := getString("Timestamp")
		if timestamp == "" {
			timestamp = time.Now().Format(time.RFC3339)
		}
		category := getString("Category")
		if category == "" {
			category = "✅ Film"
		}
		runtime := getString("RunTime")
		if runtime == "" {
			runtime = "n.a."
		}
		year := getString("Year")
		if year == "" {
			year = "Ismeretlen év"
		}
		overview := getString("Overview")
		if len(overview) > 300 {
			overview = overview[:297] + "..."
		}

		sendToAll(fmt.Sprintf("「 ✦ %s ✦ 」 | 🎭: %s", title, genre))
		sendToAll(fmt.Sprintf("👆: %s | 📂: %s", timestamp, category))
		sendToAll(fmt.Sprintf("⏰: %s | 📅: %s 🎥", runtime, year))
		if overview != "" {
			sendToAll("📝: " + overview)
		}

	default:
		ircMessage = fmt.Sprintf("[YnM Media] ❓ Ismeretlen esemény: %s | Felhasználó: %s | Cím: %s | Eszköz: %s | Kliense: %s | IP: %s | Pozíció: %s",
			notificationType, username, name, device, client, ip, playbackPos)
		sendToAll(ircMessage)
	}

	//log.Printf("[WebhookPlugin] ✅ Webhook feldolgozva: %s", notificationType)
	//log.Printf("═══════════════════════════════════════════════════════════")
	//log.Printf("")

	w.WriteHeader(http.StatusOK)
	w.Write([]byte("Webhook feldolgozva"))
}

func (p *WebhookPlugin) HandleMessage(msg YnMIrC.Message) string {
	return ""
}

func (p *WebhookPlugin) OnTick() []YnMIrC.Message {
	return nil
}

func cleanTitle(rawTitle string) string {
	unwanted := []string{
		"xxx", "dvdrip", "xvid", "x264", "h264", "hdrip", "webrip", "bluray", "brrip", "hunsub", "hundub", "vhsrip",
		"pornoloverblog", "1080p", "720p", "576p", "480p", "hdtv", "-", "_",
	}
	lower := strings.ToLower(rawTitle)
	for _, word := range unwanted {
		lower = strings.ReplaceAll(lower, word, "")
	}
	clean := regexp.MustCompile(`[^a-zA-Z0-9áéíóöőúüűÁÉÍÓÖŐÚÜŰ\s]`).ReplaceAllString(lower, " ")
	clean = strings.Join(strings.Fields(clean), " ")
	return strings.Title(clean)
}
