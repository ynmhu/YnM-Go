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

package ynm

import (
	"path/filepath"
	"strings"
	"testing"

	"git.ynm.hu/markus/YnM-Go/YnMIrC"
	"git.ynm.hu/markus/YnM-Go/YnMModuls/facebook"
)

func fbTestPlugin(t *testing.T, enabled bool, token string) (*FacebookPlugin, *int) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("YNM_FACEBOOK_CONFIG", filepath.Join(dir, "facebook.yaml"))
	t.Setenv("YNM_FACEBOOK_STATE", filepath.Join(dir, "state.json"))
	cfg := facebook.Defaults()
	cfg.PageID = "271228006248785"
	cfg.PageName = "YnM"
	cfg.Enabled = enabled
	cfg.PageAccessToken = token
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}
	p := NewFacebookPlugin(nil, nil)
	published := 0
	p.publish = func(cfg *facebook.Config, post facebook.Post) (string, error) {
		published++
		return "page_42", nil
	}
	return p, &published
}

func fbMsg(text, channel string, level int) YnMIrC.Message {
	return YnMIrC.Message{
		Nick: "Markus", Sender: "Markus!u@host", Hostmask: "Markus!u@host",
		Channel: channel, Text: text, IsCommand: true,
		Account: "Markus", EffectiveLevel: level, HasEffectiveLevel: true,
		Network: "irc.ynm.hu",
	}
}

func extractCode(t *testing.T, reply string) string {
	t.Helper()
	idx := strings.LastIndex(reply, "!fb ")
	if idx < 0 {
		t.Fatalf("no code in reply: %s", reply)
	}
	code := strings.Fields(reply[idx+4:])[0]
	if !facebook.IsCodeShape(code) {
		t.Fatalf("bad code %q in %s", code, reply)
	}
	return code
}

func TestFacebookOwnerPreviewAndConfirm(t *testing.T) {
	p, published := fbTestPlugin(t, true, "token")
	reply := p.HandleMessage(fbMsg("!fb frissites Új verzió | Első pont; Második pont", "#YnM", 4))
	if !strings.Contains(reply, "🔄 Frissítés – Új verzió") ||
		!strings.Contains(reply, "✅ Első pont") {
		t.Fatalf("preview = %s", reply)
	}
	code := extractCode(t, reply)
	// Code in a channel burns it, nothing publishes.
	reply = p.HandleMessage(fbMsg("!fb "+code, "#YnM", 4))
	if !strings.Contains(reply, "privátban") && !strings.Contains(reply, "privately") || *published != 0 {
		t.Fatalf("channel code reply = %s published=%d", reply, *published)
	}
	// Fresh preview, confirm privately (bare DM form is normalized
	// to !fb by dispatch; here canonical form).
	reply = p.HandleMessage(fbMsg("!fb Sima poszt szöveg", "YnM-Beta", 4))
	code = extractCode(t, reply)
	reply = p.HandleMessage(fbMsg("!fb "+code, "YnM-Beta", 4))
	if !strings.Contains(reply, "page_42") || *published != 1 {
		t.Fatalf("confirm reply = %s published=%d", reply, *published)
	}
	// Single use: same code again does nothing.
	reply = p.HandleMessage(fbMsg("!fb "+code, "YnM-Beta", 4))
	if *published != 1 || !strings.Contains(reply, "érvényes") && !strings.Contains(reply, "valid confirmation") {
		t.Fatalf("reuse reply = %s published=%d", reply, *published)
	}
}

func TestFacebookNonOwnerAndNoToken(t *testing.T) {
	p, published := fbTestPlugin(t, true, "token")
	reply := p.HandleMessage(fbMsg("!fb titkos szöveg", "#YnM", 3))
	if !strings.Contains(reply, "owner") || strings.Contains(reply, "titkos") {
		t.Fatalf("non-owner reply = %s", reply)
	}
	if *published != 0 {
		t.Fatal("non-owner must not publish")
	}

	p2, _ := fbTestPlugin(t, false, "")
	reply = p2.HandleMessage(fbMsg("!fb Előnézet szöveg", "#YnM", 4))
	if !strings.Contains(reply, "Előnézet szöveg") ||
		!strings.Contains(reply, "kapcsolva") && !strings.Contains(reply, "disabled") {
		t.Fatalf("disabled preview = %s", reply)
	}
	if p2.confirmer.HasPending() {
		t.Fatal("no code may be issued while disabled")
	}
}

func TestFacebookWhatsAppIdentityBinding(t *testing.T) {
	p, published := fbTestPlugin(t, true, "token")
	msg := fbMsg("!fb WhatsApp poszt", "#Magyar", 4)
	msg.Source = "whatsapp"
	msg.SourceID = "40700000000"
	reply := p.HandleMessage(msg)
	code := extractCode(t, reply)
	// Group confirm burns the code.
	reply = p.HandleMessage(fbMsg("!fb "+code, "#Magyar", 4))
	_ = reply
	// New preview, confirm in WhatsApp DM with same identity.
	reply = p.HandleMessage(msg)
	code = extractCode(t, reply)
	dm := msg
	dm.Channel = ""
	dm.Text = "!fb " + code
	reply = p.HandleMessage(dm)
	if !strings.Contains(reply, "page_42") || *published != 1 {
		t.Fatalf("whatsapp dm confirm = %s published=%d", reply, *published)
	}
}
