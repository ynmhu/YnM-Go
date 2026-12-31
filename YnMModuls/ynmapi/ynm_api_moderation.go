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
	"strings"

	"git.ynm.hu/markus/YnM-Go/YnMDb"
)

// Channel protection settings for the panel (Márkus, 2026-12-30):
// GET /channels/protection?channel=%23YnM returns the settings,
// POST with the same JSON shape saves them (mod/admin/owner only,
// enforced by the route role plus the check below). Protections are
// off by default per channel; saving takes effect immediately.

func (p *YnMApiPlugin) handleChannelProtection(w http.ResponseWriter, r *http.Request) {
	if p.adminPlugin == nil || p.adminPlugin.Db == nil {
		writeBanJSON(w, http.StatusServiceUnavailable, map[string]interface{}{
			"success": false, "error": "db unavailable",
		})
		return
	}
	db := p.adminPlugin.Db
	username := strings.TrimSpace(r.Header.Get("X-Username"))
	role := strings.ToLower(strings.TrimSpace(p.getUserRole(username)))

	switch r.Method {
	case http.MethodGet:
		channel := strings.TrimSpace(r.URL.Query().Get("channel"))
		if !strings.HasPrefix(channel, "#") && !strings.HasPrefix(channel, "&") {
			writeBanJSON(w, http.StatusBadRequest, map[string]interface{}{
				"success": false, "error": "invalid channel",
			})
			return
		}
		settings, err := db.GetProtectionSettings(channel)
		if err != nil {
			writeBanJSON(w, http.StatusInternalServerError, map[string]interface{}{
				"success": false, "error": "settings load failed",
			})
			return
		}
		lists := map[string]interface{}{}
		for _, lt := range []string{"exempt", "invite", "gag"} {
			entries, _ := db.ListModListEntries(channel, lt)
			items := []map[string]interface{}{}
			for _, e := range entries {
				items = append(items, map[string]interface{}{
					"id": e.ID, "mask": e.Mask, "set_by": e.SetBy, "reason": e.Reason,
				})
			}
			lists[lt] = items
		}
		writeBanJSON(w, http.StatusOK, map[string]interface{}{
			"success": true, "settings": settings, "lists": lists,
			"can_edit": canModifyChannelBans(role),
		})
	case http.MethodPost:
		if !canModifyChannelBans(role) {
			writeBanJSON(w, http.StatusForbidden, map[string]interface{}{
				"success": false, "error": "mod/admin/owner required",
			})
			return
		}
		var settings YnMDb.ProtectionSettings
		if err := json.NewDecoder(r.Body).Decode(&settings); err != nil {
			writeBanJSON(w, http.StatusBadRequest, map[string]interface{}{
				"success": false, "error": "invalid json",
			})
			return
		}
		settings.Channel = strings.TrimSpace(settings.Channel)
		if !strings.HasPrefix(settings.Channel, "#") && !strings.HasPrefix(settings.Channel, "&") {
			writeBanJSON(w, http.StatusBadRequest, map[string]interface{}{
				"success": false, "error": "invalid channel",
			})
			return
		}
		if len(settings.Badwords) > 4000 || len(settings.BadnickPatterns) > 2000 || len(settings.BadhostPatterns) > 2000 {
			writeBanJSON(w, http.StatusBadRequest, map[string]interface{}{
				"success": false, "error": "pattern list too long",
			})
			return
		}
		if err := db.SaveProtectionSettings(settings); err != nil {
			writeBanJSON(w, http.StatusInternalServerError, map[string]interface{}{
				"success": false, "error": "settings save failed",
			})
			return
		}
		_ = db.AddBotLog(username, "protection-settings", "", settings.Channel, settings.Channel, "panel")
		saved, _ := db.GetProtectionSettings(settings.Channel)
		writeBanJSON(w, http.StatusOK, map[string]interface{}{
			"success": true, "settings": saved,
		})
	default:
		writeBanJSON(w, http.StatusMethodNotAllowed, map[string]interface{}{
			"success": false, "error": "Method not allowed",
		})
	}
}
