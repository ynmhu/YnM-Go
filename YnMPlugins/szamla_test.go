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
		got, err := parseBillAmount(in)
		if err != nil || got != want {
			t.Fatalf("parseBillAmount(%q)=%d,%v want %d", in, got, err, want)
		}
	}
	for _, in := range []string{"", "0", "-1", "abc", "1,234"} {
		if _, err := parseBillAmount(in); err == nil {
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
	id, err := p.addBill("viz", 50000, "2026-12-20", "teszt", "Markus")
	if err != nil || id <= 0 {
		t.Fatalf("addBill: id=%d err=%v", id, err)
	}
	if _, err := p.addBill("villany", 12345, "2026-12-21", "", "Markus"); err != nil {
		t.Fatal(err)
	}
	if _, err := p.db.Exec(`INSERT INTO bills
		(category, amount_cents, due_date, provider, source, external_id, status, created_by, created_at)
		VALUES ('gaz', 25000, '2026-12-22', 'Engie', 'email', 'mail-1', 'proposed', 'YnM', CURRENT_TIMESTAMP)`); err != nil {
		t.Fatal(err)
	}
	bills, err := p.listBills("2026-12", "", false, 20)
	if err != nil || len(bills) != 3 {
		t.Fatalf("listBills len=%d err=%v", len(bills), err)
	}
	if _, err := p.db.Exec("UPDATE bills SET status='paid', paid_at=CURRENT_TIMESTAMP WHERE category='villany'"); err != nil {
		t.Fatal(err)
	}
	list, err := p.szamlakList()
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
	summary, err := p.monthlySummary("2026-12")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Víz", "Villany", "500,00 RON", "javaslat"} {
		if !strings.Contains(summary, want) {
			t.Fatalf("summary missing %q:\n%s", want, summary)
		}
	}
}
