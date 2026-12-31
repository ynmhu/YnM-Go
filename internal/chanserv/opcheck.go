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

package chanserv

import (
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Op-regain check before a sole-op !cycle (Márkus, 2026-12-31):
// the bot asks the network's channel service (ChanServ/X, by
// network flavour) BEFORE parting whether it would get op back
// on rejoin. Sole op + no service op-regain = no cycle.

// OpCheckQueries are the service commands that reveal whether
// identity holds founder/op access on channel, per network.
func OpCheckQueries(k Kind, channel, identity string) []string {
	switch k {
	case KindErgo:
		return []string{"INFO " + channel, "AMODE " + channel}
	case KindAtheme:
		return []string{"INFO " + channel, "FLAGS " + channel}
	case KindUndernet:
		q := []string{"CHANINFO " + channel}
		if identity != "" {
			q = append(q, "ACCESS "+channel+" "+identity)
		}
		return q
	default: // Anope + generic ChanServ
		return []string{"INFO " + channel, "ACCESS " + channel + " LIST"}
	}
}

var (
	// identity + flag string, e.g. "YnM-Beta +o", "YnM-Go +AFORiorstv",
	// "+o YnM-Beta", "YnM-Beta +o (auto-op)".
	flagAfterRe  = regexp.MustCompile(`(?i)([^\s:]+)\s+\+([A-Za-z]+)`)
	flagBeforeRe = regexp.MustCompile(`(?i)\+([A-Za-z]+)\s+([^\s:]+)`)
	levelRe      = regexp.MustCompile(`\b(\d{1,5})\b`)
)

// ParseOpRegain reports positive evidence in service reply lines
// that one of identities (bot nick / account / X username) holds
// founder or op access on the channel, so op comes back on join.
func ParseOpRegain(k Kind, lines []string, identities []string) bool {
	ids := map[string]bool{}
	for _, id := range identities {
		if id = strings.ToLower(strings.TrimSpace(id)); id != "" {
			ids[id] = true
		}
	}
	if len(ids) == 0 {
		return false
	}
	for _, raw := range lines {
		line := cleanSummaryLine(raw)
		low := strings.ToLower(line)
		if line == "" {
			continue
		}
		// "You are the founder", "Your access level is 500", ...
		if strings.Contains(low, "you are") &&
			(strings.Contains(low, "founder") || strings.Contains(low, "owner")) {
			return true
		}
		if strings.Contains(low, "your access") || strings.Contains(low, "you have") {
			if n, ok := maxLevel(low); ok && levelGrantsOp(k, n) {
				return true
			}
			if strings.Contains(low, "founder") || strings.Contains(low, "aop") ||
				strings.Contains(low, "sop") || strings.Contains(low, "auto-op") {
				return true
			}
		}
		mentions := false
		for id := range ids {
			if containsToken(low, id) {
				mentions = true
				break
			}
		}
		if !mentions {
			continue
		}
		// Founder/owner named as the bot identity.
		if strings.Contains(low, "founder") || strings.Contains(low, "owner") {
			return true
		}
		// AOP/SOP/auto-op words next to the identity.
		if strings.Contains(low, "aop") || strings.Contains(low, "sop") ||
			strings.Contains(low, "auto-op") || strings.Contains(low, "autoop") {
			return true
		}
		// Flag strings: +o/+O auto-op, +F/+f founder (Atheme/Ergo).
		for _, m := range flagAfterRe.FindAllStringSubmatch(line, -1) {
			if ids[strings.ToLower(strings.Trim(m[1], "[]()<>,"))] &&
				strings.ContainsAny(m[2], "oOFf") {
				return true
			}
		}
		for _, m := range flagBeforeRe.FindAllStringSubmatch(line, -1) {
			if ids[strings.ToLower(strings.Trim(m[2], "[]()<>,"))] &&
				strings.ContainsAny(m[1], "oOFf") {
				return true
			}
		}
		// Numeric access level next to the identity
		// (Anope >=5 AOP, Undernet X >=100 op).
		if k == KindAnope || k == KindUndernet || k == KindGeneric {
			if n, ok := maxLevel(low); ok && levelGrantsOp(k, n) {
				return true
			}
		}
	}
	return false
}

func levelGrantsOp(k Kind, n int) bool {
	if k == KindUndernet {
		return n >= 100
	}
	return n >= 5
}

func maxLevel(s string) (int, bool) {
	best, found := 0, false
	for _, m := range levelRe.FindAllStringSubmatch(s, -1) {
		if n, err := strconv.Atoi(m[1]); err == nil && n > best {
			best, found = n, true
		}
	}
	return best, found
}

func containsToken(s, token string) bool {
	for i := 0; ; {
		j := strings.Index(s[i:], token)
		if j < 0 {
			return false
		}
		start := i + j
		end := start + len(token)
		beforeOK := start == 0 || !isNickChar(s[start-1])
		afterOK := end == len(s) || !isNickChar(s[end])
		if beforeOK && afterOK {
			return true
		}
		i = start + 1
	}
}

func isNickChar(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= '0' && c <= '9' ||
		c == '-' || c == '_' || c == '[' || c == ']' || c == '\\' ||
		c == '`' || c == '^' || c == '{' || c == '}' || c == '|'
}

// ---- pending op checks ---------------------------------------

type pendingOpCheck struct {
	kind       Kind
	channel    string
	identities []string
	lines      []string
	deadline   time.Time
	timer      *time.Timer
	callback   func(regain bool)
}

var (
	opCheckMu    sync.Mutex
	opCheckStore = map[string]*pendingOpCheck{}
)

// ExpectOpCheck registers a sole-op cycle check for key
// ("main" or slave bot name). Service reply lines fed through
// CollectReply are gathered; callback fires once with the
// verdict after a short quiet period, or false on timeout
// (no service answer = op regain not proven = no cycle).
func ExpectOpCheck(key string, k Kind, channel string,
	identities []string, timeout time.Duration, callback func(bool)) {
	if timeout <= 0 {
		timeout = 8 * time.Second
	}
	opCheckMu.Lock()
	if old, ok := opCheckStore[key]; ok && old.timer != nil {
		old.timer.Stop()
	}
	p := &pendingOpCheck{
		kind: k, channel: channel, identities: identities,
		deadline: time.Now().Add(timeout), callback: callback,
	}
	p.timer = time.AfterFunc(timeout, func() { flushOpCheck(key) })
	opCheckStore[key] = p
	opCheckMu.Unlock()
}

// collectOpCheckLine is called from CollectReply; true when a
// check was pending and the line was consumed by it.
func collectOpCheckLine(key, line string) bool {
	opCheckMu.Lock()
	p, ok := opCheckStore[key]
	if !ok {
		opCheckMu.Unlock()
		return false
	}
	if time.Now().After(p.deadline) {
		delete(opCheckStore, key)
		cb := p.callback
		opCheckMu.Unlock()
		if cb != nil {
			cb(false)
		}
		return true
	}
	if len(p.lines) < collectMaxLines {
		p.lines = append(p.lines, line)
	}
	// Quiet period: flush 1.2s after the last line, but never
	// past the deadline.
	delay := 1200 * time.Millisecond
	if until := time.Until(p.deadline); until < delay {
		delay = until
	}
	if delay < 0 {
		delay = 0
	}
	if p.timer != nil {
		p.timer.Stop()
	}
	p.timer = time.AfterFunc(delay, func() { flushOpCheck(key) })
	opCheckMu.Unlock()
	return true
}

func flushOpCheck(key string) {
	opCheckMu.Lock()
	p, ok := opCheckStore[key]
	if ok {
		delete(opCheckStore, key)
	}
	opCheckMu.Unlock()
	if !ok || p.callback == nil {
		return
	}
	p.callback(ParseOpRegain(p.kind, p.lines, p.identities))
}

// HasOpCheck reports a pending sole-op cycle check for key.
func HasOpCheck(key string) bool {
	opCheckMu.Lock()
	defer opCheckMu.Unlock()
	_, ok := opCheckStore[key]
	return ok
}
