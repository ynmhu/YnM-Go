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

// Package chanserv implements the owner-only !register chan and
// !cs commands (Márkus, 2026-12-31): the bot registers a channel
// with ChanServ under its own account and forwards allowlisted
// ChanServ/X commands, so Márkus does not have to register rooms
// himself. Generated channel passwords (Anope) live only in the
// private YnMConfig/chanserv.yaml (0600, gitignored) and are
// never logged or sent to a channel.
package chanserv

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"gopkg.in/yaml.v3"
)

// Kind is the channel-service flavour of a network.
type Kind string

const (
	KindErgo     Kind = "ergo"     // own server: account-based, no password
	KindAtheme   Kind = "atheme"   // Libera: account-based, no password
	KindAnope    Kind = "anope"    // nCore/RusChat/ATW: REGISTER #chan pass desc
	KindUndernet Kind = "undernet" // X: no IRC registration (CService web)
	KindGeneric  Kind = "generic"  // unknown: plain ChanServ REGISTER #chan
)

// Detect picks the service flavour from server/network/bot names.
func Detect(server, network, botName string) Kind {
	s := strings.ToLower(server + " " + network + " " + botName)
	switch {
	case strings.Contains(s, "undernet"):
		return KindUndernet
	case strings.Contains(s, "libera"):
		return KindAtheme
	case strings.Contains(s, "ynm.hu"), strings.Contains(s, "ergo"),
		strings.HasPrefix(strings.TrimSpace(server), "192.168."),
		strings.HasPrefix(strings.TrimSpace(server), "10."),
		strings.Contains(s, "localhost"):
		return KindErgo
	case strings.Contains(s, "p2p-network"), strings.Contains(s, "ncore"),
		strings.Contains(s, "ruschat"), strings.Contains(s, "rusnet"),
		strings.Contains(s, "atw.hu"), strings.Contains(s, "ircluxe"):
		return KindAnope
	default:
		return KindGeneric
	}
}

// ServiceNick is who the command is sent to on this network.
func (k Kind) ServiceNick() string {
	if k == KindUndernet {
		return "X"
	}
	return "ChanServ"
}

// NeedsPassword reports whether REGISTER takes a channel password.
func (k Kind) NeedsPassword() bool { return k == KindAnope }

// ValidChannel accepts #name / &name without spaces or commas.
func ValidChannel(ch string) bool {
	if len(ch) < 2 || len(ch) > 64 {
		return false
	}
	if ch[0] != '#' && ch[0] != '&' {
		return false
	}
	return !strings.ContainsAny(ch, " ,\a\r\n\x00")
}

// ParseRegisterArgs parses "!register chan [#channel]" and the
// short "!register [#channel]". current is the channel the
// command was written in ("" in private). Returns the channel
// or "" when the form is invalid / no channel is known.
func ParseRegisterArgs(text, current string) string {
	fields := strings.Fields(strings.TrimSpace(text))
	if len(fields) == 0 {
		return ""
	}
	rest := fields[1:]
	if len(rest) > 0 && (strings.EqualFold(rest[0], "chan") ||
		strings.EqualFold(rest[0], "channel") ||
		strings.EqualFold(rest[0], "csatorna")) {
		rest = rest[1:]
	}
	if len(rest) == 0 {
		if ValidChannel(current) {
			return current
		}
		return ""
	}
	if len(rest) == 1 && ValidChannel(rest[0]) {
		return rest[0]
	}
	return ""
}

// RegisterText is the exact service command for registering ch.
// password is only used on Anope. Undernet returns "" (X cannot
// register channels over IRC).
func RegisterText(k Kind, ch, password string) string {
	switch k {
	case KindUndernet:
		return ""
	case KindAnope:
		return fmt.Sprintf("REGISTER %s %s YnM-Go channel https://ynm-go.ynm.hu", ch, password)
	default: // ergo, atheme, generic: account-based
		return "REGISTER " + ch
	}
}

// allowedCS is the !cs allowlist (first word, lower case).
// Anything else is refused before it reaches the service.
var allowedCS = map[string]bool{
	"info": true, "list": true, "help": true, "set": true,
	"access": true, "flags": true, "akick": true, "amode": true,
	"op": true, "deop": true, "voice": true, "devoice": true,
	"halfop": true, "dehalfop": true, "topic": true, "mode": true,
	"invite": true, "unban": true, "ban": true, "kick": true,
	"quiet": true, "unquiet": true, "clear": true, "entrymsg": true,
	"successor": true, "register": true,
	// Undernet X:
	"adduser": true, "remuser": true, "modinfo": true,
	"chaninfo": true, "verify": true, "suspend": true,
	"unsuspend": true,
}

// dangerousCS needs the extra one-time code confirmation.
var dangerousCS = map[string]bool{"drop": true, "transfer": true}

// passwordWords anywhere in the arguments refuse the command:
// the owner never types a service password through the bot.
var passwordWords = map[string]bool{
	"identify": true, "password": true, "founderpass": true,
	"setpass": true, "passwd": true, "login": true,
}

// CSRequest is a validated !cs command.
type CSRequest struct {
	Sub       string // lower-case subcommand
	Args      string // full argument text after "!cs"
	Dangerous bool   // drop/transfer: needs code confirmation
	Code      string // confirmation code typed by the owner, if any
}

// ValidateCS validates the text after "!cs". current is the
// channel the command was written in: a bare "!cs info" in a
// channel becomes "INFO #channel" on ChanServ networks.
func ValidateCS(k Kind, args, current string) (CSRequest, string) {
	args = strings.TrimSpace(args)
	fields := strings.Fields(args)
	if len(fields) == 0 {
		return CSRequest{}, "usage"
	}
	sub := strings.ToLower(fields[0])
	for _, f := range fields {
		if passwordWords[strings.ToLower(f)] {
			return CSRequest{}, "password"
		}
	}
	if strings.ContainsAny(args, "\r\n\x00") || len(args) > 400 {
		return CSRequest{}, "usage"
	}
	req := CSRequest{Sub: sub, Args: args, Dangerous: dangerousCS[sub]}
	if !allowedCS[sub] && !req.Dangerous {
		return CSRequest{}, "notallowed"
	}
	// SET PASSWORD / SET FOUNDERPASS style: second word check.
	if sub == "set" && len(fields) >= 2 {
		opt := strings.ToLower(fields[1])
		// nCore reversed form: SET <option> #channel <value>
		if passwordWords[opt] || opt == "founder" {
			return CSRequest{}, "password"
		}
	}
	if req.Dangerous {
		// "!cs drop #chan" -> ask for code; "!cs drop #chan 123456"
		// carries it. The code is stripped before forwarding.
		if len(fields) >= 3 && isCode(fields[len(fields)-1]) {
			req.Code = fields[len(fields)-1]
			req.Args = strings.Join(fields[:len(fields)-1], " ")
		}
		if len(strings.Fields(req.Args)) < 2 {
			return CSRequest{}, "usage"
		}
		return req, ""
	}
	// Bare subcommand in a channel: add the channel where the
	// service expects one (not for LIST/HELP).
	if len(fields) == 1 && ValidChannel(current) && k != KindUndernet {
		switch sub {
		case "info", "access", "flags", "akick", "amode", "op",
			"deop", "voice", "devoice", "halfop", "dehalfop",
			"invite", "unban", "clear", "register":
			req.Args = fields[0] + " " + current
		}
	}
	return req, ""
}

func isCode(s string) bool {
	if len(s) != 6 {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// MaskArgs hides a !cs/!register body for logs: only the
// subcommand and channel survive.
func MaskArgs(text string) string {
	fields := strings.Fields(strings.TrimSpace(text))
	if len(fields) == 0 {
		return text
	}
	cmd := strings.ToLower(strings.TrimLeft(fields[0], "!.-"))
	out := "!" + cmd
	if len(fields) >= 2 {
		out += " " + strings.ToLower(fields[1])
	}
	for _, f := range fields[1:] {
		if ValidChannel(f) {
			out += " " + f
			break
		}
	}
	return out + " ***"
}

// ---- generated channel passwords (Anope) --------------------

// PasswordStorePath is a variable so tests can use a temp file.
var PasswordStorePath = "YnMConfig/chanserv.yaml"

type passwordStore struct {
	Passwords map[string]string `yaml:"passwords"`
}

var passwordMu sync.Mutex

// ChannelPassword returns the stored password for network|channel,
// generating and persisting one (0600) on first use. The value
// must never be logged or shown in a channel.
func ChannelPassword(network, channel string) (string, error) {
	passwordMu.Lock()
	defer passwordMu.Unlock()
	key := strings.ToLower(strings.TrimSpace(network)) + "|" +
		strings.ToLower(strings.TrimSpace(channel))
	store := passwordStore{Passwords: map[string]string{}}
	if raw, err := os.ReadFile(PasswordStorePath); err == nil {
		_ = yaml.Unmarshal(raw, &store)
		if store.Passwords == nil {
			store.Passwords = map[string]string{}
		}
	}
	if pw := store.Passwords[key]; pw != "" {
		return pw, nil
	}
	buf := make([]byte, 18)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	pw := hex.EncodeToString(buf)
	store.Passwords[key] = pw
	raw, err := yaml.Marshal(store)
	if err != nil {
		return "", err
	}
	if dir := filepath.Dir(PasswordStorePath); dir != "." && dir != "" {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return "", err
		}
	}
	tmp := PasswordStorePath + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return "", err
	}
	if err := os.Rename(tmp, PasswordStorePath); err != nil {
		return "", err
	}
	_ = os.Chmod(PasswordStorePath, 0o600)
	return pw, nil
}

// ---- drop/transfer one-time codes ---------------------------

type pendingCode struct {
	code    string
	expires time.Time
}

var (
	codeMu    sync.Mutex
	codeStore = map[string]pendingCode{}
)

// NewConfirmCode issues a 6-digit code for key (network|args|
// requester), valid 5 minutes.
func NewConfirmCode(key string, now time.Time) string {
	buf := make([]byte, 3)
	_, _ = rand.Read(buf)
	n := int(buf[0])<<16 | int(buf[1])<<8 | int(buf[2])
	code := fmt.Sprintf("%06d", n%1000000)
	codeMu.Lock()
	codeStore[key] = pendingCode{code: code, expires: now.Add(5 * time.Minute)}
	codeMu.Unlock()
	return code
}

// CheckConfirmCode consumes the code for key when it matches.
func CheckConfirmCode(key, code string, now time.Time) bool {
	codeMu.Lock()
	defer codeMu.Unlock()
	p, ok := codeStore[key]
	if !ok || now.After(p.expires) || p.code != code {
		return false
	}
	delete(codeStore, key)
	return true
}

// ---- pending service replies --------------------------------
// After !register/!cs the service answers the bot privately
// (Ergo/Atheme/Anope answer with NOTICE, often many lines).
// Márkus, 2026-12-31: do NOT forward every line — that floods
// the owner. Lines are collected and sent back as ONE short
// summary: at most summaryMaxLines lines, each truncated, the
// rest only counted. One summary per request, never a flood.

const (
	summaryMaxLines  = 8   // lines shown in the summary
	summaryLineRunes = 110 // per-line truncation
	summaryMaxRunes  = 900 // whole summary cap (<= 2 IRC lines)
	collectMaxLines  = 60  // lines counted before giving up
)

type pendingReply struct {
	requester string
	channel   string
	service   string
	expires   time.Time
	firstAt   time.Time
	lines     []string
	total     int
	timer     *time.Timer
	send      func(requester, summary string)
}

var (
	replyMu    sync.Mutex
	replyStore = map[string]*pendingReply{}
)

// ExpectReply remembers who asked, per bot/network key. send
// delivers the one-line summary privately to the requester;
// it may be nil (then lines are only counted, for tests).
func ExpectReply(key, requester, channel string, now time.Time,
	send ...func(requester, summary string)) {
	replyMu.Lock()
	if old, ok := replyStore[key]; ok && old.timer != nil {
		old.timer.Stop()
	}
	p := &pendingReply{
		requester: requester, channel: channel,
		expires: now.Add(2 * time.Minute),
	}
	if len(send) > 0 {
		p.send = send[0]
	}
	replyStore[key] = p
	replyMu.Unlock()
}

// CollectReply buffers one private service answer line and
// reports whether a request was pending (line consumed).
// The summary is flushed after a short quiet period, or at
// most 5 seconds after the first line, whichever comes first.
func CollectReply(key, service, line string, now time.Time) bool {
	// A pending sole-op cycle check consumes service lines first.
	if collectOpCheckLine(key, line) {
		return true
	}
	replyMu.Lock()
	p, ok := replyStore[key]
	if !ok || now.After(p.expires) {
		if ok {
			if p.timer != nil {
				p.timer.Stop()
			}
			delete(replyStore, key)
		}
		replyMu.Unlock()
		return false
	}
	if p.service == "" {
		p.service = service
	}
	if p.firstAt.IsZero() {
		p.firstAt = now
	}
	p.total++
	if clean := cleanSummaryLine(line); clean != "" &&
		len(p.lines) < collectMaxLines {
		p.lines = append(p.lines, clean)
	}
	// Keep the window open while the service is answering.
	p.expires = now.Add(30 * time.Second)
	delay := 1200 * time.Millisecond
	if until := time.Until(p.firstAt.Add(5 * time.Second)); until < delay {
		delay = until
	}
	if delay < 0 {
		delay = 0
	}
	if p.timer != nil {
		p.timer.Stop()
	}
	p.timer = time.AfterFunc(delay, func() { flushReply(key) })
	replyMu.Unlock()
	return true
}

func flushReply(key string) {
	replyMu.Lock()
	p, ok := replyStore[key]
	if ok {
		delete(replyStore, key)
	}
	replyMu.Unlock()
	if !ok || p.send == nil || p.total == 0 {
		return
	}
	p.send(p.requester, SummarizeReply(p.service, p.channel, p.lines, p.total))
}

// SummarizeReply builds the single short summary message.
func SummarizeReply(service, channel string, lines []string, total int) string {
	if service == "" {
		service = "ChanServ"
	}
	head := "📬 " + service
	if channel != "" {
		head += " " + channel
	}
	head += ": "
	shown := lines
	if len(shown) > summaryMaxLines {
		shown = shown[:summaryMaxLines]
	}
	parts := make([]string, 0, len(shown))
	for _, l := range shown {
		parts = append(parts, truncateRunes(l, summaryLineRunes))
	}
	out := head + strings.Join(parts, " | ")
	if omitted := total - len(parts); omitted > 0 {
		out += fmt.Sprintf(" | …(+%d more lines)", omitted)
	}
	return truncateRunes(out, summaryMaxRunes)
}

// cleanSummaryLine strips IRC formatting and decoration-only
// lines so the summary carries only real content.
func cleanSummaryLine(line string) string {
	var b strings.Builder
	for _, r := range line {
		switch {
		case r == '\x02' || r == '\x0f' || r == '\x16' ||
			r == '\x1d' || r == '\x1f' || r == '\x1e':
			// bold/reset/reverse/italic/underline/strike
		case r == '\x03':
			// colour: swallow following digits/comma below
			b.WriteRune('\x03')
		default:
			b.WriteRune(r)
		}
	}
	s := b.String()
	// Remove colour codes: \x03 optionally followed by fg[,bg].
	for {
		i := strings.IndexByte(s, '\x03')
		if i < 0 {
			break
		}
		j := i + 1
		for j < len(s) && j <= i+2 && s[j] >= '0' && s[j] <= '9' {
			j++
		}
		if j < len(s) && s[j] == ',' {
			k := j + 1
			for k < len(s) && k <= j+2 && s[k] >= '0' && s[k] <= '9' {
				k++
			}
			if k > j+1 {
				j = k
			}
		}
		s = s[:i] + s[j:]
	}
	s = strings.Join(strings.Fields(s), " ")
	// Decoration-only lines (***, ---, ===) carry nothing.
	if strings.Trim(s, "*-=_~ ") == "" {
		return ""
	}
	return s
}

func truncateRunes(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	if max <= 1 {
		return string(r[:max])
	}
	return string(r[:max-1]) + "…"
}

// TakeReply is kept for compatibility: it reports the pending
// requester without consuming the collection window.
func TakeReply(key string, now time.Time) (requester, channel string) {
	replyMu.Lock()
	defer replyMu.Unlock()
	p, ok := replyStore[key]
	if !ok || now.After(p.expires) {
		return "", ""
	}
	return p.requester, p.channel
}

// IsServiceNick reports ChanServ/X senders.
func IsServiceNick(nick string) bool {
	switch strings.ToLower(strings.TrimSpace(nick)) {
	case "chanserv", "x", "cs":
		return true
	}
	return false
}
