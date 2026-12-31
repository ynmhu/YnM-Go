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

// Package privatwatch: Márkus kérése (2026-12-31) — ami a botnak
// privátban jön (nem jelszó), CTCP kérések, és a panelben beállított
// kulcsszavakat tartalmazó csatornaüzenetek (főbot + minden slave,
// minden hálózat/szoba) a fő szerver #YnM-Go-Privat szobájába
// másolódnak, formátum:
//
//	Markus: Ezt írták [Undernet][BotNick][#ASAD] : Jozsi : szöveg
//
// Érzékeny parancs (login/pass/chgpass/owner/apitoken/meghivo/msg…)
// tartalma SOHA nem megy ki, csak maszkolt jelzés. WhatsApp privát
// nem kerül IRC-re. Saját bot/puppet/relay loop kihagyva, flood- és
// duplikációvédelem van.
package privatwatch

import (
	"fmt"
	"log"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"

	"gopkg.in/yaml.v3"
)

// ConfigPath: panel (Bot Control) által írt, bot által figyelt fájl.
// Mentés után restart nélkül érvényes (mtime cache).
const ConfigPath = "YnMConfig/privat-watch.yaml"

type Config struct {
	Enabled   bool     `yaml:"enabled" json:"enabled"`
	Channel   string   `yaml:"channel" json:"channel"`
	OwnerName string   `yaml:"owner_name" json:"owner_name"`
	Keywords  []string `yaml:"keywords" json:"keywords"`
}

func DefaultConfig() Config {
	return Config{
		Enabled:   true,
		Channel:   "#YnM-Go-Privat",
		OwnerName: "Markus",
		Keywords: []string{
			"ynm*", "markus", "*lasfierbinti*", "nagy loszóró",
		},
	}
}

var (
	cfgMu     sync.Mutex
	cfgCache  Config
	cfgMtime  time.Time
	cfgLoaded bool
)

// LoadConfig reads the panel-written config (mtime-cached). Missing
// or broken file = defaults, so the watch works out of the box.
func LoadConfig() Config {
	cfgMu.Lock()
	defer cfgMu.Unlock()
	st, err := os.Stat(ConfigPath)
	if err != nil {
		if !cfgLoaded {
			cfgCache = DefaultConfig()
			cfgLoaded = true
		}
		return cfgCache
	}
	if cfgLoaded && st.ModTime().Equal(cfgMtime) {
		return cfgCache
	}
	data, err := os.ReadFile(ConfigPath)
	if err != nil {
		return cfgCache
	}
	cfg := DefaultConfig()
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return cfgCache
	}
	cfg = NormalizeConfig(cfg)
	cfgCache, cfgMtime, cfgLoaded = cfg, st.ModTime(), true
	return cfg
}

// SaveConfig validates and atomically writes the config (0600).
func SaveConfig(cfg Config) (Config, error) {
	cfg = NormalizeConfig(cfg)
	// Üres szoba = nincs kiválasztva: figyelés deaktiválva (Márkus).
	if cfg.Channel != "" && !channelRe.MatchString(cfg.Channel) {
		return cfg, fmt.Errorf("channel: # jellel kezdődő csatorna kell")
	}
	if cfg.OwnerName == "" || len(cfg.OwnerName) > 32 || strings.ContainsAny(cfg.OwnerName, " \t\r\n:") {
		return cfg, fmt.Errorf("owner_name: egy szó, max 32 karakter")
	}
	if len(cfg.Keywords) > 100 {
		return cfg, fmt.Errorf("keywords: max 100 szó")
	}
	for _, k := range cfg.Keywords {
		if len(k) < 2 || len(k) > 64 {
			return cfg, fmt.Errorf("keywords: minden szó 2-64 karakter")
		}
	}
	data, err := yaml.Marshal(cfg)
	if err != nil {
		return cfg, err
	}
	dir := filepath.Dir(ConfigPath)
	tmp, err := os.CreateTemp(dir, ".privat-watch-*.tmp")
	if err != nil {
		return cfg, err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return cfg, err
	}
	if err := tmp.Chmod(0600); err != nil {
		tmp.Close()
		return cfg, err
	}
	if err := tmp.Close(); err != nil {
		return cfg, err
	}
	if err := os.Rename(tmpName, ConfigPath); err != nil {
		return cfg, err
	}
	cfgMu.Lock()
	cfgCache, cfgLoaded = cfg, true
	if st, err := os.Stat(ConfigPath); err == nil {
		cfgMtime = st.ModTime()
	}
	cfgMu.Unlock()
	return cfg, nil
}

var channelRe = regexp.MustCompile(`^[#&][^\s,\x07]{1,49}$`)

func NormalizeConfig(cfg Config) Config {
	d := DefaultConfig()
	cfg.Channel = strings.TrimSpace(cfg.Channel)
	if cfg.Channel == "" {
		cfg.Enabled = false // szoba nélkül nem aktiválható
	}
	cfg.OwnerName = strings.TrimSpace(cfg.OwnerName)
	if cfg.OwnerName == "" {
		cfg.OwnerName = d.OwnerName
	}
	seen := map[string]bool{}
	out := cfg.Keywords[:0]
	for _, k := range cfg.Keywords {
		k = strings.TrimSpace(k)
		if k == "" || seen[Fold(k)] {
			continue
		}
		seen[Fold(k)] = true
		out = append(out, k)
	}
	cfg.Keywords = out
	return cfg
}

// Fold: kisbetű + ékezet nélkül, kulcsszó-egyezéshez.
func Fold(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		switch r {
		case 'á', 'à', 'â', 'ä', 'ă':
			r = 'a'
		case 'é', 'è', 'ê', 'ë':
			r = 'e'
		case 'í', 'ì', 'î', 'ï':
			r = 'i'
		case 'ó', 'ò', 'ô', 'ö', 'ő':
			r = 'o'
		case 'ú', 'ù', 'û', 'ü', 'ű':
			r = 'u'
		case 'ș', 'ş':
			r = 's'
		case 'ț', 'ţ':
			r = 't'
		case 'ç':
			r = 'c'
		case 'ñ':
			r = 'n'
		}
		b.WriteRune(r)
	}
	return b.String()
}

// MatchKeyword returns the matched keyword (panel form) or "".
// Kis/nagybetű és ékezet érzéketlen. Wildcard * bárhol:
//
//	ynm*            -> ynm kezdetű szó (ynm-go, ynmgo, ynm.go, ynmgorila)
//	*lasfierbinti*  -> részszöveg bárhol
//	ynm*bot         -> ynm kezdet, utána bármi, majd bot
//
// Csillag nélkül részszöveg-egyezés (régi viselkedés).
func MatchKeyword(cfg Config, text string) string {
	folded := Fold(text)
	for _, k := range cfg.Keywords {
		if k != "" && matchPattern(Fold(k), folded) {
			return k
		}
	}
	return ""
}

func matchPattern(pattern, foldedText string) bool {
	if !strings.Contains(pattern, "*") {
		return strings.Contains(foldedText, pattern)
	}
	// Regex: * -> .*, többi escape. Ha nem * -gal kezdődik,
	// szóhatár kell elé (ynm* ne találja meg: xynm).
	var b strings.Builder
	if !strings.HasPrefix(pattern, "*") {
		b.WriteString("(^|[^a-z0-9])")
	}
	for _, part := range strings.Split(pattern, "*") {
		if b.Len() > 0 && !strings.HasSuffix(b.String(), ")") && !strings.HasSuffix(b.String(), ".*") {
			b.WriteString(".*")
		} else if strings.HasSuffix(b.String(), ")") && part == "" {
			// vezető üres rész nem lehet (nem *-gal kezdődik)
		} else if b.Len() > 0 && strings.HasSuffix(b.String(), ".*") {
			// már ott a .*
		}
		b.WriteString(regexp.QuoteMeta(part))
		b.WriteString(".*")
	}
	re, err := regexp.Compile(b.String())
	if err != nil {
		return false
	}
	return re.MatchString(foldedText)
}

// sensitiveCommands: tartalmuk soha nem másolódik, csak a parancs
// neve maszkolva.
var sensitiveCommands = map[string]bool{
	"login": true, "logout": true, "pass": true, "password": true,
	"setpass": true, "chgpass": true, "forgetpass": true,
	"owner": true, "apitoken": true, "api": true, "token": true,
	"meghivo": true, "meghívó": true, "invite": true,
	"msg": true, "fb": true, "auth": true, "session": true,
	"die": true, "add": true, "setmail": true,
}

// SensitiveCommandName returns the command name if text is a
// sensitive command in any prefix/bare/nick-addressed form.
func SensitiveCommandName(text string) string {
	fields := strings.Fields(strings.TrimSpace(text))
	if len(fields) == 0 {
		return ""
	}
	idx := 0
	first := strings.ToLower(strings.TrimSuffix(strings.TrimSuffix(strings.TrimPrefix(fields[0], "@"), ":"), ","))
	if (strings.HasPrefix(first, "ynm-") || first == "ynm") && len(fields) >= 2 {
		idx = 1
	}
	cmd := Fold(fields[idx])
	cmd = strings.TrimPrefix(strings.TrimPrefix(strings.TrimPrefix(cmd, "!"), "."), "-")
	if sensitiveCommands[cmd] {
		return cmd
	}
	return ""
}

var secretInlineRe = regexp.MustCompile(`(?i)\b(password|passwd|jelszo|jelszó|token|secret|api[-_ ]?key)\s*[:=]?\s*\S+`)

// CleanText strips IRC formatting/control chars, masks inline
// secrets, flattens lines and truncates.
func CleanText(text string) string {
	text = secretInlineRe.ReplaceAllString(text, "$1 ***")
	var b strings.Builder
	for _, r := range text {
		if r == '\r' || r == '\n' || r == '\t' {
			b.WriteRune(' ')
			continue
		}
		if unicode.IsControl(r) || (r >= 0x02 && r <= 0x1f) {
			continue
		}
		b.WriteRune(r)
	}
	out := strings.Join(strings.Fields(b.String()), " ")
	if len([]rune(out)) > 400 {
		out = string([]rune(out)[:400]) + "…"
	}
	return out
}

// Event is one thing worth copying to the privat channel.
type Event struct {
	Kind    string // keyword | private | ctcp
	Network string // pl. Undernet, Libera, YnM
	BotNick string // melyik bot kapta/látta
	Channel string // szoba, privátnál ""
	Nick    string
	Host    string // hostmask, ha van
	Text    string
	CTCP    string // VERSION/PING/…
}

// Format renders the line exactly in Márkus's form.
func Format(cfg Config, ev Event) string {
	owner := cfg.OwnerName
	if owner == "" {
		owner = "Markus"
	}
	network := ev.Network
	if network == "" {
		network = "YnM"
	}
	bot := ev.BotNick
	if bot == "" {
		bot = "YnM-Muse"
	}
	switch ev.Kind {
	case "ctcp":
		return fmt.Sprintf("%s: CTCP %s [%s][%s] : %s (%s)",
			owner, strings.ToUpper(ev.CTCP), network, bot, ev.Nick, hostOnly(ev.Host))
	case "private":
		return fmt.Sprintf("%s: Ezt írták privátban [%s][%s] : %s : %s",
			owner, network, bot, ev.Nick, CleanText(ev.Text))
	default: // keyword
		return fmt.Sprintf("%s: Ezt írták [%s][%s][%s] : %s : %s",
			owner, network, bot, ev.Channel, ev.Nick, CleanText(ev.Text))
	}
}

func hostOnly(hostmask string) string {
	if i := strings.LastIndex(hostmask, "@"); i >= 0 {
		return hostmask[i+1:]
	}
	if hostmask == "" {
		return "?"
	}
	return hostmask
}

// ParseCTCP extracts the CTCP command from a \001…\001 text.
func ParseCTCP(text string) (cmd, args string, ok bool) {
	if len(text) < 3 || text[0] != '\001' || text[len(text)-1] != '\001' {
		return "", "", false
	}
	inner := strings.Trim(text, "\001")
	parts := strings.SplitN(inner, " ", 2)
	cmd = strings.ToUpper(strings.TrimSpace(parts[0]))
	if cmd == "" {
		return "", "", false
	}
	if len(parts) > 1 {
		args = parts[1]
	}
	return cmd, args, true
}

// IsOwnBotNick: saját/ismert botok üzenete nem másolódik (loop).
func IsOwnBotNick(nick string) bool {
	low := strings.ToLower(nick)
	for _, p := range []string{"ynm-", "ynm_", "bt-", "q-"} {
		if strings.HasPrefix(low, p) {
			return true
		}
	}
	switch low {
	case "ynm", "ynm-beta", "ynm-go", "chanserv", "nickserv", "memoserv", "hostserv", "operserv", "botserv":
		return true
	}
	return false
}

// IsOwnerNick: Márkus saját nickjei kulcsszóra nem riasztanak.
func IsOwnerNick(nick string) bool {
	switch strings.ToLower(nick) {
	case "ml", "csibesz", "markus", "márkus":
		return true
	}
	return false
}

// --- flood + dedup (közös főbot/slave jelentésekre) ---

var (
	floodMu    sync.Mutex
	seenLines  = map[string]time.Time{}
	senderHits = map[string][]time.Time{}
	globalHits []time.Time
)

// Allow applies dedup (same line 60s) and flood limits
// (sender 5/min, global 20/min). now is injectable for tests.
func Allow(key, sender string, now time.Time) bool {
	floodMu.Lock()
	defer floodMu.Unlock()
	for k, t := range seenLines {
		if now.Sub(t) > time.Minute {
			delete(seenLines, k)
		}
	}
	if _, dup := seenLines[key]; dup {
		return false
	}
	cut := now.Add(-time.Minute)
	hits := senderHits[sender][:0]
	for _, t := range senderHits[sender] {
		if t.After(cut) {
			hits = append(hits, t)
		}
	}
	senderHits[sender] = hits
	if len(hits) >= 5 {
		return false
	}
	g := globalHits[:0]
	for _, t := range globalHits {
		if t.After(cut) {
			g = append(g, t)
		}
	}
	globalHits = g
	if len(g) >= 20 {
		return false
	}
	seenLines[key] = now
	senderHits[sender] = append(hits, now)
	globalHits = append(g, now)
	return true
}

// NetworkLabel pretty-prints a server host/name.
func NetworkLabel(server string) string {
	low := strings.ToLower(server)
	switch {
	case strings.Contains(low, "undernet"):
		return "Undernet"
	case strings.Contains(low, "libera"):
		return "Libera"
	case strings.Contains(low, "ruschat"):
		return "RusChat"
	case strings.Contains(low, "ircluxe") || strings.Contains(low, "luxe"):
		return "IRCLuxe"
	case strings.Contains(low, "ircnet"):
		return "IRCnet"
	case strings.Contains(low, "ncore"):
		return "nCore"
	case strings.Contains(low, "ynm"):
		return "YnM"
	case server == "":
		return "YnM"
	default:
		return server
	}
}

// Observe decides and sends one copy line. send(channel, line) is
// the main bot's NoRelay sender; join(channel) ensures membership.
// Returns true if a line was sent.
func Observe(ev Event, send func(channel, line string), join func(channel string) bool) bool {
	cfg := LoadConfig()
	if !cfg.Enabled || send == nil {
		return false
	}
	if ev.Nick == "" || IsOwnBotNick(ev.Nick) {
		return false
	}
	if strings.EqualFold(ev.Channel, cfg.Channel) {
		return false
	}
	isPrivate := ev.Channel == "" || (!strings.HasPrefix(ev.Channel, "#") && !strings.HasPrefix(ev.Channel, "&"))
	if ctcp, _, ok := ParseCTCP(ev.Text); ok {
		ev.Kind, ev.CTCP = "ctcp", ctcp
	} else if isPrivate {
		ev.Kind = "private"
		if cmd := SensitiveCommandName(ev.Text); cmd != "" {
			ev.Text = "🔐 érzékeny parancs maszkolva: !" + cmd + " ***"
		}
	} else {
		if IsOwnerNick(ev.Nick) {
			return false
		}
		if MatchKeyword(cfg, ev.Text) == "" {
			return false
		}
		ev.Kind = "keyword"
		if cmd := SensitiveCommandName(ev.Text); cmd != "" {
			ev.Text = "🔐 érzékeny parancs maszkolva: !" + cmd + " ***"
		}
	}
	line := Format(cfg, ev)
	log.Printf("[PrivatWatch] %s", line)
	key := ev.Network + "|" + ev.Channel + "|" + ev.Nick + "|" + line
	if !Allow(key, ev.Network+"/"+ev.Nick, time.Now()) {
		return false
	}
	if join != nil && !join(cfg.Channel) {
		// Még nem vagyunk bent: join után késleltetve küldünk,
		// különben a szerver +n miatt eldobja az üzenetet.
		go func() {
			time.Sleep(5 * time.Second)
			send(cfg.Channel, line)
		}()
		return true
	}
	send(cfg.Channel, line)
	return true
}

// --- weboldal/panel belépés jelzése (Márkus, 2026-12-31) ---
//
// Sikeres (és sikertelen) panel belépéskor rövid sor megy a
// private watch célcsatornájába, pl.:
//
//	Markus: 🔐 Weboldal belépés [panel]: Markus (owner) – 16:35
//	Markus: ⚠️ Sikertelen weboldal belépés [panel]: Valaki – 16:35
//
// Jelszó/token/session SOHA nem kerül bele. IP csak maszkolva,
// loopback/privát cím egyáltalán nem. Ugyanaz a felhasználó
// 5 percen belüli ismételt belépése nem küld újra.

type WebLoginEvent struct {
	Username string
	Role     string // sikeresnél, pl. owner/admin/vip
	Method   string // panel | oauth
	Success  bool
	IP       string // nyers cím, csak maszkolva jelenhet meg
}

// MaskIP: IPv4 utolsó oktett nélkül, IPv6 első két csoport.
// Loopback/privát/érvénytelen címre "" (nem írjuk ki).
func MaskIP(raw string) string {
	host := strings.TrimSpace(raw)
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	// X-Forwarded-For lista esetén az első cím számít.
	if i := strings.Index(host, ","); i >= 0 {
		host = strings.TrimSpace(host[:i])
	}
	host = strings.Trim(host, "[]")
	ip := net.ParseIP(host)
	if ip == nil || ip.IsLoopback() || ip.IsPrivate() || ip.IsUnspecified() {
		return ""
	}
	if v4 := ip.To4(); v4 != nil {
		return fmt.Sprintf("%d.%d.%d.*", v4[0], v4[1], v4[2])
	}
	parts := strings.Split(ip.String(), ":")
	if len(parts) >= 2 {
		return parts[0] + ":" + parts[1] + ":*"
	}
	return ""
}

// FormatWebLogin renders the privat-room line for a web login.
func FormatWebLogin(cfg Config, ev WebLoginEvent, now time.Time) string {
	owner := cfg.OwnerName
	if owner == "" {
		owner = "Markus"
	}
	method := "panel"
	if ev.Method == "oauth" {
		method = "YnM Auth"
	}
	user := CleanText(ev.Username)
	if user == "" {
		user = "?"
	}
	if len([]rune(user)) > 32 {
		user = string([]rune(user)[:32])
	}
	var line string
	if ev.Success {
		role := CleanText(ev.Role)
		if role != "" {
			line = fmt.Sprintf("%s: 🔐 Weboldal belépés [%s]: %s (%s) – %s",
				owner, method, user, role, now.Format("15:04"))
		} else {
			line = fmt.Sprintf("%s: 🔐 Weboldal belépés [%s]: %s – %s",
				owner, method, user, now.Format("15:04"))
		}
	} else {
		line = fmt.Sprintf("%s: ⚠️ Sikertelen weboldal belépés [%s]: %s – %s",
			owner, method, user, now.Format("15:04"))
	}
	if masked := MaskIP(ev.IP); masked != "" {
		line += " · IP " + masked
	}
	return line
}

var (
	webLoginMu   sync.Mutex
	webLoginSeen = map[string]time.Time{}
)

// webLoginDedupe: ugyanaz a user+eredmény+módszer 5 percig egyszer.
func webLoginDedupe(ev WebLoginEvent, now time.Time) bool {
	webLoginMu.Lock()
	defer webLoginMu.Unlock()
	for k, t := range webLoginSeen {
		if now.Sub(t) > 5*time.Minute {
			delete(webLoginSeen, k)
		}
	}
	key := strings.ToLower(ev.Username) + "|" + ev.Method
	if ev.Success {
		key += "|ok"
	} else {
		key += "|fail"
	}
	if _, dup := webLoginSeen[key]; dup {
		return false
	}
	webLoginSeen[key] = now
	return true
}

// NotifyWebLogin sends one web-login line to the private watch
// channel, respecting its config (disabled/no channel = nothing).
// send/join are the main bot's NoRelay sender and join helper,
// same as Observe. Returns true if a line was sent.
func NotifyWebLogin(ev WebLoginEvent, send func(channel, line string), join func(channel string) bool) bool {
	cfg := LoadConfig()
	if !cfg.Enabled || cfg.Channel == "" || send == nil {
		return false
	}
	now := time.Now()
	if !webLoginDedupe(ev, now) {
		return false
	}
	line := FormatWebLogin(cfg, ev, now)
	if !Allow("weblogin|"+line, "weblogin/"+strings.ToLower(ev.Username), now) {
		return false
	}
	log.Printf("[PrivatWatch] %s", line)
	if join != nil && !join(cfg.Channel) {
		go func() {
			time.Sleep(5 * time.Second)
			send(cfg.Channel, line)
		}()
		return true
	}
	send(cfg.Channel, line)
	return true
}
