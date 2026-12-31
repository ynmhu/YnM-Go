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
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/shirou/gopsutil/disk"

	"git.ynm.hu/markus/YnM-Go/YnMConfig"
)

// Lemez telítettség figyelés Radarr/Sonarr API health + root folder
// szabad hely adatok alapján, helyi mount mérettel kiegészítve.
// Figyelmeztetés: >=95% vagy <20 GB szabad.
// Kritikus: >=98% vagy <10 GB szabad -> azonnali IRC riasztás és
// a tele lemezre töltő Transmission torrentek szüneteltetése (RPC).
// Este 18-20 között napi egyszer összefoglaló #Magyar/#YnM csatornára.

type diskCapacity struct {
	Mount       string
	Total       uint64
	Free        uint64
	UsedPercent float64
	Level       string // ok | warn | crit
	Source      string
}

type diskCapacityState struct {
	LastEvening  string            `json:"last_evening"`
	LastCritical map[string]string `json:"last_critical"`
	LastHealth   string            `json:"last_health"`
}

const diskCapacityStateFile = "data/disk_capacity_state.json"

func diskCapacityLevel(usedPercent float64, freeGB float64, warnPct, critPct, warnGB, critGB float64) string {
	if usedPercent >= critPct || freeGB < critGB {
		return "crit"
	}
	if usedPercent >= warnPct || freeGB < warnGB {
		return "warn"
	}
	return "ok"
}

func inEveningWindow(hour, start, end int) bool {
	return hour >= start && hour < end
}

func downloadDirOnMount(dir, mount string) bool {
	dir = filepath.Clean(dir)
	mount = filepath.Clean(mount)
	return dir == mount || strings.HasPrefix(dir, mount+"/")
}

func (p *DiskMonitorPlugin) loadCapacityState() {
	p.capacityState = diskCapacityState{LastCritical: map[string]string{}}
	data, err := os.ReadFile(diskCapacityStateFile)
	if err != nil {
		return
	}
	_ = json.Unmarshal(data, &p.capacityState)
	if p.capacityState.LastCritical == nil {
		p.capacityState.LastCritical = map[string]string{}
	}
}

func (p *DiskMonitorPlugin) saveCapacityState() {
	data, err := json.Marshal(p.capacityState)
	if err != nil {
		return
	}
	tmp := diskCapacityStateFile + ".tmp"
	if os.WriteFile(tmp, data, 0644) == nil {
		_ = os.Rename(tmp, diskCapacityStateFile)
	}
}

type arrRootFolder struct {
	Path       string `json:"path"`
	FreeSpace  int64  `json:"freeSpace"`
	Accessible bool   `json:"accessible"`
}

type arrHealth struct {
	Type    string `json:"type"`
	Message string `json:"message"`
	Source  string `json:"source"`
}

func arrGet(url, key, path string, out interface{}) error {
	req, err := http.NewRequest(http.MethodGet, strings.TrimRight(url, "/")+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("X-Api-Key", key)
	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

// fetchArrCapacity: Radarr+Sonarr root folder szabad hely lemezenként és
// lemezzel kapcsolatos health üzenetek (a piros health jelzések forrása).
func (p *DiskMonitorPlugin) fetchArrCapacity() (map[string]int64, []string) {
	freeByDisk := map[string]int64{}
	var issues []string
	apps := []struct{ name, url, key string }{
		{"Radarr", p.arr.RadarrURL, p.arr.RadarrAPIKey},
		{"Sonarr", p.arr.SonarrURL, p.arr.SonarrAPIKey},
	}
	for _, app := range apps {
		if app.url == "" || app.key == "" {
			continue
		}
		var roots []arrRootFolder
		if err := arrGet(app.url, app.key, "/api/v3/rootfolder", &roots); err != nil {
			log.Printf("[DiskMonitor] %s rootfolder hiba: %v", app.name, err)
		} else {
			for _, r := range roots {
				parts := strings.Split(strings.Trim(r.Path, "/"), "/")
				if len(parts) < 2 || parts[0] != "media" {
					continue
				}
				mount := "/media/" + parts[1]
				if cur, ok := freeByDisk[mount]; !ok || r.FreeSpace < cur {
					freeByDisk[mount] = r.FreeSpace
				}
			}
		}
		var health []arrHealth
		if err := arrGet(app.url, app.key, "/api/v3/health", &health); err != nil {
			log.Printf("[DiskMonitor] %s health hiba: %v", app.name, err)
		} else {
			for _, h := range health {
				text := strings.ToLower(h.Source + " " + h.Message)
				if strings.Contains(text, "disk") || strings.Contains(text, "space") ||
					strings.Contains(text, "root folder") || strings.Contains(text, "free") {
					issues = append(issues, fmt.Sprintf("%s: %s", app.name, h.Message))
				}
			}
		}
	}
	return freeByDisk, issues
}

func (p *DiskMonitorPlugin) capacityChannels() []string {
	if len(p.config.CapacityChannels) > 0 {
		return p.config.CapacityChannels
	}
	return []string{"#Magyar", "#YnM"}
}

func (p *DiskMonitorPlugin) sendCapacityAlert(msg string) {
	log.Printf("[DiskMonitor] %s", msg)
	wa := SendWhatsAppAlert(msg)
	for _, ch := range p.capacityChannels() {
		if wa && strings.EqualFold(ch, "#Magyar") {
			continue // WhatsApp csoport már megkapta, ne duplázzon relay
		}
		if p.bot != nil {
			p.bot.SendMessage(ch, msg)
		}
	}
}

func formatDiskCapacity(c diskCapacity) string {
	icon := "✅"
	if c.Level == "warn" {
		icon = "⚠️"
	} else if c.Level == "crit" {
		icon = "🚨"
	}
	return fmt.Sprintf("%s %s %.0f%% tele, szabad %.1f GB", icon, filepath.Base(c.Mount), c.UsedPercent, float64(c.Free)/1e9)
}

// pauseTransmissionOnDisk: kritikus lemezre töltő, még nem kész
// torrentek szüneteltetése Transmission RPC torrent-stop-pal.
// Semmit nem töröl. RPC hitelesítés nélkül hibát ad vissza.
func (p *DiskMonitorPlugin) pauseTransmissionOnDisk(mount string) (int, error) {
	if p.trans.Username == "" || p.trans.Password == "" {
		return 0, fmt.Errorf("Transmission RPC felhasználó/jelszó nincs a bot configban")
	}
	rpcURL := p.trans.RPCURL
	if rpcURL == "" {
		rpcURL = "http://192.168.0.152:9091/transmission/rpc"
	}
	sessionID := ""
	call := func(payload string) ([]byte, error) {
		for attempt := 0; attempt < 2; attempt++ {
			req, err := http.NewRequest(http.MethodPost, rpcURL, bytes.NewReader([]byte(payload)))
			if err != nil {
				return nil, err
			}
			req.Header.Set("Content-Type", "application/json")
			auth := base64.StdEncoding.EncodeToString([]byte(p.trans.Username + ":" + p.trans.Password))
			req.Header.Set("Authorization", "Basic "+auth)
			if sessionID != "" {
				req.Header.Set("X-Transmission-Session-Id", sessionID)
			}
			client := &http.Client{Timeout: 10 * time.Second}
			resp, err := client.Do(req)
			if err != nil {
				return nil, err
			}
			data, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			if resp.StatusCode == http.StatusConflict {
				sessionID = resp.Header.Get("X-Transmission-Session-Id")
				continue
			}
			if resp.StatusCode != http.StatusOK {
				return nil, fmt.Errorf("RPC HTTP %d", resp.StatusCode)
			}
			return data, nil
		}
		return nil, fmt.Errorf("RPC session kézfogás sikertelen")
	}

	data, err := call(`{"method":"torrent-get","arguments":{"fields":["id","name","downloadDir","percentDone","status"]}}`)
	if err != nil {
		return 0, err
	}
	var rpc struct {
		Result    string `json:"result"`
		Arguments struct {
			Torrents []struct {
				ID          int     `json:"id"`
				Name        string  `json:"name"`
				DownloadDir string  `json:"downloadDir"`
				PercentDone float64 `json:"percentDone"`
				Status      int     `json:"status"`
			} `json:"torrents"`
		} `json:"arguments"`
	}
	if err := json.Unmarshal(data, &rpc); err != nil {
		return 0, err
	}
	var ids []int
	for _, t := range rpc.Arguments.Torrents {
		// status 0 = stopped; kész torrentet nem állítunk le.
		if t.PercentDone < 1.0 && t.Status != 0 && downloadDirOnMount(t.DownloadDir, mount) {
			ids = append(ids, t.ID)
		}
	}
	if len(ids) == 0 {
		return 0, nil
	}
	idsJSON, _ := json.Marshal(ids)
	if _, err := call(fmt.Sprintf(`{"method":"torrent-stop","arguments":{"ids":%s}}`, idsJSON)); err != nil {
		return 0, err
	}
	return len(ids), nil
}

func (p *DiskMonitorPlugin) checkCapacity() {
	cfg := p.config
	arrFree, healthIssues := p.fetchArrCapacity()

	var caps []diskCapacity
	for _, mount := range cfg.Mounts {
		base := filepath.Base(mount)
		if len(base) != 2 || base[0] != 'F' || base[1] < '1' || base[1] > '8' || filepath.Dir(mount) != "/media" {
			continue
		}
		usage, err := disk.Usage(mount)
		if err != nil || usage.Total == 0 {
			continue
		}
		free := usage.Free
		source := "helyi"
		if af, ok := arrFree[mount]; ok && af >= 0 {
			free = uint64(af)
			source = "Radarr/Sonarr API"
		}
		usedPct := 100 * (1 - float64(free)/float64(usage.Total))
		level := diskCapacityLevel(usedPct, float64(free)/1e9,
			cfg.CapacityWarnPercent, cfg.CapacityCritPercent, cfg.CapacityWarnFreeGB, cfg.CapacityCritFreeGB)
		caps = append(caps, diskCapacity{Mount: mount, Total: usage.Total, Free: free,
			UsedPercent: usedPct, Level: level, Source: source})
	}
	sort.Slice(caps, func(i, j int) bool { return caps[i].Mount < caps[j].Mount })

	p.mutex.Lock()
	if p.lastCapacity == nil {
		p.lastCapacity = map[string]diskCapacity{}
	}
	for _, c := range caps {
		p.lastCapacity[c.Mount] = c
	}
	p.mutex.Unlock()

	now := time.Now()
	today := now.Format("2006-01-02")
	mention := cfg.CapacityMention
	// Highlight the owner's real IRC nick (ML), never the full name:
	// "@Márkus Lajos" highlights nobody. The WhatsApp relay converts
	// @ML into a real WhatsApp @mention of the owner identity.
	if mention == "" || mention == "@Márkus Lajos" || mention == "@Markus Lajos" {
		mention = "@ML"
	}
	changed := false

	// Kritikus: azonnali riasztás + letöltés szüneteltetés az adott lemezre.
	for _, c := range caps {
		if c.Level != "crit" || p.capacityState.LastCritical[c.Mount] == today {
			continue
		}
		paused, err := p.pauseTransmissionOnDisk(c.Mount)
		pauseText := fmt.Sprintf("letöltések szüneteltetve erre a lemezre (%d torrent)", paused)
		if err != nil {
			pauseText = "letöltés szüneteltetése nem sikerült: " + err.Error()
		}
		p.sendCapacityAlert(fmt.Sprintf("∿∿🤖∿∿ 🚨 %s baj van: %s kritikus, %s. %s.",
			mention, filepath.Base(c.Mount), formatDiskCapacity(c), pauseText))
		p.capacityState.LastCritical[c.Mount] = today
		changed = true
	}

	// Health piros jelzés lemezről: azonnal, naponta egyszer.
	if len(healthIssues) > 0 && p.capacityState.LastHealth != today {
		p.sendCapacityAlert(fmt.Sprintf("∿∿🤖∿∿ 🚨 %s baj van: Radarr/Sonarr health lemez jelzés: %s",
			mention, strings.Join(healthIssues, " | ")))
		p.capacityState.LastHealth = today
		changed = true
	}

	// Este 18-20: napi egyszer összefoglaló a figyelmeztető/kritikus lemezekről.
	if inEveningWindow(now.Hour(), cfg.CapacityEveningStart, cfg.CapacityEveningEnd) &&
		p.capacityState.LastEvening != today {
		var bad []string
		for _, c := range caps {
			if c.Level != "ok" {
				bad = append(bad, formatDiskCapacity(c))
			}
		}
		if len(bad) > 0 || len(healthIssues) > 0 {
			msg := fmt.Sprintf("∿∿🤖∿∿ ⚠️ %s baj van, lemez telítettség: %s",
				mention, strings.Join(bad, " | "))
			if len(healthIssues) > 0 {
				msg += " | Health: " + strings.Join(healthIssues, " | ")
			}
			p.sendCapacityAlert(msg)
			p.capacityState.LastEvening = today
			changed = true
		}
	}

	if changed {
		p.saveCapacityState()
	}
}

var _ = YnMConfig.ArrConfig{}
