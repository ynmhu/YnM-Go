package ynmapi

// WhatsApp owner console API.
//
// GET  /whatsapp/console                 -> session state
// POST /whatsapp/console {"action":"pair"}       -> start QR pairing
// POST /whatsapp/console {"action":"connect"}    -> reconnect session
// POST /whatsapp/console {"action":"disconnect"} -> manual disconnect
//
// OWNER ONLY (global role): the QR code pairs a WhatsApp account to
// the bot, so no admin/mod/vip and no localhost bypass. Responses
// are no-store; the QR code is never logged.

import (
	"encoding/json"
	"net/http"

	"git.ynm.hu/markus/YnM-Go/YnMModuls/whatsapp"
)

func (p *YnMApiPlugin) handleWhatsAppConsole(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	username := r.Header.Get("X-Username")

	plugin := whatsapp.Console()
	if plugin == nil {
		json.NewEncoder(w).Encode(map[string]interface{}{
			"success": true,
			"status":  map[string]interface{}{"enabled": false, "connected": false, "logged_in": false},
			"message": "WhatsApp modul nincs bekapcsolva (enable_whatsapp).",
		})
		return
	}

	switch r.Method {
	case http.MethodGet:
		json.NewEncoder(w).Encode(map[string]interface{}{
			"success": true, "status": plugin.Status(),
		})
	case http.MethodPost:
		var req struct {
			Action string `json:"action"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "Invalid JSON", http.StatusBadRequest)
			return
		}
		var status whatsapp.ConsoleStatus
		var err error
		switch req.Action {
		case "pair":
			p.logAudit(username, "📱 WHATSAPP_QR_PAIR_START", r.RemoteAddr, "Owner started WhatsApp QR pairing")
			status, err = plugin.StartPairing()
		case "connect":
			p.logAudit(username, "📱 WHATSAPP_CONNECT", r.RemoteAddr, "Owner reconnected WhatsApp")
			status, err = plugin.Connect()
		case "disconnect":
			p.logAudit(username, "📱 WHATSAPP_DISCONNECT", r.RemoteAddr, "Owner disconnected WhatsApp")
			status = plugin.Disconnect()
		default:
			http.Error(w, "Unknown action", http.StatusBadRequest)
			return
		}
		if err != nil {
			w.WriteHeader(http.StatusBadGateway)
			json.NewEncoder(w).Encode(map[string]interface{}{
				"success": false, "error": err.Error(), "status": status,
			})
			return
		}
		json.NewEncoder(w).Encode(map[string]interface{}{
			"success": true, "status": status,
		})
	default:
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}
