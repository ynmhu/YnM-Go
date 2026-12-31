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

func TestDebugDedupeNormalizesTimestampAndPort(t *testing.T) {
	p := NewDebugChanPlugin(nil, "#ynm-debug")
	p.enqueue("2026/12/30 14:57:17 [WebhookPlugin] ⛔ Jogosulatlan webhook POST elutasítva (192.168.2.10:44336)")
	p.enqueue("2026/12/30 14:57:18 [WebhookPlugin] ⛔ Jogosulatlan webhook POST elutasítva (192.168.2.10:50000)")
	p.enqueue("2026/12/30 14:57:19 [WebhookPlugin] ⛔ Jogosulatlan webhook POST elutasítva (192.168.2.10:50001)")
	if p.sentInWin != 1 {
		t.Fatalf("sentInWin=%d, want 1", p.sentInWin)
	}
	if len(p.seen) != 1 {
		t.Fatalf("seen=%d, want 1", len(p.seen))
	}
	for _, seen := range p.seen {
		if seen.count != 3 || seen.pending != 3 {
			t.Fatalf("count=%d pending=%d, want 3/3", seen.count, seen.pending)
		}
	}
}

func TestDebugLineRejectsChannelEcho(t *testing.T) {
	line := "2026/12/30 15:07:46 [DEBUG] undernet login hint: :YnM-Beta!~o@Beta.ynm.hu PRIVMSG #ynm-debug :🐛 You are now logged in as YnM-Beta"
	if isDebugLine(line) {
		t.Fatal("debug szobából visszaolvasott PRIVMSG nem lehet új debug sor")
	}
	if !isDebugLine("2026/12/30 15:07:52 [WebhookPlugin] ⛔ Jogosulatlan webhook POST elutasítva") {
		t.Fatal("valódi hiba továbbra is debug sor")
	}
}
