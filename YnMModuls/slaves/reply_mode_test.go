package main

import "testing"

func TestSlaveReplyModes(t *testing.T) {
	cases := []struct {
		mode    string
		channel string
		want    string
	}{
		{"private", "#YnM", "PRIVMSG Markus :help line"},
		{"notice", "#YnM", "NOTICE Markus :help line"},
		{"channel", "#YnM", "PRIVMSG #YnM :help line"},
		{"", "#YnM", "PRIVMSG Markus :help line"},             // default private
		{"channel", "YnM-Slave", "PRIVMSG Markus :help line"}, // private chat fallback
	}
	for _, tc := range cases {
		var sent []string
		sb := NewSlaveBot(SlaveConfig{Name: "YnM-Slave", Nickname: "YnM-Slave"}, "/tmp/nonexistent.sock")
		sb.sendRawOverride = func(line string) error {
			sent = append(sent, line)
			return nil
		}
		sb.processMasterMessage(MasterMessage{
			Type: "reply", Channel: tc.channel, User: "Markus",
			Reply: "help line", ReplyMode: tc.mode,
		})
		if len(sent) != 1 || sent[0] != tc.want {
			t.Fatalf("mode %q channel %q: sent %v, want %q", tc.mode, tc.channel, sent, tc.want)
		}
	}
}
