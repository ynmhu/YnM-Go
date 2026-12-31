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
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"git.ynm.hu/markus/YnM-Go/YnMAdmin"
	"git.ynm.hu/markus/YnM-Go/YnMIrC"
	"git.ynm.hu/markus/YnM-Go/YnMModule"
	"git.ynm.hu/markus/YnM-Go/YnMModuls/discord"
)

type MediaAjanlatPlugin struct {
	bot             *YnMIrC.Client
	discord         *discord.DiscordAdapter
	adminPlugin     *owner.YnmAdminPlugin
	jellyfin        *JellyfinClient
	channels        []string
	discordChannels []string
	dailyTime       string
	mutex           sync.Mutex
	dailySchedule   *time.Timer
}

// Új konstruktor Discord támogatással
func NewMediaAjanlatPluginWithDiscord(bot *YnMIrC.Client, adminPlugin *owner.YnmAdminPlugin, jellyfin *JellyfinClient, channels []string, dailyTime string, discordAdapter *discord.DiscordAdapter) *MediaAjanlatPlugin {
	var ircChannels []string
	var discordChannels []string

	//log.Printf("🔍 Media Ajánlat csatornák feldolgozása...")

	// Csatornák szétválogatása
	for _, channel := range channels {
		if isDiscordChannelMedia(channel) {
			discordChannels = append(discordChannels, channel)
			//log.Printf("  🎮 Media Discord csatorna: %s", channel)
		} else {
			ircChannels = append(ircChannels, channel)
			//log.Printf("  📡 Media IRC csatorna: %s", channel)
		}
	}

	//log.Printf("📊 Media Ajánlat összesítő: %d IRC, %d Discord csatorna", len(ircChannels), len(discordChannels))

	p := &MediaAjanlatPlugin{
		bot:             bot,
		discord:         discordAdapter,
		adminPlugin:     adminPlugin, // ← HOZZÁADNI
		jellyfin:        jellyfin,
		channels:        ircChannels,
		discordChannels: discordChannels,
		dailyTime:       dailyTime,
	}

	go p.scheduleDailyRecommendation()
	return p
}

// Eredeti konstruktor (backward compatibility)
func NewMediaAjanlatPlugin(bot *YnMIrC.Client, jellyfin *JellyfinClient, channels []string, dailyTime string) *MediaAjanlatPlugin {
	p := &MediaAjanlatPlugin{
		bot:       bot,
		jellyfin:  jellyfin,
		channels:  channels,
		dailyTime: dailyTime,
	}

	go p.scheduleDailyRecommendation()
	return p
}

// isDiscordChannelMedia ellenőrzi, hogy Discord csatorna ID-e (csak számok)
func isDiscordChannelMedia(channel string) bool {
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

func (p *MediaAjanlatPlugin) Name() string {
	return "MediaAjanlatPlugin"
}

func (p *MediaAjanlatPlugin) Commands() []string {
	return []string{"!film"}
}

func (p *MediaAjanlatPlugin) Help() string {
	return "!film - Véletlenszerű film ajánlása YnM Media kínálatából"
}

func (p *MediaAjanlatPlugin) HandleMessage(msg YnMIrC.Message) string {
	if strings.TrimSpace(msg.Text) == "!film" {
		// Session támogatással
		var nick, hostmask string
		if YnMModule.IsServerMessage(msg.Sender) {
			return ""
		}

		if msg.Sender != "" {
			// IRC user - session támogatással
			fullHostmask := msg.Sender
			effectiveUser, effectiveHost := p.adminPlugin.GetEffectiveUser(fullHostmask)
			nick = effectiveUser
			hostmask = effectiveHost
		} else if msg.Nick != "" {
			// Discord user - session támogatással
			userInfo, err := p.adminPlugin.Db.GetUserByDiscordID(msg.Nick)
			if err != nil {
				return "❌ You need to link your Discord account first. Use !register"
			}
			nick = userInfo.Nick
			hostmask = userInfo.Hostmask

			// Discord esetén is session ellenőrzés
			effectiveUser, effectiveHost := p.adminPlugin.GetEffectiveUser(userInfo.Hostmask)
			if effectiveUser != userInfo.Nick {
				nick = effectiveUser
				hostmask = effectiveHost
			}
		} else {
			return ""
		}

		// VIP jogosultság ellenőrzése (minLevel 3 = VIP)
		if !YnMModule.HasMinAdminLevelWithDB(p.adminPlugin.Db, nick, hostmask, msg.Channel, 1) {
			return "" //return "❌ Csak VIP vagy magasabb szintű felhasználók használhatják a !film parancsot."
		}

		// Megállapítjuk, hogy ez Discord vagy IRC üzenet
		isDiscord := p.isDiscordMessage(msg.Channel)
		return p.sendRecommendation(msg.Channel, isDiscord)
	}
	return ""
}

// isDiscordMessage megállapítja, hogy a csatorna Discord-e
func (p *MediaAjanlatPlugin) isDiscordMessage(channel string) bool {
	// Ha nincs Discord adapter, akkor biztosan nem Discord
	if p.discord == nil {
		return false
	}

	// Ha a csatorna számjegyekből áll (Discord ID), akkor Discord
	if isDiscordChannelMedia(channel) {
		return true
	}

	// Ellenőrizzük, hogy a csatorna szerepel-e a Discord csatornák listájában
	for _, discordChannel := range p.discordChannels {
		if channel == discordChannel {
			return true
		}
	}

	return false
}

func (p *MediaAjanlatPlugin) scheduleDailyRecommendation() {
	for {
		now := time.Now()
		targetTime, err := time.ParseInLocation("15:04", p.dailyTime, now.Location())
		if err != nil {
			log.Printf("❌ [MediaAjanlatPlugin] Hibás időformátum a konfigurációban: %v", err)

			return
		}

		nextRun := time.Date(now.Year(), now.Month(), now.Day(), targetTime.Hour(), targetTime.Minute(), 0, 0, now.Location())
		if nextRun.Before(now) {
			nextRun = nextRun.Add(24 * time.Hour)
		}

		duration := nextRun.Sub(now)
		//log.Printf("⏰ [MediaAjanlatPlugin] Következő napi ajánlás időzítve: %v", nextRun.Format("2006-01-02 15:04:05"))

		time.Sleep(duration)

		// IRC csatornákra küldés
		for _, ch := range p.channels {
			p.sendRecommendation(ch, false)
			time.Sleep(2 * time.Second)
		}

		// Discord csatornákra küldés
		if p.discord != nil {
			for _, ch := range p.discordChannels {
				p.sendRecommendation(ch, true)
				time.Sleep(2 * time.Second)
			}
		}
	}
}

func (p *MediaAjanlatPlugin) sendRecommendation(channel string, isDiscord bool) string {
	p.mutex.Lock()
	defer p.mutex.Unlock()

	// Véletlen film a Jellyfin API-ról.
	// Régi SQL: SELECT Name, CleanName, OriginalTitle, RunTimeTicks, Overview, Path
	// FROM BaseItems WHERE Type = Movie AND Path NOT LIKE '%/x/%' ...,
	// majd rand.Intn választás az összes film közül.
	// Az API SortBy=Random rendezése egy véletlen filmet ad; a /x/ útvonal
	// szűrést itt végezzük, szükség esetén újrapróbálva.
	var movie *Movie
	for attempt := 0; attempt < 10; attempt++ {
		item, err := p.jellyfin.RandomItem("Movie")
		if err != nil {
			log.Printf("❌ [MediaAjanlatPlugin] Jellyfin API hiba: %v", err)
			return "Lekérdezési hiba!"
		}
		if item == nil {
			break
		}
		lowerPath := strings.ToLower(item.Path)
		if strings.Contains(lowerPath, "/x/") || strings.Contains(lowerPath, "/xxx/") {
			continue
		}
		// CleanName az API-ban nincs, a SortName a legközelebbi megfelelő.
		movie = &Movie{
			Name:          item.Name,
			CleanName:     item.SortName,
			OriginalTitle: item.OriginalTitle,
			RunTimeTicks:  item.RunTimeTicks,
			Overview:      item.Overview,
			Path:          item.Path,
		}
		break
	}

	if movie == nil {
		msg := "Nincs elérhető film az adatbázisban!"
		if isDiscord {
			if p.discord != nil {
				p.discord.SendMessage(channel, msg)
			}
		} else {
			p.bot.SendMessage(channel, msg)
		}
		return ""
	}

	runtimeStr := convertTicksToTime(movie.RunTimeTicks)
	overview := truncateToSentence(movie.Overview, 500)

	// Üzenetek küldése
	messages := []string{
		fmt.Sprintf("🎬 Napi film ajánlat: %s", movieTitle(movie)),
		fmt.Sprintf("*Lejátszási idő*: %s", runtimeStr),
		fmt.Sprintf("*Áttekintés*: %s", overview),
	}

	if isDiscord {
		if p.discord != nil {
			for _, msg := range messages {
				err := p.discord.SendMessage(channel, msg)
				if err != nil {
					log.Printf("❌ [MediaAjanlatPlugin] Discord küldési hiba (%s): %v", channel, err)
				}
				time.Sleep(1 * time.Second)
			}
			//log.Printf("✅ [MediaAjanlatPlugin] Film ajánlat elküldve Discord %s csatornára: %s", channel, movie.OriginalTitle)
		}
	} else {
		for _, msg := range messages {
			p.bot.SendMessage(channel, msg)
			time.Sleep(1 * time.Second)
		}
		//log.Printf("✅ [MediaAjanlatPlugin] Film ajánlat elküldve IRC %s csatornára: %s", channel, movie.OriginalTitle)
	}

	return ""
}

// Helper function to truncate text to maxLength ending at last complete sentence
func truncateToSentence(text string, maxLength int) string {
	if len(text) <= maxLength {
		return text
	}

	truncated := text[:maxLength]

	lastDot := strings.LastIndex(truncated, ".")
	lastQuestion := strings.LastIndex(truncated, "?")
	lastExclamation := strings.LastIndex(truncated, "!")

	end := maxLength
	if lastDot > 0 && lastDot > lastQuestion && lastDot > lastExclamation {
		end = lastDot + 1
	} else if lastQuestion > 0 && lastQuestion > lastExclamation {
		end = lastQuestion + 1
	} else if lastExclamation > 0 {
		end = lastExclamation + 1
	}

	if end <= 0 {
		return truncated
	}

	return strings.TrimSpace(truncated[:end])
}

// ─── Segédstruktúra ─────────────────────────────────────────────────
type Movie struct {
	Name          string
	CleanName     string
	OriginalTitle string
	RunTimeTicks  int64
	Overview      string
	Path          string
}

// movieTitle az eredeti címet adja, ha van, különben a nevet
// (az API-ban az OriginalTitle gyakran üres).
func movieTitle(m *Movie) string {
	if m.OriginalTitle != "" {
		return m.OriginalTitle
	}
	return m.Name
}

// ─── Tick konvertálás ───────────────────────────────────────────────
func convertTicksToTime(ticks int64) string {
	seconds := ticks / 10_000_000
	h := seconds / 3600
	m := (seconds % 3600) / 60
	s := seconds % 60
	return fmt.Sprintf("%02d:%02d:%02d", h, m, s)
}

func (p *MediaAjanlatPlugin) OnTick() []YnMIrC.Message {
	return nil
}
