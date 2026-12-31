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

package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"git.ynm.hu/markus/YnM-Go/YnMCmd"
	"git.ynm.hu/markus/YnM-Go/YnMConfig"
	"git.ynm.hu/markus/YnM-Go/YnMIrC"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// Start - Slave bot indítása
func (sb *SlaveBot) Start() error {
	if sb.config.EffectiveConsoleChannel() == "" {
		return fmt.Errorf("console csatorna kötelező, de nincs beállítva: állítsd be a panel Multi-bot menüjében (Console chan, pl. #YnM) — enélkül a slave nem indul el")
	}
	sb.config.ConsoleChannel = sb.config.EffectiveConsoleChannel()
	sb.config.TopicChannel = sb.config.ConsoleChannel
	// ✅ Csatorna nevek normalizálása RÖGTÖN az elején
	sb.normalizeChannels()

	log.Printf("[%s] 📋 Normalized channels: %v", sb.config.Name, sb.config.Channels)
	log.Printf("[%s] 📋 Normalized topic channel: %s", sb.config.Name, sb.config.TopicChannel)

	ircConfig := &YnMConfig.Config{
		Server:                sb.config.Server,
		Port:                  fmt.Sprintf("%d", sb.config.Port),
		UseTLS:                sb.config.SSL || sb.config.TLS,
		NickName:              sb.config.Nickname,
		UserName:              sb.config.Username,
		RealName:              sb.config.Realname,
		Channels:              sb.config.ChannelNames(),
		ReconnectOnDisconnect: 5 * time.Second,
		ServerPassword:        sb.config.ServerPassword,
		UseSASL:               sb.config.SASLUser != "" && sb.config.SASLPass != "",
		SASLUser:              sb.config.SASLUser,
		SASLPass:              sb.config.SASLPass,
		NickServLogin:         sb.config.NickServPass != "",
		NickservBotnick:       sb.config.NickServBot,
		NickservNick:          sb.config.NickServNick,
		NickservPass:          sb.config.NickServPass,
		Undernet: YnMConfig.UndernetConfig{
			Enabled:  sb.config.UndernetUser != "" || sb.config.UndernetModes != "",
			Username: sb.config.UndernetUser, Password: sb.config.UndernetPass, Modes: sb.config.UndernetModes,
		},
		AutoJoinWithoutLogin: sb.config.LoginBeforeJoin != nil && !*sb.config.LoginBeforeJoin, // login-before-join opció
		Version:              "🤖 (YnM-Go v1.0.40.98)",
		ConsoleChannel:       sb.config.ConsoleChannel,
		TopicUpdateInterval:  sb.config.TopicUpdateInterval,
		WebURL:               sb.config.WebURL,
	}

	sb.ircClient = YnMIrC.NewClient(ircConfig)
	sb.ircClient.SetChannelModeHandler(&YnMIrC.EmptyChannelModeHandler{})
	sb.setupIRCHandlers()

	// ✅ Topic updater a console csatornára (kötelező, fent ellenőrizve)
	if sb.config.ConsoleChannel != "" {
		log.Printf("[%s] 📋 Initializing topic updater for %s (interval: %s)",
			sb.config.Name, sb.config.TopicChannel, sb.config.TopicUpdateInterval)

		// ✅ NIL adminPlugin átadása - slave botnak nincs rá szüksége
		sb.topicUpdater = YnMCmd.NewTopicUpdaterPlugin(sb.ircClient, ircConfig, nil)
		// Slave-nél join (332/MODE +o) és StartAutoInit is topic-triggert
		// ad induláskor: dedupe ablakkal csak egyszer állítunk topicot.
		sb.topicUpdater.EnableDedupe(90 * time.Second)

		sb.topicUpdater.StartAutoInit(15 * time.Second)
		go sb.topicTickerLoop()
	}

	log.Printf("[%s] 🔌 Connecting to IRC server %s:%d...", sb.config.Name, sb.config.Server, sb.config.Port)

	go func() {
		if err := sb.ircClient.Connect(); err != nil {
			log.Printf("[%s] ❌ IRC connection error: %v", sb.config.Name, err)
		} else {
			log.Printf("[%s] ✅ IRC connection successful", sb.config.Name)
		}
	}()

	go sb.connectToMaster()

	// Uptime heartbeat: a slave is megjelenik az uptime.ynm.hu listájában.
	go sb.uptimeHeartbeatLoop()

	// Induláskor master még nem elérhető: silence + AWAY, amíg a
	// connectToMaster nem kapcsolódik (akkor setMasterOnline(true)
	// törli az AWAY-t és feloldja a silence-t).
	sb.setMasterOnline(false)

	log.Printf("[%s] ✅ Slave bot started", sb.config.Name)
	return nil
}

func (sb *SlaveBot) topicTickerLoop() {
	if sb.topicUpdater == nil {
		return
	}

	log.Printf("[%s] 📋 Topic ticker loop started", sb.config.Name)

	ticker := time.NewTicker(10 * time.Second) // 10 másodpercenként ellenőriz
	defer ticker.Stop()

	for sb.running {
		select {
		case <-ticker.C:
			if sb.topicUpdater != nil && sb.masterIsOnline() {
				// ✅ OnTick() meghívása - ez hiányzott!
				sb.topicUpdater.OnTick()
			}
		}
	}

	log.Printf("[%s] 📋 Topic ticker loop stopped", sb.config.Name)
}

func (sb *SlaveBot) normalizeChannels() {
	// Channels normalizálása
	for i := range sb.config.Channels {
		sb.config.Channels[i].Name = strings.ToLower(sb.config.Channels[i].Name)
	}

	// Console/topic csatorna pontos írásmóddal marad (nem kisbetűsítjük).
	sb.config.TopicChannel = strings.TrimSpace(sb.config.TopicChannel)
	sb.config.ConsoleChannel = strings.TrimSpace(sb.config.ConsoleChannel)
}

// Stop - Slave bot leállítása
func (sb *SlaveBot) Stop() {
	log.Printf("[%s] 🛑 Stopping slave bot...", sb.config.Name)
	sb.running = false

	time.Sleep(1 * time.Second)

	// Topic updater leállítása (ha fut)
	if sb.topicUpdater != nil {
		sb.topicUpdater = nil
		log.Printf("[%s] 📋 Topic updater stopped", sb.config.Name)
	}

	sb.handlerMutex.Lock()
	if sb.masterConn != nil {
		sb.masterConn.Close()
		sb.masterConn = nil
	}
	sb.handlerRunning = false
	sb.handlerMutex.Unlock()

	// Leállás jelzése az uptime oldalnak (csak ha már regisztrálva van).
	sb.sendUptimeHeartbeat(false, false)

	if sb.ircClient != nil {
		sb.ircClient.Disconnect(true)
	}

	log.Printf("[%s] ✅ Slave bot stopped", sb.config.Name)
}

func main() {
	log.SetFlags(log.LstdFlags | log.Lmicroseconds)

	configFile := flag.String("config", "", "Slave bot configuration JSON")
	socketPath := flag.String("socket", "data/ynm-go.sock", "Master socket path")
	botName := flag.String("name", "", "Bot name")
	flag.Parse()

	if *configFile == "" {
		log.Fatal("Usage: slave -config <config.json> -socket <socket_path> [-name <bot_name>]")
	}

	// Konfiguráció betöltése
	data, err := os.ReadFile(*configFile)
	if err != nil {
		log.Fatalf("Failed to read config file: %v", err)
	}

	var config SlaveConfig
	if err := json.Unmarshal(data, &config); err != nil {
		log.Fatalf("Failed to parse config: %v", err)
	}

	if config.Name == "" {
		if *botName != "" {
			config.Name = *botName
		} else {
			config.Name = config.Nickname
		}
	}

	if config.Name == "" {
		log.Fatal("Bot name is required!")
	}

	// ABSZOLÚT útvonal
	fullSocketPath := *socketPath
	if !filepath.IsAbs(fullSocketPath) {
		cwd, _ := os.Getwd()
		fullSocketPath = filepath.Join(cwd, fullSocketPath)
	}

	log.Printf("🤖 Slave Bot Starting (PID: %d)", os.Getpid())
	log.Printf("   Name: %s", config.Name)
	log.Printf("   Server: %s:%d", config.Server, config.Port)
	log.Printf("   Socket: %s", fullSocketPath)
	log.Printf("   Channels: %v", config.ChannelNames())

	syscall.Setsid()

	bot := NewSlaveBot(config, fullSocketPath)
	if err := bot.Start(); err != nil {
		log.Fatalf("Failed to start slave bot: %v", err)
	}

	log.Printf("[%s] ✅ Slave bot started successfully", config.Name)

	// Graceful shutdown
	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM)

	sig := <-sigChan
	log.Printf("[%s] Received signal: %v", config.Name, sig)

	log.Println("Shutting down slave bot...")
	bot.Stop()

	log.Printf("[%s] Slave bot stopped", config.Name)
}
