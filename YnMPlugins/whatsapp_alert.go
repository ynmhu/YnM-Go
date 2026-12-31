// ╔══════════════════════════════════════════════════════════
// ║                      YnM-Go IRC Bot
// ╠══════════════════════════════════════════════════════════
// ║  Szerzői jog © 2025–2026 Márkus (markus@ynm.hu)
// ║  🌐 https://ynm.hu · 🤖 https://ynm-go.ynm.hu
// ║  Az YnM-Go rendszert Márkus építette és irányítja,
// ║  AI-asszisztens segítségével. Ember áll a rendszer mögött.
// ╚══════════════════════════════════════════════════════════

package ynm

// Központi WhatsApp riasztási út (Márkus, 2026-12-31): minden
// monitor/szolgáltatás riasztás megy WhatsApp csoportba (#Magyarhoz
// kötött www.ynm.hu csoport) + owner privátba is, az IRC riasztás
// mellett. Kapcsoló: YnMConfig/alerts.yaml -> whatsapp_alerts: false
// (alapból be, fájl nélkül is be). Csoportba csak név + állapot megy,
// belső IP/host részlet nem.

import (
	"log"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"
)

var (
	waAlertMu       sync.Mutex
	waAlertHook     func(string) int
	waAlertSeen     = map[string]time.Time{}
	waAlertWindow   []time.Time
	waAlertCfgAt    time.Time
	waAlertCfgValue = true
)

var waAlertIPv4 = regexp.MustCompile(`\b\d{1,3}(\.\d{1,3}){3}(:\d+)?\b`)

// SetWhatsAppAlertHook is wired by the plugin manager once the
// WhatsApp module exists.
func SetWhatsAppAlertHook(fn func(string) int) {
	waAlertMu.Lock()
	waAlertHook = fn
	waAlertMu.Unlock()
}

// WhatsAppAlertsEnabled reads the optional config switch (cached).
func WhatsAppAlertsEnabled() bool {
	waAlertMu.Lock()
	defer waAlertMu.Unlock()
	if time.Since(waAlertCfgAt) < 30*time.Second {
		return waAlertCfgValue
	}
	waAlertCfgAt = time.Now()
	waAlertCfgValue = true
	if data, err := os.ReadFile("YnMConfig/alerts.yaml"); err == nil {
		for _, line := range strings.Split(string(data), "\n") {
			line = strings.TrimSpace(line)
			if strings.HasPrefix(line, "whatsapp_alerts:") || strings.HasPrefix(line, "whatsapp:") {
				v := strings.ToLower(strings.TrimSpace(strings.SplitN(line, ":", 2)[1]))
				waAlertCfgValue = !(v == "false" || v == "off" || v == "no" || v == "0")
			}
		}
	}
	return waAlertCfgValue
}

func sanitizeWhatsAppAlert(text string) string {
	text = strings.ReplaceAll(text, "∿∿🤖∿∿", "")
	text = waAlertIPv4.ReplaceAllString(text, "")
	text = strings.Join(strings.Fields(text), " ")
	text = strings.Trim(text, " |")
	runes := []rune(text)
	if len(runes) > 500 {
		text = string(runes[:497]) + "..."
	}
	return text
}

// SendWhatsAppAlert delivers one short alert line. Dedupe: same text
// at most once per 10 minutes; flood cap 15 per 5 minutes.
// Returns true when the alert path is active (even if deduped), so
// callers can skip the old #Magyar IRC relay that would duplicate
// the group message.
func SendWhatsAppAlert(text string) bool {
	if !WhatsAppAlertsEnabled() {
		return false
	}
	text = sanitizeWhatsAppAlert(text)
	if text == "" {
		return false
	}
	waAlertMu.Lock()
	hook := waAlertHook
	now := time.Now()
	if last, ok := waAlertSeen[text]; ok && now.Sub(last) < 10*time.Minute {
		waAlertMu.Unlock()
		return hook != nil
	}
	cutoff := now.Add(-5 * time.Minute)
	kept := waAlertWindow[:0]
	for _, t := range waAlertWindow {
		if t.After(cutoff) {
			kept = append(kept, t)
		}
	}
	waAlertWindow = kept
	if len(waAlertWindow) >= 15 {
		waAlertMu.Unlock()
		log.Printf("📡 WhatsApp riasztás flood védelem: kihagyva")
		return hook != nil
	}
	waAlertSeen[text] = now
	waAlertWindow = append(waAlertWindow, now)
	// Prune old dedupe entries.
	for k, t := range waAlertSeen {
		if now.Sub(t) > time.Hour {
			delete(waAlertSeen, k)
		}
	}
	waAlertMu.Unlock()
	if hook == nil {
		return false
	}
	n := hook(text)
	log.Printf("📡 WhatsApp riasztás elküldve (csoport+privát címzett: %d)", n)
	return true
}

// formatMonitorAlertWhatsApp turns a Kuma/uptime IRC alert into the
// short group-safe form: name + state + time only, no reason/IP.
func formatMonitorAlertWhatsApp(alert string) string {
	now := time.Now().Format("15:04")
	name := alert
	if i := strings.Index(name, "Uptime Kuma: "); i >= 0 {
		name = name[i+len("Uptime Kuma: "):]
	}
	if i := strings.Index(name, " |"); i >= 0 {
		name = name[:i]
	}
	switch {
	case strings.Contains(alert, "API nem elérhető"):
		return "🔴 Baj: Uptime Kuma API nem elérhető – " + now
	case strings.Contains(alert, "API újra elérhető"):
		return "🟢 Rendben: Uptime Kuma API újra elérhető – " + now
	case strings.HasSuffix(name, " offline"):
		return "🔴 Baj: " + strings.TrimSuffix(name, " offline") + " nem elérhető – " + now
	case strings.Contains(name, " újra elérhető"):
		name = strings.SplitN(name, " újra elérhető", 2)[0]
		return "🟢 Rendben: " + name + " újra elérhető – " + now
	default:
		return sanitizeWhatsAppAlert(alert)
	}
}

// SendMonitorAlertsWhatsApp sends monitor alerts, coalescing a mass
// outage (>3 at once, e.g. CT100 down) into one summary line listing
// every name, so the group is not flooded.
func SendMonitorAlertsWhatsApp(alerts []string) {
	if len(alerts) == 0 {
		return
	}
	if len(alerts) <= 3 {
		for _, a := range alerts {
			SendWhatsAppAlert(formatMonitorAlertWhatsApp(a))
		}
		return
	}
	var down, up []string
	for _, a := range alerts {
		line := formatMonitorAlertWhatsApp(a)
		if strings.HasPrefix(line, "🔴") {
			down = append(down, strings.TrimSuffix(strings.TrimPrefix(line, "🔴 Baj: "), " nem elérhető – "+time.Now().Format("15:04")))
		} else if strings.HasPrefix(line, "🟢") {
			up = append(up, strings.TrimSuffix(strings.TrimPrefix(line, "🟢 Rendben: "), " újra elérhető – "+time.Now().Format("15:04")))
		}
	}
	now := time.Now().Format("15:04")
	if len(down) > 0 {
		SendWhatsAppAlert("🔴 Baj: " + strings.Join(down, ", ") + " nem elérhető – " + now)
	}
	if len(up) > 0 {
		SendWhatsAppAlert("🟢 Rendben: " + strings.Join(up, ", ") + " újra elérhető – " + now)
	}
}
