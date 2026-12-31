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

package ynm

import (
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"log"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/emersion/go-imap"
	"github.com/emersion/go-imap/client"
	"gopkg.in/yaml.v3"

	"git.ynm.hu/markus/YnM-Go/YnMIrC"
)

const mailwatchConfigPath = "./YnMConfig/mailwatch.yaml"

// --------------------------------------------------
// KONFIG
// --------------------------------------------------

type MailRule struct {
	Name   string   `yaml:"name"`
	From   string   `yaml:"from"`
	Regex  string   `yaml:"regex"`
	Format string   `yaml:"format"`
	Notify []string `yaml:"notify"`

	re *regexp.Regexp
}

type MailwatchConfig struct {
	IMAPHost     string `yaml:"imap_host"`
	IMAPPort     int    `yaml:"imap_port"`
	IMAPUser     string `yaml:"imap_user"`
	IMAPPassword string `yaml:"imap_password"`
	Mailbox      string `yaml:"mailbox"`

	PollIntervalSeconds     int    `yaml:"poll_interval_seconds"`
	TimeoutSeconds          int    `yaml:"timeout_seconds"`
	StateFile               string `yaml:"state_file"`
	LogFile                 string `yaml:"log_file"`
	SkipExistingOnFirstRun  *bool  `yaml:"skip_existing_on_first_run"`

	Rules []*MailRule `yaml:"rules"`
}

func (c *MailwatchConfig) skipExisting() bool {
	return c.SkipExistingOnFirstRun == nil || *c.SkipExistingOnFirstRun
}

func LoadMailwatchConfig() (*MailwatchConfig, error) {
	data, err := os.ReadFile(mailwatchConfigPath)
	if err != nil {
		return nil, fmt.Errorf("nem sikerült megnyitni a config fájlt (%s): %w", mailwatchConfigPath, err)
	}
	var cfg MailwatchConfig
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("YAML feldolgozási hiba: %w", err)
	}

	cfg.IMAPHost = strings.TrimSpace(cfg.IMAPHost)
	cfg.IMAPUser = strings.TrimSpace(cfg.IMAPUser)
	// a Google az alkalmazásjelszót szóközökkel jeleníti meg
	cfg.IMAPPassword = strings.ReplaceAll(strings.TrimSpace(cfg.IMAPPassword), " ", "")

	if cfg.IMAPHost == "" || cfg.IMAPUser == "" {
		return nil, fmt.Errorf("imap_host / imap_user nincs megadva")
	}
	if cfg.IMAPPassword == "" || cfg.IMAPPassword == "ide_az_alkalmazasjelszo" {
		return nil, fmt.Errorf("imap_password nincs beállítva (Gmail alkalmazásjelszó kell)")
	}
	if cfg.IMAPPort <= 0 {
		cfg.IMAPPort = 993
	}
	if cfg.Mailbox == "" {
		cfg.Mailbox = "INBOX"
	}
	if cfg.PollIntervalSeconds < 15 {
		cfg.PollIntervalSeconds = 60
	}
	if cfg.TimeoutSeconds <= 0 {
		cfg.TimeoutSeconds = 20
	}
	if cfg.StateFile == "" {
		cfg.StateFile = "./data/mailwatch_seen.json"
	}
	if cfg.LogFile == "" {
		cfg.LogFile = "./data/mailwatch.log"
	}

	var valid []*MailRule
	for _, r := range cfg.Rules {
		r.Name = strings.TrimSpace(r.Name)
		r.From = strings.TrimSpace(r.From)
		if r.From == "" || r.Regex == "" || r.Format == "" {
			log.Printf("[Mailwatch] hibás szabály kihagyva: %q", r.Name)
			continue
		}
		var targets []string
		for _, t := range r.Notify {
			t = strings.TrimSpace(t)
			if t != "" && t != "IDE_A_NICKED" {
				targets = append(targets, t)
			}
		}
		if len(targets) == 0 {
			log.Printf("[Mailwatch] a(z) %q szabálynál nincs célcsatorna/nick (notify), kihagyva", r.Name)
			continue
		}
		r.Notify = targets
		re, err := regexp.Compile(r.Regex)
		if err != nil {
			return nil, fmt.Errorf("a(z) %q szabály regexe hibás: %w", r.Name, err)
		}
		r.re = re
		valid = append(valid, r)
	}
	if len(valid) == 0 {
		return nil, fmt.Errorf("nincs érvényes szabály a rules alatt")
	}
	cfg.Rules = valid
	return &cfg, nil
}

// --------------------------------------------------
// FELDOLGOZOTT LEVELEK TÁROLÁSA
// --------------------------------------------------

type mailSeenStore struct {
	mu      sync.Mutex
	path    string
	ids     map[string]time.Time
	existed bool // volt-e már state fájl induláskor
}

func loadMailSeen(path string) *mailSeenStore {
	s := &mailSeenStore{path: path, ids: make(map[string]time.Time)}
	if data, err := os.ReadFile(path); err == nil {
		s.existed = true
		if err := json.Unmarshal(data, &s.ids); err != nil {
			log.Printf("[Mailwatch] state fájl hiba, üres állapottal indulok: %v", err)
			s.ids = make(map[string]time.Time)
		}
	}
	return s
}

func (s *mailSeenStore) has(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.ids[id]
	return ok
}

func (s *mailSeenStore) add(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ids[id] = time.Now()
}

func (s *mailSeenStore) save() {
	s.mu.Lock()
	defer s.mu.Unlock()

	// 60 napnál régebbi bejegyzések törlése
	cutoff := time.Now().AddDate(0, 0, -60)
	for id, t := range s.ids {
		if t.Before(cutoff) {
			delete(s.ids, id)
		}
	}
	data, err := json.MarshalIndent(s.ids, "", "  ")
	if err != nil {
		return
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0600); err != nil {
		log.Printf("[Mailwatch] state mentési hiba: %v", err)
		return
	}
	if err := os.Rename(tmp, s.path); err != nil {
		log.Printf("[Mailwatch] state mentési hiba: %v", err)
	}
	s.existed = true
}

// --------------------------------------------------
// LEVÉL FELDOLGOZÁS
// --------------------------------------------------

var (
	mailStyleRe = regexp.MustCompile(`(?is)<style.*?</style>`)
	mailTagRe   = regexp.MustCompile(`(?s)<[^>]*>`)
	mailSpaceRe = regexp.MustCompile(`\s+`)
)

func mailDecodeCTE(r io.Reader, cte string) io.Reader {
	switch strings.ToLower(strings.TrimSpace(cte)) {
	case "quoted-printable":
		return quotedprintable.NewReader(r)
	case "base64":
		return base64.NewDecoder(base64.StdEncoding, r)
	}
	return r
}

// mailExtractBody kivonja a szöveges törzset; kind: 2 = html, 1 = plain, 0 = semmi.
func mailExtractBody(h mail.Header, body io.Reader) (string, int) {
	ct, params, err := mime.ParseMediaType(h.Get("Content-Type"))
	if err != nil {
		ct = "text/plain"
	}

	if strings.HasPrefix(ct, "multipart/") {
		mr := multipart.NewReader(body, params["boundary"])
		best, bestKind := "", 0
		for {
			part, err := mr.NextPart()
			if err != nil {
				break
			}
			s, k := mailExtractBody(mail.Header(part.Header), part)
			if k > bestKind {
				best, bestKind = s, k
			}
		}
		return best, bestKind
	}

	kind := 0
	switch {
	case strings.HasPrefix(ct, "text/html"):
		kind = 2
	case strings.HasPrefix(ct, "text/plain"):
		kind = 1
	default:
		return "", 0
	}
	b, err := io.ReadAll(mailDecodeCTE(body, h.Get("Content-Transfer-Encoding")))
	if err != nil {
		return "", 0
	}
	return string(b), kind
}

// mailPlainText: <style> és tagek ki, entitások fel, szóközök össze.
func mailPlainText(raw string, isHTML bool) string {
	txt := raw
	if isHTML {
		txt = mailStyleRe.ReplaceAllString(txt, "")
		txt = mailTagRe.ReplaceAllString(txt, " ")
	}
	txt = html.UnescapeString(txt)
	txt = strings.ReplaceAll(txt, "\u00a0", " ")
	return strings.TrimSpace(mailSpaceRe.ReplaceAllString(txt, " "))
}

// mailParse beolvassa a nyers levelet, visszaadja a Message-ID-t és a megtisztított szöveget.
func mailParse(raw io.Reader) (msgID, text string, err error) {
	msg, err := mail.ReadMessage(raw)
	if err != nil {
		return "", "", err
	}
	msgID = strings.TrimSpace(msg.Header.Get("Message-ID"))
	body, kind := mailExtractBody(msg.Header, msg.Body)
	return msgID, mailPlainText(body, kind == 2), nil
}

func (r *MailRule) render(text string) (string, bool) {
	m := r.re.FindStringSubmatch(text)
	if m == nil {
		return "", false
	}
	pairs := make([]string, 0, len(m)*2)
	for i, g := range m {
		pairs = append(pairs, fmt.Sprintf("{%d}", i), strings.TrimSpace(g))
	}
	return strings.NewReplacer(pairs...).Replace(r.Format), true
}

// --------------------------------------------------
// PLUGIN
// --------------------------------------------------

type MailwatchPlugin struct {
	bot *YnMIrC.Client

	mu     sync.Mutex
	config *MailwatchConfig
	cfgMod time.Time

	seen    *mailSeenStore
	logMu   sync.Mutex
	pollMu  sync.Mutex
	stop    chan struct{}
	stopOne sync.Once
}

func NewMailwatchPlugin(bot *YnMIrC.Client) (*MailwatchPlugin, error) {
	cfg, err := LoadMailwatchConfig()
	if err != nil {
		return nil, err
	}
	p := &MailwatchPlugin{
		bot:    bot,
		config: cfg,
		seen:   loadMailSeen(cfg.StateFile),
		stop:   make(chan struct{}),
	}
	if info, err := os.Stat(mailwatchConfigPath); err == nil {
		p.cfgMod = info.ModTime()
	}
	return p, nil
}

func (p *MailwatchPlugin) Name() string { return "Mailwatch" }

func (p *MailwatchPlugin) currentConfig() *MailwatchConfig {
	p.mu.Lock()
	defer p.mu.Unlock()

	if info, err := os.Stat(mailwatchConfigPath); err == nil && info.ModTime().After(p.cfgMod) {
		p.cfgMod = info.ModTime()
		if cfg, err := LoadMailwatchConfig(); err != nil {
			log.Printf("[Mailwatch] config újratöltési hiba, a régi marad: %v", err)
		} else {
			p.config = cfg
			log.Printf("[Mailwatch] config újratöltve (%d szabály)", len(cfg.Rules))
		}
	}
	return p.config
}

func (p *MailwatchPlugin) Start() {
	go func() {
		ticker := time.NewTicker(10 * time.Second)
		defer ticker.Stop()

		var last time.Time
		first := true
		for {
			select {
			case <-ticker.C:
			case <-p.stop:
				return
			}
			cfg := p.currentConfig()
			interval := time.Duration(cfg.PollIntervalSeconds) * time.Second
			if !last.IsZero() && time.Since(last) < interval-time.Second {
				continue
			}
			last = time.Now()
			if err := p.poll(cfg, first); err != nil {
				log.Printf("[Mailwatch] hiba: %v", err)
			}
			first = false
		}
	}()
}

func (p *MailwatchPlugin) Stop() {
	p.stopOne.Do(func() { close(p.stop) })
}

func (p *MailwatchPlugin) HandleMessage(msg YnMIrC.Message) string { return "" }
func (p *MailwatchPlugin) OnTick() []YnMIrC.Message               { return nil }

func (p *MailwatchPlugin) poll(cfg *MailwatchConfig, first bool) error {
	p.pollMu.Lock()
	defer p.pollMu.Unlock()

	timeout := time.Duration(cfg.TimeoutSeconds) * time.Second
	addr := fmt.Sprintf("%s:%d", cfg.IMAPHost, cfg.IMAPPort)

	conn, err := tls.DialWithDialer(&net.Dialer{Timeout: timeout}, "tcp", addr, &tls.Config{ServerName: cfg.IMAPHost})
	if err != nil {
		return fmt.Errorf("IMAP kapcsolódás: %w", err)
	}
	conn.SetDeadline(time.Now().Add(timeout)) // csak a greetingre
	c, err := client.New(conn)
	if err != nil {
		conn.Close()
		return fmt.Errorf("IMAP greeting: %w", err)
	}
	conn.SetDeadline(time.Time{}) // határidő törlése
	c.Timeout = timeout
	defer c.Logout()

	if err := c.Login(cfg.IMAPUser, cfg.IMAPPassword); err != nil {
		return fmt.Errorf("IMAP belépés: %w", err)
	}
	// csak olvasható mód: semmit nem módosítunk a postaládán
	if _, err := c.Select(cfg.Mailbox, true); err != nil {
		return fmt.Errorf("mailbox megnyitása (%s): %w", cfg.Mailbox, err)
	}

	// Első indításkor, ha nincs state fájl: a meglévőket csak megjegyezzük.
	silent := first && !p.seen.existed && cfg.skipExisting()

	for _, rule := range cfg.Rules {
		if err := p.processRule(c, cfg, rule, silent); err != nil {
			log.Printf("[Mailwatch] %s szabály hiba: %v", rule.Name, err)
		}
	}
	p.seen.save()
	return nil
}

func (p *MailwatchPlugin) processRule(c *client.Client, cfg *MailwatchConfig, rule *MailRule, silent bool) error {
	crit := imap.NewSearchCriteria()
	crit.WithoutFlags = []string{imap.SeenFlag}
	crit.Header.Add("From", rule.From)

	uids, err := c.UidSearch(crit)
	if err != nil {
		return fmt.Errorf("keresés: %w", err)
	}
	if len(uids) == 0 {
		return nil
	}

	seqset := new(imap.SeqSet)
	seqset.AddNum(uids...)

	section := &imap.BodySectionName{Peek: true} // BODY.PEEK[]: nem jelöli olvasottnak
	items := []imap.FetchItem{section.FetchItem(), imap.FetchUid}

	ch := make(chan *imap.Message, 10)
	done := make(chan error, 1)
	go func() { done <- c.UidFetch(seqset, items, ch) }()

	for m := range ch {
		lit := m.GetBody(section)
		if lit == nil {
			continue
		}
		id, text, err := mailParse(lit)
		if err != nil {
			log.Printf("[Mailwatch] levél feldolgozási hiba (uid %d): %v", m.Uid, err)
			continue
		}
		if id == "" {
			id = fmt.Sprintf("uid:%s:%d", cfg.Mailbox, m.Uid)
		}
		if p.seen.has(id) {
			continue
		}
		// akár illeszkedik, akár nem, többet nem dolgozzuk fel
		p.seen.add(id)

		out, ok := rule.render(text)
		if !ok {
			p.appendLog(cfg, fmt.Sprintf("NOMATCH | %s | %s", rule.Name, id))
			continue
		}
		if silent {
			p.appendLog(cfg, fmt.Sprintf("SKIPPED(first run) | %s | %s", rule.Name, id))
			continue
		}
		for _, target := range rule.Notify {
			if p.bot != nil {
				p.bot.SendMessage(target, out)
			}
		}
		p.appendLog(cfg, fmt.Sprintf("SENT | %s | %s | %s", rule.Name, id, strings.Join(rule.Notify, ",")))
	}
	if err := <-done; err != nil {
		return fmt.Errorf("letöltés: %w", err)
	}
	return nil
}

func (p *MailwatchPlugin) appendLog(cfg *MailwatchConfig, line string) {
	p.logMu.Lock()
	defer p.logMu.Unlock()

	f, err := os.OpenFile(cfg.LogFile, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		log.Printf("[Mailwatch] log fájl hiba: %v", err)
		return
	}
	defer f.Close()
	fmt.Fprintf(f, "[%s] %s\n", time.Now().Format("2006-01-02 15:04:05"), line)
}
