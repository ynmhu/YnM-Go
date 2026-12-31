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

package YnM

import (
	"testing"

	"git.ynm.hu/markus/YnM-Go/YnMIrC"
)

// A WhatsApp command echoed to IRC by the user's puppet must never
// execute a second time from the IRC side — dangerous commands
// included. The WhatsApp-side dispatch is the single execution.
// Mock only: no command actually runs here.
func TestPuppetEchoNeverDispatchesTwice(t *testing.T) {
	pm := &PluginManager{}
	for _, text := range []string{"!ping", "-ping", ".ping", "!ssh", "!die", "!restart", "!api off", "!apitoken"} {
		reply, out := pm.HandleMainMessage(YnMIrC.Message{
			Sender:   "Markus!~o@markus.ynm.hu",
			Hostmask: "Markus!~o@markus.ynm.hu",
			Nick:     "Markus",
			Channel:  "#Magyar",
			Text:     text,
			Account:  "Markus",
		})
		if reply != "" {
			t.Fatalf("puppet echo %q produced reply %q, want silence", text, reply)
		}
		if !out.HasEffectiveLevel || out.EffectiveLevel != 0 || out.Registered || out.Account != "" {
			t.Fatalf("puppet echo %q must carry no rights: %+v", text, out)
		}
	}
}
