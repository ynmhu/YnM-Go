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

package ynmapi

import (
	"path/filepath"
	"testing"
	"time"
)

func TestBillAPIACLIsolation(t *testing.T) {
	db, err := openBillsDBAt(filepath.Join(t.TempDir(), "szamla.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`INSERT INTO bill_acl
		(owner_account, user_account, can_view, can_pay, granted_by, updated_at)
		VALUES ('Joska', 'Eszter', 1, 1, 'Joska', ?)`, time.Now()); err != nil {
		t.Fatal(err)
	}
	owners := billAPIVisibleOwners(db, "Eszter", 1)
	if len(owners) != 2 || owners[0] != "Eszter" || owners[1] != "Joska" {
		t.Fatalf("visible owners: %v", owners)
	}
	if !billAPICan(db, "Eszter", 1, "Joska", "can_pay") {
		t.Fatal("Eszter should pay Joska bills via ACL")
	}
	if billAPICan(db, "Eszter", 1, "Joska", "can_add") {
		t.Fatal("Eszter must not add to Joska workspace without add ACL")
	}
	if billAPICan(db, "AdminUser", 3, "Joska", "can_view") {
		t.Fatal("admin must not view another workspace by default")
	}
	if !billAPICan(db, "Markus", 4, "Joska", "can_view") {
		t.Fatal("owner sees every workspace")
	}
	if billAPICan(db, "", 0, "Joska", "can_view") {
		t.Fatal("localhost automation is limited to Markus workspace")
	}
}
