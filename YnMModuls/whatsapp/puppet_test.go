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
	"bufio"
	"net"
	"strings"
	"testing"
	"time"

	"git.ynm.hu/markus/YnM-Go/YnMIrC"
)

func TestPuppetAllowlist(t *testing.T) {
	// Disabled by default: never dial.
	if puppetServerAllowed(PuppetConfig{}) {
		t.Fatal("empty config must not allow puppet")
	}
	// Enabled but server not on allowlist (foreign network): refused.
	foreign := PuppetConfig{Enabled: true, Server: "irc.libera.chat:6697", AllowedServers: []string{"192.168.0.154:6697"}}
	if puppetServerAllowed(foreign) {
		t.Fatal("foreign server must be refused")
	}
	// Enabled, no allowlist at all: refused.
	noList := PuppetConfig{Enabled: true, Server: "192.168.0.154:6697"}
	if puppetServerAllowed(noList) {
		t.Fatal("missing allowlist must refuse")
	}
	// Own server explicitly allowlisted: allowed.
	own := PuppetConfig{Enabled: true, Server: "192.168.0.154:6697", AllowedServers: []string{"192.168.0.154:6697"}}
	if !puppetServerAllowed(own) {
		t.Fatal("allowlisted own server must be allowed")
	}
	// Allowlisted but switched off: refused.
	own.Enabled = false
	if puppetServerAllowed(own) {
		t.Fatal("disabled puppet must refuse")
	}
}

func TestPuppetHostnameAndWebIRC(t *testing.T) {
	if got := puppetHostname("Iza", "ynm.hu"); got != "iza.ynm.hu" {
		t.Fatalf("hostname=%q", got)
	}
	if got := puppetHostname("Balázs", ""); got != "balazs.ynm.hu" {
		t.Fatalf("hostname=%q", got)
	}
	cfg := PuppetConfig{WebIRCPassword: "secret", WebIRCHostSuffix: "ynm.hu"}
	if got := webircLine(cfg, "Judit", "192.168.0.155"); got != "WEBIRC secret ynm-puppet judit.ynm.hu 192.168.0.155 secure" {
		t.Fatalf("webirc=%q", got)
	}
	if got := webircLine(PuppetConfig{}, "Judit", ""); got != "" {
		t.Fatalf("no password must mean no WEBIRC: %q", got)
	}
}

func TestPuppetAutoDefaults(t *testing.T) {
	cfg := PuppetConfig{}
	if !cfg.autoConnect() || !cfg.persistent() {
		t.Fatal("auto_connect/persistent must default to true")
	}
	off := false
	cfg.AutoConnect = &off
	cfg.Persistent = &off
	if cfg.autoConnect() || cfg.persistent() {
		t.Fatal("explicit false must disable auto/persistent")
	}
	if cfg.maxClients() != 40 {
		t.Fatalf("maxClients default=%d", cfg.maxClients())
	}
}

func TestDesiredPuppetsVIPOnlyMappedRooms(t *testing.T) {
	cfg := &Config{
		GroupChannels: map[string]string{"g1@g.us": "#Magyar", "g2@g.us": "#Csalad", "g3@g.us": "#Off"},
		Identities: map[string]Identity{
			"111": {Account: "Iza", Nick: "Iza", Hostmask: "*!*@iza.ynm.hu"},
			"222": {Account: "NoRole", Nick: "NoRole", Hostmask: "*!*@norole.ynm.hu"},
			"333": {Account: "Markus", Nick: "Markus", Hostmask: "*!*@markus.ynm.hu"},
		},
	}
	cfg.Puppets = PuppetConfig{
		Enabled: true, Server: "192.168.0.154:6697",
		AllowedServers: []string{"192.168.0.154:6697"},
		Channels:       map[string]bool{"#magyar": true, "#csalad": true, "#off": false},
	}
	p := &Plugin{cfg: cfg, dispatcher: &fakeDispatcher{roles: map[string]string{
		"*!*@iza.ynm.hu": "vip", "*!*@markus.ynm.hu": "owner",
	}}}
	// Membership: Iza only in the Magyar group, Markus in both,
	// NoRole in both but without VIP role.
	members := map[string]map[string]bool{
		"#Magyar": {"111": true, "222": true, "333": true},
		"#Csalad": {"222": true, "333": true},
	}
	desired := p.desiredPuppetsWithMembers([]string{"#Csalad", "#Magyar"}, members)
	if len(desired) != 2 || len(desired["Iza"]) != 1 || desired["Iza"][0] != "#Magyar" || len(desired["Markus"]) != 2 {
		t.Fatalf("desired=%v", desired)
	}
	if _, ok := desired["NoRole"]; ok {
		t.Fatal("non-VIP identity must not auto-connect")
	}
	// Unknown membership (channel absent) fails closed: no join.
	desired = p.desiredPuppetsWithMembers([]string{"#Csalad", "#Magyar"}, map[string]map[string]bool{})
	if len(desired) != 0 {
		t.Fatalf("unknown membership must not join: %v", desired)
	}
}

func TestNormalizePuppetNick(t *testing.T) {
	cases := map[string]string{
		"Cséri":        "Cseri",
		"Balázs":       "Balazs",
		"ÁÉÍÓÖŐÚÜŰ":    "AEIOOOUUU",
		"áéíóöőúüű":    "aeiooouuu",
		"Kovács János": "KovacsJanos",
		"Judit!":       "Judit",
		"Ani_":         "Ani_",
		"Markus":       "Markus",
		"123":          "W123",
		"!!!":          "Puppet",
	}
	for in, want := range cases {
		if got := normalizePuppetNick(in); got != want {
			t.Fatalf("normalizePuppetNick(%q)=%q want %q", in, got, want)
		}
	}
	if got := puppetHostname("Cséri", "ynm.hu"); got != "cseri.ynm.hu" {
		t.Fatalf("hostname=%q", got)
	}
}

// Command prefixes (!ping/-ping/.ping, dangerous !ssh) echo through
// the puppet nick exactly like plain chat; the puppet sender is
// inert for the main bot, so nothing runs twice.
func TestPuppetEchoesCommandPrefixes(t *testing.T) {
	cfg := &Config{
		GroupChannels:        map[string]string{"111@g.us": "#Magyar"},
		GroupRelayDirections: map[string]string{},
		Contacts:             map[string]string{},
		Identities:           map[string]Identity{},
		NickToJID:            map[string]string{},
	}
	cfg.Puppets = PuppetConfig{
		Enabled: true, Server: "192.168.0.154:6697",
		AllowedServers: []string{"192.168.0.154:6697"},
		Channels:       map[string]bool{"#magyar": true},
	}
	p := New(cfg, &relayFakeDispatcher{})
	server, client := net.Pipe()
	defer server.Close()
	defer client.Close()
	p.puppets = newPuppetManager()
	p.puppets.clients["markus"] = &puppetClient{
		nick: "Markus", channels: map[string]string{"#magyar": "#Magyar"},
		joined: map[string]bool{"#magyar": true}, conn: client,
		state: "online", stop: make(chan struct{}),
	}
	lines := make(chan string, 16)
	go func() {
		sc := bufio.NewScanner(server)
		for sc.Scan() {
			lines <- sc.Text()
		}
	}()
	for _, text := range []string{"szia", "!ping", "-ping", ".ping", "!ssh", "!die", "!restart"} {
		if !p.puppetSendFromGroup("Markus", "#Magyar", "111@g.us", text) {
			t.Fatalf("puppetSendFromGroup(%q) = false, want puppet echo", text)
		}
		select {
		case line := <-lines:
			if line != "PRIVMSG #Magyar :"+text {
				t.Fatalf("puppet line = %q, want PRIVMSG with %q", line, text)
			}
			if strings.Contains(line, "4070") || strings.Contains(line, "whatsapp") || strings.Contains(line, "owner") {
				t.Fatalf("puppet line leaks phone/label: %q", line)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("no puppet line for %q", text)
		}
	}
	// The echo sender must be recognised as puppet (inert): the IRC
	// handler guard and the WhatsApp echo guard both drop it, so a
	// puppet !ssh can never trigger a second execution.
	if !YnMIrC.IsPuppetSender("Markus!~o@markus.ynm.hu") {
		t.Fatal("puppet sender must be recognised by IsPuppetSender")
	}
	p2, fake := relayTestPlugin("")
	if reply := p2.HandleMessage(YnMIrC.Message{
		Sender: "Markus!~o@markus.ynm.hu", Hostmask: "Markus!~o@markus.ynm.hu",
		Nick: "Markus", Channel: "#Magyar", Text: "!ssh", Command: "PRIVMSG",
	}); reply != "" || len(fake.sent) != 0 {
		t.Fatalf("puppet echo must be ignored: reply=%q sent=%v", reply, fake.sent)
	}
}

// Without a working puppet the fallback is nick-only for every
// prefix: no phone, JID or role label in the channel.
func TestRelayHumanFallbackNickOnly(t *testing.T) {
	p, fake := relayTestPlugin("")
	p.cfg.Identities["40700000000"] = Identity{Account: "Markus", Nick: "Markus", Hostmask: "*!*@markus.ynm.hu"}
	p.cfg.Contacts["40700000000"] = "Markus"
	for _, text := range []string{"szia", "!ping", "-ping", ".ping", "!ssh"} {
		fake.sent = nil
		p.relayHumanToIRC("#Magyar", "111@g.us", "40700000000", "Markus", text)
		if len(fake.sent) != 1 || fake.sent[0] != "#Magyar [Markus] "+text {
			t.Fatalf("fallback for %q = %v, want nick-only line", text, fake.sent)
		}
	}
}
