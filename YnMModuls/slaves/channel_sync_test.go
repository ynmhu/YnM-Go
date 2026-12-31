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
)

func TestSyncChannelsJoinPartConsoleProtected(t *testing.T) {
	var lines []string
	sb := &SlaveBot{
		config: SlaveConfig{Name: "test", ConsoleChannel: "#OldConsole"},
		sendRawOverride: func(line string) error {
			lines = append(lines, line)
			return nil
		},
	}
	sb.syncChannels(MasterMessage{
		Action: "sync_channels", Channel: "#Console",
		Data: map[string]interface{}{
			"console":  "#Console",
			"channels": []interface{}{map[string]interface{}{"name": "#Add", "key": "secret-key"}},
			"joins":    []interface{}{map[string]interface{}{"name": "#Add", "key": "secret-key"}},
			"parts":    []interface{}{"#Remove", "#Console"},
		},
	})
	joined := strings.Join(lines, "\n")
	for _, want := range []string{"JOIN #Console", "PART #Remove", "JOIN #Add secret-key"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("missing %q in %q", want, joined)
		}
	}
	if strings.Contains(joined, "PART #Console") {
		t.Fatalf("console parted: %q", joined)
	}
	if sb.config.ConsoleChannel != "#Console" || len(sb.config.Channels) != 1 || sb.config.Channels[0].Name != "#Add" {
		t.Fatalf("config=%+v", sb.config)
	}
}
