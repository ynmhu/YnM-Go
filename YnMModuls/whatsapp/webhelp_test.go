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
	"time"

	"git.ynm.hu/markus/YnM-Go/internal/webhelp"
	"go.mau.fi/whatsmeow/types/events"
)

// Web Help WhatsApp privát válasz: #kód, idézve, kód nélkül egy
// aktívnál megy, több aktívnál nem küld rossz embernek.
func TestWebHelpDMReply(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "data"), 0755); err != nil {
		t.Fatal(err)
	}
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(old) })

	p := &Plugin{cfg: &Config{}}
	p.cfg.Admins.WhatsApp = []string{"40700000001"}
	owner := "40700000001"
	now := time.Now()

	s1, tok1, _, _, _, err := webhelp.AddVisitorMessage("", "Józsi", "hu", "kérdés", now)
	if err != nil {
		t.Fatal(err)
	}
	// Nem owner nem válaszolhat.
	if p.handleWebHelpDM(&events.Message{}, "40700000002", "#"+s1.Code+" válasz", "") {
		t.Fatal("non-owner handled")
	}
	// Kód nélkül, egy aktív beszélgetésnél megy.
	if !p.handleWebHelpDM(&events.Message{}, owner, "Szia, segítek", "") {
		t.Fatal("code-less single active not handled")
	}
	_, _, _, msgs, _, _, _ := webhelp.MessagesAfter(tok1, 0, now)
	found := false
	for _, m := range msgs {
		if m.From == "owner" && m.Text == "Szia, segítek" {
			found = true
		}
	}
	if !found {
		t.Fatalf("owner reply missing: %+v", msgs)
	}
	// Második látogató sorban vár: sima szöveg továbbra is az
	// aktívnak (Józsi) megy, nem Bettinek, kód nem kell.
	s2, tok2, _, _, _, err := webhelp.AddVisitorMessage("", "Betti", "hu", "kérdés2", now)
	if err != nil {
		t.Fatal(err)
	}
	if s2.State != webhelp.StateWaiting {
		t.Fatalf("second visitor state=%q want waiting", s2.State)
	}
	if !p.handleWebHelpDM(&events.Message{}, owner, "kód nélküli", "") {
		t.Fatal("plain reply with queue not handled")
	}
	_, _, _, msgs2, _, _, _ := webhelp.MessagesAfter(tok2, 0, now)
	for _, m := range msgs2 {
		if m.Text == "kód nélküli" {
			t.Fatal("plain reply went to waiting visitor")
		}
	}
	// Idézve a várakozó üzenetére sem megy ki válasz.
	quoted := "🆘 Web Help #" + s2.Code + " Betti: kérdés2\nVálaszolj simán, lezárás: !close"
	if !p.handleWebHelpDM(&events.Message{}, owner, "Idézett válasz", quoted) {
		t.Fatal("quoted waiting reply not handled")
	}
	_, _, _, msgs2, _, _, _ = webhelp.MessagesAfter(tok2, 0, now)
	for _, m := range msgs2 {
		if m.Text == "Idézett válasz" {
			t.Fatal("quoted reply sent to waiting visitor")
		}
	}
	// !close lezárja Józsit, Betti előrelép, sima válasz neki megy.
	if !p.handleWebHelpDM(&events.Message{}, owner, "!close", "") {
		t.Fatal("!close not handled")
	}
	_, state1, _, _, _, closed1, _ := webhelp.MessagesAfter(tok1, 0, now)
	if !closed1 || state1 != webhelp.StateClosed {
		t.Fatalf("first closed=%v state=%q", closed1, state1)
	}
	if !p.handleWebHelpDM(&events.Message{}, owner, "Szia Betti, te következel", "") {
		t.Fatal("plain reply after close not handled")
	}
	_, state2, _, msgs2, _, _, _ := webhelp.MessagesAfter(tok2, 0, now)
	if state2 != webhelp.StateActive {
		t.Fatalf("promoted state=%q", state2)
	}
	found = false
	for _, m := range msgs2 {
		if m.From == "owner" && m.Text == "Szia Betti, te következel" {
			found = true
		}
	}
	if !found {
		t.Fatalf("promoted owner reply missing: %+v", msgs2)
	}
	// !queue lista kezelve.
	if !p.handleWebHelpDM(&events.Message{}, owner, "!queue", "") {
		t.Fatal("!queue not handled")
	}
}
