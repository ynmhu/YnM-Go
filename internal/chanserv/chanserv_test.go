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

package chanserv

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDetect(t *testing.T) {
	cases := []struct {
		server, network, bot string
		want                 Kind
	}{
		{"irc.ynm.hu", "", "YnM-Beta", KindErgo},
		{"192.168.0.154", "", "YnM-Slave", KindErgo},
		{"irc.eu.libera.chat", "Libera", "libera-slave", KindAtheme},
		{"eu.undernet.org", "Undernet", "undernet-slave", KindUndernet},
		{"irc.p2p-network.net", "nCore", "ncore-slave", KindAnope},
		{"ruschat.net", "RusChat", "ruschat-slave", KindAnope},
		{"sasl.irc.atw.hu", "", "ircluxe-slave", KindAnope},
		{"irc.example.org", "", "x", KindGeneric},
	}
	for _, c := range cases {
		if got := Detect(c.server, c.network, c.bot); got != c.want {
			t.Errorf("Detect(%q,%q,%q)=%s want %s", c.server, c.network, c.bot, got, c.want)
		}
	}
}

func TestParseRegisterArgs(t *testing.T) {
	if got := ParseRegisterArgs("!register chan", "#Magyar"); got != "#Magyar" {
		t.Errorf("current: %q", got)
	}
	if got := ParseRegisterArgs("!register chan #YnM-Go", "#Magyar"); got != "#YnM-Go" {
		t.Errorf("explicit: %q", got)
	}
	if got := ParseRegisterArgs("!register #YnM-Go", ""); got != "#YnM-Go" {
		t.Errorf("short: %q", got)
	}
	if got := ParseRegisterArgs("!register chan", ""); got != "" {
		t.Errorf("private no chan: %q", got)
	}
	if got := ParseRegisterArgs("!register chan rossz", "#Magyar"); got != "" {
		t.Errorf("bad: %q", got)
	}
}

func TestRegisterText(t *testing.T) {
	if got := RegisterText(KindErgo, "#YnM-Go", ""); got != "REGISTER #YnM-Go" {
		t.Errorf("ergo: %q", got)
	}
	if got := RegisterText(KindAtheme, "#YnM-Go", ""); got != "REGISTER #YnM-Go" {
		t.Errorf("atheme: %q", got)
	}
	got := RegisterText(KindAnope, "#YnM-Go", "titok123")
	if !strings.HasPrefix(got, "REGISTER #YnM-Go titok123 ") {
		t.Errorf("anope: %q", got)
	}
	if got := RegisterText(KindUndernet, "#YnM-Go", ""); got != "" {
		t.Errorf("undernet: %q", got)
	}
}

func TestValidateCS(t *testing.T) {
	req, why := ValidateCS(KindErgo, "info", "#Magyar")
	if why != "" || req.Args != "info #Magyar" {
		t.Errorf("bare info: %+v %q", req, why)
	}
	req, why = ValidateCS(KindErgo, "set #Magyar entrymsg Szia!", "")
	if why != "" || req.Sub != "set" {
		t.Errorf("set: %+v %q", req, why)
	}
	if _, why = ValidateCS(KindErgo, "identify titok", "#Magyar"); why != "password" {
		t.Errorf("identify: %q", why)
	}
	if _, why = ValidateCS(KindAnope, "set password #Magyar uj", ""); why != "password" {
		t.Errorf("set password: %q", why)
	}
	if _, why = ValidateCS(KindErgo, "raw MODE #Magyar +o x", ""); why != "notallowed" {
		t.Errorf("raw: %q", why)
	}
	req, why = ValidateCS(KindErgo, "drop #Magyar", "")
	if why != "" || !req.Dangerous || req.Code != "" {
		t.Errorf("drop: %+v %q", req, why)
	}
	req, why = ValidateCS(KindErgo, "drop #Magyar 123456", "")
	if why != "" || req.Code != "123456" || req.Args != "drop #Magyar" {
		t.Errorf("drop code: %+v %q", req, why)
	}
	req, why = ValidateCS(KindUndernet, "adduser #Magyar Jozsi 500", "")
	if why != "" || req.Sub != "adduser" {
		t.Errorf("x adduser: %+v %q", req, why)
	}
}

func TestMaskArgs(t *testing.T) {
	got := MaskArgs("!cs set #Magyar entrymsg titkos szoveg")
	if strings.Contains(got, "titkos") || !strings.Contains(got, "#Magyar") {
		t.Errorf("mask: %q", got)
	}
}

func TestChannelPasswordStore(t *testing.T) {
	dir := t.TempDir()
	old := PasswordStorePath
	PasswordStorePath = filepath.Join(dir, "chanserv.yaml")
	defer func() { PasswordStorePath = old }()
	pw1, err := ChannelPassword("ncore", "#YnM-Go")
	if err != nil || len(pw1) < 20 {
		t.Fatalf("pw1: %q %v", pw1, err)
	}
	pw2, _ := ChannelPassword("ncore", "#ynm-go")
	if pw1 != pw2 {
		t.Errorf("not stable: %q vs %q", pw1, pw2)
	}
	info, err := os.Stat(PasswordStorePath)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("mode: %v %v", info, err)
	}
}

func TestConfirmCodeAndReply(t *testing.T) {
	now := time.Now()
	code := NewConfirmCode("k", now)
	if !CheckConfirmCode("k", code, now) {
		t.Error("code rejected")
	}
	if CheckConfirmCode("k", code, now) {
		t.Error("code reused")
	}
	ExpectReply("main", "ML", "#Magyar", now)
	who, ch := TakeReply("main", now)
	if who != "ML" || ch != "#Magyar" {
		t.Errorf("reply: %q %q", who, ch)
	}
	if who, _ := TakeReply("unknown", now); who != "" {
		t.Errorf("unknown reply: %q", who)
	}
}

func TestSummaryCollectAndCap(t *testing.T) {
	now := time.Now()
	got := make(chan string, 2)
	ExpectReply("t1", "ML", "#ynm-go-privat", now,
		func(requester, summary string) {
			if requester != "ML" {
				t.Errorf("requester %q", requester)
			}
			got <- summary
		})
	lines := []string{
		"Information for channel \x02#ynm-go-privat\x02:",
		"Founder: Markus", "Registered: Dec 31 2026",
		"***", "Mode lock: +nt", "Topic: hello",
		"Entry message: welcome", "URL: https://ynm-go.ynm.hu",
		"Email: hidden", "Guard: on", "Secure: on",
		"Extra one", "Extra two",
	}
	for _, l := range lines {
		if !CollectReply("t1", "ChanServ", l, now) {
			t.Fatalf("line not collected: %q", l)
		}
	}
	select {
	case summary := <-got:
		if len([]rune(summary)) > summaryMaxRunes {
			t.Errorf("summary too long: %d runes", len([]rune(summary)))
		}
		if got := len(strings.Split(summary, " | ")); got > summaryMaxLines+1 {
			t.Errorf("too many parts: %d in %q", got, summary)
		}
		if !strings.Contains(summary, "more lines") {
			t.Errorf("omitted count missing: %q", summary)
		}
		if strings.Contains(summary, "\x02") || strings.Contains(summary, "***") {
			t.Errorf("formatting/decoration leaked: %q", summary)
		}
		if !strings.HasPrefix(summary, "📬 ChanServ #ynm-go-privat: ") {
			t.Errorf("bad head: %q", summary)
		}
	case <-time.After(4 * time.Second):
		t.Fatal("summary never flushed")
	}
	// Exactly one summary per request.
	select {
	case extra := <-got:
		t.Errorf("second summary sent (flood): %q", extra)
	case <-time.After(300 * time.Millisecond):
	}
	if CollectReply("t1", "ChanServ", "late", now) {
		t.Error("late line collected after flush")
	}
}
