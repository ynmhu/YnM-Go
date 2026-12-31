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

// Package claudepresence queues human messages into a JSONL inbox
// file, so the Muse assistant can poll it and reply through the
// Muse webhook token. Márkus asked for this continuous presence on
// 2026-12-31 ("legyél ott folyamatosan", "Minden üzenetre válaszolj
// a szobában"), then extended it to EVERY WhatsApp group the
// YnM-Muse account is a member of (dynamic membership).
//
// Routing: IRC origin queues only from #Magyar (reply IRC only).
// WhatsApp origin queues only via the YnM-Muse client itself
// (Event.Group = opaque group key), so groups YnM-Muse is not in
// never queue, and the main YnM-Go account never queues WhatsApp
// messages (no duplicates, YnM-Beta stays blind to YnM-Muse).
//
// Privacy: only display nick, source transport, opaque group key
// and the message text are stored — never phone numbers or JIDs;
// phone-like digit sequences are stripped from nick and text. Turn
// off any time by creating data/.ynm_bot/claude_presence_off.
package claudepresence

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"
)

const (
	// Channel is the only IRC room Muse presence listens in.
	// WhatsApp listening is dynamic: every group YnM-Muse is in.
	Channel   = "#Magyar"
	queueRel  = "data/.ynm_bot/claude_inbox.jsonl"
	offRel    = "data/.ynm_bot/claude_presence_off"
	maxText   = 500
	maxNick   = 40
	maxQueue  = 200
	maxPerMin = 30
	maxAge    = 24 * time.Hour
)

// Event is one incoming room message, transport-neutral.
type Event struct {
	Channel string
	Nick    string
	Source  string // "whatsapp" or ""/"irc"
	Command string // IRC command; "" for WhatsApp
	Text    string
	BotNick string
	Replay  bool
	// Group is the opaque WhatsApp group key (GroupKey of the
	// group JID); required for WhatsApp queueing, never a raw JID.
	Group string
	// GroupName is a display label ("#Magyar", "#Csalad", or the
	// WhatsApp group name) for context only.
	GroupName string
	// GroupCount/GroupMembers: WhatsApp group context so the
	// worker can answer "how many people / who is here" in the
	// SAME group. Display names only, never phone/JID.
	GroupCount   int
	GroupMembers []string
}

// GroupKey maps a WhatsApp group JID to an opaque stable key, so
// the inbox/webhook never carry the raw group JID.
func GroupKey(groupJID string) string {
	sum := sha256.Sum256([]byte("ynm-claude-group:" + strings.TrimSpace(groupJID)))
	return hex.EncodeToString(sum[:8])
}

// Entry is one queued mention in the JSONL inbox.
type Entry struct {
	ID           int64    `json:"id"`
	Time         string   `json:"time"`
	Nick         string   `json:"nick"`
	Source       string   `json:"source"`
	Text         string   `json:"text"`
	Group        string   `json:"group,omitempty"`
	GroupName    string   `json:"group_name,omitempty"`
	GroupCount   int      `json:"group_count,omitempty"`
	GroupMembers []string `json:"group_members,omitempty"`
}

var (
	mentionRe = regexp.MustCompile(`(?i)(^|[^\p{L}\p{N}_-])@?(Muse|ynm-ai)([^\p{L}\p{N}_-]|$)`)
	phoneRe   = regexp.MustCompile(`\+?\d[\d\s\-/()]{5,}\d`)

	mu     sync.Mutex
	recent []time.Time
)

// botNicks are known bot identities whose messages never queue.
var botNicks = map[string]bool{
	"ynm-beta": true, "ynm-muse": true, "ynm-go": true, "ynm-bridge": true,
	"ynm-ai": true, "ynm-ai2": true, "ynm-slave": true,
	"chanserv": true, "nickserv": true, "memoserv": true,
	"hostserv": true, "botserv": true, "operserv": true,
}

// Mentioned reports whether text addresses Muse as a whole word.
// Kept as a helper; queueing no longer requires a mention.
func Mentioned(text string) bool {
	return mentionRe.MatchString(text)
}

// SanitizeText strips phone-like digit sequences and control
// characters and truncates to maxRunes runes.
func SanitizeText(s string, maxRunes int) string {
	s = phoneRe.ReplaceAllStringFunc(s, func(m string) string {
		digits := 0
		for _, r := range m {
			if unicode.IsDigit(r) {
				digits++
			}
		}
		if digits >= 7 {
			return "[szám]"
		}
		return m
	})
	s = strings.Map(func(r rune) rune {
		if r == '\n' || r == '\r' || r == '\t' {
			return ' '
		}
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > maxRunes {
		s = string(r[:maxRunes])
	}
	return s
}

// Observe queues e if it is a human chat message Muse presence
// covers: IRC #Magyar, or any WhatsApp group YnM-Muse is in
// (signalled by Event.Group). Never blocks dispatch for long.
func Observe(e Event) {
	observe(".", e, time.Now())
}

func observe(base string, e Event, now time.Time) {
	if e.Replay {
		return
	}
	if e.Source == "whatsapp" {
		// Only the YnM-Muse client queues WhatsApp messages, and
		// only from groups it is a member of (Group key set). The
		// main YnM-Go account path has no Group: never queued, so
		// no duplicates and no reply where YnM-Muse is absent.
		if strings.TrimSpace(e.Group) == "" {
			return
		}
	} else if !strings.EqualFold(strings.TrimSpace(e.Channel), Channel) {
		return
	}
	if e.Command != "" && e.Command != "PRIVMSG" {
		return
	}
	text := strings.TrimSpace(e.Text)
	nick := strings.TrimSpace(e.Nick)
	if text == "" || nick == "" {
		return
	}
	// Commands and Muse's own webhook replies never queue.
	if strings.HasPrefix(text, "!") || strings.HasPrefix(text, ".") ||
		strings.HasPrefix(text, "-") || strings.HasPrefix(text, "/") ||
		strings.HasPrefix(text, "[Muse]") || strings.HasPrefix(text, "\x01") {
		return
	}
	if strings.EqualFold(nick, e.BotNick) || botNicks[strings.ToLower(nick)] {
		return
	}
	if _, err := os.Stat(filepath.Join(base, offRel)); err == nil {
		return // presence switched off
	}

	mu.Lock()
	defer mu.Unlock()

	// Rate limit: at most maxPerMin queued mentions per minute.
	cutoff := now.Add(-time.Minute)
	kept := recent[:0]
	for _, t := range recent {
		if t.After(cutoff) {
			kept = append(kept, t)
		}
	}
	recent = kept
	if len(recent) >= maxPerMin {
		return
	}

	queuePath := filepath.Join(base, queueRel)
	entries := readEntries(queuePath)

	// Prune entries older than maxAge, cap queue size.
	fresh := entries[:0]
	var maxID int64
	for _, en := range entries {
		if en.ID > maxID {
			maxID = en.ID
		}
		if t, err := time.Parse(time.RFC3339, en.Time); err == nil && now.Sub(t) > maxAge {
			continue
		}
		fresh = append(fresh, en)
	}
	entries = fresh
	if len(entries) >= maxQueue {
		entries = entries[len(entries)-maxQueue+1:]
	}

	source := "irc"
	if e.Source == "whatsapp" {
		source = "whatsapp"
	}
	// IDs must never repeat after ack empties the queue: a repeated
	// id made the Muse hook dedup treat new messages as seen and
	// silence replies for minutes (2026-12-31 18:27). Millisecond
	// timestamp ids are monotonic across restarts and ack cycles.
	nextID := now.UnixMilli()
	if nextID <= maxID {
		nextID = maxID + 1
	}
	entry := Entry{
		ID:     nextID,
		Time:   now.Format(time.RFC3339),
		Nick:   SanitizeText(nick, maxNick),
		Source: source,
		Text:   SanitizeText(text, maxText),
	}
	if source == "whatsapp" {
		entry.Group = strings.TrimSpace(e.Group)
		entry.GroupName = SanitizeText(e.GroupName, 80)
		entry.GroupCount = e.GroupCount
		seen := map[string]bool{}
		for _, m := range e.GroupMembers {
			name := SanitizeText(m, maxNick)
			if name == "" || seen[strings.ToLower(name)] {
				continue
			}
			seen[strings.ToLower(name)] = true
			entry.GroupMembers = append(entry.GroupMembers, name)
			if len(entry.GroupMembers) >= 100 {
				break
			}
		}
	}
	entries = append(entries, entry)
	if err := writeEntries(queuePath, entries); err != nil {
		return
	}
	recent = append(recent, now)
}

func readEntries(path string) []Entry {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var out []Entry
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var en Entry
		if json.Unmarshal([]byte(line), &en) == nil && en.ID > 0 {
			out = append(out, en)
		}
	}
	return out
}

func writeEntries(path string, entries []Entry) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	var b strings.Builder
	for _, en := range entries {
		line, err := json.Marshal(en)
		if err != nil {
			return err
		}
		b.Write(line)
		b.WriteByte('\n')
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(b.String()), 0600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
