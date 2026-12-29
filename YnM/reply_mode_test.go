package YnM

import "testing"

func TestIsYnmInfoCommandPrivate(t *testing.T) {
	for _, text := range []string{"!ynm info", "!ynm info Iza", ".ynm INFO"} {
		if !isYnmInfoCommand(text) || !isPrivateReplyCommand(text) {
			t.Errorf("%q must be a private-reply ynm info command", text)
		}
	}
	for _, text := range []string{"!ynm", "!ynm channels", "!uptime"} {
		if isYnmInfoCommand(text) {
			t.Errorf("%q must not be ynm info", text)
		}
	}
	if !isPrivateReplyCommand("!számlák") {
		t.Error("bills must stay private")
	}
	if !isPrivateReplyCommand("!join list") {
		t.Error("join requests (phone/answer data) must stay private")
	}
}
