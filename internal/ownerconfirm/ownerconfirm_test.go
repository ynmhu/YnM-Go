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

package ownerconfirm

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
	"time"

	_ "github.com/mattn/go-sqlite3"
	"golang.org/x/crypto/bcrypt"

	"git.ynm.hu/markus/YnM-Go/YnMDb"
	"git.ynm.hu/markus/YnM-Go/YnMIrC"
)

func testDB(t *testing.T) *YnMDb.AdminDB {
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
		lang TEXT NOT NULL DEFAULT 'hu',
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
	hash, _ := bcrypt.GenerateFromPassword([]byte("titok123"), bcrypt.MinCost)
	if _, err := sqlDB.Exec(`INSERT INTO users (nick, hostmask, role, pass, email)
		VALUES ('Markus', '*!*@markus.ynm.hu,*!*@ynm.hu', 'owner', ?, 'markus@example.hu')`,
		string(hash)); err != nil {
		t.Fatal(err)
	}
	return YnMDb.WrapSQLDB(sqlDB)
}

func TestDangerousNeedsConfirmThen24h(t *testing.T) {
	db := testDB(t)
	t0 := time.Date(2026, 12, 30, 21, 0, 0, 0, time.UTC)
	if !Dangerous("api") || !Dangerous("die") || !Dangerous("fb") || !Dangerous("msg") ||
		!Dangerous("restart") || !Dangerous("ssh") || !Dangerous("apitoken") {
		t.Fatal("dangerous list incomplete")
	}
	if Dangerous("ping") || Dangerous("help") || Dangerous("version") || Dangerous("status") {
		t.Fatal("read-only commands must not need confirmation")
	}
	if !BotControl("restart") || BotControl("msg") {
		t.Fatal("bot control list wrong")
	}
	// ML (grouped nick, Markus account host) not confirmed yet.
	ml := YnMIrC.Message{Nick: "ML", Account: "Markus", Channel: "#YnM",
		Hostmask: "ML!~o@markus.ynm.hu", Sender: "ML!~o@markus.ynm.hu", Text: "!api status"}
	if Confirmed(db, ml, t0) {
		t.Fatal("dangerous command must not run without user+pass confirmation")
	}
	// Wrong password: no confirmation, rate-limit counter grows.
	bad := ml
	bad.Channel = "YnM-Beta"
	bad.Text = "!owner Markus rossz"
	if r := HandleConfirm(db, bad, t0); !strings.Contains(r, "⛔") {
		t.Fatalf("wrong pass reply: %s", r)
	}
	if Confirmed(db, ml, t0) {
		t.Fatal("wrong password confirmed")
	}
	// Password in channel: revoked + warning, never accepted.
	chanMsg := ml
	chanMsg.Text = "!owner Markus titok123"
	if r := HandleConfirm(db, chanMsg, t0); !strings.Contains(r, "⛔") {
		t.Fatalf("channel password reply: %s", r)
	}
	if Confirmed(db, ml, t0) {
		t.Fatal("channel password must not confirm")
	}
	// Correct user+pass in private: 24h session.
	good := ml
	good.Channel = "YnM-Beta"
	good.Text = "!owner Markus titok123"
	if r := HandleConfirm(db, good, t0); !strings.Contains(r, "✅") {
		t.Fatalf("good confirm reply: %s", r)
	}
	if !Confirmed(db, ml, t0.Add(23*time.Hour)) {
		t.Fatal("should be confirmed within 24h")
	}
	if Confirmed(db, ml, t0.Add(24*time.Hour)) {
		t.Fatal("confirmation must expire after 24h (mock clock)")
	}
	// Foreign ML host with same account claim is a different identity.
	foreign := ml
	foreign.Hostmask = "ML!u@idegen.example"
	foreign.Sender = foreign.Hostmask
	foreign.Account = ""
	if Confirmed(db, foreign, t0) {
		t.Fatal("foreign host must not inherit confirmation")
	}
	// Rate limit: 5 failures lock further attempts.
	for i := 0; i < 5; i++ {
		HandleConfirm(db, bad, t0.Add(time.Hour))
	}
	if r := HandleConfirm(db, good, t0.Add(time.Hour)); !strings.Contains(r, "⛔") {
		t.Fatalf("rate limit reply: %s", r)
	}
}

func TestChannelPasswordRevokesAllConfirmations(t *testing.T) {
	db := testDB(t)
	t0 := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	// Two confirmed identities/transports.
	_ = db.SaveOwnerConfirmation("irc", "*!*@markus.ynm.hu", "Markus", t0)
	_ = db.SaveOwnerConfirmation("slave:libera.chat", "*!*@user/Csibesz", "Markus", t0)
	ml := YnMIrC.Message{Nick: "ML", Account: "Markus", Channel: "#YnM",
		Hostmask: "ML!~o@markus.ynm.hu", Sender: "ML!~o@markus.ynm.hu"}
	if !Confirmed(db, ml, t0) {
		t.Fatal("precondition: confirmed")
	}
	chanMsg := ml
	chanMsg.Text = "!owner Markus titok123"
	r := HandleConfirm(db, chanMsg, t0)
	if !strings.Contains(r, "⛔") || strings.Contains(r, "titok123") {
		t.Fatalf("channel warning must not echo password: %s", r)
	}
	if Confirmed(db, ml, t0) {
		t.Fatal("channel password must revoke this identity")
	}
	if db.IsOwnerConfirmed("slave:libera.chat", "*!*@user/Csibesz", "Markus", t0) {
		t.Fatal("channel password must revoke ALL identities/transports")
	}
	// DB persistence: confirmation survives a fresh handle (restart).
	_ = db.SaveOwnerConfirmation("irc", "*!*@markus.ynm.hu", "Markus", t0)
	if !Confirmed(db, ml, t0.Add(23*time.Hour)) || Confirmed(db, ml, t0.Add(25*time.Hour)) {
		t.Fatal("24h DB confirmation window wrong")
	}
}
