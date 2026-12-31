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

package botmanager

import (
	"strings"
	"testing"
)

func TestPlanChannelSyncJoinPartConsoleProtected(t *testing.T) {
	off := false
	oldCfg := SlaveConfig{ConsoleChannel: "#Console", Channels: []ChannelConfig{{Name: "#Keep"}, {Name: "#Remove"}, {Name: "#Console"}}}
	newCfg := SlaveConfig{ConsoleChannel: "#Console", Channels: []ChannelConfig{{Name: "#Keep"}, {Name: "#Add", Key: "secret-key"}, {Name: "#Remove", Enabled: &off}}}
	plan := planChannelSync(oldCfg, newCfg)
	if len(plan.Joins) != 1 || plan.Joins[0].Name != "#Add" || plan.Joins[0].Key != "secret-key" {
		t.Fatalf("joins=%+v", plan.Joins)
	}
	if len(plan.Parts) != 1 || plan.Parts[0] != "#Remove" {
		t.Fatalf("parts=%+v", plan.Parts)
	}
}

func TestDiffSlaveEditDebugSafeAndRestart(t *testing.T) {
	oldCfg := SlaveConfig{Server: "irc.example", Port: 6667, Nickname: "Old", ConsoleChannel: "#OldConsole", SASLPass: "old-secret", Plugins: map[string]bool{"xp": false}, Channels: []ChannelConfig{{Name: "#Old", Key: "old-key"}}}
	newCfg := SlaveConfig{Server: "irc2.example", Port: 6697, Nickname: "New", ConsoleChannel: "#NewConsole", SASLPass: "new-secret", Plugins: map[string]bool{"xp": true}, Channels: []ChannelConfig{{Name: "#New", Key: "new-key"}}}
	summary := diffSlaveEdit(oldCfg, newCfg, true)
	joined := strings.Join(summary.Changes, ";")
	for _, secret := range []string{"old-secret", "new-secret", "old-key", "new-key"} {
		if strings.Contains(joined, secret) {
			t.Fatalf("secret leaked in changes: %s", joined)
		}
	}
	if !summary.RestartRequired {
		t.Fatal("restart should be required")
	}
	for _, want := range []string{"plugin xp: ki -> be", "csatorna join: #New", "csatorna part: #Old", "console: #OldConsole -> #NewConsole", "sasl_pass: megváltozott"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("missing %q in %s", want, joined)
		}
	}
}
