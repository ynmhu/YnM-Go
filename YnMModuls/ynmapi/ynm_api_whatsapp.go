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
		case "pair_ynm":
			p.logAudit(username, "📱 WHATSAPP_YNM_QR_PAIR_START", r.RemoteAddr, "Owner started YnM WhatsApp QR pairing")
			var ynmSt whatsapp.YnMAccountStatus
			ynmSt, err = plugin.StartYnMPairing()
			status = plugin.Status()
			status.YnMAccount = &ynmSt
		case "connect_ynm":
			p.logAudit(username, "📱 WHATSAPP_YNM_CONNECT", r.RemoteAddr, "Owner reconnected YnM WhatsApp")
			var ynmSt whatsapp.YnMAccountStatus
			ynmSt, err = plugin.ConnectYnMAccount()
			status = plugin.Status()
			status.YnMAccount = &ynmSt
		case "disconnect_ynm":
			p.logAudit(username, "📱 WHATSAPP_YNM_DISCONNECT", r.RemoteAddr, "Owner disconnected YnM WhatsApp")
			ynmSt := plugin.DisconnectYnMAccount()
			status = plugin.Status()
			status.YnMAccount = &ynmSt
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

// GET  /whatsapp/groups -> joined groups + mapping + puppet states
// POST /whatsapp/groups {jid, channel} -> map/unmap (owner only;
// group JID appears only in this owner response, never in logs)
// POST /whatsapp/groups/puppet {channel, enabled} -> puppet toggle
func (p *YnMApiPlugin) handleWhatsAppGroups(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	plugin := whatsapp.Console()
	if plugin == nil {
		json.NewEncoder(w).Encode(map[string]interface{}{
			"success": false, "error": "WhatsApp modul nincs bekapcsolva.",
		})
		return
	}
	switch r.Method {
	case http.MethodGet:
		groups, err := plugin.ListGroups()
		if err != nil {
			w.WriteHeader(http.StatusBadGateway)
			json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": "csoportlista nem elérhető"})
			return
		}
		json.NewEncoder(w).Encode(map[string]interface{}{
			"success": true, "groups": groups, "puppets": plugin.PuppetStates(), "puppet_auto": plugin.PuppetAutoEnabled(),
		})
	case http.MethodPost:
		var req struct {
			JID     string `json:"jid"`
			Channel string `json:"channel"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "Invalid JSON", http.StatusBadRequest)
			return
		}
		if err := plugin.SetGroupChannel(req.JID, req.Channel); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": err.Error()})
			return
		}
		p.logAudit(r.Header.Get("X-Username"), "📱 WHATSAPP_GROUP_MAP", r.RemoteAddr, "WhatsApp group mapped to "+req.Channel)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"success": true, "jid": req.JID, "channel": req.Channel,
		})
	default:
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}

func (p *YnMApiPlugin) handleWhatsAppGroupPuppet(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	plugin := whatsapp.Console()
	if plugin == nil {
		json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": "WhatsApp modul nincs bekapcsolva."})
		return
	}
	var req struct {
		Channel string `json:"channel"`
		Enabled bool   `json:"enabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid JSON", http.StatusBadRequest)
		return
	}
	if err := plugin.SetPuppetChannel(req.Channel, req.Enabled); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": err.Error()})
		return
	}
	p.logAudit(r.Header.Get("X-Username"), "📱 WHATSAPP_PUPPET_TOGGLE", r.RemoteAddr, "Puppet toggle "+req.Channel)
	json.NewEncoder(w).Encode(map[string]interface{}{
		"success": true, "channel": req.Channel, "enabled": req.Enabled,
	})
}

// POST /whatsapp/groups/puppet-auto {enabled} -> auto-connect +
// persistent puppets on/off (owner only, panel switch).
func (p *YnMApiPlugin) handleWhatsAppPuppetAuto(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	plugin := whatsapp.Console()
	if plugin == nil {
		json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": "WhatsApp modul nincs bekapcsolva."})
		return
	}
	var req struct {
		Enabled bool `json:"enabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid JSON", http.StatusBadRequest)
		return
	}
	if err := plugin.SetPuppetAuto(req.Enabled); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": err.Error()})
		return
	}
	p.logAudit(r.Header.Get("X-Username"), "📱 WHATSAPP_PUPPET_AUTO", r.RemoteAddr, "Puppet auto toggle")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"success": true, "enabled": plugin.PuppetAutoEnabled(),
	})
}

// POST /whatsapp/groups/relay-direction {jid, direction} ->
// per-pair relay direction (owner only; JID never logged).
func (p *YnMApiPlugin) handleWhatsAppGroupRelayDirection(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	plugin := whatsapp.Console()
	if plugin == nil {
		json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": "WhatsApp modul nincs bekapcsolva."})
		return
	}
	var req struct {
		JID       string `json:"jid"`
		Direction string `json:"direction"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid JSON", http.StatusBadRequest)
		return
	}
	if err := plugin.SetGroupRelayDirection(req.JID, req.Direction); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": err.Error()})
		return
	}
	p.logAudit(r.Header.Get("X-Username"), "📱 WHATSAPP_RELAY_DIRECTION", r.RemoteAddr, "Relay direction "+req.Direction)
	json.NewEncoder(w).Encode(map[string]interface{}{
		"success": true, "direction": req.Direction,
	})
}
