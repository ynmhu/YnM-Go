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

package YnMDb

import (
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	_ "github.com/mattn/go-sqlite3"
)

func ownerTestDB(t *testing.T) *AdminDB {
	t.Helper()
	sqlDB, err := sql.Open("sqlite3", filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sqlDB.Close() })
	if _, err := sqlDB.Exec(`CREATE TABLE users (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		nick TEXT NOT NULL UNIQUE COLLATE NOCASE,
		hostmask TEXT NOT NULL,
		role TEXT NOT NULL DEFAULT 'user',
		added_by TEXT NOT NULL DEFAULT 'YnM-Go',
		lang TEXT NOT NULL DEFAULT 'en',
		mychar TEXT DEFAULT '!',
		welcome TEXT, website TEXT, pass TEXT, email TEXT,
		discord_id TEXT, telegram_id TEXT, facebook TEXT,
		avatar_url TEXT, avatar_type TEXT DEFAULT 'initials',
		invites INTEGER DEFAULT 0,
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
		last_login DATETIME, updated_at DATETIME,
		reply_mode TEXT DEFAULT 'private',
		password_uses INTEGER DEFAULT 0, password_last_used DATETIME,
		password_expires DATETIME, password_max_uses INTEGER DEFAULT 0, password_created DATETIME
	)`); err != nil {
		t.Fatal(err)
	}
	// Markus account with grouped-nick host list, like live.
	if _, err := sqlDB.Exec(`INSERT INTO users (nick, hostmask, role, email)
		VALUES ('Markus', '*!*@markus.ynm.hu,*!*@csibesz.users.undernet.org,*!*@ynm.hu', 'owner', 'markus@example.hu'),
		       ('Valaki', '*!*@valaki.example', 'vip', '')`); err != nil {
		t.Fatal(err)
	}
	return &AdminDB{db: sqlDB, SQL: sqlDB}
}

func TestGlobalRoleGroupedNickML(t *testing.T) {
	db := ownerTestDB(t)
	cases := []struct{ nick, host, want string }{
		{"ML", "ML!~o@markus.ynm.hu", "owner"},          // grouped nick, account host
		{"Markus", "Markus!~o@markus.ynm.hu", "owner"},  // account nick+host
		{"ML", "ML!u@idegen.example", ""},                // ML foreign host: not owner
		{"Markus", "Markus!u@idegen.example", ""},        // nick alone never identifies
		{"Valaki", "Valaki!u@valaki.example", "vip"},
		{"Valaki", "Valaki!u@markus.ynm.hu", "owner"}, // host identity wins (puppet guard is upstream)
	}
	for _, c := range cases {
		got, err := db.GetUserGlobalRole(c.nick, c.host)
		if err != nil || got != c.want {
			t.Errorf("GetUserGlobalRole(%q,%q) = %q,%v want %q", c.nick, c.host, got, err, c.want)
		}
	}
}

func TestOwnerConfirmation24hAndRateLimit(t *testing.T) {
	db := ownerTestDB(t)
	t0 := time.Date(2026, 12, 30, 21, 0, 0, 0, time.UTC)
	id := "*!*@markus.ynm.hu"
	if db.IsOwnerConfirmed("irc", id, "Markus", t0) {
		t.Fatal("confirmed before save")
	}
	if err := db.SaveOwnerConfirmation("irc", id, "Markus", t0); err != nil {
		t.Fatal(err)
	}
	if !db.IsOwnerConfirmed("irc", id, "Markus", t0.Add(23*time.Hour)) {
		t.Fatal("should still be confirmed at +23h")
	}
	if db.IsOwnerConfirmed("irc", id, "Markus", t0.Add(24*time.Hour)) {
		t.Fatal("must expire at +24h")
	}
	// Different transport is a different confirmation.
	if db.IsOwnerConfirmed("whatsapp", id, "Markus", t0) {
		t.Fatal("transport must scope confirmation")
	}
	// Rate limit after 5 failures.
	for i := 0; i < 5; i++ {
		db.RecordOwnerConfirmFailure("irc", "*!*@rossz.example", "Markus", t0)
	}
	if limited, _ := db.OwnerConfirmRateLimited("irc", "*!*@rossz.example", "Markus", t0); !limited {
		t.Fatal("expected rate limit after 5 failures")
	}
	if limited, _ := db.OwnerConfirmRateLimited("irc", "*!*@rossz.example", "Markus", t0.Add(16*time.Minute)); limited {
		t.Fatal("rate limit must lift after window")
	}
	// Password change invalidates all confirmations.
	if err := db.InvalidateOwnerConfirmations("Markus"); err != nil {
		t.Fatal(err)
	}
	if db.IsOwnerConfirmed("irc", id, "Markus", t0) {
		t.Fatal("invalidation failed")
	}
}

func TestPassChangeCodeLifecycle(t *testing.T) {
	db := ownerTestDB(t)
	t0 := time.Date(2026, 12, 30, 21, 0, 0, 0, time.UTC)
	ok, err := db.SavePassChangeCode("Markus", "chgpass", "123456", "hash-new", "irc", "*!*@markus.ynm.hu", t0, 10*time.Minute)
	if err != nil || !ok {
		t.Fatalf("save: %v %v", ok, err)
	}
	// Wrong code.
	if _, st, _ := db.VerifyPassChangeCode("Markus", "chgpass", "000000", t0); st != PassCodeWrong {
		t.Fatalf("wrong code status %v", st)
	}
	// Good code returns pending hash once.
	hash, st, _ := db.VerifyPassChangeCode("Markus", "chgpass", "123456", t0.Add(time.Minute))
	if st != PassCodeOK || hash != "hash-new" {
		t.Fatalf("good code: %q %v", hash, st)
	}
	if _, st, _ := db.VerifyPassChangeCode("Markus", "chgpass", "123456", t0); st != PassCodeNone {
		t.Fatalf("code must be single-use, got %v", st)
	}
	// Expired code.
	if ok, _ := db.SavePassChangeCode("Markus", "chgpass", "654321", "h", "irc", "*!*@markus.ynm.hu", t0, 10*time.Minute); !ok {
		t.Fatal("save2")
	}
	if _, st, _ := db.VerifyPassChangeCode("Markus", "chgpass", "654321", t0.Add(11*time.Minute)); st != PassCodeExpired {
		t.Fatalf("expired status %v", st)
	}
	// Too many attempts burns the code.
	if ok, _ := db.SavePassChangeCode("Markus", "forgetpass", "111111", "", "irc", "*!*@markus.ynm.hu", t0, 10*time.Minute); !ok {
		t.Fatal("save3")
	}
	for i := 0; i < 4; i++ {
		if _, st, _ := db.VerifyPassChangeCode("Markus", "forgetpass", "222222", t0); st != PassCodeWrong {
			t.Fatalf("attempt %d status %v", i, st)
		}
	}
	if _, st, _ := db.VerifyPassChangeCode("Markus", "forgetpass", "222222", t0); st != PassCodeTooMany {
		t.Fatalf("5th wrong must burn, got %v", st)
	}
	if _, st, _ := db.VerifyPassChangeCode("Markus", "forgetpass", "111111", t0); st != PassCodeNone {
		t.Fatalf("burned code must not work, got %v", st)
	}
}
