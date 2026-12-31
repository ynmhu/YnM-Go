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

package YnMCmd

import (
	"strings"
	"testing"
	"time"

	"git.ynm.hu/markus/YnM-Go/YnMConfig"
)

func TestConsoleTopicFormat(t *testing.T) {
	p := &TopicUpdaterPlugin{
		cfg:            &YnMConfig.Config{ConsoleChannel: "#YnM"},
		startTime:      time.Now().Add(-65 * time.Minute),
		updateInterval: 12 * time.Hour,
		isOp:           map[string]bool{},
	}
	topic := p.generateTopic()
	for _, want := range []string{"🤖 For request owner type !help |", "Uptime:", "1h 5m", "Update Every:", "12h", "Version:", "🤖 (YnM-Go v", "Web:", "https://ynm-go.ynm.hu"} {
		if !strings.Contains(topic, want) {
			t.Errorf("topicból hiányzik %q: %q", want, topic)
		}
	}
	if strings.Contains(topic, "or type !help") {
		t.Errorf("topic nem tartalmazhatja az or type szoveget: %q", topic)
	}
	if strings.Contains(topic, "uptime.ynm.hu") {
		t.Errorf("topic nem tartalmazhatja az uptime.ynm.hu címet: %q", topic)
	}
}

func TestFormatUptimeShort(t *testing.T) {
	p := &TopicUpdaterPlugin{startTime: time.Now().Add(-90 * time.Second)}
	if got := p.formatUptime(); got != "1m" {
		t.Errorf("90s uptime = %q, várt 1m", got)
	}
}

func TestConsoleTopicWebURL(t *testing.T) {
	mk := func(web string) string {
		p := &TopicUpdaterPlugin{
			cfg:            &YnMConfig.Config{ConsoleChannel: "#YnM", WebURL: web},
			startTime:      time.Now().Add(-65 * time.Minute),
			updateInterval: 12 * time.Hour,
			isOp:           map[string]bool{},
		}
		return p.generateTopic()
	}
	if topic := mk("https://bot.example.com"); !strings.Contains(topic, "https://bot.example.com") || !strings.Contains(topic, "🤖 (YnM-Go v") || !strings.Contains(topic, "1h 5m") {
		t.Errorf("saját domain topic hibás: %q", topic)
	}
	for _, bad := range []string{"", "nem-link", "ftp://example.com", "https://", "https://ynm go.hu"} {
		if topic := mk(bad); !strings.Contains(topic, "https://ynm-go.ynm.hu") {
			t.Errorf("érvénytelen WebURL %q nem esett vissza alapértelmezettra: %q", bad, topic)
		}
	}
}

func TestTopicDedupeNormalizeUptimeOnly(t *testing.T) {
	mk := func(up time.Duration) string {
		p := &TopicUpdaterPlugin{
			cfg:            &YnMConfig.Config{ConsoleChannel: "#YnM-Go"},
			startTime:      time.Now().Add(-up),
			updateInterval: 12 * time.Hour,
			isOp:           map[string]bool{},
		}
		return normalizeTopicForDedupe(p.generateTopic())
	}
	if mk(4*time.Second) != mk(14*time.Second) {
		t.Errorf("csak uptime-ban eltérő topic normja eltér")
	}
}

func TestShouldSkipTopic(t *testing.T) {
	now := time.Now()
	if !shouldSkipTopic(now.Add(-10*time.Second), "x", now, "x", 90*time.Second) {
		t.Errorf("ablakon belüli azonos topicot ki kell hagyni")
	}
	if shouldSkipTopic(now.Add(-10*time.Second), "x", now, "y", 90*time.Second) {
		t.Errorf("eltérő topicot nem szabad kihagyni")
	}
	if shouldSkipTopic(now.Add(-2*time.Minute), "x", now, "x", 90*time.Second) {
		t.Errorf("ablakon kívüli topicot nem szabad kihagyni (12h frissítés)")
	}
	if shouldSkipTopic(now.Add(-10*time.Second), "x", now, "x", 0) {
		t.Errorf("dedupe kikapcsolva (főbot) nem szabad kihagyni")
	}
	if shouldSkipTopic(time.Time{}, "", now, "x", 90*time.Second) {
		t.Errorf("első állítást nem szabad kihagyni")
	}
}
