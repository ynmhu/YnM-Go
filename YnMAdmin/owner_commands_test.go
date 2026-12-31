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

package owner

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"git.ynm.hu/markus/YnM-Go/YnMConfig"
	"git.ynm.hu/markus/YnM-Go/YnMDb"
)

const testWhatsAppYAML = `
group_channels:
  "111111111111111111@g.us": "#Csalad"
contacts:
  "40111111111": "Iza"
identities:
  "40111111111":
    account: "Iza"
    nick: "Iza"
    hostmask: "*!*@izabella.ynm.hu"
`

func testInfoPlugin(t *testing.T) *YnmAdminPlugin {
	t.Helper()
	path := filepath.Join(t.TempDir(), "whatsapp.yaml")
	if err := os.WriteFile(path, []byte(testWhatsAppYAML), 0o600); err != nil {
		t.Fatal(err)
	}
	return &YnmAdminPlugin{Cfg: &YnMConfig.Config{
		ConsoleChannel:     "#YnM",
		WhatsAppConfigPath: path,
	}}
}

func testUserInfo() *YnMDb.UserInfo {
	return &YnMDb.UserInfo{
		Nick:      "Iza",
		Hostmask:  "*!*@izabella.ynm.hu",
		Role:      "mod",
		AddedBy:   "Markus",
		Lang:      "En",
		CreatedAt: time.Date(2026, 1, 20, 14, 51, 5, 0, time.UTC),
	}
}

var testChannels = map[string]string{"#ynm": "vip", "#csalad": "mod", "#magyar": "mod"}

func TestFormatInfoDisplayWhatsAppSource(t *testing.T) {
	old := mappedGroupName
	mappedGroupName = func(channel string) (string, bool) {
		switch strings.ToLower(channel) {
		case "#csalad":
			return "Család csoport", true
		case "#magyar":
			return "Magyar csoport", true
		}
		return "", false
	}
	defer func() { mappedGroupName = old }()

	p := testInfoPlugin(t)
	// Owner on WhatsApp: no IRC host/console/room names, but the
	// mapped phone is shown in the private info reply.
	out := p.formatInfoDisplay("whatsapp", "owner", testUserInfo(), "Not Set", testChannels)
	for _, banned := range []string{"Host:", "izabella.ynm.hu", "#Csalad", "#csalad", "#magyar", "Console Channel"} {
		if strings.Contains(out, banned) {
			t.Errorf("whatsapp owner info must not contain %q: %s", banned, out)
		}
	}
	for _, want := range []string{"Nick: Iza", "Groups:", "Család csoport: mod", "Magyar csoport: mod", "WhatsApp: +40111111111"} {
		if !strings.Contains(out, want) {
			t.Errorf("whatsapp owner info must contain %q: %s", want, out)
		}
	}

	// Non-owner roles on WhatsApp never see the phone.
	for _, role := range []string{"admin", "mod", "vip", "user", ""} {
		out := p.formatInfoDisplay("whatsapp", role, testUserInfo(), "Not Set", testChannels)
		if strings.Contains(out, "40111111111") || strings.Contains(out, "WhatsApp:") {
			t.Errorf("whatsapp %s info must hide phone: %s", role, out)
		}
	}
}

func TestFormatInfoDisplayWhatsAppGroupNameFallback(t *testing.T) {
	old := mappedGroupName
	mappedGroupName = func(channel string) (string, bool) { return "", true }
	defer func() { mappedGroupName = old }()

	p := testInfoPlugin(t)
	out := p.formatInfoDisplay("whatsapp", "mod", testUserInfo(), "Not Set", testChannels)
	if strings.Contains(out, "#csalad") || !strings.Contains(out, "WhatsApp csoport: mod") {
		t.Errorf("mapped channel must use generic label on lookup failure: %s", out)
	}
}

func TestFormatInfoDisplayIRCSource(t *testing.T) {
	p := testInfoPlugin(t)

	owner := p.formatInfoDisplay("irc", "owner", testUserInfo(), "Not Set", testChannels)
	for _, want := range []string{"Host: *!*@izabella.ynm.hu", "Channels:", "#csalad: mod", "Console Channel: #YnM", "WhatsApp: +40111111111"} {
		if !strings.Contains(owner, want) {
			t.Errorf("irc owner info must contain %q: %s", want, owner)
		}
	}

	for _, role := range []string{"admin", "mod", "vip", "user", ""} {
		out := p.formatInfoDisplay("irc", role, testUserInfo(), "Not Set", testChannels)
		if strings.Contains(out, "40111111111") || strings.Contains(out, "WhatsApp:") {
			t.Errorf("irc %s info must hide phone: %s", role, out)
		}
		if !strings.Contains(out, "Host:") {
			t.Errorf("irc %s info must show host: %s", role, out)
		}
	}

	// Owner over IRC, but no mapping for this nick: no phone field.
	info := testUserInfo()
	info.Nick = "NincsSzam"
	out := p.formatInfoDisplay("", "owner", info, "Not Set", testChannels)
	if strings.Contains(out, "WhatsApp:") {
		t.Errorf("unmapped nick must have no phone field: %s", out)
	}
}
