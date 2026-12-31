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

package media

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"

	"git.ynm.hu/markus/YnM-Go/YnMConfig"
	"git.ynm.hu/markus/YnM-Go/YnMIrC"
	"git.ynm.hu/markus/YnM-Go/YnMModuls/discord"
)

// MediaItem represents a media item from the Jellyfin API
// (korábban közvetlenül a Jellyfin adatbázisából jött)
type MediaItem struct {
	ID             string      `json:"id"`
	Title          string      `json:"title"`
	Genres         string      `json:"genres"`
	Overview       string      `json:"overview"`
	RuntimeTicks   interface{} `json:"runtime_ticks"`
	ProductionYear int         `json:"production_year"`
	DateCreated    string      `json:"date_created"`
	Path           string      `json:"path"`
	MediaType      string      `json:"media_type"`
	SeriesName     string      `json:"series_name"`
}

type pendingMedia struct {
	item      *MediaItem
	timestamp time.Time
}

// maxSentPaths caps the in-memory + persisted sent-path list
const maxSentPaths = 2000

// suffixLabels maps path suffixes to display labels
var suffixLabels = map[string]string{
	"f":      "🎞️  Filmek 2023 után",
	"r":      "🎬 2023 előtti filmek",
	"Series": "📺 Sorozatok",
	"k":      "📜 Kérve",
	"c":      "🍿 Moziváltozat",
	"n":      "🧸 Rajzfilmek",
	"e":      "🐰 Rajzfilm Évadok",
	"m":      "🎞️ Filmek Hu 🇭🇺",
	"o":      "🎞️ Filmek Ro 🇷🇴",
	"d":      "🌍 Dokumentumfilmek",
	"h":      "✅ Hangoskönyvek 🎧 📰",
	"app":    "✅ Android App 🤖",
	"mp3":    "🎵 Mp3",
	"i":      "📝 Feliratos Filmek",
	"km":     "✅ KabareHu 🎧 🎭",
	"u":      "✅ KabareRo 🎧 🎭",
	"tv":     "📺 TV-műsorok",
}

var (
	customMessages   map[string]string
	blacklistedPaths []string
)

func init() {
	drives := []string{
		"x",
		"F1", "F2", "F3", "F4", "F5",
		"F6", "F7", "F8", "F9", "F10",
		"F11", "F12", "F13", "F14", "F15",
	}

	customMessages = make(map[string]string, len(drives)*len(suffixLabels))
	for _, drive := range drives {
		for suffix, label := range suffixLabels {
			customMessages["/media/"+drive+"/"+suffix] = label
		}
	}

	// Blacklisted paths: F0–F9 /x és /xm, plus /media/x/x
	blacklistedPaths = []string{"/media/x/x"}
	for i := 0; i <= 9; i++ {
		drive := fmt.Sprintf("F%d", i)
		blacklistedPaths = append(blacklistedPaths,
			"/media/"+drive+"/x",
			"/media/"+drive+"/xm",
		)
	}
}

func isAdultContent(title, overview, genres, path string) bool {
	// A leírásban (overview) nem keresünk: téves találatokat adott
	// (pl. "Dickens" -> "dick"). Csak cím/műfaj/útvonal, szóhatárral.
	content := strings.ToLower(title + " " + genres + " " + path)

	blockedWords := []string{
		"xxx", "porn", "pussy", "cunt", "hardcore", "blowjob",
		"deepthroat", "anal", "lesbian", "sex", "erotic",
		"orgasm", "nude", "fuck", "milf", "hentai",
		"onlyfans", "brazzers", "cum", "dick", "bdsm",
		"adult", "nsfw", "18+", "xvideos", "redtube",
		"youporn", "playboy", "escort", "slut", "fetish",
		"masturbat", "squirt", "gangbang", "incest",
	}

	for _, word := range blockedWords {
		if regexp.MustCompile(`(?i)\b` + regexp.QuoteMeta(word) + `\b`).MatchString(content) {
			return true
		}
	}

	if strings.Contains(strings.ToLower(path), "/x/") ||
		strings.Contains(strings.ToLower(path), "/xm/") {
		return true
	}

	return false
}

// MediaUploadPlugin watches Jellyfin (API-n keresztül) and announces new media to IRC/Discord.
type MediaUploadPlugin struct {
	bot             *YnMIrC.Client
	discord         *discord.DiscordAdapter
	cfg             *YnMConfig.Config
	jellyfin        *JellyfinClient
	ticker          *time.Ticker
	stopChan        chan struct{}
	pending         map[string]*pendingMedia
	mu              sync.Mutex
	ircChannels     []string
	discordChannels []string

	// sentPaths is the single source of truth for deduplication.
	// Key = full file path; value = true if already sent.
	sentPaths     map[string]bool
	sentPathsList []string // ordered list for capped persistence

	// Hot reload életciklus: idempotens Start/Stop, generation guard
	// az in-flight ellenőrzés kikapcsolás utáni bejelentése ellen.
	stateMu    sync.Mutex
	running    bool
	generation uint64
}

// NewMediaUploadPluginWithDiscord creates a plugin with both IRC and Discord support.
func NewMediaUploadPluginWithDiscord(bot *YnMIrC.Client, config *YnMConfig.Config, discordAdapter *discord.DiscordAdapter) *MediaUploadPlugin {
	var discordChannels, ircChannels []string
	for _, channel := range config.MediaUpload.Channels {
		if isDiscordChannelMedia(channel) {
			discordChannels = append(discordChannels, channel)
		} else {
			ircChannels = append(ircChannels, channel)
		}
	}
	jellyfinURL, jellyfinToken := config.JellyfinAPI()
	return &MediaUploadPlugin{
		bot:             bot,
		discord:         discordAdapter,
		cfg:             config,
		jellyfin:        NewJellyfinClient(jellyfinURL, jellyfinToken),
		ircChannels:     ircChannels,
		discordChannels: discordChannels,
		stopChan:        make(chan struct{}),
		pending:         make(map[string]*pendingMedia),
		sentPaths:       make(map[string]bool),
		sentPathsList:   []string{},
	}
}

// NewMediaUploadPlugin creates an IRC-only plugin (backward compatibility).
func NewMediaUploadPlugin(bot *YnMIrC.Client, cfg *YnMConfig.Config) *MediaUploadPlugin {
	var ircChannels []string
	for _, channel := range cfg.MediaUpload.Channels {
		if !isDiscordChannelMedia(channel) {
			ircChannels = append(ircChannels, channel)
		}
	}
	jellyfinURL, jellyfinToken := cfg.JellyfinAPI()
	return &MediaUploadPlugin{
		bot:           bot,
		cfg:           cfg,
		jellyfin:      NewJellyfinClient(jellyfinURL, jellyfinToken),
		ircChannels:   ircChannels,
		stopChan:      make(chan struct{}),
		pending:       make(map[string]*pendingMedia),
		sentPaths:     make(map[string]bool),
		sentPathsList: []string{},
	}
}

func (p *MediaUploadPlugin) Name() string { return "MediaUpload" }

func (p *MediaUploadPlugin) HandleMessage(msg YnMIrC.Message) string { return "" }

func (p *MediaUploadPlugin) OnTick() []YnMIrC.Message { return nil }

// sentPathsFile returns the path to the persistence file for sent paths.
// Derived automatically from the existing SentDatesFile config key.
func (p *MediaUploadPlugin) sentPathsFile() string {
	return p.cfg.MediaUpload.SentDatesFile
}

func (p *MediaUploadPlugin) Start() error {
	return p.StartWithBaseline(false)
}

// StartWithBaseline: hot bekapcsoláskor baseline=true, a watermark a
// bekapcsolás pillanatára áll, így kikapcsolás alatt áthelyezett/régi
// filmek nem áradnak ki újként. Idempotens: futó példányra no-op.
func (p *MediaUploadPlugin) StartWithBaseline(baseline bool) error {
	if !p.cfg.MediaUpload.Enabled {
		return fmt.Errorf("media_upload.enabled=false a configban")
	}
	p.stateMu.Lock()
	if p.running {
		p.stateMu.Unlock()
		return nil
	}
	p.stateMu.Unlock()

	if len(p.ircChannels) == 0 && len(p.discordChannels) == 0 {
		log.Printf("⚠️ FIGYELEM: MediaUpload plugin csatorna lista üres!")
	}
	paths, err := p.loadSentPaths()
	if err != nil {
		return err
	}
	if baseline {
		p.saveWatermark(time.Now())
	}

	p.stateMu.Lock()
	defer p.stateMu.Unlock()
	if p.running {
		return nil
	}
	p.mu.Lock()
	p.sentPathsList = paths
	p.sentPaths = make(map[string]bool, len(paths))
	for _, path := range paths {
		p.sentPaths[path] = true
	}
	p.pending = make(map[string]*pendingMedia)
	p.mu.Unlock()

	interval := p.cfg.MediaUpload.IntervalMinutes
	if interval <= 0 {
		interval = 1
	}
	p.generation++
	gen := p.generation
	p.stopChan = make(chan struct{})
	stopChan := p.stopChan
	p.ticker = time.NewTicker(time.Duration(interval) * time.Minute)
	ticker := p.ticker
	p.running = true
	go func() {
		select {
		case <-time.After(20 * time.Second):
			p.checkAndSendMedia(gen)
		case <-stopChan:
			return
		}
	}()
	go func() {
		for {
			select {
			case <-ticker.C:
				p.checkAndSendMedia(gen)
			case <-stopChan:
				return
			}
		}
	}()
	log.Printf("▶️ MediaUpload elindítva (hot reload, baseline=%v)", baseline)
	return nil
}

func (p *MediaUploadPlugin) Stop() {
	p.stateMu.Lock()
	defer p.stateMu.Unlock()
	if !p.running {
		return
	}
	p.running = false
	p.generation++
	if p.ticker != nil {
		p.ticker.Stop()
		p.ticker = nil
	}
	if p.stopChan != nil {
		close(p.stopChan)
		p.stopChan = nil
	}
	log.Printf("🛑 MediaUpload leállítva (hot reload)")
}

func (p *MediaUploadPlugin) isRunning(gen uint64) bool {
	p.stateMu.Lock()
	defer p.stateMu.Unlock()
	return p.running && p.generation == gen
}

// Running: teszt/állapot-visszaolvasáshoz.
func (p *MediaUploadPlugin) Running() bool {
	p.stateMu.Lock()
	defer p.stateMu.Unlock()
	return p.running
}

// ─── Persistence ────────────────────────────────────────────────────────────

func (p *MediaUploadPlugin) loadSentPaths() ([]string, error) {
	file := p.sentPathsFile()
	if _, err := os.Stat(file); os.IsNotExist(err) {
		return []string{}, nil
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	var paths []string
	if len(data) > 0 {
		if err = json.Unmarshal(data, &paths); err != nil {
			return nil, err
		}
	}
	return paths, nil
}

func (p *MediaUploadPlugin) saveSentPaths(paths []string) error {
	data, err := json.Marshal(paths)
	if err != nil {
		return err
	}
	return os.WriteFile(p.sentPathsFile(), data, 0644)
}

// markSent records a path as sent (thread-safe).
// Returns false if the path was already marked, true if newly marked.
// MUST be called without p.mu held.
func (p *MediaUploadPlugin) markSent(path string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.sentPaths[path] {
		return false
	}
	p.sentPaths[path] = true
	p.sentPathsList = append(p.sentPathsList, path)

	// Cap the list and remove oldest entries from the map.
	if len(p.sentPathsList) > maxSentPaths {
		excess := p.sentPathsList[:len(p.sentPathsList)-maxSentPaths]
		for _, old := range excess {
			delete(p.sentPaths, old)
		}
		p.sentPathsList = p.sentPathsList[len(p.sentPathsList)-maxSentPaths:]
	}

	_ = p.saveSentPaths(p.sentPathsList)
	return true
}

func (p *MediaUploadPlugin) isSent(path string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.sentPaths[path]
}

// ─── Core logic ─────────────────────────────────────────────────────────────

const mediaWatermarkFile = "data/media_upload_lastcheck.txt"

func (p *MediaUploadPlugin) loadWatermark() time.Time {
	data, err := os.ReadFile(mediaWatermarkFile)
	if err == nil {
		if t, err := time.Parse(time.RFC3339, strings.TrimSpace(string(data))); err == nil {
			return t
		}
	}
	// Első futás: csak az elmúlt 2 óra új elemei, régi backlog nem árad.
	return time.Now().Add(-2 * time.Hour)
}

func (p *MediaUploadPlugin) saveWatermark(t time.Time) {
	_ = os.MkdirAll("data", 0755)
	_ = os.WriteFile(mediaWatermarkFile, []byte(t.UTC().Format(time.RFC3339)), 0644)
}

func parseItemDate(s string) time.Time {
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02T15:04:05", "2006-01-02 15:04:05"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t
		}
	}
	return time.Time{}
}

func (p *MediaUploadPlugin) checkAndSendMedia(gen uint64) {
	if !p.isRunning(gen) {
		return
	}
	// A függő !kell kéréseket a MoviePlugin Jellyfin-figyelője teljesíti
	// és értesíti a kérőt az eredeti csatornán (media_kell_notify.go),
	// ezért itt nem teljesítünk külön, hogy csak egyszer jelezzünk.

	items, err := p.jellyfin.LatestItems(50, "Movie", "Series", "Episode")
	if err != nil {
		return
	}
	watermark := p.loadWatermark()
	cycleStart := time.Now()
	announced := 0
	var oldestPending time.Time
	capped := false

	// Legrégebbi új elemtől a legújabbig, minden új bejelentődik,
	// amit már kiírtunk (sentPaths), azt soha nem írjuk ki újból.
	for i := len(items) - 1; i >= 0; i-- {
		if !p.isRunning(gen) {
			return
		}
		m := toMediaItem(&items[i])
		created := parseItemDate(items[i].DateCreated)
		if !created.After(watermark) || p.isSent(m.Path) {
			continue
		}
		if isAdultContent(m.Title, m.Overview, m.Genres, m.Path) || p.isPathBlacklisted(m.Path) {
			continue
		}
		if announced >= 20 {
			capped = true
			break
		}
		if m.Overview != "" {
			p.sendMedia(m, gen)
			announced++
			p.mu.Lock()
			delete(p.pending, m.Path)
			p.mu.Unlock()
		} else {
			p.mu.Lock()
			if _, exists := p.pending[m.Path]; !exists {
				p.pending[m.Path] = &pendingMedia{item: m, timestamp: time.Now()}
			}
			p.mu.Unlock()
			if oldestPending.IsZero() || created.Before(oldestPending) {
				oldestPending = created
			}
		}
	}
	if announced > 0 {
		log.Printf("📢 MediaUpload: %d új elem bejelentve", announced)
	}

	// Pending elemek: leírás megjelenésére várunk, max 3 percig.
	p.mu.Lock()
	type snap struct {
		key string
		pm  *pendingMedia
	}
	snapshots := make([]snap, 0, len(p.pending))
	for k, pm := range p.pending {
		snapshots = append(snapshots, snap{k, pm})
	}
	p.mu.Unlock()

	for _, sn := range snapshots {
		if !p.isRunning(gen) {
			return
		}
		if p.isSent(sn.pm.item.Path) {
			p.mu.Lock()
			delete(p.pending, sn.key)
			p.mu.Unlock()
			continue
		}
		latest, err := p.getLatestMediaByPath(sn.pm.item.Path)
		if err != nil || latest == nil {
			continue
		}
		if isAdultContent(latest.Title, latest.Overview, latest.Genres, latest.Path) {
			p.mu.Lock()
			delete(p.pending, sn.key)
			p.mu.Unlock()
			continue
		}
		if latest.Overview != "" {
			p.sendMedia(latest, gen)
			p.mu.Lock()
			delete(p.pending, sn.key)
			p.mu.Unlock()
			continue
		}
		if time.Since(sn.pm.timestamp) > 3*time.Minute {
			if latest.MediaType == "Episode" && latest.SeriesName != "" {
				if seriesOverview := p.getSeriesOverview(latest.SeriesName); seriesOverview != "" {
					latest.Overview = seriesOverview
				} else {
					latest.Overview = "Nincs elérhető leírás."
				}
			} else {
				latest.Overview = "Nincs elérhető leírás."
			}
			p.sendMedia(latest, gen)
			p.mu.Lock()
			delete(p.pending, sn.key)
			p.mu.Unlock()
		}
	}

	if !p.isRunning(gen) {
		return
	}
	// Watermark: pending/cap esetén nem lépünk túl a feldolgozatlanon.
	if capped {
		// marad a régi watermark, következő ciklus folytatja (dedup véd)
	} else if !oldestPending.IsZero() && len(snapshots) > 0 {
		p.saveWatermark(oldestPending.Add(-time.Second))
	} else {
		p.saveWatermark(cycleStart)
	}
}

// autoCompleteRecent a legutóbbi 20 Jellyfin elemet veti össze a függő
// filmkérésekkel, és egyezésnél automatikusan teljesít.
func (p *MediaUploadPlugin) autoCompleteRecent() {
	items, err := p.jellyfin.LatestItems(20, "Movie", "Series")
	if err != nil {
		return
	}
	seen := make(map[string]bool)
	for i := range items {
		m := toMediaItem(&items[i])
		key := m.MediaType + "|" + normalizeTitle(m.Title)
		if seen[key] {
			continue
		}
		seen[key] = true
		if isAdultContent(m.Title, m.Overview, m.Genres, m.Path) || p.isPathBlacklisted(m.Path) {
			continue
		}
		p.autoCompleteRequests(m)
	}
}

// sendMedia delivers the item to all configured channels.
// Internally calls markSent — duplicate calls are safe and are silently ignored.
func (p *MediaUploadPlugin) sendMedia(m *MediaItem, gen uint64) {
	if !p.isRunning(gen) {
		return
	}
	// Atomic check-and-mark: if already sent, abort.
	if isAdultContent(m.Title, m.Overview, m.Genres, m.Path) {
		return
	}
	if !p.markSent(m.Path) {
		return
	}

	messages := p.FormatMediaMessage(m)
	for _, msg := range messages {
		for _, ch := range p.ircChannels {
			if !p.isRunning(gen) {
				return
			}
			p.bot.SendMessage(ch, msg)
			time.Sleep(1 * time.Second)
		}
	}

	if p.discord != nil && len(p.discordChannels) > 0 {
		discordMsg := p.FormatDiscordMediaMessage(m)
		for _, ch := range p.discordChannels {
			if err := p.discord.SendMessage(ch, discordMsg); err != nil {
				log.Printf("❌ MediaUpload Discord hiba (%s): %v", ch, err)
			}
			time.Sleep(1 * time.Second)
		}
	}
}

// ─── Jellyfin API ───────────────────────────────────────────────────────────
// Korábban ezek a függvények közvetlenül a Jellyfin SQLite adatbázisának
// BaseItems tábláját olvasták. Most a Jellyfin HTTP API-t használják
// (lásd jellyfin_api.go), így a bot külön konténerben is futhat.

// toMediaItem egy API elemet alakít a plugin belső formátumára.
// A Genres az adatbázisban szöveg volt, az API listát ad, ezért
// vesszővel összefűzzük. A DateCreated API formátuma RFC3339
// (2026-12-27T10:00:00Z), a megjelenítéshez a régi "dátum idő" alakra
// hozzuk. A Type az API-ban rövid ("Movie"), a plugin "Movie"/"Series"/
// "Episode" értékeket vár, ez egy az egyben megfelel.
func toMediaItem(item *JellyfinItem) *MediaItem {
	return &MediaItem{
		ID:             item.ID,
		Title:          item.Name,
		Genres:         strings.Join(item.Genres, ", "),
		Overview:       item.Overview,
		RuntimeTicks:   item.RunTimeTicks,
		ProductionYear: item.ProductionYear,
		DateCreated:    strings.Replace(strings.Split(item.DateCreated, ".")[0], "T", " ", 1),
		Path:           item.Path,
		MediaType:      item.Type,
		SeriesName:     item.SeriesName,
	}
}

// getLatestMedia a legújabb film/sorozat/epizód.
// Régi SQL: ... WHERE Type IN (Movie, Series, Episode) ORDER BY DateCreated DESC LIMIT 1
func (p *MediaUploadPlugin) getLatestMedia() (*MediaItem, error) {
	items, err := p.jellyfin.LatestItems(1, "Movie", "Series", "Episode")
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, nil
	}
	return toMediaItem(&items[0]), nil
}

// getLatestMediaByPath egy elem friss adatai útvonal alapján.
// Az API-ban nincs Path szerinti lekérdezés, ezért a legújabb elemek
// közül keressük meg az egyező útvonalút (a pending elem mindig friss).
// Régi SQL: ... WHERE Path = ? LIMIT 1
func (p *MediaUploadPlugin) getLatestMediaByPath(path string) (*MediaItem, error) {
	items, err := p.jellyfin.LatestItems(50, "Movie", "Series", "Episode")
	if err != nil {
		return nil, err
	}
	for i := range items {
		if items[i].Path == path {
			return toMediaItem(&items[i]), nil
		}
	}
	return nil, nil
}

// getSeriesOverview lekéri a sorozat leírását a neve alapján.
// Régi SQL: SELECT Overview FROM BaseItems WHERE Type = Series AND Name = ?
func (p *MediaUploadPlugin) getSeriesOverview(seriesName string) string {
	items, err := p.jellyfin.SearchItems(seriesName, 10, "Series")
	if err != nil {
		return ""
	}
	for _, item := range items {
		if strings.EqualFold(item.Name, seriesName) && item.Overview != "" {
			return item.Overview
		}
	}
	return ""
}

// ─── Path / category helpers ────────────────────────────────────────────────

func (p *MediaUploadPlugin) isPathBlacklisted(path string) bool {
	parts := strings.Split(strings.Trim(path, "/"), "/")
	var base string
	if len(parts) >= 3 {
		base = "/" + strings.Join(parts[0:3], "/")
	} else {
		base = path
	}
	for _, bl := range blacklistedPaths {
		if base == bl {
			return true
		}
	}
	return false
}

// basePath extracts the first 3 path components, e.g. /media/F1/f
func basePath(path string) string {
	parts := strings.Split(strings.Trim(path, "/"), "/")
	if len(parts) >= 3 {
		return "/" + strings.Join(parts[0:3], "/")
	}
	return path
}

// categoryLabel returns the display label for a media path.
func categoryLabel(path string) string {
	if label, ok := customMessages[basePath(path)]; ok {
		return label
	}
	return "✅ Media"
}

// ─── Formatting ─────────────────────────────────────────────────────────────

// sanitizeIRCText removes characters that would break IRC line framing
// (embedded \r / \n cause "malformed line" errors and can drop the connection).
func sanitizeIRCText(s string) string {
	s = strings.ReplaceAll(s, "\r\n", " ")
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	// collapse repeated whitespace that the above may create
	s = strings.Join(strings.Fields(s), " ")
	return strings.TrimSpace(s)
}

func (p *MediaUploadPlugin) FormatMediaMessage(m *MediaItem) []string {
	runtime := ""
	if ticks, err := p.parseRuntimeTicks(m.RuntimeTicks); err == nil {
		runtime = ticks
	}

	title := sanitizeIRCText(p.extractTitle(m))
	genres := sanitizeIRCText(m.Genres)

	overview := sanitizeIRCText(m.Overview)
	if overview == "" {
		overview = "Nincs elérhető leírás."
	} else if len(overview) > 600 {
		if idx := strings.LastIndex(overview[:600], "."); idx > 0 {
			overview = overview[:idx+1]
		} else {
			overview = overview[:600] + "..."
		}
	}

	created := strings.Split(m.DateCreated, ".")[0]

	return []string{
		fmt.Sprintf(" 「 ✦ %s ✦ 」 | 🎭: %s", title, genres),
		fmt.Sprintf("👆: %s | 📂: %s ", created, categoryLabel(m.Path)),
		fmt.Sprintf("⏰: %s | 📅: %d 🎥", runtime, m.ProductionYear),
		fmt.Sprintf("📝: %s", overview),
	}
}
func (p *MediaUploadPlugin) FormatDiscordMediaMessage(m *MediaItem) string {
	runtime := ""
	if ticks, err := p.parseRuntimeTicks(m.RuntimeTicks); err == nil {
		runtime = ticks
	}

	title := p.extractTitle(m)

	overview := m.Overview
	if overview == "" {
		overview = "Nincs elérhető leírás."
	} else if len(overview) > 1000 {
		if idx := strings.LastIndex(overview[:1000], "."); idx > 0 {
			overview = overview[:idx+1]
		} else {
			overview = overview[:1000]
		}
	}

	created := strings.Split(m.DateCreated, ".")[0]

	return fmt.Sprintf(
		"**「 ✦ %s ✦ 」**\n🎭 **Műfaj:** %s\n👆 **Feltöltve:** %s | 📂 **Kategória:** %s \n⏰ **Időtartam:** %s | 📅 **Év:** %d\n📝 **Leírás:** %s",
		title, m.Genres, created, categoryLabel(m.Path), runtime, m.ProductionYear, overview,
	)
}

func (p *MediaUploadPlugin) extractTitle(m *MediaItem) string {
	if m.MediaType == "Episode" && m.SeriesName != "" {
		re := regexp.MustCompile(`[Ss](\d+)[Ee](\d+)`)
		match := re.FindStringSubmatch(m.Path)
		if len(match) > 2 {
			return fmt.Sprintf("%s - S%sE%s", m.SeriesName, match[1], match[2])
		}
		if m.Title != "" {
			return fmt.Sprintf("%s - %s", m.SeriesName, m.Title)
		}
		return m.SeriesName
	}
	if m.Title != "" {
		return m.Title
	}
	return "Ismeretlen"
}

func (p *MediaUploadPlugin) parseRuntimeTicks(ticks any) (string, error) {
	var t int64
	switch v := ticks.(type) {
	case int64:
		t = v
	case float64:
		t = int64(v)
	case int:
		t = int64(v)
	case nil:
		return "00:00:00", nil
	default:
		return "", fmt.Errorf("unexpected type for ticks: %T", ticks)
	}

	sec := t / 10_000_000
	h := sec / 3600
	m := (sec % 3600) / 60
	s := sec % 60
	return fmt.Sprintf("%02d:%02d:%02d", h, m, s), nil
}
