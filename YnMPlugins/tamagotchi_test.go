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
	"strings"
	"testing"
	"time"

	"git.ynm.hu/markus/YnM-Go/YnMDb"
	"git.ynm.hu/markus/YnM-Go/YnMIrC"
)

func TestTamaDecayNightChargeAndNoDeath(t *testing.T) {
	pet := &YnMDb.TamagotchiPet{BornAt: time.Now(), Satiety: 5, Thirst: 5, Energy: 20, Happiness: 50,
		Health: 15, Clean: 5, UpdatedAt: time.Date(2026, 12, 31, 23, 0, 0, 0, time.Local)}
	YnMDb.TamaDecay(pet, pet.UpdatedAt.Add(6*time.Hour))
	if pet.Energy <= 20 {
		t.Fatalf("night should charge energy, got %.1f", pet.Energy)
	}
	if pet.Health < 10 {
		t.Fatalf("health floor 10 (never dies), got %.1f", pet.Health)
	}
}

func TestTamaWhoGuestAggregated(t *testing.T) {
	who, _ := tamaWho(YnMIrC.Message{Nick: "Betti", Account: "Betti"})
	if who != "Betti" {
		t.Fatalf("registered nick by name, got %q", who)
	}
	who, key := tamaWho(YnMIrC.Message{Nick: "vendeg123", Hostmask: "vendeg!u@host.example"})
	if who != "vendégek" {
		t.Fatalf("guest aggregated, got %q", who)
	}
	if key == "" || key == "vendeg123" {
		t.Fatalf("guest key must be hash, got %q", key)
	}
}

func TestTamaStageLevel(t *testing.T) {
	if YnMDb.TamaStage(0) != "egg" || YnMDb.TamaStage(50) != "baby" ||
		YnMDb.TamaStage(200) != "kid" || YnMDb.TamaStage(500) != "adult" ||
		YnMDb.TamaStage(900) != "legend" {
		t.Fatal("stage thresholds wrong")
	}
	if YnMDb.TamaLevel(0) != 1 || YnMDb.TamaLevel(50) != 2 {
		t.Fatal("level wrong")
	}
}

func TestTamaMagyarRoomHungarianOnlyStatusLine(t *testing.T) {
	if got := tamaPick("#Magyar", "ML", "magyar", "romana", "english", "russian"); got != "magyar" {
		t.Fatalf("#Magyar must be Hungarian, got %q", got)
	}
	pet := &YnMDb.TamagotchiPet{Channel:"#Magyar",BornAt:time.Now(),Satiety: 64, Thirst: 63, Energy: 76, Happiness: 67, Health: 91, Clean: 83}
	line := tamaStatusLine(tamaStageNick("#Magyar", "ML"), pet, time.Now())
	for _, want := range []string{"YnM & Muse", "tojás", "1. szint", "jóllakottság", "szomjúság", "tisztaság", "tama éves","kikelés","https://ynm-go.ynm.hu/tamagotchi/?room=%23Magyar"} {
		if !strings.Contains(line, want) {
			t.Fatalf("status line missing %q: %s", want, line)
		}
	}
	if strings.Contains(line, "RAM") || strings.Contains(line, "\n") {
		t.Fatalf("room status must be one line without system data: %s", line)
	}
}
