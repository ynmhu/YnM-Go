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
	"strings"
	"sync"
)

// IsPuppetSender reports whether an IRC sender mask belongs to a
// WhatsApp puppet client. Puppets must be inert for the bot: their
// messages are never commands, never earn rights/automode and are
// never relayed back to WhatsApp. Rights must never be derived for
// a puppet from nick, host or account (the Markus puppet shares the
// Markus account and markus.ynm.hu host; the human is ML).
//
// Markers, fail-closed:
//   - username "wa-<nick>" (Ergo coerce-ident currently rewrites it
//     to ~o, so this is only a future-proof extra marker), or
//   - host "<nicklabel>.ynm.hu" bound to the nick (the Ergo
//     hostname-as-cloak puppet host; -wa collision nick included).
//
// The human ML!~o@markus.ynm.hu does not match (label != nick).
//
// Registered puppet nicks (the WhatsApp plugin registers every
// puppet it creates): a registered nick on any single-label
// *.ynm.hu puppet host is a puppet even if the host label does
// not transliterate exactly from the nick. Account alone never
// marks a puppet (the Markus puppet shares the Markus account
// with the human ML), so account is deliberately not a marker.
var puppetNickRegistry = struct {
	sync.RWMutex
	nicks map[string]bool
}{nicks: map[string]bool{}}

// RegisterPuppetNick records a WhatsApp puppet nick so its IRC
// messages can be dropped before any processing.
func RegisterPuppetNick(nick string) {
	nick = strings.ToLower(strings.TrimSpace(nick))
	if nick == "" {
		return
	}
	puppetNickRegistry.Lock()
	puppetNickRegistry.nicks[nick] = true
	puppetNickRegistry.Unlock()
}

func isRegisteredPuppetNick(nick string) bool {
	puppetNickRegistry.RLock()
	defer puppetNickRegistry.RUnlock()
	return puppetNickRegistry.nicks[strings.ToLower(strings.TrimSpace(nick))]
}

func IsPuppetSender(sender string) bool {
	nick, rest, ok := strings.Cut(sender, "!")
	if !ok {
		return false
	}
	user, host, ok := strings.Cut(rest, "@")
	if !ok {
		return false
	}
	if strings.HasPrefix(strings.ToLower(strings.TrimPrefix(user, "~")), "wa-") {
		return true
	}
	host = strings.ToLower(strings.TrimSpace(host))
	if !strings.HasSuffix(host, ".ynm.hu") {
		return false
	}
	label := strings.TrimSuffix(host, ".ynm.hu")
	if label == "" || strings.Contains(label, ".") {
		return false
	}
	nickLabel := puppetNickLabel(nick)
	if label == nickLabel || label == strings.TrimSuffix(nickLabel, "-wa") {
		return true
	}
	return isRegisteredPuppetNick(nick)
}

func puppetNickLabel(nick string) string {
	repl := map[rune]rune{'á': 'a', 'é': 'e', 'í': 'i', 'ó': 'o', 'ö': 'o', 'ő': 'o', 'ú': 'u', 'ü': 'u', 'ű': 'u'}
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(nick)) {
		if v, ok := repl[r]; ok {
			r = v
		}
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' {
			b.WriteRune(r)
		} else if b.Len() > 0 {
			b.WriteRune('-')
		}
	}
	return strings.Trim(b.String(), "-")
}

// IsPuppetMessageLine reports whether a raw IRC line (tags already
// stripped) is a chat message from a WhatsApp puppet. Such lines
// are dropped silently at the very start of handleRawMessage:
// no command, Muse queue, private watch, stats, XP or log entry.
// Presence events (JOIN/PART/QUIT) are not messages and stay
// visible so channel membership tracking keeps working; the
// WhatsApp->IRC puppet relay itself is untouched, humans still
// see the puppet speaking in the room.
func IsPuppetMessageLine(line string) bool {
	if !strings.HasPrefix(line, ":") {
		return false
	}
	fields := strings.Fields(line)
	if len(fields) < 2 {
		return false
	}
	switch strings.ToUpper(fields[1]) {
	case "PRIVMSG", "NOTICE", "TAGMSG":
	default:
		return false
	}
	return IsPuppetSender(strings.TrimPrefix(fields[0], ":"))
}
