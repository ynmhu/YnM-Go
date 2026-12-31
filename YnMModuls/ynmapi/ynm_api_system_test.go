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

package ynmapi

import (
	"testing"
	"time"
)

const testSSOutput = `State Recv-Q Send-Q Local Address:Port Peer Address:Port Process
ESTAB 0 0 192.168.0.155:34796 162.159.135.234:443 users:(("YnM-Go",pid=100,fd=14))
	 cubic bytes_sent:2000 bytes_acked:2001 bytes_received:9000 segs_out:13
ESTAB 0 0 192.168.0.155:34282 192.168.0.170:8989 users:(("YnM-Go",pid=100,fd=89))
	 cubic bytes_sent:300 bytes_received:2000 segs_out:8
ESTAB 0 0 192.168.0.155:40000 203.0.113.10:6697 users:(("slave",pid=101,fd=9))
	 cubic bytes_sent:500 bytes_received:1500 segs_out:5
ESTAB 0 0 192.168.0.155:50000 198.51.100.7:443 users:(("other",pid=999,fd=3))
	 cubic bytes_sent:7777 bytes_received:8888 segs_out:5
`

func testExeOf(pid int) string {
	switch pid {
	case 100:
		return "/home/ynm/YnM-Go/YnM-Go"
	case 101:
		return "/home/ynm/YnM-Go/YnMModuls/slaves/slave"
	default:
		return "/usr/bin/other"
	}
}

func TestParseBotSockets(t *testing.T) {
	sockets := parseBotSockets([]byte(testSSOutput), "/home/ynm/YnM-Go", testExeOf)
	if len(sockets) != 3 {
		t.Fatalf("expected 3 bot sockets, got %d: %+v", len(sockets), sockets)
	}
	var internetRx, internetTx, localRx, localTx uint64
	for _, s := range sockets {
		if s.internet {
			internetRx += s.rx
			internetTx += s.tx
		} else {
			localRx += s.rx
			localTx += s.tx
		}
	}
	if internetRx != 10500 || internetTx != 2500 {
		t.Fatalf("internet rx/tx = %d/%d, want 10500/2500", internetRx, internetTx)
	}
	if localRx != 2000 || localTx != 300 {
		t.Fatalf("local rx/tx = %d/%d, want 2000/300", localRx, localTx)
	}
}

func TestBotNetAccumulation(t *testing.T) {
	var state botNetState
	now := time.Unix(1000, 0)
	state.apply(parseBotSockets([]byte(testSSOutput), "/home/ynm/YnM-Go", testExeOf), now)
	snap := state.snapshot()
	if snap.internetRx != 10500 || snap.internetTx != 2500 || snap.sockets != 3 {
		t.Fatalf("first snapshot %+v", snap)
	}
	// Second sample 5s later: first socket grew, local socket closed,
	// slave socket unchanged. Closed socket traffic must stay counted.
	second := `State Recv-Q Send-Q Local Address:Port Peer Address:Port Process
ESTAB 0 0 192.168.0.155:34796 162.159.135.234:443 users:(("YnM-Go",pid=100,fd=14))
	 cubic bytes_sent:3000 bytes_received:14000 segs_out:20
ESTAB 0 0 192.168.0.155:40000 203.0.113.10:6697 users:(("slave",pid=101,fd=9))
	 cubic bytes_sent:500 bytes_received:1500 segs_out:5
`
	state.apply(parseBotSockets([]byte(second), "/home/ynm/YnM-Go", testExeOf), now.Add(5*time.Second))
	snap = state.snapshot()
	if snap.internetRx != 15500 || snap.internetTx != 3500 {
		t.Fatalf("accumulated internet rx/tx = %d/%d, want 15500/3500", snap.internetRx, snap.internetTx)
	}
	if snap.localRx != 2000 || snap.localTx != 300 {
		t.Fatalf("local after close rx/tx = %d/%d, want 2000/300", snap.localRx, snap.localTx)
	}
	if snap.rxBps != 1000 || snap.txBps != 200 {
		t.Fatalf("rates rx/tx = %v/%v, want 1000/200", snap.rxBps, snap.txBps)
	}
	if snap.sockets != 2 {
		t.Fatalf("sockets = %d, want 2", snap.sockets)
	}
}
