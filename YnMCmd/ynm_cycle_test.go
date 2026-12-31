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

package YnMCmd

import "testing"

func TestParseCycleArgs(t *testing.T) {
	cases := []struct {
		args    []string
		channel string
		delay   int
		ok      bool
	}{
		{nil, "", 0, true},
		{[]string{"5"}, "", 5, true},
		{[]string{"10"}, "", 10, true},
		{[]string{"#szoba"}, "#szoba", 0, true},
		{[]string{"#szoba", "10"}, "#szoba", 10, true},
		{[]string{"10", "#szoba"}, "#szoba", 10, true},
		{[]string{"300"}, "", 300, true},
		{[]string{"301"}, "", 0, false},
		{[]string{"-1"}, "", 0, false},
		{[]string{"abc"}, "", 0, false},
		{[]string{"5", "6"}, "", 0, false},
		{[]string{"#a", "#b"}, "", 0, false},
	}
	for _, c := range cases {
		ch, d, ok := ParseCycleArgs(c.args)
		if ch != c.channel || d != c.delay || ok != c.ok {
			t.Errorf("ParseCycleArgs(%v) = %q,%d,%v want %q,%d,%v",
				c.args, ch, d, ok, c.channel, c.delay, c.ok)
		}
	}
}
