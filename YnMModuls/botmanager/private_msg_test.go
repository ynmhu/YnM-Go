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
)

// Slave DM commands (Márkus, 2026-12-30): bare known commands
// normalize, !msg parses without logging the body, cycle/join
// take an explicit #channel from private.
func TestNormalizeSlavePrivateBare(t *testing.T) {
	cases := []struct {
		in, want string
		ok       bool
	}{
		{"help", "!help", true},
		{"msg Lajos Hello", "!msg Lajos Hello", true},
		{"join #szoba", "!join #szoba", true},
		{"cycle #szoba", "!cycle #szoba", true},
		{"vicc", "!vicc", true},
		{"login Markus secret", "login Markus secret", false},
		{"hello there", "hello there", false},
		{"!help", "!help", false},
	}
	for _, tc := range cases {
		got, ok := normalizeSlavePrivateBare(tc.in)
		if got != tc.want || ok != tc.ok {
			t.Errorf("normalizeSlavePrivateBare(%q) = %q,%v want %q,%v", tc.in, got, ok, tc.want, tc.ok)
		}
	}
	if !slaveKnownCommand("msg") || !slaveKnownCommand("join") || !slaveKnownCommand("cycle") {
		t.Error("msg/join/cycle must be known on slave networks")
	}
	if commandMinLevel["msg"] != 4 {
		t.Errorf("msg min level = %d, want owner 4", commandMinLevel["msg"])
	}
	if masterOnlyCommands["msg"] {
		t.Error("msg must be allowed from slave rooms (sent from slave nick)")
	}
}

func TestParseSlaveMsgCommand(t *testing.T) {
	target, body, ok := parseSlaveMsgCommand("!msg Lajos Hello vilag")
	if !ok || target != "Lajos" || body != "Hello vilag" {
		t.Fatalf("parse = %q %q %v", target, body, ok)
	}
	for _, bad := range []string{"!msg", "!msg Lajos", "!msg #szoba Hello"} {
		if _, _, ok := parseSlaveMsgCommand(bad); ok {
			t.Errorf("parseSlaveMsgCommand(%q) must be usage error", bad)
		}
	}
	_, body, ok = parseSlaveMsgCommand("!msg Lajos sor1\ninject")
	if !ok || strings.ContainsAny(body, "\r\n") {
		t.Errorf("body must flatten newlines, got %q", body)
	}
}

func TestCycleTargetChannel(t *testing.T) {
	if got := cycleTargetChannel("Markus", "!cycle #szoba"); got != "#szoba" {
		t.Errorf("private cycle target = %q", got)
	}
	if got := cycleTargetChannel("#Magyar", "!cycle"); got != "#Magyar" {
		t.Errorf("channel cycle target = %q", got)
	}
	if got := cycleTargetChannel("Markus", "!cycle"); got != "" {
		t.Errorf("private bare cycle must be usage error, got %q", got)
	}
	if got := explicitSlaveChannelArg("!join #szoba kulcs"); got != "#szoba" {
		t.Errorf("join arg = %q", got)
	}
	if got := explicitSlaveChannelArg("!join list"); got != "" {
		t.Errorf("join list arg = %q", got)
	}
}

func TestRedactLoginMsg(t *testing.T) {
	for _, in := range []string{
		"!msg Lajos titok", "-msg Lajos titok", ".msg Lajos titok",
		"msg Lajos titok", "YnM-Slave msg Lajos titok", "login Markus titok",
	} {
		if got := redactLogin(in); strings.Contains(got, "titok") {
			t.Errorf("redactLogin(%q) = %q, body leaked", in, got)
		}
	}
}

func TestCycleDelaySeconds(t *testing.T) {
	for msg, want := range map[string]int{
		"!cycle": 0, "!cycle 5": 5, "!cycle #szoba 10": 10,
		"!cycle 10 #szoba": 10, "!cycle 300": 300,
	} {
		got, ok := parseCycleDelaySeconds(msg)
		if !ok || got != want {
			t.Errorf("parseCycleDelaySeconds(%q) = %d,%v want %d,true", msg, got, ok, want)
		}
	}
	for _, msg := range []string{"!cycle 301", "!cycle -1", "!cycle abc", "!cycle 5 6"} {
		if _, ok := parseCycleDelaySeconds(msg); ok {
			t.Errorf("parseCycleDelaySeconds(%q) must be usage error", msg)
		}
	}
	if got := cycleTargetChannel("Markus", "!cycle 5 #szoba"); got != "#szoba" {
		t.Errorf("private delayed cycle target = %q", got)
	}
	if got := cycleTargetChannel("#Magyar", "!cycle 5"); got != "#Magyar" {
		t.Errorf("channel delayed cycle target = %q", got)
	}
}
