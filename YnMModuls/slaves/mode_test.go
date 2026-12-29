package main

import "testing"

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
