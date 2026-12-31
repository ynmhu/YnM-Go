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

// UptimeSitesPlugin: az YnM szolgáltatások állapotát elsődlegesen az
// Uptime Kuma státusz API-jából figyeli; tartaléknak saját HTTP/DNS
// (IRC-nél belső TLS) ellenőrzést is tart.
//
// Parancsok: !uptime, !uptime oldalak, !oldalak
//   (!uptime bot = a bot saját futási ideje, YnMCmd UptimePlugin)
// Riasztás: #YnM, ha egy monitor offline lesz vagy helyreáll, indokkal.
// Flood védelem: parancs-csatornánként 30 mp cooldown + cache,
// riasztás csak állapotváltásra, 2 egymás utáni sikertelen ellenőrzés után.
// Opcionális config: YnMConfig/uptime.yaml
//   interval_seconds: 120
//   kuma_url: "https://up.ynm.hu"
//   kuma_slug: "ynm"
//   kuma_interval_seconds: 30
//   alert_channels: ["#YnM"]
//   targets: [{name: ynm.hu, url: "https://ynm.hu"}]

import (
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"git.ynm.hu/markus/YnM-Go/YnMAdmin"
	"git.ynm.hu/markus/YnM-Go/YnMIrC"
	"git.ynm.hu/markus/YnM-Go/YnMModule"
	"gopkg.in/yaml.v3"
)

type uptimeTarget struct {
	Name string `yaml:"name"`
	URL  string `yaml:"url"`
	// TLSAddr ha nem üres: HTTP helyett TLS kapcsolatot ellenőrzünk (IRC).
	TLSAddr string `yaml:"tls_addr"`
}

type uptimeSitesConfig struct {
	IntervalSeconds     int            `yaml:"interval_seconds"`
	KumaURL             string         `yaml:"kuma_url"`
	KumaSlug            string         `yaml:"kuma_slug"`
	KumaIntervalSeconds int            `yaml:"kuma_interval_seconds"`
	AlertChannels       []string       `yaml:"alert_channels"`
	Targets             []uptimeTarget `yaml:"targets"`
}

func defaultUptimeTargets() []uptimeTarget {
	return []uptimeTarget{
		{Name: "ynm.hu", URL: "https://ynm.hu"},
		{Name: "legszebbnotak.hu", URL: "https://legszebbnotak.hu"},
		{Name: "ynm-go", URL: "https://ynm-go.ynm.hu"},
		{Name: "media", URL: "https://media.ynm.hu"},
		{Name: "forum", URL: "https://forum.ynm.hu"},
		{Name: "git", URL: "https://git.ynm.hu"},
		{Name: "cloud", URL: "https://cloud.ynm.hu"},
		{Name: "auth", URL: "https://auth.ynm.hu"},
		{Name: "IRC (belső) :6697", TLSAddr: "192.168.0.154:6697"},
	}
}

type uptimeResult struct {
	Target  uptimeTarget
	Up      bool
	Kind    string // "OK", "DNS", "HTTP", "TLS", "TIMEOUT", "HÁLÓZAT"
	Detail  string
	Latency time.Duration
	At      time.Time
}

type uptimeState struct {
	known    bool
	up       bool
	failures int
	since    time.Time
	last     uptimeResult
}

type UptimeSitesPlugin struct {
	bot         *YnMIrC.Client
	adminPlugin *owner.YnmAdminPlugin
	cfg         uptimeSitesConfig
	client      *http.Client
	resolver    *net.Resolver

	mu              sync.Mutex
	states          map[string]*uptimeState
	kumaMu          sync.Mutex
	kumaStates      map[int]*kumaMonitorState
	kumaCache       []uptimeResult
	kumaLastOK      time.Time
	kumaAPIFailures int
	kumaAPIAlerted  bool
	lastCheck       time.Time
	cmdLast         map[string]time.Time
	checkMu         sync.Mutex
	stop            chan struct{}
	startOnce       sync.Once
	stopOnce        sync.Once
	alertCount      int
}

func NewUptimeSitesPlugin(bot *YnMIrC.Client, adminPlugin *owner.YnmAdminPlugin) *UptimeSitesPlugin {
	cfg := uptimeSitesConfig{
		IntervalSeconds:     120,
		KumaURL:             "https://up.ynm.hu",
		KumaSlug:            "ynm",
		KumaIntervalSeconds: 30,
		AlertChannels:       []string{"#YnM"},
		Targets:             defaultUptimeTargets(),
	}
	if data, err := os.ReadFile("YnMConfig/uptime.yaml"); err == nil {
		var fileCfg uptimeSitesConfig
		if err := yaml.Unmarshal(data, &fileCfg); err != nil {
			log.Printf("⚠️ Uptime config hiba (alapértékek): %v", err)
		} else {
			if fileCfg.IntervalSeconds >= 30 {
				cfg.IntervalSeconds = fileCfg.IntervalSeconds
			}
			if strings.TrimSpace(fileCfg.KumaURL) != "" {
				cfg.KumaURL = strings.TrimRight(strings.TrimSpace(fileCfg.KumaURL), "/")
			}
			if strings.TrimSpace(fileCfg.KumaSlug) != "" {
				cfg.KumaSlug = strings.TrimSpace(fileCfg.KumaSlug)
			}
			if fileCfg.KumaIntervalSeconds >= 15 {
				cfg.KumaIntervalSeconds = fileCfg.KumaIntervalSeconds
			}
			if len(fileCfg.AlertChannels) > 0 {
				cfg.AlertChannels = fileCfg.AlertChannels
			}
			if len(fileCfg.Targets) > 0 {
				cfg.Targets = fileCfg.Targets
			}
		}
	}
	return &UptimeSitesPlugin{
		bot:         bot,
		adminPlugin: adminPlugin,
		cfg:         cfg,
		client:      &http.Client{Timeout: 8 * time.Second},
		resolver:    net.DefaultResolver,
		states:      make(map[string]*uptimeState),
		kumaStates:  make(map[int]*kumaMonitorState),
		cmdLast:     make(map[string]time.Time),
		stop:        make(chan struct{}),
	}
}

func (p *UptimeSitesPlugin) Name() string { return "UptimeSites" }

func (p *UptimeSitesPlugin) Start() {
	p.startOnce.Do(func() {
		go func() {
			// Induláskor várunk, hogy az IRC kapcsolat felálljon,
			// és ne riasztásözönnel kezdjünk.
			select {
			case <-p.stop:
				return
			case <-time.After(25 * time.Second):
			}
			go p.kumaLoop()
			p.runCheck(false)
			ticker := time.NewTicker(time.Duration(p.cfg.IntervalSeconds) * time.Second)
			defer ticker.Stop()
			for {
				select {
				case <-p.stop:
					return
				case <-ticker.C:
					p.runCheck(false)
				}
			}
		}()
	})
}

func (p *UptimeSitesPlugin) Stop() {
	p.stopOnce.Do(func() { close(p.stop) })
}

func (p *UptimeSitesPlugin) OnTick() []YnMIrC.Message { return nil }

// classifyUptimeError megkülönbözteti a DNS hibát a HTTP/hálózati hibától.
func classifyUptimeError(err error) string {
	if err == nil {
		return "OK"
	}
	var dnsErr *net.DNSError
	if ok := errorAs(err, &dnsErr); ok {
		return "DNS"
	}
	s := strings.ToLower(err.Error())
	switch {
	case strings.Contains(s, "no such host"), strings.Contains(s, "server misbehaving"),
		strings.Contains(s, "name resolution"):
		return "DNS"
	case strings.Contains(s, "timeout"), strings.Contains(s, "deadline exceeded"):
		return "TIMEOUT"
	case strings.Contains(s, "tls"), strings.Contains(s, "certificate"):
		return "TLS"
	default:
		return "HÁLÓZAT"
	}
}

// errorAs: errors.As vékony burkolója (tesztelhetőség).
func errorAs(err error, target interface{}) bool {
	switch t := target.(type) {
	case **net.DNSError:
		for err != nil {
			if de, ok := err.(*net.DNSError); ok {
				*t = de
				return true
			}
			u, ok := err.(interface{ Unwrap() error })
			if !ok {
				return false
			}
			err = u.Unwrap()
		}
	}
	return false
}

func (p *UptimeSitesPlugin) checkTarget(t uptimeTarget) uptimeResult {
	start := time.Now()
	res := uptimeResult{Target: t, At: start}
	host := ""
	if t.TLSAddr != "" {
		host, _, _ = net.SplitHostPort(t.TLSAddr)
	} else if u, err := url.Parse(t.URL); err == nil {
		host = u.Hostname()
	}
	// 1) DNS külön, hogy a hibaüzenetben elváljon a HTTP hibától.
	if host != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_, err := p.resolver.LookupHost(ctx, host)
		cancel()
		if err != nil {
			res.Kind = "DNS"
			res.Detail = "DNS hiba: " + host + " nem oldható fel"
			res.Latency = time.Since(start)
			return res
		}
	}
	// 2) IRC: TLS kapcsolat a 6697-es portra.
	if t.TLSAddr != "" {
		d := &tls.Dialer{Config: &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}}
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		conn, err := d.DialContext(ctx, "tcp", t.TLSAddr)
		cancel()
		res.Latency = time.Since(start)
		if err != nil {
			res.Kind = classifyUptimeError(err)
			if res.Kind == "HÁLÓZAT" {
				res.Kind = "TLS"
			}
			res.Detail = fmt.Sprintf("%s hiba: %v", res.Kind, err)
			return res
		}
		_ = conn.Close()
		res.Up = true
		res.Kind = "OK"
		res.Detail = "TLS 6697 OK"
		return res
	}
	// 3) HTTP(S) GET. 4xx (pl. 401 auth) is élő szolgáltatást jelent,
	// csak az 5xx és a kapcsolati hiba számít leesésnek.
	req, err := http.NewRequest(http.MethodGet, t.URL, nil)
	if err != nil {
		res.Kind = "HTTP"
		res.Detail = "HTTP hiba: " + err.Error()
		return res
	}
	req.Header.Set("User-Agent", "YnM-Go-Uptime/1.0 (+https://ynm-go.ynm.hu)")
	resp, err := p.client.Do(req)
	res.Latency = time.Since(start)
	if err != nil {
		res.Kind = classifyUptimeError(err)
		if res.Kind == "HÁLÓZAT" {
			res.Kind = "HTTP"
		}
		res.Detail = fmt.Sprintf("%s hiba: %v", res.Kind, err)
		return res
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	if resp.StatusCode >= 500 {
		res.Kind = "HTTP"
		res.Detail = fmt.Sprintf("HTTP hiba: státusz %d", resp.StatusCode)
		return res
	}
	res.Up = true
	res.Kind = "OK"
	res.Detail = fmt.Sprintf("HTTP %d", resp.StatusCode)
	return res
}

// applyResult frissíti az állapotot, és visszaadja a riasztást, ha van.
// Leesés csak 2 egymás utáni hiba után riaszt (flood/flap védelem).
func applyUptimeResult(st *uptimeState, r uptimeResult) (alert string) {
	st.last = r
	if r.Up {
		wasDown := st.known && !st.up
		st.known, st.up, st.failures = true, true, 0
		if wasDown {
			st.since = r.At
			return fmt.Sprintf("🟢 %s újra elérhető: %s (%s, %d ms)", r.Target.Name, r.Target.URL, r.Detail, r.Latency.Milliseconds())
		}
		if st.since.IsZero() {
			st.since = r.At
		}
		return ""
	}
	st.failures++
	if st.known && !st.up {
		return "" // már jeleztük, nem spammelünk
	}
	if st.failures < 2 {
		return ""
	}
	st.known, st.up, st.since = true, false, r.At
	return fmt.Sprintf("🔴 %s nem elérhető: %s (%s)", r.Target.Name, r.Target.URL, r.Detail)
}

func (p *UptimeSitesPlugin) runCheck(alert bool) []uptimeResult {
	if !p.checkMu.TryLock() {
		return p.cachedResults()
	}
	defer p.checkMu.Unlock()

	results := make([]uptimeResult, len(p.cfg.Targets))
	var wg sync.WaitGroup
	for i, t := range p.cfg.Targets {
		wg.Add(1)
		go func(i int, t uptimeTarget) {
			defer wg.Done()
			results[i] = p.checkTarget(t)
		}(i, t)
	}
	wg.Wait()

	var alerts []string
	p.mu.Lock()
	p.lastCheck = time.Now()
	for _, r := range results {
		st, ok := p.states[r.Target.Name]
		if !ok {
			st = &uptimeState{}
			p.states[r.Target.Name] = st
		}
		if a := applyUptimeResult(st, r); a != "" {
			alerts = append(alerts, a)
		}
	}
	p.mu.Unlock()

	if alert {
		SendMonitorAlertsWhatsApp(alerts)
		if p.bot != nil {
			for _, a := range alerts {
				log.Printf("📡 Uptime riasztás: %s", a)
				for _, ch := range p.cfg.AlertChannels {
					p.bot.SendMessage(ch, "∿∿🤖∿∿ "+a)
				}
			}
		}
	}
	return results
}

func (p *UptimeSitesPlugin) cachedResults() []uptimeResult {
	if results := p.cachedKumaResults(); len(results) > 0 {
		return results
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	var out []uptimeResult
	for _, t := range p.cfg.Targets {
		if st, ok := p.states[t.Name]; ok && st.known {
			out = append(out, st.last)
		}
	}
	return out
}

func formatUptimeLines(results []uptimeResult) []string {
	if len(results) == 0 {
		return []string{"∿∿🤖∿∿ Uptime: még nincs ellenőrzési eredmény, próbáld újra pár másodperc múlva."}
	}
	sorted := append([]uptimeResult(nil), results...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].Target.Name < sorted[j].Target.Name })
	up := 0
	var parts []string
	for _, r := range sorted {
		label := r.Target.Name
		if r.Target.URL != "" {
			label += " " + r.Target.URL
		}
		if r.Up {
			up++
			parts = append(parts, fmt.Sprintf("🟢 %s (%d ms)", label, r.Latency.Milliseconds()))
		} else {
			parts = append(parts, fmt.Sprintf("🔴 %s (%s)", label, r.Detail))
		}
	}
	lines := []string{fmt.Sprintf("∿∿🤖∿∿ Uptime Kuma állapota: %d/%d elérhető | https://up.ynm.hu/status/ynm", up, len(sorted))}
	// Soronként legfeljebb 3 oldal, hogy ne floodoljon.
	for i := 0; i < len(parts); i += 3 {
		end := i + 3
		if end > len(parts) {
			end = len(parts)
		}
		lines = append(lines, strings.Join(parts[i:end], " | "))
	}
	return lines
}

func isUptimeSitesCommand(text, prefix string) bool {
	t := strings.ToLower(strings.TrimSpace(text))
	return t == prefix+"uptime" || t == prefix+"uptime oldalak" ||
		t == prefix+"uptime sites" || t == prefix+"oldalak"
}

func (p *UptimeSitesPlugin) HandleMessage(msg YnMIrC.Message) string {
	prefix := "!"
	if p.adminPlugin != nil {
		prefix = p.adminPlugin.GetPrefixForHost(YnMModule.SimplifyHostmask(msg.Sender))
	}
	if strings.EqualFold(strings.TrimSpace(msg.Text), prefix+"alerttest") {
		if p.adminPlugin != nil {
			nick, hostmask := YnMModule.GetEffectiveNickAndHost(p.adminPlugin, msg.Sender)
			if !YnMModule.HasMinAdminLevelWithDB(p.adminPlugin.Db, nick, hostmask, msg.Channel, 3) {
				return ""
			}
		}
		if SendWhatsAppAlert("(Teszt) 🔔 WhatsApp riasztás próba: minden monitor/szolgáltatás bajáról szólok itt és privátban – " + time.Now().Format("15:04")) {
			return "✅ (Teszt) WhatsApp riasztás elküldve csoportba + owner privátba."
		}
		return "⚠️ WhatsApp riasztás nem aktív (kapcsoló: YnMConfig/alerts.yaml)."
	}
	if !isUptimeSitesCommand(msg.Text, prefix) {
		return ""
	}
	if p.adminPlugin != nil {
		nick, hostmask := YnMModule.GetEffectiveNickAndHost(p.adminPlugin, msg.Sender)
		if !YnMModule.HasMinAdminLevelWithDB(p.adminPlugin.Db, nick, hostmask, msg.Channel, 1) {
			return ""
		}
	}
	// Flood védelem: csatornánként 30 mp, közben cache-ből válaszolunk.
	p.mu.Lock()
	last := p.cmdLast[msg.Channel]
	cooldown := time.Since(last) < 30*time.Second && !last.IsZero()
	if !cooldown {
		p.cmdLast[msg.Channel] = time.Now()
	}
	p.mu.Unlock()

	var results []uptimeResult
	if cooldown {
		results = p.cachedResults()
	} else if kumaResults, err := p.pollKuma(false); err == nil && len(kumaResults) > 0 {
		results = kumaResults
	} else {
		if err != nil {
			log.Printf("⚠️ Uptime Kuma API hiba !uptime közben: %v", err)
		}
		results = p.runCheck(false)
	}
	lines := formatUptimeLines(results)
	if p.bot != nil && msg.Channel != "" {
		for _, line := range lines[:len(lines)-1] {
			p.bot.SendMessage(msg.Channel, line)
		}
	}
	return lines[len(lines)-1] + " | !uptime bot = bot futási idő"
}
