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
	"path/filepath"
	"strings"
	"testing"
	"time"

	"git.ynm.hu/markus/YnM-Go/YnMIrC"
)

func testQuotePlugin(t *testing.T) *QuotePlugin {
	t.Helper()
	q, err := NewQuotePlugin(nil, QuoteConfig{
		Channels:  []string{"#Magyar"},
		PostTime:  "07:30",
		Timezone:  "Europe/Bucharest",
		StateFile: filepath.Join(t.TempDir(), "quote_last.txt"),
	})
	if err != nil {
		t.Fatalf("NewQuotePlugin: %v", err)
	}
	return q
}

func TestEmbeddedQuotes500Unique(t *testing.T) {
	q := testQuotePlugin(t)
	if len(q.quotes) != 500 {
		t.Fatalf("idézetek száma = %d, várt 500", len(q.quotes))
	}
	seen := map[string]bool{}
	for _, quote := range q.quotes {
		if seen[strings.ToLower(quote)] {
			t.Fatalf("duplikált idézet: %s", quote)
		}
		seen[strings.ToLower(quote)] = true
	}
}

func TestQuoteRotationNoRepeat500Days(t *testing.T) {
	q := testQuotePlugin(t)
	loc, _ := time.LoadLocation("Europe/Bucharest")
	start := time.Date(2026, 12, 29, 7, 30, 0, 0, loc)
	seen := map[string]int{}
	for i := 0; i < 500; i++ {
		text := q.QuoteForDate(start.AddDate(0, 0, i))
		if prev, dup := seen[text]; dup {
			t.Fatalf("ismétlődő idézet %d napon belül: nap %d és %d: %s", 500, prev, i, text)
		}
		seen[text] = i
	}
	// Determinisztikus: ugyanaz a nap mindig ugyanazt adja (restart után is).
	if q.QuoteForDate(start) != q.QuoteForDate(start) {
		t.Fatal("ugyanaz a nap nem ugyanazt az idézetet adta")
	}
}

type fakeSlaveSender struct {
	targets []DailyQuoteTarget
	sent    []DailyQuoteTarget
	texts   []string
}

func (f *fakeSlaveSender) DailyQuoteTargets() []DailyQuoteTarget { return f.targets }
func (f *fakeSlaveSender) SendSlaveChannel(botName, channel, text string) bool {
	f.sent = append(f.sent, DailyQuoteTarget{BotName: botName, Channel: channel})
	f.texts = append(f.texts, text)
	return true
}

func TestQuoteOnTick0730WindowAndSlave(t *testing.T) {
	q := testQuotePlugin(t)
	loc, _ := time.LoadLocation("Europe/Bucharest")
	fake := &fakeSlaveSender{targets: []DailyQuoteTarget{{BotName: "undernet", Channel: "#pestiek"}}}
	q.SetSlaveSender(fake)

	// 07:29 - még nem esedékes.
	q.nowFunc = func() time.Time { return time.Date(2026, 12, 29, 7, 29, 0, 0, loc) }
	if msgs := q.OnTick(); len(msgs) != 0 {
		t.Fatalf("07:29-kor nem szabad küldeni, jött: %v", msgs)
	}
	// 07:30 - fő csatorna + slave célpont.
	q.nowFunc = func() time.Time { return time.Date(2026, 12, 29, 7, 30, 0, 0, loc) }
	msgs := q.OnTick()
	if len(msgs) != 1 || msgs[0].Channel != "#Magyar" {
		t.Fatalf("07:30 fő csatorna üzenet hibás: %+v", msgs)
	}
	if len(fake.sent) != 1 || fake.sent[0].Channel != "#pestiek" || fake.texts[0] != msgs[0].Text {
		t.Fatalf("slave küldés hibás: %+v %v", fake.sent, fake.texts)
	}
	// Ugyanaznap újra tick: nincs duplikáció.
	if msgs := q.OnTick(); len(msgs) != 0 || len(fake.sent) != 1 {
		t.Fatal("ugyanaznap duplikált küldés történt")
	}
	// Másnap este (ablakon kívül): nem pótolja.
	q.nowFunc = func() time.Time { return time.Date(2026, 12, 30, 19, 0, 0, 0, loc) }
	if msgs := q.OnTick(); len(msgs) != 0 {
		t.Fatal("este nem szabad pótolni a reggeli idézetet")
	}
	// Másnap 07:31 (restart utáni pótlás ablakon belül): küld.
	q.nowFunc = func() time.Time { return time.Date(2026, 12, 31, 7, 31, 0, 0, loc) }
	if msgs := q.OnTick(); len(msgs) != 1 {
		t.Fatal("07:31-kor ablakon belül küldenie kell")
	}
}

func TestQuoteCommand(t *testing.T) {
	q := testQuotePlugin(t)
	loc, _ := time.LoadLocation("Europe/Bucharest")
	q.nowFunc = func() time.Time { return time.Date(2026, 12, 29, 12, 0, 0, 0, loc) }
	got := q.HandleMessage(YnMIrC.Message{Text: "!quote"})
	want := q.QuoteForDate(time.Date(2026, 12, 29, 12, 0, 0, 0, loc))
	if got != want {
		t.Fatalf("!quote = %q, várt %q", got, want)
	}
	if q.HandleMessage(YnMIrC.Message{Text: "!mas"}) != "" {
		t.Fatal("idegen parancsra nem szabad válaszolni")
	}
}
