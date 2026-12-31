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
	"context"
	"encoding/json"
	"fmt"
	"git.ynm.hu/markus/YnM-Go/YnMConfig"
	"git.ynm.hu/markus/YnM-Go/YnMIrC"
	"git.ynm.hu/markus/YnM-Go/YnMModuls/discord"
	"git.ynm.hu/markus/YnM-Go/YnMModuls/telegram"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"       // ÚJ!
	"path/filepath" // ÚJ!
	"sort"
	"strings"
	"sync"
	"time"
)

type LatestMusicPlugin struct {
	bot             *YnMIrC.Client
	discord         *discord.DiscordAdapter
	telegram        *telegram.TelegramAdapter
	channels        []string
	discordChannels []string
	interval        time.Duration
	dailyLimit      int
	lastHash        string
	mutex           sync.RWMutex
	ticker          *time.Ticker
	stopChan        chan struct{}
	stopOnce        sync.Once
	checkMu         sync.Mutex // single-flight: egyszerre egy ellenőrzés
	apiURL          string
	// ÚJ: Facebook konfiguráció
	facebookEnabled    bool
	facebookScriptPath string
}

type MusicAPIResponse struct {
	Name          string `json:"name"`
	Category      string `json:"category"`
	SizeFormatted string `json:"size_formatted"`
	AddedDate     string `json:"added_date"`
}

// Új konstruktor: config-ból automatikusan szétválogatja IRC és Discord csatornákat
func NewLatestMusicPluginWithDiscord(bot *YnMIrC.Client, config *YnMConfig.Config,
	discordAdapter *discord.DiscordAdapter, telegramAdapter *telegram.TelegramAdapter) *LatestMusicPlugin {
	var discordChannels []string
	var ircChannels []string

	//log.Printf("🔍 LatestMusic csatornák feldolgozása...")

	// Csatornák szétválogatása
	for _, channel := range config.LatestMusicChannels {
		if isDiscordChannelMusic(channel) {
			discordChannels = append(discordChannels, channel)
			//	log.Printf("  🎮 Discord csatorna: %s", channel)
		} else {
			ircChannels = append(ircChannels, channel)
			//log.Printf("  📡 IRC csatorna: %s", channel)
		}
	}

	// Konzisztencia ellenőrzés: ha vannak Discord csatornák, de nincs adapter
	if len(discordChannels) > 0 && discordAdapter == nil {
		log.Printf("⚠️ FIGYELEM: Discord csatornák megadva, de Discord adapter nincs inicializálva!")
	}

	interval := parseDurationMusic(config.LatestMusicInterval)
	dailyLimit := config.LatestMusicDailyLimit
	if dailyLimit <= 0 {
		dailyLimit = 1
	}

	// ÚJ: Facebook konfiguráció beolvasása
	facebookEnabled := false
	facebookScriptPath := "/home/bot/facebook-poster/postfb.js"

	// Ha van Facebook konfig a config-ban, használjuk azt
	if config.FacebookEnabled {
		facebookEnabled = true
		if config.FacebookScriptPath != "" {
			facebookScriptPath = config.FacebookScriptPath
		}
		//log.Printf("  📘 Facebook posztolás: ENGEDÉLYEZVE")
		//log.Printf("     Script: %s", facebookScriptPath)
	}

	//log.Printf("⏰ LatestMusic beállítások:")
	//log.Printf("   📊 IRC csatornák: %d", len(ircChannels))
	//log.Printf("   📊 Discord csatornák: %d", len(discordChannels))
	//log.Printf("   📊 Telegram: %v", telegramAdapter != nil && telegramAdapter.IsEnabled())
	//log.Printf("   📘 Facebook: %v", facebookEnabled)
	//log.Printf("   ⏱️  Interval: %v", interval)

	return &LatestMusicPlugin{
		bot:                bot,
		discord:            discordAdapter,
		telegram:           telegramAdapter,
		channels:           ircChannels,
		dailyLimit:         dailyLimit,
		discordChannels:    discordChannels,
		interval:           interval,
		stopChan:           make(chan struct{}),
		apiURL:             "https://ynm.hu/wp-json/legszebbnotak/v1/latest",
		facebookEnabled:    facebookEnabled,    // ÚJ!
		facebookScriptPath: facebookScriptPath, // ÚJ!
	}
}

// Eredeti IRC-only konstruktor (backward compatibility)
func NewLatestMusicPlugin(bot *YnMIrC.Client, channels []string, interval time.Duration) *LatestMusicPlugin {
	return &LatestMusicPlugin{
		bot:      bot,
		channels: channels,
		interval: interval,
		stopChan: make(chan struct{}),
		apiURL:   "https://ynm.hu/wp-json/legszebbnotak/v1/latest",
	}
}

// isDiscordChannelMusic ellenőrzi, hogy a channel ID csak számokat tartalmaz-e (Discord channel ID)
func isDiscordChannelMusic(channel string) bool {
	if len(channel) == 0 {
		return false
	}
	for _, char := range channel {
		if char < '0' || char > '9' {
			return false
		}
	}
	return true
}

// parseDurationMusic string időtartamot konvertál time.Duration-ra
func parseDurationMusic(durationStr string) time.Duration {
	duration, err := time.ParseDuration(durationStr)
	if err != nil {
		//log.Printf("⚠️ LatestMusic: Érvénytelen időtartam (%s), alapértelmezett 5 perc használata", durationStr)
		return 5 * time.Minute
	}
	//log.Printf("✅ LatestMusic interval sikeresen beállítva: %v", duration)
	return duration
}

func (p *LatestMusicPlugin) Start() {
	if len(p.channels) > 0 {
		//log.Printf("📡 IRC csatornák: %v", p.channels)
	}
	if len(p.discordChannels) > 0 {
		//log.Printf("🎮 Discord csatornák: %v", p.discordChannels)
	}

	// Üres csatorna lista figyelmeztetés
	if len(p.channels) == 0 && len(p.discordChannels) == 0 {
		//	log.Printf("⚠️ FIGYELEM: LatestMusic plugin csatorna lista üres!")
	}

	// Hash betöltése egyszer, induláskor (race condition elkerülése)
	p.loadLastHash()

	p.ticker = time.NewTicker(p.interval)

	go func() {
		select {
		case <-time.After(30 * time.Second):
			p.checkAndSendMusic()
		case <-p.stopChan:
			return
		}
	}()
	go func() {
		for {
			select {
			case <-p.ticker.C:
				p.checkAndSendMusic()
			case <-p.stopChan:
				p.ticker.Stop()
				return
			}
		}
	}()
}

// Stop idempotens: többszöri hívás nem panic-ol.
func (p *LatestMusicPlugin) Stop() {
	p.stopOnce.Do(func() {
		if p.stopChan != nil {
			close(p.stopChan)
		}
	})
	if p.ticker != nil {
		p.ticker.Stop()
	}
}

// A régi WordPress API (ynm.hu/wp-json/legszebbnotak/v1/latest) már nem
// létezik (404), ezért a bot közvetlenül az mp3 mappát figyeli.
// Seen lista fájlban: amit már bejelentett, azt nem írja ki újból.
// Var (nem const), hogy tesztben átirányítható legyen.
var (
	musicRoot     = "/media/F5/zsolt/mp3"
	musicSeenFile = "data/latest_music_seen.json"
)

func (p *LatestMusicPlugin) loadMusicSeen() (map[string]bool, bool) {
	data, err := os.ReadFile(musicSeenFile)
	if err != nil {
		return map[string]bool{}, false
	}
	var list []string
	if json.Unmarshal(data, &list) != nil {
		return map[string]bool{}, false
	}
	seen := make(map[string]bool, len(list))
	for _, f := range list {
		seen[f] = true
	}
	return seen, true
}

// saveMusicSeen atomi (tmp+rename): félbeszakadt írás nem hagy
// sérült seen listát, ami újrabejelentést okozna.
func (p *LatestMusicPlugin) saveMusicSeen(seen map[string]bool) error {
	list := make([]string, 0, len(seen))
	for f := range seen {
		list = append(list, f)
	}
	sort.Strings(list)
	data, err := json.Marshal(list)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(musicSeenFile), 0755); err != nil {
		return err
	}
	tmp := musicSeenFile + ".tmp"
	if err := os.WriteFile(tmp, data, 0644); err != nil {
		return err
	}
	if err := os.Rename(tmp, musicSeenFile); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func (p *LatestMusicPlugin) checkAndSendMusic() {
	// Single-flight: indulási és ticker ellenőrzés ne fusson
	// egyszerre (dupla bejelentés ellen).
	if !p.checkMu.TryLock() {
		log.Printf("🎵 LatestMusic: ellenőrzés már fut, kihagyva")
		return
	}
	defer p.checkMu.Unlock()
	seen, existed := p.loadMusicSeen()
	var newFiles []string
	_ = filepath.Walk(musicRoot, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return nil
		}
		if !strings.HasSuffix(strings.ToLower(info.Name()), ".mp3") {
			return nil
		}
		rel, _ := filepath.Rel(musicRoot, path)
		if !seen[rel] {
			seen[rel] = true
			if existed {
				newFiles = append(newFiles, rel)
			}
		}
		return nil
	})
	if err := p.saveMusicSeen(seen); err != nil {
		// Mentés nélkül nem jelentünk be: a következő ellenőrzés
		// újra próbálja, így nem lesz dupla bejelentés.
		log.Printf("❌ LatestMusic: seen lista mentési hiba, bejelentés kihagyva: %v", err)
		return
	}
	if !existed {
		log.Printf("🎵 LatestMusic: alapállapot rögzítve (%d dal), régi dalokról nincs bejelentés", len(seen))
		return
	}
	// Napi limit: naponta max dailyLimit bejelentés (alap 1), több feltöltés esetén is
	loc, _ := time.LoadLocation("Europe/Bucharest")
	today := time.Now().In(loc).Format("2006-01-02")
	countFile := "data/latest_music_daily.txt"
	count := 0
	if b, err := os.ReadFile(countFile); err == nil {
		parts := strings.Split(strings.TrimSpace(string(b)), " ")
		if len(parts) == 2 && parts[0] == today {
			fmt.Sscanf(parts[1], "%d", &count)
		}
	}
	if count >= p.dailyLimit {
		log.Printf("🎵 LatestMusic: napi limit (%d) elérve, %d új dal ma nem kerül bejelentésre", p.dailyLimit, len(newFiles))
		return
	}
	if len(newFiles) > p.dailyLimit-count {
		newFiles = newFiles[:p.dailyLimit-count]
	}
	_ = os.WriteFile(countFile, []byte(fmt.Sprintf("%s %d", today, count+len(newFiles))), 0644)
	for _, rel := range newFiles {
		info, err := os.Stat(filepath.Join(musicRoot, rel))
		added := ""
		if err == nil {
			added = info.ModTime().Format("2006-01-02 15:04")
		}
		category := filepath.Dir(rel)
		name := strings.TrimSuffix(filepath.Base(rel), filepath.Ext(rel))
		msg := fmt.Sprintf("🎵 Új zene érkezett! 💿 %s | 📁 Kategória: %s | 📅 Hozzáadva: %s | 🎧 Hallgasd meg: https://legszebbnotak.hu #LegszebbNoták #ÚjZene", name, category, added)
		log.Printf("🎵 Új zene bejelentve: %s", rel)
		for _, ch := range p.channels {
			p.bot.SendMessage(ch, msg)
		}
		if p.discord != nil {
			for _, ch := range p.discordChannels {
				if err := p.discord.SendMessage(ch, msg); err != nil {
					log.Printf("❌ LatestMusic Discord hiba (%s): %v", ch, err)
				}
			}
		}
		if p.telegram != nil && p.telegram.IsEnabled() {
			go p.telegram.PostMusic(name, category, added)
		}
		if p.facebookEnabled {
			go p.postToFacebook(&MusicAPIResponse{Name: name, Category: category, AddedDate: added})
		}
		time.Sleep(1 * time.Second)
	}
}

// ÚJ FÜGGVÉNY: Facebook posztolás Node.js script-tel
func (p *LatestMusicPlugin) postToFacebook(musicData *MusicAPIResponse) {
	log.Printf("📘 Facebook posztolás indítása...")

	// Ellenőrizzük, hogy létezik-e a script
	if _, err := os.Stat(p.facebookScriptPath); os.IsNotExist(err) {
		log.Printf("❌ Facebook script nem található: %s", p.facebookScriptPath)
		return
	}

	// Node.js futtatása
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "node", p.facebookScriptPath)

	// Munkamappa beállítása
	cmd.Dir = filepath.Dir(p.facebookScriptPath)

	// Környezeti változók (ha szükséges)
	cmd.Env = os.Environ()

	// Kimenet csatolása (hogy lásd a Node script logját)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	// Futtatás (timeout-tal)
	done := make(chan error, 1)

	if err := cmd.Start(); err != nil {
		log.Printf("❌ Facebook script indítási hiba: %v", err)
		return
	}

	go func() {
		done <- cmd.Wait()
	}()

	// 5 perces timeout (Facebook belépés + posztolás)
	select {
	case err := <-done:
		if err != nil {
			log.Printf("❌ Facebook script futtatási hiba: %v", err)
		} else {
			log.Printf("✅ Facebook posztolás sikeres!")
		}
	case <-time.After(5 * time.Minute):
		log.Printf("⚠️ Facebook script timeout (5 perc)")
		if err := cmd.Process.Kill(); err != nil {
			log.Printf("❌ Process kill hiba: %v", err)
		}
	}
}

// parseLatestMusicInfo segédfüggvény a musicInfo string feldolgozásához
func parseLatestMusicInfo(musicInfo string) (name, category, addedDate string) {
	// Egyszerű string feldolgozás a formázott üzenetből
	parts := strings.Split(musicInfo, " | ")

	for _, part := range parts {
		if strings.Contains(part, "Legújabb zene:") {
			name = strings.TrimSpace(strings.Split(part, ":")[1])
		} else if strings.Contains(part, "Kategória:") {
			category = strings.TrimSpace(strings.Split(part, ":")[1])
		} else if strings.Contains(part, "Hozzáadva:") {
			addedDate = strings.TrimSpace(strings.Split(part, ":")[1])
		}
	}

	return
}

func (p *LatestMusicPlugin) fetchLatestMusic() (string, *MusicAPIResponse, error) {
	client := &http.Client{
		Timeout: 10 * time.Second,
	}

	resp, err := client.Get(p.apiURL)
	if err != nil {
		return "", nil, fmt.Errorf("API nem elérhető: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", nil, fmt.Errorf("válasz beolvasása sikertelen: %v", err)
	}

	var musicData MusicAPIResponse
	if err := json.Unmarshal(body, &musicData); err != nil {
		return "", nil, fmt.Errorf("JSON parse hiba: %v", err)
	}

	// Hash készítése
	currentHash := fmt.Sprintf("%s|%s", musicData.Name, musicData.AddedDate)

	p.mutex.Lock()

	// Ha ugyanaz a zene, ne küldjük újra
	if p.lastHash == currentHash {
		p.mutex.Unlock()
		return "", nil, nil
	}

	// Új zene - mentjük a hash-t
	p.lastHash = currentHash
	p.mutex.Unlock()

	// Hash mentése fájlba
	p.saveLastHash()

	// Formázott üzenet
	formatted := fmt.Sprintf("🎵 Legújabb zene: %s | Kategória: %s | Méret: %s | Hozzáadva: %s | További zenék: https://legszebbnotak.hu",
		musicData.Name,
		musicData.Category,
		musicData.SizeFormatted,
		musicData.AddedDate)

	return formatted, &musicData, nil
}

func (p *LatestMusicPlugin) loadLastHash() {
	data, err := os.ReadFile("data/latest_music.hash")
	if err != nil {
		// Ha a fájl nem létezik, ez normális (első futás)
		if !os.IsNotExist(err) {
			log.Printf("⚠️ LatestMusic: Hash betöltési hiba: %v", err)
		}
		return
	}

	p.mutex.Lock()
	p.lastHash = string(data)
	p.mutex.Unlock()
}

// saveLastHash elmenti az utolsó hash-t fájlba
func (p *LatestMusicPlugin) saveLastHash() {
	// Biztosítjuk, hogy a data mappa létezik
	if err := os.MkdirAll("data", 0755); err != nil {
		return
	}

	p.mutex.RLock()
	hashToSave := p.lastHash
	p.mutex.RUnlock()

	err := os.WriteFile("data/latest_music.hash", []byte(hashToSave), 0644)
	if err != nil {
		// Csendes hiba
	}
}

func (p *LatestMusicPlugin) Name() string {
	return "Latest Music"
}
