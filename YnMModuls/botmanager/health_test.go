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
	"bufio"
	"net"
	"strings"
	"testing"
	"time"
)

// Health check must ping, never read: reading from the slave conn
// killed the live connection every 5 minutes.
func TestHealthCheckPingsWithoutClosing(t *testing.T) {
	master, slave := net.Pipe()
	defer slave.Close()
	bm := &BotManagerPlugin{slaves: map[string]*ManagedSlave{
		"YnM-Slave": {Name: "YnM-Slave", Conn: master, LastSeen: time.Now()},
	}}
	done := make(chan string, 1)
	go func() {
		line, _ := bufio.NewReader(slave).ReadString(10)
		done <- line
	}()
	bm.performHealthCheck()
	select {
	case line := <-done:
		if !strings.Contains(line, "\"type\":\"ping\"") {
			t.Fatalf("expected ping, got %q", line)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no ping received")
	}
	if bm.slaves["YnM-Slave"].Conn == nil {
		t.Fatal("health check closed a live connection")
	}
}

func TestHealthCheckDropsStaleSlave(t *testing.T) {
	master, slave := net.Pipe()
	defer slave.Close()
	bm := &BotManagerPlugin{slaves: map[string]*ManagedSlave{
		"YnM-Slave": {Name: "YnM-Slave", Conn: master, LastSeen: time.Now().Add(-10 * time.Minute)},
	}}
	bm.performHealthCheck()
	if bm.slaves["YnM-Slave"].Conn != nil {
		t.Fatal("stale connection not dropped")
	}
}

func TestDerivedSlaveStatusRealIRC(t *testing.T) {
	master, slave := net.Pipe()
	defer slave.Close()
	defer master.Close()
	if got := derivedSlaveStatus(&ManagedSlave{Conn: master, LastSeen: time.Now()}); got != "irc_offline" {
		t.Fatalf("TCP without IRC registration must not be running, got %s", got)
	}
	if got := derivedSlaveStatus(&ManagedSlave{Conn: master, LastSeen: time.Now(), IRCConnected: true}); got != "running" {
		t.Fatalf("registered IRC must be running, got %s", got)
	}
	if got := derivedSlaveStatus(&ManagedSlave{Conn: master, LastSeen: time.Now().Add(-10 * time.Minute), IRCConnected: true}); got != "offline" {
		t.Fatalf("stale slave must be offline, got %s", got)
	}
	if got := derivedSlaveStatus(&ManagedSlave{LastSeen: time.Now(), IRCConnected: true}); got != "offline" {
		t.Fatalf("no socket must be offline, got %s", got)
	}
}
