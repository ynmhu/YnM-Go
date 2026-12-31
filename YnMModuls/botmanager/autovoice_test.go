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

import "testing"

// Scope-ok: global / server-global / channel szint közül a legmagasabb
// dönt; VIP (1) vagy felette +v, alatta -v.
func TestVipAutoVoiceModeScopes(t *testing.T) {
	cases := []struct {
		name                    string
		global, server, channel int
		want                    string
	}{
		{"global vip", 1, 0, 0, "+v"},
		{"server vip", 0, 1, 0, "+v"},
		{"channel vip", 0, 0, 1, "+v"},
		{"channel mod global nelkul", 0, 0, 2, "+v"},
		{"global owner", 4, 0, 0, "+v"},
		{"sehol nincs jog", 0, 0, 0, "-v"},
		{"masik csatorna joga nem szamit ide", 0, 0, 0, "-v"},
	}
	for _, c := range cases {
		if got := vipAutoVoiceMode(c.global, c.server, c.channel); got != c.want {
			t.Errorf("%s: vipAutoVoiceMode(%d,%d,%d) = %q, want %q",
				c.name, c.global, c.server, c.channel, got, c.want)
		}
	}
	if got := vipAutoVoiceMode(); got != "-v" {
		t.Errorf("vipAutoVoiceMode() = %q, want -v", got)
	}
}

func TestRoleLevelVipThreshold(t *testing.T) {
	if roleLevel("vip") != 1 || roleLevel("operator") != 2 ||
		roleLevel("user") != 0 || roleLevel("") != 0 {
		t.Fatal("roleLevel VIP küszöb hibás")
	}
}

func TestSlaveAutomodeHierarchy(t *testing.T) {
	if slaveRoleDefaultAutomode("vip") != "+v" || slaveRoleDefaultAutomode("mod") != "+h" ||
		slaveRoleDefaultAutomode("operator") != "+o" || slaveRoleDefaultAutomode("admin") != "+v" ||
		slaveRoleDefaultAutomode("owner") != "+v" || slaveRoleDefaultAutomode("user") != "off" {
		t.Fatal("slave automode defaults")
	}
	if slaveRoleMaxAutomode("admin") != "+o" || slaveRoleMaxAutomode("owner") != "+o" ||
		slaveRoleMaxAutomode("mod") != "+h" || slaveRoleMaxAutomode("vip") != "+v" {
		t.Fatal("slave automode max")
	}
	if !(slaveAutomodeLevel("owner") > slaveAutomodeLevel("admin") &&
		slaveAutomodeLevel("admin") > slaveAutomodeLevel("operator") &&
		slaveAutomodeLevel("operator") > slaveAutomodeLevel("mod") &&
		slaveAutomodeLevel("mod") > slaveAutomodeLevel("vip") &&
		slaveAutomodeLevel("vip") > slaveAutomodeLevel("user")) {
		t.Fatal("slave automode ladder")
	}
}
