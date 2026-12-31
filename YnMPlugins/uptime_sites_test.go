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
	"errors"
	"net"
	"strings"
	"testing"
	"time"
)

func TestClassifyUptimeErrorDNSvsHTTP(t *testing.T) {
	if got := classifyUptimeError(&net.DNSError{IsNotFound: true}); got != "DNS" {
		t.Fatalf("DNS hiba osztálya = %q, várt DNS", got)
	}
	if got := classifyUptimeError(errors.New("dial tcp: no such host")); got != "DNS" {
		t.Fatalf("no such host = %q, várt DNS", got)
	}
	if got := classifyUptimeError(errors.New("connection refused")); got != "HÁLÓZAT" {
		t.Fatalf("connection refused = %q", got)
	}
}

func TestApplyUptimeResultAlertsOnlyOnTransition(t *testing.T) {
	st := &uptimeState{}
	down := uptimeResult{Target: uptimeTarget{Name: "ynm.hu", URL: "https://ynm.hu"}, Kind: "DNS", Detail: "DNS hiba: ynm.hu nem oldható fel", At: time.Now()}
	if a := applyUptimeResult(st, down); a != "" {
		t.Fatalf("első hibára még nem riasztunk: %q", a)
	}
	a := applyUptimeResult(st, down)
	if !strings.Contains(a, "🔴") || !strings.Contains(a, "DNS hiba") || !strings.Contains(a, "https://ynm.hu") {
		t.Fatalf("második hibára DNS riasztás kell: %q", a)
	}
	if a := applyUptimeResult(st, down); a != "" {
		t.Fatalf("ismételt hibára nincs spam: %q", a)
	}
	up := down
	up.Up, up.Kind, up.Detail = true, "OK", "HTTP 200"
	if a := applyUptimeResult(st, up); !strings.Contains(a, "🟢") {
		t.Fatalf("visszajövetelre riasztás kell: %q", a)
	}
	if a := applyUptimeResult(st, up); a != "" {
		t.Fatalf("stabil állapotra nincs riasztás: %q", a)
	}
}

func TestIsUptimeSitesCommand(t *testing.T) {
	for _, ok := range []string{"!uptime", "!uptime oldalak", "!oldalak", " !Uptime "} {
		if !isUptimeSitesCommand(ok, "!") {
			t.Fatalf("%q parancs kell legyen", ok)
		}
	}
	if isUptimeSitesCommand("!uptime bot", "!") {
		t.Fatal("!uptime bot a bot-uptime pluginé")
	}
}

func TestFormatUptimeLines(t *testing.T) {
	lines := formatUptimeLines([]uptimeResult{
		{Target: uptimeTarget{Name: "ynm.hu", URL: "https://ynm.hu"}, Up: true, Latency: 12 * time.Millisecond},
		{Target: uptimeTarget{Name: "git", URL: "https://git.ynm.hu"}, Kind: "HTTP", Detail: "HTTP hiba: státusz 502"},
	})
	joined := strings.Join(lines, "\n")
	if !strings.Contains(joined, "1/2 elérhető") || !strings.Contains(joined, "HTTP hiba: státusz 502") {
		t.Fatalf("váratlan formátum:\n%s", joined)
	}
	if !strings.HasPrefix(lines[0], "∿∿🤖∿∿") {
		t.Fatalf("dekoráció csak az elején: %q", lines[0])
	}
}

func TestMp3ScannerStopIdempotent(t *testing.T) {
	p := &Mp3ScannerPlugin{stopChan: make(chan struct{})}
	p.Stop()
	p.Stop() // nem pánikolhat: close of closed channel
}
