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

package botmanager

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"git.ynm.hu/markus/YnM-Go/YnMDb"
)

// Loopback-only management API used by the PHP panel (which enforces the
// admin/owner web session + CSRF). It is never bound to a public address:
// a non-loopback bind in YAML is refused.
type httpServer struct{ srv *http.Server }

func (bm *BotManagerPlugin) startMultiBotAPI() {
	bind := strings.TrimSpace(bm.config.API.Bind)
	if bind == "" {
		bind = "127.0.0.1:4467"
	}
	host, _, err := net.SplitHostPort(bind)
	if err != nil || !(host == "127.0.0.1" || host == "::1" || host == "localhost") {
		log.Printf("⛔ Multi-bot API bind refused (loopback only): %q", bind)
		return
	}
	mux := http.NewServeMux()
	// Loopback bind önmagában nem elég: panel service token is kell
	// (ugyanaz, mint az YnMAPI master_token), különben bármely helyi
	// folyamat slave botot hozhatna létre / törölhetne.
	requireToken := func(h http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			expected := multiBotServiceToken()
			got := strings.TrimSpace(r.Header.Get("X-YnM-Service-Token"))
			if expected == "" || got == "" ||
				subtle.ConstantTimeCompare([]byte(got), []byte(expected)) != 1 {
				apiErr(w, 401, fmt.Errorf("unauthorized"))
				return
			}
			h(w, r)
		}
	}
	mux.HandleFunc("/multibots", requireToken(bm.apiBots))
	mux.HandleFunc("/multibots/", requireToken(bm.apiBot))
	mux.HandleFunc("/multibot-roles", requireToken(bm.apiRoles))
	mux.HandleFunc("/multibot-roles/", requireToken(bm.apiRole))
	srv := &http.Server{Addr: bind, Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	bm.apiServer = &httpServer{srv: srv}
	log.Printf("✅ Multi-bot API (loopback): http://%s/multibots", bind)
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Printf("❌ Multi-bot API: %v", err)
	}
}

func (bm *BotManagerPlugin) stopMultiBotAPI() {
	if bm.apiServer != nil && bm.apiServer.srv != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = bm.apiServer.srv.Shutdown(ctx)
	}
}

func apiJSON(w http.ResponseWriter, status int, v interface{}) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func apiErr(w http.ResponseWriter, status int, err error) {
	apiJSON(w, status, map[string]interface{}{"success": false, "error": err.Error()})
}

type botUpsertRequest struct {
	Name string      `json:"name"`
	Bot  SlaveConfig `json:"bot"`
	// Flat form is also accepted (panel sends flat fields).
	SlaveConfig
}

func decodeBotRequest(r *http.Request) (string, SlaveConfig, error) {
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		return "", SlaveConfig{}, err
	}
	var wrapped botUpsertRequest
	if err := json.Unmarshal(body, &wrapped); err != nil {
		return "", SlaveConfig{}, err
	}
	cfg := wrapped.Bot
	// If nested bot is empty, the flat embedded config carries the fields.
	if cfg.Server == "" && wrapped.SlaveConfig.Server != "" {
		cfg = wrapped.SlaveConfig
	}
	return strings.TrimSpace(wrapped.Name), cfg, nil
}

func (bm *BotManagerPlugin) apiBots(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		apiJSON(w, 200, map[string]interface{}{
			"success": true, "bots": bm.publicConfigs(), "plugins": pluginCatalog(),
		})
	case http.MethodPost:
		name, cfg, err := decodeBotRequest(r)
		if err != nil {
			apiErr(w, 400, err)
			return
		}
		pub, summary, err := bm.upsertBotWithSummary(name, cfg, true)
		if err != nil {
			apiErr(w, 400, err)
			return
		}
		apiJSON(w, 201, map[string]interface{}{"success": true, "bot": pub, "edit": summary})
	default:
		apiErr(w, 405, fmt.Errorf("method not allowed"))
	}
}

func (bm *BotManagerPlugin) apiBot(w http.ResponseWriter, r *http.Request) {
	rest := strings.Trim(strings.TrimPrefix(r.URL.Path, "/multibots/"), "/")
	parts := strings.Split(rest, "/")
	name := parts[0]
	if name == "" {
		apiErr(w, 404, fmt.Errorf("bot not found"))
		return
	}
	if len(parts) == 2 && r.Method == http.MethodPost {
		var err error
		switch parts[1] {
		case "start":
			err = bm.startBot(name)
		case "stop":
			err = bm.stopBot(name)
		case "restart":
			err = bm.restartBot(name)
		default:
			apiErr(w, 404, fmt.Errorf("unknown action"))
			return
		}
		if err != nil {
			apiErr(w, 400, err)
			return
		}
		apiJSON(w, 200, map[string]interface{}{"success": true, "bots": bm.publicConfigs()})
		return
	}
	switch r.Method {
	case http.MethodGet:
		bm.mutex.RLock()
		cfg, ok := bm.config.Slaves[name]
		bm.mutex.RUnlock()
		if !ok {
			apiErr(w, 404, fmt.Errorf("bot not found"))
			return
		}
		apiJSON(w, 200, map[string]interface{}{"success": true, "bot": bm.publicConfig(name, cfg)})
	case http.MethodPut, http.MethodPost:
		_, cfg, err := decodeBotRequest(r)
		if err != nil {
			apiErr(w, 400, err)
			return
		}
		pub, summary, err := bm.upsertBotWithSummary(name, cfg, false)
		if err != nil {
			apiErr(w, 400, err)
			return
		}
		message := "Mentve slaves.yaml-ba. Csatorna join/part futó slave-nél azonnal érvényes."
		if summary.RestartRequired {
			message = "Mentve slaves.yaml-ba. Restart kell érvénybe lépéshez: " + strings.Join(summary.RestartReasons, ", ")
		}
		if summary.Warning != "" {
			message += " " + summary.Warning
		}
		apiJSON(w, 200, map[string]interface{}{"success": true, "bot": pub, "edit": summary, "message": message})
	case http.MethodDelete:
		if err := bm.deleteBot(name); err != nil {
			apiErr(w, 400, err)
			return
		}
		apiJSON(w, 200, map[string]interface{}{"success": true})
	default:
		apiErr(w, 405, fmt.Errorf("method not allowed"))
	}
}

func (bm *BotManagerPlugin) startBot(name string) error {
	bm.mutex.RLock()
	cfg, ok := bm.config.Slaves[name]
	slave, running := bm.slaves[name]
	bm.mutex.RUnlock()
	if !ok {
		return fmt.Errorf("bot not found")
	}
	if !cfg.IsEnabled() {
		return fmt.Errorf("bot is disabled (enabled: false)")
	}
	if running && slave != nil && slave.Status == "running" && slave.Conn != nil {
		return fmt.Errorf("bot already running")
	}
	if err := bm.startSlaveAsync(name, cfg); err != nil {
		return err
	}
	bm.saveState()
	return nil
}

func (bm *BotManagerPlugin) stopBot(name string) error {
	bm.mutex.RLock()
	_, ok := bm.slaves[name]
	bm.mutex.RUnlock()
	if !ok {
		return fmt.Errorf("bot is not running")
	}
	if err := bm.stopSlaveAsync(name); err != nil {
		return err
	}
	bm.saveState()
	return nil
}

func (bm *BotManagerPlugin) restartBot(name string) error {
	_ = bm.stopBot(name)
	time.Sleep(700 * time.Millisecond)
	return bm.startBot(name)
}

func (bm *BotManagerPlugin) apiRoles(w http.ResponseWriter, r *http.Request) {
	if bm.adminPlugin == nil || bm.adminPlugin.Db == nil {
		apiErr(w, 503, fmt.Errorf("database unavailable"))
		return
	}
	switch r.Method {
	case http.MethodGet:
		roles, err := bm.adminPlugin.Db.ListMultiBotRoles()
		if err != nil {
			apiErr(w, 500, err)
			return
		}
		if roles == nil {
			roles = []YnMDb.MultiBotRole{}
		}
		apiJSON(w, 200, map[string]interface{}{"success": true, "roles": roles, "bots": bm.botNames()})
	case http.MethodPost:
		var role YnMDb.MultiBotRole
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&role); err != nil {
			apiErr(w, 400, err)
			return
		}
		// Scope is derived from channel; global grants stay in users.role and
		// are managed on the existing Users panel page, not here.
		if strings.EqualFold(role.Scope, "global") {
			apiErr(w, 400, fmt.Errorf("global role is managed in Users (users.role), not as a scoped grant"))
			return
		}
		bm.mutex.RLock()
		cfg, ok := bm.config.Slaves[role.BotName]
		bm.mutex.RUnlock()
		if !ok {
			apiErr(w, 400, fmt.Errorf("unknown bot_name"))
			return
		}
		if role.Network == "" {
			role.Network = cfg.NetworkName(role.BotName)
		}
		if info, err := bm.adminPlugin.Db.GetUserInfoByNick(role.Username); err == nil && info != nil {
			role.Username = info.Nick // canonical account name
		}
		saved, err := bm.adminPlugin.Db.UpsertMultiBotRole(role)
		if err != nil {
			apiErr(w, 400, err)
			return
		}
		apiJSON(w, 201, map[string]interface{}{"success": true, "role": saved})
	default:
		apiErr(w, 405, fmt.Errorf("method not allowed"))
	}
}

func (bm *BotManagerPlugin) apiRole(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodDelete {
		apiErr(w, 405, fmt.Errorf("method not allowed"))
		return
	}
	var id int64
	if _, err := fmt.Sscanf(strings.TrimPrefix(r.URL.Path, "/multibot-roles/"), "%d", &id); err != nil || id <= 0 {
		apiErr(w, 400, fmt.Errorf("invalid role id"))
		return
	}
	deleted, err := bm.adminPlugin.Db.DeleteMultiBotRole(id)
	if err != nil {
		apiErr(w, 500, err)
		return
	}
	if !deleted {
		apiErr(w, 404, fmt.Errorf("role not found"))
		return
	}
	apiJSON(w, 200, map[string]interface{}{"success": true})
}

// multiBotServiceToken az ynm-api.yaml master_token értékét olvassa
// (panel secrets fájllal egyező közös titok). Hibánál üres = fail-closed.
func multiBotServiceToken() string {
	data, err := os.ReadFile("YnMConfig/ynm-api.yaml")
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(data), "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "master_token:") {
			v := strings.TrimSpace(strings.TrimPrefix(trimmed, "master_token:"))
			return strings.Trim(v, "\"'")
		}
	}
	return ""
}
