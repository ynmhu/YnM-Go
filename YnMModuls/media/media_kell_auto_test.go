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

func TestKellTeresaHungarianAlias(t *testing.T) {
	title := "Avilai Szent Teréz megkísértése"
	terms := kellAliasTerms(title, 2023)
	found := false
	for _, term := range terms {
		if term == "teresa 2023" {
			found = true
		}
	}
	if !found {
		t.Fatalf("alias terms=%v, want teresa 2023", terms)
	}
	saint := radarrMovie{Title: "Teresa", OriginalTitle: "Teresa", Year: 2023, TmdbID: 710157,
		Overview: "Teresa, a Carmelite nun, reformer, and mystic of the Roman Catholic Church, has been ostracized for her beliefs. She will meet with the Inquisitor."}
	romance := radarrMovie{Title: "Teresa", OriginalTitle: "Teresa", Year: 2023, TmdbID: 1444514,
		Overview: "When Teresa starts seeing a guy she thinks is different from every other guy she has dated, she believes she can finally put a stop to cycle in her life in which she is dependent on male approval."}
	candidates := []kellCandidate{
		{movie: saint, score: scoreKellCandidateFull(title, 2023, saint)},
		{movie: romance, score: scoreKellCandidateFull(title, 2023, romance)},
	}
	if candidates[0].score <= candidates[1].score {
		t.Fatalf("saint score=%d romance=%d", candidates[0].score, candidates[1].score)
	}
	if !isUniqueKellCandidate(candidates) {
		t.Fatalf("Teresa alias should be unique: %+v", candidates)
	}
}

func TestKellRequesterNameWhatsApp(t *testing.T) {
	if got := kellRequesterName("Markus", "Markus", "*!*@40000000000.whatsapp"); got != "Markus" {
		t.Fatalf("requester=%q want Markus", got)
	}
	if got := kellRequesterName("", "Betti", "*!*@36000000000.whatsapp"); got != "Betti" {
		t.Fatalf("requester=%q want Betti", got)
	}
}
