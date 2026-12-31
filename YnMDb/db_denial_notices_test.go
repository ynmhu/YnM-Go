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

func TestDenialNoticeHostOnlyOnce(t *testing.T) {
	sqlDB, err := sql.Open("sqlite3", filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	db := &AdminDB{db: sqlDB, SQL: sqlDB}

	first, err := db.MarkDenialNotice("main", "Neved67!o@2zyce3647r4e4.ynm")
	if err != nil || !first {
		t.Fatalf("first mark = %v, %v", first, err)
	}
	// Same host, different nick: still the same list entry.
	second, err := db.MarkDenialNotice("main", "MasikNick!x@2zyce3647r4e4.ynm")
	if err != nil || second {
		t.Fatalf("second mark = %v, %v", second, err)
	}
	active, err := db.DenialNoticeActive("main", "Barki!y@2zyce3647r4e4.ynm")
	if err != nil || !active {
		t.Fatalf("active = %v, %v", active, err)
	}
	// Scope separates main bot from slave bots.
	active, err = db.DenialNoticeActive("undernet-slave", "Neved67!o@2zyce3647r4e4.ynm")
	if err != nil || active {
		t.Fatalf("slave scope active = %v, %v", active, err)
	}
	// Only the host is stored, never the nick.
	var host string
	if err := sqlDB.QueryRow(`SELECT host FROM denial_notices WHERE scope='main'`).Scan(&host); err != nil {
		t.Fatal(err)
	}
	if host != "*!*@2zyce3647r4e4.ynm" {
		t.Fatalf("stored host = %q", host)
	}
	// Clearing (rights granted) removes it from the list.
	if err := db.ClearDenialNotice("main", "Neved67!o@2zyce3647r4e4.ynm"); err != nil {
		t.Fatal(err)
	}
	active, err = db.DenialNoticeActive("main", "Neved67!o@2zyce3647r4e4.ynm")
	if err != nil || active {
		t.Fatalf("after clear active = %v, %v", active, err)
	}
}
