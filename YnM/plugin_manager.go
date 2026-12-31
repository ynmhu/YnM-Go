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

// ==================================================
// Projekt: YnM-Go IRC-bot
//
// Szerző: Markus Lajos (markus@ynm.hu)
// Web: https://bot.ynm.hu
//
// Ez a fájl a YnM-Go rendszer részét képezi.
// A fájl szabadon felhasználható a projekt szabályai szerint.
//
// License: MIT License (vagy választott nyílt forrású license)
// ==================================================

package YnM

import (
	"fmt"
	"git.ynm.hu/markus/YnM-Go/YnMAdmin"
	"git.ynm.hu/markus/YnM-Go/YnMCmd"
	"git.ynm.hu/markus/YnM-Go/YnMConfig"
	"git.ynm.hu/markus/YnM-Go/YnMDb"
	"git.ynm.hu/markus/YnM-Go/YnMDebug"
	"git.ynm.hu/markus/YnM-Go/YnMIrC"
	"git.ynm.hu/markus/YnM-Go/YnMModule"
	"git.ynm.hu/markus/YnM-Go/YnMModuls/botmanager"
	"git.ynm.hu/markus/YnM-Go/YnMModuls/discord"
	"git.ynm.hu/markus/YnM-Go/YnMModuls/media"
	"git.ynm.hu/markus/YnM-Go/YnMModuls/telegram"
	"git.ynm.hu/markus/YnM-Go/YnMModuls/whatsapp"
	"git.ynm.hu/markus/YnM-Go/YnMModuls/ynmapi"
	ynm "git.ynm.hu/markus/YnM-Go/YnMPlugins"
	"git.ynm.hu/markus/YnM-Go/internal/command"
	"gopkg.in/yaml.v3"
	"log"
	"os"
	"strings"
	"sync"
	"time"
)

// Plugin interfészek
type Plugin interface {
	HandleMessage(msg YnMIrC.Message) string
	OnTick() []YnMIrC.Message
}

type StartStopper interface {
	Start()
	Stop()
}

type Loader interface {
	Load() error
	Unload() error
}

type ScheduledPlugin interface {
	Start()
	Stop()
	Name() string
}

type ScheduledMessage = YnMIrC.Message

// Manager struktúra - alapvető plugin kezeléshez. Hot reload miatt
// mutex + snapshot: kapcsoláskor a lista futás közben változik.
type pluginEntry struct {
	key    string
	plugin Plugin
}

type Manager struct {
	mu            sync.RWMutex
	entries       []pluginEntry
	startStoppers []StartStopper
}

func (m *Manager) Register(plugin Plugin) {
	m.mu.Lock()
	m.entries = append(m.entries, pluginEntry{plugin: plugin})
	m.mu.Unlock()

	// Auto-load if plugin supports loading
	if loader, ok := plugin.(Loader); ok {
		err := loader.Load()
		if err != nil {
			log.Printf("❌ Plugin load failed: %v", err)
		} else {
			log.Printf("✅ Plugins loading ...")
		}
	}

	if ss, ok := plugin.(StartStopper); ok {
		m.mu.Lock()
		m.startStoppers = append(m.startStoppers, ss)
		m.mu.Unlock()
	}
}

// RegisterKeyed: hot-reload plugin regisztrációja. Nincs auto
// Load/StartStopper: az életciklust a hot registry kezeli.
func (m *Manager) RegisterKeyed(key string, plugin Plugin) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.entries = append(m.entries, pluginEntry{key: key, plugin: plugin})
}

func (m *Manager) Unregister(plugin Plugin) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, e := range m.entries {
		if e.plugin == plugin {
			m.entries = append(m.entries[:i], m.entries[i+1:]...)
			return
		}
	}
}

func NewManager() *Manager {
	return &Manager{
		entries: make([]pluginEntry, 0),
	}
}

func (m *Manager) snapshotEntries() []pluginEntry {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]pluginEntry, len(m.entries))
	copy(out, m.entries)
	return out
}

func (m *Manager) HandleMessage(msg YnMIrC.Message) string {
	for _, e := range m.snapshotEntries() {
		if response := e.plugin.HandleMessage(msg); response != "" {
			return response
		}
	}
	return ""
}

func (m *Manager) GetPlugins() []Plugin {
	entries := m.snapshotEntries()
	out := make([]Plugin, 0, len(entries))
	for _, e := range entries {
		out = append(out, e.plugin)
	}
	return out
}

// PluginManager - magasabb szintű plugin kezelés az app-ban
type PluginManager struct {
	client           *YnMIrC.Client
	plugins          []Plugin
	manager          *Manager
	scheduledPlugins []ScheduledPlugin
	adminDB          *YnMDb.AdminDB // Add reference to AdminDB
	adminPlugin      *owner.YnmAdminPlugin
	shutdownOnce     sync.Once
	// dispatchMu serializes command dispatch so the reply-route capture
	// in HandleMessage can attribute direct plugin sends to the command
	// that caused them (main vs slave network, reply mode).
	dispatchMu sync.Mutex
	// quotePlugin a napi idézet plugin; a BotManager bekötésekor
	// slave küldőt kap (slaves.yaml daily_quote_channels).
	quotePlugin *ynm.QuotePlugin
	cfg         *YnMConfig.Config
	// hot reload registry (plugin_hotreload.go)
	hotMu            sync.Mutex
	hot              map[string]*hotPlugin
	hotAliases       map[string]string
	botManagerPlugin *botmanager.BotManagerPlugin
	whatsAppPlugin   *whatsapp.Plugin
}

func NewPluginManager(adminDB *YnMDb.AdminDB) *PluginManager {
	return &PluginManager{
		manager:          NewManager(),
		scheduledPlugins: make([]ScheduledPlugin, 0),
		adminDB:          adminDB,
	}
}

func isDiscordChannelLatestMusic(channel string) bool {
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

// UpdatePluginStatesInDB updates the plugin states in database based on configuration
func (pm *PluginManager) UpdatePluginStatesInDB(cfg *YnMConfig.Config, channels []string) error {
	// Define all available plugins with their config mapping
	pluginStates := map[string]bool{
		"ping":              cfg.Plugins.EnablePing,
		"nameday":           cfg.Plugins.EnableNameDay,
		"onthisday":         cfg.Plugins.EnableOnthisDay,
		"ora":               cfg.Plugins.EnableOra,
		"huntorrent":        cfg.Plugins.EnableHuntorrent,
		"horoscope":         cfg.Plugins.EnableHoroscope,
		"quote":             cfg.Plugins.EnableQuote,
		"weather":           cfg.Plugins.EnableWeather,
		"seen":              cfg.Plugins.EnableSeen,
		"sms":               cfg.Plugins.EnableSms,
		"alexa":             cfg.Plugins.EnableAlexa,
		"status":            cfg.Plugins.EnableStatus,
		"vicc":              cfg.Plugins.EnableVicc,
		"xp":                cfg.Plugins.EnableXP,
		"mp3":               cfg.Plugins.EnableMp3Scanner,
		"monitor":           cfg.Plugins.EnableMonitor,
		"link":              cfg.Plugins.EnableLink,
		"forum":             cfg.Plugins.EnableForum,
		"hirek":             cfg.Plugins.EnableHirek,
		"bruteforce":        cfg.Plugins.EnableBruteforceAttack,
		"resourcemonitor":   cfg.Plugins.EnableResourceMonitor,
		"diskmonitor":       cfg.Plugins.EnableDiskMonitor,
		"kapu":              cfg.Plugins.EnableKapu,
		"mailwatch":         cfg.Plugins.EnableMailwatch,
		"webhook":           cfg.Plugins.EnableWebhook,
		"external":          cfg.Plugins.EnableExternalTrigger,
		"movie":             cfg.Plugins.EnableMovie,
		"movie_request":     cfg.Plugins.EnableMovieRequest,
		"movie_completion":  cfg.Plugins.EnableMovieCompletion,
		"movie_deletion":    cfg.Plugins.EnableMovieDeletion,
		"media_upload":      cfg.Plugins.EnableMediaUpload,
		"media_ajanlat":     cfg.Plugins.EnableMediaAjanlat,
		"joke":              cfg.Plugins.EnableJoke,
		"jellyfin_info":     cfg.Plugins.EnableJellyfinInfo,
		"media_activity":    cfg.Plugins.EnableMediaActivity,
		"szekelyhon":        cfg.Plugins.EnableSzekelyhon,
		"LegszebbNotak":     cfg.Plugins.EnableLatestMusic,
		"Telegram":          cfg.Plugins.EnableTelegram,
		"git":               cfg.Plugins.EnableGit,
		"imdb":              cfg.Plugins.EnableImdb,
		"xes0":              cfg.Plugins.EnableXes0,
		"ssh":               cfg.Plugins.EnableSsh,
		"nmap":              cfg.Plugins.EnableNmap,
		"dns":               cfg.Plugins.EnableDns,
		"chatgpt":           cfg.Plugins.EnableChatGPT,
		"ip":                cfg.Plugins.EnableIp,
		"pinghost":          cfg.Plugins.EnablePingHost,
		"uptime":            cfg.Plugins.EnableUptime,
		"learn":             cfg.Plugins.EnableLearn,
		"youtube":           cfg.Plugins.EnableYouTube,
		"debug":             cfg.Plugins.EnableDebug,
		"control":           cfg.Plugins.EnableControl,
		"update":            cfg.Plugins.EnableUnifiedUpdate,
		"ctcp":              cfg.Plugins.EnableCTCP,
		"botok":             cfg.Plugins.EnableBotManager,
		"help":              cfg.Plugins.EnableHelp,
		"shelltopic":        cfg.Plugins.EnableTopicUpdater,
		"ynmapi":            cfg.Plugins.EnableYnMApi,
		"services":          cfg.Plugins.EnableServiceManager,
		"fail2ban":          cfg.Plugins.EnableFail2Ban,
		"discord":           cfg.Plugins.EnableDiscord,
		"weeklyreport":      cfg.Plugins.EnableWeeklyReport,
		"lista":             cfg.Plugins.EnableLista,
		"emlekezteto":       cfg.Plugins.EnableEmlekezteto,
		"otthon":            cfg.Plugins.EnableOtthon,
		"idojaras_riasztas": cfg.Plugins.EnableIdojarasRiasztas,
		"szavazas":          cfg.Plugins.EnableSzavazas,
		"fordit":            cfg.Plugins.EnableFordit,
		"nota":              cfg.Plugins.EnableNota,
		"szamla":            cfg.Plugins.EnableSzamla,
		"whatsapp":          cfg.Plugins.EnableWhatsApp,
		"ai_providers":      cfg.Plugins.EnableAIProviders,
		"facebook":          cfg.Plugins.EnableFacebook,
	}

	// First, ensure all plugins exist in plugins table
	for pluginName := range pluginStates {
		err := pm.adminDB.EnsurePlugin(pluginName, "")
		if err != nil {
			log.Printf("❌ Failed to ensure plugin %s exists: %v", pluginName, err)
			continue
		}
	}

	// Update plugin states for each channel
	for _, channel := range channels {
		for pluginName, isEnabled := range pluginStates {
			err := pm.adminDB.SetPluginState(pluginName, channel, isEnabled)
			if err != nil {
				log.Printf("❌ Failed to set plugin state for %s in %s: %v", pluginName, channel, err)
			} else {
				status := "disabled"
				if isEnabled {
					status = "enabled"
				}
				_ = status
				//log.Printf("✅ Plugin %s %s in %s", pluginName, status, channel)
			}
		}
	}

	return nil
}

func isDiscordChannelSzekelyhon(channel string) bool {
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

func isDiscordChannelNameDay(channel string) bool {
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

func (pm *PluginManager) RegisterAll(bot *YnMIrC.Client, cfg *YnMConfig.Config) error {
	pm.client = bot
	pm.cfg = cfg
	pm.seedChannelPlugins(cfg)
	stopChan := make(chan struct{})
	var channels []string
	if cfg.ConsoleChannel != "" {
		channels = append(channels, cfg.ConsoleChannel)
	}
	// Add other channels as needed from your config
	for _, channel := range cfg.SzekelyhonChannels {
		channels = append(channels, channel)
	}
	for _, channel := range cfg.NevnapChannels {
		channels = append(channels, channel)
	}

	// If no channels found, use a default
	if len(channels) == 0 {
		channels = []string{"#YnM"}
	}

	// Update plugin states in database first
	if pm.adminDB != nil {
		if err := pm.UpdatePluginStatesInDB(cfg, channels); err != nil {
			log.Printf("❌ Failed to update plugin states in database: %v", err)
		}
	}

	// ============== YnM Admin Plugin ===============
	ynmAdminPlugin, err := owner.NewYnmAdminPlugin(cfg)

	if err != nil {
		log.Fatalf("Nem sikerült létrehozni az YnM admin plugint: %v", err)
	}
	if err != nil {
		log.Fatalf("Nem sikerült biztosítani a ConsoleChannel-t: %v", err)
	}

	pm.adminPlugin = ynmAdminPlugin
	ynmAdminPlugin.Initialize(bot)
	bot.AddPlugin(ynmAdminPlugin)

	pm.manager.Register(ynmAdminPlugin)

	// Moderation (!ban/!kick/gag/exempt + protections) registers
	// early so protections see channel chat before other plugins
	// answer it. Per-channel activation + panel settings gate it.
	pm.registerHot("enable_moderation", cfg.Plugins.EnableModeration, func() (*hotInstance, error) {
		modPlugin := ynm.NewModerationPlugin(bot, ynmAdminPlugin)
		return &hotInstance{plugins: []Plugin{modPlugin}, start: func() error { modPlugin.Start(); return nil }, stop: modPlugin.Stop}, nil
	})
	//log.Printf("✅ YnM Admin regisztrálva")

	// Tamagotchi robot "YnM & Muse" (Márkus, 2026-12-31): korán
	// regisztrál, hogy a beszélgetést/!kell/!clear eseményeket
	// lássa; szobánként aktiválva él (alap ki, #Magyar be).
	pm.registerHot("enable_tamagotchi", cfg.Plugins.EnableTamagotchi, func() (*hotInstance, error) {
		tamaPlugin := ynm.NewTamagotchiPlugin(bot, ynmAdminPlugin)
		return &hotInstance{plugins: []Plugin{tamaPlugin}, start: func() error { tamaPlugin.Start(); return nil }, stop: tamaPlugin.Stop}, nil
	})

	// Discord plugin betöltése
	var discordAdapter *discord.DiscordAdapter

	if cfg.Plugins.EnableDiscord {
		// Discord plugin létrehozása
		discordPlugin := discord.NewDiscordPlugin(cfg.Discord.Token, pm)
		discordInfoPlugin := discord.NewDiscordInfoPlugin(bot, discordPlugin.Adapter.Session)

		// Mentés az adapterre referenciának
		discordAdapter = discordPlugin.Adapter

		pm.Register(discordPlugin)
		pm.manager.Register(discordInfoPlugin)

		//log.Printf("✅ Discord plugin regisztrálva")
		//log.Printf("✅ Discord Info plugin regisztrálva")

		// Discord kapcsolat indítása
		if err := discordPlugin.Start(); err != nil {
			log.Printf("❌ Discord plugin indítási hiba: %v", err)
		} else {
			//log.Printf("✅ Discord plugin elindítva")
		}
	}
	// WhatsApp modul (volt YnM-Bridge, egy folyamatban a bottal).
	// Privát config: YnMConfig/whatsapp.yaml (0600, gitignore) —
	// telefonszámok/csoport-ID-k soha nem kerülnek repóba/logba.
	if cfg.Plugins.EnableWhatsApp {
		waCfg, err := whatsapp.LoadConfig(cfg.WhatsAppConfigPath)
		if err != nil {
			log.Printf("⚠️ WhatsApp modul config hiba (kikapcsolva): %v", err)
		} else {
			waPlugin := whatsapp.New(waCfg, pm)
			pm.whatsAppPlugin = waPlugin
			ynm.SetWhatsAppAlertHook(waPlugin.NotifyAlert)
			ynm.SetClaudeWhatsAppHook(waPlugin.SendClaudeWhatsApp)
			waPlugin.SetConfigPath(cfg.WhatsAppConfigPath)
			whatsapp.RegisterConsole(waPlugin)
			pm.manager.Register(waPlugin)
			bot.OnOutgoingChannelMessage = waPlugin.RelayOutgoing
			waPlugin.Start()
			log.Printf("✅ WhatsApp plugin regisztrálva")
		}
	}
	// Telegram modul (Márkus, 2026-12-31): long polling, privát
	// config YnMConfig/telegram.yaml (0600, token csak ott).
	// Token nélkül is regisztrál, panel Bot Control → Telegram
	// állítja be; mentéskor hot-apply, bot restart nem kell.
	if cfg.Plugins.EnableTelegram {
		tgCfg, err := telegram.LoadConfig(telegram.DefaultConfigPath)
		if err != nil {
			log.Printf("⚠️ Telegram modul config hiba (kikapcsolva): %v", err)
		} else {
			tgPlugin := telegram.New(tgCfg, pm)
			tgPlugin.SetConfigPath(telegram.DefaultConfigPath)
			telegram.RegisterConsole(tgPlugin)
			pm.manager.Register(tgPlugin)
			prevOutgoing := bot.OnOutgoingChannelMessage
			bot.OnOutgoingChannelMessage = func(channel, text string) {
				if prevOutgoing != nil {
					prevOutgoing(channel, text)
				}
				tgPlugin.RelayOutgoing(channel, text)
			}
			tgPlugin.Start()
		}
	}
	// ========== YnM  PLUGINS ==========
	// Székelyhon Plugin
	pm.registerHot("enable_szekelyhon", cfg.Plugins.EnableSzekelyhon && cfg.SzekelyhonInterval != "" && len(cfg.SzekelyhonChannels) > 0, func() (*hotInstance, error) {
		//log.Printf("🔍 Székelyhon plugin inicializálása...")

		var ircChannels []string
		var discordChannels []string

		for _, channel := range cfg.SzekelyhonChannels {
			if isDiscordChannelSzekelyhon(channel) {
				discordChannels = append(discordChannels, channel)
			} else {
				ircChannels = append(ircChannels, channel)
			}
		}

		var szekelyhonPlugin *ynm.SzekelyhonPlugin

		if len(discordChannels) > 0 && discordAdapter != nil {
			szekelyhonPlugin = ynm.NewSzekelyhonPluginWithDiscord(bot, cfg, discordAdapter)
			//log.Printf("✅ Székelyhon (IRC: %d, Discord: %d)", len(ircChannels), len(discordChannels))
		} else {
			interval, _ := time.ParseDuration(cfg.SzekelyhonInterval)
			szekelyhonPlugin = ynm.NewSzekelyhonPlugin(
				bot, ircChannels, interval,
				cfg.SzekelyhonStartHour, cfg.SzekelyhonEndHour,
			)
			//log.Printf("✅ Székelyhon (IRC: %d)", len(ircChannels))
		}

		return &hotInstance{start: func() error { szekelyhonPlugin.Start(); return nil }, stop: szekelyhonPlugin.Stop}, nil
	})

	// LatestMusic Plugin betöltése
	pm.registerHotOpts("enable_latest_music", cfg.Plugins.EnableLatestMusic && cfg.LatestMusicInterval != "" && len(cfg.LatestMusicChannels) > 0, func() (*hotInstance, error) {
		//log.Printf("🔍 LatestMusic plugin inicializálása...")

		var ircChannels []string
		var discordChannels []string

		// Csatornák szétválogatása
		for _, channel := range cfg.LatestMusicChannels {
			if isDiscordChannelLatestMusic(channel) {
				discordChannels = append(discordChannels, channel)
			} else {
				ircChannels = append(ircChannels, channel)
			}
		}

		// Telegram adapter inicializálása
		var telegramAdapter *telegram.TelegramAdapter
		if cfg.Plugins.EnableTelegram && cfg.Telegram.Enabled {
			telegramAdapter = telegram.NewTelegramAdapter(
				cfg.Telegram.Enabled,
				cfg.Telegram.MinInterval,
				cfg.Telegram.BotToken,
				cfg.Telegram.ChatID,
				cfg.Telegram.ChannelID,
			)
		}

		var latestMusicPlugin *ynm.LatestMusicPlugin

		// Ha van Discord vagy Telegram, használj teljes konstruktort
		if (len(discordChannels) > 0 && discordAdapter != nil) || telegramAdapter != nil {
			latestMusicPlugin = ynm.NewLatestMusicPluginWithDiscord(bot, cfg, discordAdapter, telegramAdapter)
			//log.Printf("✅ LatestMusic (IRC: %d, Discord: %d, Telegram: %v)",
			//		len(ircChannels),
			//			len(discordChannels),
			//			telegramAdapter != nil && telegramAdapter.IsEnabled())
		} else {
			// Csak IRC - régi konstruktor
			interval, _ := time.ParseDuration(cfg.LatestMusicInterval)
			latestMusicPlugin = ynm.NewLatestMusicPlugin(bot, ircChannels, interval)
			//log.Printf("✅ LatestMusic (IRC: %d)", len(ircChannels))
		}

		return &hotInstance{start: func() error { latestMusicPlugin.Start(); return nil }, stop: latestMusicPlugin.Stop}, nil
	}, nil, []string{"enable_telegram"}, func() bool {
		return cfg.Plugins.EnableLatestMusic && cfg.LatestMusicInterval != "" && len(cfg.LatestMusicChannels) > 0
	})
	// Mp3 Scannner

	pm.registerHot("enable_mp3scanner", cfg.Plugins.EnableMp3Scanner, func() (*hotInstance, error) {
		mp3Plugin := ynm.NewMp3ScannerPlugin(bot, cfg, discordAdapter, ynmAdminPlugin)
		return &hotInstance{plugins: []Plugin{mp3Plugin}, stop: mp3Plugin.Stop}, nil
	})

	// CopyrightWatch: új MP3 feltöltés jogvédettség jelzés #Magyar/#YnM
	pm.registerHot("enable_copyright_watch", cfg.Plugins.EnableCopyrightWatch, func() (*hotInstance, error) {
		copyrightWatchPlugin := ynm.NewCopyrightWatchPlugin(bot, cfg)
		return &hotInstance{plugins: []Plugin{copyrightWatchPlugin}, start: func() error { copyrightWatchPlugin.Start(); return nil }, stop: copyrightWatchPlugin.Stop}, nil
	})

	// Transmission: új letöltés jelzés #Magyar/#YnM
	pm.registerHot("enable_transmission", cfg.Plugins.EnableTransmission, func() (*hotInstance, error) {
		transmissionPlugin := ynm.NewTransmissionPlugin(bot, cfg)
		return &hotInstance{plugins: []Plugin{transmissionPlugin}, start: func() error { transmissionPlugin.Start(); return nil }, stop: transmissionPlugin.Stop}, nil
	})

	// Nevnap Plugin
	pm.registerHot("enable_nameday", cfg.Plugins.EnableNameDay, func() (*hotInstance, error) {
		var ircChannels []string
		var discordChannels []string
		for _, channel := range cfg.NevnapChannels {
			if isDiscordChannelNameDay(channel) {
				discordChannels = append(discordChannels, channel)
			} else {
				ircChannels = append(ircChannels, channel)
			}
		}
		var nameDayPlugin *ynm.NameDayPlugin
		var err error
		if len(discordChannels) > 0 && discordAdapter != nil {
			nameDayPlugin, err = ynm.NewNameDayPluginWithDiscord(ircChannels, discordChannels, cfg.NevnapReggel, cfg.NevnapEste, discordAdapter)
		} else {
			nameDayPlugin, err = ynm.NewNameDayPlugin(ircChannels, cfg.NevnapReggel, cfg.NevnapEste)
		}
		if err != nil {
			return nil, err
		}
		return &hotInstance{plugins: []Plugin{nameDayPlugin}}, nil
	})
	// On Join

	pm.registerHotOpts("enable_joinmessage", cfg.Plugins.EnableJoinMessage && len(cfg.JoinMessageChannels) > 0, func() (*hotInstance, error) {
		joinMessagePlugin := ynm.NewJoinMessagePluginWithDiscord(
			bot, cfg, discordAdapter,
		)
		return &hotInstance{start: func() error { joinMessagePlugin.Start(); return nil }, stop: joinMessagePlugin.Stop}, nil
	}, nil, []string{"enable_joinmessage_discord"}, func() bool {
		return cfg.Plugins.EnableJoinMessage && len(cfg.JoinMessageChannels) > 0
	})

	//	Óra plugin
	pm.registerHot("enable_ora", cfg.Plugins.EnableOra, func() (*hotInstance, error) {
		return &hotInstance{plugins: []Plugin{ynm.NewOraPlugin(bot, ynmAdminPlugin, cfg)}}, nil
	})

	// Fail2Ban plugin
	pm.registerHot("enable_fail2ban", cfg.Plugins.EnableFail2Ban, func() (*hotInstance, error) {
		f2bPlugin := ynm.NewFail2BanPlugin(bot, cfg.Fail2Ban.Log, cfg.Fail2Ban.Channel)
		return &hotInstance{plugins: []Plugin{f2bPlugin}, start: f2bPlugin.Load, stop: func() { _ = f2bPlugin.Unload() }}, nil
	})

	//		XP plugin
	pm.registerHot("enable_xp", cfg.Plugins.EnableXP, func() (*hotInstance, error) {
		xpManager, err := ynm.NewXPManagerFromConfig("YnMConfig/xp.yaml")
		if err != nil {
			return nil, err
		}
		xpPlugin := ynm.NewXPPlugin(xpManager, ynmAdminPlugin)
		return &hotInstance{plugins: []Plugin{xpPlugin}, stop: func() {
			if xpPlugin.Manager != nil {
				xpPlugin.Manager.Shutdown()
			}
		}}, nil
	})

	// YouTube plugin
	pm.registerHot("enable_yt", cfg.Plugins.EnableYouTube, func() (*hotInstance, error) {
		youtubeConfig := ynm.YouTubeConfig{YtApi: cfg.YtApi, YtChannels: cfg.YtChannels}
		return &hotInstance{plugins: []Plugin{ynm.NewYouTubePlugin(bot, youtubeConfig)}}, nil
	})

	// Vicc plugin
	pm.registerHotOpts("enable_vicc", cfg.Plugins.EnableVicc && cfg.Plugins.EnableJoke, func() (*hotInstance, error) {
		return &hotInstance{plugins: []Plugin{ynm.NewViccPlugin(bot, ynmAdminPlugin)}}, nil
	}, []string{"enable_joke"}, nil, func() bool {
		return cfg.Plugins.EnableVicc && cfg.Plugins.EnableJoke
	})

	//		Seen Plugin
	pm.registerHot("enable_seen", cfg.Plugins.EnableSeen, func() (*hotInstance, error) {
		seenPlugin, err := ynm.NewSeenPlugin(bot, ynmAdminPlugin, cfg.SeenDBPath, cfg.SearchNotificationDelay)
		if err != nil {
			return nil, err
		}
		return &hotInstance{plugins: []Plugin{seenPlugin}, stop: func() { _ = seenPlugin.Close() }}, nil
	})

	//		Monitor Plugin
	pm.registerHot("enable_monitor", cfg.Plugins.EnableMonitor, func() (*hotInstance, error) {
		monitorCfg, err := ynm.LoadServiceMonitorConfig()
		if err != nil {
			return nil, err
		}
		serviceMonitorPlugin, err := ynm.NewServiceMonitorPlugin(bot, monitorCfg.MChan)
		if err != nil {
			return nil, err
		}
		return &hotInstance{plugins: []Plugin{serviceMonitorPlugin}, start: func() error { serviceMonitorPlugin.Start(); return nil }, stop: serviceMonitorPlugin.Stop}, nil
	})

	// AI providerek (!Muse !Claude !Deepseek !Gpt !Gemini, owner only,
	// saját API kulcsok panelről, privát ai-providers.yaml 0600)
	pm.registerHot("enable_ai_providers", cfg.Plugins.EnableAIProviders, func() (*hotInstance, error) {
		return &hotInstance{plugins: []Plugin{ynm.NewAIProvidersPlugin(bot, ynmAdminPlugin)}}, nil
	})

	// Facebook oldal posztolás (!fb, csak owner, ingyenes Page API;
	// privát config YnMConfig/facebook.yaml 0600, panelen összekötve)
	pm.registerHot("enable_facebook", cfg.Plugins.EnableFacebook, func() (*hotInstance, error) {
		return &hotInstance{plugins: []Plugin{ynm.NewFacebookPlugin(bot, ynmAdminPlugin)}}, nil
	})

	//		ChatGPT Plugin (web AI chat; a !gpt parancsot az AI
	// providerek plugin kezeli owner joggal)
	pm.registerHot("enable_chatgpt", cfg.Plugins.EnableChatGPT, func() (*hotInstance, error) {
		chatGPTPlugin := ynm.NewChatGPTPlugin(bot, ynmAdminPlugin, ynmAdminPlugin.Db, cfg.OpenAI.APIKey,
			"https://openrouter.ai/api/v1/chat/completions", "google/gemma-4-31b-it:free", 30*time.Second)
		return &hotInstance{plugins: []Plugin{chatGPTPlugin}}, nil
	})

	//		LinkLoger  Plugin
	pm.registerHot("enable_link", cfg.Plugins.EnableLink, func() (*hotInstance, error) {
		linkPlugin, err := ynm.NewLinkPlugin(bot)
		if err != nil {
			return nil, err
		}
		return &hotInstance{plugins: []Plugin{linkPlugin}}, nil
	})

	//		GIT Plugin
	pm.registerHot("enable_git", cfg.Plugins.EnableGit, func() (*hotInstance, error) {
		gitPlugin, err := ynm.NewGitPluginWithDiscord(bot, cfg.GitPlugin, discordAdapter)
		if err != nil {
			return nil, err
		}
		return &hotInstance{plugins: []Plugin{gitPlugin}, start: func() error { gitPlugin.Start(); return nil }, stop: gitPlugin.Stop}, nil
	})

	//		OnthisDay
	pm.registerHot("enableOnthisDay", cfg.Plugins.EnableOnthisDay, func() (*hotInstance, error) {
		onThisDayPlugin, err := ynm.NewOnThisDayPlugin(bot, cfg.OnThisDayPlugin, discordAdapter)
		if err != nil {
			return nil, err
		}
		return &hotInstance{plugins: []Plugin{onThisDayPlugin}, start: func() error { onThisDayPlugin.Start(); return nil }, stop: onThisDayPlugin.Stop}, nil
	})
	//		Horoszkóp plugin
	pm.registerHot("enable_horoscope", cfg.Plugins.EnableHoroscope, func() (*hotInstance, error) {
		return &hotInstance{plugins: []Plugin{ynm.NewHoroszkopPlugin(bot)}}, nil
	})

	//		Quote (napi idézet) plugin - helyi 500 Muse & YnM tanács,
	//		reggel 07:30-kor a beállított csatornákra, API nélkül.
	pm.registerHot("enable_quote", cfg.Plugins.EnableQuote, func() (*hotInstance, error) {
		quotePlugin, err := ynm.NewQuotePlugin(bot, ynm.QuoteConfig{
			Channels: cfg.QuotePlugin.Channel, PostTime: cfg.QuotePlugin.PostTime,
			Timezone: cfg.QuotePlugin.Timezone, QuotesFile: cfg.QuotePlugin.QuotesFile,
		})
		if err != nil {
			return nil, err
		}
		pm.quotePlugin = quotePlugin
		if pm.botManagerPlugin != nil {
			quotePlugin.SetSlaveSender(pm.botManagerPlugin)
		}
		return &hotInstance{plugins: []Plugin{quotePlugin}, stop: func() {
			if pm.quotePlugin == quotePlugin {
				pm.quotePlugin = nil
			}
		}}, nil
	})

	//		Forum Plugin

	pm.registerHot("enable_forum", cfg.Plugins.EnableForum, func() (*hotInstance, error) {
		forumPlugin, err := ynm.NewForumPlugin(bot, nil)
		if err != nil {
			return nil, err
		}
		return &hotInstance{plugins: []Plugin{forumPlugin}, start: func() error { forumPlugin.StartPolling(); return nil }, stop: forumPlugin.Stop}, nil
	})

	// Hírek Plugin

	pm.registerHot("enable_hirek", cfg.Plugins.EnableHirek, func() (*hotInstance, error) {
		hirekPlugin, err := ynm.NewHirekPlugin(bot, nil)
		if err != nil {
			return nil, err
		}
		return &hotInstance{plugins: []Plugin{hirekPlugin}, start: func() error { hirekPlugin.StartPolling(); return nil }, stop: hirekPlugin.Stop}, nil
	})

	//			Learn Plugin
	pm.registerHot("enable_learn", cfg.Plugins.EnableLearn, func() (*hotInstance, error) {
		learnPlugin, err := ynm.NewLearnPlugin(bot, ynmAdminPlugin, "./data/learn.db")
		if err != nil {
			return nil, err
		}
		return &hotInstance{plugins: []Plugin{learnPlugin}}, nil
	})

	//		SMS Plugin
	pm.registerHot("enable_sms", cfg.Plugins.EnableSms, func() (*hotInstance, error) {
		smsPlugin, err := ynm.NewSmsPlugin(bot, cfg.SmsDBPath)
		if err != nil {
			return nil, err
		}
		return &hotInstance{plugins: []Plugin{smsPlugin}, stop: func() { _ = smsPlugin.Close() }}, nil
	})

	//Alexa plugin
	pm.registerHot("enable_alexa", cfg.Plugins.EnableAlexa, func() (*hotInstance, error) {
		alexaPlugin, err := ynm.NewAlexaPlugin(bot, cfg.AlexaNodeRed)
		if err != nil {
			return nil, err
		}
		return &hotInstance{plugins: []Plugin{alexaPlugin}}, nil
	})

	pm.registerHot("enable_huntorrent", cfg.Plugins.EnableHuntorrent, func() (*hotInstance, error) {
		data, err := os.ReadFile("YnMConfig/rss.yaml")
		if err != nil {
			return nil, err
		}
		var rssCfg struct {
			Feeds []YnMConfig.TorrentConfig `yaml:"feeds"`
		}
		if err := yaml.Unmarshal(data, &rssCfg); err != nil {
			return nil, err
		}
		var plugins []Plugin
		for _, feed := range rssCfg.Feeds {
			if feed.Enabled && strings.TrimSpace(feed.RSSUrl) != "" {
				plugins = append(plugins, ynm.NewTorrentRSS(bot, feed, ynmAdminPlugin))
			}
		}
		chatPlugin := ynm.NewHunTorrentPlugin(bot, &cfg.HunTorrentChat)
		if chatPlugin == nil {
			return nil, fmt.Errorf("HunTorrent Chat plugin nem tölthető be")
		}
		return &hotInstance{plugins: plugins, start: func() error { chatPlugin.Start(); return nil }, stop: chatPlugin.Stop}, nil
	})

	//Server Stufs
	// BruteforceAttack
	pm.registerHot("enable_bruteforce", cfg.Plugins.EnableBruteforceAttack, func() (*hotInstance, error) {
		bruteforcePlugin := ynm.NewBruteforceAttackPlugin(bot, cfg, discordAdapter)
		if bruteforcePlugin == nil {
			return nil, fmt.Errorf("BruteforceAttack plugin nem tölthető be")
		}
		return &hotInstance{start: func() error { bruteforcePlugin.Start(); return nil }, stop: bruteforcePlugin.Stop}, nil
	})

	pm.registerHot("enable_resource_monitor", cfg.Plugins.EnableResourceMonitor, func() (*hotInstance, error) {
		resourcePlugin := ynm.NewYnMResourceMonitorPlugin(bot, ynmAdminPlugin, cfg, discordAdapter)
		if resourcePlugin == nil {
			return nil, fmt.Errorf("ResourceMonitor plugin nem tölthető be")
		}
		return &hotInstance{plugins: []Plugin{resourcePlugin}, start: func() error {
			if cfg.ResourceMonitor != nil && cfg.ResourceMonitor.AutoStart {
				resourcePlugin.Start()
			}
			return nil
		}, stop: resourcePlugin.Stop}, nil
	})

	//		Disk Monitor Plugin (mountpoint + SMART, óránként)
	pm.registerHot("enable_disk_monitor", cfg.Plugins.EnableDiskMonitor, func() (*hotInstance, error) {
		diskMonitorCfg, err := ynm.LoadDiskMonitorConfig()
		if err != nil {
			return nil, err
		}
		diskMonitorPlugin, err := ynm.NewDiskMonitorPlugin(bot, diskMonitorCfg.MChan, cfg.Arr, cfg.Transmission)
		if err != nil {
			return nil, err
		}
		return &hotInstance{plugins: []Plugin{diskMonitorPlugin}, start: func() error { diskMonitorPlugin.Start(); return nil }, stop: diskMonitorPlugin.Stop}, nil
	})
	//		Kapu Plugin (Home Assistant kapunyitás, csatornák: YnMConfig/kapu.yaml)
	pm.registerHot("enable_kapu", cfg.Plugins.EnableKapu, func() (*hotInstance, error) {
		kapuPlugin, err := ynm.NewKapuPlugin(bot, ynmAdminPlugin)
		if err != nil {
			return nil, err
		}
		return &hotInstance{plugins: []Plugin{kapuPlugin}, start: func() error { kapuPlugin.Start(); return nil }, stop: kapuPlugin.Stop}, nil
	})

	// Mailwatch Plugin (IMAP levélfigyelő, szabályok: YnMConfig/mailwatch.yaml)
	pm.registerHot("enable_mailwatch", cfg.Plugins.EnableMailwatch, func() (*hotInstance, error) {
		mailwatchPlugin, err := ynm.NewMailwatchPlugin(bot)
		if err != nil {
			return nil, err
		}
		return &hotInstance{plugins: []Plugin{mailwatchPlugin}, start: func() error { mailwatchPlugin.Start(); return nil }, stop: mailwatchPlugin.Stop}, nil
	})
	//		IMDB Plugin
	pm.registerHot("enable_imdb", cfg.Plugins.EnableImdb, func() (*hotInstance, error) {
		imdbCfg, err := ynm.LoadIMDBConfig("YnMConfig/ynm.yaml")
		if err != nil {
			return nil, err
		}
		return &hotInstance{plugins: []Plugin{ynm.NewIMDBPluginFromConfig(bot, imdbCfg, ynmAdminPlugin)}}, nil
	})

	//		WebHook Plugin
	pm.registerHot("enable_webhook", cfg.Plugins.EnableWebhook, func() (*hotInstance, error) {
		// Keressük meg a Discord plugint a regisztrált pluginok között
		var discordPlugin *discord.DiscordPlugin
		for _, p := range pm.manager.GetPlugins() {
			if dp, ok := p.(*discord.DiscordPlugin); ok {
				discordPlugin = dp
				break
			}
		}

		// Webhook plugin inicializálása Discord pluginnal
		webhookPlugin := ynm.NewWebhookPlugin(bot, discordPlugin)
		for _, p := range pm.manager.GetPlugins() {
			if cp, ok := p.(*ynm.ChatGPTPlugin); ok {
				webhookPlugin.SetAIChat(cp.AskWeb)
				webhookPlugin.SetAIChatStream(cp.AskWebStream)
				break
			}
		}
		if discordPlugin == nil {
			log.Printf("⚠️ Webhook plugin elindult, de Discord plugin nincs betöltve!")
		}
		return &hotInstance{plugins: []Plugin{webhookPlugin}, start: func() error { return webhookPlugin.StartHTTP("2020") }, stop: webhookPlugin.StopHTTP}, nil
	})

	// External Trigger Plugin
	pm.registerHot("enable_ExTrigger", cfg.Plugins.EnableExternalTrigger, func() (*hotInstance, error) {
		return &hotInstance{plugins: []Plugin{ynm.NewExternalTriggerPlugin(bot)}}, nil
	})

	// ===== YnMApI Plugin =====
	// Always built (HTTP only when enabled) so owner !api on can start
	// the API server without a bot restart if it was switched off.
	ynmAPIPlugin := ynmapi.NewYnMApiPluginWithOptions(bot, cfg, ynmAdminPlugin, cfg.Plugins.EnableYnMApi)
	ynmAPIPlugin.SetConfigReloadCallback(func() error {
		return ynmAPIPlugin.ReloadConfig()
	})
	ynmAPIPlugin.SetPluginToggleCallback(pm.ApplyPluginToggle)
	ynmAPIPlugin.SetPluginStatusCallback(pm.PluginHotStatus)
	ynmAPIPlugin.SetWebHelpNotifyCallback(pm.NotifyWebHelp)
	go pm.webHelpSweepLoop() // Web Help sor: lejárat + következő előrelép
	if cfg.Plugins.EnableYnMApi {
		pm.manager.Register(ynmAPIPlugin)
		log.Printf("✅ YnMApi plugin registered with ynm-api.yaml config")
	}

	//		Státusz plugin
	pm.registerHot("enable_status", cfg.Plugins.EnableStatus, func() (*hotInstance, error) {
		return &hotInstance{plugins: []Plugin{ynm.NewStatusPlugin(bot, ynmAdminPlugin, ynmAdminPlugin.Db)}}, nil
	})

	//		Weather plugin
	pm.registerHot("enable_weather", cfg.Plugins.EnableWeather, func() (*hotInstance, error) {
		return &hotInstance{plugins: []Plugin{ynm.NewWeatherPlugin(bot, cfg.Weather)}}, nil
	})

	//==========IRC Stuf =================//

	//Ping plugin
	pm.registerHot("enable_ping", cfg.Plugins.EnablePing, func() (*hotInstance, error) {
		duration, err := time.ParseDuration(cfg.PingCommandCooldown)
		if err != nil {
			return nil, err
		}
		pingPlugin := ynm.NewPingPlugin(bot, duration, ynmAdminPlugin)
		return &hotInstance{plugins: []Plugin{pingPlugin}, start: func() error {
			bot.OnPong = func(pongID string) { pingPlugin.HandlePong(pongID) }
			return nil
		}, stop: func() { bot.OnPong = nil }}, nil
	})

	//========= YnM Network Stuf===========//

	//   SSH Plugin
	pm.registerHot("enable_ssh", cfg.Plugins.EnableSsh, func() (*hotInstance, error) {
		return &hotInstance{plugins: []Plugin{ynm.NewSSHPlugin(bot, ynmAdminPlugin, 10*time.Second)}}, nil
	})

	// Nmap Plugin
	pm.registerHot("enable_nmap", cfg.Plugins.EnableNmap, func() (*hotInstance, error) {
		return &hotInstance{plugins: []Plugin{ynm.NewNmapPlugin(bot, ynmAdminPlugin)}}, nil
	})

	// Ip Plugin
	pm.registerHot("enable_ip", cfg.Plugins.EnableIp, func() (*hotInstance, error) {
		return &hotInstance{plugins: []Plugin{ynm.NewIPPlugin(bot, ynmAdminPlugin, 10*time.Second)}}, nil
	})

	// DNS Plugin
	pm.registerHot("enable_dns", cfg.Plugins.EnableDns, func() (*hotInstance, error) {
		config := ynm.DNSConfig{Timeout: 10 * time.Second, MaxRecords: 8, CacheTTL: 3 * time.Minute, RateLimit: 1 * time.Second}
		return &hotInstance{plugins: []Plugin{ynm.NewDNSPlugin(bot, ynmAdminPlugin, config)}}, nil
	})

	pm.registerHot("enable_pinghost", cfg.Plugins.EnablePingHost, func() (*hotInstance, error) {
		return &hotInstance{plugins: []Plugin{ynm.NewPingHostPlugin(bot, ynmAdminPlugin, 10*time.Second)}}, nil
	})

	pm.registerHot("enable_uptime", cfg.Plugins.EnableUptime, func() (*hotInstance, error) {
		sitesPlugin := ynm.NewUptimeSitesPlugin(bot, ynmAdminPlugin)
		uptimePlugin := YnMCmd.NewUptimePlugin(bot, ynmAdminPlugin, ynmAdminPlugin.Db)
		return &hotInstance{plugins: []Plugin{sitesPlugin, uptimePlugin}, start: func() error { sitesPlugin.Start(); return nil }, stop: sitesPlugin.Stop}, nil
	})

	// Heti jelentés + frissítésfigyelés (!heti, !frissites, vasárnap 19:00 #YnM)
	pm.registerHot("enable_weeklyreport", cfg.Plugins.EnableWeeklyReport, func() (*hotInstance, error) {
		weeklyPlugin := ynm.NewWeeklyReportPlugin(bot, ynmAdminPlugin, cfg)
		return &hotInstance{plugins: []Plugin{weeklyPlugin}, start: func() error { weeklyPlugin.Start(); return nil }, stop: weeklyPlugin.Stop}, nil
	})
	pm.registerHot("enable_lista", cfg.Plugins.EnableLista, func() (*hotInstance, error) {
		return &hotInstance{plugins: []Plugin{ynm.NewListaPlugin(bot, ynmAdminPlugin)}}, nil
	})
	pm.registerHot("enable_emlekezteto", cfg.Plugins.EnableEmlekezteto, func() (*hotInstance, error) {
		emlekeztetoPlugin := ynm.NewEmlekeztetoPlugin(bot, ynmAdminPlugin)
		return &hotInstance{plugins: []Plugin{emlekeztetoPlugin}, start: func() error { emlekeztetoPlugin.Start(); return nil }, stop: emlekeztetoPlugin.Stop}, nil
	})
	pm.registerHot("enable_otthon", cfg.Plugins.EnableOtthon, func() (*hotInstance, error) {
		return &hotInstance{plugins: []Plugin{ynm.NewOtthonPlugin(bot, ynmAdminPlugin, cfg)}}, nil
	})
	pm.registerHot("enable_idojaras_riasztas", cfg.Plugins.EnableIdojarasRiasztas, func() (*hotInstance, error) {
		idojarasPlugin := ynm.NewIdojarasRiasztasPlugin(bot, ynmAdminPlugin, cfg)
		return &hotInstance{plugins: []Plugin{idojarasPlugin}, start: func() error { idojarasPlugin.Start(); return nil }, stop: idojarasPlugin.Stop}, nil
	})
	pm.registerHot("enable_szavazas", cfg.Plugins.EnableSzavazas, func() (*hotInstance, error) {
		szavazasPlugin := ynm.NewSzavazasPlugin(bot, ynmAdminPlugin)
		return &hotInstance{plugins: []Plugin{szavazasPlugin}, start: func() error { szavazasPlugin.Start(); return nil }, stop: szavazasPlugin.Stop}, nil
	})
	pm.registerHot("enable_fordit", cfg.Plugins.EnableFordit, func() (*hotInstance, error) {
		return &hotInstance{plugins: []Plugin{ynm.NewForditPlugin(bot, ynmAdminPlugin)}}, nil
	})
	pm.registerHot("enable_nota", cfg.Plugins.EnableNota, func() (*hotInstance, error) {
		return &hotInstance{plugins: []Plugin{ynm.NewNotaPlugin(bot, ynmAdminPlugin)}}, nil
	})
	pm.registerHot("enable_szamla", cfg.Plugins.EnableSzamla, func() (*hotInstance, error) {
		szamlaPlugin := ynm.NewSzamlaPlugin(bot, ynmAdminPlugin)
		return &hotInstance{plugins: []Plugin{szamlaPlugin}, start: func() error { szamlaPlugin.Start(); return nil }, stop: szamlaPlugin.Stop}, nil
	})

	pm.registerHot("enable_service_m", cfg.Plugins.EnableServiceManager, func() (*hotInstance, error) {
		serviceManagerPlugin := ynm.NewServiceManager(bot, ynmAdminPlugin, ynmAdminPlugin.Db)
		if serviceManagerPlugin == nil {
			return nil, fmt.Errorf("Service Manager plugin nem tölthető be")
		}
		return &hotInstance{plugins: []Plugin{serviceManagerPlugin}}, nil
	})

	// YnM owner Plugins

	if cfg.Console.Enabled {
		consolePlugin := ynm.NewPartylineConsole(bot, ynmAdminPlugin, ynmAdminPlugin.Db, cfg.Console)
		pm.manager.Register(consolePlugin)
		//log.Printf("✅ Partyline Console plugin regisztrálva (port: %d)", cfg.Console.Port)
	}

	pm.registerHot("enable_update", cfg.Plugins.EnableUnifiedUpdate, func() (*hotInstance, error) {
		return &hotInstance{plugins: []Plugin{YnMCmd.NewUnifiedUpdatePlugin(bot, ynmAdminPlugin, cfg)}}, nil
	})

	if cfg.Plugins.EnableHelp {
		helpPlugin := YnMCmd.NewHelpPlugin(bot, ynmAdminPlugin)
		pm.manager.Register(helpPlugin)
		//log.Printf("✅ Help plugin regisztrálva")
	}

	// !lang hu|ro|en – felhasználói nyelv (XP válaszok, !help fejléc).
	// Mindig aktív, az XP/help plugin kapcsolójától függetlenül.
	pm.manager.Register(YnMCmd.NewLangPlugin(ynmAdminPlugin))
	// !replymode private|notice|channel – same setting as panel profile.
	pm.manager.Register(YnMCmd.NewReplyModePlugin(ynmAdminPlugin))

	pm.registerHot("enable_ctcp", cfg.Plugins.EnableCTCP, func() (*hotInstance, error) {
		return &hotInstance{plugins: []Plugin{NewCTCPPlugin(bot)}}, nil
	})
	// Bot Manager JAVÍTOTT verzió
	if cfg.Plugins.EnableBotManager {
		// ✅ FONTOS: Plugin managert átadjuk!
		bmPlugin, err := botmanager.NewBotManagerPlugin(bot, cfg.BotManager.ConfigPath, pm, ynmAdminPlugin)
		if err != nil {
			log.Printf("❌ BotManager inicializálási hiba: %v", err)
		} else {
			pm.botManagerPlugin = bmPlugin
			pm.manager.Register(bmPlugin)
			log.Printf("✅ BotManager plugin regisztrálva")
			// Napi idézet slave csatornákra is (daily_quote_channels).
			if pm.quotePlugin != nil {
				pm.quotePlugin.SetSlaveSender(bmPlugin)
			}

			bmPlugin.Start()
			log.Printf("✅ BotManager Start() meghívva")
		}
	}

	if true {
		cyclePlugin := YnMCmd.NewCyclePlugin(bot, ynmAdminPlugin, stopChan)
		cyclePlugin.SetService(pm.mainChanServKind(), cfg.SASLUser, cfg.NickservNick)
		pm.manager.Register(cyclePlugin)
		bot.OnJoin = func(channel, nick, hostmask string) {
			cyclePlugin.HandleJoin(nick, channel)
			if nick != bot.GetNick() && ynmAdminPlugin != nil {
				go func() {
					time.Sleep(300 * time.Millisecond)
					ynmAdminPlugin.AutoApplyUserModes(nick, hostmask, channel)
				}()
			}

			if nick == bot.GetNick() {
				go func(ch string) {
					time.Sleep(5 * time.Second)
					bot.SendRaw(fmt.Sprintf("WHO %s", ch))
					// Már opként belépve nincs MODE +o esemény, ezért
					// join után is ütemezzük az automode scant
					// (dedup: +o esetén nem duplázódik).
					if ynmAdminPlugin != nil && bot.IsOpInChannel(ch) {
						ynmAdminPlugin.ScheduleAutomodeRescan(ch)
					}
				}(channel)
			}
		}

		bot.OnWho = func(channel, nick, hostmask string) {
			if ynmAdminPlugin != nil && nick != bot.GetNick() {
				ynmAdminPlugin.AutoApplyUserModes(nick, hostmask, channel)
			}
		}

		bot.OnPart = func(channel, nick, reason string) {
			cyclePlugin.HandlePart(nick, channel)
		}
		bot.OnQuit = func(nick, reason string) {
			cyclePlugin.HandleQuit(nick)
		}
		bot.OnMode = func(channel, modes, args, prefix string) {
			// Bot opot kapott (belépés után vagy elvesztés után
			// visszakapva): 1 perc múlva szoba scan + automode jogok.
			if gained, _ := YnMIrC.OwnOpChange(modes, args, bot.GetNick()); gained && ynmAdminPlugin != nil {
				ynmAdminPlugin.ScheduleAutomodeRescan(channel)
			}
			if strings.Contains(modes, "+o") || strings.Contains(modes, "-o") {
				argList := strings.Fields(args)
				modeIndex := 0

				for i := 0; i < len(modes); i++ {
					mode := modes[i]
					if mode == '+' || mode == '-' {
						continue
					}

					if (mode == 'o') && modeIndex < len(argList) {
						nick := argList[modeIndex]
						modeIndex++

						if i > 0 {
							prefix := string(modes[i-1])
							modeStr := prefix + string(mode)
							cyclePlugin.HandleMode(channel, modeStr, nick, prefix)
						}
					}
				}
			}
		}
		bot.OnNames = func(channel string, names []string) {
			cyclePlugin.HandleNamesList(channel, names)
		}
	}
	if cfg.Plugins.EnableTopicUpdater {
		topicPlugin := YnMCmd.NewTopicUpdaterPlugin(bot, cfg, ynmAdminPlugin)
		pm.manager.Register(topicPlugin)
		//log.Printf("✅ Topic Updater plugin regisztrálva")

		// Késleltetett inicializálás (opcionális)
		go func() {
			//log.Printf("🔄 Topic Updater inicializálás indul 60 másodperc múlva...")
			time.Sleep(60 * time.Second)
			topicPlugin.Initialize()
			//log.Printf("✅ Topic Updater inicializálva")
		}()
	}
	if cfg.Plugins.EnableControl {
		controlPlugin := YnMCmd.NewControlPlugin(bot, ynmAdminPlugin, stopChan)
		controlPlugin.SetAPICallbacks(ynmAPIPlugin.ReloadConfig, ynmAPIPlugin.StartHTTP, ynmAPIPlugin.StopHTTP, ynmAPIPlugin.HTTPRunning)
		controlPlugin.SetConfigReloadCallback(func() error {
			newCfg, err := YnMConfig.Load("YnMConfig/ynm.yaml")
			if err != nil {
				return fmt.Errorf("nem sikerült betölteni a ynm.yaml fájlt: %v", err)
			}
			// IDE tedd a debug logot
			log.Printf("DEBUG: NickServLogin=%v\n", newCfg.NickServLogin)
			changes := []string{}
			if cfg.Plugins.EnablePing != newCfg.Plugins.EnablePing {
				status := "❌ KIKAPCSOLVA"
				if newCfg.Plugins.EnablePing {
					status = "✅ BEKAPCSOLVA"
				}
				changes = append(changes, fmt.Sprintf("Ping plugin: %s", status))
			}
			if cfg.Plugins.EnableNameDay != newCfg.Plugins.EnableNameDay {
				status := "❌ KIKAPCSOLVA"
				if newCfg.Plugins.EnableNameDay {
					status = "✅ BEKAPCSOLVA"
				}
				changes = append(changes, fmt.Sprintf("NameDay plugin: %s", status))
			}
			if cfg.Plugins.EnableXP != newCfg.Plugins.EnableXP {
				status := "❌ KIKAPCSOLVA"
				if newCfg.Plugins.EnableXP {
					status = "✅ BEKAPCSOLVA"
				}
				changes = append(changes, fmt.Sprintf("XP plugin: %s", status))
			}
			if cfg.Plugins.EnableChatGPT != newCfg.Plugins.EnableChatGPT {
				status := "❌ KIKAPCSOLVA"
				if newCfg.Plugins.EnableChatGPT {
					status = "✅ BEKAPCSOLVA"
				}
				changes = append(changes, fmt.Sprintf("ChatGPT plugin: %s", status))
			}
			if cfg.ConsoleChannel != newCfg.ConsoleChannel {
				changes = append(changes, fmt.Sprintf("ConsoleChannel: %s → %s", cfg.ConsoleChannel, newCfg.ConsoleChannel))
			}
			log.Printf("✅ Konfiguráció újratöltve: YnMConfig/ynm.yaml")
			if len(changes) == 0 {
				log.Printf("🔧 Nincs változás az előző config-hoz képest")
				return fmt.Errorf("📋 Config validálva - nincs változás")
			} else {
				log.Printf("🔧 Észlelt változások:")
				for _, change := range changes {
					log.Printf("   - %s", change)
				}
				changeMsg := fmt.Sprintf("📋 %d változás észlelve: ", len(changes))
				for i, change := range changes {
					if i < 3 { // Max 3 változást mutatunk IRC-en
						if i > 0 {
							changeMsg += ", "
						}
						changeMsg += change
					}
				}
				if len(changes) > 3 {
					changeMsg += fmt.Sprintf(" (+%d további)", len(changes)-3)
				}
				changeMsg += " ⚠️ Alkalmazáshoz: !reload szükséges"

				return fmt.Errorf("%s", changeMsg)
			}
		})
		pm.manager.Register(controlPlugin)
		//log.Printf("✅ Control plugin regisztrálva")
	}

	//================YnM Moduls =============

	// Közös Jellyfin API kliens a media moduloknak. Korábban a modulok
	// közvetlenül a Jellyfin SQLite adatbázisát olvasták (jellyfin_db_path),
	// de a bot és a Jellyfin külön konténerben fut, így az a fájl nem
	// elérhető. A cím és token a configból jön (jellyfin_url/jellyfin_token,
	// vagy a media_activity szekció értékei).
	jellyfinURL, jellyfinToken := cfg.JellyfinAPI()
	jellyfinClient := media.NewJellyfinClient(jellyfinURL, jellyfinToken)

	// ========== MEDIA Upload PLUGIN ==========
	mediaUploadBootEnabled := cfg.Plugins.EnableMediaUpload
	mediaUploadFirstStart := true
	pm.registerHot("enable_media_upload", cfg.Plugins.EnableMediaUpload, func() (*hotInstance, error) {
		var mediaUploadPlugin *media.MediaUploadPlugin
		if cfg.Plugins.EnableDiscord {
			mediaUploadPlugin = media.NewMediaUploadPluginWithDiscord(bot, cfg, discordAdapter)
		} else {
			mediaUploadPlugin = media.NewMediaUploadPlugin(bot, cfg)
		}
		return &hotInstance{plugins: []Plugin{mediaUploadPlugin}, start: func() error {
			// Bootkori indulás: watermark marad (catch-up). Hot
			// bekapcsolás: baseline, áthelyezett film nem árad ki.
			baseline := !(mediaUploadFirstStart && mediaUploadBootEnabled)
			mediaUploadFirstStart = false
			return mediaUploadPlugin.StartWithBaseline(baseline)
		}, stop: mediaUploadPlugin.Stop}, nil
	})
	// ========== MEDIA AJÁNLAT PLUGIN ==========

	pm.registerHot("enable_media_ajanlat", cfg.Plugins.EnableMediaAjanlat, func() (*hotInstance, error) {
		//log.Printf("🔍 Media Ajánlat plugin inicializálása...")

		var mediaPlugin *media.MediaAjanlatPlugin

		// Ha van Discord adapter, használjuk a Discord-támogató konstruktort
		if discordAdapter != nil {
			mediaPlugin = media.NewMediaAjanlatPluginWithDiscord(
				bot,
				ynmAdminPlugin,
				jellyfinClient,
				cfg.MediaAjanlat.Channel,
				cfg.MediaAjanlat.Time,
				discordAdapter,
			)
			//log.Printf("✅ Media ajánlat plugin regisztrálva (Discord támogatással)")
		} else {
			// Eredeti IRC-only verzió
			mediaPlugin = media.NewMediaAjanlatPlugin(
				bot,
				jellyfinClient,
				cfg.MediaAjanlat.Channel,
				cfg.MediaAjanlat.Time,
			)
			//log.Printf("✅ Media ajánlat plugin regisztrálva (csak IRC)")
		}

		return &hotInstance{plugins: []Plugin{mediaPlugin}}, nil
	})

	pm.registerHot("enable_jellyfin_info", cfg.Plugins.EnableJellyfinInfo && jellyfinClient.Configured(), func() (*hotInstance, error) {
		if !jellyfinClient.Configured() {
			return nil, fmt.Errorf("Jellyfin API cím/token nincs megadva (jellyfin_url/jellyfin_token)")
		}
		return &hotInstance{plugins: []Plugin{media.NewJellyfinInfoPlugin(bot, jellyfinClient, ynmAdminPlugin)}}, nil
	})
	if false && cfg.Plugins.EnableJellyfinInfo && jellyfinClient.Configured() {
		jellyfinInfoPlugin := media.NewJellyfinInfoPlugin(bot, jellyfinClient, ynmAdminPlugin)
		pm.manager.Register(jellyfinInfoPlugin)
		//og.Printf("✅ Jellyfin info plugin regisztrálva")
	} else if cfg.Plugins.EnableJellyfinInfo {
		log.Printf("❌ Jellyfin API cím/token nincs megadva (jellyfin_url/jellyfin_token), info plugin kihagyva")
	}

	pm.registerHotOpts("enable_media_activity", cfg.Plugins.EnableMediaActivity && cfg.MediaActivity != nil && cfg.MediaActivity.Enabled, func() (*hotInstance, error) {
		mediaActivityPlugin := media.NewMediaActivityPlugin(bot, cfg.MediaActivity, jellyfinClient, ynmAdminPlugin, pm.adminDB)
		return &hotInstance{plugins: []Plugin{mediaActivityPlugin}, start: func() error {
			mediaActivityPlugin.Start()
			media.StartJellyfishReporter(cfg.MediaActivity, bot.SendMessage)
			return nil
		}, stop: func() {
			mediaActivityPlugin.Stop()
			media.StopJellyfishReporter(cfg.MediaActivity)
		}}, nil
	}, nil, nil, func() bool {
		return cfg.Plugins.EnableMediaActivity && cfg.MediaActivity != nil && cfg.MediaActivity.Enabled
	})

	pm.registerHot("enable_movie", cfg.Plugins.EnableMovie, func() (*hotInstance, error) {
		moviePlugin := media.NewMoviePlugin(bot, ynmAdminPlugin, jellyfinClient, cfg.MovieDBPath,
			cfg.MovieRequestsChannel, cfg.MoviePlugin.PostTime, cfg.MoviePlugin.PostChan, cfg.MoviePlugin.PostNick)
		moviePlugin.SetArrAutoConfig(media.ArrAutoConfig{Enabled: cfg.Arr.Enabled, SeerrURL: cfg.Arr.SeerrURL, SeerrAPIKey: cfg.Arr.SeerrAPIKey, RadarrURL: cfg.Arr.RadarrURL, RadarrAPIKey: cfg.Arr.RadarrAPIKey, ProfileID: cfg.Arr.ProfileID})
		return &hotInstance{plugins: []Plugin{moviePlugin}, stop: func() { _ = moviePlugin.Close() }}, nil
	})

	pm.registerHot("enable_movie_request", cfg.Plugins.EnableMovieRequest, func() (*hotInstance, error) {
		movieRequestPlugin := media.NewMovieRequestPlugin(bot, ynmAdminPlugin, cfg.MovieDBPath)
		if movieRequestPlugin == nil {
			return nil, fmt.Errorf("NewMovieRequestPlugin nem tölthető be")
		}
		return &hotInstance{plugins: []Plugin{movieRequestPlugin}, stop: func() { _ = movieRequestPlugin.Close() }}, nil
	})

	pm.registerHot("enable_movie_completion", cfg.Plugins.EnableMovieCompletion, func() (*hotInstance, error) {
		movieCompletionPlugin := media.NewMovieCompletionPlugin(bot, ynmAdminPlugin, cfg.MovieDBPath)
		if movieCompletionPlugin == nil {
			return nil, fmt.Errorf("NewMovieCompletionPlugin nem tölthető be")
		}
		return &hotInstance{plugins: []Plugin{movieCompletionPlugin}, stop: func() { _ = movieCompletionPlugin.Close() }}, nil
	})

	pm.registerHot("enable_movie_deletion", cfg.Plugins.EnableMovieDeletion, func() (*hotInstance, error) {
		movieDeletionPlugin := media.NewMovieDeletionPlugin(bot, ynmAdminPlugin, cfg.MovieDBPath)
		if movieDeletionPlugin == nil {
			return nil, fmt.Errorf("NewMovieDeletionPlugin nem tölthető be")
		}
		return &hotInstance{plugins: []Plugin{movieDeletionPlugin}, stop: func() { _ = movieDeletionPlugin.Close() }}, nil
	})

	// ============== DEBUG PLUGIN ===============
	if cfg.Plugins.EnableDebug {
		YnMDebug.Channel = cfg.DebugChannel // a configból vesszük a csatornát
		if YnMDebug.Channel == "" {
			YnMDebug.Channel = "#ynm-debug"
		}
		YnMDebug.SendRawFunc = bot.SendRaw // a bot tényleges SendRaw függvénye
		// Debug/hiba naplósorok a debug csatornára, flood védelemmel
		debugChanPlugin := ynm.NewDebugChanPlugin(bot, YnMDebug.Channel)
		pm.manager.Register(debugChanPlugin)
		debugChanPlugin.Start()
	} else {
		YnMDebug.SendRawFunc = nil
	}

	log.Printf("✅ All plugin register successfully")
	return nil
}

// HandleMessage dispatches one message to the plugins. For commands it
// captures anything a plugin sends directly to the requesting nick or
// channel (SendMessage/SendNotice/raw PRIVMSG) and folds it into the
// returned response, so the dispatcher can deliver every line through
// the originating bot in the user's reply mode. Delayed plugin output
// after the dispatch is forwarded through msg.ReplyFunc for a short
// window instead of leaking out on the main connection.
func (pm *PluginManager) HandleMessage(msg YnMIrC.Message) string {
	pm.dispatchMu.Lock()
	defer pm.dispatchMu.Unlock()

	// Owner-only !msg and the IRC form !join #channel are handled
	// here, once, before the plugin chain: no plugin may also
	// handle them, and the outgoing private message must not be
	// captured by the reply route below.
	if strings.HasPrefix(strings.TrimSpace(msg.Text), "!") {
		if response, handled := pm.interceptOwnerCommand(msg); handled {
			return response
		}
	}

	if !msg.IsCommand || pm.client == nil {
		return pm.manager.HandleMessage(msg)
	}
	msg.ReplyMode = YnMIrC.ReplyModeOrDefault(msg.ReplyMode)

	var mu sync.Mutex
	collecting := true
	var captured []string
	var handle *YnMIrC.ReplyRouteHandle
	handler := func(target, text string, notice bool) bool {
		mu.Lock()
		if collecting {
			captured = append(captured, text)
			mu.Unlock()
			return true
		}
		mu.Unlock()
		if msg.ReplyFunc != nil && msg.ReplyFunc(text) {
			if handle != nil {
				handle.Extend(20 * time.Second)
			}
			return true
		}
		return false
	}
	handle = pm.client.RegisterReplyRoute(
		[]string{msg.Nick, msg.Channel}, 5*time.Minute, handler)

	response := pm.manager.HandleMessage(msg)

	mu.Lock()
	collecting = false
	lines := append([]string{}, captured...)
	mu.Unlock()
	// Keep routing delayed lines (async plugin output) briefly.
	handle.Extend(20 * time.Second)

	if response != "" {
		lines = append(lines, response)
	}
	return strings.Join(lines, "\n")
}

func (pm *PluginManager) HandleDiscordMessage(msg discord.MessageInterface) string {
	text := msg.GetText()
	if canon, ok := command.Normalize(text, []string{pm.BotNick()}, func(cmd string) bool {
		_, known := YnMCmd.CommandMinLevel(cmd)
		return known
	}); ok {
		text = canon
	}
	ynmMsg := YnMIrC.Message{
		Nick:    msg.GetNick(),
		Channel: msg.GetChannel(),
		Text:    text,
	}

	return pm.HandleMessage(ynmMsg)
}

// DispatchTransportMessage runs a WhatsApp-origin message through
// the same dispatch + denial gate as main IRC traffic.
func (pm *PluginManager) DispatchTransportMessage(msg YnMIrC.Message) string {
	response, _ := pm.HandleMainMessage(msg)
	return response
}

// SendIRC relays a WhatsApp message into IRC without looping it
// back to WhatsApp through the outgoing hook.
func (pm *PluginManager) SendIRC(channel, text string) {
	if pm.client != nil {
		pm.client.SendMessageDirectNoRelay(channel, text)
	}
}

func (pm *PluginManager) IRCConnected() bool {
	return pm.client != nil && pm.client.IsConnected()
}

// KnownCommand implements telegram.Dispatcher.
func (pm *PluginManager) KnownCommand(cmd string) bool {
	_, known := YnMCmd.CommandMinLevel(cmd)
	return known
}

// LinkTelegramUser implements telegram.Dispatcher.
func (pm *PluginManager) LinkTelegramUser(nick, hostmask, createRole string) error {
	if pm.adminDB == nil {
		return fmt.Errorf("adatbázis nem elérhető")
	}
	return pm.adminDB.LinkTelegramUser(nick, hostmask, createRole)
}

// UserRole implements whatsapp.Dispatcher (role lookup for !add and
// the IRC relay prefix).
func (pm *PluginManager) UserRole(nick, hostmask, channel string) string {
	if pm.adminDB == nil {
		return ""
	}
	return YnMModule.GetUserRoleWithFallbackDB(pm.adminDB, nick, hostmask, channel)
}

// UpsertWhatsAppUser implements whatsapp.Dispatcher (!add).
func (pm *PluginManager) UpsertWhatsAppUser(nick, hostmask, role, addedBy string) (string, error) {
	if pm.adminDB == nil {
		return "", fmt.Errorf("adatbázis nem elérhető")
	}
	return pm.adminDB.UpsertWhatsAppUser(nick, hostmask, role, addedBy)
}

// RemoveWhatsAppUser implements whatsapp.Dispatcher (!add del).
func (pm *PluginManager) RemoveWhatsAppUser(nick, hostmask string) error {
	if pm.adminDB == nil {
		return fmt.Errorf("adatbázis nem elérhető")
	}
	return pm.adminDB.RemoveWhatsAppUser(nick, hostmask)
}

// UpsertHostUser implements whatsapp.Dispatcher (!add on IRC).
func (pm *PluginManager) UpsertHostUser(nick, hostmask, role, addedBy string) (string, error) {
	if pm.adminDB == nil {
		return "", fmt.Errorf("adatbázis nem elérhető")
	}
	return pm.adminDB.UpsertHostUser(nick, hostmask, role, addedBy)
}

// RemoveHostUser implements whatsapp.Dispatcher (!add del on IRC).
func (pm *PluginManager) RemoveHostUser(nick string) ([]string, error) {
	if pm.adminDB == nil {
		return nil, fmt.Errorf("adatbázis nem elérhető")
	}
	return pm.adminDB.RemoveHostUser(nick)
}

// ListHostUsers implements whatsapp.Dispatcher (!add list on IRC).
func (pm *PluginManager) ListHostUsers() ([]whatsapp.HostUser, error) {
	if pm.adminDB == nil {
		return nil, fmt.Errorf("adatbázis nem elérhető")
	}
	users, err := pm.adminDB.ListHostUsers()
	if err != nil {
		return nil, err
	}
	out := make([]whatsapp.HostUser, 0, len(users))
	for _, u := range users {
		out = append(out, whatsapp.HostUser{Nick: u.Nick, Role: u.Role, Hostmasks: u.Hostmasks})
	}
	return out, nil
}

func (pm *PluginManager) BotNick() string {
	if pm.client == nil {
		return ""
	}
	return pm.client.GetNick()
}

func (pm *PluginManager) Register(plugin Plugin) {
	pm.manager.Register(plugin)
}

func (pm *PluginManager) GetManager() *Manager {
	return pm.manager
}

func (pm *PluginManager) HandleTick(bot *YnMIrC.Client) {
	// Név nap és egyéb tick pluginok
	for _, plugin := range pm.manager.GetPlugins() {
		if tickablePlugin, ok := plugin.(interface{ OnTick() []ScheduledMessage }); ok {
			for _, msg := range tickablePlugin.OnTick() {
				bot.SendMessage(msg.Channel, msg.Text)
			}
		}
	}
}

// Shutdown idempotens: többszöri hívásra sem fut újra, és egy plugin
// Stop() pánikja (pl. close of closed channel) nem akadályozza meg a
// többi plugin leállítását. A startStopperek Stop()-ja csak egyszer fut:
// a shutdownPlugin ugyanazt a plugint nem állítja le még egyszer.
func (pm *PluginManager) Shutdown() {
	pm.shutdownOnce.Do(func() {
		pm.stopAllHot()
		stopped := make(map[interface{}]bool)
		stopOnce := func(plugin interface{}, stop func()) {
			if stopped[plugin] {
				return
			}
			stopped[plugin] = true
			defer func() {
				if r := recover(); r != nil {
					log.Printf("⚠️ Plugin leállítási hiba (folytatom): %T: %v", plugin, r)
				}
			}()
			stop()
		}
		for _, plugin := range pm.scheduledPlugins {
			p := plugin
			stopOnce(p, func() {
				p.Stop()
				log.Printf("🛑 %s leállítva", p.Name())
			})
		}
		pm.manager.mu.RLock()
		startStoppers := append([]StartStopper{}, pm.manager.startStoppers...)
		pm.manager.mu.RUnlock()
		for _, plugin := range startStoppers {
			p := plugin
			stopOnce(p, p.Stop)
		}
		for _, plugin := range pm.manager.GetPlugins() {
			p := plugin
			func() {
				defer func() {
					if r := recover(); r != nil {
						log.Printf("⚠️ Plugin cleanup hiba (folytatom): %T: %v", p, r)
					}
				}()
				pm.shutdownPlugin(p, stopped[p])
			}()
		}
	})
}

func (pm *PluginManager) shutdownPlugin(plugin interface{}, alreadyStopped bool) {
	switch p := plugin.(type) {
	// ============== YnM Admin Plugin ==============
	case *owner.YnmAdminPlugin:
		if p.GetDB() != nil {
			p.GetDB().Close()
		}
		log.Printf("🛑 YnM Admin plugin leállítva")

	// ============== YnM Plugins ==============

	case *ynm.ServiceManager:
		// Nincs specifikus cleanup, csak logolás
		log.Printf("🛑 Service plugin leállítva")

	case *ynm.PartylineConsole:
		p.Cleanup()
		log.Printf("🛑 Partyline Console plugin leállítva")

	case *ynm.NameDayPlugin:
		// Nincs specifikus cleanup, csak logolás
		log.Printf("🛑 Névnap plugin leállítva")

	case *ynm.OraPlugin:
		// Nincs specifikus cleanup, csak logolás
		log.Printf("🛑 Óra plugin leállítva")

	case *ynm.Fail2BanPlugin:
		// Nincs specifikus cleanup, csak logolás
		log.Printf("🛑 Fail2BanPlugin  leállítva")

	case *ynm.XPPlugin:
		if p.Manager != nil {
			p.Manager.Shutdown()
		}
		log.Printf("🛑 XP plugin leállítva")

	case *ynm.YouTubePlugin:
		// Nincs specifikus cleanup, csak logolás
		log.Printf("🛑 YouTube plugin leállítva")

	case *ynm.ViccPlugin:
		// Nincs specifikus cleanup, csak logolás
		log.Printf("🛑 Vicc plugin leállítva")

	case *ynm.SeenPlugin:
		// Nincs specifikus cleanup, csak logolás
		log.Printf("🛑 Seen plugin leállítva")

	case *ynm.ServiceMonitorPlugin:
		if !alreadyStopped {
			p.Stop()
		}
		log.Printf("🛑 Service Monitor plugin leállítva")

	case *ynm.DiskMonitorPlugin:
		if !alreadyStopped {
			p.Stop()
		}
		log.Printf("🛑 Disk Monitor plugin leállítva")

	case *ynm.KapuPlugin:
		if !alreadyStopped {
			p.Stop()
		}
		log.Printf("🛑 Kapu plugin leállítva")

	case *ynm.MailwatchPlugin:
		if !alreadyStopped {
			p.Stop()
		}
		log.Printf("🛑 Mailwatch plugin leállítva")

	case *ynm.ChatGPTPlugin:
		// Nincs specifikus cleanup, csak logolás
		log.Printf("🛑 ChatGPT plugin leállítva")

	case *ynm.LinkPlugin:
		// Nincs specifikus cleanup, csak logolás
		log.Printf("🛑 Link plugin leállítva")

	case *ynm.GitPlugin:
		if !alreadyStopped {
			p.Stop()
		}
		log.Printf("🛑 Git plugin leállítva")

	case *ynm.HoroszkopPlugin:
		// Nincs specifikus cleanup, csak logolás
		log.Printf("🛑 Horoszkóp plugin leállítva")

	case *ynm.QuotePlugin:
		// Nincs specifikus cleanup, csak logolás
		log.Printf("🛑 Quote plugin leállítva")

	case *ynm.ForumPlugin:
		// Nincs specifikus cleanup, csak logolás
		log.Printf("🛑 Forum plugin leállítva")

	case *ynm.HirekPlugin:
		// Nincs specifikus cleanup, csak logolás
		log.Printf("🛑 Hirek plugin leállítva")

	case *ynm.LearnPlugin:
		// Nincs specifikus cleanup, csak logolás
		log.Printf("🛑 Learn plugin leállítva")

	case *ynm.SmsPlugin:
		// Nincs specifikus cleanup, csak logolás
		log.Printf("🛑 SMS plugin leállítva")

	case *ynm.TorrentRSS:
		// Nincs specifikus cleanup, csak logolás
		log.Printf("🛑 Torrent RSS plugin leállítva")

	case *ynm.HunTorrentPlugin:
		// Nincs specifikus cleanup, csak logolás
		log.Printf("🛑 HunTorrent Chat plugin leállítva")

	case *ynm.BruteforceAttackPlugin:
		// Nincs specifikus cleanup, csak logolás
		log.Printf("🛑 BruteforceAttack plugin leállítva")

	case *ynm.IMDBPlugin:
		// Nincs specifikus cleanup, csak logolás
		log.Printf("🛑 IMDB plugin leállítva")

	case *ynm.WebhookPlugin:
		// Nincs specifikus cleanup, csak logolás
		log.Printf("🛑 Webhook plugin leállítva")

	case *ynm.ExternalTriggerPlugin:
		// Nincs specifikus cleanup, csak logolás
		log.Printf("🛑 Webhook plugin leállítva")

	case *ynmapi.YnMApiPlugin:
		// Nincs specifikus cleanup, csak logolás
		log.Printf("🛑 YnMApi plugin leállítva")

	case *ynm.StatusPlugin:
		// Nincs specifikus cleanup, csak logolás
		log.Printf("🛑 Status plugin leállítva")

	case *ynm.WeatherPlugin:
		// Nincs specifikus cleanup, csak logolás
		log.Printf("🛑 Weather plugin leállítva")

	case *ynm.PingPlugin:
		// Nincs specifikus cleanup, csak logolás
		log.Printf("🛑 Ping plugin leállítva")

	case *ynm.SSHPlugin:
		// Nincs specifikus cleanup, csak logolás
		log.Printf("🛑 SSH plugin leállítva")

	case *ynm.NmapPlugin:
		// Nincs specifikus cleanup, csak logolás
		log.Printf("🛑 Nmap plugin leállítva")

	case *ynm.IPPlugin:
		// Nincs specifikus cleanup, csak logolás
		log.Printf("🛑 IP plugin leállítva")

	case *ynm.DNSPlugin:
		// Nincs specifikus cleanup, csak logolás
		log.Printf("🛑 DNS plugin leállítva")

	case *ynm.PingHostPlugin:
		// Nincs specifikus cleanup, csak logolás
		log.Printf("🛑 PingHost plugin leállítva")

	case *ynm.SzekelyhonPlugin:
		if !alreadyStopped {
			p.Stop()
		}
		log.Printf("🛑 Székelyhon plugin leállítva")

	// ============== YnM Command Plugins ==============
	case *YnMCmd.UnifiedUpdatePlugin:
		// Nincs specifikus cleanup, csak logolás
		log.Printf("🛑 UnifiedUpdate plugin leállítva")

	case *YnMCmd.UptimePlugin:
		// Nincs specifikus cleanup, csak logolás
		log.Printf("🛑 Uptime plugin leállítva")

	case *YnMCmd.TopicUpdaterPlugin:
		// Nincs specifikus cleanup, csak logolás
		log.Printf("🛑 Topic Updater plugin leállítva")
	case *YnMCmd.CyclePlugin:
		// Nincs specifikus cleanup, csak logolás
		log.Printf("🛑 Cycle plugin leállítva")
	case *YnMCmd.ControlPlugin:
		// Nincs specifikus cleanup, csak logolás
		log.Printf("🛑 Control plugin leállítva")

	// ============== Media Plugins ==============
	case *media.MediaUploadPlugin:
		if !alreadyStopped {
			p.Stop()
		}
		log.Printf("🛑 Media upload plugin leállítva")

	case *media.MediaAjanlatPlugin:
		// Nincs specifikus cleanup, csak logolás
		log.Printf("🛑 Media ajánlat plugin leállítva")

	case *media.JellyfinInfoPlugin:
		// Nincs specifikus cleanup, csak logolás
		log.Printf("🛑 Jellyfin info plugin leállítva")

	case *media.MediaActivityPlugin:
		if !alreadyStopped {
			p.Stop()
		}
		log.Printf("🛑 Media activity plugin leállítva")

	case *media.MoviePlugin:
		p.Close()
		log.Printf("🛑 Movie plugin leállítva")

	case *media.MovieRequestPlugin:
		p.Close()
		log.Printf("🛑 Movie request plugin leállítva")

	case *media.MovieCompletionPlugin:
		p.Close()
		log.Printf("🛑 Movie completion plugin leállítva")

	case *media.MovieDeletionPlugin:
		p.Close()
		log.Printf("🛑 Movie deletion plugin leállítva")
		// ==============Discord =================

	case *discord.DiscordPlugin:
		p.Close()
		log.Printf("🛑 Discord plugin leállítva")

	case *whatsapp.Plugin:
		p.Stop()
		log.Printf("🛑 WhatsApp plugin leállítva")

	case *telegram.Plugin:
		p.Stop()
		log.Printf("🛑 Telegram plugin leállítva")

	// ============== CTCP Plugin ==============
	case *CTCPPlugin:
		// Nincs specifikus cleanup, csak logolás
		log.Printf("🛑 CTCP plugin leállítva")

	// ============== Generic Plugin with Stopper Interface ==============
	default:
		// Ha a plugin implementálja a Stopper interface-t
		if stopper, ok := plugin.(interface{ Stop() }); ok && !alreadyStopped {
			stopper.Stop()
			log.Printf("🛑 Ismeretlen plugin leállítva (Stop() hívással)")
		} else if closer, ok := plugin.(interface{ Close() }); ok {
			closer.Close()
			log.Printf("🛑 Ismeretlen plugin leállítva (Close() hívással)")
		} else {
			log.Printf("🛑 Ismeretlen plugin típus leállítva (tisztítás nélkül): %T", plugin)
		}
	}
}
