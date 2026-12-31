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
	"testing"

	"git.ynm.hu/markus/YnM-Go/YnMIrC"

	"go.mau.fi/whatsmeow/types"
)

func TestClaudeReplyText(t *testing.T) {
	body, ok := claudeReplyText("[Muse] Szia Márkus!")
	if !ok || body != "Szia Márkus!" {
		t.Fatalf("got %q %v", body, ok)
	}
	for _, text := range []string{"🤖 bot sor", "[Muse]", "[Muse] ", "x [Muse] y"} {
		if _, ok := claudeReplyText(text); ok {
			t.Fatalf("should not match %q", text)
		}
	}
}

func TestYnMAccountUnpairedNoBotMirror(t *testing.T) {
	p := &Plugin{cfg: &Config{GroupChannels: map[string]string{"1@g.us": "#Magyar"}}}
	if p.isYnMAccountPhone("40700000000") {
		t.Fatal("unpaired account must not match any phone")
	}
	if p.sendClaudeViaYnMAccount("#Magyar", "szia") {
		t.Fatal("unpaired account must not send")
	}
	st := p.YnMAccountStatus()
	if st.LoggedIn || st.Connected || st.InGroup {
		t.Fatalf("unpaired status: %+v", st)
	}
}

// YnM-Muse relays nowhere: the main YnM-Go account must recognise
// it by phone JID and by LID, device part ignored, others untouched.
func TestYnMJIDMatchesClientOnly(t *testing.T) {
	own := []types.JID{
		{User: "40700000001", Server: types.DefaultUserServer},
		{User: "123456789012345", Server: types.HiddenUserServer},
	}
	if !ynmJIDMatches(own, types.JID{User: "40700000001", Server: types.DefaultUserServer, Device: 3}) {
		t.Fatal("phone JID with device must match")
	}
	if !ynmJIDMatches(own, types.JID{}, types.JID{User: "123456789012345", Server: types.HiddenUserServer}) {
		t.Fatal("LID must match")
	}
	if ynmJIDMatches(own, types.JID{User: "40700000002", Server: types.DefaultUserServer}) {
		t.Fatal("other human must not match")
	}
	if ynmJIDMatches(nil, types.JID{User: "40700000001", Server: types.DefaultUserServer}) {
		t.Fatal("unpaired YnM-Muse must not match anyone")
	}
}

// Markus 2026-12-31 routing: [Muse] bot line is IRC-only, the
// bot never mirrors it to WhatsApp (WhatsApp = YnM-Muse account
// only); a normal bot line still mirrors (alerts unchanged).
func TestClaudeLineNeverBotMirroredToWhatsApp(t *testing.T) {
	p, _ := relayTestPlugin(RelayBoth)
	p.RelayOutgoing("#Magyar", "[Muse] Szia!")
	if len(p.sendQueue) != 0 {
		t.Fatalf("[Muse] line bot-mirrored to WhatsApp: %+v", p.sendQueue)
	}
	// YnM-Muse nick line must not human-relay to WhatsApp either.
	p.HandleMessage(YnMIrC.Message{Nick: "YnM-Muse", Channel: "#Magyar", Text: "szia", Command: "PRIVMSG"})
	p.HandleMessage(YnMIrC.Message{Nick: "Valaki", Channel: "#Magyar", Text: "[Muse] szia", Command: "PRIVMSG"})
	if len(p.sendQueue) != 0 {
		t.Fatalf("YnM-Muse/[Muse] line relayed to WhatsApp: %+v", p.sendQueue)
	}
	p.RelayOutgoing("#Magyar", "(Teszt) bot riasztas sor")
	if len(p.sendQueue) != 1 {
		t.Fatalf("normal bot line must still mirror: %+v", p.sendQueue)
	}
}

// Dynamic groups: webhook aliases resolve to mapped channels,
// opaque keys resolve via joined-groups membership (not here).
func TestClaudeGroupAliasChannel(t *testing.T) {
	if claudeGroupAliasChannel("csalad") != "#Csalad" || claudeGroupAliasChannel("#Csalad") != "#Csalad" {
		t.Fatal("csalad alias")
	}
	if claudeGroupAliasChannel("magyar") != "#Magyar" {
		t.Fatal("magyar alias")
	}
	if claudeGroupAliasChannel("0123456789abcdef") != "" {
		t.Fatal("opaque key must not alias")
	}
}
