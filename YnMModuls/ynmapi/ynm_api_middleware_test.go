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
	"database/sql"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"git.ynm.hu/markus/YnM-Go/YnMConfig"
	_ "github.com/mattn/go-sqlite3"
)

// Biztonsági szabályok (2026-12-30 audit):
// - érvényes session Bearer: identitás a tokenből, hamis X-Username felülírva
// - érvénytelen Bearer: 401, nincs fallback service identitásra
// - loopback + service token: identitás a panel X-Username fejlécből
// - loopback token nélkül / rossz tokennel / kívülről service tokennel: 401
// - szerep szint ellenőrzés (vip nem éri el a mod route-ot)
func TestRequireRoleOrLocalhostSecurity(t *testing.T) {
	db, err := sql.Open("sqlite3", filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, q := range []string{
		`CREATE TABLE web_sessions (token TEXT PRIMARY KEY, username TEXT NOT NULL,
			created_at DATETIME NOT NULL, expires_at DATETIME NOT NULL)`,
		`CREATE TABLE users (nick TEXT, role TEXT)`,
		`CREATE TABLE channel_users (nick TEXT, channel TEXT, role TEXT)`,
		`CREATE TABLE bot_logs (id INTEGER, username TEXT, action TEXT, hostmask TEXT, details TEXT, timestamp TEXT)`,
		`CREATE TABLE web_logs (id INTEGER, username TEXT, action TEXT, ip_address TEXT, details TEXT, timestamp TEXT)`,
		`INSERT INTO users VALUES ('Markus','owner'),('VipUser','vip'),('ModUser','mod')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(`INSERT INTO web_sessions VALUES ('test-token', 'Markus', ?, ?)`,
		time.Now(), time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO web_sessions VALUES ('vip-token', 'VipUser', ?, ?)`,
		time.Now(), time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}

	cfg := &YnMConfig.YnMApiConfig{}
	cfg.YnM.MasterToken = "test-service-token"
	p := &YnMApiPlugin{db: db, config: cfg}

	var got string
	handler := p.requireRoleOrLocalhost(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Get("X-Username")
		w.WriteHeader(http.StatusOK)
	}, "mod")

	run := func(remote string, headers map[string]string) int {
		got = ""
		req := httptest.NewRequest(http.MethodGet, "/api/users", nil)
		req.RemoteAddr = remote
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		handler(rec, req)
		return rec.Code
	}

	if code := run("192.168.0.99:1234", map[string]string{
		"Authorization": "Bearer test-token", "X-Username": "ValakiMas",
	}); code != 200 || got != "Markus" {
		t.Fatalf("session token: code=%d got=%q want 200/Markus", code, got)
	}
	if code := run("127.0.0.1:1234", map[string]string{
		"Authorization": "Bearer rossz", "X-Username": "Markus",
		"X-YnM-Service-Token": "test-service-token",
	}); code != 401 {
		t.Fatalf("invalid bearer fallback: code=%d want 401", code)
	}
	if code := run("127.0.0.1:1234", map[string]string{
		"X-Username": "ModUser", "X-YnM-Service-Token": "test-service-token",
	}); code != 200 || got != "ModUser" {
		t.Fatalf("service identity: code=%d got=%q want 200/ModUser", code, got)
	}
	if code := run("127.0.0.1:1234", map[string]string{
		"X-Username": "Markus", "X-User-Role": "owner",
	}); code != 401 {
		t.Fatalf("loopback no token: code=%d want 401", code)
	}
	if code := run("127.0.0.1:1234", map[string]string{
		"X-Username": "Markus", "X-YnM-Service-Token": "rossz",
	}); code != 401 {
		t.Fatalf("loopback bad service token: code=%d want 401", code)
	}
	if code := run("192.168.0.99:1234", map[string]string{
		"X-Username": "Markus", "X-YnM-Service-Token": "test-service-token",
	}); code != 401 {
		t.Fatalf("external service token: code=%d want 401", code)
	}
	if code := run("127.0.0.1:1234", map[string]string{
		"Authorization": "Bearer vip-token",
	}); code != 403 {
		t.Fatalf("vip on mod route: code=%d want 403", code)
	}
	if code := run("8.8.8.8:1234", map[string]string{"X-Username": "Markus"}); code != 401 {
		t.Fatalf("external no token: code=%d want 401", code)
	}
}

func TestCanGrantRoleHierarchy(t *testing.T) {
	cases := []struct {
		caller, current, next string
		want                  bool
	}{
		{"owner", "user", "admin", true},
		{"admin", "user", "operator", true},
		{"admin", "user", "mod", true},
		{"admin", "user", "vip", true},
		{"admin", "user", "admin", false},
		{"admin", "admin", "vip", false},
		{"operator", "user", "mod", true},
		{"operator", "user", "vip", true},
		{"operator", "user", "operator", false},
		{"operator", "operator", "vip", false},
		{"mod", "user", "vip", true},
		{"mod", "user", "mod", false},
		{"mod", "mod", "vip", false},
		{"vip", "user", "vip", false},
		{"vip", "user", "user", true},
		{"admin", "operator", "operator", true},
	}
	for _, c := range cases {
		if got := canGrantRole(c.caller, c.current, c.next); got != c.want {
			t.Errorf("canGrantRole(%q,%q,%q)=%v want %v", c.caller, c.current, c.next, got, c.want)
		}
	}
}
