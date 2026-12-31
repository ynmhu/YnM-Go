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

// Telegram owner console API (Márkus, 2026-12-31).
//
// GET  /telegram/console -> status (bot username, relay, users;
//                           NEVER the token)
// POST /telegram/console -> save settings; bot_token is write-only
//                           (empty = keep, "-" = clear)
//
// OWNER ONLY (global role), no-store responses, audit without
// token/IDs in the log line.

import (
	"encoding/json"
	"net/http"

	"git.ynm.hu/markus/YnM-Go/YnMModuls/telegram"
)

func (p *YnMApiPlugin) handleTelegramConsole(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	username := r.Header.Get("X-Username")

	plugin := telegram.Console()
	if plugin == nil {
		json.NewEncoder(w).Encode(map[string]interface{}{
			"success": true,
			"status": map[string]interface{}{
				"enabled": false, "configured": false, "connected": false,
				"relay": []interface{}{}, "users": []interface{}{},
			},
			"message": "Telegram modul nincs bekapcsolva (enable_telegram).",
		})
		return
	}

	switch r.Method {
	case http.MethodGet:
		json.NewEncoder(w).Encode(map[string]interface{}{
			"success": true, "status": plugin.Status(),
		})
	case http.MethodPost:
		var req telegram.Settings
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&req); err != nil {
			http.Error(w, "Invalid JSON", http.StatusBadRequest)
			return
		}
		status, err := plugin.ApplySettings(req)
		if err != nil {
			w.WriteHeader(http.StatusUnprocessableEntity)
			json.NewEncoder(w).Encode(map[string]interface{}{
				"success": false, "error": err.Error(), "status": status,
			})
			return
		}
		// Audit: no token, no Telegram IDs.
		p.logAudit(username, "📱 TELEGRAM_SETTINGS", r.RemoteAddr, "Owner saved Telegram settings")
		json.NewEncoder(w).Encode(map[string]interface{}{
			"success": true, "status": status,
		})
	default:
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}
