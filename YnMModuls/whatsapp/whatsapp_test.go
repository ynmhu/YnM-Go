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
	"net"
	"strings"
	"testing"
	"time"
)

func TestExtractFirstURL(t *testing.T) {
	cases := []struct{ in, want string }{
		{"nézd https://ynm.hu oldalt", "https://ynm.hu"},
		{"link: https://example.com/a?b=1.", "https://example.com/a?b=1"},
		{"(https://example.com/x)", "https://example.com/x"},
		{"www.example.com/valami,", "https://www.example.com/valami"},
		{"nincs link itt", ""},
		{"https://example.com/a_(b) vége", "https://example.com/a_(b)"},
	}
	for _, c := range cases {
		if got := extractFirstURL(c.in); got != c.want {
			t.Errorf("extractFirstURL(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestParseClearCommand(t *testing.T) {
	cases := []struct {
		in    string
		isCmd bool
		valid bool
		limit int
		nick  string
	}{
		{"!clear", true, true, 0, ""},
		{"!clear 10", true, true, 10, ""},
		{"!clear @Markus", true, true, 0, "Markus"},
		{"!clear all", true, true, 0, ""},
		{"!del", true, true, 0, ""},
		{"!del 3", true, true, 3, ""},
		{"!CLEAR 5", true, true, 5, ""},
		{"!clear abc", true, false, 0, ""},
		{"!clear -1", true, false, 0, ""},
		{"!clear 1 2", true, false, 0, ""},
		{"!delete", false, false, 0, ""},
		{"hello !clear", false, false, 0, ""},
		{"", false, false, 0, ""},
	}
	for _, c := range cases {
		got := parseClearCommand(c.in)
		if got.isCommand != c.isCmd || got.valid != c.valid || got.limit != c.limit || got.nick != c.nick {
			t.Errorf("parseClearCommand(%q) = %+v, want isCmd=%v valid=%v limit=%d nick=%q",
				c.in, got, c.isCmd, c.valid, c.limit, c.nick)
		}
	}
}

func TestParseOpenGraph(t *testing.T) {
	page := `<html><head>
	<title>Fallback cím</title>
	<meta name="description" content="Meta leírás">
	<meta property="og:title" content="OG &amp; Cím">
	<meta content="OG leírás" property="og:description">
	<meta property='og:image' content='/kep.png'>
	</head><body>szöveg</body></html>`
	m := parseOpenGraph(page)
	if m.title != "OG & Cím" {
		t.Errorf("title = %q", m.title)
	}
	if m.description != "OG leírás" {
		t.Errorf("description = %q", m.description)
	}
	if m.image != "/kep.png" {
		t.Errorf("image = %q", m.image)
	}

	plain := parseOpenGraph(`<html><head><title> Csak   cím </title></head></html>`)
	if plain.title != "Csak cím" {
		t.Errorf("fallback title = %q", plain.title)
	}
}

func TestStripIRCCodes(t *testing.T) {
	in := "\x02bold\x02 \x0304,01piros\x03 sima\x0f \x1ditalic\x1d"
	want := "bold piros sima italic"
	if got := stripIRCCodes(in); got != want {
		t.Errorf("stripIRCCodes = %q, want %q", got, want)
	}
}

func TestConvertWAFormatting(t *testing.T) {
	if got := convertWAFormatting("ez *bold* és _italic_ meg ~strike~"); got != "ez \x02bold\x02 és \x1ditalic\x1d meg \x1estrike\x1e" {
		t.Errorf("convertWAFormatting = %q", got)
	}
	// Underscores inside a word/URL stay untouched.
	if got := convertWAFormatting("https://example.com/a_b_c"); strings.Contains(got, "\x1d") {
		t.Errorf("URL mangled: %q", got)
	}
}

func TestSplitIRCMessage(t *testing.T) {
	long := strings.Repeat("szó ", 200)
	parts := splitIRCMessage("első sor\n"+long+"\nharmadik", 100)
	if len(parts) < 3 {
		t.Fatalf("expected several parts, got %d", len(parts))
	}
	for _, p := range parts {
		if len(p) > 100 {
			t.Errorf("part too long (%d bytes): %q", len(p), p)
		}
	}
	if parts[0] != "első sor" {
		t.Errorf("first part = %q", parts[0])
	}
	// A single very long word is hard-split, not dropped.
	parts = splitIRCMessage(strings.Repeat("a", 250), 100)
	if len(parts) != 3 {
		t.Errorf("long word parts = %d, want 3", len(parts))
	}
}

func TestIsBlockedIP(t *testing.T) {
	blocked := []string{"127.0.0.1", "192.168.0.150", "10.0.0.1", "172.16.0.1",
		"100.70.221.89", "169.254.1.1", "::1", "fe80::1", "fd00::1", "0.0.0.0"}
	for _, s := range blocked {
		if !isBlockedIP(net.ParseIP(s)) {
			t.Errorf("%s should be blocked", s)
		}
	}
	allowed := []string{"1.1.1.1", "8.8.8.8", "93.184.216.34", "2606:4700:4700::1111"}
	for _, s := range allowed {
		if isBlockedIP(net.ParseIP(s)) {
			t.Errorf("%s should be allowed", s)
		}
	}
	if _, err := parsePublicURL("http://192.168.0.150/admin"); err == nil {
		t.Error("private URL should be rejected")
	}
	if _, err := parsePublicURL("file:///etc/passwd"); err == nil {
		t.Error("file:// URL should be rejected")
	}
	if _, err := parsePublicURL("https://ynm.hu"); err != nil {
		t.Errorf("public URL rejected: %v", err)
	}
}

func TestTruncateRunes(t *testing.T) {
	if got := truncateRunes("árvíztűrő", 5); got != "ár..." {
		t.Errorf("truncateRunes = %q", got)
	}
	if got := truncateRunes("rövid", 10); got != "rövid" {
		t.Errorf("truncateRunes = %q", got)
	}
}

func TestIsYnmInfoText(t *testing.T) {
	for _, text := range []string{"!ynm info", "!ynm info Iza", ".ynm INFO x"} {
		if !isYnmInfoText(text) {
			t.Errorf("isYnmInfoText(%q) = false", text)
		}
	}
	for _, text := range []string{"!ynm", "!ynm channels", "!info", "ynm info"} {
		if isYnmInfoText(text) {
			t.Errorf("isYnmInfoText(%q) = true", text)
		}
	}
}

func TestPrivateReplyWarning(t *testing.T) {
	got := privateReplyWarning("40700000000")
	for _, want := range []string{"🔴", "⚠️", "@40700000000", "*Privát üzenetben válaszoltam, mert titkos információkat tartalmaz.*"} {
		if !strings.Contains(got, want) {
			t.Errorf("privateReplyWarning = %q, missing %q", got, want)
		}
	}
}

func TestShouldWarnPrivateReplyCooldown(t *testing.T) {
	p := &Plugin{}
	now := time.Now()
	if !p.shouldWarnPrivateReply("#magyar", "40700000000", now) {
		t.Fatal("first warning should go out")
	}
	if p.shouldWarnPrivateReply("#magyar", "40700000000", now.Add(time.Second)) {
		t.Fatal("repeat within cooldown should be suppressed")
	}
	if !p.shouldWarnPrivateReply("#magyar", "40711111111", now.Add(time.Second)) {
		t.Fatal("another person should still get a warning")
	}
	if !p.shouldWarnPrivateReply("#csalad", "40700000000", now.Add(time.Second)) {
		t.Fatal("another channel should still get a warning")
	}
	if !p.shouldWarnPrivateReply("#magyar", "40700000000", now.Add(privateWarnCooldown+time.Second)) {
		t.Fatal("warning should go out again after cooldown")
	}
	if p.shouldWarnPrivateReply("", "40700000000", now) || p.shouldWarnPrivateReply("#magyar", "", now) {
		t.Fatal("empty channel/phone must not warn")
	}
}

func TestParseMentionsRawPhone(t *testing.T) {
	p := &Plugin{cfg: &Config{Contacts: map[string]string{"40722222222": "Betti"}}}
	got := p.parseMentions("🔴⚠️ @40700000000 *Privát üzenetben válaszoltam* @Betti")
	want := []string{"40700000000@s.whatsapp.net", "40722222222@s.whatsapp.net"}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Errorf("parseMentions = %v, want %v", got, want)
	}
	if isPhoneNumber("Betti") || isPhoneNumber("123") || !isPhoneNumber("40700000000") {
		t.Error("isPhoneNumber wrong")
	}
}
