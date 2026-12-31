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

package botmanager

import (
	"testing"

	owner "git.ynm.hu/markus/YnM-Go/YnMAdmin"
	"git.ynm.hu/markus/YnM-Go/YnMDb"
)

// Márkus szabálya (2026-12-30): új slave / új szoba = minden plugin
// KI usernek, semmi parancs (ping/help sem), csak owner bármit.
// Owner kapcsol be szobánként; meglévő (legacy) szoba nem némul el.
func TestSlaveOwnerOnlyDefault(t *testing.T) {
	t.Chdir(t.TempDir())
	db, err := YnMDb.NewAdminDB()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.SeedSlaveLegacy([][2]string{{"oldbot", "#Old"}}); err != nil {
		t.Fatal(err)
	}
	// Startup migration: legacy rooms become explicit room
	// activations (Márkus, 2026-12-31).
	if _, err := db.SeedPluginScopeRoomActive("oldbot", "#Old",
		[]string{"enable_ping", "enable_help", "enable_joke", "enable_xp"}); err != nil {
		t.Fatal(err)
	}
	enabled := true
	cfg := SlavesConfig{Slaves: map[string]SlaveConfig{
		"newbot": {Enabled: &enabled, Nickname: "YnM-Go", ConsoleChannel: "#New",
			Channels: []ChannelConfig{{Name: "#New", Enabled: &enabled}}},
		"oldbot": {Enabled: &enabled, Nickname: "YnM-Go", ConsoleChannel: "#Old",
			Channels: []ChannelConfig{{Name: "#Old", Enabled: &enabled}}},
		// Owner explicit bot-szintű bekapcsolás: weather mehet usernek is.
		"openbot": {Enabled: &enabled, Nickname: "YnM-Go", ConsoleChannel: "#Open",
			Plugins:  map[string]bool{"weather": true, "joke": false},
			Channels: []ChannelConfig{{Name: "#Open", Enabled: &enabled}}},
	}}
	bm := &BotManagerPlugin{
		config:      &cfg,
		slaves:      map[string]*ManagedSlave{},
		adminPlugin: &owner.YnmAdminPlugin{Db: db},
	}

	// Új szoba: usernek semmi, csendben (üres indok).
	for _, cmd := range []string{"!ping", "!help", "!lang hu", "!whoami", "!vicc", "!ido Budapest", "!szekelyhon"} {
		if ok, why := bm.pluginAllowed("newbot", "#New", cmd); ok || why != "" {
			t.Fatalf("%s must be silently off for users in new slave room (ok=%v why=%q)", cmd, ok, why)
		}
		// VIP/mod/admin szint sem nyitja meg.
		for _, lvl := range []int{1, 2, 3} {
			if ok, _ := bm.pluginAllowedLevel("newbot", "#New", cmd, lvl); ok {
				t.Fatalf("%s must stay off at level %d in new slave room", cmd, lvl)
			}
		}
		// Owner bármit.
		if ok, _ := bm.pluginAllowedLevel("newbot", "#New", cmd, 4); !ok {
			t.Fatalf("owner must reach %s in new slave room", cmd)
		}
	}
	if bm.pluginGroupAllowed("newbot", "#New", "xp") {
		t.Fatal("xp/chat group must be off by default in new slave room")
	}
	// DM új slave-nek: usernek semmi, ownernek minden.
	if ok, _ := bm.pluginAllowed("newbot", "Valaki", "!ping"); ok {
		t.Fatal("DM to new slave must be off for users")
	}
	if ok, _ := bm.pluginAllowedLevel("newbot", "Valaki", "!vicc", 4); !ok {
		t.Fatal("owner DM to new slave must work")
	}
	// Meglévő slave DM + legacy szoba változatlan.
	if ok, _ := bm.pluginAllowed("oldbot", "Valaki", "!vicc"); !ok {
		t.Fatal("DM to existing slave must keep old behaviour")
	}
	for _, cmd := range []string{"!ping", "!help", "!vicc"} {
		if ok, _ := bm.pluginAllowed("oldbot", "#Old", cmd); !ok {
			t.Fatalf("legacy slave room must keep %s", cmd)
		}
	}
	if !bm.pluginGroupAllowed("oldbot", "#Old", "xp") {
		t.Fatal("legacy slave room must keep xp")
	}
	// Owner explicit kapcsoló: weather on = user mehet, joke off =
	// user nem, owner igen.
	if ok, _ := bm.pluginAllowed("openbot", "#Open", "!ido Budapest"); !ok {
		t.Fatal("explicitly enabled plugin must work for users")
	}
	if ok, _ := bm.pluginAllowed("openbot", "#Open", "!vicc"); ok {
		t.Fatal("explicitly disabled plugin must stay off for users")
	}
	if ok, _ := bm.pluginAllowedLevel("openbot", "#Open", "!vicc", 4); !ok {
		t.Fatal("owner must bypass plugin switches")
	}
	// Panel Rooms/Edit aktiválás szobánként nyit usernek.
	if err := db.SetChannelPluginActive("enable_joke", "#New", true, "test"); err != nil {
		t.Fatal(err)
	}
	if ok, _ := bm.pluginAllowed("newbot", "#New", "!vicc"); !ok {
		t.Fatal("panel-activated plugin must work for users in slave room")
	}
	if ok, _ := bm.pluginAllowed("newbot", "#New", "!ping"); ok {
		t.Fatal("other commands stay off after panel activation of one plugin")
	}
	// Server+room hierarchy (Márkus, 2026-12-31): ping on for the
	// whole server = every room; room off wins over server on;
	// server off + room on = only that room.
	on, off := true, false
	if err := db.SetPluginScope("server", "newbot", "enable_ping", &on, nil, "test"); err != nil {
		t.Fatal(err)
	}
	if ok, _ := bm.pluginAllowed("newbot", "#New", "!ping"); !ok {
		t.Fatal("server-level ping must work in every room")
	}
	if err := db.SetPluginScope("room", "newbot|#new", "enable_ping", &off, nil, "test"); err != nil {
		t.Fatal(err)
	}
	if ok, _ := bm.pluginAllowed("newbot", "#New", "!ping"); ok {
		t.Fatal("room off must win over server on")
	}
	if err := db.SetPluginScope("server", "newbot", "enable_ping", &off, nil, "test"); err != nil {
		t.Fatal(err)
	}
	if err := db.SetPluginScope("room", "newbot|#new", "enable_ping", &on, nil, "test"); err != nil {
		t.Fatal(err)
	}
	if ok, _ := bm.pluginAllowed("newbot", "#New", "!ping"); !ok {
		t.Fatal("room on must work while server is off")
	}
	// Scoped minimum level: dns admin in this room, VIP gets no.
	admin := 3
	if err := db.SetPluginScope("room", "newbot|#new", "enable_dns", &on, &admin, "test"); err != nil {
		t.Fatal(err)
	}
	if lvl, ok, err := db.PluginScopeMinLevel("newbot", "#New", "enable_dns"); err != nil || !ok || lvl != 3 {
		t.Fatalf("room min level must resolve to admin, got %d ok=%v err=%v", lvl, ok, err)
	}
}
