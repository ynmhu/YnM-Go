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

// AI providers panel API.
//
// GET  /ai-providers -> provider list, API keys MASKED (never raw)
// POST /ai-providers {"providers":[{id,enabled,model,base_url,
//        api_key,clear_key}]} -> save own keys (empty api_key keeps
//        the saved one, clear_key removes it)
//
// OWNER ONLY (global role, no localhost bypass): keys are the
// installer's own secrets, stored in the private
// YnMConfig/ai-providers.yaml (0600, gitignored). Responses are
// no-store and keys are never logged.

import (
	"encoding/json"
	"net/http"

	"git.ynm.hu/markus/YnM-Go/YnMModuls/aiproviders"
)

func (p *YnMApiPlugin) handleAIProviders(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")

	switch r.Method {
	case http.MethodGet:
		cfg, err := aiproviders.Load()
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": err.Error()})
			return
		}
		json.NewEncoder(w).Encode(map[string]interface{}{
			"success": true, "providers": cfg.Views(),
		})
	case http.MethodPost:
		var body struct {
			Providers []aiproviders.Update `json:"providers"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&body); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": "Érvénytelen JSON"})
			return
		}
		cfg, err := aiproviders.Apply(body.Providers)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": err.Error()})
			return
		}
		json.NewEncoder(w).Encode(map[string]interface{}{
			"success": true, "providers": cfg.Views(),
			"message": "AI providerek elmentve. A kulcsok privát configban (0600) vannak, a parancsok azonnal használják.",
		})
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
		json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": "Method not allowed"})
	}
}
