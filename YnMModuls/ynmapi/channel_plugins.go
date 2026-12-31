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

// Plugin activation + minimum level per server and per room
// (Márkus, 2026-12-31). GET ?server=main|<slave>&channel=#room
// lists every plugin with effective state plus the raw server
// and room settings (null = inherit). POST sets one scope:
// {server, channel, name, scope:"server"|"room",
//  enabled:true|false|null, min_level:0..4|null}.
// Default is OFF everywhere; room wins over server; with the
// server off a room can still be enabled on its own. Global
// disable always wins. Changes apply immediately (dispatch
// reads the DB per command), no restart needed.

type channelPluginState struct {
	Name          string `json:"name"`
	Enabled       bool   `json:"enabled"`
	GlobalEnabled bool   `json:"global_enabled"`
	Protected     bool   `json:"protected"`
	ServerActive  *bool  `json:"server_active"`
	RoomActive    *bool  `json:"room_active"`
	ServerMin     *int   `json:"server_min"`
	RoomMin       *int   `json:"room_min"`
	EffectiveMin  *int   `json:"effective_min"`
}

func (p *YnMApiPlugin) handleChannelPlugins(w http.ResponseWriter, r *http.Request) {
	if p.adminPlugin == nil || p.adminPlugin.Db == nil {
		http.Error(w, `{"success":false,"error":"db unavailable"}`, http.StatusServiceUnavailable)
		return
	}
	db := p.adminPlugin.Db
	globals := map[string]bool{}
	for _, st := range p.pluginStates() {
		globals[strings.ToLower(st.Name)] = st.Enabled
	}
	switch r.Method {
	case http.MethodGet:
		server := YnMDb.PluginScopeKeyServer(r.URL.Query().Get("server"))
		channel := strings.TrimSpace(r.URL.Query().Get("channel"))
		if channel != "" && !strings.HasPrefix(channel, "#") && !strings.HasPrefix(channel, "&") {
			http.Error(w, `{"success":false,"error":"invalid channel"}`, http.StatusBadRequest)
			return
		}
		serverStates, err := db.PluginScopeStates(YnMDb.PluginScopeServer, server)
		if err != nil {
			http.Error(w, `{"success":false,"error":"db error"}`, http.StatusInternalServerError)
			return
		}
		roomStates := map[string]YnMDb.PluginScopeState{}
		if channel != "" {
			roomStates, err = db.PluginScopeStates(YnMDb.PluginScopeRoom, YnMDb.PluginScopeKeyRoom(server, channel))
			if err != nil {
				http.Error(w, `{"success":false,"error":"db error"}`, http.StatusInternalServerError)
				return
			}
		}
		plugins := []channelPluginState{}
		for _, st := range p.pluginStates() {
			key := strings.ToLower(st.Name)
			effective, _ := db.PluginScopeActive(server, channel, key)
			row := channelPluginState{
				Name:          st.Name,
				Enabled:       effective,
				GlobalEnabled: st.Enabled,
				Protected:     st.Protected,
			}
			if s, ok := serverStates[key]; ok {
				row.ServerActive, row.ServerMin = s.Active, s.MinLevel
			}
			if s, ok := roomStates[key]; ok {
				row.RoomActive, row.RoomMin = s.Active, s.MinLevel
			}
			if lvl, ok, err := db.PluginScopeMinLevel(server, channel, key); err == nil && ok {
				row.EffectiveMin = &lvl
			}
			plugins = append(plugins, row)
		}
		writeChannelJSON(w, map[string]interface{}{
			"success": true, "server": server, "channel": channel, "plugins": plugins,
		})
	case http.MethodPost:
		var req struct {
			Server   string `json:"server"`
			Channel  string `json:"channel"`
			Name     string `json:"name"`
			Scope    string `json:"scope"`
			Enabled  *bool  `json:"enabled"`
			MinLevel *int   `json:"min_level"`
			HasMin   bool   `json:"-"`
		}
		var raw map[string]json.RawMessage
		body := json.NewDecoder(r.Body)
		if err := body.Decode(&raw); err != nil {
			http.Error(w, `{"success":false,"error":"invalid json"}`, http.StatusBadRequest)
			return
		}
		blob, _ := json.Marshal(raw)
		if err := json.Unmarshal(blob, &req); err != nil {
			http.Error(w, `{"success":false,"error":"invalid json"}`, http.StatusBadRequest)
			return
		}
		_, hasEnabled := raw["enabled"]
		_, hasMin := raw["min_level"]
		req.Server = YnMDb.PluginScopeKeyServer(req.Server)
		req.Channel = strings.TrimSpace(req.Channel)
		req.Name = strings.ToLower(strings.TrimSpace(req.Name))
		req.Scope = strings.ToLower(strings.TrimSpace(req.Scope))
		if req.Scope == "" {
			req.Scope = YnMDb.PluginScopeRoom
		}
		if req.Scope != YnMDb.PluginScopeServer && req.Scope != YnMDb.PluginScopeRoom {
			http.Error(w, `{"success":false,"error":"invalid scope"}`, http.StatusBadRequest)
			return
		}
		if req.Scope == YnMDb.PluginScopeRoom &&
			!strings.HasPrefix(req.Channel, "#") && !strings.HasPrefix(req.Channel, "&") {
			http.Error(w, `{"success":false,"error":"invalid channel"}`, http.StatusBadRequest)
			return
		}
		globalEnabled, known := globals[req.Name]
		if !known {
			http.Error(w, `{"success":false,"error":"unknown plugin"}`, http.StatusBadRequest)
			return
		}
		if hasEnabled && req.Enabled != nil && *req.Enabled && !globalEnabled {
			http.Error(w, `{"success":false,"error":"plugin is globally disabled"}`, http.StatusConflict)
			return
		}
		if hasEnabled && req.Enabled != nil && !*req.Enabled && protectedPlugins[req.Name] {
			http.Error(w, `{"success":false,"error":"protected plugin"}`, http.StatusForbidden)
			return
		}
		if hasMin && req.MinLevel != nil && (*req.MinLevel < 0 || *req.MinLevel > 4) {
			http.Error(w, `{"success":false,"error":"invalid min_level"}`, http.StatusBadRequest)
			return
		}
		// Merge with the existing row so setting activation does
		// not clear the minimum level and vice versa. An explicit
		// null clears that field back to inherit.
		scopeKey := req.Server
		if req.Scope == YnMDb.PluginScopeRoom {
			scopeKey = YnMDb.PluginScopeKeyRoom(req.Server, req.Channel)
		}
		states, err := db.PluginScopeStates(req.Scope, scopeKey)
		if err != nil {
			http.Error(w, `{"success":false,"error":"db error"}`, http.StatusInternalServerError)
			return
		}
		cur := states[req.Name]
		active, minLevel := cur.Active, cur.MinLevel
		if hasEnabled {
			active = req.Enabled
		}
		if hasMin {
			minLevel = req.MinLevel
		}
		updatedBy := r.Header.Get("X-Username")
		if err := db.SetPluginScope(req.Scope, scopeKey, req.Name, active, minLevel, updatedBy); err != nil {
			http.Error(w, `{"success":false,"error":"db error"}`, http.StatusInternalServerError)
			return
		}
		// Legacy Rooms/Edit row would shadow an inherit room
		// setting; keep it in sync for the main bot room scope.
		if req.Scope == YnMDb.PluginScopeRoom && req.Server == "main" && hasEnabled {
			if active != nil {
				_ = db.SetChannelPluginActive(req.Name, req.Channel, *active, updatedBy)
			}
		}
		effective, err := db.PluginScopeActive(req.Server, req.Channel, req.Name)
		if err != nil {
			http.Error(w, `{"success":false,"error":"verify failed"}`, http.StatusInternalServerError)
			return
		}
		writeChannelJSON(w, map[string]interface{}{
			"success": true, "server": req.Server, "channel": req.Channel,
			"name": req.Name, "scope": req.Scope, "enabled": effective,
			"global_enabled": globalEnabled,
		})
	default:
		http.Error(w, `{"success":false,"error":"method not allowed"}`, http.StatusMethodNotAllowed)
	}
}

func writeChannelJSON(w http.ResponseWriter, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}
