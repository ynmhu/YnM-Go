package media

import "testing"

func TestScoreKellHungarianTitleYearOffByOne(t *testing.T) {
	// Fontos vagy nekem (2020-as kérés) = I Care a Lot, Radarr év 2021.
	got := scoreKellCandidate(normalizeKellTitle("Fontos vagy nekem"), 2020, 2021, "Fontos vagy nekem", "I Care a Lot", "I Care a Lot")
	if got != 118 {
		t.Fatalf("score=%d want 118", got)
	}
	if !isUniqueKellCandidate([]kellCandidate{{score: got}}) {
		t.Fatal("single exact hu title should be unique")
	}
}

func TestScoreKellHungarianTitleNoYear(t *testing.T) {
	// Kietlen föld év nélkül = The Last Border (1993).
	got := scoreKellCandidate(normalizeKellTitle("Kietlen föld"), 0, 1993, "Kietlen föld", "The Last Border", "The Last Border")
	if got != 100 {
		t.Fatalf("score=%d want 100", got)
	}
	if !isUniqueKellCandidate([]kellCandidate{{score: got}}) {
		t.Fatal("single exact hu title no year should be unique")
	}
}

func TestKellAmbiguous(t *testing.T) {
	if isUniqueKellCandidate([]kellCandidate{{score: 100}, {score: 100}}) {
		t.Fatal("tie must be ambiguous")
	}
}
