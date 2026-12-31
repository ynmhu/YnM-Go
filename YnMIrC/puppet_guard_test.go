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

package YnMIrC

import (
	"testing"
	"time"
)

func timeNowForPuppetTest() time.Time { return time.Now() }

func TestIsPuppetSender(t *testing.T) {
	puppets := []string{
		"Markus!~o@markus.ynm.hu",
		"Markus!wa-markus@markus.ynm.hu",
		"Iza!~o@iza.ynm.hu",
		"Iza-wa!~o@iza.ynm.hu",
		"Judit!~o@judit.ynm.hu",
		"Ani_!~o@ani.ynm.hu",
	}
	for _, s := range puppets {
		if !IsPuppetSender(s) {
			t.Errorf("%s must be puppet", s)
		}
	}
	humans := []string{
		"ML!~o@markus.ynm.hu",
		"Markus!~o@8bxexj6d5kf84.ynm",
		"Iza!~o@izabella.ynm.hu",
		"Vendeg-1!~o@abc.ynm",
		"YnM-Beta!~o@beta.ynm.hu",
		"",
		"Markus",
	}
	for _, s := range humans {
		if IsPuppetSender(s) {
			t.Errorf("%s must NOT be puppet", s)
		}
	}
}

// Puppet-vakság: puppet PRIVMSG/NOTICE/TAGMSG legkorábban eldobva,
// emberi üzenet átjut, JOIN nem üzenet (presence marad).
func TestIsPuppetMessageLine(t *testing.T) {
	drop := []string{
		":Markus!~o@markus.ynm.hu PRIVMSG #Magyar :!ping",
		":Markus!~o@markus.ynm.hu PRIVMSG YnM-Muse :szia",
		":Iza!~o@iza.ynm.hu NOTICE YnM-Muse :szia",
		":Judit-wa!~o@judit.ynm.hu TAGMSG #Csalad",
		":Valaki!wa-valaki@valaki.ynm.hu PRIVMSG #Magyar :szia",
	}
	for _, l := range drop {
		if !IsPuppetMessageLine(l) {
			t.Errorf("puppet üzenet átjutna: %s", l)
		}
	}
	pass := []string{
		":ML!~o@markus.ynm.hu PRIVMSG #Magyar :!ping",
		":Csibesz!~o@markus.ynm.hu PRIVMSG #Magyar :szia",
		":Markus!~o@markus.ynm.hu JOIN #Magyar",
		":irc.ynm.hu 001 YnM-Muse :welcome",
		"PING :irc.ynm.hu",
	}
	for _, l := range pass {
		if IsPuppetMessageLine(l) {
			t.Errorf("emberi/nem-üzenet sor eldobva: %s", l)
		}
	}
	// Regisztrált puppet nick eltérő host-labellel is puppet,
	// de csak *.ynm.hu hostról; idegen hostról nem.
	RegisterPuppetNick("TesztPuppet")
	if !IsPuppetMessageLine(":TesztPuppet!~o@masik.ynm.hu PRIVMSG #Magyar :szia") {
		t.Error("regisztrált puppet nick nem lett felismerve")
	}
	if IsPuppetMessageLine(":TesztPuppet!~o@idegen.example PRIVMSG #Magyar :szia") {
		t.Error("idegen hostos nick tévesen puppet")
	}
}

// Handler szinten: puppet üzenet nem jut OnMessage-ig, emberi igen.
func TestPuppetMessageDroppedInHandler(t *testing.T) {
	c, got := newHistoryTestClient()
	now := timeNowForPuppetTest()
	c.handleRawMessage(":Markus!~o@markus.ynm.hu PRIVMSG #Magyar :!ping", now)
	c.handleRawMessage(":Markus!~o@markus.ynm.hu NOTICE YnM-Beta :szia", now)
	c.handleRawMessage(":ML!~o@markus.ynm.hu PRIVMSG #Magyar :szia", now)
	if len(*got) != 1 || (*got)[0].Nick != "ML" {
		t.Fatalf("puppet üzenet átjutott vagy emberi elveszett: %+v", *got)
	}
}
