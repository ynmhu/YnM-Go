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
	for _, want := range []string{"Uptime:", "1h 5m", "Update Every:", "12h", "Version:", "YnM-v", "Web:", "https://ynm-go.ynm.hu"} {
		if !strings.Contains(topic, want) {
			t.Errorf("topicból hiányzik %q: %q", want, topic)
		}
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
	if topic := mk("https://bot.example.com"); !strings.Contains(topic, "https://bot.example.com") || !strings.Contains(topic, "YnM-v") || !strings.Contains(topic, "1h 5m") {
		t.Errorf("saját domain topic hibás: %q", topic)
	}
	for _, bad := range []string{"", "nem-link", "ftp://example.com", "https://", "https://ynm go.hu"} {
		if topic := mk(bad); !strings.Contains(topic, "https://ynm-go.ynm.hu") {
			t.Errorf("érvénytelen WebURL %q nem esett vissza alapértelmezettra: %q", bad, topic)
		}
	}
}
