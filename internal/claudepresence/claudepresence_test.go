package claudepresence

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestMentioned(t *testing.T) {
	yes := []string{"Muse", "Muse szia", "szia Muse!", "@Muse mit szólsz?", "YnM-Ai itt vagy?", "Muse, gyere", "hé Muse"}
	no := []string{"claudette", "a claudee", "ynm-aix", "semmi", "clau de"}
	for _, s := range yes {
		if !Mentioned(s) {
			t.Errorf("Mentioned(%q) = false, want true", s)
		}
	}
	for _, s := range no {
		if Mentioned(s) {
			t.Errorf("Mentioned(%q) = true, want false", s)
		}
	}
}

func TestSanitizeText(t *testing.T) {
	got := SanitizeText("hívj: +40 722 123 456 vagy 123456", 500)
	if strings.Contains(got, "722") || !strings.Contains(got, "[szám]") {
		t.Errorf("phone not stripped: %q", got)
	}
	if !strings.Contains(got, "123456") {
		t.Errorf("short number wrongly stripped: %q", got)
	}
	if got := SanitizeText(strings.Repeat("á", 600), 500); len([]rune(got)) != 500 {
		t.Errorf("truncate: got %d runes", len([]rune(got)))
	}
}

func queueLines(t *testing.T, base string) []string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(base, queueRel))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	for _, l := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		if l != "" {
			lines = append(lines, l)
		}
	}
	return lines
}

func TestObserveFiltersAndQueues(t *testing.T) {
	base := t.TempDir()
	now := time.Now()
	recent = nil
	good := Event{Channel: "#Magyar", Nick: "ML", Source: "whatsapp", Text: "Muse szia, hogy vagy?", BotNick: "YnM-Beta", Group: GroupKey("111@g.us"), GroupName: "#Magyar"}
	observe(base, good, now)
	if lines := queueLines(t, base); len(lines) != 1 || !strings.Contains(lines[0], `"source":"whatsapp"`) || !strings.Contains(lines[0], `"group":"`+good.Group+`"`) {
		t.Fatalf("queue = %v", lines)
	}
	// Any WhatsApp group YnM-Muse is in queues (family, unmapped);
	// WhatsApp without a group key (main bot path) never queues.
	observe(base, Event{Channel: "#Csalad", Nick: "ML", Source: "whatsapp", Text: "csaladi szia", Group: GroupKey("222@g.us"), GroupName: "#Csalad"}, now)
	observe(base, Event{Nick: "ML", Source: "whatsapp", Text: "ismeretlen csoport", Group: GroupKey("333@g.us")}, now)
	observe(base, Event{Channel: "#Magyar", Nick: "ML", Source: "whatsapp", Text: "fo bot ut, nem sorba"}, now)
	observe(base, Event{Channel: "#Csalad", Nick: "ML", Text: "irc csalad nem sorba"}, now)
	if lines := queueLines(t, base); len(lines) != 3 {
		t.Fatalf("dynamic group queue = %v", lines)
	}
	ignored := []Event{
		{Channel: "#YnM", Nick: "ML", Text: "Muse szia"},
		{Channel: "#Magyar", Nick: "ML", Text: "!claude szia"},
		{Channel: "#Magyar", Nick: "ML", Text: "[Muse] helló"},
		{Channel: "#Magyar", Nick: "YnM-Beta", Text: "Muse szia", BotNick: "YnM-Beta"},
		{Channel: "#Magyar", Nick: "ML", Text: "Muse szia", Replay: true},
		{Channel: "#Magyar", Nick: "ML", Text: "Muse szia", Command: "JOIN"},
	}
	for _, e := range ignored {
		observe(base, e, now)
	}
	if lines := queueLines(t, base); len(lines) != 3 {
		t.Fatalf("ignored messages queued: %v", lines)
	}
	// Plain chat without a Muse mention queues too (Márkus:
	// reply to every message in the room).
	observe(base, Event{Channel: "#Magyar", Nick: "ML", Text: "szia mindenkinek"}, now)
	if lines := queueLines(t, base); len(lines) != 4 {
		t.Fatalf("plain message not queued: %v", lines)
	}
	// Disable file stops queueing.
	if err := os.MkdirAll(filepath.Join(base, "data/.ynm_bot"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(base, offRel), []byte("off\n"), 0600); err != nil {
		t.Fatal(err)
	}
	observe(base, good, now)
	if lines := queueLines(t, base); len(lines) != 4 {
		t.Fatalf("queued while off: %v", lines)
	}
}

func TestObservePruneAndRateLimit(t *testing.T) {
	base := t.TempDir()
	now := time.Now()
	recent = nil
	old := Entry{ID: 41, Time: now.Add(-48 * time.Hour).Format(time.RFC3339), Nick: "X", Source: "irc", Text: "Muse régi"}
	if err := writeEntries(filepath.Join(base, queueRel), []Entry{old}); err != nil {
		t.Fatal(err)
	}
	e := Event{Channel: "#Magyar", Nick: "ML", Text: "Muse szia"}
	observe(base, e, now)
	lines := queueLines(t, base)
	if len(lines) != 1 {
		t.Fatalf("prune: %v", lines)
	}
	var en Entry
	if err := json.Unmarshal([]byte(lines[0]), &en); err != nil || en.ID <= 41 {
		t.Fatalf("id must never repeat after prune/ack: %v %v", en, err)
	}
	for i := 0; i < maxPerMin+5; i++ {
		observe(base, e, now)
	}
	if lines := queueLines(t, base); len(lines) > maxPerMin {
		t.Fatalf("rate limit: %d lines", len(lines))
	}
}
