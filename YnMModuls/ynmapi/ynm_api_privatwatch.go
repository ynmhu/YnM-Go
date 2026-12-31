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

// #YnM-Go-Privat figyelés beállításai panel Bot Control oldalról
// (Márkus, 2026-12-31): cél szoba, owner neve, figyelt szavak.
// Owner/admin, mentés YnMConfig/privat-watch.yaml (0600), restart
// nélkül érvényes (privatwatch mtime cache).

import (
	"encoding/json"
	"net/http"
	"strings"

	"git.ynm.hu/markus/YnM-Go/internal/privatwatch"
)

func (p *YnMApiPlugin) handlePrivatWatch(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	username := r.Header.Get("X-Username")
	switch r.Method {
	case http.MethodGet:
		json.NewEncoder(w).Encode(map[string]interface{}{
			"success": true, "settings": privatwatch.LoadConfig(),
		})
	case http.MethodPost:
		var body struct {
			Enabled   *bool    `json:"enabled"`
			Channel   *string  `json:"channel"`
			OwnerName string   `json:"owner_name"`
			Keywords  []string `json:"keywords"`
			// Panel textarea: soronként vagy vesszővel elválasztva.
			KeywordsText string `json:"keywords_text"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10)).Decode(&body); err != nil {
			mainBotError(w, http.StatusBadRequest, "Érvénytelen JSON")
			return
		}
		cfg := privatwatch.LoadConfig()
		oldChannel := cfg.Channel
		if body.Enabled != nil {
			cfg.Enabled = *body.Enabled
		}
		if body.Channel != nil {
			cfg.Channel = strings.TrimSpace(*body.Channel)
		}
		// Szoba nélkül a privat figyelés nem aktiválható (Márkus).
		if cfg.Enabled && strings.TrimSpace(cfg.Channel) == "" {
			mainBotError(w, http.StatusBadRequest, "privat figyelés csak kiválasztott szobával aktiválható (Bot vezérlés)")
			return
		}
		if strings.TrimSpace(body.OwnerName) != "" {
			cfg.OwnerName = body.OwnerName
		}
		if body.Keywords != nil {
			cfg.Keywords = body.Keywords
		}
		if body.KeywordsText != "" {
			cfg.Keywords = strings.FieldsFunc(body.KeywordsText, func(r rune) bool {
				return r == '\n' || r == '\r' || r == ','
			})
		}
		saved, err := privatwatch.SaveConfig(cfg)
		if err != nil {
			mainBotError(w, http.StatusBadRequest, err.Error())
			return
		}
		// Szoba változás szinkron: lista + join/part azonnal.
		p.syncProtectedRoomChange(oldChannel, saved.Channel)
		if p.client != nil && saved.Channel != "" && p.client.IsConnected() && !p.client.InChannel(saved.Channel) {
			p.client.Join(saved.Channel)
		}
		p.logAudit(username, "👁 PRIVAT_WATCH", r.RemoteAddr,
			"szoba="+saved.Channel+" szavak="+strings.Join(saved.Keywords, ","))
		json.NewEncoder(w).Encode(map[string]interface{}{
			"success": true, "settings": saved,
			"message": "Mentve, restart nélkül érvényes.",
		})
	default:
		mainBotError(w, http.StatusMethodNotAllowed, "Method not allowed")
	}
}
