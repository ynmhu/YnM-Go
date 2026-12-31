package ynm

import "testing"

// Markus 2026-12-31 strict source routing: IRC origin -> IRC
// only; WhatsApp origin -> WhatsApp (YnM-Muse) only, no IRC
// [Muse] line; missing/unknown/both -> IRC only, no cross-post.
func TestClaudeReplySourceRoute(t *testing.T) {
	for src, want := range map[string][2]bool{
		"": {true, false}, "irc": {true, false}, "IRC": {true, false},
		"unknown": {true, false}, "both": {true, false},
		"whatsapp": {false, true}, "wa": {false, true}, " WhatsApp ": {false, true},
	} {
		irc, wa := claudeReplyRoute(map[string]interface{}{"Source": src})
		if irc != want[0] || wa != want[1] {
			t.Fatalf("Source=%q got irc=%v wa=%v want %v", src, irc, wa, want)
		}
	}
	if irc, wa := claudeReplyRoute(map[string]interface{}{}); !irc || wa {
		t.Fatal("missing Source must be IRC-only")
	}
}
