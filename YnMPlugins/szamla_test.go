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
	"path/filepath"
	"strings"
	"testing"
)

func TestParseBillAmount(t *testing.T) {
	cases := map[string]int64{
		"500": 50000, "500,25": 50025, "500.5": 50050,
		"1.234,56": 123456, "80RON": 8000, "80 lei": 8000,
	}
	for in, want := range cases {
		got, err := parseBillAmount(in, "hu")
		if err != nil || got != want {
			t.Fatalf("parseBillAmount(%q)=%d,%v want %d", in, got, err, want)
		}
	}
	for _, in := range []string{"", "0", "-1", "abc", "1,234"} {
		if _, err := parseBillAmount(in, "hu"); err == nil {
			t.Fatalf("parseBillAmount(%q) should fail", in)
		}
	}
}

func TestSzamlaStoreAndSummary(t *testing.T) {
	p := newSzamlaPlugin(nil, nil, filepath.Join(t.TempDir(), "szamla.db"))
	if p.db == nil {
		t.Fatal("db not opened")
	}
	defer p.db.Close()
	id, err := p.addBill("Markus", "viz", 50000, "2026-12-20", "teszt", "Markus")
	if err != nil || id <= 0 {
		t.Fatalf("addBill: id=%d err=%v", id, err)
	}
	if _, err := p.addBill("Markus", "villany", 12345, "2026-12-21", "", "Markus"); err != nil {
		t.Fatal(err)
	}
	if _, err := p.db.Exec(`INSERT INTO bills
		(category, amount_cents, due_date, provider, source, external_id, status, created_by, created_at)
		VALUES ('gaz', 25000, '2026-12-22', 'Engie', 'email', 'mail-1', 'proposed', 'YnM', CURRENT_TIMESTAMP)`); err != nil {
		t.Fatal(err)
	}
	bills, err := p.listBills("Markus", "2026-12", "", false, 20)
	if err != nil || len(bills) != 3 {
		t.Fatalf("listBills len=%d err=%v", len(bills), err)
	}
	if _, err := p.db.Exec("UPDATE bills SET status='paid', paid_at=CURRENT_TIMESTAMP WHERE category='villany'"); err != nil {
		t.Fatal(err)
	}
	list, err := p.szamlakList("Markus", "hu")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Nyitott számlák (2", "750,00 RON", "Fizetve (utolsó 1", "123,45 RON", "határidő: 2026-12-20", "fizetendő", "fizetve"} {
		if !strings.Contains(list, want) {
			t.Fatalf("szamlakList missing %q:\n%s", want, list)
		}
	}
	if strings.Index(list, "Víz") > strings.Index(list, "Villany") {
		t.Fatalf("open bills must come before paid:\n%s", list)
	}
	summary, err := p.monthlySummary("Markus", "2026-12", "hu")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Víz", "Villany", "500,00 RON", "javaslat"} {
		if !strings.Contains(summary, want) {
			t.Fatalf("summary missing %q:\n%s", want, summary)
		}
	}
}

func TestSzamlaACLIsolation(t *testing.T) {
	p := newSzamlaPlugin(nil, nil, filepath.Join(t.TempDir(), "szamla.db"))
	if p.db == nil {
		t.Fatal("db not opened")
	}
	defer p.db.Close()
	// Jóska (op=2) saját tára, Eszter (vip) csak view+pay jogot kap.
	if _, err := p.addBill("Joska", "viz", 50000, "2026-12-20", "", "Joska"); err != nil {
		t.Fatal(err)
	}
	if _, err := p.addBill("Eszter", "gaz", 25000, "2026-12-20", "", "Eszter"); err != nil {
		t.Fatal(err)
	}
	if got := p.handleBillACL("Joska", 2, []string{"add", "Eszter", "view,pay"}, "hu"); !strings.Contains(got, "view,pay") {
		t.Fatalf("acl add: %s", got)
	}
	perms := p.billPermissionsFor("Eszter", 1, "Joska")
	if !perms.View || !perms.Pay || perms.Edit || perms.Add || perms.Delete || perms.Manage {
		t.Fatalf("Eszter perms on Joska: %+v", perms)
	}
	// Izoláció: Eszter listája csak a sajátját, Jóskáé csak a sajátját adja.
	eszterBills, err := p.listBills("Eszter", "", "", false, 20)
	if err != nil || len(eszterBills) != 1 || eszterBills[0].Category != "gaz" {
		t.Fatalf("Eszter bills: %+v err=%v", eszterBills, err)
	}
	joskaBills, err := p.listBills("Joska", "", "", false, 20)
	if err != nil || len(joskaBills) != 1 || joskaBills[0].Category != "viz" {
		t.Fatalf("Joska bills: %+v err=%v", joskaBills, err)
	}
	// Admin (3) más tárához alapból nem fér hozzá; owner (4) igen.
	if p.billPermissionsFor("AdminUser", 3, "Joska").any() {
		t.Fatal("admin must not have default access to another workspace")
	}
	if !p.billPermissionsFor("Markus", 4, "Joska").Manage {
		t.Fatal("owner must manage every workspace")
	}
	// ACL kezelés csak tulajdonosnak: Eszter nem adhat jogot Joska tárához.
	if got := p.handleBillACL("Eszter", 1, []string{"add", "@Joska", "Eszter", "mind"}, "hu"); !strings.Contains(got, "csak a számlatár tulajdonosa") {
		t.Fatalf("acl manage denial: %s", got)
	}
	// Levétel után semmi jog nem marad.
	if got := p.handleBillACL("Joska", 2, []string{"torol", "Eszter"}, "hu"); !strings.Contains(got, "levéve") {
		t.Fatalf("acl del: %s", got)
	}
	if p.billPermissionsFor("Eszter", 1, "Joska").any() {
		t.Fatal("revoked ACL must grant nothing")
	}
}

func TestParseBillPermissions(t *testing.T) {
	perms, err := parseBillPermissions("pay", "hu")
	if err != nil || !perms.Pay || !perms.View {
		t.Fatalf("pay implies view: %+v err=%v", perms, err)
	}
	if _, err := parseBillPermissions("root", "hu"); err == nil {
		t.Fatal("unknown permission must fail")
	}
}
