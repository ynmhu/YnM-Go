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
