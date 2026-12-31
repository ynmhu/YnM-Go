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

	_ "github.com/mattn/go-sqlite3"
)

func TestReplyModeColumnAndUpdate(t *testing.T) {
	sqlDB, err := sql.Open("sqlite3", filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	// Old users table without reply_mode.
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
		last_login DATETIME, updated_at DATETIME
	)`); err != nil {
		t.Fatal(err)
	}
	if _, err := sqlDB.Exec(`INSERT INTO users (nick, hostmask, role) VALUES ('Markus', '*!*@host.example', 'owner')`); err != nil {
		t.Fatal(err)
	}
	db := &AdminDB{db: sqlDB, SQL: sqlDB}

	if err := db.EnsureReplyModeColumn(); err != nil {
		t.Fatal(err)
	}
	if got := db.GetReplyModeByNick("markus"); got != "private" {
		t.Fatalf("default reply mode = %q, want private", got)
	}
	for _, mode := range []string{"notice", "channel", "private"} {
		if err := db.UpdateReplyModeByNick("Markus", mode); err != nil {
			t.Fatal(err)
		}
		if got := db.GetReplyModeByNick("Markus"); got != mode {
			t.Fatalf("reply mode = %q, want %q", got, mode)
		}
		info, err := db.GetUserInfoByNick("Markus")
		if err != nil || info.ReplyMode != mode {
			t.Fatalf("GetUserInfoByNick reply mode = %+v, %v", info, err)
		}
	}
	if err := db.UpdateReplyModeByNick("Markus", "bogus"); err == nil {
		t.Fatal("invalid reply mode must be rejected")
	}
	if got := db.GetReplyModeByNick("Markus"); got != "private" {
		t.Fatalf("invalid update changed mode to %q", got)
	}
}
