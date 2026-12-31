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

package ynm

import (
	"strings"
	"testing"
)

func TestParseKumaStatusLatestHeartbeat(t *testing.T) {
	page := []byte(`{"publicGroupList":[{"name":"YnM","monitorList":[{"id":1,"name":"ynm.hu","type":"http"},{"id":9,"name":"IRC (belső) :6697","type":"port"}]}]}`)
	beats := []byte(`{"heartbeatList":{"1":[{"status":1,"time":"2026-12-28 05:00:00","msg":"","ping":10},{"status":0,"time":"2026-12-28 05:01:00","msg":"Request failed with status code 502","ping":null}],"9":[{"status":1,"time":"2026-12-28 05:01:00","msg":"","ping":1}]}}`)
	monitors, err := parseKumaStatus(page, beats)
	if err != nil {
		t.Fatal(err)
	}
	if len(monitors) != 2 || monitors[0].Heartbeat.Status != kumaStatusDown {
		t.Fatalf("váratlan monitorok: %+v", monitors)
	}
	res := kumaResultToUptime(monitors[0])
	if res.Up || !strings.Contains(res.Detail, "Indok: Request failed with status code 502") {
		t.Fatalf("offline indok hiányzik: %+v", res)
	}
}

func TestApplyKumaHeartbeatTransitionAndSpamProtection(t *testing.T) {
	st := &kumaMonitorState{}
	up := kumaMonitorResult{ID: 1, Name: "ynm.hu", Heartbeat: kumaHeartbeat{Status: kumaStatusUp, Time: "t1"}}
	if a := applyKumaHeartbeat(st, up, true); a != "" {
		t.Fatalf("baseline nem riaszthat: %q", a)
	}
	down := kumaMonitorResult{ID: 1, Name: "ynm.hu", Heartbeat: kumaHeartbeat{Status: kumaStatusDown, Time: "t2", Msg: "connect ECONNREFUSED"}}
	if a := applyKumaHeartbeat(st, down, false); a != "" {
		t.Fatalf("első offline heartbeat még nem riaszt: %q", a)
	}
	down.Heartbeat.Time = "t3"
	a := applyKumaHeartbeat(st, down, false)
	if !strings.Contains(a, "🔴") || !strings.Contains(a, "offline") || !strings.Contains(a, "Indok: connect ECONNREFUSED") {
		t.Fatalf("második offline heartbeat indokkal riaszt: %q", a)
	}
	if a := applyKumaHeartbeat(st, down, false); a != "" {
		t.Fatalf("ugyanaz a heartbeat nem spam-elhet: %q", a)
	}
	down.Heartbeat.Time = "t4"
	if a := applyKumaHeartbeat(st, down, false); a != "" {
		t.Fatalf("tartós offline nem spam-elhet: %q", a)
	}
	up.Heartbeat.Time = "t5"
	ping := 42.0
	up.Heartbeat.Ping = &ping
	if a := applyKumaHeartbeat(st, up, false); !strings.Contains(a, "🟢") || !strings.Contains(a, "újra elérhető") {
		t.Fatalf("helyreállás riasztás kell: %q", a)
	}
	up.Heartbeat.Time = "t6"
	if a := applyKumaHeartbeat(st, up, false); a != "" {
		t.Fatalf("stabil up nem riaszthat: %q", a)
	}
}

func TestApplyKumaHeartbeatBaselineDownAlertsOnNext(t *testing.T) {
	st := &kumaMonitorState{}
	down := kumaMonitorResult{ID: 2, Name: "git.ynm.hu", Heartbeat: kumaHeartbeat{Status: kumaStatusDown, Time: "t1", Msg: "timeout"}}
	if a := applyKumaHeartbeat(st, down, true); a != "" {
		t.Fatalf("baseline offline nem riaszthat azonnal: %q", a)
	}
	down.Heartbeat.Time = "t2"
	if a := applyKumaHeartbeat(st, down, false); !strings.Contains(a, "Indok: timeout") {
		t.Fatalf("következő offline heartbeat riaszt: %q", a)
	}
}
