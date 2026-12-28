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
