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

// Heti jelentés + frissítésfigyelés.
//
// - Vasárnap 19:00-kor (Europe/Bucharest) automatikus jelentés #YnM-be.
//   Ha a bot akkor nem futott, indulás után pótolja; ugyanabban a hétben
//   restart nem küldi újra (perzisztens állapot: data/weekly_report_state.json).
// - !heti (alias !weeklyreport): kézi jelentés, admin szint.
// - !frissites: frissítés- és cert-állapot azonnal, admin szint.
// - Sürgős riasztás #YnM-be a heti jelentésen kívül is: cert 7 napon belül
//   lejár, backup 14 napnál régebbi/hiányzik, vagy biztonsági frissítés van.
//   Ugyanaz a riasztás legfeljebb 7 naponta ismétlődik (nem spammel).
//
// Adatforrások: host gyűjtő JSON (data/weekly_collector.json, cron tölti:
// apt frissítések CT-nként, vzdump backupok, Docker), helyi lemezek,
// git állapot, TLS cert lejáratok, Uptime Kuma publikus API,
// Jellyfin API (új média 7 nap), fórum RSS (új témák 7 nap), bot journal.
// Minden szekció hibabiztos: ha egy forrás nem elérhető, a jelentés
// akkor is kimegy, a szekció jelzi a hiányt.

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/shirou/gopsutil/disk"

	owner "git.ynm.hu/markus/YnM-Go/YnMAdmin"
	"git.ynm.hu/markus/YnM-Go/YnMConfig"
	"git.ynm.hu/markus/YnM-Go/YnMIrC"
)

const (
	weeklyStateFile     = "data/weekly_report_state.json"
	weeklyCollectorFile = "data/weekly_collector.json"
	weeklyChannel       = "#YnM"
)

var weeklyCertHosts = []string{
	"ynm.hu", "ynm-go.ynm.hu", "bot.ynm.hu", "api.ynm.hu", "up.ynm.hu",
	"uptime.ynm.hu", "irc.ynm.hu", "forum.ynm.hu", "cloud.ynm.hu",
	"media.ynm.hu", "git.ynm.hu", "mail.ynm.hu", "kepek.ynm.hu",
	"legszebbnotak.hu",
}

type collectorUpdate struct {
	ID       interface{} `json:"id"`
	Name     string      `json:"name"`
	Total    int         `json:"total"`
	Security int         `json:"security"`
	Error    string      `json:"error"`
}

func (u collectorUpdate) label() string {
	if s, ok := u.ID.(string); ok {
		return s
	}
	if f, ok := u.ID.(float64); ok {
		return fmt.Sprintf("CT%d", int(f))
	}
	return u.Name
}

type collectorBackup struct {
	VMID int    `json:"vmid"`
	Last string `json:"last"`
}

type collectorData struct {
	CollectedAt string            `json:"collected_at"`
	Updates     []collectorUpdate `json:"updates"`
	Backups     []collectorBackup `json:"backups"`
	Docker      struct {
		Running   int    `json:"running"`
		Total     int    `json:"total"`
		Unhealthy int    `json:"unhealthy"`
		Error     string `json:"error"`
	} `json:"docker"`
}

type weeklyState struct {
	LastSent     time.Time `json:"last_sent"`
	LastAlertSig string    `json:"last_alert_sig"`
	LastAlertAt  time.Time `json:"last_alert_at"`
}

type WeeklyReportPlugin struct {
	bot     *YnMIrC.Client
	admin   *owner.YnmAdminPlugin
	cfg     *YnMConfig.Config
	started time.Time
	client  *http.Client

	mu              sync.Mutex
	state           weeklyState
	lastUrgentCheck time.Time
	stop            chan struct{}
	startOnce       sync.Once
	stopOnce        sync.Once
}

func NewWeeklyReportPlugin(bot *YnMIrC.Client, admin *owner.YnmAdminPlugin, cfg *YnMConfig.Config) *WeeklyReportPlugin {
	p := &WeeklyReportPlugin{
		bot: bot, admin: admin, cfg: cfg, started: time.Now(),
		client: &http.Client{Timeout: 10 * time.Second},
		stop:   make(chan struct{}),
	}
	p.loadState()
	return p
}

func (p *WeeklyReportPlugin) Name() string { return "WeeklyReport" }

func (p *WeeklyReportPlugin) Start() {
	p.startOnce.Do(func() {
		go func() {
			// Várjuk meg az IRC csatlakozást és a csatornákba lépést.
			select {
			case <-p.stop:
				return
			case <-time.After(50 * time.Second):
			}
			p.tick()
			ticker := time.NewTicker(time.Minute)
			defer ticker.Stop()
			for {
				select {
				case <-p.stop:
					return
				case <-ticker.C:
					p.tick()
				}
			}
		}()
	})
}

func (p *WeeklyReportPlugin) Stop() {
	p.stopOnce.Do(func() { close(p.stop) })
}

func (p *WeeklyReportPlugin) OnTick() []YnMIrC.Message { return nil }

func (p *WeeklyReportPlugin) loadState() {
	data, err := os.ReadFile(weeklyStateFile)
	if err != nil {
		return
	}
	_ = json.Unmarshal(data, &p.state)
}

func (p *WeeklyReportPlugin) saveState() {
	data, err := json.Marshal(p.state)
	if err != nil {
		return
	}
	tmp := weeklyStateFile + ".tmp"
	if os.WriteFile(tmp, data, 0644) == nil {
		_ = os.Rename(tmp, weeklyStateFile)
	}
}

// lastSunday19 a legutóbbi vasárnap 19:00 (Bukarest) időpontja now-hoz képest.
func lastSunday19(now time.Time) time.Time {
	n := now.In(bucharestLoc)
	// Visszalépünk az előző vasárnapra (ma is lehet).
	daysBack := int(n.Weekday()) // vasárnap=0
	sunday := time.Date(n.Year(), n.Month(), n.Day()-daysBack, 19, 0, 0, 0, bucharestLoc)
	if sunday.After(n) {
		sunday = sunday.AddDate(0, 0, -7)
	}
	return sunday
}

// weeklyDue eldönti, hogy esedékes-e a heti jelentés.
func weeklyDue(now, lastSent time.Time) bool {
	return lastSent.Before(lastSunday19(now))
}

func (p *WeeklyReportPlugin) tick() {
	now := time.Now()
	p.mu.Lock()
	due := weeklyDue(now, p.state.LastSent)
	p.mu.Unlock()
	if due {
		lines := p.buildReport(now)
		sendLines(p.bot, weeklyChannel, lines)
		p.mu.Lock()
		p.state.LastSent = now
		// A jelentésben szereplő sürgős dolgokra ne riasztunk külön is.
		if sig := p.urgentSignature(now); sig != "" {
			p.state.LastAlertSig = sig
			p.state.LastAlertAt = now
		}
		p.saveState()
		p.mu.Unlock()
		log.Printf("📊 Heti jelentés elküldve %s csatornába (%d sor)", weeklyChannel, len(lines))
		return
	}
	p.checkUrgent(now)
}

// urgentItems a sürgős tételek listája (cert/backup/biztonsági frissítés).
func (p *WeeklyReportPlugin) urgentItems(now time.Time) []string {
	var items []string
	for _, c := range p.checkCerts() {
		if c.err == "" && c.days <= 7 {
			items = append(items, fmt.Sprintf("🔐 %s cert %d nap múlva lejár", c.host, c.days))
		}
	}
	if col, err := p.loadCollector(); err == nil {
		for _, b := range col.Backups {
			age, ok := backupAgeDays(b, now)
			if !ok {
				items = append(items, fmt.Sprintf("💾 CT/VM %d: nincs vzdump backup", b.VMID))
			} else if age > 14 {
				items = append(items, fmt.Sprintf("💾 CT/VM %d backupja %d napos", b.VMID, age))
			}
		}
		for _, u := range col.Updates {
			if u.Security > 0 {
				items = append(items, fmt.Sprintf("🛡️ %s (%s): %d biztonsági frissítés", u.label(), u.Name, u.Security))
			}
		}
	}
	return items
}

func (p *WeeklyReportPlugin) urgentSignature(now time.Time) string {
	items := p.urgentItems(now)
	if len(items) == 0 {
		return ""
	}
	sort.Strings(items)
	sum := sha256.Sum256([]byte(strings.Join(items, "\n")))
	return hex.EncodeToString(sum[:8])
}

func (p *WeeklyReportPlugin) checkUrgent(now time.Time) {
	p.mu.Lock()
	if now.Sub(p.lastUrgentCheck) < time.Hour {
		p.mu.Unlock()
		return
	}
	p.lastUrgentCheck = now
	p.mu.Unlock()
	items := p.urgentItems(now)
	if len(items) == 0 {
		return
	}
	sort.Strings(items)
	sum := sha256.Sum256([]byte(strings.Join(items, "\n")))
	sig := hex.EncodeToString(sum[:8])
	p.mu.Lock()
	same := p.state.LastAlertSig == sig
	recent := now.Sub(p.state.LastAlertAt) < 7*24*time.Hour
	if same && recent {
		p.mu.Unlock()
		return
	}
	// Naponta legfeljebb egyszer, akkor is, ha változott a lista.
	if now.Sub(p.state.LastAlertAt) < 24*time.Hour && !p.state.LastAlertAt.IsZero() {
		p.mu.Unlock()
		return
	}
	p.state.LastAlertSig = sig
	p.state.LastAlertAt = now
	p.saveState()
	p.mu.Unlock()

	lines := []string{"∿∿🤖∿∿ ⚠️ Frissítésfigyelés — sürgős tételek:"}
	lines = append(lines, items...)
	lines = append(lines, "Részletek: !frissites")
	sendLines(p.bot, weeklyChannel, lines)
	log.Printf("⚠️ Frissítésfigyelés riasztás %s csatornába (%d tétel)", weeklyChannel, len(items))
}

func (p *WeeklyReportPlugin) loadCollector() (*collectorData, error) {
	data, err := os.ReadFile(weeklyCollectorFile)
	if err != nil {
		return nil, err
	}
	var col collectorData
	if err := json.Unmarshal(data, &col); err != nil {
		return nil, err
	}
	return &col, nil
}

func backupAgeDays(b collectorBackup, now time.Time) (int, bool) {
	if b.Last == "" {
		return 0, false
	}
	t, err := time.ParseInLocation("2006-01-02T15:04:05", b.Last, bucharestLoc)
	if err != nil {
		return 0, false
	}
	return int(now.Sub(t).Hours() / 24), true
}

type certResult struct {
	host string
	days int
	err  string
}

func certDaysLeft(notAfter, now time.Time) int {
	return int(notAfter.Sub(now).Hours() / 24)
}

func (p *WeeklyReportPlugin) checkCerts() []certResult {
	results := make([]certResult, len(weeklyCertHosts))
	var wg sync.WaitGroup
	for i, host := range weeklyCertHosts {
		wg.Add(1)
		go func(i int, host string) {
			defer wg.Done()
			results[i] = checkOneCert(host)
		}(i, host)
	}
	wg.Wait()
	return results
}

func checkOneCert(host string) certResult {
	dialer := &net.Dialer{Timeout: 6 * time.Second}
	tlsCfg := &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}
	conn, err := tls.DialWithDialer(dialer, "tcp", host+":443", tlsCfg)
	if err != nil {
		// Fallback: publikus DNS IPv4 (pl. Cloudflare mögötti host,
		// ahol a belső DNS csak IPv6-ot ad vagy saját magára mutat).
		resolver := &net.Resolver{
			PreferGo: true,
			Dial: func(ctx context.Context, network, address string) (net.Conn, error) {
				d := net.Dialer{Timeout: 5 * time.Second}
				return d.DialContext(ctx, "udp", "1.1.1.1:53")
			},
		}
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		ips, lookupErr := resolver.LookupIP(ctx, "ip4", host)
		cancel()
		if lookupErr != nil || len(ips) == 0 {
			return certResult{host: host, err: err.Error()}
		}
		conn, err = tls.DialWithDialer(dialer, "tcp", ips[0].String()+":443", tlsCfg)
		if err != nil {
			return certResult{host: host, err: err.Error()}
		}
	}
	defer conn.Close()
	certs := conn.ConnectionState().PeerCertificates
	if len(certs) == 0 {
		return certResult{host: host, err: "nincs cert"}
	}
	return certResult{host: host, days: certDaysLeft(certs[0].NotAfter, time.Now())}
}

// ---- Jelentés szekciók ----

func (p *WeeklyReportPlugin) sectionBot() string {
	version := ""
	if data, err := os.ReadFile(".version"); err == nil {
		version = strings.TrimSpace(string(data))
	}
	channels := 0
	if p.bot != nil {
		channels = len(p.bot.GetJoinedChannels())
	}
	uptime := time.Since(p.started).Round(time.Minute)
	line := fmt.Sprintf("🤖 Bot: %s | futás: %s | csatorna: %d", p.botNick(), uptime, channels)
	if version != "" {
		line += " | verzió: " + version
	}
	return line
}

func (p *WeeklyReportPlugin) botNick() string {
	if p.bot != nil && p.bot.GetNick() != "" {
		return p.bot.GetNick()
	}
	return "YnM-Muse"
}

func (p *WeeklyReportPlugin) sectionDisks() string {
	var parts []string
	for _, mount := range []string{"/media/F1", "/media/F2", "/media/F3", "/media/F4",
		"/media/F5", "/media/F6", "/media/F7", "/media/F8", "/media/x"} {
		usage, err := disk.Usage(mount)
		if err != nil || usage.Total == 0 {
			continue
		}
		freeGB := float64(usage.Free) / 1e9
		mark := ""
		if usage.UsedPercent >= 90 {
			mark = " ⚠️"
		}
		parts = append(parts, fmt.Sprintf("%s %.0f%% (%.0f GB szabad)%s",
			strings.TrimPrefix(mount, "/media/"), usage.UsedPercent, freeGB, mark))
	}
	if len(parts) == 0 {
		return "💽 Lemezek: nem elérhető"
	}
	return "💽 Lemezek: " + strings.Join(parts, " | ")
}

func (p *WeeklyReportPlugin) sectionGit() string {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "git", "status", "--porcelain").Output()
	if err != nil {
		return "🌿 Git: nem elérhető"
	}
	dirty := 0
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if strings.TrimSpace(line) != "" {
			dirty++
		}
	}
	line := fmt.Sprintf("🌿 Git: %d nem commitolt fájl", dirty)
	if dirty > 0 {
		line += " ⚠️"
	}
	if out2, err := exec.CommandContext(ctx, "git", "rev-list", "--left-right", "--count", "HEAD...@{upstream}").Output(); err == nil {
		fields := strings.Fields(strings.TrimSpace(string(out2)))
		if len(fields) == 2 && (fields[0] != "0" || fields[1] != "0") {
			line += fmt.Sprintf(" | ahead %s, behind %s", fields[0], fields[1])
		}
	}
	return line
}

func formatUpdates(col *collectorData) string {
	var parts []string
	totalAll, secAll := 0, 0
	for _, u := range col.Updates {
		if u.Error != "" || u.Total < 0 {
			parts = append(parts, fmt.Sprintf("%s ?", u.label()))
			continue
		}
		if u.Total == 0 {
			continue
		}
		totalAll += u.Total
		secAll += u.Security
		if u.Security > 0 {
			parts = append(parts, fmt.Sprintf("%s %d (🛡️%d)", u.label(), u.Total, u.Security))
		} else {
			parts = append(parts, fmt.Sprintf("%s %d", u.label(), u.Total))
		}
	}
	if len(parts) == 0 {
		return "🔄 Frissítések: minden naprakész ✅"
	}
	return fmt.Sprintf("🔄 Frissítések: %s | összesen %d, biztonsági %d",
		strings.Join(parts, ", "), totalAll, secAll)
}

func formatBackups(col *collectorData, now time.Time) string {
	var warn []string
	okCount := 0
	for _, b := range col.Backups {
		age, ok := backupAgeDays(b, now)
		switch {
		case !ok:
			warn = append(warn, fmt.Sprintf("%d: nincs ⚠️", b.VMID))
		case age > 8:
			warn = append(warn, fmt.Sprintf("%d: %d napos ⚠️", b.VMID, age))
		default:
			okCount++
		}
	}
	line := fmt.Sprintf("💾 Backupok: %d rendben (≤8 nap)", okCount)
	if len(warn) > 0 {
		line += " | " + strings.Join(warn, ", ")
	}
	return line
}

func formatCerts(certs []certResult) string {
	minDays := -1
	var warn []string
	failed := 0
	for _, c := range certs {
		if c.err != "" {
			failed++
			warn = append(warn, c.host+" ?")
			continue
		}
		if minDays < 0 || c.days < minDays {
			minDays = c.days
		}
		if c.days <= 21 {
			warn = append(warn, fmt.Sprintf("%s %d nap ⚠️", c.host, c.days))
		}
	}
	line := fmt.Sprintf("🔐 Cert: legközelebbi lejárat %d nap", minDays)
	if len(warn) > 0 {
		line += " | " + strings.Join(warn, ", ")
	} else {
		line += " ✅"
	}
	return line
}

func (p *WeeklyReportPlugin) sectionKuma() string {
	// Uptime Kuma publikus status API (ugyanaz, mint az uptime plugin).
	resp, err := p.client.Get("https://up.ynm.hu/api/status-page/heartbeat/ynm")
	if err != nil {
		return "📡 Uptime Kuma: nem elérhető"
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var hb struct {
		HeartbeatList map[string][]struct {
			Status int `json:"status"`
		} `json:"heartbeatList"`
	}
	if err := json.Unmarshal(body, &hb); err != nil || len(hb.HeartbeatList) == 0 {
		return "📡 Uptime Kuma: nem elérhető"
	}
	up, down := 0, 0
	for _, list := range hb.HeartbeatList {
		if len(list) == 0 {
			continue
		}
		if list[len(list)-1].Status == 1 {
			up++
		} else {
			down++
		}
	}
	line := fmt.Sprintf("📡 Uptime Kuma: %d/%d monitor up", up, up+down)
	if down > 0 {
		line += fmt.Sprintf(" | %d down ⚠️", down)
	}
	return line
}

func (p *WeeklyReportPlugin) sectionMedia(now time.Time) string {
	if p.cfg == nil {
		return ""
	}
	url, token := p.cfg.JellyfinAPI()
	if url == "" || token == "" {
		return ""
	}
	req, err := http.NewRequest(http.MethodGet,
		strings.TrimRight(url, "/")+"/Items?Recursive=true&IncludeItemTypes=Movie,Episode"+
			"&SortBy=DateCreated&SortOrder=Descending&Limit=500&Fields=DateCreated", nil)
	if err != nil {
		return "🎬 Média: nem elérhető"
	}
	req.Header.Set("Authorization", fmt.Sprintf(`MediaBrowser Token="%s"`, token))
	resp, err := p.client.Do(req)
	if err != nil {
		return "🎬 Média: nem elérhető"
	}
	defer resp.Body.Close()
	var data struct {
		Items []struct {
			Type        string    `json:"Type"`
			DateCreated time.Time `json:"DateCreated"`
		} `json:"Items"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&data); err != nil {
		return "🎬 Média: nem elérhető"
	}
	cutoff := now.AddDate(0, 0, -7)
	movies, episodes := 0, 0
	for _, item := range data.Items {
		if item.DateCreated.Before(cutoff) {
			continue
		}
		if item.Type == "Movie" {
			movies++
		} else {
			episodes++
		}
	}
	return fmt.Sprintf("🎬 Média (7 nap): %d új film, %d új epizód", movies, episodes)
}

func (p *WeeklyReportPlugin) sectionForum(now time.Time) string {
	resp, err := p.client.Get("https://forum.ynm.hu/latest.rss")
	if err != nil {
		return "💬 Fórum: nem elérhető"
	}
	defer resp.Body.Close()
	var rss struct {
		Channel struct {
			Items []struct {
				PubDate string `xml:"pubDate"`
			} `xml:"item"`
		} `xml:"channel"`
	}
	if err := xml.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&rss); err != nil {
		return "💬 Fórum: nem elérhető"
	}
	cutoff := now.AddDate(0, 0, -7)
	count := 0
	for _, item := range rss.Channel.Items {
		for _, layout := range []string{time.RFC1123Z, time.RFC1123, time.RFC822Z, time.RFC822} {
			if t, err := time.Parse(layout, item.PubDate); err == nil {
				if t.After(cutoff) {
					count++
				}
				break
			}
		}
	}
	return fmt.Sprintf("💬 Fórum (7 nap): %d téma a legutóbbi listában", count)
}

func (p *WeeklyReportPlugin) sectionErrors() string {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "journalctl", "-u", "ynm-go",
		"--since", "7 days ago", "--no-pager", "-q").Output()
	if err != nil {
		return ""
	}
	count := 0
	for _, line := range strings.Split(string(out), "\n") {
		l := strings.ToLower(line)
		if strings.Contains(l, "panic") || strings.Contains(l, "fatal") ||
			strings.Contains(l, "❌") {
			count++
		}
	}
	return fmt.Sprintf("🐛 Bot hibák (7 nap, journal): %d súlyos sor", count)
}

func (p *WeeklyReportPlugin) buildReport(now time.Time) []string {
	lines := []string{
		fmt.Sprintf("∿∿🤖∿∿ 📊 Heti jelentés — %s", now.In(bucharestLoc).Format("2006-01-02 15:04")),
		p.sectionBot(),
		p.sectionDisks(),
		p.sectionGit(),
	}
	if col, err := p.loadCollector(); err == nil {
		age := ""
		if t, err := time.Parse(time.RFC3339, col.CollectedAt); err == nil {
			age = fmt.Sprintf(" (gyűjtés: %s)", t.In(bucharestLoc).Format("01-02 15:04"))
		}
		lines = append(lines, formatUpdates(col)+age)
		lines = append(lines, formatBackups(col, now))
		if col.Docker.Total >= 0 {
			line := fmt.Sprintf("🐳 Docker (CT103): %d/%d konténer fut", col.Docker.Running, col.Docker.Total)
			if col.Docker.Unhealthy > 0 {
				line += fmt.Sprintf(" | %d unhealthy ⚠️", col.Docker.Unhealthy)
			}
			lines = append(lines, line)
		}
	} else {
		lines = append(lines, "🔄 Frissítések/backupok: gyűjtő adat nem elérhető ⚠️")
	}
	lines = append(lines, formatCerts(p.checkCerts()))
	lines = append(lines, p.sectionKuma())
	if s := p.sectionMedia(now); s != "" {
		lines = append(lines, s)
	}
	lines = append(lines, p.sectionForum(now))
	if s := p.sectionErrors(); s != "" {
		lines = append(lines, s)
	}
	if len(lines) > 30 {
		lines = lines[:30]
	}
	return lines
}

func (p *WeeklyReportPlugin) buildFrissites(now time.Time) []string {
	lines := []string{"∿∿🤖∿∿ 🔄 Frissítés- és cert-állapot"}
	if col, err := p.loadCollector(); err == nil {
		age := ""
		if t, err := time.Parse(time.RFC3339, col.CollectedAt); err == nil {
			age = fmt.Sprintf(" (gyűjtés: %s, %s régi)",
				t.In(bucharestLoc).Format("2006-01-02 15:04"),
				now.Sub(t).Round(time.Minute))
		}
		lines = append(lines, formatUpdates(col)+age)
		lines = append(lines, formatBackups(col, now))
	} else {
		lines = append(lines, "🔄 Gyűjtő adat nem elérhető ⚠️ (host cron: ynm-weekly-collector)")
	}
	lines = append(lines, formatCerts(p.checkCerts()))
	return lines
}

func (p *WeeklyReportPlugin) HandleMessage(msg YnMIrC.Message) string {
	cmd, _, ok := parseBotCommand(msg.Text, ynmCmdPrefix(p.admin, msg))
	if !ok {
		return ""
	}
	switch cmd {
	case "heti", "weeklyreport":
		if !hasLevel(p.admin, msg, 3) {
			return ""
		}
		return replyLines(p.bot, msg, p.buildReport(time.Now()))
	case "frissites", "frissitesek":
		if !hasLevel(p.admin, msg, 3) {
			return ""
		}
		return replyLines(p.bot, msg, p.buildFrissites(time.Now()))
	}
	return ""
}
