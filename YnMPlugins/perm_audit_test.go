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

package ynm

import (
	"os"
	"strings"
	"testing"

	"git.ynm.hu/markus/YnM-Go/YnMAdmin"
	"git.ynm.hu/markus/YnM-Go/YnMConfig"
	"git.ynm.hu/markus/YnM-Go/YnMDb"
	"git.ynm.hu/markus/YnM-Go/YnMIrC"
)

func testAdmin(t *testing.T) *owner.YnmAdminPlugin {
	t.Helper()
	os.RemoveAll("data")
	db, err := YnMDb.NewAdminDB()
	if err != nil {
		t.Fatal(err)
	}
	users := []struct{ nick, host, role string }{
		{"tesztuser", "*!*@user.test", "user"},
		{"tesztvip", "*!*@vip.test", "vip"},
		{"tesztadmin", "*!*@admin.test", "admin"},
		{"tesztowner", "*!*@owner.test", "owner"},
	}
	for _, u := range users {
		if _, err := db.Exec("INSERT INTO users (nick, hostmask, role) VALUES (?, ?, ?)", u.nick, u.host, u.role); err != nil {
			t.Fatal(err)
		}
	}
	return &owner.YnmAdminPlugin{Db: db, Cfg: &YnMConfig.Config{}}
}

func msg(nick, host, text string) YnMIrC.Message {
	return YnMIrC.Message{Nick: nick, Sender: nick + "!u@" + host, Channel: "#YnM", Text: text}
}

func TestDangerousCommandPermissions(t *testing.T) {
	admin := testAdmin(t)
	defer os.RemoveAll("data")

	// !tconfig: user/vip elutasítva, admin átmegy (config választ kap)
	rss := NewTorrentRSS(nil, YnMConfig.TorrentConfig{Name: "teszt"}, admin)
	if r := rss.HandleMessage(msg("tesztuser", "user.test", "!tconfig status")); !strings.Contains(r, "Admin") {
		t.Errorf("tconfig user: %q", r)
	}
	if r := rss.HandleMessage(msg("tesztvip", "vip.test", "!tconfig disable")); !strings.Contains(r, "Admin") {
		t.Errorf("tconfig vip: %q", r)
	}
	if r := rss.HandleMessage(msg("tesztadmin", "admin.test", "!tconfig status")); strings.Contains(r, "⛔") {
		t.Errorf("tconfig admin elutasítva: %q", r)
	}

	// !xp del/save/debug/file: csak admin+
	xp := NewXPPlugin(&XPManager{db: map[string]map[string]*XPData{}}, admin)
	for _, cmd := range []string{"!xp del tesztuser", "!xp save", "!xp debug", "!xp file"} {
		if r := xp.HandleMessage(msg("tesztvip", "vip.test", cmd)); !strings.Contains(r, "Admin") {
			t.Errorf("xp vip %s: %q", cmd, r)
		}
	}
	if r := xp.HandleMessage(msg("tesztadmin", "admin.test", "!xp del nincsilyen")); strings.Contains(r, "⛔") {
		t.Errorf("xp del admin elutasítva: %q", r)
	}
	// sima !xp marad mindenkié
	if r := xp.HandleMessage(msg("tesztuser", "user.test", "!xp")); strings.Contains(r, "⛔") {
		t.Errorf("xp user elutasítva: %q", r)
	}

	// !mp3scan: csak admin+
	mp3 := &Mp3ScannerPlugin{adminPlugin: admin}
	if r := mp3.HandleMessage(msg("tesztvip", "vip.test", "!mp3scan")); !strings.Contains(r, "Admin") {
		t.Errorf("mp3scan vip: %q", r)
	}
	if r := mp3.HandleMessage(msg("tesztuser", "user.test", "!mp3debug")); !strings.Contains(r, "Admin") {
		t.Errorf("mp3debug user: %q", r)
	}

	// !nmap: VIP már nem elég, admin igen
	nmap := NewNmapPlugin(nil, admin)
	if r := nmap.HandleMessage(msg("tesztvip", "vip.test", "!nmap example.com")); r != "" {
		t.Errorf("nmap vip átment: %q", r)
	}

	// HasAccess szerepkörök (slave/socket út)
	if admin.HasAccess("tesztuser!u@user.test", "bot") {
		t.Error("HasAccess bot user=true")
	}
	if !admin.HasAccess("tesztowner!u@owner.test", "bot") {
		t.Error("HasAccess bot owner=false")
	}
	if admin.HasAccess("tesztvip!u@vip.test", "cycle") {
		t.Error("HasAccess cycle vip=true")
	}
	if !admin.HasAccess("tesztvip!u@vip.test", "voice") {
		t.Error("HasAccess voice vip=false")
	}
	if admin.HasAccess("tesztvip!u@vip.test", "op") {
		t.Error("HasAccess op vip=true")
	}

	// delhost: más hostját nem törölheti sima user
	if r := admin.HandleDelHost("tesztuser", "tesztuser!u@user.test", "owner.test"); !strings.Contains(r, "⛔") {
		t.Errorf("delhost másé: %q", r)
	}
	// saját hostját törölheti (admin sajátját, hogy a többi teszt ne sérüljön: vip)
	if r := admin.HandleDelHost("tesztvip", "tesztvip!u@vip.test", "vip.test"); strings.Contains(r, "⛔") {
		t.Errorf("delhost saját elutasítva: %q", r)
	}
}

func TestDebugLineFilter(t *testing.T) {
	if !isDebugLine("2026/12/27 [Monitor] Heartbeat hiba: connection refused") {
		t.Error("hiba sor nem ment át")
	}
	if isDebugLine("2026/12/27 Joining channel #YnM") {
		t.Error("normál sor átment")
	}
	p := NewDebugChanPlugin(nil, "#ynm-debug")
	for i := 0; i < 15; i++ {
		p.enqueue("ERROR teszt " + itoa(i))
	}
	if p.sentInWin != 10 || p.dropped != 5 {
		t.Errorf("rate limit: sent=%d dropped=%d", p.sentInWin, p.dropped)
	}
	p2 := NewDebugChanPlugin(nil, "#ynm-debug")
	p2.enqueue("ERROR ugyanaz")
	p2.enqueue("ERROR ugyanaz")
	if p2.sentInWin != 1 {
		t.Errorf("dedupe: sent=%d", p2.sentInWin)
	}
}
