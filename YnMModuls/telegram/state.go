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

package telegram

// Persistent idempotency state: getUpdates offset + seen Telegram
// message keys + our own sent message IDs/text fingerprints.
// Survives restarts and panel ApplySettings, so a replayed update
// or our own channel_post echo is never relayed twice. The file
// holds no token and no message text (hashes only), mode 0600.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const defaultStatePath = "data/.ynm_bot/telegram_state.json"

type persistedState struct {
	Offset int64            `json:"offset"`
	Seen   map[string]int64 `json:"seen"` // key -> unix time
}

func (p *Plugin) loadState() {
	if p.statePath == "" {
		return
	}
	data, err := os.ReadFile(p.statePath)
	if err != nil {
		return
	}
	var st persistedState
	if json.Unmarshal(data, &st) != nil {
		return
	}
	p.mu.Lock()
	if st.Offset > p.offset {
		p.offset = st.Offset
	}
	p.mu.Unlock()
	p.seenMu.Lock()
	for k, at := range st.Seen {
		p.seen[k] = time.Unix(at, 0)
	}
	p.seenMu.Unlock()
}

// saveStateLocked writes offset+seen atomically. Caller must not
// hold seenMu. Prunes entries older than 7 days.
func (p *Plugin) saveState() {
	if p.statePath == "" {
		return
	}
	p.mu.Lock()
	offset := p.offset
	p.mu.Unlock()
	cutoff := time.Now().Add(-7 * 24 * time.Hour)
	st := persistedState{Offset: offset, Seen: map[string]int64{}}
	p.seenMu.Lock()
	for k, at := range p.seen {
		if at.After(cutoff) {
			st.Seen[k] = at.Unix()
		}
	}
	p.seenMu.Unlock()
	data, err := json.Marshal(st)
	if err != nil {
		return
	}
	dir := filepath.Dir(p.statePath)
	if os.MkdirAll(dir, 0o700) != nil {
		return
	}
	tmp, err := os.CreateTemp(dir, ".telegram-state-*.json")
	if err != nil {
		return
	}
	name := tmp.Name()
	defer os.Remove(name)
	_ = tmp.Chmod(0o600)
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return
	}
	if tmp.Close() != nil {
		return
	}
	_ = os.Rename(name, p.statePath)
	_ = os.Chmod(p.statePath, 0o600)
}

// markSeen records key persistently and reports whether it was
// already present (duplicate). At-most-once: mark before relay.
func (p *Plugin) markSeen(key string) bool {
	now := time.Now()
	p.seenMu.Lock()
	_, dup := p.seen[key]
	if !dup {
		p.seen[key] = now
	}
	p.seenMu.Unlock()
	if !dup {
		p.saveState()
	}
	return dup
}

func (p *Plugin) wasSeen(key string) bool {
	p.seenMu.Lock()
	defer p.seenMu.Unlock()
	_, ok := p.seen[key]
	return ok
}

func textFingerprint(targetKey, text string) string {
	sum := sha256.Sum256([]byte(targetKey + "\x00" + strings.TrimSpace(text)))
	return "senttext:" + hex.EncodeToString(sum[:16])
}
