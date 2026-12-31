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

func TestGuestRateEscalation(t *testing.T) {
	sqlDB, err := sql.Open("sqlite3", filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	db := &AdminDB{db: sqlDB, SQL: sqlDB}
	t0 := time.Date(2026, 12, 30, 8, 0, 0, 0, time.UTC)
	id := "Valaki!u@host.example"

	check := func(at time.Time, wantAllowed, wantNotify bool) {
		t.Helper()
		res, err := db.GuestRateCheck("main", id, "ping", at)
		if err != nil {
			t.Fatal(err)
		}
		if res.Allowed != wantAllowed || res.Notify != wantNotify {
			t.Fatalf("at %v: got %+v want allowed=%v notify=%v", at, res, wantAllowed, wantNotify)
		}
	}

	check(t0, true, false)                      // 1st use runs
	check(t0.Add(30*time.Second), false, true)  // <1m: blocked + one notice
	check(t0.Add(40*time.Second), false, false) // still blocked, silent
	check(t0.Add(time.Minute), true, false)     // after 1m: 2nd use, next +5m
	check(t0.Add(3*time.Minute), false, true)   // blocked, one notice
	check(t0.Add(6*time.Minute), true, false)   // after 5m: 3rd use, next +10m
	check(t0.Add(10*time.Minute), false, true)  // blocked
	check(t0.Add(16*time.Minute), true, false)  // after 10m: 4th use, next +60m
	check(t0.Add(30*time.Minute), false, true)  // blocked
	check(t0.Add(76*time.Minute), true, false)  // after 60m: 5th use, next +24h
	check(t0.Add(2*time.Hour), false, true)     // blocked, one notice
	check(t0.Add(3*time.Hour), false, false)    // silent
	t1 := t0.Add(76 * time.Minute).Add(24 * time.Hour)
	check(t1, true, false)                // after 24h: runs, next +24h again
	check(t1.Add(time.Hour), false, true) // still every-24h stage
	t1 = t1.Add(24 * time.Hour)
	check(t1, true, false)
	// Per-command counters are separate.
	res, err := db.GuestRateCheck("main", id, "help", t0)
	if err != nil || !res.Allowed {
		t.Fatalf("help separate counter: %+v %v", res, err)
	}
	// Nick change does not reset: identity is host-based, caller passes
	// host identity; a different nick with same host hash input is the
	// same row only if caller normalizes — verify scope separation.
	res, err = db.GuestRateCheck("whatsapp", id, "ping", t0)
	if err != nil || !res.Allowed {
		t.Fatalf("scope separate: %+v %v", res, err)
	}
	// Identity stored hashed, never raw.
	var stored string
	if err := sqlDB.QueryRow(`SELECT identity_hash FROM guest_rate_limits LIMIT 1`).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored == id || len(stored) != 64 {
		t.Fatalf("identity not hashed: %q", stored)
	}
	// Clearing (rights granted) resets.
	if err := db.ClearGuestRate("main", id); err != nil {
		t.Fatal(err)
	}
	check(t1.Add(20*time.Second), true, false)
}

func TestGuestRateSlowSecondUse(t *testing.T) {
	sqlDB, err := sql.Open("sqlite3", filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	db := &AdminDB{db: sqlDB, SQL: sqlDB}
	t0 := time.Date(2026, 12, 30, 8, 0, 0, 0, time.UTC)
	if res, _ := db.GuestRateCheck("main", "h@x", "help", t0); !res.Allowed {
		t.Fatal("first")
	}
	// Second use after 5 minutes runs (1m wait long past), then
	// the 5m wait applies before the third use.
	if res, _ := db.GuestRateCheck("main", "h@x", "help", t0.Add(5*time.Minute)); !res.Allowed {
		t.Fatal("second slow")
	}
	if res, _ := db.GuestRateCheck("main", "h@x", "help", t0.Add(9*time.Minute)); res.Allowed || !res.Notify {
		t.Fatalf("third should block+notify: %+v", res)
	}
	if res, _ := db.GuestRateCheck("main", "h@x", "help", t0.Add(10*time.Minute)); !res.Allowed {
		t.Fatal("third after 5m wait")
	}
	// 24h after last allowed use resets the escalation.
	if res, _ := db.GuestRateCheck("main", "h@x", "help", t0.Add(10*time.Minute).Add(24*time.Hour)); !res.Allowed {
		t.Fatal("reset after 24h")
	}
	if res, _ := db.GuestRateCheck("main", "h@x", "help", t0.Add(10*time.Minute).Add(24*time.Hour).Add(30*time.Second)); res.Allowed {
		t.Fatal("after reset the 1m wait applies again")
	}
}
