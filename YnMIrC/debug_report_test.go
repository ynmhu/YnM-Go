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

func TestIsOwnServerHost(t *testing.T) {
	own := []string{"irc.ynm.hu", "ynm.hu", "192.168.0.154", "192.168.0.154:6697", "localhost", "127.0.0.1"}
	for _, h := range own {
		if !IsOwnServerHost(h) {
			t.Fatalf("saját szervernek kell lennie: %s", h)
		}
	}
	external := []string{"eu.undernet.org", "irc.libera.chat", "8.8.8.8", ""}
	for _, h := range external {
		if IsOwnServerHost(h) {
			t.Fatalf("külső szervernek kell lennie: %s", h)
		}
	}
}
