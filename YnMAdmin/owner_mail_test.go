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

package owner

import (
	"database/sql"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	_ "github.com/mattn/go-sqlite3"

	"git.ynm.hu/markus/YnM-Go/YnMDb"
)

func TestMailPassCodeMock(t *testing.T) {
	sqlDB, err := sql.Open("sqlite3", filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	if _, err := sqlDB.Exec(`CREATE TABLE users (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		nick TEXT NOT NULL UNIQUE COLLATE NOCASE,
		hostmask TEXT NOT NULL, role TEXT NOT NULL DEFAULT 'user',
		added_by TEXT NOT NULL DEFAULT 'YnM-Go', lang TEXT NOT NULL DEFAULT 'hu',
		mychar TEXT DEFAULT '!', welcome TEXT, website TEXT, pass TEXT, email TEXT,
		discord_id TEXT, telegram_id TEXT, facebook TEXT,
		avatar_url TEXT, avatar_type TEXT DEFAULT 'initials',
		invites INTEGER DEFAULT 0, created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
		last_login DATETIME, updated_at DATETIME, reply_mode TEXT DEFAULT 'private',
		password_uses INTEGER DEFAULT 0, password_last_used DATETIME,
		password_expires DATETIME, password_max_uses INTEGER DEFAULT 0, password_created DATETIME
	)`); err != nil {
		t.Fatal(err)
	}
	if _, err := sqlDB.Exec(`INSERT INTO users (nick, hostmask, role, email)
		VALUES ('Markus', '*!*@markus.ynm.hu', 'owner', 'markus@example.hu')`); err != nil {
		t.Fatal(err)
	}
	p := &YnmAdminPlugin{Db: YnMDb.WrapSQLDB(sqlDB)}

	var sentTo, sentBody string
	old := sendPassMail
	sendPassMail = func(_ *YnmAdminPlugin, to, subject, body string) error {
		sentTo, sentBody = to, body
		return nil
	}
	defer func() { sendPassMail = old }()
	t0 := time.Date(2026, 12, 30, 21, 0, 0, 0, time.UTC)
	oldNow := passNow
	passNow = func() time.Time { return t0 }
	defer func() { passNow = oldNow }()

	if msg := p.mailPassCode("ML", "ML!~o@markus.ynm.hu", "Markus", "chgpass", "hash-new"); msg != "" {
		t.Fatalf("mailPassCode: %s", msg)
	}
	if sentTo != "markus@example.hu" {
		t.Fatalf("sent to %q", sentTo)
	}
	m := regexp.MustCompile(`\b(\d{6})\b`).FindStringSubmatch(sentBody)
	if m == nil {
		t.Fatalf("no 6-digit code in mail body")
	}
	code := m[1]
	if strings.Contains(sentBody, "hash-new") {
		t.Fatal("pending password hash must not be mailed")
	}
	// Wrong code rejected, good code accepted once.
	if _, st, _ := p.Db.VerifyPassChangeCode("Markus", "chgpass", "000000", t0); st == YnMDb.PassCodeOK {
		t.Fatal("wrong code accepted")
	}
	hash, st, _ := p.Db.VerifyPassChangeCode("Markus", "chgpass", code, t0.Add(time.Minute))
	if st != YnMDb.PassCodeOK || hash != "hash-new" {
		t.Fatalf("good code: %q %v", hash, st)
	}
	// Expired code rejected (mock clock).
	if msg := p.mailPassCode("ML", "ML!~o@markus.ynm.hu", "Markus", "chgpass", "h2"); msg != "" {
		t.Fatalf("mailPassCode2: %s", msg)
	}
	code2 := regexp.MustCompile(`\b(\d{6})\b`).FindStringSubmatch(sentBody)[1]
	if _, st, _ := p.Db.VerifyPassChangeCode("Markus", "chgpass", code2, t0.Add(11*time.Minute)); st != YnMDb.PassCodeExpired {
		t.Fatalf("expired code status %v", st)
	}
	// Grouped nick ML resolves to Markus account by host.
	if got := p.resolvePassAccount("ML", "ML!~o@markus.ynm.hu"); got != "Markus" {
		t.Fatalf("resolvePassAccount ML = %q", got)
	}
	if got := p.resolvePassAccount("ML", "ML!u@idegen.example"); got != "" {
		t.Fatalf("foreign ML resolved to %q", got)
	}
}
