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
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	owner "git.ynm.hu/markus/YnM-Go/YnMAdmin"
	"git.ynm.hu/markus/YnM-Go/YnMDb"
	"git.ynm.hu/markus/YnM-Go/YnMLang"
)

// Slave status (Márkus, 2026-12-30): asked on a slave network, !status
// first shows the main bot line (YnM-Beta, version, online/TLS, public
// server irc.ynm.hu) and the main bot uptime, then the slave bot's own
// data (nick, version, network/server, uptime, channels, users,
// resources). Internal addresses never appear in the answer.

type slaveStatusSnapshot struct {
	Nick          string   `json:"nick"`
	Version       string   `json:"version"`
	Connected     bool     `json:"connected"`
	TLS           bool     `json:"tls"`
	Network       string   `json:"network"`
	Server        string   `json:"server"`
	UptimeSeconds int64    `json:"uptime_seconds"`
	Channels      []string `json:"channels"`
	Users         int      `json:"users"`
	RAMMB         float64  `json:"ram_mb"`
	CPUPercent    float64  `json:"cpu_percent"`
	Goroutines    int      `json:"goroutines"`
	DiskMB        float64  `json:"disk_mb"`
	IOReadMB      float64  `json:"io_read_mb"`
	IOWriteMB     float64  `json:"io_write_mb"`
}

type mainStatusSnapshot struct {
	Nick         string
	Version      string
	Connected    bool
	TLS          bool
	Server       string
	Uptime       time.Duration
	MaxUptime    time.Duration
	MaxConnect   time.Duration
	ChannelCount int
	TotalUsers   int
	Owner        string
}

// isSlaveStatusCommand: plain !status / !ynmstatus and the bot-data
// subcommands get the combined main+slave status. Central list
// subcommands (global/admin/mod/vip/owner/help) keep their old path.
func isSlaveStatusCommand(text string) bool {
	fields := strings.Fields(strings.TrimSpace(text))
	if len(fields) == 0 {
		return false
	}
	cmd := parseCommand(text)
	if cmd != "status" && cmd != "ynmstatus" {
		return false
	}
	if len(fields) > 1 {
		switch strings.ToLower(fields[1]) {
		case "global", "admin", "admins", "mod", "mods", "vip", "vips", "owner", "help":
			return false
		}
	}
	return true
}

func (bm *BotManagerPlugin) handleSlaveStatusCommand(botName, channel, user, hostmask, text string) bool {
	if !isSlaveStatusCommand(text) {
		return false
	}
	main := bm.mainStatusSnapshot()
	slave := bm.slaveStatusSnapshot(botName)
	account, _ := bm.identity(botName, user, hostmask)
	langNick := user
	if account != "" {
		langNick = account
	}
	response := formatCombinedStatus(langNick, main, slave)
	bm.sendSlaveCommandResponse(botName, channel, user, hostmask, text, response)
	return true
}

func formatCombinedStatus(langNick string, main mainStatusSnapshot, slave slaveStatusSnapshot) string {
	pick := func(hu, ro, en, ru string, de ...string) string {
		return YnMLang.PickForNick(langNick, hu, ro, en, ru, de...)
	}
	conn := func(connected bool) string {
		if connected {
			return "🟢"
		}
		return "🔴"
	}
	tls := func(on bool) string {
		if on {
			return "🔐"
		}
		return "🔓"
	}

	lines := []string{
		fmt.Sprintf("🤖 Bot: %s (%s) | %s %s Server: %s",
			main.Nick, main.Version, conn(main.Connected), tls(main.TLS), main.Server),
		fmt.Sprintf("🕒 Uptime: %s | Max: %s | 🔌 Max connect: %s | 📡 %s: %d | 👥 %s: %d",
			formatStatusDuration(main.Uptime), formatStatusDuration(main.MaxUptime),
			formatStatusDuration(main.MaxConnect),
			pick("Csatornák", "Canale", "Channels", "Каналы", "Kanäle"), main.ChannelCount,
			pick("Összes user", "Utilizatori totali", "Total Users", "Всего пользователей", "Benutzer gesamt"), main.TotalUsers),
	}

	slaveServer := slave.Server
	if slave.Network != "" && !strings.EqualFold(slave.Network, slaveServer) {
		slaveServer = fmt.Sprintf("%s (%s)", slaveServer, slave.Network)
	}
	lines = append(lines,
		fmt.Sprintf("🤖 Slave: %s (%s) | %s %s Server: %s",
			slave.Nick, slave.Version, conn(slave.Connected), tls(slave.TLS), slaveServer),
		fmt.Sprintf("🕒 %s: %s",
			pick("Slave uptime", "Uptime slave", "Slave uptime", "Аптайм слейва", "Slave-Uptime"),
			formatStatusDuration(time.Duration(slave.UptimeSeconds)*time.Second)),
	)

	resource := fmt.Sprintf("🧠 RAM: %.1fMB | 🔄 CPU: %.1f%%", slave.RAMMB, slave.CPUPercent)
	if slave.Goroutines > 0 {
		resource += fmt.Sprintf(" | 🧵 %d goroutines", slave.Goroutines)
	}
	lines = append(lines, resource)

	disk := fmt.Sprintf("💾 Disk: %.1f MB", slave.DiskMB)
	if slave.IOReadMB > 0 || slave.IOWriteMB > 0 {
		disk += fmt.Sprintf(" | I/O: ↓ %.1f MB ↑ %.1f MB", slave.IOReadMB, slave.IOWriteMB)
	}
	lines = append(lines, disk)

	ownerName := main.Owner
	if ownerName == "" {
		ownerName = "Markus"
	}
	lines = append(lines, fmt.Sprintf("📡 %s: %d | 🏆 Owner: %s | 👥 %s: %d",
		pick("Csatornák", "Canale", "Channels", "Каналы", "Kanäle"), len(slave.Channels),
		ownerName,
		pick("Userek", "Utilizatori", "Users", "Пользователи", "Benutzer"), slave.Users))
	return strings.Join(lines, "\n")
}

func formatStatusDuration(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	total := int64(d.Round(time.Second).Seconds())
	days := total / 86400
	hours := (total % 86400) / 3600
	minutes := (total % 3600) / 60
	seconds := total % 60
	switch {
	case days > 0:
		return fmt.Sprintf("%dd %dh %dm %ds", days, hours, minutes, seconds)
	case hours > 0:
		return fmt.Sprintf("%dh %dm %ds", hours, minutes, seconds)
	case minutes > 0:
		return fmt.Sprintf("%dm %ds", minutes, seconds)
	default:
		return fmt.Sprintf("%ds", seconds)
	}
}

// publicStatusServer hides internal addresses: the own YnM server is
// always shown by its public name, other private/loopback addresses by
// the network name (or a neutral label), never as an internal IP.
func publicStatusServer(server, network string) string {
	host := strings.TrimSpace(server)
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")
	if host == "" {
		if network != "" {
			return network
		}
		return "irc.ynm.hu"
	}
	lower := strings.ToLower(host)
	if lower == "irc.ynm.hu" || lower == "ynm.hu" || strings.HasSuffix(lower, ".ynm.hu") ||
		lower == "localhost" || host == "192.168.0.154" {
		return "irc.ynm.hu"
	}
	if ip := net.ParseIP(host); ip != nil && (ip.IsPrivate() || ip.IsLoopback() || ip.IsUnspecified()) {
		if network != "" {
			return network
		}
		return "IRC"
	}
	return host
}

func (bm *BotManagerPlugin) mainStatusSnapshot() mainStatusSnapshot {
	snap := mainStatusSnapshot{
		Nick:      "YnM-Muse",
		Version:   owner.YnMVersion,
		Server:    "irc.ynm.hu",
		Owner:     "Markus",
		Connected: true,
		TLS:       true,
	}
	if bm.bot != nil {
		if nick := bm.bot.GetNick(); nick != "" {
			snap.Nick = nick
		}
		snap.Connected = bm.bot.IsConnected()
		snap.TLS = bm.bot.IsTLS()
		snap.ChannelCount = len(bm.bot.GetChannels())
		if cfg := bm.bot.GetConfig(); cfg != nil {
			server := cfg.Server
			if cfg.TLSServerName != "" {
				server = cfg.TLSServerName
			}
			snap.Server = publicStatusServer(server, "")
		}
		if started := bm.bot.GetStartedAt(); !started.IsZero() {
			snap.Uptime = time.Since(started)
		}
	}
	if snap.Uptime <= 0 && !bm.startTime.IsZero() {
		snap.Uptime = time.Since(bm.startTime)
	}

	if bm.adminPlugin != nil && bm.adminPlugin.Db != nil && bm.adminPlugin.Db.SQL != nil {
		var nick, version, maxUptime, maxConnect, ownerName string
		var totalUsers int
		var lastUpdated time.Time
		err := bm.adminPlugin.Db.SQL.QueryRow(`
			SELECT nick, version, bot_max_uptime, bot_max_connect_time,
			       total_users, owner, last_updated
			FROM bot_stats WHERE key = 'YnM-Go'
			ORDER BY last_updated DESC LIMIT 1`).Scan(
			&nick, &version, &maxUptime, &maxConnect, &totalUsers, &ownerName, &lastUpdated)
		if err == nil {
			if snap.Nick == "" && nick != "" {
				snap.Nick = nick
			}
			if version != "" {
				snap.Version = version
			}
			if ownerName != "" {
				snap.Owner = ownerName
			}
			snap.TotalUsers = totalUsers
			elapsed := time.Duration(0)
			if snap.Connected && !lastUpdated.IsZero() {
				elapsed = time.Since(lastUpdated)
				if elapsed < 0 {
					elapsed = 0
				}
			}
			if d, err := time.ParseDuration(maxUptime); err == nil {
				snap.MaxUptime = d + elapsed
			}
			if d, err := time.ParseDuration(maxConnect); err == nil {
				snap.MaxConnect = d + elapsed
			}
		}
	}
	if snap.MaxUptime < snap.Uptime {
		snap.MaxUptime = snap.Uptime
	}
	if snap.Connected && snap.MaxConnect < snap.Uptime {
		snap.MaxConnect = snap.Uptime
	}
	return snap
}

// slaveStatusSnapshot asks the slave process for its own live status
// and falls back to config/state/process data for older slave builds.
func (bm *BotManagerPlugin) slaveStatusSnapshot(botName string) slaveStatusSnapshot {
	snap := bm.slaveStatusFallback(botName)
	live, ok := bm.requestSlaveStatus(botName, 2500*time.Millisecond)
	if !ok {
		return snap
	}
	if live.Nick != "" {
		snap.Nick = live.Nick
	}
	if live.Version != "" {
		snap.Version = live.Version
	}
	snap.Connected = live.Connected
	snap.TLS = live.TLS
	if live.Network != "" {
		snap.Network = live.Network
	}
	if live.Server != "" {
		snap.Server = publicStatusServer(live.Server, snap.Network)
	}
	if live.UptimeSeconds > 0 {
		snap.UptimeSeconds = live.UptimeSeconds
	}
	if len(live.Channels) > 0 {
		snap.Channels = live.Channels
	}
	if live.Users > 0 {
		snap.Users = live.Users
	}
	if live.RAMMB > 0 {
		snap.RAMMB = live.RAMMB
	}
	if live.CPUPercent > 0 {
		snap.CPUPercent = live.CPUPercent
	}
	if live.Goroutines > 0 {
		snap.Goroutines = live.Goroutines
	}
	if live.DiskMB > 0 {
		snap.DiskMB = live.DiskMB
	}
	snap.IOReadMB = live.IOReadMB
	snap.IOWriteMB = live.IOWriteMB
	return snap
}

func (bm *BotManagerPlugin) slaveStatusFallback(botName string) slaveStatusSnapshot {
	bm.mutex.RLock()
	cfg, hasCfg := bm.config.Slaves[botName]
	slave := bm.slaves[botName]
	bm.mutex.RUnlock()

	snap := slaveStatusSnapshot{
		Nick:    botName,
		Version: owner.YnMVersion,
		Network: botName,
		Server:  bm.slaveNetworkHost(botName),
	}
	if hasCfg {
		if cfg.Nickname != "" {
			snap.Nick = cfg.Nickname
		}
		snap.Network = cfg.NetworkName(botName)
		snap.Server = publicStatusServer(cfg.Server, snap.Network)
		snap.TLS = cfg.UseTLS()
		seen := map[string]bool{}
		for _, ch := range cfg.EnabledChannelNames() {
			if !seen[strings.ToLower(ch)] {
				seen[strings.ToLower(ch)] = true
				snap.Channels = append(snap.Channels, ch)
			}
		}
		if console := cfg.EffectiveConsoleChannel(); console != "" && !seen[strings.ToLower(console)] {
			snap.Channels = append(snap.Channels, console)
		}
		sort.Strings(snap.Channels)
	}
	if slave != nil {
		snap.Connected = slave.Conn != nil
		if !slave.StartedAt.IsZero() {
			snap.UptimeSeconds = int64(time.Since(slave.StartedAt).Seconds())
		}
		if slave.PID > 0 {
			snap.RAMMB = slaveProcessRAMMB(slave.PID)
			snap.CPUPercent = slaveProcessCPUPercent(slave.PID, time.Duration(snap.UptimeSeconds)*time.Second)
			readBytes, writeBytes := slaveProcessIOBytes(slave.PID)
			snap.IOReadMB = float64(readBytes) / 1024 / 1024
			snap.IOWriteMB = float64(writeBytes) / 1024 / 1024
		}
	}
	if info := YnMDb.SlaveDBInfoFor(bm.dataDir, botName); info.Size > 0 || info.Rights > 0 {
		snap.DiskMB = float64(info.Size) / 1024 / 1024
		snap.Users = info.Rights
	}
	return snap
}

func (bm *BotManagerPlugin) requestSlaveStatus(botName string, timeout time.Duration) (slaveStatusSnapshot, bool) {
	bm.mutex.RLock()
	slave := bm.slaves[botName]
	bm.mutex.RUnlock()
	if slave == nil || slave.Conn == nil {
		return slaveStatusSnapshot{}, false
	}
	var raw [8]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return slaveStatusSnapshot{}, false
	}
	requestID := hex.EncodeToString(raw[:])
	ch := make(chan slaveStatusSnapshot, 1)

	bm.statusMu.Lock()
	if bm.statusPending == nil {
		bm.statusPending = make(map[string]chan slaveStatusSnapshot)
	}
	bm.statusPending[botName+"\x00"+requestID] = ch
	bm.statusMu.Unlock()
	defer func() {
		bm.statusMu.Lock()
		delete(bm.statusPending, botName+"\x00"+requestID)
		bm.statusMu.Unlock()
	}()

	data, err := json.Marshal(map[string]string{
		"type":     "status_request",
		"bot_name": botName,
		"message":  requestID,
	})
	if err != nil {
		return slaveStatusSnapshot{}, false
	}
	if _, err := bm.writeConn(slave.Conn, append(data, '\n')); err != nil {
		return slaveStatusSnapshot{}, false
	}
	select {
	case snap := <-ch:
		return snap, true
	case <-time.After(timeout):
		return slaveStatusSnapshot{}, false
	}
}

func (bm *BotManagerPlugin) deliverSlaveStatus(botName, requestID string, data interface{}) {
	raw, err := json.Marshal(data)
	if err != nil {
		return
	}
	var snap slaveStatusSnapshot
	if err := json.Unmarshal(raw, &snap); err != nil {
		return
	}
	bm.statusMu.Lock()
	ch := bm.statusPending[botName+"\x00"+requestID]
	bm.statusMu.Unlock()
	if ch == nil {
		return
	}
	select {
	case ch <- snap:
	default:
	}
}

func slaveProcessRAMMB(pid int) float64 {
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/statm", pid))
	if err != nil {
		return 0
	}
	fields := strings.Fields(string(data))
	if len(fields) < 2 {
		return 0
	}
	pages, err := strconv.ParseInt(fields[1], 10, 64)
	if err != nil {
		return 0
	}
	return float64(pages*int64(os.Getpagesize())) / 1024 / 1024
}

func slaveProcessCPUPercent(pid int, uptime time.Duration) float64 {
	if pid <= 0 || uptime <= 0 {
		return 0
	}
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return 0
	}
	rest := string(data)
	if i := strings.LastIndex(rest, ")"); i >= 0 {
		rest = rest[i+1:]
	}
	fields := strings.Fields(rest)
	if len(fields) < 13 {
		return 0
	}
	utime, err1 := strconv.ParseFloat(fields[11], 64)
	stime, err2 := strconv.ParseFloat(fields[12], 64)
	if err1 != nil || err2 != nil {
		return 0
	}
	return (utime + stime) / 100 / uptime.Seconds() * 100
}

func slaveProcessIOBytes(pid int) (readBytes, writeBytes int64) {
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/io", pid))
	if err != nil {
		return 0, 0
	}
	for _, line := range strings.Split(string(data), "\n") {
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		n, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64)
		if err != nil {
			continue
		}
		switch strings.TrimSpace(key) {
		case "read_bytes":
			readBytes = n
		case "write_bytes":
			writeBytes = n
		}
	}
	return readBytes, writeBytes
}
