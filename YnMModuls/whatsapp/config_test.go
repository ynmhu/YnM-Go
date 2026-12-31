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
	"testing"
)

func writeTempConfig(t *testing.T, content string, perm os.FileMode) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "whatsapp.yaml")
	if err := os.WriteFile(path, []byte(content), perm); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, perm); err != nil {
		t.Fatal(err)
	}
	return path
}

const testConfigYAML = `
database_path: "data/whatsapp/whatsapp.db"
group_channels:
  "111111111111111111@g.us": "#Magyar"
contacts:
  "40111111111": "TesztNick"
identities:
  "40111111111":
    account: "TesztAccount"
    nick: "TesztNick"
    hostmask: "*!*@teszt.host"
admins:
  irc: ["TesztNick"]
  whatsapp: ["40111111111"]
features:
  sender_prefix: false
  relay_commands: true
`

func TestLoadConfigPrivate(t *testing.T) {
	path := writeTempConfig(t, testConfigYAML, 0o600)
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if cfg.senderPrefix() {
		t.Fatal("sender_prefix false expected")
	}
	if ch, ok := cfg.channelForGroupJID("111111111111111111@g.us"); !ok || ch != "#Magyar" {
		t.Fatalf("group mapping: %q %v", ch, ok)
	}
}

func TestLoadConfigRejectsLoosePerms(t *testing.T) {
	path := writeTempConfig(t, testConfigYAML, 0o644)
	if _, err := LoadConfig(path); err == nil {
		t.Fatal("0644 config must be refused (private data)")
	}
}

func TestLoadConfigRejectsPlaceholder(t *testing.T) {
	path := writeTempConfig(t, "group_channels:\n  \"CHANGE_ME@g.us\": \"#Magyar\"\n", 0o600)
	if _, err := LoadConfig(path); err == nil {
		t.Fatal("placeholder group JID must be refused")
	}
}

func TestIdentityFor(t *testing.T) {
	path := writeTempConfig(t, testConfigYAML, 0o600)
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	p := New(cfg, nil)
	nick, account, hostmask := p.identityFor("40111111111")
	if nick != "TesztNick" || account != "TesztAccount" || hostmask != "*!*@teszt.host" {
		t.Fatalf("mapped identity: %q %q %q", nick, account, hostmask)
	}
	nick, account, hostmask = p.identityFor("40222222222")
	if nick != "WhatsApp" || account != "" || hostmask != "WhatsApp!whatsapp@40222222222.whatsapp" {
		t.Fatalf("unmapped identity: %q %q %q", nick, account, hostmask)
	}
	if !p.isWhatsAppAdmin("40111111111") || p.isWhatsAppAdmin("40222222222") {
		t.Fatal("whatsapp admin check wrong")
	}
}

func TestCommandClassification(t *testing.T) {
	if !blockedWhatsAppCommands[commandName("!login user pass")] {
		t.Fatal("login must be blocked on WhatsApp")
	}
	if !directReplyCommands[commandName("!kesz viz")] {
		t.Fatal("bill commands must reply direct")
	}
	if !isCommandText("!viz 500") || isCommandText("szia mindenki") {
		t.Fatal("command detection wrong")
	}
}

func TestPhoneForNick(t *testing.T) {
	cfg := &Config{
		Contacts: map[string]string{"40222222222": "CsakKontakt"},
		Identities: map[string]Identity{
			"40111111111": {Account: "TesztAccount", Nick: "TesztNick", Hostmask: "*!*@teszt.host"},
		},
		NickToJID: map[string]string{"JidNick": "40333333333@s.whatsapp.net"},
	}
	cases := map[string]string{
		"TesztAccount": "40111111111",
		"tesztnick":    "40111111111",
		"CsakKontakt":  "40222222222",
		"JidNick":      "40333333333",
	}
	for nick, want := range cases {
		if got, ok := cfg.PhoneForNick(nick); !ok || got != want {
			t.Errorf("PhoneForNick(%q) = %q,%v want %q,true", nick, got, ok, want)
		}
	}
	if _, ok := cfg.PhoneForNick("Ismeretlen"); ok {
		t.Error("unknown nick must not resolve")
	}
	if _, ok := cfg.PhoneForNick(""); ok {
		t.Error("empty nick must not resolve")
	}
}

func TestLookupPhoneForNick(t *testing.T) {
	path := writeTempConfig(t, testConfigYAML, 0o600)
	if got, ok := LookupPhoneForNick(path, "TesztNick"); !ok || got != "40111111111" {
		t.Errorf("LookupPhoneForNick = %q,%v", got, ok)
	}
	if _, ok := LookupPhoneForNick(path+".missing", "TesztNick"); ok {
		t.Error("missing config must mean no mapping")
	}
}

func TestSanitizeGroupName(t *testing.T) {
	if got := sanitizeGroupName("Család\n| csoport\x03"); got != "Család / csoport" {
		t.Errorf("sanitizeGroupName = %q", got)
	}
}
