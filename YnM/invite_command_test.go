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

package YnM

import (
	"errors"
	"strings"
	"testing"
	"time"

	"git.ynm.hu/markus/YnM-Go/YnMConfig"
	"git.ynm.hu/markus/YnM-Go/YnMIrC"
	"git.ynm.hu/markus/YnM-Go/internal/invite"
)

func mockInvite(t *testing.T) {
	t.Helper()
	oldCreate, oldDelete, oldMail := inviteCreate, inviteDelete, inviteMail
	inviteCreate = func() (*invite.Result, error) {
		return &invite.Result{Code: "TESTCODE123", Link: "https://auth.example.test/?itoken=TESTCODE123",
			Expires: time.Date(2027, 1, 7, 12, 0, 0, 0, time.UTC)}, nil
	}
	inviteDelete = func(string) error { return nil }
	inviteMail = func(cfg *YnMConfig.Config, to string, res *invite.Result) error { return nil }
	t.Cleanup(func() { inviteCreate, inviteDelete, inviteMail = oldCreate, oldDelete, oldMail })
}

func ownerInviteMsg(text string) YnMIrC.Message {
	return YnMIrC.Message{Nick: "ML", Account: "Markus", Channel: "#YnM", Text: text,
		HasEffectiveLevel: true, EffectiveLevel: 4}
}

func TestInviteOwnerPrivate(t *testing.T) {
	mockInvite(t)
	pm := &PluginManager{}
	reply := pm.handleInviteCommand(ownerInviteMsg("!meghivo"))
	if !strings.Contains(reply, "TESTCODE123") || !strings.Contains(reply, "itoken=") {
		t.Fatalf("reply missing code/link: %q", reply)
	}
	if !alwaysPrivateCommands["meghivo"] || !alwaysPrivateCommands["invite"] {
		t.Fatal("meghivo must always reply privately")
	}
	if got := redactSensitiveCommand("!meghivo akarmi@gmail.com"); strings.Contains(got, "@") {
		t.Fatalf("redact leaks target: %q", got)
	}
}

func TestInviteNonOwnerAndBadTargets(t *testing.T) {
	mockInvite(t)
	pm := &PluginManager{}
	msg := ownerInviteMsg("!meghivo")
	msg.EffectiveLevel = 3
	if reply := pm.handleInviteCommand(msg); !strings.Contains(reply, "⛔") {
		t.Fatalf("non-owner reply = %q", reply)
	}
	if reply := pm.handleInviteCommand(ownerInviteMsg("!meghivo rossz@@mail")); !strings.Contains(reply, "⛔") {
		t.Fatalf("bad email reply = %q", reply)
	}
	// Unknown nick (no client): no invitation created.
	created := false
	inviteCreate = func() (*invite.Result, error) { created = true; return nil, errors.New("x") }
	if reply := pm.handleInviteCommand(ownerInviteMsg("!meghivo IsmeretlenNick")); !strings.Contains(reply, "⛔") || created {
		t.Fatalf("unknown nick reply = %q created=%v", reply, created)
	}
}

func TestInviteEmailAndMailFailureDeletes(t *testing.T) {
	mockInvite(t)
	pm := &PluginManager{}
	var mailedTo string
	inviteMail = func(cfg *YnMConfig.Config, to string, res *invite.Result) error { mailedTo = to; return nil }
	reply := pm.handleInviteCommand(ownerInviteMsg("!invite akarmi@gmail.com"))
	if mailedTo != "akarmi@gmail.com" || strings.Contains(reply, "TESTCODE123") {
		t.Fatalf("email reply leaks code or wrong target: %q %q", mailedTo, reply)
	}
	deleted := ""
	inviteMail = func(cfg *YnMConfig.Config, to string, res *invite.Result) error { return errors.New("smtp") }
	inviteDelete = func(code string) error { deleted = code; return nil }
	reply = pm.handleInviteCommand(ownerInviteMsg("!meghívó akarmi@gmail.com"))
	if deleted != "TESTCODE123" || !strings.Contains(reply, "🔴") {
		t.Fatalf("mail failure must delete invite: deleted=%q reply=%q", deleted, reply)
	}
}
