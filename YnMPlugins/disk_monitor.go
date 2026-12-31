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
	"fmt"
	"log"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/shirou/gopsutil/disk"

	"git.ynm.hu/markus/YnM-Go/YnMConfig"
	"git.ynm.hu/markus/YnM-Go/YnMIrC"
)

// --------------------------------------------------
// KONFIG STRUKTÚRA
// --------------------------------------------------

type DiskMonitorConfig struct {
	Mounts        []string `yaml:"mounts"`
	Devices       []string `yaml:"devices"`
	SmartctlPath  string   `yaml:"smartctl_path"`
	LogFile       string   `yaml:"log_file"`
	AlertInterval int      `yaml:"alert_interval"` // mp, ismétlődő riasztás dedup
	CheckInterval int      `yaml:"check_interval"` // perc
	ConfirmChecks int      `yaml:"confirm_checks"`
	MChan         []string `yaml:"MChan"`
	// Lemez telítettség (Radarr/Sonarr API health/root folder alapján)
	CapacityWarnPercent  float64  `yaml:"capacity_warn_percent"`
	CapacityCritPercent  float64  `yaml:"capacity_crit_percent"`
	CapacityWarnFreeGB   float64  `yaml:"capacity_warn_free_gb"`
	CapacityCritFreeGB   float64  `yaml:"capacity_crit_free_gb"`
	CapacityChannels     []string `yaml:"capacity_channels"`
	CapacityMention      string   `yaml:"capacity_mention"`
	CapacityEveningStart int      `yaml:"capacity_evening_start"`
	CapacityEveningEnd   int      `yaml:"capacity_evening_end"`
}

// --------------------------------------------------
// PLUGIN STRUCT
// --------------------------------------------------

type DiskMonitorPlugin struct {
	bot           *YnMIrC.Client
	channels      []string
	config        *DiskMonitorConfig
	lastAlerts    map[string]time.Time
	failCount     map[string]int
	lastStatus    map[string]bool
	mutex         sync.RWMutex
	ticker        *time.Ticker
	stopChan      chan struct{}
	stopOnce      sync.Once
	checkInterval time.Duration
	arr           YnMConfig.ArrConfig
	trans         YnMConfig.TransmissionConfig
	capacityState diskCapacityState
	lastCapacity  map[string]diskCapacity
}

// --------------------------------------------------
// CONFIG BETÖLTÉS
// --------------------------------------------------

func LoadDiskMonitorConfig() (*DiskMonitorConfig, error) {
	configPath := "./YnMConfig/disks.yaml"
	file, err := os.Open(configPath)
	if err != nil {
		return nil, fmt.Errorf("nem sikerült megnyitni a config fájlt (%s): %w", configPath, err)
	}
	defer file.Close()

	var config DiskMonitorConfig
	decoder := yaml.NewDecoder(file)
	if err := decoder.Decode(&config); err != nil {
		return nil, fmt.Errorf("YAML feldolgozási hiba: %w", err)
	}

	if config.CheckInterval <= 0 {
		config.CheckInterval = 60 // óránként
	}
	if config.AlertInterval <= 0 {
		config.AlertInterval = 10800
	}
	if config.ConfirmChecks <= 0 {
		config.ConfirmChecks = 2
	}
	if config.SmartctlPath == "" {
		for _, p := range []string{"/sbin/smartctl", "/usr/sbin/smartctl", "/usr/bin/smartctl"} {
			if _, err := os.Stat(p); err == nil {
				config.SmartctlPath = p
				break
			}
		}
		if config.SmartctlPath == "" {
			config.SmartctlPath = "smartctl"
		}
	}
	if config.CapacityWarnPercent <= 0 {
		config.CapacityWarnPercent = 95
	}
	if config.CapacityCritPercent <= 0 {
		config.CapacityCritPercent = 98
	}
	if config.CapacityWarnFreeGB <= 0 {
		config.CapacityWarnFreeGB = 20
	}
	if config.CapacityCritFreeGB <= 0 {
		config.CapacityCritFreeGB = 10
	}
	if len(config.CapacityChannels) == 0 {
		config.CapacityChannels = []string{"#Magyar", "#YnM"}
	}
	if config.CapacityMention == "" {
		config.CapacityMention = "@ML" // owner IRC nick, WhatsApp relay makes it a real @mention
	}
	if config.CapacityEveningStart == 0 && config.CapacityEveningEnd == 0 {
		config.CapacityEveningStart = 18
		config.CapacityEveningEnd = 20
	}
	if config.LogFile == "" {
		config.LogFile = "./data/diskmonitor.log"
	}

	return &config, nil
}

// --------------------------------------------------
// PLUGIN LÉTREHOZÁS
// --------------------------------------------------

func NewDiskMonitorPlugin(bot *YnMIrC.Client, channels []string, arr YnMConfig.ArrConfig, trans YnMConfig.TransmissionConfig) (*DiskMonitorPlugin, error) {
	config, err := LoadDiskMonitorConfig()
	if err != nil {
		return nil, err
	}

	p := &DiskMonitorPlugin{
		bot:           bot,
		channels:      channels,
		config:        config,
		lastAlerts:    make(map[string]time.Time),
		failCount:     make(map[string]int),
		lastStatus:    make(map[string]bool),
		stopChan:      make(chan struct{}),
		checkInterval: time.Duration(config.CheckInterval) * time.Minute,
		arr:           arr,
		trans:         trans,
		lastCapacity:  make(map[string]diskCapacity),
	}
	p.loadCapacityState()

	p.clearLogFile()

	return p, nil
}

// --------------------------------------------------
// START / STOP
// --------------------------------------------------

func (p *DiskMonitorPlugin) Start() {
	p.ticker = time.NewTicker(p.checkInterval)

	// azonnali első ellenőrzés induláskor
	go p.checkDisks()

	go func() {
		for {
			select {
			case <-p.ticker.C:
				p.checkDisks()
			case <-p.stopChan:
				return
			}
		}
	}()
}

func (p *DiskMonitorPlugin) Stop() {
	p.stopOnce.Do(func() {
		close(p.stopChan)
		if p.ticker != nil {
			p.ticker.Stop()
		}
	})
}

// --------------------------------------------------
// LEMEZEK ELLENŐRZÉSE
// --------------------------------------------------

func (p *DiskMonitorPlugin) checkDisks() {
	mounted := make(map[string]bool)
	if parts, err := disk.Partitions(false); err == nil {
		for _, part := range parts {
			mounted[part.Mountpoint] = true
		}
	} else {
		log.Printf("[DiskMonitor] Nem sikerült lekérni a partíciókat: %v", err)
	}

	for _, mount := range p.config.Mounts {
		ok := p.checkMount(mount, mounted)
		p.evaluate("mount:"+mount, fmt.Sprintf("Mountpoint %s", mount), ok)
	}

	for _, device := range p.config.Devices {
		ok := p.checkSmart(device)
		p.evaluate("smart:"+device, fmt.Sprintf("SMART %s", device), ok)
	}

	p.checkCapacity()
}

// checkMount ellenőrzi, hogy a mountpoint fel van-e csatolva és olvasható-e.
func (p *DiskMonitorPlugin) checkMount(mount string, mounted map[string]bool) bool {
	if !mounted[mount] {
		return false
	}

	done := make(chan bool, 1)
	go func() {
		_, err := disk.Usage(mount)
		done <- err == nil
	}()

	select {
	case ok := <-done:
		return ok
	case <-time.After(10 * time.Second):
		log.Printf("[DiskMonitor] Időtúllépés a(z) %s mountpoint ellenőrzésekor", mount)
		return false
	}
}

// checkSmart lefuttatja a smartctl -H parancsot és kiértékeli az eredményt.
func (p *DiskMonitorPlugin) checkSmart(device string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, p.config.SmartctlPath, "-H", device)
	output, err := cmd.CombinedOutput()
	text := strings.ToLower(string(output))

	if strings.Contains(text, "failed") {
		return false
	}
	if strings.Contains(text, "passed") || strings.Contains(text, "ok") {
		return true
	}

	// Ha a parancs egyáltalán nem futott le (pl. eltűnt device), hibának vesszük
	if err != nil {
		log.Printf("[DiskMonitor] smartctl hiba (%s): %v", device, err)
		return false
	}

	// Bizonytalan kimenet esetén ne riasszunk feleslegesen
	return true
}

// evaluate kezeli a megerősítést, riasztást és a felépülési üzenetet egy adott kulcsra.
func (p *DiskMonitorPlugin) evaluate(key, label string, ok bool) {
	now := time.Now()

	p.mutex.Lock()
	p.lastStatus[key] = ok

	if !ok {
		p.failCount[key]++
		shouldAlert := false
		if p.failCount[key] == p.config.ConfirmChecks {
			lastAlert, exists := p.lastAlerts[key]
			if !exists || now.Sub(lastAlert).Seconds() > float64(p.config.AlertInterval) {
				p.lastAlerts[key] = now
				shouldAlert = true
			}
		}
		p.mutex.Unlock()
		if shouldAlert {
			p.sendAlert(label, "down")
			p.logAlert(label)
		}
		return
	}

	p.failCount[key] = 0
	_, wasDown := p.lastAlerts[key]
	if wasDown {
		delete(p.lastAlerts, key)
	}
	p.mutex.Unlock()
	if wasDown {
		p.sendAlert(label, "up")
	}
}

// --------------------------------------------------
// RIASZTÁS / LOG
// --------------------------------------------------

func (p *DiskMonitorPlugin) sendAlert(label, status string) {
	var msg string
	if status == "down" {
		msg = fmt.Sprintf("🚨 %s NEM ELÉRHETŐ / HIBÁS! 🚨", label)
	} else {
		msg = fmt.Sprintf("🟢 %s ismét rendben van! 🟢", label)
	}

	if status == "down" {
		SendWhatsAppAlert("🔴 Baj: " + label + " nem elérhető – " + time.Now().Format("15:04"))
	} else {
		SendWhatsAppAlert("🟢 Rendben: " + label + " újra rendben – " + time.Now().Format("15:04"))
	}
	chans := p.channels
	if len(p.config.MChan) > 0 {
		chans = p.config.MChan
	}

	for _, ch := range chans {
		if strings.TrimSpace(ch) == "" {
			continue
		}
		if p.bot != nil {
			p.bot.SendMessage(ch, msg)
		}
	}
}

func (p *DiskMonitorPlugin) logAlert(label string) {
	file, err := os.OpenFile(p.config.LogFile, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
	if err != nil {
		log.Printf("[DiskMonitor] Log fájl megnyitási hiba: %v", err)
		return
	}
	defer file.Close()

	timestamp := time.Now().Format("2006-01-02 15:04:05")
	file.WriteString(fmt.Sprintf("[%s] %s hibás/nem elérhető!\n", timestamp, label))
}

func (p *DiskMonitorPlugin) clearLogFile() {
	if _, err := os.Stat(p.config.LogFile); err == nil {
		os.Remove(p.config.LogFile)
	}
}

// --------------------------------------------------
// BOT HOZZÁFÉRÉS
// --------------------------------------------------

func (p *DiskMonitorPlugin) Name() string {
	return "Disk Monitor"
}

func (p *DiskMonitorPlugin) HandleMessage(msg YnMIrC.Message) string {
	parts := strings.Fields(msg.Text)
	if len(parts) == 0 || strings.ToLower(parts[0]) != "!diskstatus" {
		return ""
	}

	p.mutex.RLock()
	defer p.mutex.RUnlock()

	var lines []string
	for _, mount := range p.config.Mounts {
		icon := "✅"
		if !p.lastStatus["mount:"+mount] {
			icon = "❌"
		}
		lines = append(lines, fmt.Sprintf("%s %s", icon, mount))
	}
	for _, device := range p.config.Devices {
		icon := "✅"
		if !p.lastStatus["smart:"+device] {
			icon = "❌"
		}
		lines = append(lines, fmt.Sprintf("%s %s(SMART)", icon, device))
	}

	for _, mount := range p.config.Mounts {
		if c, ok := p.lastCapacity[mount]; ok {
			lines = append(lines, formatDiskCapacity(c))
		}
	}
	if len(lines) == 0 {
		return "Nincs beállított lemez a figyeléshez."
	}

	return "Lemez állapot — " + strings.Join(lines, " | ")
}

func (p *DiskMonitorPlugin) OnTick() []YnMIrC.Message {
	return nil
}
