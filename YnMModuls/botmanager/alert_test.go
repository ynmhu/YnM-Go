// ╔══════════════════════════════════════════════════════════
// ║                      YnM-Go IRC Bot
// ╠══════════════════════════════════════════════════════════
// ║  Szerzői jog © 2025–2026 Márkus (markus@ynm.hu)
// ║  🌐 https://ynm.hu · 🤖 https://ynm-go.ynm.hu
// ║  Az YnM-Go rendszert Márkus építette és irányítja,
// ║  AI-asszisztens segítségével. Ember áll a rendszer mögött.
// ╚══════════════════════════════════════════════════════════

package botmanager

import (
	"testing"
	"time"
)

// Slave alerts go to #YnM-Debug only, never WhatsApp (Márkus,
// 2026-12-31).
func TestSlaveDebugAlertChannel(t *testing.T) {
	bm := &BotManagerPlugin{}
	if got := bm.slaveDebugChannel(); got != "#YnM-Debug" {
		t.Fatalf("default channel = %q, want #YnM-Debug", got)
	}
	bm.config = &SlavesConfig{DebugChannel: " #Custom-Debug "}
	if got := bm.slaveDebugChannel(); got != "#Custom-Debug" {
		t.Fatalf("custom channel = %q", got)
	}
	now := time.Date(2026, 12, 31, 21, 11, 0, 0, time.Local)
	if got := formatSlaveDebugAlert("🔴 Baj: X slave bot leállt, újraindítom", now); got != "🔴 Baj: X slave bot leállt, újraindítom – 21:11" {
		t.Fatalf("format = %q", got)
	}
	off := false
	bm.config.DebugErrors = &off
	bm.sendSlaveDebugAlert("(Teszt) nem megy ki")
	var nilBM *BotManagerPlugin
	nilBM.sendSlaveDebugAlert("(Teszt) nil")
}
