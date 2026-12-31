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

package ynmapi

// Panel Rendszer oldal (Márkus, 2026-12-31): valós gépadatok a
// statisztika menüpont helyett — CPU, RAM, swap, tárhely, load,
// uptime, processek, hálózati forgalom (sebesség + összesen),
// internet ping/latency, rövid előzmény a grafikonokhoz.
// A panel nyitóoldala belépés előtt is ez; vendégnek a panel API
// szűrt adatot ad. Bot internet használat: főbot + slave folyamatok
// valós TCP socket számlálói (ss), internet/helyi hálózat külön.

import (
	"database/sql"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

type systemSample struct {
	At       int64   `json:"at"`
	CPU      float64 `json:"cpu"`
	RAM      float64 `json:"ram"`
	RxBps    float64 `json:"rx_bps"`
	TxBps    float64 `json:"tx_bps"`
	PingMs   float64 `json:"ping_ms"`
	BotRxBps float64 `json:"bot_rx_bps"`
	BotTxBps float64 `json:"bot_tx_bps"`
}

type systemState struct {
	mu        sync.Mutex
	prevCPU   [2]uint64 // total, idle
	prevNet   [2]uint64 // rx, tx bytes
	prevAt    time.Time
	pingMs    float64
	pingAt    time.Time
	pingHosts []map[string]interface{}
	history   []systemSample
}

var sysState systemState

func readProcStatCPU() (total, idle uint64, ok bool) {
	data, err := os.ReadFile("/proc/stat")
	if err != nil {
		return 0, 0, false
	}
	for _, line := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(line, "cpu ") {
			f := strings.Fields(line)[1:]
			for i, s := range f {
				v, _ := strconv.ParseUint(s, 10, 64)
				total += v
				if i == 3 || i == 4 { // idle + iowait
					idle += v
				}
			}
			return total, idle, total > 0
		}
	}
	return 0, 0, false
}

func readMeminfo() map[string]uint64 {
	out := map[string]uint64{}
	data, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return out
	}
	for _, line := range strings.Split(string(data), "\n") {
		parts := strings.SplitN(line, ":", 2)
		if len(parts) != 2 {
			continue
		}
		f := strings.Fields(parts[1])
		if len(f) == 0 {
			continue
		}
		v, _ := strconv.ParseUint(f[0], 10, 64)
		out[parts[0]] = v * 1024 // kB -> byte
	}
	return out
}

type netIface struct {
	Name string `json:"name"`
	Rx   uint64 `json:"rx_bytes"`
	Tx   uint64 `json:"tx_bytes"`
}

func readNetDev() []netIface {
	data, err := os.ReadFile("/proc/net/dev")
	if err != nil {
		return nil
	}
	var out []netIface
	for _, line := range strings.Split(string(data), "\n") {
		idx := strings.Index(line, ":")
		if idx < 0 {
			continue
		}
		name := strings.TrimSpace(line[:idx])
		if name == "" || name == "lo" {
			continue
		}
		f := strings.Fields(line[idx+1:])
		if len(f) < 16 {
			continue
		}
		rx, _ := strconv.ParseUint(f[0], 10, 64)
		tx, _ := strconv.ParseUint(f[8], 10, 64)
		out = append(out, netIface{name, rx, tx})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Rx+out[i].Tx > out[j].Rx+out[j].Tx })
	return out
}

func pingTCP(addr string) (float64, bool) {
	start := time.Now()
	conn, err := net.DialTimeout("tcp", addr, 2*time.Second)
	if err != nil {
		return 0, false
	}
	conn.Close()
	return float64(time.Since(start).Microseconds()) / 1000.0, true
}

// measurePing: internet latency TCP kapcsolódással (ICMP jog nélkül
// is megy konténerben), 10 mp cache.
func (s *systemState) measurePing() (float64, []map[string]interface{}) {
	s.mu.Lock()
	if time.Since(s.pingAt) < 10*time.Second && s.pingHosts != nil {
		ms, hosts := s.pingMs, s.pingHosts
		s.mu.Unlock()
		return ms, hosts
	}
	s.mu.Unlock()
	targets := []struct{ name, addr string }{
		{"Cloudflare 1.1.1.1", "1.1.1.1:443"},
		{"Google 8.8.8.8", "8.8.8.8:53"},
		{"ynm.hu", "ynm.hu:443"},
	}
	type res struct {
		name string
		ms   float64
		ok   bool
	}
	results := make([]res, len(targets))
	var wg sync.WaitGroup
	for i, t := range targets {
		wg.Add(1)
		go func(i int, name, addr string) {
			defer wg.Done()
			ms, ok := pingTCP(addr)
			results[i] = res{name, ms, ok}
		}(i, t.name, t.addr)
	}
	wg.Wait()
	var hosts []map[string]interface{}
	best := 0.0
	for _, r := range results {
		hosts = append(hosts, map[string]interface{}{"name": r.name, "ms": r.ms, "ok": r.ok})
		if r.ok && (best == 0 || r.ms < best) {
			best = r.ms
		}
	}
	s.mu.Lock()
	s.pingMs, s.pingHosts, s.pingAt = best, hosts, time.Now()
	s.mu.Unlock()
	return best, hosts
}

// --- Bot valós internet használat (Márkus, 2026-12-31) ---
// A főbot és a slave folyamatok TCP socketjeinek kernel számlálóit
// (ss -tinp bytes_sent/bytes_received) mintavételezzük 5 mp-enként,
// és delta alapján halmozzuk indulás óta. Így a lezárt kapcsolatok
// forgalma sem vész el, és nem a gép összes forgalma látszik botként.
// Internet = nyilvános peer IP; helyi = privát/loopback/link-local.

type botSocket struct {
	key      string
	internet bool
	rx, tx   uint64
}

type botNetState struct {
	mu                     sync.Mutex
	prev                   map[string]botSocket
	started                bool
	internetRx, internetTx uint64
	localRx, localTx       uint64
	rxBps, txBps           float64
	sockets                int
	prevCumRx, prevCumTx   uint64
	prevAt                 time.Time
}

var botNet botNetState
var botNetOnce sync.Once

func startBotNetSampler() {
	botNetOnce.Do(func() {
		go func() {
			sampleBotNet()
			ticker := time.NewTicker(5 * time.Second)
			defer ticker.Stop()
			for range ticker.C {
				sampleBotNet()
			}
		}()
	})
}

func botExeOf(pid int) string {
	exe, err := os.Readlink("/proc/" + strconv.Itoa(pid) + "/exe")
	if err != nil {
		return ""
	}
	return strings.TrimSuffix(exe, " (deleted)")
}

// parseBotSockets: ss -tinp kimenetből csak a bot könyvtárából futó
// folyamatok (főbot + slave-ek) socketjei.
func parseBotSockets(data []byte, botRoot string, exeOf func(int) string) []botSocket {
	var out []botSocket
	var pending *botSocket
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 6 && strings.Contains(line, "users:((") {
			pending = nil
			// Minden pid= előfordulás; ha bármelyik bot folyamat, számoljuk.
			rest := line
			isBot := false
			botPid := 0
			for {
				idx := strings.Index(rest, "pid=")
				if idx < 0 {
					break
				}
				rest = rest[idx+4:]
				end := 0
				for end < len(rest) && rest[end] >= '0' && rest[end] <= '9' {
					end++
				}
				if end == 0 {
					break
				}
				pid, err := strconv.Atoi(rest[:end])
				if err == nil {
					exe := exeOf(pid)
					if exe != "" && (exe == botRoot || strings.HasPrefix(exe, botRoot+"/")) {
						isBot = true
						botPid = pid
						break
					}
				}
				rest = rest[end:]
			}
			if !isBot {
				continue
			}
			local, peer := fields[3], fields[4]
			host, _, err := net.SplitHostPort(peer)
			if err != nil {
				host = peer
			}
			ip := net.ParseIP(host)
			internet := ip != nil && !ip.IsPrivate() && !ip.IsLoopback() &&
				!ip.IsLinkLocalUnicast() && !ip.IsLinkLocalMulticast() && !ip.IsMulticast() && !ip.IsUnspecified()
			pending = &botSocket{
				key:      strconv.Itoa(botPid) + "|" + local + "|" + peer,
				internet: internet,
			}
			continue
		}
		if pending != nil && strings.Contains(line, "bytes_sent:") {
			for _, f := range fields {
				if strings.HasPrefix(f, "bytes_sent:") {
					pending.tx, _ = strconv.ParseUint(strings.TrimPrefix(f, "bytes_sent:"), 10, 64)
				}
				if strings.HasPrefix(f, "bytes_received:") {
					pending.rx, _ = strconv.ParseUint(strings.TrimPrefix(f, "bytes_received:"), 10, 64)
				}
			}
			out = append(out, *pending)
			pending = nil
		}
	}
	return out
}

func (s *botNetState) apply(sockets []botSocket, now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.prev == nil {
		s.prev = map[string]botSocket{}
	}
	for _, sock := range sockets {
		var dRx, dTx uint64
		if old, ok := s.prev[sock.key]; ok && s.started {
			if sock.rx >= old.rx {
				dRx = sock.rx - old.rx
			} else {
				dRx = sock.rx
			}
			if sock.tx >= old.tx {
				dTx = sock.tx - old.tx
			} else {
				dTx = sock.tx
			}
		} else {
			// Első minta: a nyitott socketek számlálója az indulás óta
			// forgalom; új socket később: a nyitás óta forgalma.
			dRx, dTx = sock.rx, sock.tx
		}
		if sock.internet {
			s.internetRx += dRx
			s.internetTx += dTx
		} else {
			s.localRx += dRx
			s.localTx += dTx
		}
	}
	s.prev = map[string]botSocket{}
	for _, sock := range sockets {
		s.prev[sock.key] = sock
	}
	s.sockets = len(sockets)
	if s.started && !s.prevAt.IsZero() {
		if dt := now.Sub(s.prevAt).Seconds(); dt > 0 {
			s.rxBps = float64(s.internetRx-s.prevCumRx) / dt
			s.txBps = float64(s.internetTx-s.prevCumTx) / dt
		}
	}
	s.prevCumRx, s.prevCumTx, s.prevAt = s.internetRx, s.internetTx, now
	s.started = true
}

type botNetSnapshot struct {
	internetRx, internetTx, localRx, localTx uint64
	rxBps, txBps                             float64
	sockets                                  int
}

func (s *botNetState) snapshot() botNetSnapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	return botNetSnapshot{
		internetRx: s.internetRx, internetTx: s.internetTx,
		localRx: s.localRx, localTx: s.localTx,
		rxBps: s.rxBps, txBps: s.txBps, sockets: s.sockets,
	}
}

func sampleBotNet() {
	out, err := exec.Command("ss", "-tinp").Output()
	if err != nil {
		return
	}
	exe, err := os.Executable()
	if err != nil {
		return
	}
	sockets := parseBotSockets(out, filepath.Dir(exe), botExeOf)
	botNet.apply(sockets, time.Now())
}

// botMaxDurations: max uptime és max csatlakozási idő a bot_stats
// táblából, a jelenlegi uptime-mal korrigálva (mint a status plugin).
func (p *YnMApiPlugin) botMaxDurations(current time.Duration) (maxUptimeSec, maxConnectSec float64) {
	maxUptime, maxConnect := current, time.Duration(0)
	if p.client != nil && p.client.IsConnected() {
		maxConnect = current
	}
	if db, err := p.getDB(); err == nil && db != nil {
		var maxUptimeStr, maxConnectStr sql.NullString
		_ = db.QueryRow(`
		  SELECT bot_max_uptime, bot_max_connect_time
		  FROM bot_stats
		  WHERE key = 'YnM-Go'
		  LIMIT 1
		`).Scan(&maxUptimeStr, &maxConnectStr)
		if maxUptimeStr.Valid {
			if d, err := time.ParseDuration(maxUptimeStr.String); err == nil && d > maxUptime {
				maxUptime = d
			}
		}
		if maxConnectStr.Valid {
			if d, err := time.ParseDuration(maxConnectStr.String); err == nil && d > maxConnect {
				maxConnect = d
			}
		}
	}
	return maxUptime.Seconds(), maxConnect.Seconds()
}

func (p *YnMApiPlugin) handleSystemStats(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	now := time.Now()

	// CPU % két mérés különbségéből.
	cpuPct := 0.0
	if total, idle, ok := readProcStatCPU(); ok {
		sysState.mu.Lock()
		if sysState.prevCPU[0] > 0 && total > sysState.prevCPU[0] {
			dt := float64(total - sysState.prevCPU[0])
			di := float64(idle - sysState.prevCPU[1])
			cpuPct = 100 * (1 - di/dt)
		}
		sysState.prevCPU = [2]uint64{total, idle}
		sysState.mu.Unlock()
	}
	if cpuPct < 0 {
		cpuPct = 0
	}
	if cpuPct > 100 {
		cpuPct = 100
	}

	mem := readMeminfo()
	ramTotal := mem["MemTotal"]
	ramAvail := mem["MemAvailable"]
	ramUsed := uint64(0)
	if ramTotal > ramAvail {
		ramUsed = ramTotal - ramAvail
	}
	ramPct := 0.0
	if ramTotal > 0 {
		ramPct = 100 * float64(ramUsed) / float64(ramTotal)
	}
	swapTotal := mem["SwapTotal"]
	swapUsed := uint64(0)
	if swapTotal > mem["SwapFree"] {
		swapUsed = swapTotal - mem["SwapFree"]
	}

	load := []float64{0, 0, 0}
	if data, err := os.ReadFile("/proc/loadavg"); err == nil {
		f := strings.Fields(string(data))
		for i := 0; i < 3 && i < len(f); i++ {
			load[i], _ = strconv.ParseFloat(f[i], 64)
		}
	}
	uptimeSec := 0.0
	if data, err := os.ReadFile("/proc/uptime"); err == nil {
		f := strings.Fields(string(data))
		if len(f) > 0 {
			uptimeSec, _ = strconv.ParseFloat(f[0], 64)
		}
	}
	hostname, _ := os.Hostname()
	procs := 0
	if entries, err := os.ReadDir("/proc"); err == nil {
		for _, e := range entries {
			if _, err := strconv.Atoi(e.Name()); err == nil {
				procs++
			}
		}
	}
	// Tárhely: gyökér + bot könyvtár (ugyanaz lehet, dedupe eszközre).
	type diskInfo struct {
		Path  string  `json:"path"`
		Total uint64  `json:"total"`
		Used  uint64  `json:"used"`
		Free  uint64  `json:"free"`
		Pct   float64 `json:"pct"`
	}
	var disks []diskInfo
	seenDev := map[uint64]bool{}
	for _, path := range []string{"/", "."} {
		var st syscall.Statfs_t
		if err := syscall.Statfs(path, &st); err != nil {
			continue
		}
		var fi syscall.Stat_t
		dev := uint64(0)
		if err := syscall.Stat(path, &fi); err == nil {
			dev = uint64(fi.Dev)
		}
		if dev != 0 && seenDev[dev] {
			continue
		}
		seenDev[dev] = true
		total := st.Blocks * uint64(st.Bsize)
		free := st.Bavail * uint64(st.Bsize)
		used := total - st.Bfree*uint64(st.Bsize)
		pct := 0.0
		if total > 0 {
			pct = 100 * float64(used) / float64(total)
		}
		label := path
		if path == "." {
			label = "YnM-Go"
		}
		disks = append(disks, diskInfo{label, total, used, free, pct})
	}

	ifaces := readNetDev()
	var rxTotal, txTotal uint64
	for _, i := range ifaces {
		rxTotal += i.Rx
		txTotal += i.Tx
	}
	rxBps, txBps := 0.0, 0.0
	sysState.mu.Lock()
	if !sysState.prevAt.IsZero() {
		dt := now.Sub(sysState.prevAt).Seconds()
		if dt > 0.2 {
			if rxTotal >= sysState.prevNet[0] {
				rxBps = float64(rxTotal-sysState.prevNet[0]) / dt
			}
			if txTotal >= sysState.prevNet[1] {
				txBps = float64(txTotal-sysState.prevNet[1]) / dt
			}
			sysState.prevNet = [2]uint64{rxTotal, txTotal}
			sysState.prevAt = now
		}
	} else {
		sysState.prevNet = [2]uint64{rxTotal, txTotal}
		sysState.prevAt = now
	}
	sysState.mu.Unlock()

	pingMs, pingHosts := sysState.measurePing()

	// Bot saját fogyasztás.
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	botRSS := uint64(0)
	if data, err := os.ReadFile("/proc/self/status"); err == nil {
		for _, line := range strings.Split(string(data), "\n") {
			if strings.HasPrefix(line, "VmRSS:") {
				f := strings.Fields(line)
				if len(f) >= 2 {
					v, _ := strconv.ParseUint(f[1], 10, 64)
					botRSS = v * 1024
				}
			}
		}
	}

	botNetSnap := botNet.snapshot()
	botUptime := time.Since(p.startTime)
	botMaxUptimeSec, botMaxConnectSec := p.botMaxDurations(botUptime)

	sample := systemSample{At: now.Unix(), CPU: cpuPct, RAM: ramPct, RxBps: rxBps, TxBps: txBps, PingMs: pingMs,
		BotRxBps: botNetSnap.rxBps, BotTxBps: botNetSnap.txBps}
	sysState.mu.Lock()
	if len(sysState.history) == 0 || now.Unix()-sysState.history[len(sysState.history)-1].At >= 2 {
		sysState.history = append(sysState.history, sample)
		if len(sysState.history) > 90 {
			sysState.history = sysState.history[len(sysState.history)-90:]
		}
	}
	history := append([]systemSample{}, sysState.history...)
	sysState.mu.Unlock()

	json.NewEncoder(w).Encode(map[string]interface{}{
		"success": true, "at": now.Unix(), "hostname": hostname,
		"cpu_pct": cpuPct, "cpu_cores": runtime.NumCPU(),
		"load": load, "uptime_sec": uptimeSec, "processes": procs,
		"ram_total": ramTotal, "ram_used": ramUsed, "ram_pct": ramPct,
		"swap_total": swapTotal, "swap_used": swapUsed,
		"disks":        disks,
		"net_rx_bytes": rxTotal, "net_tx_bytes": txTotal,
		"net_rx_bps": rxBps, "net_tx_bps": txBps, "interfaces": ifaces,
		"ping_ms": pingMs, "ping_hosts": pingHosts,
		"bot_rss": botRSS, "bot_heap": ms.Alloc, "bot_goroutines": runtime.NumGoroutine(),
		"bot_uptime_sec":     botUptime.Seconds(),
		"bot_max_uptime_sec": botMaxUptimeSec, "bot_max_connect_sec": botMaxConnectSec,
		"bot_internet_rx_bytes": botNetSnap.internetRx, "bot_internet_tx_bytes": botNetSnap.internetTx,
		"bot_internet_rx_bps": botNetSnap.rxBps, "bot_internet_tx_bps": botNetSnap.txBps,
		"bot_local_rx_bytes": botNetSnap.localRx, "bot_local_tx_bytes": botNetSnap.localTx,
		"bot_sockets": botNetSnap.sockets,
		"history":     history,
	})
}
