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

package YnMConfig

import (
	"fmt"
	"gopkg.in/yaml.v3"
	"io/ioutil"
	"os"
	"strings"
	"time"
)

type Config struct {
	Server         string   `yaml:"Server"`
	Port           string   `yaml:"Port"`
	NickName       string   `yaml:"NickName"`
	UserName       string   `yaml:"UserName"`
	RealName       string   `yaml:"RealName"`
	Channels       []string `yaml:"Channels"`
	ConsoleChannel string   `yaml:"Console"`
	// ConsoleChannelAlias: console_channel kulcs is elfogadott (Console az elsődleges).
	ConsoleChannelAlias   string        `yaml:"console_channel"`
	ConsoleKey            string        `yaml:"ConsoleKey"`
	LogDir                string        `yaml:"LogDir"`
	DataDir               string        `yaml:"data_dir"`
	ReconnectOnDisconnect time.Duration `yaml:"ReconOnDiscon"`
	PingCommandCooldown   string        `yaml:"Ping"`
	Admins                []string      `yaml:"admins"`
	// DefaultLanguage: közös bot-alapnyelv (hu|ro|en), panel/API szinkronizálja.
	// Hiányzó/érvénytelen értéknél angol az alap.
	DefaultLanguage string `yaml:"default_language"`
	// WhatsAppConfigPath: private WhatsApp module config (phone
	// numbers, group JIDs, identities). Gitignored, mode 0600.
	// Empty = YnMConfig/whatsapp.yaml.
	WhatsAppConfigPath string `yaml:"whatsapp_config_path"`
	Version            string
	ServerPassword     string        `yaml:"server_password"`
	Console            ConsoleConfig `yaml:"console"`

	// NickServ beállítások
	NickservBotnick      string `yaml:"NickservBotnick"`
	NickservNick         string `yaml:"NickservNick"`
	NickservPass         string `yaml:"NickservPass"`
	NickServLogin        bool   `yaml:"NickServLogin"`
	AutoJoinWithoutLogin bool   `yaml:"AutoJoinWithoutLogin"`

	// Undernet
	Undernet            UndernetConfig `yaml:"Undernet"`
	TopicUpdateInterval string         `yaml:"shell_topic_update"`
	// WebURL: console topic "Web:" linkje, YAML-ban állítható (saját domain).
	// Üres/érvénytelen esetén DefaultWebURL. Verzió/uptime nem állítható.
	WebURL             string   `yaml:"WebURL"`
	TopicOtherChannels []string `yaml:"shell_topic_channels"`

	// 🔐 SASL mezők:
	UseSASL  bool   `yaml:"SASL"`
	SASLUser string `yaml:"SASLUser"`
	SASLPass string `yaml:"SASLPass"`

	// 🔒 TLS kapcsolathoz
	UseTLS        bool   `yaml:"TLS"`
	TLSCert       string `yaml:"TLSCert"`
	TLSKey        string `yaml:"TLSKey"`
	TLSPort       string `yaml:"TLSPort"`
	TLSServerName string `yaml:"TLSServerName"` // tanúsítvány neve, ha a Server IP-cím

	// Névnap plugin
	NevnapChannels []string `yaml:"NevnapChannels"`
	NevnapReggel   string   `yaml:"NevnapReggel"`
	NevnapEste     string   `yaml:"NevnapEste"`

	// Székelyhon
	SzekelyhonChannels  []string `yaml:"SzekelyhonChannels"`
	SzekelyhonInterval  string   `yaml:"SzekelyhonInterval"`
	SzekelyhonStartHour int      `yaml:"SzekelyhonStartHour"`
	SzekelyhonEndHour   int      `yaml:"SzekelyhonEndHour"`

	// Viccek
	JokeChannels []string `yaml:"JokeChannels"`
	JokeSendTime string   `yaml:"JokeSendTime"`

	// Jellyfin API elérhetőség a media modulokhoz (közös szint).
	// Ha itt üres, a media_activity szekció jellyfin_url/jellyfin_token
	// értékei érvényesek (visszafelé kompatibilitás, lásd JellyfinAPI()).
	JellyfinURL   string `yaml:"jellyfin_url"`
	JellyfinToken string `yaml:"jellyfin_token"`

	// Movie plugin configuration
	// JellyfinDBPath elavult: a media modulok már nem olvassák közvetlenül
	// a Jellyfin adatbázisát, hanem az API-t használják. A mező csak azért
	// maradt, hogy a régi configok ne törjenek el.
	JellyfinDBPath       string             `yaml:"jellyfin_db_path"`
	MovieDBPath          string             `yaml:"movie_db_path"`
	MovieRequestsChannel string             `yaml:"movie_requests_channel"`
	MoviePlugin          MoviePluginConfig  `yaml:"movie_plugin"`
	MediaAjanlat         MediaAjanlatConfig `yaml:"media_ajanlat"`

	MediaUpload struct {
		Enabled         bool     `yaml:"enabled"`
		IntervalMinutes int      `yaml:"interval_minutes"`
		Channels        []string `yaml:"channels"`
		JellyfinDB      string   `yaml:"jellyfin_db"` // elavult, API-t használunk helyette
		SentDatesFile   string   `yaml:"sent_dates_file"`
	} `yaml:"media_upload"`

	// Ora Reminder
	OraChan      []string `yaml:"orachan"`
	OraDatesFile string   `yaml:"ora_dates_file"`
	OraDBFile    string   `yaml:"ora_db_file"`

	MediaActivity           *MediaActivityConfig `yaml:"media_activity"`
	Weather                 WeatherConfig        `yaml:"weather"`
	SeenDBPath              string               `yaml:"seen_db"`
	SearchNotificationDelay time.Duration        `yaml:"search_notification_delay"`
	SmsDBPath               string               `yaml:"SmsDBPath"`

	// ChatGPT
	OpenAI  OpenAIConfig `yaml:"openai"`
	Plugins PluginConfig `yaml:"Plugins"`

	// YouTube plugin
	YtApi      string   `yaml:"YtApi"`
	YtChannels []string `yaml:"YtChannels"`

	//GIT plugin
	GitPlugin GitPluginConfig `yaml:"GitPlugin"`
	//OnThisDay plugin
	OnThisDayPlugin OnThisDayPluginConfig `yaml:"OnThisDayPlugin"`
	//Quote plugin
	QuotePlugin QuotePluginConfig `yaml:"QuotePlugin"`
	// Update notification settings
	UpdateCheck struct {
		Enabled        bool          `yaml:"enabled"`
		CheckInterval  time.Duration `yaml:"check_interval"`
		NotifyInterval time.Duration `yaml:"notify_interval"`
		AutoUpgrade    *bool         `yaml:"auto_upgrade"`
	} `yaml:"update_check"`
	//Hun Chat
	HunTorrentChat HunTorrentConfig `yaml:"huntorrent_chat"`
	DebugChannel   string           `yaml:"debug_channel"`
	//SMTP
	SMTP SMTPConfig `yaml:"smtp"`
	//Fail2BanConfig
	Fail2Ban Fail2BanConfig `yaml:"Fail2Ban"`

	// 🎮 ÚJ: Discord beállítások
	Discord struct {
		Enabled  bool     `yaml:"enabled"`
		Token    string   `yaml:"token"`
		Channels []string `yaml:"channels"`
	} `yaml:"discord"`

	BruteforceAttack struct {
		LogPath  string   `yaml:"log_path"`
		Channels []string `yaml:"channels"`
	} `yaml:"bruteforce_attack_plugin"`

	ResourceMonitor *ResourceMonitorConfig `yaml:"resource_monitor"`

	// Join Plugin
	JoinMessageChannels []string `yaml:"joinmessage_channels"`
	// JoinMessageDetailedChannels: ezekbe a szobákba megy a részletes
	// restart/join indok. Több szoba (vagy Discord csatorna-ID) is megadható.
	JoinMessageDetailedChannels []string `yaml:"joinmessage_detailed_channels"`
	// JoinMessageOnlineOnlyChannels: ezekbe csak "Online <idő>" megy,
	// a restart indoka nem. Több szoba is megadható.
	JoinMessageOnlineOnlyChannels []string      `yaml:"joinmessage_online_only_channels"`
	JoinMessageDiscordChannels    []string      `yaml:"joinmessage_discord_channels"`
	JoinMessageText               string        `yaml:"joinmessage_text"`
	JoinMessageDelay              time.Duration `yaml:"joinmessage_delay"`
	ShutdownMessageText           string        `yaml:"shutdownmessage_text"`

	// LegszebbNotak
	LatestMusicChannels   []string `yaml:"latest_music_channels"`
	LatestMusicInterval   string   `yaml:"latest_music_interval"`
	LatestMusicDailyLimit int      `yaml:"latest_music_daily_limit"`
	// Telegram automatikus posztolás
	Telegram TelegramConfig `yaml:"telegram"`
	// Facebook konfiguráció
	FacebookEnabled    bool                 `yaml:"facebook_enabled"`
	FacebookScriptPath string               `yaml:"facebook_script_path"`
	Mp3Scanner         Mp3ScannerConfig     `yaml:"Mp3Scanner"`
	CopyrightWatch     CopyrightWatchConfig `yaml:"copyright_watch"`
	Transmission       TransmissionConfig   `yaml:"transmission"`
	Arr                ArrConfig            `yaml:"arr"`
	BotManager         struct {
		ConfigPath string `yaml:"config_path"`
	} `yaml:"botmanager"`

	//Alexa
	AlexaNodeRed string `yaml:"alexa_nodered_url"`

	// Home Assistant (!otthon plugin). Token: HA -> Profil -> Biztonság ->
	// Hosszú élettartamú hozzáférési token. Alapból üres.
	HAURL   string `yaml:"ha_url"`
	HAToken string `yaml:"ha_token"`

	// Időjárás-riasztás küszöbök Csíkszeredára (0 = alapérték).
	// Hangüzenet átírás (WhatsApp bridge -> bot /transcribe -> OpenRouter).
	// Alapból kikapcsolva; shared_secret mindkét configba ugyanaz kell.
	Transcribe struct {
		Enabled      bool   `yaml:"enabled"`
		SharedSecret string `yaml:"shared_secret"`
		Model        string `yaml:"model"`
		Language     string `yaml:"language"`
	} `yaml:"transcribe"`

	IdojarasRiasztas struct {
		FagyC   float64 `yaml:"fagy_c"`
		SzelKmh float64 `yaml:"szel_kmh"`
		HoCm    float64 `yaml:"ho_cm"`
		EsoMm   float64 `yaml:"eso_mm"`
	} `yaml:"idojaras_riasztas"`
}

type PluginConfig struct {
	// Core plugins
	EnablePing             bool `yaml:"enable_ping"`
	EnableNameDay          bool `yaml:"enable_nameday"`
	EnableOra              bool `yaml:"enable_ora"`
	EnableHuntorrent       bool `yaml:"enable_huntorrent"`
	EnableHoroscope        bool `yaml:"enable_horoscope"`
	EnableAutoVoice        bool `yaml:"enable_autovoice"`
	EnableWeather          bool `yaml:"enable_weather"`
	EnableSeen             bool `yaml:"enable_seen"`
	EnableSms              bool `yaml:"enable_sms"`
	EnableAlexa            bool `yaml:"enable_alexa"`
	EnableStatus           bool `yaml:"enable_status"`
	EnableVicc             bool `yaml:"enable_vicc"`
	EnableXP               bool `yaml:"enable_xp"`
	EnableMonitor          bool `yaml:"enable_monitor"`
	EnableLink             bool `yaml:"enable_link"`
	EnableForum            bool `yaml:"enable_forum"`
	EnableHirek            bool `yaml:"enable_hirek"`
	EnableBruteforceAttack bool `yaml:"enable_bruteforce"`
	EnableResourceMonitor  bool `yaml:"enable_resource_monitor"`
	EnableDiskMonitor      bool `yaml:"enable_disk_monitor"`
	EnableKapu             bool `yaml:"enable_kapu"`
	EnableMailwatch        bool `yaml:"enable_mailwatch"`
	EnableWebhook          bool `yaml:"enable_webhook"`
	EnableExternalTrigger  bool `yaml:"enable_ExTrigger"`
	EnableYnMApi           bool `yaml:"enable_ynmapi"`
	EnableServiceManager   bool `yaml:"enable_service_m"`
	EnableFail2Ban         bool `yaml:"enable_fail2ban"`
	EnableDiscord          bool `yaml:"enable_discord"`

	// Media plugins
	EnableMovie           bool `yaml:"enable_movie"`
	EnableMovieRequest    bool `yaml:"enable_movie_request"`
	EnableMovieCompletion bool `yaml:"enable_movie_completion"`
	EnableMovieDeletion   bool `yaml:"enable_movie_deletion"`
	EnableMediaUpload     bool `yaml:"enable_media_upload"`
	EnableMediaAjanlat    bool `yaml:"enable_media_ajanlat"`
	EnableJoke            bool `yaml:"enable_joke"`
	EnableJellyfinInfo    bool `yaml:"enable_jellyfin_info"`
	EnableMediaActivity   bool `yaml:"enable_media_activity"`

	// Scheduled plugins
	EnableSzekelyhon bool `yaml:"enable_szekelyhon"`

	// YnM plugins (existing)
	EnableGit                bool `yaml:"enable_git"`
	EnableOnthisDay          bool `yaml:"enableOnthisDay"`
	EnableQuote              bool `yaml:"enable_quote"`
	EnableImdb               bool `yaml:"enable_imdb"`
	EnableMail               bool `yaml:"enable_mail"`
	EnableXes0               bool `yaml:"enable_xes0"`
	EnableSsh                bool `yaml:"enable_ssh"`
	EnableNmap               bool `yaml:"enable_nmap"`
	EnableDns                bool `yaml:"enable_dns"`
	EnableChatGPT            bool `yaml:"enable_chatgpt"`
	EnableIp                 bool `yaml:"enable_ip"`
	EnablePingHost           bool `yaml:"enable_pinghost"`
	EnableUptime             bool `yaml:"enable_uptime"`
	EnableLearn              bool `yaml:"enable_learn"`
	EnableYouTube            bool `yaml:"enable_yt"`
	EnableDebug              bool `yaml:"enable_debug"`
	EnableControl            bool `yaml:"enable_control"`
	EnableUnifiedUpdate      bool `yaml:"enable_update"`
	EnableCTCP               bool `yaml:"enable_ctcp"`
	EnableBotManager         bool `yaml:"enable_botmanager"`
	EnableHelp               bool `yaml:"enable_help"`
	EnableTopicUpdater       bool `yaml:"enable_autotopic"`
	EnableJoinMessage        bool `yaml:"enable_joinmessage"`
	EnableJoinMessageDiscord bool `yaml:"enable_joinmessage_discord"`
	EnableLatestMusic        bool `yaml:"enable_latest_music"`
	EnableTelegram           bool `yaml:"enable_telegram"`
	EnableMp3Scanner         bool `yaml:"enable_mp3scanner"`
	EnableCopyrightWatch     bool `yaml:"enable_copyright_watch"`
	EnableTransmission       bool `yaml:"enable_transmission"`
	EnableWeeklyReport       bool `yaml:"enable_weeklyreport"`
	EnableLista              bool `yaml:"enable_lista"`
	EnableEmlekezteto        bool `yaml:"enable_emlekezteto"`
	EnableOtthon             bool `yaml:"enable_otthon"`
	EnableIdojarasRiasztas   bool `yaml:"enable_idojaras_riasztas"`
	EnableSzavazas           bool `yaml:"enable_szavazas"`
	EnableFordit             bool `yaml:"enable_fordit"`
	EnableNota               bool `yaml:"enable_nota"`
	EnableSzamla             bool `yaml:"enable_szamla"`
	EnableWhatsApp           bool `yaml:"enable_whatsapp"`
	EnableAIProviders        bool `yaml:"enable_ai_providers"`
	EnableFacebook           bool `yaml:"enable_facebook"`
	EnableModeration         bool `yaml:"enable_moderation"`
	EnableTamagotchi         bool `yaml:"enable_tamagotchi"`
}

type YnMApiConfig struct {
	YnM struct {
		Port        int    `yaml:"port"`
		WebsiteURL  string `yaml:"website_url"`
		MasterToken string `yaml:"master_token"`
		Routing     struct {
			BotPrefix string `yaml:"bot_prefix"`
		} `yaml:"routing"`

		AllowedOrigins []string `yaml:"allowed_origins"`

		Session struct {
			Lifetime        int `yaml:"lifetime"`
			CleanupInterval int `yaml:"cleanup_interval"`
		} `yaml:"session"`

		Password struct {
			ExpiryMinutes int            `yaml:"expiry_minutes"`
			ExpiryOptions map[int]string `yaml:"expiry_options"`
		} `yaml:"password"`

		RateLimit struct {
			Enabled           bool `yaml:"enabled"`
			RequestsPerMinute int  `yaml:"requests_per_minute"`
		} `yaml:"rate_limit"`
	} `yaml:"ynm"`
}

// JoinMessageRecipients a csatlakozási/restart bejelentés összes IRC
// címzettje: a joinmessage_channels, a részletes és a csak-Online listák
// egyesítése, duplikátumok nélkül (kis/nagybetűtől függetlenül).
func (c *Config) JoinMessageRecipients() []string {
	if c == nil {
		return nil
	}
	seen := make(map[string]bool)
	var out []string
	for _, list := range [][]string{c.JoinMessageChannels, c.JoinMessageDetailedChannels, c.JoinMessageOnlineOnlyChannels} {
		for _, ch := range list {
			ch = strings.TrimSpace(ch)
			if ch == "" {
				continue
			}
			key := strings.ToLower(ch)
			if seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, ch)
		}
	}
	return out
}

// IsJoinMessageDetailed megmondja, hogy az adott szoba/csatorna kapja-e a
// részletes restart/join indokot. Ha egyik lista sincs beállítva, a régi
// viselkedés marad (minden címzett részletes üzenetet kap). Ha bármelyik
// lista be van állítva, részletes indokot csak a
// joinmessage_detailed_channels szobái kapnak; minden más címzett csak
// "Online <idő>" üzenetet kap. A csak-Online lista erősebb: ha egy szoba
// mindkét listában szerepel, nem kap részletes indokot.
func (c *Config) IsJoinMessageDetailed(channel string) bool {
	if c == nil {
		return false
	}
	if len(c.JoinMessageDetailedChannels) == 0 && len(c.JoinMessageOnlineOnlyChannels) == 0 {
		return true
	}
	channel = strings.ToLower(strings.TrimSpace(channel))
	for _, ch := range c.JoinMessageOnlineOnlyChannels {
		if strings.ToLower(strings.TrimSpace(ch)) == channel {
			return false
		}
	}
	for _, ch := range c.JoinMessageDetailedChannels {
		if strings.ToLower(strings.TrimSpace(ch)) == channel {
			return true
		}
	}
	return false
}

func LoadYnMApiConfig(path string) (*YnMApiConfig, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	var cfg YnMApiConfig
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, err
	}

	// Set defaults
	if cfg.YnM.Port == 0 {
		cfg.YnM.Port = 5252
	}

	// ✅ Website URL default
	if cfg.YnM.WebsiteURL == "" {
		cfg.YnM.WebsiteURL = "https://ynm-go.ynm.hu"
	}

	// ✅ Routing defaults
	if cfg.YnM.Routing.BotPrefix == "" {
		cfg.YnM.Routing.BotPrefix = "/api"
	}

	// Normalize prefixes
	cfg.YnM.Routing.BotPrefix = normalizePrefix(cfg.YnM.Routing.BotPrefix)

	if cfg.YnM.Session.Lifetime == 0 {
		cfg.YnM.Session.Lifetime = 3600
	}
	if cfg.YnM.Session.CleanupInterval == 0 {
		cfg.YnM.Session.CleanupInterval = 300
	}
	if cfg.YnM.Password.ExpiryMinutes == 0 {
		cfg.YnM.Password.ExpiryMinutes = 60
	}

	// ✅ ExpiryOptions defaults
	if cfg.YnM.Password.ExpiryOptions == nil {
		cfg.YnM.Password.ExpiryOptions = map[int]string{
			30:     "30 perc",
			60:     "1 óra",
			180:    "3 óra",
			1440:   "24 óra",
			10080:  "1 hét",
			43200:  "1 hónap",
			525600: "1 év",
			0:      "Soha ne járjon le",
		}
	}

	if cfg.YnM.RateLimit.RequestsPerMinute == 0 {
		cfg.YnM.RateLimit.RequestsPerMinute = 60
	}

	// ✅ Debug info
	fmt.Printf("[CONFIG] Website URL: %s\n", cfg.YnM.WebsiteURL)
	fmt.Printf("[CONFIG] Login URL: %s/login\n", cfg.YnM.WebsiteURL)
	fmt.Printf("[CONFIG] Max Password Uses: 10")

	return &cfg, nil
}

func normalizePrefix(prefix string) string {
	if !strings.HasPrefix(prefix, "/") {
		prefix = "/" + prefix
	}
	return strings.TrimSuffix(prefix, "/")
}

type Mp3ScannerConfig struct {
	ScanDir        string   `yaml:"scan_dir"`
	LogFile        string   `yaml:"log_file"`
	TestLogFile    string   `yaml:"test_log_file"`
	ReportChan     []string `yaml:"report_chan"`
	FpcalcPath     string   `yaml:"fpcalc_path"`
	ScoreThreshold float64  `yaml:"score_threshold"`
	SupportedExt   []string `yaml:"supported_ext"`
	AcoustIDAPIKey string   `yaml:"acoustid_api_key"`
	// ÚJ: Automatikus szkennelés beállításai
	AutoScanEnabled bool   `yaml:"auto_scan_enabled"`
	ScanInterval    string `yaml:"scan_interval"` // pl: "24h", "168h" (1 hét), "12h"
	ScanTime        string `yaml:"scan_time"`     // pl: "02:00", "14:30"
	QuietMode       bool   `yaml:"quiet_mode"`    // ÚJ: Csak védett tartalom esetén jelzés
}

type CopyrightWatchConfig struct {
	WatchDir       string   `yaml:"watch_dir"`
	Channels       []string `yaml:"channels"`
	Interval       string   `yaml:"interval"`
	StateFile      string   `yaml:"state_file"`
	FpcalcPath     string   `yaml:"fpcalc_path"`
	ScoreThreshold float64  `yaml:"score_threshold"`
	SupportedExt   []string `yaml:"supported_ext"`
	AcoustIDAPIKey string   `yaml:"acoustid_api_key"`
}

type TransmissionConfig struct {
	RPCURL     string   `yaml:"rpc_url"`
	Username   string   `yaml:"username"`
	Password   string   `yaml:"password"`
	Channels   []string `yaml:"channels"`
	Interval   string   `yaml:"interval"`
	StateFile  string   `yaml:"state_file"`
	ResumeDir  string   `yaml:"resume_dir"`
	TorrentDir string   `yaml:"torrent_dir"`
	JSONFile   string   `yaml:"json_file"`
}

type TelegramConfig struct {
	Enabled     bool   `yaml:"enabled"`
	MinInterval string `yaml:"min_interval"`
	BotToken    string `yaml:"bot_token"`
	ChatID      string `yaml:"chat_id"`
	ChannelID   string `yaml:"channel_id"`
}

type ConsoleConfig struct {
	Enabled  bool   `yaml:"enabled"`
	Port     int    `yaml:"port"`
	Password string `yaml:"password"`
	BindAddr string `yaml:"bind_addr"`
}

type Fail2BanConfig struct {
	Log     string   `yaml:"log"`
	Channel []string `yaml:"channel"`
}

type ResourceMonitorConfig struct {
	Channels        []string `yaml:"channels"`
	Threshold       int      `yaml:"threshold"`
	IntervalSeconds int      `yaml:"interval_seconds"`
	AutoStart       bool     `yaml:"auto_start"`
}

type SMTPConfig struct {
	Host     string `yaml:"host"`
	Port     int    `yaml:"port"`
	User     string `yaml:"user"`
	Password string `yaml:"password"`
	TLS      string `yaml:"tls"`  // none | starttls | tls (üres = tls)
	From     string `yaml:"from"` // feladó (üres = user)
}

// RSS feed config struktúra
type TorrentConfig struct {
	Name          string   `yaml:"name"`
	Channels      []string `yaml:"channels"`
	RSSUrl        string   `yaml:"rss_url"`
	MaxItems      int      `yaml:"max_items"`
	StartHour     int      `yaml:"start_hour"`
	EndHour       int      `yaml:"end_hour"`
	CheckInterval int      `yaml:"check_interval"`
	Enabled       bool     `yaml:"enabled"`

	// Régi mezők kompatibilitásért
	URL       string `yaml:"url"`
	Cookie    string `yaml:"cookie"`
	UserAgent string `yaml:"user_agent"`
}

// hun CHAT
type HunTorrentConfig struct {
	Channels  []string `yaml:"channels"`
	URL       string   `yaml:"url"`
	Cookie    string   `yaml:"cookie"`
	UserAgent string   `yaml:"user_agent"`
}

type MoviePluginConfig struct {
	PostTime string   `yaml:"post_time"`
	PostChan []string `yaml:"post_chan"`
	PostNick string   `yaml:"post_nick"`
}

type MediaAjanlatConfig struct {
	Channel []string `yaml:"channel"`
	Time    string   `yaml:"time"` // formátum: "HH:MM"
}
type MediaConfig struct {
	YnMMedia map[string]string `yaml:"YnM_WebHook"`
}

type MediaUploadConfig struct {
	Enabled         bool     `yaml:"enabled"`
	Channels        []string `yaml:"channels"`
	IntervalMinutes int      `yaml:"interval_minutes"`
	JellyfinDB      string   `yaml:"jellyfin_db"` // elavult, API-t használunk helyette
	SentDatesFile   string   `yaml:"sent_dates_file"`
}

type MediaItem struct {
	Title          string      `json:"title"`
	Genres         string      `json:"genres"`
	Overview       string      `json:"overview"`
	RuntimeTicks   interface{} `json:"runtime_ticks"`
	ProductionYear int         `json:"production_year"`
	DateCreated    string      `json:"date_created"`
	Path           string      `json:"path"`
	MediaType      string      `json:"media_type"`
}

type RobotConfig struct {
	EhsegCsokkenesPerOra     float64 `yaml:"Ehseg"`
	BoldogsagCsokkenesPerOra float64 `yaml:"Boldogsag"`
	TisztasagCsokkenesPerOra float64 `yaml:"Tisztasag"`
	PercenkentSzamolasiAlap  float64 `yaml:"Szamolas"` // pl. 60 perc
	AlertChannel             string  `yaml:"TChan"`
}

type MediaActivityConfig struct {
	Enabled          bool   `yaml:"enabled"`
	JellyfinDBPath   string `yaml:"jellyfin_db_path"` // elavult, API-t használunk helyette
	JellyfinURL      string `yaml:"jellyfin_url"`
	JellyfinToken    string `yaml:"jellyfin_token"`
	CheckInterval    int    `yaml:"check_interval"`
	IRCChannel       string `yaml:"irc_channel"`
	SecondaryChannel string `yaml:"secondary_channel"`
	ReportChannel    string `yaml:"report_channel"`
	OnlineCooldown   int    `yaml:"online_cooldown"`
	BaseDataDir      string `yaml:"base_data_dir"`
	NotificationURL  string `yaml:"notification_url"`
	ReportMultiplier int    `json:"report_multiplier" yaml:"report_multiplier"`
	ReportOffset     int    `json:"report_offset"     yaml:"report_offset"`
	ReportTime       string `json:"report_time" yaml:"report_time"`   // formátum: "HH:MM", pl. "19:00"; ha üres → indítástól 24h
	RunOnStart       bool   `json:"run_on_start" yaml:"run_on_start"` // ha true, azonnal lefut induláskor

}

type WeatherConfig struct {
	APIKey          string `yaml:"weatherAPIKey"`
	DefaultLocation string `yaml:"defaultLocation"`
	Units           string `yaml:"units"`
	Language        string `yaml:"language"`
}

type OpenAIConfig struct {
	APIKey string `yaml:"api_key"`
}

type GitPluginConfig struct {
	Channel []string `yaml:"channel"`
	ApiURL  string   `yaml:"apiURL"`
}

type OnThisDayPluginConfig struct {
	Channel  []string `yaml:"channel"`
	PostTime string   `yaml:"postTime"`
}

// QuotePluginConfig - napi idézet helyi gyűjteményből (500 Muse & YnM
// tanács beágyazva), reggel a megadott időpontban a csatornákra.
// Slave botokra a slaves.yaml daily_quote_channels beállítása vonatkozik.
type QuotePluginConfig struct {
	Channel    []string `yaml:"channel"`
	PostTime   string   `yaml:"postTime"`
	Timezone   string   `yaml:"timezone"`
	QuotesFile string   `yaml:"quotes_file"`
}

type UndernetConfig struct {
	Enabled  bool   `yaml:"Enabled"`
	Username string `yaml:"XUser"`
	Password string `yaml:"XPass"`
	Modes    string `yaml:"Modes"`
}

func Load(filename string) (*Config, error) {
	data, err := ioutil.ReadFile(filename)
	if err != nil {
		return nil, err
	}
	var cfg Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, err
	}
	cfg.ConsoleChannel = strings.TrimSpace(cfg.ConsoleChannel)
	if cfg.ConsoleChannel == "" {
		cfg.ConsoleChannel = strings.TrimSpace(cfg.ConsoleChannelAlias)
	}
	return &cfg, nil
}

func (c *ConsoleConfig) SetDefaults() {
	if c.Port == 0 {
		c.Port = 3333
	}
	if c.BindAddr == "" {
		c.BindAddr = "127.0.0.1"
	}
}

// JellyfinAPI visszaadja a media modulok által használt Jellyfin API
// címet és tokent. Elsőbbséget élvez a közös (felső szintű)
// jellyfin_url/jellyfin_token; ha az üres, a media_activity szekcióban
// megadott értékek érvényesek, hogy a meglévő configok módosítás nélkül
// tovább működjenek.
func (c *Config) JellyfinAPI() (string, string) {
	url, token := c.JellyfinURL, c.JellyfinToken
	if (url == "" || token == "") && c.MediaActivity != nil {
		if url == "" {
			url = c.MediaActivity.JellyfinURL
		}
		if token == "" {
			token = c.MediaActivity.JellyfinToken
		}
	}
	return url, token
}

type ArrConfig struct {
	Enabled      bool   `yaml:"enabled"`
	SeerrURL     string `yaml:"seerr_url"`
	SeerrAPIKey  string `yaml:"seerr_api_key"`
	RadarrURL    string `yaml:"radarr_url"`
	RadarrAPIKey string `yaml:"radarr_api_key"`
	SonarrURL    string `yaml:"sonarr_url"`
	SonarrAPIKey string `yaml:"sonarr_api_key"`
	ProfileID    int    `yaml:"profile_id"`
}

// DefaultWebURL a console topic alapértelmezett web linkje.
const DefaultWebURL = "https://ynm-go.ynm.hu"

// EffectiveWebURL: a beállított WebURL, ha érvényes http/https link,
// különben az alapértelmezett. Szemetet sosem írunk a topicba.
func (c *Config) EffectiveWebURL() string {
	if c == nil {
		return DefaultWebURL
	}
	u := strings.TrimSpace(c.WebURL)
	if u == "" || strings.ContainsAny(u, " \t\r\n") {
		return DefaultWebURL
	}
	lower := strings.ToLower(u)
	if !strings.HasPrefix(lower, "https://") && !strings.HasPrefix(lower, "http://") {
		return DefaultWebURL
	}
	host := u[strings.Index(u, "://")+3:]
	if host == "" || strings.HasPrefix(host, "/") || !strings.Contains(host, ".") {
		return DefaultWebURL
	}
	return u
}
