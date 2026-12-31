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

func TestParseChanMode(t *testing.T) {
	cases := []struct {
		msg, cur, target, modes, params string
		ok                              bool
	}{
		{"!mode +nt", "#YnM", "#YnM", "+nt", "", true},
		{"!mode -i", "#YnM", "#YnM", "-i", "", true},
		{"!mode #teszt +k kulcs", "#YnM", "#teszt", "+k", "kulcs", true},
		{"!mode +l 50", "#YnM", "#YnM", "+l", "50", true},
		{"!mode +b *!*@rossz.host", "#YnM", "#YnM", "+b", "*!*@rossz.host", true},
		{"!mode", "#YnM", "", "", "", false},
		{"!mode nt", "#YnM", "", "", "", false},
		{"!mode +nt", "", "", "", "", false},
	}
	for _, c := range cases {
		target, modes, params, ok := parseChanMode(c.msg, c.cur)
		if ok != c.ok || target != c.target || modes != c.modes || params != c.params {
			t.Errorf("%q: got %q %q %q %v", c.msg, target, modes, params, ok)
		}
	}
	if commandMinLevel["mode"] != 4 {
		t.Fatal("mode min level owner (4) kell legyen, szervervezérlés")
	}
}
