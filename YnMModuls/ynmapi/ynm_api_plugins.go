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
	"fmt"
	"net/http"
	"os"
	"reflect"
	"regexp"
	"sort"
	"strings"

	"git.ynm.hu/markus/YnM-Go/internal/command"
)

// Plugin ki/be kapcsolás web panelről (admin/owner).
// Állapot forrása a config (YnMConfig/ynm.yaml plugins: enable_*),
// kapcsolás a configba ír és hot reload-dal azonnal érvényes
// (restart nélkül), kivéve a restart-required pluginokat.

func (p *YnMApiPlugin) SetPluginToggleCallback(cb func(name string, enabled bool) (bool, error)) {
	p.pluginToggleCallback = cb
}

func (p *YnMApiPlugin) SetPluginStatusCallback(cb func(name string) (bool, bool)) {
	p.pluginStatusCallback = cb
}

var protectedPlugins = map[string]bool{
	"enable_ynmapi":  true, // panel API, kikapcsolva nem lehetne visszakapcsolni webről
	"enable_control": true, // !restart/!die vezérlés
	"enable_help":    true,
}

type pluginState struct {
	Name         string   `json:"name"`
	Enabled      bool     `json:"enabled"`
	Protected    bool     `json:"protected"`
	MinLevel     int      `json:"min_level"`
	DefaultLevel int      `json:"default_level"`
	LevelSet     bool     `json:"level_set"`
	HotReload    bool     `json:"hot_reload"`
	Running      bool     `json:"running"`
	Commands     []string `json:"commands"`
}

// pluginDefaultLevels: built-in minimum role per plugin (0=user,
// 1=VIP, 2=mod, 3=admin, 4=owner) shown until the panel sets a level.
var pluginDefaultLevels = map[string]int{
	"enable_ping": 0, "enable_ssh": 4, "enable_nmap": 4, "enable_pinghost": 4,
	"enable_service_manager": 4, "enable_kapu": 1, "enable_ai_providers": 4, "enable_facebook": 4,
	"enable_control": 4, "enable_unified_update": 4, "enable_learn": 4,
	"enable_movie_request": 1, "enable_jellyfin_info": 1, "enable_media_ajanlat": 1,
	"enable_seen": 1, "enable_ora": 1, "enable_joke": 1, "enable_uptime": 4,
	"enable_status": 4, "enable_imdb": 1, "enable_ip": 4, "enable_dns": 4,
	"enable_otthon": 1, "enable_szamla": 1, "enable_movie_deletion": 3,
	"enable_movie_completion": 3, "enable_weekly_report": 4,
	"enable_idojaras_riasztas": 3, "enable_mp3scanner": 4, "enable_monitor": 4,
	"enable_torrent_rss": 3, "enable_media_activity": 4,
	"enable_git": 4, "enable_disk_monitor": 4, "enable_update": 4,
	"enable_vicc": 1, "enable_horoszkop": 1, "enable_idojaras": 1,
	"enable_tamagotchi": 1, "enable_moderation": 2,
	"enable_emlekezteto": 1, "enable_nevnap": 1, "enable_xp": 1,
}

func (p *YnMApiPlugin) pluginStates() []pluginState {
	commandsByPlugin := command.CommandsByPlugin()
	var out []pluginState
	if p.cfg == nil {
		return out
	}
	v := reflect.ValueOf(p.cfg.Plugins)
	t := v.Type()
	for i := 0; i < t.NumField(); i++ {
		if v.Field(i).Kind() != reflect.Bool {
			continue
		}
		tag := strings.Split(t.Field(i).Tag.Get("yaml"), ",")[0]
		if tag == "" || tag == "-" {
			continue
		}
		hot, running := false, false
		if p.pluginStatusCallback != nil {
			hot, running = p.pluginStatusCallback(tag)
		}
		cmds := commandsByPlugin[tag]
		if cmds == nil {
			cmds = []string{}
		}
		out = append(out, pluginState{Name: tag, Enabled: v.Field(i).Bool(), Protected: protectedPlugins[tag],
			MinLevel: pluginDefaultLevels[tag], DefaultLevel: pluginDefaultLevels[tag],
			HotReload: hot, Running: running, Commands: cmds})
	}
	if p.adminPlugin != nil && p.adminPlugin.Db != nil {
		if levels, err := p.adminPlugin.Db.PluginMinLevels(); err == nil {
			for i := range out {
				if lvl, ok := levels[strings.ToLower(out[i].Name)]; ok {
					out[i].MinLevel = lvl
					out[i].LevelSet = true
				}
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func setPluginInConfig(name string, enabled bool) error {
	if !regexp.MustCompile(`^[A-Za-z0-9_]+$`).MatchString(name) {
		return fmt.Errorf("érvénytelen plugin név")
	}
	const cfgPath = "YnMConfig/ynm.yaml"
	data, err := os.ReadFile(cfgPath)
	if err != nil {
		return err
	}
	val := "false"
	if enabled {
		val = "true"
	}
	re := regexp.MustCompile(`(?m)^(\s*` + regexp.QuoteMeta(name) + `:\s*)(true|false)`)
	if !re.Match(data) {
		return fmt.Errorf("plugin nem található a configban: %s", name)
	}
	// backup configról kapcsolás előtt; ha a backup nem sikerül, nem írunk
	if err := os.WriteFile(cfgPath+".bak-plugins", data, 0600); err != nil {
		return fmt.Errorf("backup nem sikerült, config változatlan: %w", err)
	}
	newData := re.ReplaceAll(data, []byte("${1}"+val))
	// Atomikus írás: temp fájl + fsync + rename, félbemaradt írás nem
	// hagyhat sérült configot.
	tmp, err := os.CreateTemp("YnMConfig", ".ynm.yaml.tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(newData); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(0600); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, cfgPath)
}

func (p *YnMApiPlugin) handlePlugins(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	switch r.Method {
	case http.MethodGet:
		json.NewEncoder(w).Encode(map[string]interface{}{"success": true, "plugins": p.pluginStates()})
	case http.MethodPost:
		var req struct {
			Name     string `json:"name"`
			Enabled  bool   `json:"enabled"`
			MinLevel *int   `json:"min_level"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": "hibás kérés"})
			return
		}
		// Debug plugin csak kiválasztott debug szobával aktiválható
		// (Bot vezérlés debug_channel); szoba nélkül deaktivált marad.
		if req.Name == "enable_debug" && req.Enabled && (p.cfg == nil || strings.TrimSpace(p.cfg.DebugChannel) == "") {
			w.WriteHeader(http.StatusForbidden)
			json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": "debug plugin csak kiválasztott debug szobával aktiválható (Bot vezérlés)"})
			return
		}
		if protectedPlugins[req.Name] && !req.Enabled {
			w.WriteHeader(http.StatusForbidden)
			json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": "ez a plugin védett, webről nem kapcsolható ki"})
			return
		}
		known := false
		for _, ps := range p.pluginStates() {
			if ps.Name == req.Name {
				known = true
			}
		}
		if !known {
			w.WriteHeader(http.StatusNotFound)
			json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": "ismeretlen plugin"})
			return
		}
		// Permission-only update: min_level present, enabled unchanged
		// is signalled by the panel sending the current enabled value.
		if req.MinLevel != nil {
			if *req.MinLevel < 0 || *req.MinLevel > 4 {
				w.WriteHeader(http.StatusBadRequest)
				json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": "érvénytelen jogszint (0-4)"})
				return
			}
			if p.adminPlugin == nil || p.adminPlugin.Db == nil {
				w.WriteHeader(http.StatusInternalServerError)
				json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": "adatbázis nem elérhető"})
				return
			}
			oldLevel := -1
			for _, ps := range p.pluginStates() {
				if ps.Name == req.Name {
					oldLevel = ps.MinLevel
				}
			}
			if err := p.adminPlugin.Db.SetPluginMinLevel(req.Name, *req.MinLevel, "panel"); err != nil {
				w.WriteHeader(http.StatusInternalServerError)
				json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": err.Error()})
				return
			}
			p.logAudit(r.Header.Get("X-Username"), "🔌 PLUGIN_UPDATED", r.RemoteAddr,
				fmt.Sprintf("%s jogszint %d → %d", req.Name, oldLevel, *req.MinLevel))
			json.NewEncoder(w).Encode(map[string]interface{}{
				"success": true, "name": req.Name, "min_level": *req.MinLevel,
				"message": "Jogszint elmentve, azonnal érvényes.",
			})
			return
		}
		oldEnabled := false
		for _, ps := range p.pluginStates() {
			if ps.Name == req.Name {
				oldEnabled = ps.Enabled
			}
		}
		setRunning := func(enabled bool) {
			p.configMutex.Lock()
			v := reflect.ValueOf(&p.cfg.Plugins).Elem()
			t := v.Type()
			for i := 0; i < t.NumField(); i++ {
				if strings.Split(t.Field(i).Tag.Get("yaml"), ",")[0] == req.Name && v.Field(i).CanSet() {
					v.Field(i).SetBool(enabled)
				}
			}
			p.configMutex.Unlock()
		}
		if err := setPluginInConfig(req.Name, req.Enabled); err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": err.Error()})
			return
		}
		setRunning(req.Enabled)
		applied := false
		if p.pluginToggleCallback != nil {
			var err error
			applied, err = p.pluginToggleCallback(req.Name, req.Enabled)
			if err != nil {
				// Rollback: config + futó cfg vissza, plugin régi állapot.
				_ = setPluginInConfig(req.Name, oldEnabled)
				setRunning(oldEnabled)
				_, _ = p.pluginToggleCallback(req.Name, oldEnabled)
				w.WriteHeader(http.StatusInternalServerError)
				json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "name": req.Name,
					"enabled": oldEnabled, "error": "hot reload hiba, visszaállítva: " + err.Error()})
				return
			}
		}
		hot, running := applied, false
		if p.pluginStatusCallback != nil {
			hot, running = p.pluginStatusCallback(req.Name)
		}
		msg := "Mentve és azonnal érvényes (hot reload, bot újraindítás nem kell)."
		if !applied {
			msg = "Mentve. Ez a plugin csak bot újraindítás után vált (!restart vagy panel bot vezérlés)."
		}
		p.logAudit(r.Header.Get("X-Username"), "🔌 PLUGIN_UPDATED", r.RemoteAddr,
			fmt.Sprintf("%s %v → %v", req.Name, oldEnabled, req.Enabled))
		json.NewEncoder(w).Encode(map[string]interface{}{
			"success": true, "name": req.Name, "enabled": req.Enabled,
			"applied": applied, "hot_reload": hot, "running": running,
			"restart_required": !applied, "message": msg,
		})
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}
