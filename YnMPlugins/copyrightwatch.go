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
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf16"

	"git.ynm.hu/markus/YnM-Go/YnMConfig"
	"git.ynm.hu/markus/YnM-Go/YnMIrC"
)

// CopyrightWatchPlugin: új audio fájlokat figyel a legszebbnotak.hu
// MP3 mappájában, és ha egy feltöltés jogvédettnek tűnik, jelez az
// IRC csatornákon (#Magyar, #YnM). Fájlt NEM töröl.
//
// Ellenőrzés (jelzés, nem jogi bizonyosság):
//  1. AcoustID ujjlenyomat (fpcalc) – ha van API kulcs és fpcalc,
//     ismert felvétel egyezése erős jelzés.
//  2. ID3 metaadatok – copyright/kiadó mező, illetve előadó+cím.
//  3. Fájlnév "Előadó - Cím" minta.
//
// Első induláskor a meglévő fájlok alapállapotként rögzülnek,
// róluk nem megy jelzés, csak az ezután érkezőkről.
type CopyrightWatchPlugin struct {
	bot      *YnMIrC.Client
	cfg      YnMConfig.CopyrightWatchConfig
	channels []string
	interval time.Duration

	mu      sync.Mutex
	seen    map[string]copyrightSeen
	started bool
	stop    chan struct{}
}

type copyrightSeen struct {
	Size    int64 `json:"size"`
	ModUnix int64 `json:"mod_unix"`
}

type copyrightState struct {
	Files map[string]copyrightSeen `json:"files"`
}

func NewCopyrightWatchPlugin(bot *YnMIrC.Client, cfg *YnMConfig.Config) *CopyrightWatchPlugin {
	c := cfg.CopyrightWatch
	if c.WatchDir == "" {
		c.WatchDir = "/media/F5/zsolt/mp3"
	}
	if len(c.Channels) == 0 {
		c.Channels = []string{"#Magyar", "#YnM"}
	}
	if c.StateFile == "" {
		c.StateFile = "data/copyright_watch_seen.json"
	}
	if c.FpcalcPath == "" {
		c.FpcalcPath = "/usr/bin/fpcalc"
	}
	if c.ScoreThreshold <= 0 {
		c.ScoreThreshold = 0.8
	}
	if len(c.SupportedExt) == 0 {
		c.SupportedExt = []string{".mp3", ".flac", ".wav", ".m4a", ".aac", ".ogg"}
	}
	interval, err := time.ParseDuration(c.Interval)
	if err != nil || interval < 10*time.Second {
		interval = 60 * time.Second
	}
	var chans []string
	for _, ch := range c.Channels {
		ch = strings.TrimSpace(ch)
		if ch == "" {
			continue
		}
		if !strings.HasPrefix(ch, "#") {
			ch = "#" + ch
		}
		chans = append(chans, ch)
	}
	return &CopyrightWatchPlugin{
		bot: bot, cfg: c, channels: chans, interval: interval,
		seen: make(map[string]copyrightSeen), stop: make(chan struct{}),
	}
}

func (p *CopyrightWatchPlugin) Name() string { return "CopyrightWatch" }

func (p *CopyrightWatchPlugin) HandleMessage(msg YnMIrC.Message) string {
	if strings.TrimSpace(msg.Text) == "!jogvedelem" {
		return fmt.Sprintf("🛡️ Jogvédettség figyelő: mappa %s | csatornák %s | ismert fájlok %d | AcoustID %s",
			p.cfg.WatchDir, strings.Join(p.channels, ", "), len(p.seen), p.acoustIDStatus())
	}
	return ""
}

func (p *CopyrightWatchPlugin) OnTick() []YnMIrC.Message { return nil }

func (p *CopyrightWatchPlugin) acoustIDStatus() string {
	if p.cfg.AcoustIDAPIKey == "" {
		return "nincs API kulcs (csak metaadat)"
	}
	if _, err := os.Stat(p.cfg.FpcalcPath); err != nil {
		return "fpcalc hiányzik (csak metaadat)"
	}
	return "aktív"
}

func (p *CopyrightWatchPlugin) Start() {
	p.mu.Lock()
	if p.started {
		p.mu.Unlock()
		return
	}
	p.started = true
	p.mu.Unlock()
	log.Printf("[CopyrightWatch] indul: mappa=%s csatornák=%v intervallum=%s AcoustID=%s",
		p.cfg.WatchDir, p.channels, p.interval, p.acoustIDStatus())
	go p.loop()
}

func (p *CopyrightWatchPlugin) Stop() {
	select {
	case <-p.stop:
	default:
		close(p.stop)
	}
}

func (p *CopyrightWatchPlugin) loop() {
	p.scan(true)
	ticker := time.NewTicker(p.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			p.scan(false)
		case <-p.stop:
			return
		}
	}
}

func (p *CopyrightWatchPlugin) loadState() bool {
	data, err := os.ReadFile(p.cfg.StateFile)
	if err != nil {
		return false
	}
	var st copyrightState
	if json.Unmarshal(data, &st) != nil || st.Files == nil {
		return false
	}
	p.seen = st.Files
	return true
}

func (p *CopyrightWatchPlugin) saveState() {
	data, err := json.Marshal(copyrightState{Files: p.seen})
	if err != nil {
		return
	}
	tmp := p.cfg.StateFile + ".tmp"
	if os.WriteFile(tmp, data, 0644) == nil {
		_ = os.Rename(tmp, p.cfg.StateFile)
	}
}

func (p *CopyrightWatchPlugin) supported(path string) bool {
	lower := strings.ToLower(path)
	for _, ext := range p.cfg.SupportedExt {
		if strings.HasSuffix(lower, strings.ToLower(ext)) {
			return true
		}
	}
	return false
}

func (p *CopyrightWatchPlugin) scan(first bool) {
	p.mu.Lock()
	defer p.mu.Unlock()

	hadState := true
	if first {
		hadState = p.loadState()
	}

	current := make(map[string]copyrightSeen)
	var fresh []string
	_ = filepath.WalkDir(p.cfg.WatchDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !p.supported(path) {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		cur := copyrightSeen{Size: info.Size(), ModUnix: info.ModTime().Unix()}
		current[path] = cur
		old, known := p.seen[path]
		if !known || old != cur {
			// Feltöltés közben lévő fájlt várjuk meg: friss módosításnál
			// csak a következő körben ellenőrizzük.
			if time.Since(info.ModTime()) < 15*time.Second && hadState {
				current[path] = old // maradjon "új" a következő körre
				if !known {
					delete(current, path)
				}
				return nil
			}
			fresh = append(fresh, path)
		}
		return nil
	})

	if first && !hadState {
		p.seen = current
		p.saveState()
		log.Printf("[CopyrightWatch] alapállapot rögzítve: %d meglévő fájl, róluk nincs jelzés", len(current))
		return
	}

	sort.Strings(fresh)
	for _, path := range fresh {
		p.checkFile(path)
	}
	p.seen = current
	p.saveState()
	if len(fresh) > 0 {
		log.Printf("[CopyrightWatch] %d új/módosult fájl ellenőrizve", len(fresh))
	}
}

type copyrightVerdict struct {
	Suspect bool
	Artist  string
	Title   string
	Reasons []string
}

func (p *CopyrightWatchPlugin) checkFile(path string) {
	v := p.evaluate(path)
	rel, err := filepath.Rel(p.cfg.WatchDir, path)
	if err != nil {
		rel = filepath.Base(path)
	}
	if !v.Suspect {
		log.Printf("[CopyrightWatch] új fájl, nincs jogvédettség jel: %s", rel)
		return
	}
	who := strings.TrimSpace(v.Artist + " - " + v.Title)
	if who == "-" {
		who = filepath.Base(path)
	}
	msg := fmt.Sprintf("⚠️ Jogvédettnek tűnő zene került fel: %s | fájl: %s | ok: %s",
		who, rel, strings.Join(v.Reasons, "; "))
	log.Printf("[CopyrightWatch] %s", msg)
	for _, ch := range p.channels {
		p.bot.SendMessage(ch, msg)
	}
}

func (p *CopyrightWatchPlugin) evaluate(path string) copyrightVerdict {
	var v copyrightVerdict
	meta := readID3(path)
	v.Artist = meta["artist"]
	v.Title = meta["title"]

	if meta["copyright"] != "" {
		v.Suspect = true
		v.Reasons = append(v.Reasons, "copyright metaadat: "+meta["copyright"])
	}
	if meta["publisher"] != "" {
		v.Suspect = true
		v.Reasons = append(v.Reasons, "kiadó metaadat: "+meta["publisher"])
	}
	if v.Artist != "" && v.Title != "" {
		v.Suspect = true
		v.Reasons = append(v.Reasons, "előadó+cím metaadat ismert felvételre utal")
	}

	if v.Artist == "" || v.Title == "" {
		base := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
		if parts := strings.SplitN(base, " - ", 2); len(parts) == 2 &&
			len(strings.TrimSpace(parts[0])) > 1 && len(strings.TrimSpace(parts[1])) > 1 {
			if v.Artist == "" {
				v.Artist = strings.TrimSpace(parts[0])
			}
			if v.Title == "" {
				v.Title = strings.TrimSpace(parts[1])
			}
			v.Suspect = true
			v.Reasons = append(v.Reasons, "fájlnév előadó - cím minta")
		}
	}

	if artist, title, score, ok := p.acoustIDLookup(path); ok {
		v.Suspect = true
		if artist != "" {
			v.Artist = artist
		}
		if title != "" {
			v.Title = title
		}
		v.Reasons = append([]string{fmt.Sprintf("AcoustID egyezés ismert felvétellel (%.2f)", score)}, v.Reasons...)
	}
	return v
}

func (p *CopyrightWatchPlugin) acoustIDLookup(path string) (string, string, float64, bool) {
	if p.cfg.AcoustIDAPIKey == "" {
		return "", "", 0, false
	}
	if _, err := os.Stat(p.cfg.FpcalcPath); err != nil {
		return "", "", 0, false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, p.cfg.FpcalcPath, "-json", "-length", "120", path)
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		log.Printf("[CopyrightWatch] fpcalc hiba %s: %v", filepath.Base(path), err)
		return "", "", 0, false
	}
	var fp struct {
		Duration    float64 `json:"duration"`
		Fingerprint string  `json:"fingerprint"`
	}
	if json.Unmarshal(out.Bytes(), &fp) != nil || fp.Fingerprint == "" {
		return "", "", 0, false
	}
	form := url.Values{
		"client":      {p.cfg.AcoustIDAPIKey},
		"duration":    {fmt.Sprintf("%.0f", fp.Duration)},
		"fingerprint": {fp.Fingerprint},
		"meta":        {"recordings"},
	}
	client := &http.Client{Timeout: 20 * time.Second}
	resp, err := client.PostForm("https://api.acoustid.org/v2/lookup", form)
	if err != nil {
		log.Printf("[CopyrightWatch] AcoustID API hiba: %v", err)
		return "", "", 0, false
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	var result struct {
		Results []struct {
			Score      float64 `json:"score"`
			Recordings []struct {
				Title   string `json:"title"`
				Artists []struct {
					Name string `json:"name"`
				} `json:"artists"`
			} `json:"recordings"`
		} `json:"results"`
	}
	if json.Unmarshal(body, &result) != nil {
		return "", "", 0, false
	}
	for _, r := range result.Results {
		if r.Score >= p.cfg.ScoreThreshold && len(r.Recordings) > 0 {
			rec := r.Recordings[0]
			artist := ""
			if len(rec.Artists) > 0 {
				artist = rec.Artists[0].Name
			}
			return artist, rec.Title, r.Score, true
		}
	}
	return "", "", 0, false
}

// readID3: ID3v2 (TIT2/TPE1/TCOM/TPUB/TCOP) és ID3v1 olvasás,
// külső könyvtár nélkül.
func readID3(path string) map[string]string {
	meta := map[string]string{}
	f, err := os.Open(path)
	if err != nil {
		return meta
	}
	defer f.Close()

	header := make([]byte, 10)
	if _, err := io.ReadFull(f, header); err == nil && string(header[:3]) == "ID3" {
		version := header[3]
		size := int(header[6]&0x7f)<<21 | int(header[7]&0x7f)<<14 |
			int(header[8]&0x7f)<<7 | int(header[9]&0x7f)
		if size > 0 && size < 10*1024*1024 {
			tag := make([]byte, size)
			if _, err := io.ReadFull(f, tag); err == nil {
				parseID3v2Frames(tag, version, meta)
			}
		}
	}

	if len(meta) == 0 {
		if info, err := f.Stat(); err == nil && info.Size() > 128 {
			tail := make([]byte, 128)
			if _, err := f.ReadAt(tail, info.Size()-128); err == nil && string(tail[:3]) == "TAG" {
				meta["title"] = strings.TrimRight(string(tail[3:33]), "\x00 ")
				meta["artist"] = strings.TrimRight(string(tail[33:63]), "\x00 ")
			}
		}
	}
	for k, v := range meta {
		if strings.TrimSpace(v) == "" {
			delete(meta, k)
		}
	}
	return meta
}

func parseID3v2Frames(tag []byte, version byte, meta map[string]string) {
	fields := map[string]string{
		"TIT2": "title", "TPE1": "artist", "TCOM": "composer",
		"TPUB": "publisher", "TCOP": "copyright",
	}
	pos := 0
	for pos+10 <= len(tag) {
		id := string(tag[pos : pos+4])
		if id[0] == 0 {
			break
		}
		var frameSize int
		if version >= 4 {
			frameSize = int(tag[pos+4]&0x7f)<<21 | int(tag[pos+5]&0x7f)<<14 |
				int(tag[pos+6]&0x7f)<<7 | int(tag[pos+7]&0x7f)
		} else {
			frameSize = int(binary.BigEndian.Uint32(tag[pos+4 : pos+8]))
		}
		pos += 10
		if frameSize <= 0 || pos+frameSize > len(tag) {
			break
		}
		if key, ok := fields[id]; ok {
			meta[key] = decodeID3Text(tag[pos : pos+frameSize])
		}
		pos += frameSize
	}
}

func decodeID3Text(data []byte) string {
	if len(data) == 0 {
		return ""
	}
	enc, payload := data[0], data[1:]
	switch enc {
	case 0: // ISO-8859-1
		runes := make([]rune, len(payload))
		for i, b := range payload {
			runes[i] = rune(b)
		}
		return strings.TrimRight(string(runes), "\x00 ")
	case 1: // UTF-16 BOM
		if len(payload) < 2 {
			return ""
		}
		var order binary.ByteOrder = binary.BigEndian
		if payload[0] == 0xff && payload[1] == 0xfe {
			order = binary.LittleEndian
		}
		payload = payload[2:]
		u16 := make([]uint16, len(payload)/2)
		for i := range u16 {
			u16[i] = order.Uint16(payload[i*2:])
		}
		return strings.TrimRight(string(utf16.Decode(u16)), "\x00 ")
	case 2: // UTF-16BE
		u16 := make([]uint16, len(payload)/2)
		for i := range u16 {
			u16[i] = binary.BigEndian.Uint16(payload[i*2:])
		}
		return strings.TrimRight(string(utf16.Decode(u16)), "\x00 ")
	default: // UTF-8
		return strings.TrimRight(string(payload), "\x00 ")
	}
}
