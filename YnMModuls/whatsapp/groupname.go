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

package whatsapp

// Real WhatsApp group names for display: on WhatsApp, info replies
// show the actual group name instead of the mapped IRC channel name
// (e.g. not "#Csalad"). Names are fetched live via whatsmeow and
// cached briefly; group JIDs themselves are never exposed/logged.

import (
	"context"
	"strings"
	"sync"
	"time"
	"unicode"

	"go.mau.fi/whatsmeow/types"
)

const groupNameCacheTTL = 10 * time.Minute

type groupNameCacheEntry struct {
	name    string
	fetched time.Time
}

var (
	groupNameMu    sync.Mutex
	groupNameCache = map[string]groupNameCacheEntry{}
)

// MappedGroupName returns the real WhatsApp group name for an IRC
// channel that is mapped to a WhatsApp group. mapped=false means the
// channel has no WhatsApp group; mapped=true with name="" means the
// lookup failed (caller should use a generic label, never the IRC
// channel name, on WhatsApp).
func MappedGroupName(channel string) (name string, mapped bool) {
	p := Console()
	if p == nil || p.cfg == nil {
		return "", false
	}
	return p.mappedGroupName(channel)
}

func (p *Plugin) mappedGroupName(channel string) (string, bool) {
	jidStr, ok := p.cfg.groupJIDForChannel(channel)
	if !ok {
		return "", false
	}
	key := strings.ToLower(channel)
	groupNameMu.Lock()
	if entry, hit := groupNameCache[key]; hit && time.Since(entry.fetched) < groupNameCacheTTL {
		groupNameMu.Unlock()
		return entry.name, true
	}
	groupNameMu.Unlock()

	if p.waClient == nil || !p.waClient.IsConnected() {
		return "", true
	}
	jid, err := types.ParseJID(jidStr)
	if err != nil {
		return "", true
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	info, err := p.waClient.GetGroupInfo(ctx, jid)
	name := ""
	if err == nil && info != nil {
		name = sanitizeGroupName(info.Name)
	}
	// Cache failures/empty too: relay prefix asks per message and
	// must not hammer GetGroupInfo.
	groupNameMu.Lock()
	groupNameCache[key] = groupNameCacheEntry{name: name, fetched: time.Now()}
	groupNameMu.Unlock()
	return name, true
}

// sanitizeGroupName makes a group subject safe for a one-line info
// reply: no control characters/newlines, no field separator.
func sanitizeGroupName(name string) string {
	name = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		if r == '|' {
			return '/'
		}
		return r
	}, name)
	name = strings.Join(strings.Fields(name), " ")
	if runes := []rune(name); len(runes) > 80 {
		name = strings.TrimSpace(string(runes[:80]))
	}
	return name
}
