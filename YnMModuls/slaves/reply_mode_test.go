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
