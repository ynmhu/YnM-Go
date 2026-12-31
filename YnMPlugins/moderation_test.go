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

import (
	"testing"
	"time"
)

func TestMaskMatch(t *testing.T) {
	cases := []struct {
		mask, hm string
		want     bool
	}{
		{"*!*@host.example", "nick!ident@host.example", true},
		{"*!*@*.example", "nick!ident@sub.example", true},
		{"nick!*@*", "nick!ident@host", true},
		{"nick!*@*", "other!ident@host", false},
		{"*!ident@*", "nick!ident@host", true},
		{"*!*@host.example", "nick!ident@other.example", false},
		{"NICK!*@*", "nick!i@h", true},
	}
	for _, c := range cases {
		if got := maskMatch(c.mask, c.hm); got != c.want {
			t.Errorf("maskMatch(%q,%q)=%v want %v", c.mask, c.hm, got, c.want)
		}
	}
}

func TestTooWideMask(t *testing.T) {
	for _, m := range []string{"*!*@*", "*!*@*.hu", "*!ident@*", "*@*"} {
		if !tooWideMask(m) {
			t.Errorf("tooWideMask(%q)=false want true", m)
		}
	}
	for _, m := range []string{"*!*@host.example", "nick!*@*", "*!ident@host.example", "*!*@*.sub.example"} {
		if tooWideMask(m) {
			t.Errorf("tooWideMask(%q)=true want false", m)
		}
	}
}

func TestParseDurationToken(t *testing.T) {
	if d, ok := parseDurationToken("30m"); !ok || d != 30*time.Minute {
		t.Errorf("30m -> %v %v", d, ok)
	}
	if d, ok := parseDurationToken("12h"); !ok || d != 12*time.Hour {
		t.Errorf("12h -> %v %v", d, ok)
	}
	if d, ok := parseDurationToken("7d"); !ok || d != 7*24*time.Hour {
		t.Errorf("7d -> %v %v", d, ok)
	}
	if d, ok := parseDurationToken("0"); !ok || d != 0 {
		t.Errorf("0 -> %v %v", d, ok)
	}
	if _, ok := parseDurationToken("spam"); ok {
		t.Error("spam should not parse as duration")
	}
}

func TestBuildMask(t *testing.T) {
	hm := "nick!ident@host.example"
	if got := buildMask(hm, "host"); got != "*!*@host.example" {
		t.Error(got)
	}
	if got := buildMask(hm, "ident"); got != "*!ident@host.example" {
		t.Error(got)
	}
	if got := buildMask(hm, "full"); got != hm {
		t.Error(got)
	}
	if got := buildMask(hm, "nick"); got != "nick!*@*" {
		t.Error(got)
	}
}

func TestParseModArgs(t *testing.T) {
	a := parseModArgs("#YnM TesztNick 12h sticky spam link", "#Magyar")
	if a.channel != "#YnM" || a.target != "TesztNick" || a.duration != 12*time.Hour || !a.sticky || a.reason != "spam link" {
		t.Errorf("unexpected parse: %+v", a)
	}
	b := parseModArgs("*!*@rossz.host 0 vegleges", "#YnM")
	if b.channel != "#YnM" || b.target != "*!*@rossz.host" || !b.hasDur || b.duration != 0 || b.reason != "vegleges" {
		t.Errorf("unexpected parse: %+v", b)
	}
	c := parseModArgs("Nick ident 30m indok szoveg", "#YnM")
	if c.maskType != "ident" || c.duration != 30*time.Minute || c.reason != "indok szoveg" {
		t.Errorf("unexpected parse: %+v", c)
	}
}

func TestAntipubAndCaps(t *testing.T) {
	if !antipubHit("gyere ide https://spam.example/x") {
		t.Error("external link should hit")
	}
	if antipubHit("nezd https://ynm-go.ynm.hu oldalt") {
		t.Error("own site must be allowed")
	}
	if antipubHit("sima szoveg link nelkul") {
		t.Error("plain text must not hit")
	}
	if pct, letters := capsPercent("EZ EGY NAGYON HANGOS UZENET"); letters < 12 || pct < 80 {
		t.Errorf("caps pct=%d letters=%d", pct, letters)
	}
	if pct, _ := capsPercent("ez egy csendes uzenet"); pct != 0 {
		t.Errorf("caps pct=%d want 0", pct)
	}
}
