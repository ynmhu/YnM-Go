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
	"testing"

	"git.ynm.hu/markus/YnM-Go/YnMConfig"
	_ "github.com/mattn/go-sqlite3"
)

func TestProtectedRoomsAndEnsure(t *testing.T) {
	p := &YnMApiPlugin{cfg: &YnMConfig.Config{ConsoleChannel: "#YnM-Go", DebugChannel: "#ynm-debug"}}
	rooms := p.protectedRooms()
	if protectedKindOf(rooms, "#ynm-go") != "console" {
		t.Fatal("console kind")
	}
	if protectedKindOf(rooms, "#YNM-DEBUG") != "debug" {
		t.Fatal("debug kind")
	}
	if protectedKindOf(rooms, "#magyar") != "" {
		t.Fatal("regular channel must not be protected")
	}
	db, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	_, err = db.Exec(`CREATE TABLE channels (id INTEGER PRIMARY KEY, name TEXT, owner TEXT, owner_hostmask TEXT, auto_op INT, auto_voice INT, auto_halfop INT, created_at TEXT);
		CREATE TABLE channel_users (nick TEXT, hostmask TEXT, channel TEXT, role TEXT, auto_op INT, auto_voice INT, auto_halfop INT, added_by TEXT, created_at TEXT);
		INSERT INTO channels (name, owner, owner_hostmask) VALUES ('#YnM-Go','Markus','*!*@example')`)
	if err != nil {
		t.Fatal(err)
	}
	p.ensureProtectedChannels(db)
	p.ensureProtectedChannels(db) // idempotent
	var n int
	if err := db.QueryRow("SELECT COUNT(*) FROM channels WHERE name='#ynm-debug'").Scan(&n); err != nil || n != 1 {
		t.Fatalf("debug row count=%d err=%v", n, err)
	}
	// No debug room selected -> no debug protected room.
	p.cfg.DebugChannel = ""
	if protectedKindOf(p.protectedRooms(), "#ynm-debug") != "" {
		t.Fatal("debug without room must not be protected")
	}
}

func TestSystemReaders(t *testing.T) {
	if _, _, ok := readProcStatCPU(); !ok {
		t.Skip("no /proc/stat")
	}
	mem := readMeminfo()
	if mem["MemTotal"] == 0 {
		t.Fatal("MemTotal")
	}
	_ = readNetDev()
}
