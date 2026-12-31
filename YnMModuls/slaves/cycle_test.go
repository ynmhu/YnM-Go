package main

import "testing"

func TestCycleAnnounce(t *testing.T) {
	sb := &SlaveBot{config: SlaveConfig{Language: "en"}}
	if got := sb.cycleAnnounce("#YnM-Go", 10, "Csibesz"); got != "🔄 Cycling in 10 seconds, requested by Csibesz" {
		t.Errorf("en announce = %q", got)
	}
	if got := sb.cycleAnnounce("#Magyar", 30, "Csibesz"); got != "🔄 Cycle 30 másodperc múlva vissza, kérte: Csibesz" {
		t.Errorf("hu room announce = %q", got)
	}
}
