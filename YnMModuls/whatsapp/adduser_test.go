package whatsapp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"git.ynm.hu/markus/YnM-Go/YnMIrC"
)

type fakeDispatcher struct {
	roles   map[string]string // hostmask -> role
	upserts []string
	removed []string
}

func (f *fakeDispatcher) DispatchTransportMessage(msg YnMIrC.Message) string { return "" }
func (f *fakeDispatcher) SendIRC(channel, text string)                       {}
func (f *fakeDispatcher) IRCConnected() bool                                 { return true }
func (f *fakeDispatcher) BotNick() string                                    { return "YnM-Beta" }
func (f *fakeDispatcher) UserRole(nick, hostmask, channel string) string {
	return f.roles[hostmask]
}
func (f *fakeDispatcher) UpsertWhatsAppUser(nick, hostmask, role, addedBy string) (string, error) {
	prev := f.roles[hostmask]
	f.roles[hostmask] = role
	f.upserts = append(f.upserts, nick+"="+role)
	return prev, nil
}
func (f *fakeDispatcher) RemoveWhatsAppUser(nick, hostmask string) error {
	delete(f.roles, hostmask)
	f.removed = append(f.removed, nick)
	return nil
}

func testPlugin(t *testing.T) (*Plugin, *fakeDispatcher, string) {
	t.Helper()
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "whatsapp.yaml")
	cfgYAML := "database_path: \"data/whatsapp/whatsapp.db\"\n" +
		"group_channels:\n  \"111@g.us\": \"#Magyar\"\n" +
		"contacts: {}\nidentities: {}\nnick_to_jid: {}\n"
	if err := os.WriteFile(cfgPath, []byte(cfgYAML), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadConfig(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	fd := &fakeDispatcher{roles: map[string]string{"*!*@owner.example": "owner"}}
	p := New(cfg, fd)
	p.SetConfigPath(cfgPath)
	return p, fd, cfgPath
}

func ownerMsg(text string) YnMIrC.Message {
	return YnMIrC.Message{
		Sender: "Markus!u@owner.example", Nick: "Markus",
		Hostmask: "*!*@owner.example", Channel: "#Magyar", Text: text,
	}
}

func TestAddCommandOwnerOnlyAndPersist(t *testing.T) {
	p, fd, cfgPath := testPlugin(t)

	// Non-owner is refused, nothing saved.
	msg := ownerMsg("!add vip Arni +40700000000")
	msg.Nick, msg.Hostmask = "Valaki", "*!*@other.example"
	if reply, handled := p.handleAddCommand(msg); !handled || !strings.Contains(reply, "csak az owner") {
		t.Fatalf("non-owner reply = %q handled=%v", reply, handled)
	}
	if len(fd.upserts) != 0 {
		t.Fatal("non-owner must not upsert")
	}

	// Owner adds Arni as VIP by phone; reply must not echo the number.
	reply, handled := p.handleAddCommand(ownerMsg("!add vip Arni +40700000000"))
	if !handled || !strings.Contains(reply, "Arni") || !strings.Contains(reply, "VIP") {
		t.Fatalf("add reply = %q", reply)
	}
	if strings.Contains(reply, "40700000000") {
		t.Fatal("reply must not contain the phone number")
	}
	if id, ok := p.cfg.Identities["40700000000"]; !ok || id.Nick != "Arni" {
		t.Fatalf("identity not saved in memory: %+v", p.cfg.Identities)
	}
	// Persisted to the private config, mode 0600, reloadable.
	info, err := os.Stat(cfgPath)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("config mode = %v, %v", info.Mode().Perm(), err)
	}
	reloaded, err := LoadConfig(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if phone, ok := reloaded.PhoneForNick("Arni"); !ok || phone != "40700000000" {
		t.Fatalf("reloaded phone lookup = %q, %v", phone, ok)
	}
	if _, err := os.Stat(cfgPath + ".bak"); err != nil {
		t.Fatal("config backup missing")
	}

	// Modify role via moderator/operator aliases.
	reply, _ = p.handleAddCommand(ownerMsg("!add operator Arni +40700000000"))
	if !strings.Contains(reply, "OPERATOR") {
		t.Fatalf("modify reply = %q", reply)
	}
	// Owner role cannot be granted here.
	reply, _ = p.handleAddCommand(ownerMsg("!add owner Arni +40700000000"))
	if !strings.Contains(reply, "owner jogot") {
		t.Fatalf("owner grant reply = %q", reply)
	}
	// List shows nick + role, no number.
	reply, _ = p.handleAddCommand(ownerMsg("!add list"))
	if !strings.Contains(reply, "Arni") || strings.Contains(reply, "40700000000") {
		t.Fatalf("list reply = %q", reply)
	}
	// Delete unlinks.
	reply, _ = p.handleAddCommand(ownerMsg("!add del Arni"))
	if !strings.Contains(reply, "törölve") || len(fd.removed) != 1 {
		t.Fatalf("del reply = %q removed=%v", reply, fd.removed)
	}
	if _, ok := p.cfg.Identities["40700000000"]; ok {
		t.Fatal("identity must be removed")
	}
}

func TestRelayPrefixFormat(t *testing.T) {
	p, fd, _ := testPlugin(t)
	fd.roles["*!*@40700000000.whatsapp"] = "mod"
	p.cfg.Identities["40700000000"] = Identity{
		Account: "Iza", Nick: "Iza", Hostmask: "*!*@40700000000.whatsapp",
	}
	p.cfg.Contacts["40700000000"] = "Iza"
	got := p.relayPrefix("#Csalad", "40700000000", "Iza")
	want := "[whatsapp][+40700000000][mod][Iza]"
	if got != want {
		t.Fatalf("relayPrefix = %q, want %q", got, want)
	}
	// Unknown sender: plain user, no rights.
	got = p.relayPrefix("#Csalad", "40700000009", "WhatsApp")
	if got != "[whatsapp][+40700000009][user][WhatsApp]" {
		t.Fatalf("unknown relayPrefix = %q", got)
	}
}

func TestNormalizePhoneAndRole(t *testing.T) {
	if phone, ok := normalizePhoneInput("+40 700-000-000"); !ok || phone != "40700000000" {
		t.Fatalf("phone = %q, %v", phone, ok)
	}
	if _, ok := normalizePhoneInput("123"); ok {
		t.Fatal("short phone must be rejected")
	}
	for word, want := range map[string]string{
		"vip": "vip", "moderator": "mod", "moderátor": "mod",
		"operator": "operator", "op": "operator", "admin": "admin", "user": "user",
	} {
		if role, ok := normalizeAddRole(word); !ok || role != want {
			t.Fatalf("role %q = %q, %v; want %q", word, role, ok, want)
		}
	}
}
