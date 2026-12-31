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

package whatsapp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"git.ynm.hu/markus/YnM-Go/YnMIrC"
)

type fakeDispatcher struct {
	roles       map[string]string // hostmask -> role
	upserts     []string
	removed     []string
	hostUsers   map[string]HostUser // nick -> host user
	hostUpserts []string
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
func (f *fakeDispatcher) UpsertHostUser(nick, hostmask, role, addedBy string) (string, error) {
	if f.hostUsers == nil {
		f.hostUsers = map[string]HostUser{}
	}
	prev := f.hostUsers[nick].Role
	u := f.hostUsers[nick]
	u.Nick, u.Role = nick, role
	found := false
	for _, h := range u.Hostmasks {
		if h == hostmask {
			found = true
		}
	}
	if !found {
		u.Hostmasks = append(u.Hostmasks, hostmask)
	}
	f.hostUsers[nick] = u
	f.roles[hostmask] = role
	f.hostUpserts = append(f.hostUpserts, nick+"="+role+"@"+hostmask)
	return prev, nil
}
func (f *fakeDispatcher) RemoveHostUser(nick string) ([]string, error) {
	u, ok := f.hostUsers[nick]
	if !ok || len(u.Hostmasks) == 0 {
		return nil, errNoHost(nick)
	}
	removed := u.Hostmasks
	for _, h := range removed {
		delete(f.roles, h)
	}
	delete(f.hostUsers, nick)
	return removed, nil
}
func (f *fakeDispatcher) ListHostUsers() ([]HostUser, error) {
	var out []HostUser
	for _, u := range f.hostUsers {
		out = append(out, u)
	}
	return out, nil
}

type hostErr string

func (e hostErr) Error() string { return string(e) }
func errNoHost(nick string) error {
	return hostErr(nick + " nincs IRC hosthoz kötve")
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
	// WhatsApp form: phone number.
	return YnMIrC.Message{
		Sender: "Markus!u@owner.example", Nick: "Markus",
		Hostmask: "*!*@owner.example", Channel: "#Magyar", Text: text,
		Source: "whatsapp",
	}
}

func ircOwnerMsg(text string) YnMIrC.Message {
	msg := ownerMsg(text)
	msg.Source = ""
	return msg
}

func TestAddCommandOwnerOnlyAndPersist(t *testing.T) {
	p, fd, cfgPath := testPlugin(t)

	// Non-owner is refused, nothing saved.
	msg := ownerMsg("!add vip Arni +40700000000")
	msg.Nick, msg.Hostmask = "Valaki", "*!*@other.example"
	if reply, handled := p.handleAddCommand(msg); !handled || !strings.Contains(reply, "only the owner") {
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
	if !strings.Contains(reply, "owner rights") {
		t.Fatalf("owner grant reply = %q", reply)
	}
	// List shows nick + role, no number.
	reply, _ = p.handleAddCommand(ownerMsg("!add list"))
	if !strings.Contains(reply, "Arni") || strings.Contains(reply, "40700000000") {
		t.Fatalf("list reply = %q", reply)
	}
	// Delete unlinks.
	reply, _ = p.handleAddCommand(ownerMsg("!add del Arni"))
	if !strings.Contains(reply, "deleted") || len(fd.removed) != 1 {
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
	want := "[Iza]"
	if got != want {
		t.Fatalf("relayPrefix = %q, want %q", got, want)
	}
	if strings.Contains(got, "40700000000") || strings.Contains(got, "mod") || strings.Contains(got, "whatsapp") {
		t.Fatalf("relayPrefix leaks phone/role/label: %q", got)
	}
	// Unknown sender: nick only, no phone/JID/role label ever.
	got = p.relayPrefix("#Csalad", "40700000009", "WhatsApp")
	if got != "[WhatsApp]" {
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

func TestAddCommandIRCHostForm(t *testing.T) {
	p, fd, _ := testPlugin(t)

	// IRC: bare wildcard host.
	reply, handled := p.handleAddCommand(ircOwnerMsg("!add vip Arni *.ynm.hu"))
	if !handled || !strings.Contains(reply, "Arni") || !strings.Contains(reply, "VIP") ||
		!strings.Contains(reply, "*!*@*.ynm.hu") {
		t.Fatalf("irc add reply = %q handled=%v", reply, handled)
	}
	if len(fd.upserts) != 0 || len(fd.hostUpserts) != 1 {
		t.Fatalf("irc add must use host upsert only: wa=%v host=%v", fd.upserts, fd.hostUpserts)
	}
	if len(p.cfg.Identities) != 0 {
		t.Fatal("irc host add must not create WhatsApp identity")
	}
	// IRC: full hostmask, role update.
	reply, _ = p.handleAddCommand(ircOwnerMsg("!add mod Arni *!*@arni.ynm.hu"))
	if !strings.Contains(reply, "MOD") || !strings.Contains(reply, "*!*@arni.ynm.hu") {
		t.Fatalf("irc hostmask update reply = %q", reply)
	}
	// IRC: phone number is rejected with host usage.
	reply, _ = p.handleAddCommand(ircOwnerMsg("!add vip Bela +40700000000"))
	if !strings.Contains(reply, "host") || len(fd.hostUpserts) != 2 {
		t.Fatalf("irc phone must be rejected: %q upserts=%v", reply, fd.hostUpserts)
	}
	// IRC: usage shows host, not phone.
	reply, _ = p.handleAddCommand(ircOwnerMsg("!add"))
	if !strings.Contains(reply, "<host|hostmask>") || strings.Contains(reply, "phone number>") {
		t.Fatalf("irc usage = %q", reply)
	}
	// WhatsApp: host is rejected, usage shows phone.
	reply, _ = p.handleAddCommand(ownerMsg("!add vip Bela *.ynm.hu"))
	if !strings.Contains(reply, "phone number") {
		t.Fatalf("whatsapp host must be rejected: %q", reply)
	}
	reply, _ = p.handleAddCommand(ownerMsg("!add"))
	if !strings.Contains(reply, "<phone number>") {
		t.Fatalf("whatsapp usage = %q", reply)
	}
	// IRC list + del.
	reply, _ = p.handleAddCommand(ircOwnerMsg("!add list"))
	if !strings.Contains(reply, "Arni") || !strings.Contains(reply, "*.ynm.hu") {
		t.Fatalf("irc list = %q", reply)
	}
	reply, _ = p.handleAddCommand(ircOwnerMsg("!add del Arni"))
	if !strings.Contains(reply, "deleted") || len(fd.hostUsers) != 0 {
		t.Fatalf("irc del = %q hostUsers=%v", reply, fd.hostUsers)
	}
	// Non-owner IRC is refused.
	msg := ircOwnerMsg("!add vip Bela *.ynm.hu")
	msg.Nick, msg.Hostmask = "Valaki", "*!*@other.example"
	reply, _ = p.handleAddCommand(msg)
	if !strings.Contains(reply, "only the owner") || len(fd.hostUpserts) != 2 {
		t.Fatalf("non-owner irc = %q upserts=%v", reply, fd.hostUpserts)
	}
}

func TestNormalizeHostInput(t *testing.T) {
	for in, want := range map[string]string{
		"*.ynm.hu":          "*!*@*.ynm.hu",
		"markus.ynm.hu":     "*!*@markus.ynm.hu",
		"*!*@markus.ynm.hu": "*!*@markus.ynm.hu",
		"Markus!u@YnM.Hu":   "*!*@ynm.hu",
		"94.53.154.14":      "*!*@94.53.154.14",
	} {
		if got, ok := normalizeHostInput(in); !ok || got != want {
			t.Fatalf("normalizeHostInput(%q) = %q, %v; want %q", in, got, ok, want)
		}
	}
	for _, in := range []string{"+40700000000", "40700000000", "*", "*.whatsapp", "ynm", "a..hu", "-bad.hu", "bad_host!.hu", "*.*.hu", ""} {
		if got, ok := normalizeHostInput(in); ok {
			t.Fatalf("normalizeHostInput(%q) = %q, must be rejected", in, got)
		}
	}
}
