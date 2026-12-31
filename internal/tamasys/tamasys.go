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

package tamasys

// Robot rendszeradatai viccesen (Márkus, 2026-12-31): mennyi
// RAM-ot eszik a bot, CPU/process, mekkora a hard disk, load =
// hangulat, hálózati forgalom = ivás.

import (
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/shirou/gopsutil/process"
)

type Stats struct {
	RAMMB      float64 `json:"ram_mb"`
	CPUPct     float64 `json:"cpu_pct"`
	Goroutines int     `json:"goroutines"`
	DiskGB     float64 `json:"disk_gb"`
	DiskFreeGB float64 `json:"disk_free_gb"`
	Load1      float64 `json:"load1"`
	TempC      float64 `json:"temp_c"`
	NetRecvMB  float64 `json:"net_recv_mb"`
	NetSentMB  float64 `json:"net_sent_mb"`
}

var (
	mu       sync.Mutex
	cached   Stats
	cachedAt time.Time
)

func Get() Stats {
	mu.Lock()
	defer mu.Unlock()
	if time.Since(cachedAt) < 30*time.Second && cachedAt.Year() > 2000 {
		return cached
	}
	var s Stats
	s.Goroutines = runtime.NumGoroutine()
	if proc, err := process.NewProcess(int32(os.Getpid())); err == nil {
		if mem, err := proc.MemoryInfo(); err == nil && mem != nil {
			s.RAMMB = float64(mem.RSS) / 1024 / 1024
		}
		if cpu, err := proc.Percent(200 * time.Millisecond); err == nil {
			s.CPUPct = cpu
		}
	}
	var st syscall.Statfs_t
	home, _ := os.UserHomeDir()
	if home == "" {
		home = "."
	}
	if err := syscall.Statfs(home, &st); err == nil {
		s.DiskGB = float64(st.Blocks*uint64(st.Bsize)) / 1e9
		s.DiskFreeGB = float64(st.Bavail*uint64(st.Bsize)) / 1e9
	}
	if raw, err := os.ReadFile("/proc/loadavg"); err == nil {
		fields := strings.Fields(string(raw))
		if len(fields) > 0 {
			s.Load1, _ = strconv.ParseFloat(fields[0], 64)
		}
	}
	for _, path := range []string{
		"/sys/class/thermal/thermal_zone0/temp",
		"/sys/class/hwmon/hwmon0/temp1_input",
	} {
		if raw, err := os.ReadFile(path); err == nil {
			if v, err := strconv.ParseFloat(strings.TrimSpace(string(raw)), 64); err == nil && v > 0 {
				if v > 1000 {
					v /= 1000
				}
				if v < 20 || v > 110 {
					continue
				}
				s.TempC = v
				break
			}
		}
	}
	if raw, err := os.ReadFile("/proc/net/dev"); err == nil {
		for _, line := range strings.Split(string(raw), "\n") {
			if !strings.Contains(line, ":") || strings.Contains(line, "lo:") {
				continue
			}
			fields := strings.Fields(strings.SplitN(line, ":", 2)[1])
			if len(fields) >= 9 {
				recv, _ := strconv.ParseFloat(fields[0], 64)
				sent, _ := strconv.ParseFloat(fields[8], 64)
				s.NetRecvMB += recv / 1024 / 1024
				s.NetSentMB += sent / 1024 / 1024
			}
		}
	}
	cached = s
	cachedAt = time.Now()
	return s
}
