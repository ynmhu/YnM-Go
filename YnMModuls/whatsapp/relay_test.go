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
	"strings"
	"testing"

	"git.ynm.hu/markus/YnM-Go/YnMIrC"
)

type relayFakeDispatcher struct {
	sent []string
}

func (f *relayFakeDispatcher) DispatchTransportMessage(msg YnMIrC.Message) string { return "" }
func (f *relayFakeDispatcher) SendIRC(channel, text string) {
	f.sent = append(f.sent, channel+" "+text)
}
func (f *relayFakeDispatcher) IRCConnected() bool { return true }
func (f *relayFakeDispatcher) BotNick() string    { return "YnM-Beta" }
func (f *relayFakeDispatcher) UserRole(nick, hostmask, channel string) string {
	return "vip"
}
func (f *relayFakeDispatcher) UpsertWhatsAppUser(nick, hostmask, role, addedBy string) (string, error) {
	return nick, nil
}
func (f *relayFakeDispatcher) RemoveWhatsAppUser(nick, hostmask string) error { return nil }
func (f *relayFakeDispatcher) UpsertHostUser(nick, hostmask, role, addedBy string) (string, error) {
	return nick, nil
}
func (f *relayFakeDispatcher) RemoveHostUser(nick string) ([]string, error) { return nil, nil }
func (f *relayFakeDispatcher) ListHostUsers() ([]HostUser, error)           { return nil, nil }

func relayTestPlugin(direction string) (*Plugin, *relayFakeDispatcher) {
	cfg := &Config{
		GroupChannels:        map[string]string{"111@g.us": "#Magyar", "222@g.us": "#Csalad"},
		GroupRelayDirections: map[string]string{},
		Contacts:             map[string]string{},
		Identities:           map[string]Identity{},
		NickToJID:            map[string]string{},
	}
	if direction != "" {
		cfg.GroupRelayDirections["111@g.us"] = direction
	}
	fake := &relayFakeDispatcher{}
	return New(cfg, fake), fake
}

func TestRelayDirectionDefaultsAndValidation(t *testing.T) {
	p, _ := relayTestPlugin("")
	if got := p.cfg.relayDirectionForGroup("111@g.us"); got != RelayBoth {
		t.Fatalf("default direction = %q, want both", got)
	}
	for _, tc := range []struct {
		direction string
		waToIRC   bool
		ircToWA   bool
	}{
		{RelayBoth, true, true},
		{RelayWhatsAppToIRC, true, false},
		{RelayIRCToWhatsApp, false, true},
		{RelayNone, false, false},
	} {
		p, _ = relayTestPlugin(tc.direction)
		if p.cfg.allowsWhatsAppToIRCGroup("111@g.us") != tc.waToIRC ||
			p.cfg.allowsIRCToWhatsAppGroup("111@g.us") != tc.ircToWA {
			t.Errorf("direction %s allows = %v/%v", tc.direction,
				p.cfg.allowsWhatsAppToIRCGroup("111@g.us"), p.cfg.allowsIRCToWhatsAppGroup("111@g.us"))
		}
	}
	bad := writeTempConfig(t, "group_channels:\n  \"111@g.us\": \"#Magyar\"\ngroup_relay_directions:\n  \"111@g.us\": \"sideways\"\n", 0o600)
	if _, err := LoadConfig(bad); err == nil {
		t.Fatal("invalid relay direction must be refused")
	}
	good := writeTempConfig(t, "group_channels:\n  \"111@g.us\": \"#Magyar\"\ngroup_relay_directions:\n  \"111@g.us\": \"whatsapp_to_irc\"\n", 0o600)
	cfg, err := LoadConfig(good)
	if err != nil || cfg.relayDirectionForGroup("111@g.us") != RelayWhatsAppToIRC {
		t.Fatalf("load direction: %v %q", err, cfg.relayDirectionForGroup("111@g.us"))
	}
}

func TestModeEventsNeverRelayToWhatsApp(t *testing.T) {
	for _, text := range []string{"+v Markus", "-v ML", "+o Nick", "-h Nick", "+nt", "+v-o Nick Nick2"} {
		if !isModeEventText(text) {
			t.Errorf("isModeEventText(%q) = false", text)
		}
	}
	for _, text := range []string{"szia", "+1", "!ping", "Online 17:00"} {
		if isModeEventText(text) {
			t.Errorf("isModeEventText(%q) = true", text)
		}
	}
	p, _ := relayTestPlugin(RelayBoth)
	p.HandleMessage(YnMIrC.Message{
		Nick: "YnM-Beta", Channel: "#Magyar", Text: "+v Markus", Command: "MODE",
	})
	p.RelayOutgoing("#Magyar", "+v ML")
	p.sendToWhatsApp("#Magyar", "", "-v Markus")
	if len(p.sendQueue) != 0 {
		t.Fatalf("mode events queued for WhatsApp: %+v", p.sendQueue)
	}
}

func TestRelayDirectionQueues(t *testing.T) {
	// WhatsApp -> IRC only: IRC chat does not queue, WA chat relays,
	// WhatsApp command reply still queues (source side).
	p, fake := relayTestPlugin(RelayWhatsAppToIRC)
	p.HandleMessage(YnMIrC.Message{Nick: "ML", Channel: "#Magyar", Text: "irc szia", Command: "PRIVMSG"})
	if len(p.sendQueue) != 0 {
		t.Fatalf("IRC->WA queued despite whatsapp_to_irc: %+v", p.sendQueue)
	}
	p.sendToIRC("#Magyar", "111@g.us", "[whatsapp]", "wa szia")
	if len(fake.sent) != 1 || !strings.Contains(fake.sent[0], "wa szia") {
		t.Fatalf("WA->IRC not relayed: %v", fake.sent)
	}
	p.sendReply("#Magyar", "40111111111", "parancs válasz", false)
	if len(p.sendQueue) != 1 || p.sendQueue[0].relay {
		t.Fatalf("WA command reply must queue direction-exempt: %+v", p.sendQueue)
	}

	// IRC -> WhatsApp only: WA chat does not relay, IRC chat queues.
	p, fake = relayTestPlugin(RelayIRCToWhatsApp)
	p.sendToIRC("#Magyar", "111@g.us", "[whatsapp]", "wa szia")
	if len(fake.sent) != 0 {
		t.Fatalf("WA->IRC relayed despite irc_to_whatsapp: %v", fake.sent)
	}
	p.HandleMessage(YnMIrC.Message{Nick: "ML", Channel: "#Magyar", Text: "irc szia", Command: "PRIVMSG"})
	if len(p.sendQueue) != 1 || !p.sendQueue[0].relay || p.sendQueue[0].groupJID != "111@g.us" {
		t.Fatalf("IRC->WA not queued: %+v", p.sendQueue)
	}
	if p.puppetSendFromGroup("Iza", "#Magyar", "111@g.us", "szia") {
		t.Fatal("puppet must not send when WhatsApp->IRC is off")
	}

	// None: neither relay direction, command reply still queues.
	p, fake = relayTestPlugin(RelayNone)
	p.HandleMessage(YnMIrC.Message{Nick: "ML", Channel: "#Magyar", Text: "irc szia", Command: "PRIVMSG"})
	p.sendToIRC("#Magyar", "111@g.us", "[whatsapp]", "wa szia")
	if len(p.sendQueue) != 0 || len(fake.sent) != 0 {
		t.Fatalf("none direction relayed: queue=%+v sent=%v", p.sendQueue, fake.sent)
	}
	p.sendReply("#Magyar", "40111111111", "válasz", false)
	if len(p.sendQueue) != 1 {
		t.Fatalf("none direction broke WA command reply: %+v", p.sendQueue)
	}
}

func TestSetGroupRelayDirectionPersistsPrivate(t *testing.T) {
	path := writeTempConfig(t, testConfigYAML, 0o600)
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	p := New(cfg, &relayFakeDispatcher{})
	p.SetConfigPath(path)
	jid := "111111111111111111@g.us"
	if err := p.SetGroupRelayDirection(jid, RelayWhatsAppToIRC); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("config mode after save: %v %v", info, err)
	}
	back, err := LoadConfig(path)
	if err != nil || back.relayDirectionForGroup(jid) != RelayWhatsAppToIRC {
		t.Fatalf("readback direction: %v %q", err, back.relayDirectionForGroup(jid))
	}
	if err := p.SetGroupRelayDirection(jid, "sideways"); err == nil {
		t.Fatal("invalid direction accepted")
	}
	if err := p.SetGroupRelayDirection("999@g.us", RelayNone); err == nil {
		t.Fatal("unmapped group direction accepted")
	}
}

// Disk/alert announcements highlight the owner's IRC nick (@ML);
// relayed to WhatsApp it must become a real @mention of the owner
// identity (@<phone> + MentionedJID), never the full name as text.
func TestOwnerMentionRelayOutgoing(t *testing.T) {
	p, _ := relayTestPlugin(RelayBoth)
	p.cfg.NickToJID["ML"] = "40111111111@s.whatsapp.net"
	p.cfg.Contacts["40111111111"] = "Markus"

	p.RelayOutgoing("#Magyar", "⚠️ @ML baj van, lemez telítettség: F8 96% tele")
	if len(p.sendQueue) != 1 {
		t.Fatalf("alert not queued: %+v", p.sendQueue)
	}
	if !strings.Contains(p.sendQueue[0].message, "@40111111111") ||
		strings.Contains(p.sendQueue[0].message, "@ML") {
		t.Fatalf("WhatsApp alert must carry real @mention, got %q", p.sendQueue[0].message)
	}
	if mentions := p.parseMentions(p.sendQueue[0].message); len(mentions) != 1 ||
		mentions[0] != "40111111111@s.whatsapp.net" {
		t.Fatalf("MentionedJID missing: %v", mentions)
	}
	// Fallback: @Markus (contact nick) also becomes a real mention.
	if got := p.convertIRCMentions("@Markus baj van"); got != "@40111111111 baj van" {
		t.Fatalf("convertIRCMentions @Markus = %q", got)
	}
}

// Márkus, 2026-12-30: direction governs human chat only; the bot's
// own messages appear on both sides in every setting.
func TestBotMessagesBothSidesEveryDirection(t *testing.T) {
	for _, direction := range []string{RelayBoth, RelayWhatsAppToIRC, RelayIRCToWhatsApp, RelayNone} {
		p, fake := relayTestPlugin(direction)
		// Bot IRC line mirrors to WhatsApp even when human
		// IRC->WhatsApp is off.
		p.RelayOutgoing("#Magyar", "(Teszt) bot sor")
		if len(p.sendQueue) != 1 || p.sendQueue[0].relay || p.sendQueue[0].groupJID != "111@g.us" {
			t.Fatalf("direction %s: bot IRC line not queued for WhatsApp: %+v", direction, p.sendQueue)
		}
		// Bot WhatsApp reply mirrors to IRC even when human
		// WhatsApp->IRC is off, exactly once (NoRelay, no loop).
		p.sendReply("#Magyar", "40111111111", "(Teszt) bot válasz", false)
		if len(fake.sent) != 1 || !strings.Contains(fake.sent[0], "(Teszt) bot válasz") {
			t.Fatalf("direction %s: bot WA reply not mirrored to IRC once: %v", direction, fake.sent)
		}
		if len(p.sendQueue) != 2 {
			t.Fatalf("direction %s: bot WA reply not queued: %+v", direction, p.sendQueue)
		}
		// Human chat still obeys direction.
		p2, fake2 := relayTestPlugin(direction)
		p2.HandleMessage(YnMIrC.Message{Nick: "ML", Channel: "#Magyar", Text: "emberi irc", Command: "PRIVMSG"})
		p2.sendToIRC("#Magyar", "111@g.us", "[whatsapp]", "emberi wa")
		wantIRCToWA := direction == RelayBoth || direction == RelayIRCToWhatsApp
		wantWAToIRC := direction == RelayBoth || direction == RelayWhatsAppToIRC
		if (len(p2.sendQueue) == 1) != wantIRCToWA {
			t.Fatalf("direction %s: human IRC->WA queue=%+v want allowed=%v", direction, p2.sendQueue, wantIRCToWA)
		}
		if (len(fake2.sent) == 1) != wantWAToIRC {
			t.Fatalf("direction %s: human WA->IRC sent=%v want allowed=%v", direction, fake2.sent, wantWAToIRC)
		}
		// Direction change purge must keep queued bot messages,
		// drop queued human relay.
		p.cfg.GroupRelayDirections["111@g.us"] = RelayNone
		p.purgeQueuedRelay()
		if len(p.sendQueue) != 2 {
			t.Fatalf("direction %s: purge dropped bot messages: %+v", direction, p.sendQueue)
		}
	}
	// Mode events still never mirror, even as bot lines.
	p, fake := relayTestPlugin(RelayNone)
	p.RelayOutgoing("#Magyar", "+v ML")
	p.sendReply("#Magyar", "40111111111", "-v ML", false)
	if len(p.sendQueue) != 0 || len(fake.sent) != 0 {
		t.Fatalf("mode event mirrored: queue=%+v sent=%v", p.sendQueue, fake.sent)
	}
}
