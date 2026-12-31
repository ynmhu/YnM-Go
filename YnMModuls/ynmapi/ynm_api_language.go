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

import (
	"encoding/json"
	"net/http"
	"os"
	"regexp"

	"git.ynm.hu/markus/YnM-Go/YnMLang"
)

// Közös bot-alapnyelv API (admin/owner, panel localhostról hívja).
// GET: aktuális alapnyelv. POST {"language":"hu|ro|en|ru|de"}: azonnal érvényes
// azoknak, akiknek nincs egyéni !lang választásuk; configba is mentődik.
func (p *YnMApiPlugin) handleLanguage(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	switch r.Method {
	case http.MethodGet:
		json.NewEncoder(w).Encode(map[string]interface{}{"success": true, "language": YnMLang.GlobalDefaultLang(), "default": YnMLang.DefaultLang})
	case http.MethodPost:
		var req struct {
			Language string `json:"language"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": "invalid request"})
			return
		}
		lang := YnMLang.NormalizeLang(req.Language)
		if lang == "" {
			w.WriteHeader(http.StatusBadRequest)
			json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": "language must be hu, ro, en, ru or de"})
			return
		}
		if err := YnMLang.SetGlobalDefaultLang(lang); err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": err.Error()})
			return
		}
		// Config szinkron (default_language), backuppal, 600 joggal.
		const cfgPath = "YnMConfig/ynm.yaml"
		if data, err := os.ReadFile(cfgPath); err == nil {
			re := regexp.MustCompile(`(?m)^(default_language:\s*)"?(hu|ro|en|ru|de)"?`)
			if re.Match(data) {
				_ = os.WriteFile(cfgPath+".bak-language", data, 0600)
				_ = os.WriteFile(cfgPath, re.ReplaceAll(data, []byte("${1}\""+lang+"\"")), 0600)
			}
		}
		if p.cfg != nil {
			p.cfg.DefaultLanguage = lang
		}
		json.NewEncoder(w).Encode(map[string]interface{}{"success": true, "language": lang, "message": "Bot default language updated immediately for users without a personal !lang choice."})
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}
