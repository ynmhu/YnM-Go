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

import "testing"

// Server+room hierarchy (Márkus, 2026-12-31): default OFF,
// server on = every room, room off wins, server off + room on
// works, minimum level room > server > global.
func TestPluginScopeHierarchy(t *testing.T) {
	t.Chdir(t.TempDir())
	db, err := NewAdminDB()
	if err != nil {
		t.Fatal(err)
	}
	on, off := true, false
	active := func(bot, ch, key string) bool {
		v, err := db.PluginScopeActive(bot, ch, key)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	if active("main", "#Room", "enable_ping") {
		t.Fatal("default must be OFF")
	}
	if err := db.SetPluginScope(PluginScopeServer, "main", "enable_ping", &on, nil, "test"); err != nil {
		t.Fatal(err)
	}
	if !active("main", "#Room", "enable_ping") || !active("main", "#Other", "enable_ping") {
		t.Fatal("server on must enable every room")
	}
	if err := db.SetPluginScope(PluginScopeRoom, PluginScopeKeyRoom("main", "#Room"), "enable_ping", &off, nil, "test"); err != nil {
		t.Fatal(err)
	}
	if active("main", "#Room", "enable_ping") || !active("main", "#Other", "enable_ping") {
		t.Fatal("room off must win over server on, other rooms stay on")
	}
	if err := db.SetPluginScope(PluginScopeServer, "main", "enable_ping", &off, nil, "test"); err != nil {
		t.Fatal(err)
	}
	if err := db.SetPluginScope(PluginScopeRoom, PluginScopeKeyRoom("main", "#Room"), "enable_ping", &on, nil, "test"); err != nil {
		t.Fatal(err)
	}
	if !active("main", "#Room", "enable_ping") || active("main", "#Other", "enable_ping") {
		t.Fatal("server off + room on must enable only that room")
	}
	// Other server unaffected.
	if active("undernet", "#Room", "enable_ping") {
		t.Fatal("scope must not leak to another server")
	}
	// Minimum level: global VIP, server mod, room admin.
	if err := db.SetPluginMinLevel("enable_dns", 1, "test"); err != nil {
		t.Fatal(err)
	}
	mod, admin := 2, 3
	if err := db.SetPluginScope(PluginScopeServer, "main", "enable_dns", &on, &mod, "test"); err != nil {
		t.Fatal(err)
	}
	if err := db.SetPluginScope(PluginScopeRoom, PluginScopeKeyRoom("main", "#Room"), "enable_dns", nil, &admin, "test"); err != nil {
		t.Fatal(err)
	}
	if lvl, ok, _ := db.PluginScopeMinLevel("main", "#Room", "enable_dns"); !ok || lvl != 3 {
		t.Fatalf("room min must be admin, got %d ok=%v", lvl, ok)
	}
	if lvl, ok, _ := db.PluginScopeMinLevel("main", "#Other", "enable_dns"); !ok || lvl != 2 {
		t.Fatalf("server min must be mod, got %d ok=%v", lvl, ok)
	}
	if lvl, ok, _ := db.PluginScopeMinLevel("undernet", "#Room", "enable_dns"); !ok || lvl != 1 {
		t.Fatalf("global min must apply elsewhere, got %d ok=%v", lvl, ok)
	}
	// Clearing room row returns to server setting.
	if err := db.SetPluginScope(PluginScopeRoom, PluginScopeKeyRoom("main", "#Room"), "enable_dns", nil, nil, "test"); err != nil {
		t.Fatal(err)
	}
	if lvl, ok, _ := db.PluginScopeMinLevel("main", "#Room", "enable_dns"); !ok || lvl != 2 {
		t.Fatalf("cleared room must inherit server min, got %d ok=%v", lvl, ok)
	}
}
