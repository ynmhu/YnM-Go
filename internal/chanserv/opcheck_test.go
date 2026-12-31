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

package chanserv

import (
	"testing"
	"time"
)

func TestOpCheckQueriesPerNetwork(t *testing.T) {
	cases := map[Kind][]string{
		KindErgo:     {"INFO #YnM-Go", "AMODE #YnM-Go"},
		KindAtheme:   {"INFO #YnM-Go", "FLAGS #YnM-Go"},
		KindAnope:    {"INFO #YnM-Go", "ACCESS #YnM-Go LIST"},
		KindUndernet: {"CHANINFO #YnM-Go", "ACCESS #YnM-Go ynmuser"},
		KindGeneric:  {"INFO #YnM-Go", "ACCESS #YnM-Go LIST"},
	}
	for kind, want := range cases {
		got := OpCheckQueries(kind, "#YnM-Go", "ynmuser")
		if len(got) != len(want) {
			t.Fatalf("%s queries = %v want %v", kind, got, want)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Errorf("%s query[%d] = %q want %q", kind, i, got[i], want[i])
			}
		}
	}
	if KindUndernet.ServiceNick() != "X" || KindErgo.ServiceNick() != "ChanServ" {
		t.Error("service nick per network")
	}
}

func TestParseOpRegain(t *testing.T) {
	ids := []string{"YnM-Muse", "YnM-Beta", "ynmuser"}
	yes := []struct {
		kind  Kind
		lines []string
	}{
		{KindErgo, []string{"Information on #YnM-Go:", "Founder: YnM-Beta"}},
		{KindErgo, []string{"YnM-Beta +o"}},
		{KindAtheme, []string{"Founder    : YnM-Go", "YnM-Beta +AFORiorstv"}},
		{KindAtheme, []string{"YnM-Muse +O"}},
		{KindAnope, []string{"Founder: YnM-Beta"}},
		{KindAnope, []string{"1  YnM-Beta  10  SOP"}},
		{KindAnope, []string{"2  YnM-Muse  5  AOP"}},
		{KindUndernet, []string{"ACCESS #YnM-Go ynmuser 500"}},
		{KindUndernet, []string{"ynmuser 100"}},
		{KindGeneric, []string{"You are the founder of #YnM-Go"}},
	}
	for _, c := range yes {
		if !ParseOpRegain(c.kind, c.lines, ids) {
			t.Errorf("%s %q: want regain", c.kind, c.lines)
		}
	}
	no := []struct {
		kind  Kind
		lines []string
	}{
		{KindErgo, []string{"Channel #YnM-Go is not registered"}},
		{KindErgo, []string{"Founder: markus", "ML +o"}},
		{KindAtheme, []string{"Founder    : markus", "YnM-Beta +v"}},
		{KindAnope, []string{"Founder: markus", "1  YnM-Beta  3  HOP"}},
		{KindUndernet, []string{"ynmuser 50"}},
		{KindGeneric, nil},
		{KindErgo, []string{"YnM-Beta2 +o"}}, // other account, prefix only
	}
	for _, c := range no {
		if ParseOpRegain(c.kind, c.lines, ids) {
			t.Errorf("%s %q: want no regain", c.kind, c.lines)
		}
	}
}

func TestExpectOpCheckCollectAndTimeout(t *testing.T) {
	done := make(chan bool, 1)
	ExpectOpCheck("test-main", KindErgo, "#YnM-Go",
		[]string{"YnM-Beta"}, 5*time.Second, func(b bool) { done <- b })
	if !CollectReply("test-main", "ChanServ", "Founder: YnM-Beta", time.Now()) {
		t.Fatal("service line not consumed by op check")
	}
	select {
	case b := <-done:
		if !b {
			t.Fatal("founder reply must allow cycle")
		}
	case <-time.After(4 * time.Second):
		t.Fatal("op check callback timeout")
	}

	done2 := make(chan bool, 1)
	ExpectOpCheck("test-none", KindErgo, "#YnM-Go",
		[]string{"YnM-Beta"}, 300*time.Millisecond, func(b bool) { done2 <- b })
	select {
	case b := <-done2:
		if b {
			t.Fatal("no service answer must deny sole-op cycle")
		}
	case <-time.After(4 * time.Second):
		t.Fatal("op check timeout callback missing")
	}
}
