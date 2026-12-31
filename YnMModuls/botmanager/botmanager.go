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

package botmanager

import (
	"git.ynm.hu/markus/YnM-Go/internal/command"
	//	"encoding/json"
	"fmt"
	"log"
	"net"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"git.ynm.hu/markus/YnM-Go/YnMAdmin"
	"git.ynm.hu/markus/YnM-Go/YnMIrC"
	"gopkg.in/yaml.v3"
)

type BotManagerPlugin struct {
	bot           *YnMIrC.Client
	config        *SlavesConfig
	slaves        map[string]*ManagedSlave
	shuttingDown  bool
	mutex         sync.RWMutex
	socketPath    string
	listener      net.Listener
	stopChan      chan struct{}
	stateFile     string
	dataDir       string
	pluginManager PluginManagerInterface
	adminPlugin   *owner.YnmAdminPlugin
	startTime     time.Time
	configPath    string
	apiServer     *httpServer
	sessionsMu    sync.RWMutex
	sessions      map[string]*multiBotSession
	loginMu       sync.Mutex
	loginFails    map[string][]time.Time
	denialMu      sync.Mutex
	denialNotices map[string]time.Time
	writeMu       sync.Mutex
	debugMu       sync.Mutex
	debugSeen     map[string]time.Time
	debugSent     []time.Time
	statusMu      sync.Mutex
	statusPending map[string]chan slaveStatusSnapshot
}

type PluginManagerInterface interface {
	HandleMessage(msg YnMIrC.Message) string
}

type PrivateMessageHandler interface {
	HandlePrivateMessage(nick, target, msg, hostmask string, isPrivate bool) string
}
type SlavesConfig struct {
	// DebugChannel: slave/főbot hibák ide mennek a fő szerveren.
	// Alap #YnM-Debug, DebugErrors=false kikapcsolja.
	DebugChannel string                 `yaml:"debug_channel,omitempty"`
	DebugErrors  *bool                  `yaml:"debug_errors,omitempty"`
	Slaves       map[string]SlaveConfig `yaml:"slaves"`
	Socket       SocketConfig           `yaml:"socket"`
	StateFile    string                 `yaml:"state_file"`
	BinaryPath   string                 `yaml:"binary_path,omitempty"`
	API          MultiBotAPIConfig      `yaml:"api,omitempty"`
}

type MultiBotAPIConfig struct {
	Bind string `yaml:"bind,omitempty"` // loopback only, default 127.0.0.1:4467
}

type SlaveConfig struct {
	Enabled      *bool           `yaml:"enabled,omitempty" json:"enabled,omitempty"`
	AutoStart    bool            `yaml:"auto_start" json:"auto_start"`
	Network      string          `yaml:"network,omitempty" json:"network,omitempty"`
	Server       string          `yaml:"server" json:"server"`
	Port         int             `yaml:"port" json:"port"`
	SSL          bool            `yaml:"ssl" json:"ssl"`
	TLS          *bool           `yaml:"tls,omitempty" json:"tls,omitempty"`
	Nickname     string          `yaml:"nickname" json:"nickname"`
	Username     string          `yaml:"username" json:"username"`
	Realname     string          `yaml:"realname" json:"realname"`
	Channels     []ChannelConfig `yaml:"channels" json:"channels"`
	Plugins      map[string]bool `yaml:"plugins,omitempty" json:"plugins,omitempty"`
	Commands     map[string]bool `yaml:"commands,omitempty" json:"commands,omitempty"`
	RememberHost *bool           `yaml:"remember_host,omitempty" json:"remember_host,omitempty"`
	// LoginBeforeJoin: true (alap) = loginig semmilyen szobába nem lép
	// be, console-ba sem; false = login nélkül is beléphet szobákba.
	LoginBeforeJoin *bool  `yaml:"login_before_join,omitempty" json:"login_before_join,omitempty"`
	Language        string `yaml:"language,omitempty" json:"language,omitempty"`
	ServerPassword  string `yaml:"server_password,omitempty" json:"server_password,omitempty"`
	SASLUser        string `yaml:"sasl_user,omitempty" json:"sasl_user,omitempty"`
	SASLPass        string `yaml:"sasl_pass,omitempty" json:"sasl_pass,omitempty"`
	NickServBot     string `yaml:"nickserv_bot,omitempty" json:"nickserv_bot,omitempty"`
	NickServNick    string `yaml:"nickserv_nick,omitempty" json:"nickserv_nick,omitempty"`
	NickServPass    string `yaml:"nickserv_pass,omitempty" json:"nickserv_pass,omitempty"`
	UndernetUser    string `yaml:"undernet_user,omitempty" json:"undernet_user,omitempty"`
	UndernetPass    string `yaml:"undernet_pass,omitempty" json:"undernet_pass,omitempty"`
	UndernetModes   string `yaml:"undernet_modes,omitempty" json:"undernet_modes,omitempty"`
	TopicChannel    string `yaml:"topic_channel,omitempty" json:"topic_channel,omitempty"`
	// ConsoleChannel: kötelező console csatorna (panelen állítható online).
	// Üresen a slave nem menthető és nem indul el.
	ConsoleChannel      string `yaml:"console_channel,omitempty" json:"console_channel,omitempty"`
	TopicUpdateInterval string `yaml:"topic_update_interval,omitempty" json:"topic_update_interval,omitempty"`
	// WebURL: console topic web linkje slave-enként; üres = fő bot YAML WebURL öröklése.
	WebURL string `yaml:"web_url,omitempty" json:"web_url,omitempty"`
	// DailyQuoteChannels: napi idézet (07:30) csatornái ezen a slave
	// boton, pl. ["#pestiek"] Underneten. Üres = nem megy idézet.
	DailyQuoteChannels []string `yaml:"daily_quote_channels,omitempty" json:"daily_quote_channels,omitempty"`
}

type SocketConfig struct {
	Path    string `yaml:"path"`
	Timeout string `yaml:"timeout"`
}

type ManagedSlave struct {
	Name      string
	Config    SlaveConfig
	PID       int
	Status    string
	StartedAt time.Time
	Conn      net.Conn
	Process   *os.Process
	// LastSeen az utolsó slave üzenet (pong is) ideje; health check
	// ez alapján dönti el, él-e még a kapcsolat.
	LastSeen time.Time
	// IRCConnected: slave reported real IRC registration (001) in pong.
	IRCConnected  bool
	HealthFails   int
	HealthAlerted bool
	Stopping      bool
}

type SlaveState struct {
	Name            string    `json:"name"`
	PID             int       `json:"pid"`
	Status          string    `json:"status"`
	SocketConnected bool      `json:"socket_connected"`
	StartedAt       time.Time `json:"started_at"`
}

type StateFile struct {
	Slaves map[string]SlaveState `json:"slaves"`
}

// NewBotManagerPlugin inicializálja a bot manager plugint
func NewBotManagerPlugin(bot *YnMIrC.Client, configPath string, pluginManager PluginManagerInterface, adminPlugin *owner.YnmAdminPlugin) (*BotManagerPlugin, error) {
	config, err := loadSlavesConfig(configPath)
	if err != nil {
		return nil, fmt.Errorf("slaves.yaml betöltési hiba: %v", err)
	}

	dataDir := "data"
	if err := os.MkdirAll(dataDir, 0755); err != nil {
		return nil, fmt.Errorf("data könyvtár létrehozási hiba: %v", err)
	}

	socketPath := config.Socket.Path
	if socketPath == "" {
		socketPath = "data/ynm-go.sock"
	}

	stateFile := config.StateFile
	if stateFile == "" {
		stateFile = "data/slaves_state.json"
	}

	bm := &BotManagerPlugin{
		bot:           bot,
		config:        config,
		slaves:        make(map[string]*ManagedSlave),
		socketPath:    socketPath,
		stopChan:      make(chan struct{}),
		stateFile:     stateFile,
		dataDir:       dataDir,
		pluginManager: pluginManager,
		adminPlugin:   adminPlugin,
		startTime:     time.Now(),
		configPath:    configPath,
		sessions:      make(map[string]*multiBotSession),
		loginFails:    make(map[string][]time.Time),
		denialNotices: make(map[string]time.Time),
		statusPending: make(map[string]chan slaveStatusSnapshot),
	}

	socketDir := filepath.Dir(bm.socketPath)
	if err := os.MkdirAll(socketDir, 0755); err != nil {
		return nil, fmt.Errorf("socket mappa létrehozási hiba: %v", err)
	}

	bm.loadState()

	// Ping-only slave default migration (Márkus, 2026-12-30):
	// record the slave rooms that exist now so they keep working;
	// slaves/rooms added later start ping-only. Seeds only on
	// first creation of the legacy table.
	if adminPlugin != nil && adminPlugin.Db != nil {
		var pairs [][2]string
		for name, cfg := range config.Slaves {
			if cfg.ConsoleChannel != "" {
				pairs = append(pairs, [2]string{name, cfg.ConsoleChannel})
			}
			for _, ch := range cfg.Channels {
				if ch.IsEnabled() {
					pairs = append(pairs, [2]string{name, ch.Name})
				}
			}
		}
		// Legacy slave rooms become explicit room activations
		// (Márkus, 2026-12-31): default is OFF everywhere, what
		// was on stays on visibly in the panel, and switching a
		// plugin off for the room really switches it off.
		if legacy, err := adminPlugin.Db.SlaveLegacyPairs(); err == nil {
			var keys []string
			for key := range command.CommandsByPlugin() {
				keys = append(keys, key)
			}
			keys = append(keys, "enable_help", "enable_ping")
			for _, pair := range legacy {
				_, _ = adminPlugin.Db.SeedPluginScopeRoomActive(pair[0], pair[1], keys)
			}
		}
		if n, err := adminPlugin.Db.SeedSlaveLegacy(pairs); err != nil {
			log.Printf("⚠️ Slave legacy seed: %v", err)
		} else if n > 0 {
			log.Printf("📌 Slave ping-only alap: %d meglévő slave szoba legacy-ként megőrizve", n)
		}
	}

	//log.Printf("✅ BotManager plugin inicializálva")
	//log.Printf("   📁 Slave botok: %d db", len(config.Slaves))
	//log.Printf("   🔌 Socket: %s", bm.socketPath)
	//log.Printf("   💾 State fájl: %s", bm.stateFile)
	//log.Printf("   📂 Data könyvtár: %s", bm.dataDir)

	if adminPlugin != nil {
		//log.Printf("   🔐 owner plugin: ✅ csatlakoztatva")
	} else {
		//log.Printf("   🔐 owner plugin: ❌ nincs csatlakoztatva")
	}

	return bm, nil
}

func loadSlavesConfig(path string) (*SlavesConfig, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	var config SlavesConfig
	if err := yaml.Unmarshal(data, &config); err != nil {
		return nil, err
	}
	if config.Slaves == nil {
		config.Slaves = make(map[string]SlaveConfig)
	}
	for name, cfg := range config.Slaves {
		normalizeSlaveConfig(&cfg)
		if err := validateSlaveConfig(name, cfg); err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		config.Slaves[name] = cfg
	}
	return &config, nil
}

// Start elindítja a bot managert
func (bm *BotManagerPlugin) Start() {
	//log.Printf("🚀 [BOTMANAGER] Start() metódus meghívva!")

	go func() {
		defer func() {
			if r := recover(); r != nil {
				//log.Printf("❌❌❌ [PANIC] Socket szerver panic: %v", r)
			}
		}()
		//log.Printf("🔌 [GOROUTINE] Socket szerver goroutine elindult")
		bm.startSocketServer()
		//log.Printf("🔌 [GOROUTINE] Socket szerver goroutine véget ért")
	}()

	if bm.adminPlugin != nil && bm.adminPlugin.Db != nil {
		if err := bm.adminPlugin.Db.EnsureMultiBotRoles(); err != nil {
			log.Printf("⚠️ Multi-bot roles table: %v", err)
		}
	}
	// Meglévő slave-ek migrálása saját DB-be (adatvesztés nélkül).
	for name, cfg := range bm.config.Slaves {
		bm.syncSlaveDB(name, cfg)
	}
	go bm.startMultiBotAPI()
	// ✅ ÚJ: Health check goroutine
	go bm.healthCheckLoop()

	for _, conflict := range bm.allChannelConflicts() {
		log.Printf("⚠️ Csatorna-ütközés: %s", conflict)
	}
	bm.autoStartSlaves()

	//log.Printf("✅ [BOTMANAGER] Start() befejezve")
}

// ✅ ÚJ FÜGGVÉNY - Periodikus health check
func (bm *BotManagerPlugin) healthCheckLoop() {
	ticker := time.NewTicker(1 * time.Minute)
	defer ticker.Stop()

	//log.Printf("🏥 Health check loop started (every 5 minutes)")

	for {
		select {
		case <-bm.stopChan:
			//log.Printf("🛑 Health check loop stopped")
			return
		case <-ticker.C:
			bm.performHealthCheck()
		}
	}
}

// performHealthCheck pinget küld a slave-eknek; a pong (és minden más
// slave üzenet) frissíti a LastSeen mezőt. Olvasni tilos a conn-ról:
// a régi read-alapú ellenőrzés 5 percenként megölte az élő kapcsolatot.
func (bm *BotManagerPlugin) performHealthCheck() {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("❌❌❌ [PANIC RECOVERY] Health check panic: %v", r)
		}
	}()

	// Restart grace: master/slaves reconnecting, never spam debug.
	bm.mutex.RLock()
	grace := bm.shuttingDown || time.Since(bm.startTime) < 2*time.Minute
	bm.mutex.RUnlock()

	type target struct {
		name string
		conn net.Conn
	}
	var pings []target
	var restart []string
	bm.mutex.Lock()
	for name, slave := range bm.slaves {
		if slave == nil || slave.Stopping {
			continue
		}
		var cfg SlaveConfig
		known := false
		if bm.config != nil {
			cfg, known = bm.config.Slaves[name]
		}
		enabled := known && cfg.IsEnabled()
		// Dead adopted process (no cmd.Wait watcher): PID gone.
		if enabled && slave.PID > 0 && slave.Process == nil {
			if proc, err := os.FindProcess(slave.PID); err == nil {
				if err := proc.Signal(syscall.Signal(0)); err != nil {
					if !slave.HealthAlerted {
						slave.HealthAlerted = true
						log.Printf("❌ Slave %s process nem fut (PID %d), újraindítás", name, slave.PID)
						go bm.sendSlaveDebugAlert("🔴 Baj: " + name + " slave bot leállt, újraindítom")
					}
					slave.Conn = nil
					slave.IRCConnected = false
					restart = append(restart, name)
					continue
				}
			}
		}
		if slave.Conn == nil {
			// Persistent silence: alert once + auto-restart (not in grace).
			if enabled && !grace && !slave.LastSeen.IsZero() && time.Since(slave.LastSeen) > 3*time.Minute {
				if !slave.HealthAlerted {
					slave.HealthAlerted = true
					log.Printf("❌ Slave %s nincs életjel %s óta, újraindítás", name, slave.LastSeen.Format("15:04:05"))
					go bm.sendSlaveDebugAlert("🔴 Baj: " + name + " slave bot nem válaszol, újraindítom")
				}
				restart = append(restart, name)
			}
			continue
		}
		if !slave.LastSeen.IsZero() && time.Since(slave.LastSeen) > 7*time.Minute {
			slave.Conn.Close()
			slave.Conn = nil
			slave.IRCConnected = false
			continue
		}
		pings = append(pings, target{name, slave.Conn})
	}
	bm.mutex.Unlock()

	for _, name := range restart {
		bm.restartSlaveQuiet(name)
	}

	for _, t := range pings {
		if _, err := bm.writeConn(t.conn, []byte("{\"type\":\"ping\"}\n")); err != nil {
			// Transient broken pipe (restart/reconnect race): silent.
			// Only persistent silence above alerts, once.
			bm.mutex.Lock()
			if slave, ok := bm.slaves[t.name]; ok && slave != nil && slave.Conn == t.conn {
				slave.Conn.Close()
				slave.Conn = nil
				slave.IRCConnected = false
				slave.HealthFails++
			}
			bm.mutex.Unlock()
		}
	}
}

// restartSlaveQuiet restarts a dead/silent enabled slave once per
// health cycle; register/pong clears the alert state.
func (bm *BotManagerPlugin) restartSlaveQuiet(name string) {
	bm.mutex.RLock()
	cfg, ok := bm.config.Slaves[name]
	slave := bm.slaves[name]
	bm.mutex.RUnlock()
	if !ok || !cfg.IsEnabled() || (slave != nil && slave.Stopping) {
		return
	}
	_ = bm.stopSlaveAsync(name)
	time.Sleep(2 * time.Second)
	if err := bm.startSlaveAsync(name, cfg); err != nil {
		log.Printf("❌ Slave %s auto-restart hiba: %v", name, err)
		return
	}
	log.Printf("🔄 Slave %s auto-restart kész", name)
	bm.saveState()
}

// Stop leállítja a bot managert
func (bm *BotManagerPlugin) Stop() {
	log.Printf("⏹️  BotManager plugin leállítása...")

	bm.mutex.Lock()
	bm.shuttingDown = true
	bm.mutex.Unlock()

	bm.stopMultiBotAPI()
	close(bm.stopChan)

	if bm.listener != nil {
		bm.listener.Close()
	}

	bm.saveState()

	//log.Printf("✅ BotManager plugin leállt - slave botok tovább futnak standalone módban")
}

func (bm *BotManagerPlugin) Name() string {
	return "Bot Manager"
}

func (bm *BotManagerPlugin) OnTick() []YnMIrC.Message {
	return nil
}
