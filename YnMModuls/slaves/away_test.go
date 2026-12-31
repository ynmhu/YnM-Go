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

func TestMasterOfflineAwaySilence(t *testing.T) {
	var mu sync.Mutex
	var sent []string
	sb := NewSlaveBot(SlaveConfig{Name: "test", Nickname: "testbot"}, "/tmp/nonexistent.sock")
	sb.awayGrace = 20 * time.Millisecond
	sb.sendRawOverride = func(line string) error {
		mu.Lock()
		defer mu.Unlock()
		sent = append(sent, line)
		return nil
	}
	get := func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), sent...)
	}

	// Master online: nincs silence, nincs AWAY.
	sb.setMasterOnline(true)
	if !sb.masterIsOnline() {
		t.Fatal("master should be online")
	}
	if len(get()) != 0 {
		t.Fatalf("no AWAY expected while online, got %v", get())
	}

	// Master leesik: silence azonnal, AWAY a türelmi idő után egyszer.
	sb.setMasterOnline(false)
	if sb.masterIsOnline() {
		t.Fatal("silence must be immediate on master disconnect")
	}
	time.Sleep(80 * time.Millisecond)
	got := get()
	if len(got) != 1 || got[0] != "AWAY :"+masterOfflineAwayMessage {
		t.Fatalf("expected single AWAY, got %v", got)
	}

	// Ismételt offline jelzés nem küld új AWAY-t.
	sb.setMasterOnline(false)
	time.Sleep(80 * time.Millisecond)
	if len(get()) != 1 {
		t.Fatalf("AWAY must not repeat, got %v", get())
	}

	// Master visszatér: AWAY törlődik, silence feloldódik.
	sb.setMasterOnline(true)
	if !sb.masterIsOnline() {
		t.Fatal("master should be back online")
	}
	got = get()
	if len(got) != 2 || got[1] != "AWAY" {
		t.Fatalf("expected AWAY clear, got %v", got)
	}

	// Gyors restart a türelmi időn belül: nincs AWAY villogás.
	sb.setMasterOnline(false)
	sb.setMasterOnline(true)
	time.Sleep(80 * time.Millisecond)
	if len(get()) != 2 {
		t.Fatalf("quick master restart must not set AWAY, got %v", get())
	}
}
