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

package whatsapp

import (
	"os"
	"testing"
)

func TestMarkusPuppetLive(t *testing.T) {
	if os.Getenv("YNM_PUPPET_LIVE") != "1" {
		t.Skip("live test off")
	}
	cfg, err := LoadConfig("../../YnMConfig/whatsapp.yaml")
	if err != nil {
		t.Fatal(err)
	}
	cfg.Puppets.Channels["#ynm-debug"] = true
	p := &Plugin{cfg: cfg}
	// cert paths are relative to repo root; go test runs in package dir
	os.Chdir("../..")
	ok := p.puppetSend("Markus", "#YnM-Debug", "(Teszt) Markus puppet SASL ellenorzes")
	t.Logf("puppetSend=%v states=%+v", ok, p.puppetStates())
	if !ok {
		t.Fatalf("puppetSend failed, states=%+v", p.puppetStates())
	}
	p.puppetStop("Markus", "#YnM-Debug")
}
