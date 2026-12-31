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

// Package command normalizes the three command prefixes (! . -) and
// nick-addressed commands ("YnM-Go status") into the canonical
// "!command args" form every plugin already understands.
package command

import "strings"

// Normalize returns canonical "!cmd args" and true when text is a command
// in any supported form. known validates the command name for the
// ambiguous forms (.cmd, -cmd, "Nick cmd") so ordinary chat starting
// with "." or "-" is not swallowed; "!cmd" keeps legacy behaviour and
// is always a command. Bare account commands (login, whoami, ...) are
// left untouched.
func Normalize(text string, botNames []string, known func(string) bool) (string, bool) {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return text, false
	}
	fields := strings.Fields(trimmed)
	first := fields[0]

	// Nick-addressed: "YnM-Go status", "YnM-Go: .status", "@YnM-Go -status"
	if len(fields) >= 2 {
		addr := strings.TrimSuffix(strings.TrimSuffix(strings.TrimPrefix(first, "@"), ":"), ",")
		for _, name := range botNames {
			if name != "" && strings.EqualFold(addr, name) {
				rest := strings.TrimSpace(trimmed[len(first):])
				if canon, ok := normalizePrefixed(rest, known, true); ok {
					return canon, true
				}
				return text, false
			}
		}
	}
	return normalizePrefixed(trimmed, known, false)
}

func normalizePrefixed(text string, known func(string) bool, addressed bool) (string, bool) {
	fields := strings.Fields(text)
	if len(fields) == 0 {
		return text, false
	}
	first := fields[0]
	rest := strings.TrimSpace(text[len(first):])
	join := func(cmd string) string {
		if rest == "" {
			return "!" + cmd
		}
		return "!" + cmd + " " + rest
	}
	switch {
	case strings.HasPrefix(first, "!") && len(first) > 1:
		return join(first[1:]), true
	case strings.HasPrefix(first, "??"):
		return text, true
	case (strings.HasPrefix(first, ".") || strings.HasPrefix(first, "-")) && len(first) > 1:
		cmd := first[1:]
		if known == nil || known(strings.ToLower(cmd)) {
			return join(cmd), true
		}
	case addressed:
		// "YnM-Go status" — bare command name after the nick.
		if known != nil && known(strings.ToLower(first)) {
			return join(first), true
		}
	}
	return text, false
}

// Name extracts the lower-case command name from canonical or prefixed text.
func Name(text string) string {
	fields := strings.Fields(strings.TrimSpace(text))
	if len(fields) == 0 {
		return ""
	}
	first := strings.ToLower(fields[0])
	first = strings.TrimPrefix(first, "!")
	first = strings.TrimPrefix(first, ".")
	first = strings.TrimPrefix(first, "-")
	return first
}
