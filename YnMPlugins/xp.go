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
	"bufio"
	"encoding/json"
	"fmt"
	"log"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"git.ynm.hu/markus/YnM-Go/YnMAdmin"
	"git.ynm.hu/markus/YnM-Go/YnMIrC"
	"git.ynm.hu/markus/YnM-Go/YnMLang"
	"git.ynm.hu/markus/YnM-Go/YnMModule"
	"gopkg.in/yaml.v3"
)

// XPChannelConfig konfigurációs struktúra egy csatornához
type XPChannelConfig struct {
	Enabled   bool           `yaml:"enabled"`
	Ranks     map[int]string `yaml:"ranks"`
	XPPerMsg  int            `yaml:"xp_per_message"`
	LevelBase int            `yaml:"level_base"`
}

// XPConfig fő konfigurációs struktúra
type XPConfig struct {
	Database struct {
		File      string `yaml:"file"`
		BackupDir string `yaml:"backup_dir"`
	} `yaml:"database"`

	Cooldown         string                     `yaml:"cooldown"`
	BackupInterval   string                     `yaml:"backup_interval"`
	ExcludedNicks    []string                   `yaml:"excluded_nicks"`
	DefaultXPPerMsg  int                        `yaml:"default_xp_per_message"`
	DefaultLevelBase int                        `yaml:"default_level_base"`
	DefaultRanks     map[int]string             `yaml:"default_ranks"`
	Channels         map[string]XPChannelConfig `yaml:"channels"`
}

// XPStatsURL a webes statisztika oldal címe, az XP válaszok ezt linkelik.
const XPStatsURL = "https://ynm-go.ynm.hu/stats"

// XPMainNetwork: a fő szerver publikus hostja, stats scope-hoz.
const XPMainNetwork = "irc.ynm.hu"

// xpScopeKey: szerver+szoba kulcs ("ruschat.net|#ynm-go"), hogy ugyanaz
// a szobanév különböző szervereken külön statisztikát kapjon.
func xpScopeKey(network, channel string) string {
	channel = strings.ToLower(strings.TrimSpace(channel))
	network = strings.ToLower(strings.TrimSpace(network))
	if network == "" || !strings.HasPrefix(channel, "#") {
		return channel
	}
	return network + "|" + channel
}

// xpParseScopeKey visszaadja a (szerver, szoba) párt scope kulcsból.
func xpParseScopeKey(key string) (string, string) {
	if i := strings.Index(key, "|"); i > 0 {
		return key[:i], key[i+1:]
	}
	return "", key
}

// xpLegacyScopeKey: régi, szerver nélküli sorok migrációja betöltéskor.
// A #ynm-go mai aktivitása RusChatről jött, a többi a fő szerveré.
func xpLegacyScopeKey(channel string) string {
	channel = strings.ToLower(strings.TrimSpace(channel))
	if !strings.HasPrefix(channel, "#") || strings.Contains(channel, "|") {
		return channel
	}
	if channel == "#ynm-go" {
		return xpScopeKey("ruschat.net", channel)
	}
	return xpScopeKey(XPMainNetwork, channel)
}

// xpStatsScopedURL: pontosan az adott szerver+szoba stat oldal linkje.
func xpStatsScopedURL(network, channel string) string {
	if network == "" || !strings.HasPrefix(channel, "#") {
		return XPStatsURL
	}
	return XPStatsURL + "?server=" + url.QueryEscape(network) + "&channel=" + url.QueryEscape(channel)
}

// xpMsgScope: üzenet scope kulcsa + linkje.
func xpMsgScope(msg YnMIrC.Message, channel string) (string, string) {
	network := msg.Network
	if network == "" && msg.OriginBot == "" {
		network = XPMainNetwork
	}
	return xpScopeKey(network, channel), xpStatsScopedURL(network, channel)
}

// XPData tárolja egy user XP adatait egy csatornán
type XPData struct {
	// DisplayNick a nick utoljára látott pontos írásmódja (kis-/nagybetű).
	// A map kulcs továbbra is kisbetűs az összehasonlításhoz.
	DisplayNick string
	XP          int
	LastXPGain  int64 // Unix timestamp másodpercben
	MsgCount    int
	Level       int
	LastSeen    int64
	// Hours: óránkénti aktivitás, 24 számláló (0-23 óra, helyi idő).
	// Minden XP-re jogosult üzenet növeli, cooldown alatt is.
	Hours [24]int
}

// XPManager kezeli az XP adatokat és mentést
type XPManager struct {
	sync.RWMutex
	db            map[string]map[string]*XPData // chan -> nick -> XPData
	config        *XPConfig
	dbFile        string
	backupDir     string
	cooldown      time.Duration
	backupTicker  *time.Ticker
	statsTicker   *time.Ticker
	excludedNicks map[string]bool
	// social: ki kivel beszél (nick említés) + emoji használat, data/xp_social.json
	socialLinks map[string]map[string]int // from -> to -> count
	socialEmoji map[string]map[string]int // nick -> emoji -> count
}

// XPPlugin handles XP-related IRC commands
type XPPlugin struct {
	Manager     *XPManager
	adminPlugin *owner.YnmAdminPlugin
}

// LoadXPConfig betölti a YAML konfigurációt
func LoadXPConfig(configFile string) (*XPConfig, error) {
	data, err := os.ReadFile(configFile)
	if err != nil {
		return nil, fmt.Errorf("config fájl olvasási hiba: %v", err)
	}

	var config XPConfig
	if err := yaml.Unmarshal(data, &config); err != nil {
		return nil, fmt.Errorf("YAML parsing hiba: %v", err)
	}

	// Default értékek beállítása
	if config.DefaultXPPerMsg <= 0 {
		config.DefaultXPPerMsg = 1
	}
	if config.DefaultLevelBase <= 0 {
		config.DefaultLevelBase = 100
	}

	// Csatornák konfigurációjának ellenőrzése
	for chanName, chanConfig := range config.Channels {
		if chanConfig.XPPerMsg <= 0 {
			config.Channels[chanName] = XPChannelConfig{
				Enabled:   chanConfig.Enabled,
				Ranks:     chanConfig.Ranks,
				XPPerMsg:  config.DefaultXPPerMsg,
				LevelBase: chanConfig.LevelBase,
			}
		}
		if chanConfig.LevelBase <= 0 {
			chanConfig := config.Channels[chanName]
			chanConfig.LevelBase = config.DefaultLevelBase
			config.Channels[chanName] = chanConfig
		}
	}

	return &config, nil
}

// Új XPManager létrehozása konfigurációból
func NewXPManagerFromConfig(configFile string) (*XPManager, error) {
	config, err := LoadXPConfig(configFile)
	if err != nil {
		return nil, err
	}

	// Cooldown parsing
	cooldown, err := time.ParseDuration(config.Cooldown)
	if err != nil {
		log.Printf("Hibás cooldown formátum (%s), alapértelmezett 60s használata", config.Cooldown)
		cooldown = 60 * time.Second
	}

	// Backup interval parsing
	backupInterval, err := time.ParseDuration(config.BackupInterval)
	if err != nil {
		log.Printf("Hibás backup interval formátum (%s), alapértelmezett 1h használata", config.BackupInterval)
		backupInterval = time.Hour
	}

	xm := &XPManager{
		db:            make(map[string]map[string]*XPData),
		config:        config,
		dbFile:        config.Database.File,
		backupDir:     config.Database.BackupDir,
		cooldown:      cooldown,
		excludedNicks: make(map[string]bool),
		socialLinks:   make(map[string]map[string]int),
		socialEmoji:   make(map[string]map[string]int),
	}

	// Excluded nicks beállítása
	for _, n := range config.ExcludedNicks {
		xm.excludedNicks[strings.ToLower(n)] = true
	}

	// VERIFY FILE BEFORE LOADING
	//log.Printf("🔍 Verifying XP database file: %s", xm.dbFile)
	if err := xm.VerifyDatabaseFile(); err != nil {
		log.Printf("❌ Database file verification failed: %v", err)
	} else {
		//log.Printf("✅ Database file verification passed")
	}

	// Betöltés
	//log.Printf("🔄 Starting XP database load...")
	if err := xm.load(); err != nil {
		log.Printf("❌ XP adatbázis betöltési hiba: %v", err)
	} else {
		//log.Printf("✅ XP database load completed")
	}

	xm.loadSocial()

	// Webes statisztika export (data/xp_stats.json): induláskor azonnal,
	// utána percenként, és minden XP-t adó üzenet után is frissül.
	xm.Lock()
	if err := xm.exportStatsUnsafe(); err != nil {
		log.Printf("XP stats export hiba: %v", err)
	}
	xm.Unlock()
	xm.statsTicker = time.NewTicker(time.Minute)
	go func() {
		for range xm.statsTicker.C {
			xm.Lock()
			if err := xm.exportStatsUnsafe(); err != nil {
				log.Printf("XP stats export hiba: %v", err)
			}
			xm.Unlock()
		}
	}()

	// Backup timer indítása
	if backupInterval > 0 {
		xm.backupTicker = time.NewTicker(backupInterval)
		go func() {
			for range xm.backupTicker.C {
				if err := xm.backup(); err != nil {
					log.Printf("XP backup hiba: %v", err)
				}
			}
		}()
	}

	return xm, nil
}

// NewXPPlugin creates a new XP plugin instance
func NewXPPlugin(manager *XPManager, adminPlugin *owner.YnmAdminPlugin) *XPPlugin {
	return &XPPlugin{Manager: manager, adminPlugin: adminPlugin}
}

// isAdmin: admin+ (level 3) ellenőrzés a veszélyes XP parancsokhoz.
func (xp *XPPlugin) isAdmin(msg YnMIrC.Message) bool {
	if xp.adminPlugin == nil {
		return false
	}
	nick, hostmask := YnMModule.GetEffectiveNickAndHost(xp.adminPlugin, msg.Sender)
	return YnMModule.HasMinAdminLevelWithDB(xp.adminPlugin.Db, nick, hostmask, msg.Channel, 3)
}

// getChannelConfig visszaadja egy csatorna konfigurációját
func (xm *XPManager) getChannelConfig(chanName string) *XPChannelConfig {
	if _, ch := xpParseScopeKey(chanName); ch != "" {
		chanName = ch
	}
	// Remove # prefix if present for config lookup
	cleanChanName := strings.TrimPrefix(strings.ToLower(chanName), "#")

	if config, exists := xm.config.Channels[cleanChanName]; exists {
		return &config
	}

	// Try with original name (including # if present)
	if config, exists := xm.config.Channels[chanName]; exists {
		return &config
	}

	// If no specific config, return default
	return &XPChannelConfig{
		Enabled:   true, // Default to enabled
		Ranks:     xm.config.DefaultRanks,
		XPPerMsg:  xm.config.DefaultXPPerMsg,
		LevelBase: xm.config.DefaultLevelBase,
	}
}

// load betölti az adatbázist fájlból
func (xm *XPManager) load() error {
	xm.Lock()
	defer xm.Unlock()

	// log.Printf("Attempting to load XP database from: %s", xm.dbFile)

	file, err := os.Open(xm.dbFile)
	if err != nil {
		if os.IsNotExist(err) {
			log.Printf("XP database file does not exist, starting with empty database")
			xm.db = make(map[string]map[string]*XPData)
			return nil
		}
		log.Printf("Error opening XP database: %v", err)
		return err
	}
	defer file.Close()

	// Initialize empty database
	xm.db = make(map[string]map[string]*XPData)

	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	lineNum := 0
	entriesLoaded := 0
	skippedLines := 0

	for scanner.Scan() {
		lineNum++
		line := strings.TrimSpace(scanner.Text())

		// Skip empty lines
		if line == "" {
			skippedLines++
			continue
		}

		// Skip ONLY lines that start with # AND have only one field (pure comments)
		// OR lines that are clearly header comments (contain "Format:" or "Database")
		// Data lines like "#magyar ml 1 ..." should NOT be skipped
		if strings.HasPrefix(line, "#") {
			fields := strings.Fields(line)
			// Check if it's a header/comment line
			isComment := len(fields) < 5 ||
				strings.Contains(line, "Format:") ||
				strings.Contains(line, "XP Database")

			if isComment {
				skippedLines++
				continue
			}
		}

		// format: chan nick xp last_xp_gain msgcount level last_seen
		parts := strings.Fields(line)

		if len(parts) < 5 {
			skippedLines++
			continue
		}

		// KRITIKUS JAVÍTÁS: Normalizáljuk a csatorna nevet betöltéskor
		chanName := xpLegacyScopeKey(parts[0])
		nick := strings.ToLower(parts[1])
		displayNick := parts[1] // tárolt pontos írásmód, régi soroknál kisbetűs marad

		xp, err1 := strconv.Atoi(parts[2])
		lastXpGain, err2 := strconv.ParseInt(parts[3], 10, 64)
		msgCount, err3 := strconv.Atoi(parts[4])

		if err1 != nil || err2 != nil || err3 != nil {
			skippedLines++
			continue
		}

		// Optional fields for backward compatibility
		level := 0
		lastSeen := time.Now().Unix()

		if len(parts) >= 6 {
			if l, err := strconv.Atoi(parts[5]); err == nil {
				level = l
			}
		}
		if len(parts) >= 7 {
			if ls, err := strconv.ParseInt(parts[6], 10, 64); err == nil {
				lastSeen = ls
			}
		}
		// Opcionális 8. mező: óránkénti aktivitás, 24 vesszős szám.
		// Régi fájlokban nincs ilyen mező, akkor minden óra 0 marad.
		var hours [24]int
		if len(parts) >= 8 {
			for i, h := range strings.Split(parts[7], ",") {
				if i >= 24 {
					break
				}
				if v, err := strconv.Atoi(h); err == nil && v > 0 {
					hours[i] = v
				}
			}
		}

		if xm.db[chanName] == nil {
			xm.db[chanName] = make(map[string]*XPData)
		}

		xm.db[chanName][nick] = &XPData{
			DisplayNick: displayNick,
			XP:          xp,
			LastXPGain:  lastXpGain,
			MsgCount:    msgCount,
			Level:       level,
			LastSeen:    lastSeen,
			Hours:       hours,
		}

		entriesLoaded++
	}

	if err := scanner.Err(); err != nil {
		log.Printf("Scanner error: %v", err)
		return err
	}

	//log.Printf("XP database loaded successfully: %d entries from %d total lines (%d skipped)", entriesLoaded, lineNum, skippedLines)
	//log.Printf("Channels in memory: %d", len(xm.db))
	//for chanName, users := range xm.db {
	// log.Printf("  Channel '%s': %d users", chanName, len(users))
	// }

	return nil
}

func (xm *XPManager) VerifyDatabaseFile() error {
	if _, err := os.Stat(xm.dbFile); os.IsNotExist(err) {
		log.Printf("📄 Database file does not exist yet: %s", xm.dbFile)
		return nil
	}

	//log.Printf("📄 Database file exists: %s", xm.dbFile)

	content, err := os.ReadFile(xm.dbFile)
	if err != nil {
		log.Printf("❌ Error reading database file: %v", err)
		return err
	}

	//log.Printf("📊 Database file size: %d bytes", len(content))

	// Check if file is empty or only contains comments
	lines := strings.Split(string(content), "\n")
	dataLines := 0
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line != "" && !strings.HasPrefix(line, "#") {
			dataLines++
		}
	}

	//log.Printf("📊 Database file contains %d data lines", dataLines)

	return nil
}

// mentés fájlba
func (xm *XPManager) save() error {
	xm.Lock()
	defer xm.Unlock()

	return xm.saveUnsafe()
}

// Backup készítése
func (xm *XPManager) backup() error {
	xm.RLock()
	defer xm.RUnlock()

	if _, err := os.Stat(xm.backupDir); os.IsNotExist(err) {
		err = os.MkdirAll(xm.backupDir, 0755)
		if err != nil {
			return err
		}
	}
	backupFile := fmt.Sprintf("%s/xp_backup_%s.dat", xm.backupDir, time.Now().Format("20060102_150405"))

	input, err := os.ReadFile(xm.dbFile)
	if err != nil {
		return err
	}
	err = os.WriteFile(backupFile, input, 0644)
	if err != nil {
		return err
	}
	log.Printf("XP backup készült: %s", backupFile)
	return nil
}

// calculateLevel calculates the level based on XP for a specific channel
func (xm *XPManager) calculateLevel(chanName string, xp int) int {
	chanConfig := xm.getChannelConfig(chanName)
	levelBase := chanConfig.LevelBase

	if xp < levelBase {
		return 0
	}

	// Exponential level progression: level = floor(log2(xp / levelBase)) + 1
	level := 0
	requiredXP := levelBase

	for xp >= requiredXP {
		level++
		requiredXP *= 2 // Each level requires double the XP
	}

	return level
}

// getXPForLevel returns the XP required for a specific level in a channel
func (xm *XPManager) getXPForLevel(chanName string, level int) int {
	if level <= 0 {
		return 0
	}

	chanConfig := xm.getChannelConfig(chanName)
	xp := chanConfig.LevelBase
	for i := 1; i < level; i++ {
		xp *= 2
	}
	return xp
}

// Rang meghatározása csatornánként
func (xm *XPManager) GetRank(chanName string, xp int) string {
	chanConfig := xm.getChannelConfig(chanName)

	if len(chanConfig.Ranks) == 0 {
		return "Nincs rang"
	}

	// Rangküszöbök csökkenő sorrendben
	var keys []int
	for k := range chanConfig.Ranks {
		keys = append(keys, k)
	}

	sort.Sort(sort.Reverse(sort.IntSlice(keys)))

	for _, threshold := range keys {
		if xp >= threshold {
			return chanConfig.Ranks[threshold]
		}
	}
	return "Újoncok"
}

// XP lekérése adott nick és csatorna esetén
func (xm *XPManager) GetXP(chanName, nick string) int {
	xm.RLock()
	defer xm.RUnlock()

	if users, ok := xm.db[strings.ToLower(chanName)]; ok {
		if data, ok2 := users[strings.ToLower(nick)]; ok2 {
			return data.XP
		}
	}
	return 0
}

// GetUserData returns full user data
func (xm *XPManager) GetUserData(chanName, nick string) *XPData {
	xm.RLock()
	defer xm.RUnlock()

	chanLower := strings.ToLower(chanName)
	nickLower := strings.ToLower(nick)

	// Ha a nick pontot tartalmaz, érvénytelen – ne adjuk vissza
	if strings.Contains(nickLower, ".") {
		return nil
	}

	if users, ok := xm.db[chanLower]; ok {
		if data, ok2 := users[nickLower]; ok2 {
			return &XPData{
				XP:         data.XP,
				LastXPGain: data.LastXPGain,
				MsgCount:   data.MsgCount,
				Level:      data.Level,
				LastSeen:   data.LastSeen,
				Hours:      data.Hours,
			}
		}
	}
	return nil
}

// XP hozzáadása cooldownnal
func (xm *XPManager) AddXP(chanName, nick string, amount int) (newXP int, levelUp bool, err error) {
	now := time.Now().Unix()

	// CRITICAL FIX: Normalize BEFORE any operations
	chanLower := strings.ToLower(chanName)
	nickLower := strings.ToLower(nick)

	if xm.excludedNicks[nickLower] {
		return 0, false, nil
	}

	// Check channel configuration - use ORIGINAL name for config lookup
	chanConfig := xm.getChannelConfig(chanName) // This handles normalization internally
	if !chanConfig.Enabled {
		return 0, false, nil
	}

	xm.Lock()
	defer xm.Unlock()

	// Use normalized names for database operations
	if xm.db[chanLower] == nil {
		xm.db[chanLower] = make(map[string]*XPData)
	}

	userData := xm.db[chanLower][nickLower]
	if userData == nil {
		userData = &XPData{
			Level:    0,
			LastSeen: now,
		}
		xm.db[chanLower][nickLower] = userData
	}
	if strings.TrimSpace(nick) != "" {
		userData.DisplayNick = strings.TrimSpace(nick)
	}

	// Óránkénti aktivitás: minden jogosult üzenet számít, cooldown alatt is.
	userData.Hours[time.Now().Hour()]++
	userData.LastSeen = now

	// Cooldown check
	if now-int64(xm.cooldown.Seconds()) < userData.LastXPGain {
		if err := xm.saveUnsafe(); err != nil {
			return userData.XP, false, err
		}
		_ = xm.exportStatsUnsafe()
		return userData.XP, false, nil
	}

	oldLevel := userData.Level
	userData.XP += amount
	userData.MsgCount++
	userData.LastXPGain = now
	userData.LastSeen = now

	// Use ORIGINAL channel name for level calculation (it normalizes internally)
	userData.Level = xm.calculateLevel(chanName, userData.XP)

	levelUp = userData.Level > oldLevel

	// CRITICAL FIX: Use saveUnsafe since we already hold the lock
	if err := xm.saveUnsafe(); err != nil {
		return userData.XP, levelUp, err
	}
	_ = xm.exportStatsUnsafe()

	return userData.XP, levelUp, nil
}

func (xm *XPManager) saveUnsafe() error {
	log.Printf("Saving XP database to: %s", xm.dbFile)

	// Create temporary file first
	tempFile := xm.dbFile + ".tmp"
	f, err := os.Create(tempFile)
	if err != nil {
		log.Printf("Error creating temp file: %v", err)
		return err
	}

	// Header comment
	if _, err := f.WriteString("# XP Database - Format: channel nick xp last_xp_gain msgcount level last_seen hours24csv\n"); err != nil {
		f.Close()
		os.Remove(tempFile)
		log.Printf("Error writing header: %v", err)
		return err
	}

	entriesWritten := 0
	for chanName, users := range xm.db {
		for nick, data := range users {
			hourParts := make([]string, 24)
			for i, h := range data.Hours {
				hourParts[i] = strconv.Itoa(h)
			}
			displayNick := data.DisplayNick
			if displayNick == "" {
				displayNick = nick
			}
			line := fmt.Sprintf("%s %s %d %d %d %d %d %s\n",
				chanName, displayNick, data.XP, data.LastXPGain, data.MsgCount, data.Level, data.LastSeen, strings.Join(hourParts, ","))
			if _, err := f.WriteString(line); err != nil {
				f.Close()
				os.Remove(tempFile)
				log.Printf("Error writing line: %v", err)
				return err
			}
			entriesWritten++
		}
	}

	if err := f.Close(); err != nil {
		os.Remove(tempFile)
		log.Printf("Error closing file: %v", err)
		return err
	}

	// Atomic rename
	if err := os.Rename(tempFile, xm.dbFile); err != nil {
		os.Remove(tempFile)
		log.Printf("Error renaming file: %v", err)
		return err
	}

	log.Printf("XP database saved successfully: %d entries written", entriesWritten)
	return nil
}

// XP beállítása (admin funkció)
func (xm *XPManager) SetXP(chanName, nick string, amount int) error {
	chanLower := strings.ToLower(chanName)
	nickLower := strings.ToLower(nick)

	xm.Lock()
	defer xm.Unlock()

	if xm.db[chanLower] == nil {
		xm.db[chanLower] = make(map[string]*XPData)
	}

	userData := xm.db[chanLower][nickLower]
	if userData == nil {
		userData = &XPData{
			LastSeen: time.Now().Unix(),
		}
		xm.db[chanLower][nickLower] = userData
	}

	if strings.TrimSpace(nick) != "" {
		userData.DisplayNick = strings.TrimSpace(nick)
	}
	userData.XP = amount
	userData.Level = xm.calculateLevel(chanName, amount)

	// saveUnsafe: a Lock már nálunk van, a save() deadlockot okozna.
	if err := xm.saveUnsafe(); err != nil {
		return err
	}
	return xm.exportStatsUnsafe()
}

// XP törlése egy nicken
func (xm *XPManager) DeleteXP(nick string) error {
	nickLower := strings.ToLower(nick)

	xm.Lock()
	defer xm.Unlock()

	found := false
	for chanName, users := range xm.db {
		if _, ok := users[nickLower]; ok {
			delete(users, nickLower)
			found = true

			// If channel is now empty, remove it
			if len(users) == 0 {
				delete(xm.db, chanName)
			}
		}
	}

	if !found {
		return fmt.Errorf("user not found")
	}

	if err := xm.saveUnsafe(); err != nil {
		return err
	}
	return xm.exportStatsUnsafe()
}

// XP top lista egy csatornán
func (xm *XPManager) TopXP(chanName string, limit int) []struct {
	Nick     string
	XP       int
	Level    int
	MsgCount int
} {
	xm.RLock()
	defer xm.RUnlock()

	var list []struct {
		Nick     string
		XP       int
		Level    int
		MsgCount int
	}

	users, ok := xm.db[strings.ToLower(chanName)]
	if !ok {
		return list
	}

	for nick, data := range users {
		displayNick := data.DisplayNick
		if displayNick == "" {
			displayNick = nick
		}
		list = append(list, struct {
			Nick     string
			XP       int
			Level    int
			MsgCount int
		}{displayNick, data.XP, data.Level, data.MsgCount})
	}

	// Rendezés XP szerint csökkenő sorrendben
	sort.Slice(list, func(i, j int) bool {
		return list[i].XP > list[j].XP
	})

	if limit > 0 && len(list) > limit {
		list = list[:limit]
	}

	return list
}

// GetStats returns channel statistics
func (xm *XPManager) GetStats(chanName string) (totalUsers, totalXP, totalMessages int) {
	xm.RLock()
	defer xm.RUnlock()

	users, ok := xm.db[strings.ToLower(chanName)]
	if !ok {
		return 0, 0, 0
	}

	totalUsers = len(users)
	for _, data := range users {
		totalXP += data.XP
		totalMessages += data.MsgCount
	}

	return totalUsers, totalXP, totalMessages
}

// GetPosition visszaadja a nick helyezését (1-től) a csatorna XP listáján,
// 0-t ha nincs adata.
func (xm *XPManager) GetPosition(chanName, nick string) int {
	xm.RLock()
	defer xm.RUnlock()
	users, ok := xm.db[strings.ToLower(chanName)]
	if !ok {
		return 0
	}
	me, ok := users[strings.ToLower(nick)]
	if !ok {
		return 0
	}
	pos := 1
	for otherNick, data := range users {
		if otherNick == strings.ToLower(nick) {
			continue
		}
		if data.XP > me.XP || (data.XP == me.XP && data.MsgCount > me.MsgCount) {
			pos++
		}
	}
	return pos
}

// --- Ki kivel beszél (pókháló) + emoji statisztika ---

// xpStatsExcludedNick: szerverlista-szerű / szolgáltatás / bot bejegyzések,
// amik nem valós felhasználók (pl. *.undernet.org, priv, x, mod).
func xpStatsExcludedNick(nick string) bool {
	n := strings.ToLower(strings.TrimSpace(nick))
	if n == "" || strings.Contains(n, ".") || strings.Contains(n, "*") {
		return true
	}
	switch n {
	case "priv", "privat", "x", "w", "mod", "admin", "undernet", "services",
		"chanserv", "nickserv", "operserv", "hostserv", "memoserv", "botserv",
		"global", "irc", "server", "system", "root", "webirc":
		return true
	}
	if strings.HasPrefix(n, "ynm-") || strings.HasPrefix(n, "ynm_") ||
		strings.HasPrefix(n, "flooder") || strings.Contains(n, "bot") {
		return true
	}
	// Csak számból álló nick: Discord ID / szerver bejegyzés.
	onlyDigits := true
	for _, r := range n {
		if !unicode.IsDigit(r) {
			onlyDigits = false
			break
		}
	}
	return onlyDigits
}

type xpSocialFile struct {
	Links map[string]map[string]int `json:"links"`
	Emoji map[string]map[string]int `json:"emoji"`
}

func (xm *XPManager) socialFilePath() string {
	dir := filepath.Dir(xm.dbFile)
	if dir == "" {
		dir = "."
	}
	return filepath.Join(dir, "xp_social.json")
}

func (xm *XPManager) loadSocial() {
	data, err := os.ReadFile(xm.socialFilePath())
	if err != nil {
		return
	}
	var f xpSocialFile
	if json.Unmarshal(data, &f) != nil {
		return
	}
	if f.Links != nil {
		xm.socialLinks = f.Links
	}
	if f.Emoji != nil {
		xm.socialEmoji = f.Emoji
	}
}

// saveSocialUnsafe: a hívónak tartania kell az xm Lock-ot.
func (xm *XPManager) saveSocialUnsafe() {
	data, err := json.Marshal(xpSocialFile{Links: xm.socialLinks, Emoji: xm.socialEmoji})
	if err != nil {
		return
	}
	path := xm.socialFilePath()
	if os.WriteFile(path+".tmp", data, 0644) == nil {
		_ = os.Rename(path+".tmp", path)
	}
}

var xpEmoticons = []string{":-)", ":-(", ":-D", ":-P", ";-)", ":-O", ":)", ":(", ":D", ":P", ";)", ":O", ":o", "<3", "xD", "XD", ":3", "^^"}

// countEmoji megszámolja az emoji/emoticon előfordulásokat egy üzenetben.
func countEmoji(text string) map[string]int {
	out := make(map[string]int)
	rest := text
	for _, e := range xpEmoticons {
		if c := strings.Count(rest, e); c > 0 {
			out[e] = c
			rest = strings.ReplaceAll(rest, e, " ")
		}
	}
	for _, r := range rest {
		if (r >= 0x1F300 && r <= 0x1FAFF) || (r >= 0x2600 && r <= 0x27BF) {
			out[string(r)]++
		}
	}
	return out
}

// RecordSocial rögzíti, kinek szólt az üzenet (ismert nick említése a
// csatornán) és az emoji használatot. Csak valódi csatornaüzenetekre.
func (xm *XPManager) RecordSocial(chanName, nick, text string) {
	if !strings.HasPrefix(chanName, "#") || xpStatsExcludedNick(nick) {
		return
	}
	from := strings.ToLower(nick)
	emoji := countEmoji(text)

	xm.Lock()
	defer xm.Unlock()

	changed := false
	if len(emoji) > 0 {
		if xm.socialEmoji[from] == nil {
			xm.socialEmoji[from] = make(map[string]int)
		}
		for e, c := range emoji {
			xm.socialEmoji[from][e] += c
		}
		changed = true
	}

	// Említés: a csatornán ismert nickek keresése a szövegben.
	known := xm.db[strings.ToLower(chanName)]
	if len(known) > 0 {
		mentioned := make(map[string]bool)
		for _, tok := range strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
			return !(unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '-' || r == '[' || r == ']')
		}) {
			if tok == from || mentioned[tok] || xpStatsExcludedNick(tok) {
				continue
			}
			if _, ok := known[tok]; ok {
				mentioned[tok] = true
			}
		}
		for to := range mentioned {
			if xm.socialLinks[from] == nil {
				xm.socialLinks[from] = make(map[string]int)
			}
			xm.socialLinks[from][to]++
			changed = true
		}
	}

	if changed {
		xm.saveSocialUnsafe()
		_ = xm.exportStatsUnsafe()
	}
}

// --- Webes statisztika export: data/xp_stats.json ---

type xpStatsUser struct {
	Nick           string  `json:"nick"`
	Server         string  `json:"server"`
	Channel        string  `json:"channel"`
	XP             int     `json:"xp"`
	Level          int     `json:"level"`
	Rank           string  `json:"rank"`
	Messages       int     `json:"messages"`
	HourlyActivity [24]int `json:"hourly_activity"`
	LastSeen       int64   `json:"last_seen"`
}

type xpStatsChannel struct {
	Server         string  `json:"server"`
	Channel        string  `json:"channel"`
	Users          int     `json:"users"`
	TotalXP        int     `json:"total_xp"`
	TotalMessages  int     `json:"total_messages"`
	HourlyActivity [24]int `json:"hourly_activity"`
}

type xpStatsHour struct {
	Hour     int `json:"hour"`
	Messages int `json:"messages"`
}

type xpStatsLevel struct {
	Level int `json:"level"`
	Users int `json:"users"`
}

type xpStatsSocialNode struct {
	Nick       string `json:"nick"`
	Messages   int    `json:"messages"`
	EmojiTotal int    `json:"emoji_total"`
	TopEmoji   string `json:"top_emoji,omitempty"`
}

type xpStatsSocialLink struct {
	From  string `json:"from"`
	To    string `json:"to"`
	Count int    `json:"count"`
}

type xpStatsSocial struct {
	Nodes []xpStatsSocialNode `json:"nodes"`
	Links []xpStatsSocialLink `json:"links"`
}

type xpStatsExport struct {
	GeneratedAt       string           `json:"generated_at"`
	StatsURL          string           `json:"stats_url"`
	Totals            map[string]int   `json:"totals"`
	TopWriters        []xpStatsUser    `json:"top_writers"`
	TopXP             []xpStatsUser    `json:"top_xp"`
	Channels          []xpStatsChannel `json:"channels"`
	HourlyActivity    []xpStatsHour    `json:"hourly_activity"`
	HourlyTotals      [24]int          `json:"hourly_totals"`
	LevelDistribution []xpStatsLevel   `json:"level_distribution"`
	Users             []xpStatsUser    `json:"users"`
	Social            xpStatsSocial    `json:"social"`
}

// StatsFilePath az export JSON útvonala (az xp.db mellett: data/xp_stats.json).
func (xm *XPManager) StatsFilePath() string {
	dir := filepath.Dir(xm.dbFile)
	if dir == "" {
		dir = "."
	}
	return filepath.Join(dir, "xp_stats.json")
}

// ExportStats kiírja a data/xp_stats.json fájlt a weboldalnak.
func (xm *XPManager) ExportStats() error {
	xm.Lock()
	defer xm.Unlock()
	return xm.exportStatsUnsafe()
}

// exportStatsUnsafe: a hívónak tartania kell az xm Lock-ot.
func (xm *XPManager) exportStatsUnsafe() error {
	export := xpStatsExport{
		GeneratedAt: time.Now().Format(time.RFC3339),
		StatsURL:    XPStatsURL,
		Totals:      map[string]int{},
		TopWriters:  []xpStatsUser{},
		TopXP:       []xpStatsUser{},
		Channels:    []xpStatsChannel{},
		Users:       []xpStatsUser{},
	}

	uniqueNicks := make(map[string]bool)
	levelCounts := make(map[int]int)
	totalXP, totalMessages := 0, 0

	for scopeKey, users := range xm.db {
		server, chanName := xpParseScopeKey(scopeKey)
		if !strings.HasPrefix(chanName, "#") {
			continue // privát/Discord/szerver bejegyzések nem kerülnek a webstatisztikába
		}
		chanStats := xpStatsChannel{Server: server, Channel: chanName}
		for nick, data := range users {
			if xpStatsExcludedNick(nick) {
				continue
			}
			chanStats.Users++
			uniqueNicks[nick] = true
			levelCounts[data.Level]++
			totalXP += data.XP
			totalMessages += data.MsgCount
			chanStats.TotalXP += data.XP
			chanStats.TotalMessages += data.MsgCount
			for h := 0; h < 24; h++ {
				chanStats.HourlyActivity[h] += data.Hours[h]
				export.HourlyTotals[h] += data.Hours[h]
			}
			displayNick := data.DisplayNick
			if displayNick == "" {
				displayNick = nick
			}
			export.Users = append(export.Users, xpStatsUser{
				Nick:           displayNick,
				Server:         server,
				Channel:        chanName,
				XP:             data.XP,
				Level:          data.Level,
				Rank:           xm.GetRank(scopeKey, data.XP),
				Messages:       data.MsgCount,
				HourlyActivity: data.Hours,
				LastSeen:       data.LastSeen,
			})
		}
		if chanStats.Users > 0 {
			export.Channels = append(export.Channels, chanStats)
		}
	}

	sort.Slice(export.Users, func(i, j int) bool {
		if export.Users[i].XP != export.Users[j].XP {
			return export.Users[i].XP > export.Users[j].XP
		}
		if export.Users[i].Messages != export.Users[j].Messages {
			return export.Users[i].Messages > export.Users[j].Messages
		}
		if export.Users[i].Nick != export.Users[j].Nick {
			return export.Users[i].Nick < export.Users[j].Nick
		}
		return export.Users[i].Channel < export.Users[j].Channel
	})
	sort.Slice(export.Channels, func(i, j int) bool {
		if export.Channels[i].TotalMessages != export.Channels[j].TotalMessages {
			return export.Channels[i].TotalMessages > export.Channels[j].TotalMessages
		}
		if export.Channels[i].Server != export.Channels[j].Server {
			return export.Channels[i].Server < export.Channels[j].Server
		}
		return export.Channels[i].Channel < export.Channels[j].Channel
	})

	// Top írók: üzenetszám szerint; Top XP: XP szerint. Mindkettő max 20.
	byMessages := make([]xpStatsUser, len(export.Users))
	copy(byMessages, export.Users)
	sort.Slice(byMessages, func(i, j int) bool {
		if byMessages[i].Messages != byMessages[j].Messages {
			return byMessages[i].Messages > byMessages[j].Messages
		}
		return byMessages[i].XP > byMessages[j].XP
	})
	if len(byMessages) > 20 {
		byMessages = byMessages[:20]
	}
	export.TopWriters = byMessages
	topXP := export.Users
	if len(topXP) > 20 {
		topXP = topXP[:20]
	}
	export.TopXP = topXP

	for h := 0; h < 24; h++ {
		export.HourlyActivity = append(export.HourlyActivity, xpStatsHour{Hour: h, Messages: export.HourlyTotals[h]})
	}
	var levels []int
	for lvl := range levelCounts {
		levels = append(levels, lvl)
	}
	sort.Ints(levels)
	for _, lvl := range levels {
		export.LevelDistribution = append(export.LevelDistribution, xpStatsLevel{Level: lvl, Users: levelCounts[lvl]})
	}

	// Pókháló: csomópontok (üzenetszám + emoji) és kapcsolatok.
	{
		msgByNick := make(map[string]int)
		for _, u := range export.Users {
			msgByNick[u.Nick] += u.Messages
		}
		nodeNicks := make(map[string]bool)
		for from, tos := range xm.socialLinks {
			if xpStatsExcludedNick(from) {
				continue
			}
			for to, c := range tos {
				if xpStatsExcludedNick(to) || c <= 0 {
					continue
				}
				export.Social.Links = append(export.Social.Links, xpStatsSocialLink{From: from, To: to, Count: c})
				nodeNicks[from] = true
				nodeNicks[to] = true
			}
		}
		sort.Slice(export.Social.Links, func(i, j int) bool {
			return export.Social.Links[i].Count > export.Social.Links[j].Count
		})
		if len(export.Social.Links) > 200 {
			export.Social.Links = export.Social.Links[:200]
		}
		// Kapcsolat nélküli top írók is látszódjanak a pókhálón.
		for _, u := range export.TopWriters {
			nodeNicks[u.Nick] = true
		}
		for nick := range nodeNicks {
			node := xpStatsSocialNode{Nick: nick, Messages: msgByNick[nick]}
			topCount := 0
			for e, c := range xm.socialEmoji[nick] {
				node.EmojiTotal += c
				if c > topCount {
					topCount = c
					node.TopEmoji = e
				}
			}
			export.Social.Nodes = append(export.Social.Nodes, node)
		}
		sort.Slice(export.Social.Nodes, func(i, j int) bool {
			return export.Social.Nodes[i].Messages > export.Social.Nodes[j].Messages
		})
		if len(export.Social.Nodes) > 40 {
			keep := make(map[string]bool)
			export.Social.Nodes = export.Social.Nodes[:40]
			for _, n := range export.Social.Nodes {
				keep[n.Nick] = true
			}
			links := export.Social.Links[:0]
			for _, l := range export.Social.Links {
				if keep[l.From] && keep[l.To] {
					links = append(links, l)
				}
			}
			export.Social.Links = links
		}
		if export.Social.Nodes == nil {
			export.Social.Nodes = []xpStatsSocialNode{}
		}
		if export.Social.Links == nil {
			export.Social.Links = []xpStatsSocialLink{}
		}
	}

	export.Totals["entries"] = len(export.Users)
	export.Totals["users"] = len(uniqueNicks)
	export.Totals["channels"] = len(export.Channels)
	export.Totals["total_xp"] = totalXP
	export.Totals["total_messages"] = totalMessages

	data, err := json.MarshalIndent(export, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	path := xm.StatsFilePath()
	tmpFile := path + ".tmp"
	if err := os.WriteFile(tmpFile, data, 0644); err != nil {
		return err
	}
	return os.Rename(tmpFile, path)
}

// userLang feloldja a küldő nyelvét (!lang mentés, DB Hu/Ro, alap magyar).
func (xp *XPPlugin) userLang(msg YnMIrC.Message) string {
	nick := msg.Nick
	dbLang := ""
	if xp.adminPlugin != nil && xp.adminPlugin.Db != nil && msg.Sender != "" {
		effNick, effHost := YnMModule.GetEffectiveNickAndHost(xp.adminPlugin, msg.Sender)
		if nick == "" {
			nick = effNick
		}
		if info, err := xp.adminPlugin.Db.GetUserInfoByHost(effHost); err == nil && info != nil {
			dbLang = info.Lang
		}
	}
	return YnMLang.ResolveUserLang(nick, dbLang)
}

// HandleMessage implements the Plugin interface
func (xp *XPPlugin) HandleMessage(msg YnMIrC.Message) string {
	text := strings.TrimSpace(msg.Text)
	fields := strings.Fields(text)
	if len(fields) > 0 {
		switch strings.ToLower(fields[0]) {
		case "!xp", "!xptop", "!topxp", "!ranks", "!rank":
			return xp.HandleXPCommand(msg)
		case "!stats":
			// Sima !stats és !stats #csatorna: XP csatorna statisztika.
			// A !stats global és más argumentum a status pluginé marad
			// (VIP bot statisztika), ezért itt nem kezeljük.
			if len(fields) == 1 || (len(fields) == 2 && strings.HasPrefix(fields[1], "#")) {
				return xp.HandleXPCommand(msg)
			}
			return ""
		}
	}

	// Handle regular message XP gain
	return xp.HandleXPGain(msg)
}

// HandleXPCommand handles IRC messages for XP commands.
// Parancsok: !xp [nick], !rank [nick], !xp top / !xptop / !topxp,
// !xp stats / !stats [#csatorna], !xp ranks / !ranks.
// A válasz nyelve a felhasználó !lang beállítása (alap: magyar).
func (xp *XPPlugin) HandleXPCommand(msg YnMIrC.Message) string {
	text := strings.TrimSpace(msg.Text)
	fields := strings.Fields(text)
	if len(fields) == 0 {
		return ""
	}
	cmd := strings.ToLower(fields[0])
	lang := xp.userLang(msg)
	t := func(key YnMLang.MessageKey, args ...interface{}) string {
		return YnMLang.T(lang, key, args...)
	}

	// Admin alparancsok (változatlan jogosultság: admin, 3-as szint)
	if cmd == "!xp" && len(fields) >= 2 {
		switch strings.ToLower(fields[1]) {
		case "save":
			if !xp.isAdmin(msg) {
				return "⛔ Ehhez Admin jogosultság kell."
			}
			if err := xp.Manager.ForceSave(); err != nil {
				return fmt.Sprintf("Save failed: %v", err)
			}
			return "XP database saved manually"
		case "debug":
			if !xp.isAdmin(msg) {
				return "⛔ Ehhez Admin jogosultság kell."
			}
			xp.Manager.RLock()
			totalChans := len(xp.Manager.db)
			totalUsers := 0
			for _, users := range xp.Manager.db {
				totalUsers += len(users)
			}
			xp.Manager.RUnlock()
			fileExists := "NO"
			fileSize := int64(0)
			if info, err := os.Stat(xp.Manager.dbFile); err == nil {
				fileExists = "YES"
				fileSize = info.Size()
			}
			return fmt.Sprintf("DEBUG: %d channels in memory, %d total users | File: %s exists=%s size=%d bytes | Stats: %s",
				totalChans, totalUsers, xp.Manager.dbFile, fileExists, fileSize, xp.Manager.StatsFilePath())
		case "file":
			if !xp.isAdmin(msg) {
				return "⛔ Ehhez Admin jogosultság kell."
			}
			content, err := os.ReadFile(xp.Manager.dbFile)
			if err != nil {
				return fmt.Sprintf("Error reading file: %v", err)
			}
			lines := strings.Split(string(content), "\n")
			preview := ""
			count := 0
			for _, line := range lines {
				if strings.TrimSpace(line) != "" && !strings.HasPrefix(line, "#") {
					preview += line + " | "
					count++
					if count >= 3 {
						break
					}
				}
			}
			return fmt.Sprintf("File has %d lines. First entries: %s", len(lines), preview)
		case "del", "delete":
			if !xp.isAdmin(msg) {
				return "⛔ Az XP törléshez Admin jogosultság kell."
			}
			if len(fields) >= 3 {
				targetNick := fields[2]
				if err := xp.Manager.DeleteXP(targetNick); err != nil {
					return fmt.Sprintf("Hiba %s törlésekor: %v", targetNick, err)
				}
				return fmt.Sprintf("%s XP adatai törölve lettek.", targetNick)
			}
			return ""
		}
	}

	// Top lista: !xp top, !xptop, !topxp
	if cmd == "!xptop" || cmd == "!topxp" || (cmd == "!xp" && len(fields) >= 2 && strings.EqualFold(fields[1], "top")) {
		scopeKey, statsURL := xpMsgScope(msg, msg.Channel)
		topList := xp.Manager.TopXP(scopeKey, 10)
		if len(topList) == 0 {
			return t(YnMLang.MsgXPNoData)
		}
		response := t(YnMLang.MsgXPTopTitle)
		for i, entry := range topList {
			medal := ""
			switch i {
			case 0:
				medal = "🥇"
			case 1:
				medal = "🥈"
			case 2:
				medal = "🥉"
			default:
				medal = fmt.Sprintf("%d.", i+1)
			}
			response += t(YnMLang.MsgXPTopEntry, medal, entry.Nick, entry.XP, entry.Level)
		}
		return strings.TrimSpace(response) + " " + statsURL
	}

	// Statisztika: !xp stats, !stats, !stats #csatorna
	if cmd == "!stats" || (cmd == "!xp" && len(fields) >= 2 && strings.EqualFold(fields[1], "stats")) {
		channel := msg.Channel
		if cmd == "!stats" && len(fields) == 2 && strings.HasPrefix(fields[1], "#") {
			channel = fields[1]
		}
		scopeKey, statsURL := xpMsgScope(msg, channel)
		totalUsers, totalXP, totalMessages := xp.Manager.GetStats(scopeKey)
		if totalUsers == 0 {
			return t(YnMLang.MsgXPNoData)
		}
		return strings.Replace(t(YnMLang.MsgXPStats, channel, totalUsers, totalXP, totalMessages,
			totalXP/totalUsers, totalMessages/totalUsers), XPStatsURL, statsURL, 1)
	}

	// Rangok listája: !xp ranks, !ranks
	if cmd == "!ranks" || (cmd == "!xp" && len(fields) >= 2 && strings.EqualFold(fields[1], "ranks")) {
		chanConfig := xp.Manager.getChannelConfig(msg.Channel)
		if len(chanConfig.Ranks) == 0 {
			return t(YnMLang.MsgXPRanksNone)
		}
		var ranks []string
		var keys []int
		for k := range chanConfig.Ranks {
			keys = append(keys, k)
		}
		sort.Ints(keys)
		for _, xpReq := range keys {
			ranks = append(ranks, fmt.Sprintf("%s (%d XP)", chanConfig.Ranks[xpReq], xpReq))
		}
		_, statsURL := xpMsgScope(msg, msg.Channel)
		return t(YnMLang.MsgXPRanksTitle) + strings.Join(ranks, ", ") + " " + statsURL
	}

	// Saját (vagy megadott nick) rang/szint: !rank [nick]
	if cmd == "!rank" {
		targetNick := msg.Nick
		if len(fields) >= 2 {
			targetNick = fields[1]
		}
		scopeKey, _ := xpMsgScope(msg, msg.Channel)
		userData := xp.Manager.GetUserData(scopeKey, targetNick)
		if userData == nil {
			if strings.EqualFold(targetNick, msg.Nick) {
				return t(YnMLang.MsgXPNone, msg.Nick)
			}
			return t(YnMLang.MsgXPOtherNone, targetNick)
		}
		rank := xp.Manager.GetRank(scopeKey, userData.XP)
		position := xp.Manager.GetPosition(scopeKey, targetNick)
		return t(YnMLang.MsgXPRank, targetNick, rank, userData.Level, userData.XP, userData.MsgCount, position)
	}

	// Saját XP: !xp
	if cmd == "!xp" && len(fields) == 1 {
		scopeKey, _ := xpMsgScope(msg, msg.Channel)
		userData := xp.Manager.GetUserData(scopeKey, msg.Nick)
		if userData == nil {
			return t(YnMLang.MsgXPNone, msg.Nick)
		}
		rank := xp.Manager.GetRank(scopeKey, userData.XP)
		nextLevelXP := xp.Manager.getXPForLevel(scopeKey, userData.Level+1)
		progress := ""
		if nextLevelXP > 0 {
			needed := nextLevelXP - userData.XP
			if needed < 0 {
				needed = 0
			}
			progress = t(YnMLang.MsgXPNextLevel, needed)
		}
		return t(YnMLang.MsgXPSelf, msg.Nick, userData.XP, userData.Level, rank, userData.MsgCount, progress)
	}

	// Más user XP-je: !xp <nick>
	if cmd == "!xp" && len(fields) == 2 {
		targetNick := fields[1]
		scopeKey, _ := xpMsgScope(msg, msg.Channel)
		userData := xp.Manager.GetUserData(scopeKey, targetNick)
		if userData == nil {
			return t(YnMLang.MsgXPOtherNone, targetNick)
		}
		rank := xp.Manager.GetRank(scopeKey, userData.XP)
		return t(YnMLang.MsgXPOther, targetNick, userData.XP, userData.Level, rank, userData.MsgCount)
	}

	return ""
}

// HandleXPGain processes regular messages for XP gain
func (xp *XPPlugin) HandleXPGain(msg YnMIrC.Message) string {
	// Skip commands and very short messages
	if strings.HasPrefix(msg.Text, "!") || len(strings.TrimSpace(msg.Text)) < 3 {
		return ""
	}

	// Ki kivel beszél + emoji gyűjtés a webes pókhálóhoz.
	xp.Manager.RecordSocial(msg.Channel, msg.Nick, msg.Text)

	// Csatorna specifikus XP mennyiség
	chanConfig := xp.Manager.getChannelConfig(msg.Channel)

	scopeKey, _ := xpMsgScope(msg, msg.Channel)
	newXP, levelUp, err := xp.Manager.AddXP(scopeKey, msg.Nick, chanConfig.XPPerMsg)
	if err != nil {
		return ""
	}

	// Level up üzenet a felhasználó nyelvén
	if levelUp {
		userData := xp.Manager.GetUserData(scopeKey, msg.Nick)
		if userData != nil {
			rank := xp.Manager.GetRank(scopeKey, userData.XP)
			return YnMLang.T(xp.userLang(msg), YnMLang.MsgXPLevelUp,
				msg.Nick, userData.Level, newXP, rank)
		}
	}

	return ""
}

// OnTick implements the Plugin interface - called periodically
func (xp *XPPlugin) OnTick() []YnMIrC.Message {
	return nil
}

// Shutdown meghívása program leállításkor
func (xm *XPManager) Shutdown() {
	if xm.backupTicker != nil {
		xm.backupTicker.Stop()
	}
	if xm.statsTicker != nil {
		xm.statsTicker.Stop()
	}

	// Final save with proper error handling
	if err := xm.save(); err != nil {
		log.Printf("XP final save error: %v", err)
	}
	if err := xm.ExportStats(); err != nil {
		log.Printf("XP final stats export error: %v", err)
	}
}

// IsChannelEnabled checks if XP tracking is enabled for a channel
func (xm *XPManager) IsChannelEnabled(chanName string) bool {
	chanConfig := xm.getChannelConfig(chanName)
	return chanConfig.Enabled
}

// IsNickExcluded checks if a nick is excluded from XP tracking
func (xm *XPManager) IsNickExcluded(nick string) bool {
	xm.RLock()
	defer xm.RUnlock()
	return xm.excludedNicks[strings.ToLower(nick)]
}

func (xm *XPManager) ForceSave() error {
	if err := xm.save(); err != nil {
		return err
	}
	return xm.ExportStats()
}
