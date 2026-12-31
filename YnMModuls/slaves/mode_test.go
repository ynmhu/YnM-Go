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

package main

import (
	"sync"
	"testing"
	"time"
)

func TestModeRestoreDecision(t *testing.T) {
	if !modeRestoreDecision("+nt", "o") {
		t.Fatal("op + mentett mód = visszaállítás")
	}
	if modeRestoreDecision("+nt", "v") {
		t.Fatal("voice nem elég")
	}
	if modeRestoreDecision("", "o") {
		t.Fatal("üres mentett mód = nincs teendő")
	}
	if modeRestoreDecision("+nt", "") {
		t.Fatal("jog nélkül nincs visszaállítás")
	}
}

// Master offline alatt esedékessé vált automode scan nem vész el:
// pending marad, master visszatérésekor lefut (WHO egyszer).
func TestAutomodeRescanMasterOfflinePending(t *testing.T) {
	old := automodeRescanDelay
	automodeRescanDelay = 10 * time.Millisecond
	defer func() { automodeRescanDelay = old }()

	var mu sync.Mutex
	var sent []string
	sb := &SlaveBot{running: true}
	sb.config.Name = "test"
	sb.ownModesOverride = func(string) string { return "o" }
	sb.sendRawOverride = func(line string) error {
		mu.Lock()
		sent = append(sent, line)
		mu.Unlock()
		return nil
	}
	// Master offline (alapállapot), dupla ütemezés = dedup.
	sb.scheduleAutomodeRescan("#Magyar")
	sb.scheduleAutomodeRescan("#magyar")
	sb.rescanMu.Lock()
	timers := len(sb.rescanTimers)
	sb.rescanMu.Unlock()
	if timers != 1 {
		t.Fatalf("dedup: %d timer, want 1", timers)
	}
	time.Sleep(80 * time.Millisecond)
	sb.rescanMu.Lock()
	pending := len(sb.rescanPending)
	sb.rescanMu.Unlock()
	if pending != 1 {
		t.Fatalf("master offline: pending=%d, want 1", pending)
	}
	mu.Lock()
	if len(sent) != 0 {
		t.Fatalf("master offline alatt WHO ment: %v", sent)
	}
	mu.Unlock()
	// Master visszatér: pending scan újraütemeződik és lefut.
	sb.setMasterOnline(true)
	time.Sleep(80 * time.Millisecond)
	mu.Lock()
	defer mu.Unlock()
	if len(sent) != 1 || sent[0] != "WHO #Magyar" {
		t.Fatalf("master visszatérés után sent=%v, want [WHO #Magyar]", sent)
	}
	sb.rescanMu.Lock()
	defer sb.rescanMu.Unlock()
	if len(sb.rescanPending) != 0 {
		t.Fatalf("pending nem ürült: %v", sb.rescanPending)
	}
}

// Op elvesztésekor a scan elmarad, pending sem marad.
func TestAutomodeRescanOpLossSkips(t *testing.T) {
	old := automodeRescanDelay
	automodeRescanDelay = 10 * time.Millisecond
	defer func() { automodeRescanDelay = old }()

	var mu sync.Mutex
	var sent []string
	sb := &SlaveBot{running: true}
	sb.config.Name = "test"
	sb.masterOnline.Store(true)
	sb.ownModesOverride = func(string) string { return "v" }
	sb.sendRawOverride = func(line string) error {
		mu.Lock()
		sent = append(sent, line)
		mu.Unlock()
		return nil
	}
	sb.scheduleAutomodeRescan("#magyar")
	time.Sleep(80 * time.Millisecond)
	mu.Lock()
	defer mu.Unlock()
	if len(sent) != 0 {
		t.Fatalf("op nélkül WHO ment: %v", sent)
	}
	sb.rescanMu.Lock()
	defer sb.rescanMu.Unlock()
	if len(sb.rescanPending) != 0 {
		t.Fatalf("op nélkül pending maradt: %v", sb.rescanPending)
	}
}
