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

package YnMIrC

import (
	"fmt"
	"testing"
	"time"

	"git.ynm.hu/markus/YnM-Go/YnMConfig"
)

func newHistoryTestClient() (*Client, *[]Message) {
	got := &[]Message{}
	c := &Client{
		config:          &YnMConfig.Config{Server: "irc.test", NickName: "YnM-Beta"},
		nick:            "YnM-Beta",
		channels:        make(map[string]*Channel),
		activeBatches:   make(map[string]string),
		channelJoinedAt: make(map[string]time.Time),
		connectedAt:     time.Now().Add(-time.Minute),
	}
	c.OnMessage = func(m Message) { *got = append(*got, m) }
	return c, got
}

// Ergo autoreplay: CHATHISTORY batch-ben érkező régi "!kapu nyit"
// nem juthat el a pluginokig/parancsfeldolgozásig.
func TestHistoryBatchKapuIgnored(t *testing.T) {
	c, got := newHistoryTestClient()
	c.channelJoinedAt["#csalad"] = time.Now()
	now := time.Now()
	c.handleRawMessage(":irc.ynm.hu BATCH +abc123 chathistory #Csalad", now)
	old := now.Add(-time.Hour).UTC().Format(time.RFC3339Nano)
	c.handleRawMessage(fmt.Sprintf("@batch=abc123;time=%s :ML!~o@markus.ynm.hu PRIVMSG #Csalad :!kapu nyit", old), now)
	c.handleRawMessage(":irc.ynm.hu BATCH -abc123", now)
	if len(*got) != 0 {
		t.Fatalf("history kapu parancs átjutott: %+v", *got)
	}
}

// Élő üzenet server-time taggel, belépés után: át kell jutnia.
func TestLiveMessageWithServerTimePasses(t *testing.T) {
	c, got := newHistoryTestClient()
	c.channelJoinedAt["#csalad"] = time.Now().Add(-time.Minute)
	now := time.Now()
	ts := now.UTC().Format(time.RFC3339Nano)
	c.handleRawMessage(fmt.Sprintf("@time=%s :ML!~o@markus.ynm.hu PRIVMSG #Csalad :!kapu nyit", ts), now)
	if len(*got) != 1 || (*got)[0].Text != "!kapu nyit" || (*got)[0].Replay {
		t.Fatalf("élő üzenet nem jutott át rendesen: %+v", *got)
	}
}

// Régi server-time batch nélkül is history.
func TestOldServerTimeIgnored(t *testing.T) {
	c, got := newHistoryTestClient()
	c.channelJoinedAt["#csalad"] = time.Now()
	now := time.Now()
	old := now.Add(-30 * time.Minute).UTC().Format(time.RFC3339Nano)
	c.handleRawMessage(fmt.Sprintf("@time=%s :ML!~o@markus.ynm.hu PRIVMSG #Csalad :!kapu nyit", old), now)
	if len(*got) != 0 {
		t.Fatalf("régi server-time üzenet átjutott: %+v", *got)
	}
}

// Tag nélküli szerver: belépés utáni védőablakban a parancs history,
// ablak után élő parancs átjut, sima csevegés ablakban is átjut.
func TestNoTagJoinGraceWindow(t *testing.T) {
	c, got := newHistoryTestClient()
	c.channelJoinedAt["#csalad"] = time.Now()
	now := time.Now()
	c.handleRawMessage(":ML!~o@markus.ynm.hu PRIVMSG #Csalad :!kapu nyit", now)
	c.handleRawMessage(":ML!~o@markus.ynm.hu PRIVMSG #Csalad :sziasztok", now)
	if len(*got) != 1 || (*got)[0].Text != "sziasztok" {
		t.Fatalf("védőablak hibás: %+v", *got)
	}
	c.channelJoinedAt["#csalad"] = now.Add(-time.Minute)
	c.handleRawMessage(":ML!~o@markus.ynm.hu PRIVMSG #Csalad :!kapu nyit", now)
	if len(*got) != 2 {
		t.Fatalf("ablak utáni élő parancs nem jutott át: %+v", *got)
	}
}

func TestParseIRCTags(t *testing.T) {
	tags, rest := parseIRCTags(`@batch=abc;time=2026-12-28T16:12:58.000Z;label=a\:b\sc :nick!u@h PRIVMSG #x :hi`)
	if tags["batch"] != "abc" || tags["label"] != "a;b c" {
		t.Fatalf("tag parse hibás: %v", tags)
	}
	if rest != ":nick!u@h PRIVMSG #x :hi" {
		t.Fatalf("rest hibás: %q", rest)
	}
	if _, rest := parseIRCTags(":nick!u@h PRIVMSG #x :hi"); rest != ":nick!u@h PRIVMSG #x :hi" {
		t.Fatalf("tag nélküli rest hibás: %q", rest)
	}
}
