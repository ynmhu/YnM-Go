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

package YnMIrC

import "testing"

func TestOwnOpChange(t *testing.T) {
	cases := []struct {
		modes, args, nick string
		gain, loss        bool
	}{
		{"+o", "YnM-Go", "YnM-Go", true, false},
		{"+o", "Csibesz", "YnM-Go", false, false},
		{"-o", "YnM-Go", "YnM-Go", false, true},
		{"+ov", "Csibesz YnM-Go", "YnM-Go", false, false},
		{"+vo", "Csibesz YnM-Go", "YnM-Go", true, false},
		{"+o-v", "YnM-Go Csibesz", "YnM-Go", true, false},
		{"-o+v", "YnM-Go YnM-Go", "YnM-Go", false, true},
		{"+nt", "", "YnM-Go", false, false},
		{"+b", "*!*@bad.host", "YnM-Go", false, false},
		{"+q", "ynm-go", "YnM-Go", true, false},
	}
	for _, c := range cases {
		g, l := OwnOpChange(c.modes, c.args, c.nick)
		if g != c.gain || l != c.loss {
			t.Errorf("OwnOpChange(%q,%q,%q)=(%v,%v) want (%v,%v)", c.modes, c.args, c.nick, g, l, c.gain, c.loss)
		}
	}
}
