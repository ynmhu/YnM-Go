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

package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSlaveUptimePublicServer(t *testing.T) {
	cases := []struct {
		cfg  SlaveConfig
		want string
	}{
		{SlaveConfig{Server: "192.168.0.154", Port: 6667, Network: "YnM-Slave"}, "irc.ynm.hu:6697"},
		{SlaveConfig{Server: "eu.undernet.org", Port: 6667}, "eu.undernet.org:6667"},
		{SlaveConfig{Server: "10.0.0.5", Port: 6667, Network: "teszt-halozat"}, "teszt-halozat"},
		{SlaveConfig{Server: "127.0.0.1", Port: 6667}, "belső szerver"},
	}
	for _, c := range cases {
		sb := NewSlaveBot(c.cfg, "/tmp/nonexistent.sock")
		if got := sb.uptimePublicServer(); got != c.want {
			t.Errorf("server %q: got %q want %q", c.cfg.Server, got, c.want)
		}
		if strings.Contains(sb.uptimePublicServer(), "192.168.") {
			t.Errorf("belső IP kiszivárgott: %q", sb.uptimePublicServer())
		}
	}
}

func TestSlaveUptimeRegisterAndHeartbeat(t *testing.T) {
	var registered, heartbeats int
	var lastHeartbeat map[string]interface{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in map[string]interface{}
		_ = json.NewDecoder(r.Body).Decode(&in)
		switch r.URL.Path {
		case "/register":
			registered++
			if in["nick"] != "YnM-Go-Slave" || in["bot_type"] != "YnM-Go Slave" ||
				in["irc_server"] != "irc.ynm.hu:6697" {
				t.Errorf("rossz regisztrációs adatok: %v", in)
			}
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"success": true, "api_key": "ynm_tesztkulcs"})
		case "/heartbeat":
			heartbeats++
			lastHeartbeat = in
			if r.Header.Get("Authorization") != "Bearer ynm_tesztkulcs" {
				t.Errorf("hiányzó/rossz Bearer kulcs")
			}
			_ = json.NewEncoder(w).Encode(map[string]interface{}{"success": true})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	t.Setenv("YNM_UPTIME_API_URL", srv.URL)

	sb := NewSlaveBot(SlaveConfig{
		Name: "YnM-Slave", Nickname: "YnM-Go-Slave",
		Server: "192.168.0.154", Port: 6667, Network: "YnM-Slave",
	}, "/tmp/nonexistent.sock")
	sb.uptimeKeyPath = filepath.Join(t.TempDir(), ".ynm_bot", "uptime_api_key_YnM-Slave.txt")

	sb.sendUptimeHeartbeat(true, true)
	sb.sendUptimeHeartbeat(true, true)

	if registered != 1 {
		t.Fatalf("regisztrációk száma: %d, várt 1 (kulcs újrahasználva)", registered)
	}
	if heartbeats != 2 {
		t.Fatalf("heartbeat-ek száma: %d, várt 2", heartbeats)
	}
	if lastHeartbeat["bot_type"] != "YnM-Go Slave" || lastHeartbeat["connected"] != true {
		t.Fatalf("rossz heartbeat adatok: %v", lastHeartbeat)
	}
	info, err := os.Stat(sb.uptimeKeyPath)
	if err != nil {
		t.Fatalf("kulcsfájl hiányzik: %v", err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("kulcsfájl joga %o, várt 600", info.Mode().Perm())
	}
}

func TestSlaveUptimeInvalidKeyReregisters(t *testing.T) {
	var registered int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/register":
			registered++
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"success": true, "api_key": "ynm_ujkulcs"})
		case "/heartbeat":
			if r.Header.Get("Authorization") == "Bearer ynm_regikulcs" {
				w.WriteHeader(http.StatusUnauthorized)
				_ = json.NewEncoder(w).Encode(map[string]interface{}{"success": false})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]interface{}{"success": true})
		}
	}))
	defer srv.Close()
	t.Setenv("YNM_UPTIME_API_URL", srv.URL)

	sb := NewSlaveBot(SlaveConfig{
		Name: "teszt", Nickname: "YnM-Go-Slave",
		Server: "eu.undernet.org", Port: 6667,
	}, "/tmp/nonexistent.sock")
	sb.uptimeKeyPath = filepath.Join(t.TempDir(), "key.txt")
	if err := os.WriteFile(sb.uptimeKeyPath, []byte("ynm_regikulcs"), 0600); err != nil {
		t.Fatal(err)
	}

	sb.sendUptimeHeartbeat(true, true) // 401 -> kulcs eldobva
	if _, err := os.Stat(sb.uptimeKeyPath); !os.IsNotExist(err) {
		t.Fatalf("érvénytelen kulcsfájlnak törlődnie kellett volna")
	}
	sb.sendUptimeHeartbeat(true, true) // újraregisztráció + heartbeat
	if registered != 1 {
		t.Fatalf("újraregisztrációk száma: %d, várt 1", registered)
	}
	data, err := os.ReadFile(sb.uptimeKeyPath)
	if err != nil || string(data) != "ynm_ujkulcs" {
		t.Fatalf("új kulcs nem mentődött: %q %v", data, err)
	}
}
