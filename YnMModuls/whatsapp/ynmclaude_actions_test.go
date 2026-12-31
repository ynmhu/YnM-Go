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

import "testing"

func TestParseYnMClaudeAction(t *testing.T) {
	cases := []struct {
		text, kind, body string
		ok, topic        bool
	}{
		{"Tudsz topicot tenni itt?", "capability", "", true, false},
		{"vagy kitüzni üzenetet", "askpin", "", true, false},
		{"topic: Boldog új évet!", "description", "Boldog új évet!", true, true},
		{"kitűzni: Fontos közlemény", "pin", "Fontos közlemény", true, false},
		{"!pin Fontos", "pin", "Fontos", true, false},
		{"!topic Fontos", "pin", "Fontos", true, true},
		{"!unpin", "unpin", "", true, false},
		{"!leiras Új leírás", "description", "Új leírás", true, false},
		{"Ha új év napján Ai zok egész évben aizni fogok?", "", "", false, false},
		{"szia, mi újság?", "", "", false, false},
	}
	for _, c := range cases {
		a, ok := parseYnMClaudeAction(c.text)
		if ok != c.ok || a.kind != c.kind || a.text != c.body || a.topic != c.topic {
			t.Errorf("%q: got %+v ok=%v, want kind=%q body=%q topic=%v ok=%v", c.text, a, ok, c.kind, c.body, c.topic, c.ok)
		}
	}
}
