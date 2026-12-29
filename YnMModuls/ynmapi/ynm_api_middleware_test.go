package ynmapi

import (
	"database/sql"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	_ "github.com/mattn/go-sqlite3"
)

// A panel PHP localhostrol hivja a Bot API-t owner session tokennel, de
// X-Username nelkul. A middleware-nek a tokenbol kell identitast adnia,
// kulonben a Bot Control owner-ellenorzese 403-at ad.
func TestRequireRoleOrLocalhostSetsIdentityFromToken(t *testing.T) {
	db, err := sql.Open("sqlite3", filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE web_sessions (
		token TEXT PRIMARY KEY, username TEXT NOT NULL,
		created_at DATETIME NOT NULL, expires_at DATETIME NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO web_sessions VALUES ('test-token', 'Markus', ?, ?)`,
		time.Now(), time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}

	p := &YnMApiPlugin{db: db}
	var got string
	handler := p.requireRoleOrLocalhost(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Get("X-Username")
	}, "owner")

	// Ervenyes token, nincs X-Username (panel Bot Control esete).
	req := httptest.NewRequest(http.MethodPost, "/api/control", nil)
	req.RemoteAddr = "127.0.0.1:54321"
	req.Header.Set("Authorization", "Bearer test-token")
	handler(httptest.NewRecorder(), req)
	if got != "Markus" {
		t.Fatalf("token identity: got %q, want Markus", got)
	}

	// Ervenyes token felulirja a kuldott X-Username fejlecet.
	req = httptest.NewRequest(http.MethodPost, "/api/control", nil)
	req.RemoteAddr = "127.0.0.1:54321"
	req.Header.Set("Authorization", "Bearer test-token")
	req.Header.Set("X-Username", "ValakiMas")
	handler(httptest.NewRecorder(), req)
	if got != "Markus" {
		t.Fatalf("token must override header: got %q, want Markus", got)
	}

	// Token nelkul a regi localhost viselkedes marad (X-Username atengedve).
	req = httptest.NewRequest(http.MethodGet, "/api/users", nil)
	req.RemoteAddr = "127.0.0.1:54321"
	req.Header.Set("X-Username", "Joska")
	handler(httptest.NewRecorder(), req)
	if got != "Joska" {
		t.Fatalf("legacy localhost header: got %q, want Joska", got)
	}
}
