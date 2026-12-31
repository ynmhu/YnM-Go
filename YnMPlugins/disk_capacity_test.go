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

import "testing"

func TestDiskCapacityLevel(t *testing.T) {
	cases := []struct {
		pct, free float64
		want      string
	}{
		{79, 183, "ok"},
		{97, 129, "warn"},
		{90, 15, "warn"},
		{98, 100, "crit"},
		{90, 5, "crit"},
	}
	for _, c := range cases {
		if got := diskCapacityLevel(c.pct, c.free, 95, 98, 20, 10); got != c.want {
			t.Errorf("pct=%v free=%v got %s want %s", c.pct, c.free, got, c.want)
		}
	}
}

func TestEveningWindow(t *testing.T) {
	if !inEveningWindow(18, 18, 20) || !inEveningWindow(19, 18, 20) || inEveningWindow(20, 18, 20) || inEveningWindow(17, 18, 20) {
		t.Fatal("evening window hibás")
	}
}

func TestDownloadDirOnMount(t *testing.T) {
	if !downloadDirOnMount("/media/F8/f", "/media/F8") || downloadDirOnMount("/media/F80/f", "/media/F8") {
		t.Fatal("downloadDir mount egyezés hibás")
	}
}
