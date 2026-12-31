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

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	_ "github.com/mattn/go-sqlite3"
)

func TestKellItemMatchesTmdb(t *testing.T) {
	r := kellRequestRecord{title: "Fontos vagy nekem", year: 2020, tmdbID: 601666, originalTitle: "I Care a Lot"}
	item := &JellyfinItem{Name: "I Care a Lot", ProductionYear: 2021, ProviderIds: map[string]string{"Tmdb": "601666"}}
	if !kellItemMatches(r, item) {
		t.Fatal("TMDB egyezésnek működnie kell")
	}
	other := &JellyfinItem{Name: "Más film", ProductionYear: 2020, ProviderIds: map[string]string{"Tmdb": "123"}}
	if kellItemMatches(r, other) {
		t.Fatal("eltérő TMDB nem egyezhet")
	}
}

func TestKellJellyfinMessage(t *testing.T) {
	r := kellRequestRecord{title: "Kietlen föld", pin: "67366", requestedBy: "ML", year: 1993, originalTitle: "The Last Border"}
	msg := kellJellyfinMessage(r, &JellyfinItem{ID: "abc123", Name: "Kietlen föld", ProductionYear: 1993})
	for _, want := range []string{"∿∿🤖∿∿ ✅ @ML", "fent van YnM Medián", "PIN: 67366", "https://ynm-go.ynm.hu/keresek"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("üzenetből hiányzik %q: %s", want, msg)
		}
	}
	if strings.Contains(msg, "media.ynm.hu") || strings.Contains(msg, "Jellyfinben") {
		t.Fatalf("értesítésben nem lehet Jellyfin link/szöveg: %s", msg)
	}
	if strings.Count(msg, "∿∿🤖∿∿") != 1 || !strings.HasPrefix(msg, "∿∿🤖∿∿") {
		t.Fatalf("dekoráció csak elején lehet: %s", msg)
	}
}

func TestRegisterKellRequestDedupe(t *testing.T) {
	db, err := sql.Open("sqlite3", filepath.Join(t.TempDir(), "movies.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE movies (id INTEGER PRIMARY KEY AUTOINCREMENT, title TEXT NOT NULL, pin TEXT NOT NULL UNIQUE, upload_date DATETIME, requested_by TEXT NOT NULL, year INTEGER NOT NULL, status TEXT DEFAULT 'Nem')`); err != nil {
		t.Fatal(err)
	}
	p := &MoviePlugin{db: db, usedPins: map[string]bool{}}
	pin1, err := p.registerKellRequest("#Magyar", "Betti", "Fontos vagy nekem", 2020, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	pin2, err := p.registerKellRequest("#YnM", "Betti", "Fontos vagy nekem", 2021, 601666, "I Care a Lot")
	if err != nil {
		t.Fatal(err)
	}
	if pin1 != pin2 {
		t.Fatalf("duplikált kérés új PIN-t kapott: %s vs %s", pin1, pin2)
	}
	var count, tmdb int
	var channel string
	if err := db.QueryRow(`SELECT COUNT(*), COALESCE(MAX(tmdb_id),0), COALESCE(MAX(channel),'') FROM movies`).Scan(&count, &tmdb, &channel); err != nil {
		t.Fatal(err)
	}
	if count != 1 || tmdb != 601666 || channel != "#YnM" {
		t.Fatalf("nyilvántartás hibás: count=%d tmdb=%d channel=%s", count, tmdb, channel)
	}
}
