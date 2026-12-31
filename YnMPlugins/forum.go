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
	"database/sql"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	_ "github.com/mattn/go-sqlite3"
	"github.com/mmcdole/gofeed"
	"gopkg.in/yaml.v3"

	"git.ynm.hu/markus/YnM-Go/YnMIrC"
)

// MessageSender interface IRC és Discord közös kezelésére
type MessageSender interface {
	SendMessage(target, message string) error
}

type ForumPluginConfig struct {
	DbPath          string   `yaml:"DB_PATH"`          // pl: ./data/forum.db
	RssUrl          string   `yaml:"RSS_URL"`          // pl: https://forum.ynm.hu/latest.rss
	IrcChannels     []string `yaml:"IRC_CHANNELS"`     // pl: ["#Magyar", "#YnM"]
	ChannelsAlias   []string `yaml:"CHANNELS"`         // régi kulcsnév a forum.yaml-ban
	DiscordChannels []string `yaml:"DISCORD_CHANNELS"` // Discord channel ID-k
	IntervalS       int      `yaml:"INTERVAL_S"`       // ellenőrzési idő másodpercben
}

type ForumPlugin struct {
	ircBot         *YnMIrC.Client
	discordAdapter MessageSender
	config         *ForumPluginConfig
	db             *sql.DB
	stopChan       chan struct{}
	stopOnce       sync.Once
}

func LoadForumPluginConfig() (*ForumPluginConfig, error) {
	cfgPath := "./YnMConfig/forum.yaml"
	f, err := os.Open(cfgPath)
	if err != nil {
		return nil, fmt.Errorf("nem sikerült megnyitni a config fájlt (%s): %w", cfgPath, err)
	}
	defer f.Close()

	cfg := &ForumPluginConfig{}
	decoder := yaml.NewDecoder(f)
	if err := decoder.Decode(cfg); err != nil {
		return nil, fmt.Errorf("YAML feldolgozási hiba: %w", err)
	}

	// Alapértelmezések
	if cfg.DbPath == "" {
		cfg.DbPath = "./data/forum.db"
	}
	if cfg.RssUrl == "" {
		cfg.RssUrl = "https://forum.ynm.hu/latest.rss"
	}
	if len(cfg.IrcChannels) == 0 {
		cfg.IrcChannels = cfg.ChannelsAlias
	}
	if len(cfg.IrcChannels) == 0 {
		cfg.IrcChannels = []string{"#Magyar", "#YnM"}
	}
	// Csatornanevek normalizálása: hiányzó # jel pótlása
	for i, ch := range cfg.IrcChannels {
		ch = strings.TrimSpace(ch)
		if ch != "" && !strings.HasPrefix(ch, "#") && !strings.HasPrefix(ch, "&") {
			ch = "#" + ch
		}
		cfg.IrcChannels[i] = ch
	}
	if cfg.IntervalS <= 0 {
		cfg.IntervalS = 300
	}

	return cfg, nil
}

func NewForumPlugin(ircBot *YnMIrC.Client, discordAdapter MessageSender) (*ForumPlugin, error) {
	cfg, err := LoadForumPluginConfig()
	if err != nil {
		return nil, err
	}

	dir := filepath.Dir(cfg.DbPath)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return nil, fmt.Errorf("nem sikerült létrehozni az adatbázis mappáját: %w", err)
	}

	db, err := sql.Open("sqlite3", cfg.DbPath+"?_journal_mode=WAL&_busy_timeout=5000&_synchronous=NORMAL")
	if err != nil {
		return nil, fmt.Errorf("nem sikerült megnyitni az adatbázist: %w", err)
	}

	createTableSQL := `
	CREATE TABLE IF NOT EXISTS seen_posts (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		link TEXT UNIQUE NOT NULL,
		posted_at DATETIME DEFAULT CURRENT_TIMESTAMP
	);
	`
	if _, err := db.Exec(createTableSQL); err != nil {
		return nil, fmt.Errorf("hiba a tábla létrehozásakor: %w", err)
	}

	return &ForumPlugin{
		ircBot:         ircBot,
		discordAdapter: discordAdapter,
		config:         cfg,
		db:             db,
		stopChan:       make(chan struct{}),
	}, nil
}

func (p *ForumPlugin) StartPolling() {
	//log.Printf("[Forum Plugin] Indítás: %d másodperces frissítéssel", p.config.IntervalS)
	//log.Printf("[Forum Plugin] IRC csatornák: %v", p.config.IrcChannels)
	//log.Printf("[Forum Plugin] Discord csatornák: %v", p.config.DiscordChannels)

	go func() {
		// Első ellenőrzés csak akkor, amikor a bot csatlakozva van és
		// bent van a célcsatornákban, különben a hír elveszne újraindításkor.
		// Ha ez nem jön össze időben, a CheckRSS seen-logikája miatt a
		// következő poll újrapróbálja, semmi nem vész el.
		for i := 0; i < 60 && !p.ircReady(); i++ {
			select {
			case <-p.stopChan:
				return
			case <-time.After(time.Second):
			}
		}
		select {
		case <-p.stopChan:
			return
		default:
		}
		p.CheckRSS()
		interval := p.config.IntervalS
		if interval <= 0 {
			interval = 300
		}
		ticker := time.NewTicker(time.Duration(interval) * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				p.CheckRSS()
			case <-p.stopChan:
				return
			}
		}
	}()
}

func (p *ForumPlugin) Name() string {
	return "Forum RSS"
}

func (p *ForumPlugin) HandleMessage(msg YnMIrC.Message) string {
	return ""
}

// ircReady igaz, ha a bot csatlakozva van és bent van minden célcsatornában.
func (p *ForumPlugin) ircReady() bool {
	if p.ircBot == nil {
		return len(p.config.IrcChannels) == 0
	}
	if !p.ircBot.IsConnected() {
		return false
	}
	joined := p.ircBot.GetJoinedChannels()
	for _, ch := range p.config.IrcChannels {
		if _, ok := joined[strings.ToLower(ch)]; !ok {
			return false
		}
	}
	return true
}

// sendIRC ellenőrizve küld: csak csatlakozott állapotban, bent lévő
// csatornába, és a socket írás hibáját is visszaadja.
func (p *ForumPlugin) sendIRC(channel, msg string) error {
	if p.ircBot == nil {
		return fmt.Errorf("nincs IRC bot")
	}
	if !p.ircBot.IsConnected() {
		return fmt.Errorf("bot nincs csatlakozva")
	}
	if _, ok := p.ircBot.GetJoinedChannels()[strings.ToLower(channel)]; !ok {
		return fmt.Errorf("bot nincs bent a %s csatornában", channel)
	}
	return p.ircBot.SendRaw(fmt.Sprintf("PRIVMSG %s :%s", channel, msg))
}

// CheckRSS lekéri az RSS feedet, és az új bejegyzéseket IRC-re ÉS Discord-ra küldi
func (p *ForumPlugin) CheckRSS() {
	fp := gofeed.NewParser()

	feed, err := fp.ParseURL(p.config.RssUrl)
	if err != nil {
		log.Printf("[Forum Plugin] Nem sikerült lekérni az RSS feedet: %v", err)
		return
	}

	rows, err := p.db.Query("SELECT link FROM seen_posts")
	if err != nil {
		log.Printf("[Forum Plugin] DB lekérdezési hiba: %v", err)
		return
	}
	seenLinks := make(map[string]struct{})
	for rows.Next() {
		var link string
		if err := rows.Scan(&link); err == nil {
			seenLinks[link] = struct{}{}
		}
	}
	rows.Close()

	newPosts := 0
	for _, item := range feed.Items {
		if _, exists := seenLinks[item.Link]; exists {
			continue
		}

		published := ""
		if item.PublishedParsed != nil {
			published = item.PublishedParsed.Format("2006-01-02 15:04")
		}

		// IRC üzenet (sima szöveg)
		ircMsg := fmt.Sprintf("📰: %s - Link: %s - Közzétéve: %s",
			item.Title, item.Link, published)

		// Discord üzenet (formázott)
		discordMsg := fmt.Sprintf("📰 **Új fórum bejegyzés**\n**%s**\n🔗 %s\n📅 %s",
			item.Title, item.Link, published)

		// Küldés IRC csatornákra, ellenőrzötten. Seen csak akkor lesz,
		// ha minden célra ténylegesen kiment az üzenet, különben a
		// bejegyzés unseen marad és a következő poll újrapróbálja.
		sentOK := true
		if p.ircBot != nil {
			for _, ch := range p.config.IrcChannels {
				if err := p.sendIRC(ch, ircMsg); err != nil {
					log.Printf("[Forum→IRC] Hiba (%s): %v, bejegyzés unseen marad: %s", ch, err, item.Title)
					sentOK = false
				} else {
					log.Printf("[Forum→IRC] %s: %s", ch, item.Title)
				}
			}
		} else if len(p.config.IrcChannels) > 0 {
			sentOK = false
		}

		// Küldés Discord csatornákra
		if p.discordAdapter != nil {
			for _, channelID := range p.config.DiscordChannels {
				if err := p.discordAdapter.SendMessage(channelID, discordMsg); err != nil {
					log.Printf("[Forum→Discord] Hiba (%s): %v, bejegyzés unseen marad: %s", channelID, err, item.Title)
					sentOK = false
				} else {
					log.Printf("[Forum→Discord] %s: %s", channelID, item.Title)
				}
			}
		}

		if !sentOK {
			continue
		}

		if _, err := p.db.Exec("INSERT OR IGNORE INTO seen_posts (link) VALUES (?)", item.Link); err != nil {
			log.Printf("[Forum Plugin] DB írási hiba: %v", err)
			continue
		}

		newPosts++
	}

	if newPosts > 0 {
		log.Printf("[Forum Plugin] %d új bejegyzés feldolgozva és továbbítva", newPosts)
	}
}

func (p *ForumPlugin) Stop() {
	p.stopOnce.Do(func() {
		if p.stopChan != nil {
			close(p.stopChan)
		}
		if p.db != nil {
			p.db.Close()
		}
		log.Println("[Forum Plugin] Leállítva")
	})
}

// OnTick - implements the Plugin interface
func (p *ForumPlugin) OnTick() []YnMIrC.Message {
	return nil
}

// HandleMessageRaw - implements the Plugin interface
func (p *ForumPlugin) HandleMessageRaw(msg YnMIrC.Message) string {
	return ""
}
