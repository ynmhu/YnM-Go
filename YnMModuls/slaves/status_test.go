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

package main

import (
	"strings"
	"testing"
	"time"
)

func TestCollectStatusOwnDataNoInternalIP(t *testing.T) {
	sb := NewSlaveBot(SlaveConfig{
		Name: "YnM-Go", Network: "RusChat", Server: "ruschat.net", Port: 6697,
		SSL: true, TLS: true, Nickname: "YnM-Go",
		Channels:       []ChildChannel{{Name: "#YnM-Go"}},
		ConsoleChannel: "#YnM-Go",
	}, "")
	sb.startTime = time.Now().Add(-10 * time.Minute)
	snap := sb.collectStatus()
	if snap.Nick != "YnM-Go" || snap.Network != "RusChat" {
		t.Fatalf("own identity wrong: %+v", snap)
	}
	if snap.UptimeSeconds < 590 || snap.UptimeSeconds > 610 {
		t.Fatalf("uptime wrong: %d", snap.UptimeSeconds)
	}
	if len(snap.Channels) != 1 || !strings.EqualFold(snap.Channels[0], "#YnM-Go") {
		t.Fatalf("channels wrong: %v", snap.Channels)
	}
	if strings.Contains(snap.Server, "192.168.") {
		t.Fatalf("internal IP leaked: %q", snap.Server)
	}
}
