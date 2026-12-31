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

package command

import "testing"

func TestCommandsByPlugin(t *testing.T) {
	m := CommandsByPlugin()
	cases := map[string][]string{
		"enable_ssh":  {"ssh"},
		"enable_ping": {"ping"},
		"enable_ora":  {"delora", "ora", "orak"},
	}
	for plugin, want := range cases {
		got := m[plugin]
		if len(got) != len(want) {
			t.Fatalf("%s: got %v want %v", plugin, got, want)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("%s: got %v want %v", plugin, got, want)
			}
		}
	}
	if len(m["enable_weeklyreport"]) == 0 || len(m["enable_yt"]) == 0 {
		t.Fatalf("alias keys missing: %v %v", m["enable_weeklyreport"], m["enable_yt"])
	}
}
