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

package botmanager

import (
	"strings"
	"testing"
	"time"
)

func TestFormatCombinedStatusMainThenSlave(t *testing.T) {
	main := mainStatusSnapshot{
		Nick: "YnM-Beta", Version: "YnM-Go v1.0.40.98", Connected: true, TLS: true,
		Server: "irc.ynm.hu", Uptime: 31 * time.Minute,
		MaxUptime: 27*24*time.Hour + 12*time.Hour, MaxConnect: 27*24*time.Hour + 12*time.Hour,
		ChannelCount: 10, TotalUsers: 33, Owner: "Markus",
	}
	slave := slaveStatusSnapshot{
		Nick: "YnM-Go", Version: "YnM-Go v1.0.40.98", Connected: true, TLS: true,
		Network: "RusChat", Server: "ruschat.net", UptimeSeconds: 600,
		Channels: []string{"#YnM-Go"}, Users: 4, RAMMB: 21.5, CPUPercent: 1.2,
		Goroutines: 42, DiskMB: 0.1,
	}
	out := formatCombinedStatus("Markus", main, slave)
	lines := strings.Split(out, "\n")
	if len(lines) < 4 {
		t.Fatalf("too few lines: %q", out)
	}
	if !strings.Contains(lines[0], "YnM-Beta (YnM-Go v1.0.40.98)") || !strings.Contains(lines[0], "Server: irc.ynm.hu") {
		t.Fatalf("main line wrong: %q", lines[0])
	}
	if !strings.Contains(lines[1], "Uptime: 31m 0s") {
		t.Fatalf("main uptime missing: %q", lines[1])
	}
	if !strings.Contains(lines[2], "Slave: YnM-Go") || !strings.Contains(lines[2], "ruschat.net") {
		t.Fatalf("slave line wrong: %q", lines[2])
	}
	if strings.Contains(out, "192.168.") {
		t.Fatalf("internal IP leaked: %q", out)
	}
}

func TestPublicStatusServerHidesInternal(t *testing.T) {
	cases := map[string]string{
		"192.168.0.154":      "irc.ynm.hu",
		"192.168.0.154:6697": "irc.ynm.hu",
		"irc.ynm.hu":         "irc.ynm.hu",
		"ruschat.net:6697":   "ruschat.net",
		"eu.undernet.org":    "eu.undernet.org",
	}
	for in, want := range cases {
		if got := publicStatusServer(in, ""); got != want {
			t.Errorf("publicStatusServer(%q) = %q, want %q", in, got, want)
		}
	}
	if got := publicStatusServer("10.0.0.5", "teszt-halozat"); got != "teszt-halozat" {
		t.Errorf("private fallback = %q", got)
	}
}

func TestIsSlaveStatusCommand(t *testing.T) {
	for _, text := range []string{"!status", "!ynmstatus", "!status full", ".status network"} {
		if !isSlaveStatusCommand(text) {
			t.Errorf("%q should be slave status", text)
		}
	}
	for _, text := range []string{"!status global", "!status admin", "!status help", "!uptime", "!ynm info"} {
		if isSlaveStatusCommand(text) {
			t.Errorf("%q should not be slave status", text)
		}
	}
}
