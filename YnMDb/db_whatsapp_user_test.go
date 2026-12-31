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

	_ "github.com/mattn/go-sqlite3"
)

func TestUpsertAndRemoveWhatsAppUser(t *testing.T) {
	sqlDB, err := sql.Open("sqlite3", filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	if _, err := sqlDB.Exec(`CREATE TABLE users (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		nick TEXT NOT NULL UNIQUE COLLATE NOCASE,
		hostmask TEXT NOT NULL,
		role TEXT NOT NULL DEFAULT 'user',
		added_by TEXT NOT NULL DEFAULT 'YnM-Go',
		lang TEXT NOT NULL DEFAULT 'en',
		mychar TEXT DEFAULT '!',
		invites INTEGER DEFAULT 0
	)`); err != nil {
		t.Fatal(err)
	}
	if _, err := sqlDB.Exec(`CREATE TABLE channel_users (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		nick TEXT NOT NULL, hostmask TEXT NOT NULL,
		channel TEXT NOT NULL, role TEXT NOT NULL DEFAULT ''
	)`); err != nil {
		t.Fatal(err)
	}
	if _, err := sqlDB.Exec(`INSERT INTO users (nick, hostmask, role) VALUES
		('Markus', '*!*@host.example', 'owner'),
		('Regi', '*!*@regi.example', 'vip')`); err != nil {
		t.Fatal(err)
	}
	db := &AdminDB{db: sqlDB, SQL: sqlDB}
	waHost := "*!*@40700000000.whatsapp"

	// New account via WhatsApp identity.
	prev, err := db.UpsertWhatsAppUser("Arni", waHost, "vip", "Markus")
	if err != nil || prev != "" {
		t.Fatalf("upsert new = %q, %v", prev, err)
	}
	if role, _ := db.GetUserRoleInChannel("Arni", waHost, "#Magyar"); role != "vip" {
		t.Fatalf("role by whatsapp hostmask = %q, want vip", role)
	}
	// Modify role.
	prev, err = db.UpsertWhatsAppUser("arni", waHost, "operator", "Markus")
	if err != nil || prev != "vip" {
		t.Fatalf("upsert modify = %q, %v", prev, err)
	}
	if role, _ := db.GetUserRoleInChannel("Arni", waHost, "#Magyar"); role != "operator" {
		t.Fatalf("modified role = %q, want operator", role)
	}
	// Existing IRC account gains the WhatsApp hostmask, keeps one row.
	prev, err = db.UpsertWhatsAppUser("Regi", "*!*@40700000001.whatsapp", "mod", "Markus")
	if err != nil || prev != "vip" {
		t.Fatalf("upsert existing = %q, %v", prev, err)
	}
	if role, _ := db.GetUserRoleInChannel("Regi", "*!*@40700000001.whatsapp", "#Magyar"); role != "mod" {
		t.Fatalf("existing account WA role = %q, want mod", role)
	}
	// Owner cannot be downgraded via WhatsApp link...
	if _, err := db.UpsertWhatsAppUser("Markus", waHost, "user", "Markus"); err == nil {
		t.Fatal("owner downgrade must be rejected")
	}
	// ...but the owner can link their own WhatsApp number
	// (panel owner edit) keeping the owner role.
	prev, err = db.UpsertWhatsAppUser("Markus", waHost, "owner", "Markus")
	if err != nil || prev != "owner" {
		t.Fatalf("owner self link = %q, %v", prev, err)
	}
	if role, _ := db.GetUserRoleInChannel("Markus", waHost, "#Magyar"); role != "owner" {
		t.Fatalf("owner WA role = %q, want owner", role)
	}
	if role, _ := db.GetUserRoleInChannel("Markus", "*!*@host.example", "#Magyar"); role != "owner" {
		t.Fatalf("owner IRC role after WA link = %q, want owner", role)
	}
	// Owner unlink keeps owner role and the IRC hostmask.
	if err := db.RemoveWhatsAppUser("Markus", waHost); err != nil {
		t.Fatal(err)
	}
	if role, _ := db.GetUserRoleInChannel("Markus", "*!*@host.example", "#Magyar"); role != "owner" {
		t.Fatalf("owner role after WA unlink = %q, want owner", role)
	}
	// Removal: sole hostmask -> plain user, no rights.
	if err := db.RemoveWhatsAppUser("Arni", waHost); err != nil {
		t.Fatal(err)
	}
	if role, _ := db.GetUserRoleInChannel("Arni", waHost, "#Magyar"); role != "user" {
		t.Fatalf("role after removal = %q, want user", role)
	}
	// Removal with other hostmasks: only the WhatsApp link goes.
	if err := db.RemoveWhatsAppUser("Regi", "*!*@40700000001.whatsapp"); err != nil {
		t.Fatal(err)
	}
	if role, _ := db.GetUserRoleInChannel("Regi", "*!*@regi.example", "#Magyar"); role != "mod" {
		t.Fatalf("IRC role after WA unlink = %q, want mod", role)
	}
	if role, _ := db.GetUserRoleInChannel("Regi", "*!*@40700000001.whatsapp", "#Magyar"); role != "" {
		t.Fatalf("WA role after unlink = %q, want empty", role)
	}
}

func TestUpsertAndRemoveHostUser(t *testing.T) {
	sqlDB, err := sql.Open("sqlite3", filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	if _, err := sqlDB.Exec(`CREATE TABLE users (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		nick TEXT NOT NULL UNIQUE COLLATE NOCASE,
		hostmask TEXT NOT NULL,
		role TEXT NOT NULL DEFAULT 'user',
		added_by TEXT NOT NULL DEFAULT 'YnM-Go',
		lang TEXT NOT NULL DEFAULT 'en',
		mychar TEXT DEFAULT '!',
		invites INTEGER DEFAULT 0
	)`); err != nil {
		t.Fatal(err)
	}
	if _, err := sqlDB.Exec(`CREATE TABLE channel_users (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		nick TEXT NOT NULL, hostmask TEXT NOT NULL,
		channel TEXT NOT NULL, role TEXT NOT NULL DEFAULT ''
	)`); err != nil {
		t.Fatal(err)
	}
	if _, err := sqlDB.Exec(`INSERT INTO users (nick, hostmask, role) VALUES
		('Markus', '*!*@markus.ynm.hu', 'owner')`); err != nil {
		t.Fatal(err)
	}
	db := &AdminDB{db: sqlDB, SQL: sqlDB}

	// New IRC host user with wildcard host: nick+host recognition.
	prev, err := db.UpsertHostUser("Arni", "*!*@*.ynm.hu", "vip", "Markus")
	if err != nil || prev != "" {
		t.Fatalf("host upsert new = %q, %v", prev, err)
	}
	if role, _ := db.GetUserRoleInChannel("Arni", "*!*@arni.ynm.hu", "#Magyar"); role != "vip" {
		t.Fatalf("wildcard role = %q, want vip", role)
	}
	// Another nick under the same wildcard domain gets nothing.
	if role, _ := db.GetUserRoleInChannel("Valaki", "*!*@valaki.ynm.hu", "#Magyar"); role != "" {
		t.Fatalf("wildcard other nick role = %q, want empty", role)
	}
	// Exact host add + role update preserves the wildcard host.
	prev, err = db.UpsertHostUser("arni", "*!*@arni.ynm.hu", "mod", "Markus")
	if err != nil || prev != "vip" {
		t.Fatalf("host upsert update = %q, %v", prev, err)
	}
	// WhatsApp link afterwards keeps IRC hosts; host del keeps WA.
	if _, err := db.UpsertWhatsAppUser("Arni", "*!*@40700000000.whatsapp", "mod", "Markus"); err != nil {
		t.Fatal(err)
	}
	users, err := db.ListHostUsers()
	if err != nil || len(users) != 2 {
		t.Fatalf("list host users = %+v, %v", users, err)
	}
	removed, err := db.RemoveHostUser("Arni")
	if err != nil || len(removed) != 2 {
		t.Fatalf("remove host = %v, %v", removed, err)
	}
	if role, _ := db.GetUserRoleInChannel("Arni", "*!*@40700000000.whatsapp", "#Magyar"); role != "mod" {
		t.Fatalf("WA role after host del = %q, want mod", role)
	}
	if role, _ := db.GetUserRoleInChannel("Arni", "*!*@arni.ynm.hu", "#Magyar"); role != "" {
		t.Fatalf("IRC role after host del = %q, want empty", role)
	}
	// Owner cannot be modified via host add/del.
	if _, err := db.UpsertHostUser("Markus", "*!*@x.ynm.hu", "user", "Markus"); err == nil {
		t.Fatal("owner host upsert must be rejected")
	}
	if _, err := db.RemoveHostUser("Markus"); err == nil {
		t.Fatal("owner host del must be rejected")
	}
	// Sole IRC host removal drops role to user.
	if _, err := db.UpsertHostUser("Bela", "*!*@bela.ynm.hu", "vip", "Markus"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.RemoveHostUser("Bela"); err != nil {
		t.Fatal(err)
	}
	if role, _ := db.GetUserRoleInChannel("Bela", "*!*@bela.ynm.hu", "#Magyar"); role != "" {
		t.Fatalf("role after sole host del = %q, want empty", role)
	}
}
