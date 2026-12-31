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

import "testing"

// Owner !msg from WhatsApp must never be relayed to IRC; the
// !join #channel form is the main-bot IRC join, distinct from the
// WhatsApp join-request form.
func TestMsgAndJoinChannelForms(t *testing.T) {
	for _, in := range []string{"!msg Lajos Hello", "-msg Lajos Hello", ".msg Lajos Hello", "YnM-Go msg Lajos Hello", "YnM-Beta: !msg Lajos Hello"} {
		if !isMsgCommandText(in) {
			t.Errorf("isMsgCommandText(%q) = false", in)
		}
		if waCommandName(in) != "msg" {
			t.Errorf("waCommandName(%q) = %q", in, waCommandName(in))
		}
	}
	if isMsgCommandText("msg Lajos Hello") {
		t.Error("bare msg in a group is chat, not a command")
	}
	if waCommandName("msg Lajos Hello") != "msg" {
		t.Error("bare msg in DM must resolve for the DM route")
	}
	for _, in := range []string{"!join #szoba", "!join #szoba kulcs", "YnM-Go join #szoba"} {
		if !isJoinChannelCommandText(in) {
			t.Errorf("isJoinChannelCommandText(%q) = false", in)
		}
	}
	for _, in := range []string{"!join list", "!join approve 3", "!join status", "!join"} {
		if isJoinChannelCommandText(in) {
			t.Errorf("isJoinChannelCommandText(%q) = true, want WhatsApp form", in)
		}
	}
	if !directReplyCommands["msg"] {
		t.Error("msg reply must go as WhatsApp DM, not into the group")
	}
}
