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

func TestNormalizeReplyMode(t *testing.T) {
	cases := map[string]string{
		"private":  ReplyModePrivate,
		" PRIVÁT ": ReplyModePrivate,
		"notice":   ReplyModeNotice,
		"channel":  ReplyModeChannel,
		"csatorna": ReplyModeChannel,
		"":         "",
		"bogus":    "",
	}
	for in, want := range cases {
		if got := NormalizeReplyMode(in); got != want {
			t.Fatalf("NormalizeReplyMode(%q) = %q, want %q", in, got, want)
		}
	}
	if got := ReplyModeOrDefault("bogus"); got != DefaultReplyMode {
		t.Fatalf("default = %q", got)
	}
}

func TestReplyRouteCapturesDirectAndRawSends(t *testing.T) {
	client := &Client{}
	var got []string
	handle := client.RegisterReplyRoute([]string{"Markus", "#YnM"}, time.Minute,
		func(target, text string, notice bool) bool {
			got = append(got, target+"|"+text)
			return true
		})
	defer handle.Cancel()

	client.SendMessage("#YnM", "direct")
	client.SendNotice("Markus", "notice")
	if err := client.SendRaw("PRIVMSG Markus :raw"); err != nil {
		t.Fatal(err)
	}
	// Other targets are not captured (no connection, so they just fail
	// silently in sendRawDirect).
	client.SendMessage("#Other", "not captured")

	want := []string{"#YnM|direct", "Markus|notice", "Markus|raw"}
	if len(got) != len(want) {
		t.Fatalf("captured %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("captured %v, want %v", got, want)
		}
	}
}

// Forum plugin sends via raw PRIVMSG; bot channel lines must still
// mirror to WhatsApp (Markus, 2026-12-31). Private raw lines and
// NoRelay transport lines must not.
func TestSendRawChannelFiresOutgoingHook(t *testing.T) {
	client := &Client{}
	got := make(chan string, 10)
	client.OnOutgoingChannelMessage = func(channel, text string) {
		got <- channel + "|" + text
	}
	_ = client.SendRaw("PRIVMSG #Magyar :forum hir")
	_ = client.SendRaw("PRIVMSG Markus :titkos")
	_ = client.SendRaw("NOTICE #Magyar :kozlemeny")
	client.SendMessageDirectNoRelay("#Magyar", "relay be")
	want := map[string]bool{"#Magyar|forum hir": true, "#Magyar|kozlemeny": true}
	for len(want) > 0 {
		select {
		case v := <-got:
			if !want[v] {
				t.Fatalf("unexpected hook %q (private/NoRelay leaked?)", v)
			}
			delete(want, v)
		case <-time.After(2 * time.Second):
			t.Fatalf("missing hooks: %v", want)
		}
	}
	select {
	case v := <-got:
		t.Fatalf("extra hook fired (private/NoRelay leaked): %q", v)
	case <-time.After(200 * time.Millisecond):
	}
}
