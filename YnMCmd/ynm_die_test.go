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

package YnMCmd

import (
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"git.ynm.hu/markus/YnM-Go/YnMIrC"
)

func dieTestPlugin(exited *atomic.Int32) *ControlPlugin {
	p := &ControlPlugin{die: newDieConfirmer()}
	p.dieExit = func(msg YnMIrC.Message) { exited.Add(1) }
	return p
}

var dieCodeRe = regexp.MustCompile(`!die ([A-Z2-9]{8})`)

func issueCode(t *testing.T, p *ControlPlugin, msg YnMIrC.Message) string {
	t.Helper()
	host := "*!*@markus.ynm.hu"
	if msg.Source == "whatsapp" {
		host = "*!*@" + msg.SourceID + ".whatsapp"
	}
	reply := p.handleDie(msg, "Markus", host, "")
	m := dieCodeRe.FindStringSubmatch(reply)
	if m == nil {
		t.Fatalf("no code in reply: %q", reply)
	}
	return m[1]
}

func TestDieConfirmFlow(t *testing.T) {
	var exited atomic.Int32
	p := dieTestPlugin(&exited)
	chanMsg := YnMIrC.Message{Nick: "ML", Channel: "#YnM", Text: "!die", Account: "Markus"}
	code := issueCode(t, p, chanMsg)
	if exited.Load() != 0 {
		t.Fatal("bot must not exit on !die alone")
	}
	// Wrong code: no exit.
	priv := YnMIrC.Message{Nick: "ML", Channel: "YnM-Beta", Text: "!die WRONGCOD", Account: "Markus"}
	p.handleDie(priv, "Markus", "*!*@markus.ynm.hu", "WRONGCOD")
	if exited.Load() != 0 {
		t.Fatal("bot must not exit on wrong code")
	}
	// Correct code in private: exit once, code single-use.
	priv.Text = "!die " + code
	reply := p.handleDie(priv, "Markus", "*!*@markus.ynm.hu", code)
	if !strings.Contains(reply, "https://ynm-go.ynm.hu/panel.php") {
		t.Fatalf("confirm reply should mention panel: %q", reply)
	}
	deadline := time.Now().Add(2 * time.Second)
	for exited.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if exited.Load() != 1 {
		t.Fatalf("expected exactly one exit, got %d", exited.Load())
	}
	p.handleDie(priv, "Markus", "*!*@markus.ynm.hu", code)
	time.Sleep(50 * time.Millisecond)
	if exited.Load() != 1 {
		t.Fatal("code must be single-use")
	}
}

func TestDieCodeInChannelBurnsCode(t *testing.T) {
	var exited atomic.Int32
	p := dieTestPlugin(&exited)
	code := issueCode(t, p, YnMIrC.Message{Nick: "ML", Channel: "#YnM", Account: "Markus"})
	chanMsg := YnMIrC.Message{Nick: "ML", Channel: "#YnM", Account: "Markus"}
	p.handleDie(chanMsg, "Markus", "*!*@markus.ynm.hu", code)
	priv := YnMIrC.Message{Nick: "ML", Channel: "YnM-Beta", Account: "Markus"}
	p.handleDie(priv, "Markus", "*!*@markus.ynm.hu", code)
	time.Sleep(50 * time.Millisecond)
	if exited.Load() != 0 {
		t.Fatal("channel-typed code must be burned, no exit")
	}
}

func TestDieExpiryAndAttempts(t *testing.T) {
	d := newDieConfirmer()
	now := time.Now()
	d.now = func() time.Time { return now }
	code, err := d.issue("id1")
	if err != nil {
		t.Fatal(err)
	}
	if d.confirm("other", code) != dieWrongIdentity {
		t.Fatal("identity binding failed")
	}
	now = now.Add(dieCodeTTL + time.Second)
	if d.confirm("id1", code) != dieExpired {
		t.Fatal("expiry failed")
	}
	code, _ = d.issue("id1")
	for i := 0; i < dieMaxAttempts-1; i++ {
		if d.confirm("id1", "WRONGCOD") != dieWrongCode {
			t.Fatal("wrong code result")
		}
	}
	if d.confirm("id1", "WRONGCOD") != dieTooManyAttempts {
		t.Fatal("attempt limit failed")
	}
	if d.confirm("id1", code) != dieNoPending {
		t.Fatal("code must be destroyed after attempt limit")
	}
}

func TestDieWhatsAppPrivateOnly(t *testing.T) {
	var exited atomic.Int32
	p := dieTestPlugin(&exited)
	group := YnMIrC.Message{Nick: "Markus", Channel: "#Magyar", Source: "whatsapp", SourceID: "40700000000", Account: "Markus"}
	code := issueCode(t, p, group)
	// Code back in the group: burned, no exit.
	p.handleDie(group, "Markus", "*!*@40700000000.whatsapp", code)
	time.Sleep(30 * time.Millisecond)
	if exited.Load() != 0 {
		t.Fatal("WhatsApp group code must not kill bot")
	}
	// Fresh code, confirmed in DM.
	code = issueCode(t, p, group)
	dm := YnMIrC.Message{Nick: "Markus", Channel: "", Source: "whatsapp", SourceID: "40700000000", Account: "Markus"}
	p.handleDie(dm, "Markus", "*!*@40700000000.whatsapp", code)
	deadline := time.Now().Add(2 * time.Second)
	for exited.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if exited.Load() != 1 {
		t.Fatal("WhatsApp DM confirmation should exit once")
	}
}
