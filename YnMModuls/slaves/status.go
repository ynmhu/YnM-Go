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
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	owner "git.ynm.hu/markus/YnM-Go/YnMAdmin"
)

// slaveStatusPayload is the slave bot's own live status, sent only over
// the local master socket in answer to a status_request. It contains no
// credentials and no internal server address: Server is the public form
// already used for the uptime page.
type slaveStatusPayload struct {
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

func (sb *SlaveBot) collectStatus() slaveStatusPayload {
	nick := sb.config.Nickname
	channels := []string{}
	users := map[string]bool{}
	connected := false
	tls := sb.config.SSL || sb.config.TLS
	if sb.ircClient != nil {
		if n := sb.ircClient.GetNick(); n != "" {
			nick = n
		}
		connected = sb.ircClient.IsRegistered()
		tls = sb.ircClient.IsTLS()
		channels = sb.ircClient.GetChannels()
		for _, ch := range channels {
			for _, user := range sb.ircClient.GetChannelUsers(ch) {
				if user != "" && !strings.EqualFold(user, nick) {
					users[strings.ToLower(user)] = true
				}
			}
		}
	}
	if len(channels) == 0 {
		seen := map[string]bool{}
		for _, ch := range sb.config.ChannelNames() {
			if ch != "" && !seen[strings.ToLower(ch)] {
				seen[strings.ToLower(ch)] = true
				channels = append(channels, ch)
			}
		}
		if console := sb.config.EffectiveConsoleChannel(); console != "" && !seen[strings.ToLower(console)] {
			channels = append(channels, console)
		}
	}
	sort.Strings(channels)

	uptime := time.Since(sb.startTime)
	if uptime < 0 {
		uptime = 0
	}
	ioRead, ioWrite := processIOBytes(os.Getpid())
	return slaveStatusPayload{
		Nick:          nick,
		Version:       owner.YnMVersion,
		Connected:     connected,
		TLS:           tls,
		Network:       sb.config.Network,
		Server:        sb.uptimePublicServer(),
		UptimeSeconds: int64(uptime.Seconds()),
		Channels:      channels,
		Users:         len(users),
		RAMMB:         processRAMMB(os.Getpid()),
		CPUPercent:    processCPUPercent(os.Getpid(), uptime),
		Goroutines:    runtime.NumGoroutine(),
		DiskMB:        sb.statusDiskMB(),
		IOReadMB:      float64(ioRead) / 1024 / 1024,
		IOWriteMB:     float64(ioWrite) / 1024 / 1024,
	}
}

func (sb *SlaveBot) sendStatusResponse(requestID string) {
	sb.sendToMaster(MasterMessage{
		Type:    "status_response",
		BotName: sb.config.Name,
		Message: requestID,
		Data:    sb.collectStatus(),
	})
}

func (sb *SlaveBot) statusDiskMB() float64 {
	var total int64
	paths := []string{}
	if sb.slaveDB != nil && sb.slaveDB.Path != "" {
		paths = append(paths, sb.slaveDB.Path, sb.slaveDB.Path+"-wal", sb.slaveDB.Path+"-shm")
	} else {
		base := filepath.Join("data", "slaves", sb.config.Name+".db")
		paths = append(paths, base, base+"-wal", base+"-shm")
	}
	paths = append(paths, filepath.Join("data", "slave_"+sb.config.Name+"_config.json"))
	for _, path := range paths {
		if st, err := os.Stat(path); err == nil {
			total += st.Size()
		}
	}
	return float64(total) / 1024 / 1024
}

func processRAMMB(pid int) float64 {
	if pid <= 0 {
		return 0
	}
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

// processCPUPercent is the process lifetime average (utime+stime over
// uptime), matching the order of magnitude of the main bot status line.
func processCPUPercent(pid int, uptime time.Duration) float64 {
	if pid <= 0 || uptime <= 0 {
		return 0
	}
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return 0
	}
	// comm may contain spaces/parentheses; fields after the last ')'.
	rest := string(data)
	if i := strings.LastIndex(rest, ")"); i >= 0 {
		rest = rest[i+1:]
	}
	fields := strings.Fields(rest)
	// fields[0] is state (field 3 overall); utime/stime are fields
	// 14/15 overall, i.e. indexes 11/12 here. USER_HZ is 100 on Linux.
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

func processIOBytes(pid int) (readBytes, writeBytes int64) {
	if pid <= 0 {
		return 0, 0
	}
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
