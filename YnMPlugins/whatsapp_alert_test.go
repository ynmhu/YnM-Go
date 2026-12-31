package ynm

import (
	"strings"
	"testing"
)

func TestFormatMonitorAlertWhatsApp(t *testing.T) {
	down := formatMonitorAlertWhatsApp("🔴 Uptime Kuma: ynm.hu offline | Indok: connect ECONNREFUSED 192.168.0.150:443 | https://up.ynm.hu/status/ynm")
	if !strings.HasPrefix(down, "🔴 Baj: ynm.hu nem elérhető – ") {
		t.Fatalf("down format: %q", down)
	}
	if strings.Contains(down, "192.168") || strings.Contains(down, "Indok") {
		t.Fatalf("internal detail leaked: %q", down)
	}
	up := formatMonitorAlertWhatsApp("🟢 Uptime Kuma: forum.ynm.hu újra elérhető, 12 ms | https://up.ynm.hu/status/ynm")
	if !strings.HasPrefix(up, "🟢 Rendben: forum.ynm.hu újra elérhető – ") {
		t.Fatalf("up format: %q", up)
	}
	api := formatMonitorAlertWhatsApp("🔴 Uptime Kuma API nem elérhető | Indok: timeout 10.0.0.1")
	if !strings.HasPrefix(api, "🔴 Baj: Uptime Kuma API nem elérhető") || strings.Contains(api, "10.0.0.1") {
		t.Fatalf("api format: %q", api)
	}
}

func TestSendWhatsAppAlertDedupeAndBatch(t *testing.T) {
	var got []string
	SetWhatsAppAlertHook(func(s string) int { got = append(got, s); return 2 })
	defer SetWhatsAppAlertHook(nil)
	SendWhatsAppAlert("(Teszt) dedupe próba 192.168.1.1")
	SendWhatsAppAlert("(Teszt) dedupe próba 192.168.1.1")
	if len(got) != 1 || strings.Contains(got[0], "192.168") {
		t.Fatalf("dedupe/sanitize: %v", got)
	}
	got = nil
	SendMonitorAlertsWhatsApp([]string{
		"🔴 Uptime Kuma: a.hu offline | Indok: x",
		"🔴 Uptime Kuma: b.hu offline | Indok: x",
		"🔴 Uptime Kuma: c.hu offline | Indok: x",
		"🔴 Uptime Kuma: d.hu offline | Indok: x",
	})
	if len(got) != 1 || !strings.Contains(got[0], "a.hu, b.hu, c.hu, d.hu") {
		t.Fatalf("batch summary: %v", got)
	}
}
