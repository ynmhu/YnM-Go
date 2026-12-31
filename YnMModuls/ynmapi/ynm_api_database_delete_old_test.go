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
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	_ "github.com/mattn/go-sqlite3"
)

// A panel "Delete Now" gombja database_delete_old_expired actiont hiv,
// amihez nem volt kezelo, ezert "Failed to delete old passwords" jott.
// A Go endpointnak csak a kuszobnel regebben lejart jelszavakat szabad
// torolnie, a literal "owner" fiok es a hivo sajat jelszava vedett,
// nem admin/owner hivo pedig 403-at kap.
func TestHandleDatabaseDeleteOldExpired(t *testing.T) {
	db, err := sql.Open("sqlite3", filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	stmts := []string{
		`CREATE TABLE users (nick TEXT, role TEXT, pass TEXT,
			password_expires TEXT, password_uses INTEGER)`,
		`CREATE TABLE channel_users (nick TEXT, role TEXT)`,
		`CREATE TABLE web_logs (username TEXT, action TEXT,
			ip_address TEXT, timestamp DATETIME, details TEXT)`,
		// Hivo owner, sajat lejart jelszoval: vedett.
		`INSERT INTO users VALUES ('Markus','owner','test-hash',datetime('now','-72 hours'),0)`,
		// Literal owner fiok: vedett.
		`INSERT INTO users VALUES ('owner','owner','test-hash',datetime('now','-72 hours'),0)`,
		// 24 oranal regebben lejart: torlendo.
		`INSERT INTO users VALUES ('OldUser','vip','test-hash',datetime('now','-48 hours'),0)`,
		// Frissen lejart: 24 oras kuszobnel marad.
		`INSERT INTO users VALUES ('RecentUser','vip','test-hash',datetime('now','-2 hours'),0)`,
		// Aktiv: marad.
		`INSERT INTO users VALUES ('ActiveUser','vip','test-hash',datetime('now','+2 hours'),0)`,
		`INSERT INTO users VALUES ('VipUser','vip',NULL,NULL,0)`,
	}
	for _, stmt := range stmts {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}

	p := &YnMApiPlugin{db: db, passwords: map[string]*PasswordEntry{
		"OldUser": {},
	}}

	call := func(user, body string) (int, map[string]interface{}) {
		req := httptest.NewRequest(http.MethodPost, "/api/database/delete-old-expired",
			strings.NewReader(body))
		req.Header.Set("X-Username", user)
		rec := httptest.NewRecorder()
		p.handleDatabaseDeleteOldExpired(rec, req)
		var resp map[string]interface{}
		if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
			t.Fatalf("decode response for %s: %v", user, err)
		}
		return rec.Code, resp
	}

	// Nem admin/owner nem torolhet, meg 0 oras kuszobbel sem.
	code, _ := call("VipUser", `{"hours_threshold":0}`)
	if code != http.StatusForbidden {
		t.Fatalf("vip caller: got status %d, want 403", code)
	}

	code, resp := call("Markus", `{"hours_threshold":24}`)
	if code != http.StatusOK || resp["success"] != true {
		t.Fatalf("owner caller: got %d %v", code, resp)
	}
	if got := resp["deleted_count"]; got != float64(1) {
		t.Fatalf("deleted_count: got %v, want 1", got)
	}
	if _, ok := p.passwords["OldUser"]; ok {
		t.Fatal("in-memory password entry was not removed")
	}

	hasPass := func(nick string) bool {
		var pass sql.NullString
		if err := db.QueryRow(`SELECT pass FROM users WHERE nick = ?`, nick).Scan(&pass); err != nil {
			t.Fatal(err)
		}
		return pass.Valid
	}
	if hasPass("OldUser") {
		t.Fatal("OldUser password should be deleted")
	}
	for _, nick := range []string{"Markus", "owner", "RecentUser", "ActiveUser"} {
		if !hasPass(nick) {
			t.Fatalf("%s password must be kept", nick)
		}
	}

	// 0 oras kuszob (database_cleanup): minden lejart torlodik,
	// a vedettek tovabbra is maradnak.
	code, resp = call("Markus", `{"hours_threshold":0}`)
	if code != http.StatusOK || resp["deleted_count"] != float64(1) {
		t.Fatalf("cleanup: got %d %v, want deleted_count 1", code, resp)
	}
	if hasPass("RecentUser") || !hasPass("ActiveUser") || !hasPass("Markus") {
		t.Fatal("cleanup deleted the wrong passwords")
	}
}
