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

package ynmapi

// POST {botPrefix}/transcribe – WhatsApp hangüzenet átírás a bridge számára.
// Védelem: dedikált shared secret (X-YnM-Secret fejléc, constant-time
// összehasonlítás), NEM session token és NEM localhost bypass.
// Alapból kikapcsolva: config transcribe.enabled + transcribe.shared_secret
// kell hozzá. Az átírás OpenRouter /audio/transcriptions végponton megy a
// meglévő openai.api_key kulccsal (fizetős, másodperc alapú).
// Naplóba csak méret/hossz kerül, tartalom soha.

import (
	"bytes"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"strings"
	"time"
)

const transcribeMaxBytes = 10 << 20 // 10 MB

func (p *YnMApiPlugin) handleTranscribe(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if p.cfg == nil || !p.cfg.Transcribe.Enabled ||
		strings.TrimSpace(p.cfg.Transcribe.SharedSecret) == "" {
		http.Error(w, "Transcribe disabled", http.StatusServiceUnavailable)
		return
	}
	secret := r.Header.Get("X-YnM-Secret")
	if subtle.ConstantTimeCompare([]byte(secret), []byte(p.cfg.Transcribe.SharedSecret)) != 1 {
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}
	if strings.TrimSpace(p.cfg.OpenAI.APIKey) == "" {
		http.Error(w, "AI provider not configured", http.StatusServiceUnavailable)
		return
	}
	audio, err := io.ReadAll(io.LimitReader(r.Body, transcribeMaxBytes+1))
	if err != nil || len(audio) == 0 {
		http.Error(w, "Empty audio", http.StatusBadRequest)
		return
	}
	if len(audio) > transcribeMaxBytes {
		http.Error(w, "Audio too large", http.StatusRequestEntityTooLarge)
		return
	}
	model := strings.TrimSpace(p.cfg.Transcribe.Model)
	if model == "" {
		model = "openai/whisper-large-v3"
	}
	payload := map[string]interface{}{
		"model": model,
		"input_audio": map[string]string{
			"data":   base64.StdEncoding.EncodeToString(audio),
			"format": "ogg",
		},
	}
	if lang := strings.TrimSpace(p.cfg.Transcribe.Language); lang != "" {
		payload["language"] = lang
	}
	body, _ := json.Marshal(payload)
	req, err := http.NewRequest(http.MethodPost,
		"https://openrouter.ai/api/v1/audio/transcriptions", bytes.NewReader(body))
	if err != nil {
		http.Error(w, "Provider error", http.StatusBadGateway)
		return
	}
	req.Header.Set("Authorization", "Bearer "+p.cfg.OpenAI.APIKey)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("HTTP-Referer", "https://ynm-go.ynm.hu")
	req.Header.Set("X-Title", "YnM-Go")
	client := &http.Client{Timeout: 90 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		log.Printf("🎙️ Transcribe provider hiba: %v", err)
		http.Error(w, "Provider unreachable", http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		log.Printf("🎙️ Transcribe provider HTTP %d (audio %d byte)", resp.StatusCode, len(audio))
		http.Error(w, "Provider error", http.StatusBadGateway)
		return
	}
	var result struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(respBody, &result); err != nil || strings.TrimSpace(result.Text) == "" {
		http.Error(w, "Empty transcription", http.StatusBadGateway)
		return
	}
	log.Printf("🎙️ Hangüzenet átírva (%d byte audio, %d karakter szöveg)", len(audio), len(result.Text))
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{"text": strings.TrimSpace(result.Text)})
}
