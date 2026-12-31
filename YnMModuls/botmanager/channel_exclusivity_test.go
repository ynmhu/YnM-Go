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

import "testing"

func exclSlave(server, console string, channels ...string) SlaveConfig {
	cfg := SlaveConfig{Server: server, ConsoleChannel: console}
	for _, ch := range channels {
		cfg.Channels = append(cfg.Channels, ChannelConfig{Name: ch})
	}
	return cfg
}

func TestChannelConflictsMainVsSlave(t *testing.T) {
	slave := exclSlave("192.0.2.10", "#Slave-Console", "#YnM", "#Teszt")
	conflicts := channelConflictsFor("YnM-Slave", slave, map[string]SlaveConfig{},
		"192.0.2.10", []string{"#Magyar", "#YnM"})
	if len(conflicts) != 1 {
		t.Fatalf("expected 1 main-vs-slave conflict, got %v", conflicts)
	}
}

func TestChannelConflictsDifferentServerOK(t *testing.T) {
	// Ugyanaz a csatornanév másik hálózaton nem ütközés.
	slave := exclSlave("irc.example.net", "#YnM", "#Magyar")
	conflicts := channelConflictsFor("libera-slave", slave, map[string]SlaveConfig{},
		"192.0.2.10", []string{"#Magyar", "#YnM"})
	if len(conflicts) != 0 {
		t.Fatalf("expected no conflict on different server, got %v", conflicts)
	}
}

func TestChannelConflictsSlaveVsSlave(t *testing.T) {
	a := exclSlave("irc.example.net", "#A-Console", "#Kozos")
	b := exclSlave("irc.example.net", "#B-Console", "#kozos")
	slaves := map[string]SlaveConfig{"a-slave": a, "b-slave": b}
	if c := channelConflictsFor("b-slave", b, slaves, "", nil); len(c) != 1 {
		t.Fatalf("expected 1 slave-vs-slave conflict, got %v", c)
	}
}

func TestChannelConflictsConsoleCounts(t *testing.T) {
	// Console csatorna is foglalt: slave console == fő bot szobája.
	slave := exclSlave("192.0.2.10", "#YnM")
	conflicts := channelConflictsFor("s", slave, nil, "192.0.2.10", []string{"#YnM"})
	if len(conflicts) != 1 {
		t.Fatalf("expected console conflict, got %v", conflicts)
	}
}

func TestChannelConflictsDisabledIgnored(t *testing.T) {
	off := false
	slave := exclSlave("192.0.2.10", "#YnM")
	slave.Enabled = &off
	if c := channelConflictsFor("s", slave, nil, "192.0.2.10", []string{"#YnM"}); len(c) != 0 {
		t.Fatalf("disabled slave must not conflict, got %v", c)
	}
	// Kikapcsolt csatorna sem foglal.
	slave2 := SlaveConfig{Server: "192.0.2.10", ConsoleChannel: "#S-Console",
		Channels: []ChannelConfig{{Name: "#YnM", Enabled: &off}}}
	if c := channelConflictsFor("s", slave2, nil, "192.0.2.10", []string{"#YnM"}); len(c) != 0 {
		t.Fatalf("disabled channel must not conflict, got %v", c)
	}
}

func TestSlaveDispatchBlockedSlaveVsSlave(t *testing.T) {
	bm := &BotManagerPlugin{config: &SlavesConfig{Slaves: map[string]SlaveConfig{
		"a-slave": exclSlave("irc.example.net", "#A-Console", "#Kozos"),
		"b-slave": exclSlave("irc.example.net", "#B-Console", "#Kozos"),
	}}}
	if bm.slaveDispatchBlocked("a-slave", "#Kozos") {
		t.Fatal("primary slave must not be blocked")
	}
	if !bm.slaveDispatchBlocked("b-slave", "#Kozos") {
		t.Fatal("second slave in same channel must be blocked")
	}
	if bm.slaveDispatchBlocked("b-slave", "Markus") {
		t.Fatal("private messages must not be blocked")
	}
}
