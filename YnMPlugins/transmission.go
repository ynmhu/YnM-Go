// ==================================================
//
//	Szerzői jog © 2025 Markus (markus@ynm.hu)
//	https://ynm.hu   – főoldal
//	https://forum.ynm.hu   – hivatalos fórum
//	https://ynm-go.ynm.hu – bot oldala és dokumentáció
//
//	Minden jog fenntartva. A kód Markus tulajdona, tilos terjeszteni vagy
//	módosítani a szerző írásos engedélye nélkül.
//
//	Ez a fájl a YnM-Go IRC-bot rendszerének része.
//
// ==================================================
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
	"strconv"
	"strings"
	"sync"
	"time"

	"git.ynm.hu/markus/YnM-Go/YnMConfig"
	"git.ynm.hu/markus/YnM-Go/YnMIrC"
)

// TransmissionPlugin: a Transmission letöltéseit figyeli, és új
// letöltés indulásakor, illetve befejezéskor jelez az IRC
// csatornákon (#Magyar, #YnM).
//
// Adatforrás:
//  1. Transmission RPC (http://192.168.0.152:9091/transmission/rpc),
//     ha a configban van felhasználónév+jelszó.
//  2. Egyébként a Transmission resume/torrent mappája read-only
//     bind mounton keresztül (bencode fájlok), így jelszó nélkül
//     is működik, és semmit nem módosít a letöltéseken.
//
// Első induláskor a meglévő torrentek alapállapotként rögzülnek,
// róluk nem megy jelzés, csak az ezután indulókról.
type TransmissionPlugin struct {
	bot      *YnMIrC.Client
	cfg      YnMConfig.TransmissionConfig
	channels []string
	interval time.Duration
	client   *http.Client

	mu        sync.Mutex
	seen      map[string]transmissionSeen
	started   bool
	stop      chan struct{}
	sessionID string
	lastErr   string
}

type transmissionSeen struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
	Done bool   `json:"done"`
}

type transmissionState struct {
	Torrents map[string]transmissionSeen `json:"torrents"`
}

type transmissionTorrent struct {
	Hash string
	Name string
	Size int64
	Done bool
}

func NewTransmissionPlugin(bot *YnMIrC.Client, cfg *YnMConfig.Config) *TransmissionPlugin {
	c := cfg.Transmission
	if c.RPCURL == "" {
		c.RPCURL = "http://192.168.0.152:9091/transmission/rpc"
	}
	if len(c.Channels) == 0 {
		c.Channels = []string{"#Magyar", "#YnM"}
	}
	if c.StateFile == "" {
		c.StateFile = "data/transmission_seen.json"
	}
	if c.ResumeDir == "" {
		c.ResumeDir = "/media/transmission-resume"
	}
	if c.TorrentDir == "" {
		c.TorrentDir = "/media/transmission-torrents"
	}
	if c.JSONFile == "" {
		c.JSONFile = "/media/x/transmission-watch/torrents.json"
	}
	interval, err := time.ParseDuration(c.Interval)
	if err != nil || interval < 15*time.Second {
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
	return &TransmissionPlugin{
		bot: bot, cfg: c, channels: chans, interval: interval,
		client: &http.Client{Timeout: 10 * time.Second},
		seen:   make(map[string]transmissionSeen),
		stop:   make(chan struct{}),
	}
}

func (p *TransmissionPlugin) Name() string { return "Transmission" }

func (p *TransmissionPlugin) HandleMessage(msg YnMIrC.Message) string {
	if strings.TrimSpace(msg.Text) == "!transmission" {
		p.mu.Lock()
		defer p.mu.Unlock()
		done := 0
		for _, t := range p.seen {
			if t.Done {
				done++
			}
		}
		src := "Transmission lista fájl"
		if p.cfg.Username != "" && p.cfg.Password != "" {
			src = "RPC"
		}
		return fmt.Sprintf("🎬 Transmission figyelő: %d torrent (%d kész, %d folyamatban) | forrás: %s | csatornák: %s",
			len(p.seen), done, len(p.seen)-done, src, strings.Join(p.channels, ", "))
	}
	return ""
}

func (p *TransmissionPlugin) OnTick() []YnMIrC.Message { return nil }

func (p *TransmissionPlugin) Start() {
	p.mu.Lock()
	if p.started {
		p.mu.Unlock()
		return
	}
	p.started = true
	p.mu.Unlock()
	src := "lista fájl " + p.cfg.JSONFile
	if p.cfg.Username != "" && p.cfg.Password != "" {
		src = "RPC " + p.cfg.RPCURL
	}
	log.Printf("[Transmission] indul: forrás=%s csatornák=%v intervallum=%s", src, p.channels, p.interval)
	go p.loop()
}

func (p *TransmissionPlugin) Stop() {
	select {
	case <-p.stop:
	default:
		close(p.stop)
	}
}

func (p *TransmissionPlugin) loop() {
	p.poll(true)
	ticker := time.NewTicker(p.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			p.poll(false)
		case <-p.stop:
			return
		}
	}
}

func (p *TransmissionPlugin) loadState() bool {
	data, err := os.ReadFile(p.cfg.StateFile)
	if err != nil {
		return false
	}
	var st transmissionState
	if json.Unmarshal(data, &st) != nil || st.Torrents == nil {
		return false
	}
	p.seen = st.Torrents
	return true
}

func (p *TransmissionPlugin) saveState() {
	data, err := json.Marshal(transmissionState{Torrents: p.seen})
	if err != nil {
		return
	}
	tmp := p.cfg.StateFile + ".tmp"
	if os.WriteFile(tmp, data, 0644) == nil {
		_ = os.Rename(tmp, p.cfg.StateFile)
	}
}

func (p *TransmissionPlugin) fetch() ([]transmissionTorrent, error) {
	if p.cfg.Username != "" && p.cfg.Password != "" {
		return p.fetchRPC()
	}
	if _, err := os.Stat(p.cfg.JSONFile); err == nil {
		return p.fetchJSON()
	}
	return p.fetchResumeDir()
}

func (p *TransmissionPlugin) poll(first bool) {
	p.mu.Lock()
	defer p.mu.Unlock()

	hadState := true
	if first {
		hadState = p.loadState()
	}

	torrents, err := p.fetch()
	if err != nil {
		if err.Error() != p.lastErr {
			log.Printf("[Transmission] hiba: %v", err)
			p.lastErr = err.Error()
		}
		return
	}
	p.lastErr = ""

	current := make(map[string]transmissionSeen, len(torrents))
	for _, t := range torrents {
		current[t.Hash] = transmissionSeen{Name: t.Name, Size: t.Size, Done: t.Done}
	}

	if first && !hadState {
		p.seen = current
		p.saveState()
		log.Printf("[Transmission] alapállapot rögzítve: %d meglévő torrent, róluk nincs jelzés", len(current))
		return
	}

	// Új letöltések és befejezések, név szerint rendezve.
	var fresh, finished []transmissionTorrent
	for _, t := range torrents {
		old, known := p.seen[t.Hash]
		if !known {
			fresh = append(fresh, t)
		} else if t.Done && !old.Done {
			finished = append(finished, t)
		}
	}
	sort.Slice(fresh, func(i, j int) bool { return fresh[i].Name < fresh[j].Name })
	sort.Slice(finished, func(i, j int) bool { return finished[i].Name < finished[j].Name })

	for _, t := range fresh {
		if transmissionIsAdult(t.Name) {
			continue
		} // xxx/adult: IRC-n nem jelenik meg
		msg := fmt.Sprintf("∿∿🤖∿∿ 🎬 Új film letöltés elindult: %s%s", t.Name, transmissionSizeSuffix(t.Size))
		log.Printf("[Transmission] %s", msg)
		for _, ch := range p.channels {
			p.bot.SendMessage(ch, msg)
		}
	}
	for _, t := range finished {
		if transmissionIsAdult(t.Name) {
			continue
		}
		msg := fmt.Sprintf("∿∿🤖∿∿ ✅ Letöltés kész: %s%s", t.Name, transmissionSizeSuffix(t.Size))
		log.Printf("[Transmission] %s", msg)
		for _, ch := range p.channels {
			p.bot.SendMessage(ch, msg)
		}
	}

	p.seen = current
	p.saveState()
}

func transmissionSizeSuffix(size int64) string {
	if size <= 0 {
		return ""
	}
	const (
		kb = 1024
		mb = 1024 * kb
		gb = 1024 * mb
	)
	switch {
	case size >= gb:
		return fmt.Sprintf(" (%.2f GB)", float64(size)/float64(gb))
	case size >= mb:
		return fmt.Sprintf(" (%.1f MB)", float64(size)/float64(mb))
	default:
		return fmt.Sprintf(" (%d KB)", size/kb)
	}
}

// --- Transmission RPC ---

type transmissionRPCResponse struct {
	Result    string `json:"result"`
	Arguments struct {
		Torrents []struct {
			HashString  string  `json:"hashString"`
			Name        string  `json:"name"`
			TotalSize   int64   `json:"totalSize"`
			PercentDone float64 `json:"percentDone"`
			IsFinished  bool    `json:"isFinished"`
		} `json:"torrents"`
	} `json:"arguments"`
}

func (p *TransmissionPlugin) fetchRPC() ([]transmissionTorrent, error) {
	body := []byte(`{"method":"torrent-get","arguments":{"fields":["hashString","name","totalSize","percentDone","isFinished"]}}`)
	for attempt := 0; attempt < 2; attempt++ {
		req, err := http.NewRequest(http.MethodPost, p.cfg.RPCURL, bytes.NewReader(body))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/json")
		auth := base64.StdEncoding.EncodeToString([]byte(p.cfg.Username + ":" + p.cfg.Password))
		req.Header.Set("Authorization", "Basic "+auth)
		if p.sessionID != "" {
			req.Header.Set("X-Transmission-Session-Id", p.sessionID)
		}
		resp, err := p.client.Do(req)
		if err != nil {
			return nil, err
		}
		data, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode == http.StatusConflict {
			// Session id kézfogás.
			p.sessionID = resp.Header.Get("X-Transmission-Session-Id")
			continue
		}
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("RPC HTTP %d", resp.StatusCode)
		}
		var rpc transmissionRPCResponse
		if err := json.Unmarshal(data, &rpc); err != nil {
			return nil, err
		}
		if rpc.Result != "success" {
			return nil, fmt.Errorf("RPC eredmény: %s", rpc.Result)
		}
		var out []transmissionTorrent
		for _, t := range rpc.Arguments.Torrents {
			out = append(out, transmissionTorrent{
				Hash: strings.ToLower(t.HashString),
				Name: t.Name,
				Size: t.TotalSize,
				Done: t.PercentDone >= 1.0,
			})
		}
		return out, nil
	}
	return nil, fmt.Errorf("RPC session kézfogás sikertelen")
}

// --- Resume/torrent mappa (bencode) ---

func (p *TransmissionPlugin) fetchResumeDir() ([]transmissionTorrent, error) {
	entries, err := os.ReadDir(p.cfg.ResumeDir)
	if err != nil {
		return nil, fmt.Errorf("resume mappa nem olvasható (%s): %w", p.cfg.ResumeDir, err)
	}
	var out []transmissionTorrent
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".resume") {
			continue
		}
		hash := strings.TrimSuffix(e.Name(), ".resume")
		data, err := os.ReadFile(filepath.Join(p.cfg.ResumeDir, e.Name()))
		if err != nil {
			continue
		}
		v, _, err := bencodeParse(data, 0)
		if err != nil {
			continue
		}
		m, ok := v.(map[string]interface{})
		if !ok {
			continue
		}
		name, _ := m["name"].(string)
		if name == "" {
			continue
		}
		doneDate, _ := m["done-date"].(int64)
		size := p.torrentSize(hash)
		downloaded, _ := m["downloaded"].(int64)
		done := doneDate > 0 || (size > 0 && downloaded >= size)
		out = append(out, transmissionTorrent{Hash: hash, Name: name, Size: size, Done: done})
	}
	return out, nil
}

// torrentSize a .torrent fájl info részéből számolja a teljes méretet.
func (p *TransmissionPlugin) torrentSize(hash string) int64 {
	data, err := os.ReadFile(filepath.Join(p.cfg.TorrentDir, hash+".torrent"))
	if err != nil {
		return 0
	}
	v, _, err := bencodeParse(data, 0)
	if err != nil {
		return 0
	}
	m, ok := v.(map[string]interface{})
	if !ok {
		return 0
	}
	info, ok := m["info"].(map[string]interface{})
	if !ok {
		return 0
	}
	if length, ok := info["length"].(int64); ok {
		return length
	}
	var total int64
	if files, ok := info["files"].([]interface{}); ok {
		for _, f := range files {
			if fm, ok := f.(map[string]interface{}); ok {
				if length, ok := fm["length"].(int64); ok {
					total += length
				}
			}
		}
	}
	return total
}

// bencodeParse minimális bencode olvasó: int64, string, []interface{},
// map[string]interface{} értékeket ad vissza.
func bencodeParse(data []byte, i int) (interface{}, int, error) {
	if i >= len(data) {
		return nil, i, fmt.Errorf("bencode: váratlan fájlvég")
	}
	switch data[i] {
	case 'i':
		end := bytes.IndexByte(data[i:], 'e')
		if end < 0 {
			return nil, i, fmt.Errorf("bencode: hiányzó e")
		}
		n, err := strconv.ParseInt(string(data[i+1:i+end]), 10, 64)
		return n, i + end + 1, err
	case 'l':
		i++
		var out []interface{}
		for i < len(data) && data[i] != 'e' {
			v, next, err := bencodeParse(data, i)
			if err != nil {
				return nil, i, err
			}
			out = append(out, v)
			i = next
		}
		if i >= len(data) {
			return nil, i, fmt.Errorf("bencode: hiányzó e")
		}
		return out, i + 1, nil
	case 'd':
		i++
		out := make(map[string]interface{})
		for i < len(data) && data[i] != 'e' {
			k, next, err := bencodeParse(data, i)
			if err != nil {
				return nil, i, err
			}
			key, ok := k.(string)
			if !ok {
				return nil, i, fmt.Errorf("bencode: kulcs nem string")
			}
			v, next2, err := bencodeParse(data, next)
			if err != nil {
				return nil, i, err
			}
			out[key] = v
			i = next2
		}
		if i >= len(data) {
			return nil, i, fmt.Errorf("bencode: hiányzó e")
		}
		return out, i + 1, nil
	default:
		colon := bytes.IndexByte(data[i:], ':')
		if colon < 0 {
			return nil, i, fmt.Errorf("bencode: hiányzó kettőspont")
		}
		n, err := strconv.Atoi(string(data[i : i+colon]))
		if err != nil || n < 0 || i+colon+1+n > len(data) {
			return nil, i, fmt.Errorf("bencode: rossz string hossz")
		}
		start := i + colon + 1
		return string(data[start : start+n]), start + n, nil
	}
}

// fetchJSON a host oldali gyűjtő script által írt torrent listát olvassa:
// [{"hash":"...","name":"...","size":123,"done":true}, ...]
func (p *TransmissionPlugin) fetchJSON() ([]transmissionTorrent, error) {
	data, err := os.ReadFile(p.cfg.JSONFile)
	if err != nil {
		return nil, err
	}
	var list []struct {
		Hash string `json:"hash"`
		Name string `json:"name"`
		Size int64  `json:"size"`
		Done bool   `json:"done"`
	}
	if err := json.Unmarshal(data, &list); err != nil {
		return nil, fmt.Errorf("torrent lista JSON hiba: %w", err)
	}
	out := make([]transmissionTorrent, 0, len(list))
	for _, t := range list {
		if t.Hash == "" || t.Name == "" {
			continue
		}
		out = append(out, transmissionTorrent{Hash: strings.ToLower(t.Hash), Name: t.Name, Size: t.Size, Done: t.Done})
	}
	return out, nil
}

// transmissionIsAdult: felnőtt tartalom szűrése, ilyen torrent neve
// soha nem jelenik meg IRC-n (Márkus kérése).
func transmissionIsAdult(name string) bool {
	n := " " + strings.ToLower(name) + " "
	for _, sep := range []string{".", "_", "-", "[", "]", "(", ")", "/"} {
		n = strings.ReplaceAll(n, sep, " ")
	}
	for _, w := range []string{" xxx ", " porn ", " porno ", " adult ", " erotic ", " erotikus ", " hentai ", " onlyfans ", " brazzers ", " pornhub ", " xvideos ", " xnxx ", " redtube ", " youporn ", " bangbros ", " realitykings ", " naughtyamerica ", " 18+ "} {
		if strings.Contains(n, w) {
			return true
		}
	}
	return false
}
