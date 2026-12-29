package YnM

import "testing"

func TestIsYnmInfoCommandSensitive(t *testing.T) {
	for _, text := range []string{"!ynm info", "!ynm info Iza", ".ynm INFO"} {
		if !isYnmInfoCommand(text) || !isSensitiveReplyCommand(text) {
			t.Errorf("%q must be a sensitive ynm info command", text)
		}
	}
	for _, text := range []string{"!ynm", "!ynm channels", "!uptime"} {
		if isYnmInfoCommand(text) {
			t.Errorf("%q must not be ynm info", text)
		}
	}
	if !isSensitiveReplyCommand("!számlák") {
		t.Error("bills must stay private")
	}
	if !isSensitiveReplyCommand("!join list") {
		t.Error("join requests (phone/answer data) must stay private")
	}
}

// Márkus (2026-12-29): !ynm info answers privately on WhatsApp, but
// on IRC it follows !reply — channel mode answers in the room. The
// other sensitive commands stay private on both.
func TestResolveReplyModeSourceDependent(t *testing.T) {
	cases := []struct {
		source, text, profile, want string
	}{
		{"whatsapp", "!ynm info Betti", "channel", "private"},
		{"whatsapp", "!ynm info Betti", "private", "private"},
		{"whatsapp", "!számlák", "channel", "private"},
		{"whatsapp", "!quote", "private", "channel"},
		{"", "!ynm info Markus", "channel", "channel"},
		{"", "!ynm info Markus", "notice", "notice"},
		{"", "!ynm info Markus", "private", "private"},
		{"", "!ynm info Markus", "", "private"},
		{"", "!számlák", "channel", "private"},
		{"", "!join list", "channel", "private"},
		{"", "!add vip X +123", "channel", "private"},
		{"", "!quote", "channel", "channel"},
	}
	for _, tc := range cases {
		if got := resolveReplyMode(tc.source, tc.text, tc.profile); got != tc.want {
			t.Errorf("resolveReplyMode(%q, %q, %q) = %q, want %q",
				tc.source, tc.text, tc.profile, got, tc.want)
		}
	}
}
