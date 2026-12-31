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
	"strings"
	"testing"

	"git.ynm.hu/markus/YnM-Go/YnMIrC"
)

// Private bare commands (Márkus, 2026-12-30): help/msg/join/cycle
// without a prefix in DM normalize to canonical form; bare account
// commands and ordinary chat stay untouched.
func TestNormalizePrivateBare(t *testing.T) {
	cases := []struct {
		in, want string
		ok       bool
	}{
		{"help", "!help", true},
		{"help kell", "!help kell", true},
		{"msg Lajos Hello", "!msg Lajos Hello", true},
		{"join #szoba", "!join #szoba", true},
		{"cycle #szoba", "!cycle #szoba", true},
		{"vicc", "!vicc", true},
		{"ido Budapest", "!ido Budapest", true},
		{"login Markus secret", "login Markus secret", false},
		{"logout", "logout", false},
		{"hello there", "hello there", false},
		{"!help", "!help", false},
		{".help", ".help", false},
		{"", "", false},
	}
	for _, tc := range cases {
		got, ok := normalizePrivateBare(tc.in)
		if got != tc.want || ok != tc.ok {
			t.Errorf("normalizePrivateBare(%q) = %q,%v want %q,%v", tc.in, got, ok, tc.want, tc.ok)
		}
	}
	if !knownMainCommand("msg") || !knownMainCommand("join") || !knownMainCommand("cycle") {
		t.Error("msg/join/cycle must be known commands for .cmd/-cmd/Nick forms")
	}
}

func TestParseMsgCommand(t *testing.T) {
	target, body, ok := parseMsgCommand("!msg Lajos Hello vilag")
	if !ok || target != "Lajos" || body != "Hello vilag" {
		t.Fatalf("parse = %q %q %v", target, body, ok)
	}
	for _, bad := range []string{"!msg", "!msg Lajos", "!msg #szoba Hello", "!msg a,b Hello", "!msg :x Hello"} {
		if _, _, ok := parseMsgCommand(bad); ok {
			t.Errorf("parseMsgCommand(%q) must be usage error", bad)
		}
	}
	_, body, ok = parseMsgCommand("!msg Lajos sor1\nPRIVMSG #x :inject")
	if !ok || strings.ContainsAny(body, "\r\n") {
		t.Errorf("body must flatten newlines, got %q", body)
	}
}

func TestHandleMsgCommandOwnerOnly(t *testing.T) {
	var sentTarget, sentBody string
	send := func(target, text string) { sentTarget, sentBody = target, text }

	owner := YnMIrC.Message{Nick: "Markus", Text: "!msg Lajos Hello", HasEffectiveLevel: true, EffectiveLevel: 4}
	if reply := handleMsgCommand(owner, send); !strings.Contains(reply, "Lajos") {
		t.Fatalf("owner reply = %q", reply)
	}
	if sentTarget != "Lajos" || sentBody != "Hello" {
		t.Fatalf("sent = %q %q", sentTarget, sentBody)
	}

	for _, lvl := range []int{0, 1, 3} {
		sentTarget, sentBody = "", ""
		msg := YnMIrC.Message{Nick: "Valaki", Text: "!msg Lajos Hello", HasEffectiveLevel: true, EffectiveLevel: lvl}
		if reply := handleMsgCommand(msg, send); !strings.Contains(reply, "⛔") {
			t.Errorf("level %d reply = %q, want denial", lvl, reply)
		}
		if sentTarget != "" {
			t.Errorf("level %d must not send", lvl)
		}
	}
	// No resolved level (e.g. Discord) is denied too.
	msg := YnMIrC.Message{Nick: "Valaki", Text: "!msg Lajos Hello"}
	if reply := handleMsgCommand(msg, send); !strings.Contains(reply, "⛔") {
		t.Errorf("no-level reply = %q, want denial", reply)
	}
	// Usage error for owner without nick/text.
	owner.Text = "!msg Lajos"
	if reply := handleMsgCommand(owner, send); !strings.Contains(reply, "!msg <nick>") {
		t.Errorf("usage reply = %q", reply)
	}
}

func TestHandleJoinChannelCommand(t *testing.T) {
	var joined string
	join := func(channel, key string) { joined = channel }
	owner := YnMIrC.Message{Nick: "Markus", Text: "!join #szoba", HasEffectiveLevel: true, EffectiveLevel: 4}
	if reply := handleJoinChannelCommand(owner, false, join, nil); joined != "#szoba" || !strings.Contains(reply, "#szoba") {
		t.Fatalf("join = %q reply %q", joined, reply)
	}
	joined = ""
	admin := YnMIrC.Message{Nick: "Admin", Text: "!join #szoba", HasEffectiveLevel: true, EffectiveLevel: 3}
	if reply := handleJoinChannelCommand(admin, false, join, nil); joined != "" || !strings.Contains(reply, "⛔") {
		t.Fatalf("admin must not join channels: %q %q", joined, reply)
	}
	if reply := handleJoinChannelCommand(owner, true, join, nil); !strings.Contains(reply, "#szoba") {
		t.Fatalf("already-in reply = %q", reply)
	}
	// WhatsApp join-request form is not intercepted here.
	if ch, _ := joinChannelArg("!join list"); ch != "" {
		t.Errorf("!join list must stay WhatsApp form, got %q", ch)
	}
	if ch, key := joinChannelArg("!join #szoba kulcs"); ch != "#szoba" || key != "kulcs" {
		t.Errorf("joinChannelArg = %q %q", ch, key)
	}
}

func TestExplicitChannelArgAndRedact(t *testing.T) {
	if got := explicitChannelArg("!stats #Magyar"); got != "#Magyar" {
		t.Errorf("explicitChannelArg = %q", got)
	}
	if got := explicitChannelArg("!vicc"); got != "" {
		t.Errorf("explicitChannelArg vicc = %q", got)
	}
	if got := explicitChannelArg("!msg Lajos Hello"); got != "" {
		t.Errorf("explicitChannelArg msg = %q", got)
	}
	for _, in := range []string{
		"!msg Lajos titok", "-msg Lajos titok", ".msg Lajos titok",
		"msg Lajos titok", "YnM-Beta msg Lajos titok", "YnM-Go: !msg Lajos titok",
		"login Markus titok",
	} {
		if got := redactSensitiveCommand(in); strings.Contains(got, "titok") {
			t.Errorf("redactSensitiveCommand(%q) = %q, body leaked", in, got)
		}
	}
	if got := redactSensitiveCommand("!vicc"); got != "!vicc" {
		t.Errorf("redact vicc = %q", got)
	}
}

// Slave-origin !msg must never be sent from the main bot.
func TestInterceptSlaveMsgRefused(t *testing.T) {
	pm := &PluginManager{}
	msg := YnMIrC.Message{
		Nick: "Markus", Text: "!msg Lajos Hello", OriginBot: "undernet-slave",
		HasEffectiveLevel: true, EffectiveLevel: 4,
	}
	reply, handled := pm.interceptOwnerCommand(msg)
	if !handled || !strings.Contains(reply, "⛔") {
		t.Fatalf("slave msg intercept = %q %v", reply, handled)
	}
}
