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

package YnMDb

import (
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	_ "github.com/mattn/go-sqlite3"
)

func TestTamagotchiDBCareRankingGuests(t *testing.T) {
	sqlDB, err := sql.Open("sqlite3", filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	db := &AdminDB{db: sqlDB, SQL: sqlDB}
	pet, err := db.TamagotchiGet("#Magyar")
	if err != nil {
		t.Fatal(err)
	}
	if pet.Name != "YnM & Muse" || pet.Species != "robot" {
		t.Fatalf("robot name/species: %+v", pet)
	}
	// Napi limit + rangsor: Betti névvel, vendégek összevontan.
	ok, _ := db.TamagotchiDailyInc("#magyar", "acc:betti", "feed", 1)
	if !ok {
		t.Fatal("first feed should pass")
	}
	ok, _ = db.TamagotchiDailyInc("#magyar", "acc:betti", "feed", 1)
	if ok {
		t.Fatal("daily limit should block")
	}
	_ = db.TamagotchiLogCare("#magyar", "Betti", "feed")
	_ = db.TamagotchiLogCare("#magyar", "vendégek", "feed")
	_ = db.TamagotchiLogCare("#magyar", "vendégek", "feed")
	rank, err := db.TamagotchiRanking("#magyar", []string{"feed"}, 5)
	if err != nil || len(rank) != 2 || rank[0].Who != "vendégek" || rank[0].Count != 2 {
		t.Fatalf("ranking guests aggregated first: %+v err=%v", rank, err)
	}
	// Napi infó limit max 3.
	for i := 0; i < 3; i++ {
		ok, _ = db.TamagotchiAnnounceInc("#magyar", 3)
		if !ok {
			t.Fatal("announce under cap")
		}
	}
	ok, _ = db.TamagotchiAnnounceInc("#magyar", 3)
	if ok {
		t.Fatal("announce cap 3/day")
	}
}

func TestTamaRealLifeAge(t *testing.T) {
	now := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	cases := []struct {
		days  int
		stage string
	}{{0, "egg"}, {6, "egg"}, {7, "baby"}, {100, "kid"}, {200, "adult"}, {365, "legend"}}
	for _, c := range cases {
		pet := &TamagotchiPet{BornAt: now.AddDate(0, 0, -c.days)}
		if got := TamaStageForPet(pet, now); got != c.stage {
			t.Fatalf("%dd stage %s want %s", c.days, got, c.stage)
		}
	}
	pet := &TamagotchiPet{BornAt: now.AddDate(-1, 0, 0)}
	if y := TamaAgeYears(pet, now); y < 9.9 || y > 10.1 {
		t.Fatalf("age years %f", y)
	}
}

func TestTamaLifecycleRules(t *testing.T) {
	now := time.Now()
	pet := &TamagotchiPet{Creator: "AdminA", BornAt: now}
	if TamaCanLifecycle(pet, "AdminB", false, now) {
		t.Fatal("other admin early")
	}
	if !TamaCanLifecycle(pet, "AdminA", false, now) {
		t.Fatal("creator")
	}
	if !TamaCanLifecycle(pet, "Anyone", true, now) {
		t.Fatal("owner")
	}
	pet.BornAt = now.AddDate(-1, 0, -1)
	if !TamaCanLifecycle(pet, "AdminB", false, now) {
		t.Fatal("after 1y")
	}
}
