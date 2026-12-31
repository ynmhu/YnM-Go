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

package privatwatch

import (
	"strings"
	"testing"
	"time"
)

func TestKeywordAccentCaseInsensitive(t *testing.T) {
	cfg := DefaultConfig()
	if MatchKeyword(cfg, "Kié ez az YNM-GO?") == "" {
		t.Fatal("ynm-go nem talált")
	}
	if MatchKeyword(cfg, "nem tudjátok ki az a MÁRKUS?") == "" {
		t.Fatal("markus ékezettel nem talált")
	}
	if MatchKeyword(cfg, "szia mindenki") != "" {
		t.Fatal("hamis találat")
	}
}

func TestFormatKeywordMarkusForm(t *testing.T) {
	got := Format(DefaultConfig(), Event{
		Kind: "keyword", Network: "Undernet", BotNick: "Botnik",
		Channel: "#ASAD", Nick: "Jozsi", Text: "nem tudjátok ki az a markus?",
	})
	want := "Markus: Ezt írták [Undernet][Botnik][#ASAD] : Jozsi : nem tudjátok ki az a markus?"
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestSensitiveMasked(t *testing.T) {
	for _, txt := range []string{"login Markus titok", "!chgpass regi uj", ".owner Markus titok", "!meghivo a@b.hu", "YnM-Beta: !apitoken 123"} {
		if SensitiveCommandName(txt) == "" {
			t.Fatalf("nem érzékeny: %q", txt)
		}
	}
	if SensitiveCommandName("szia, kié ez a ynm bot") != "" {
		t.Fatal("sima szöveg érzékenynek jelölve")
	}
	if strings.Contains(CleanText("jelszó: titok123 ok"), "titok123") {
		t.Fatal("inline jelszó kiszivárgott")
	}
}

func TestParseCTCP(t *testing.T) {
	cmd, _, ok := ParseCTCP("\001VERSION\001")
	if !ok || cmd != "VERSION" {
		t.Fatalf("VERSION parse hiba: %q %v", cmd, ok)
	}
	if _, _, ok := ParseCTCP("sima"); ok {
		t.Fatal("sima szöveg CTCP-nek jelölve")
	}
}

func TestAllowDedupFlood(t *testing.T) {
	now := time.Now()
	if !Allow("k1", "Jozsi", now) {
		t.Fatal("első elutasítva")
	}
	if Allow("k1", "Jozsi", now.Add(time.Second)) {
		t.Fatal("duplikáció átment")
	}
	for i := 0; i < 4; i++ {
		Allow(string(rune('a'+i))+"x", "Jozsi", now)
	}
	if Allow("k9", "Jozsi", now) {
		t.Fatal("sender flood átment")
	}
}

func TestOwnBotAndOwner(t *testing.T) {
	if !IsOwnBotNick("YnM-Beta") || !IsOwnBotNick("ChanServ") || IsOwnBotNick("Jozsi") {
		t.Fatal("bot nick felismerés hiba")
	}
	if !IsOwnerNick("ML") || !IsOwnerNick("Csibesz") || IsOwnerNick("Jozsi") {
		t.Fatal("owner nick felismerés hiba")
	}
}

func TestWildcard(t *testing.T) {
	cfg := Config{Keywords: []string{"ynm*", "*lasfierbinti*", "ynm*bot"}}
	for _, txt := range []string{"Kié ez az ynm-go?", "ynmgo", "nézd ynm.go", "ynmgorila lol", "a LASFIERBINTI város", "xlasfierbintix", "ynmxxbot"} {
		if MatchKeyword(cfg, txt) == "" {
			t.Fatalf("wildcard nem talált: %q", txt)
		}
	}
	for _, txt := range []string{"xynm", "szia mindenki", "lasfier"} {
		if MatchKeyword(cfg, txt) != "" {
			t.Fatalf("wildcard hamis találat: %q", txt)
		}
	}
	// kis/nagy + ékezet wildcard nélkül is
	cfg2 := Config{Keywords: []string{"YnM"}}
	if MatchKeyword(cfg2, "ez YNM") == "" || MatchKeyword(cfg2, "ez ynm") == "" {
		t.Fatal("kis/nagybetű egyezés hiba")
	}
}

func TestFormatWebLogin(t *testing.T) {
	cfg := DefaultConfig()
	now := time.Date(2026, 12, 31, 16, 35, 0, 0, time.Local)
	ok := FormatWebLogin(cfg, WebLoginEvent{Username: "Markus", Role: "owner", Method: "panel", Success: true, IP: "127.0.0.1"}, now)
	if ok != "Markus: 🔐 Weboldal belépés [panel]: Markus (owner) – 16:35" {
		t.Fatalf("ok line: %q", ok)
	}
	fail := FormatWebLogin(cfg, WebLoginEvent{Username: "Valaki", Method: "oauth", Success: false, IP: "203.0.113.77"}, now)
	if fail != "Markus: ⚠️ Sikertelen weboldal belépés [YnM Auth]: Valaki – 16:35 · IP 203.0.113.*" {
		t.Fatalf("fail line: %q", fail)
	}
	if strings.Contains(fail, "113.77") {
		t.Fatalf("full IP leaked: %q", fail)
	}
}

func TestMaskIP(t *testing.T) {
	cases := map[string]string{
		"127.0.0.1": "", "192.168.0.155": "", "10.0.0.5": "",
		"": "", "nem-ip": "", "203.0.113.9:1234": "203.0.113.*",
		"203.0.113.9, 10.0.0.1": "203.0.113.*",
	}
	for in, want := range cases {
		if got := MaskIP(in); got != want {
			t.Fatalf("MaskIP(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestWebLoginDedupe(t *testing.T) {
	now := time.Now()
	ev := WebLoginEvent{Username: "DedupeTeszt", Method: "panel", Success: true}
	if !webLoginDedupe(ev, now) {
		t.Fatal("first should pass")
	}
	if webLoginDedupe(ev, now.Add(time.Minute)) {
		t.Fatal("repeat within 5m should be deduped")
	}
	fail := ev
	fail.Success = false
	if !webLoginDedupe(fail, now.Add(time.Minute)) {
		t.Fatal("failure is a separate event")
	}
	if !webLoginDedupe(ev, now.Add(6*time.Minute)) {
		t.Fatal("after 5m should pass again")
	}
}
