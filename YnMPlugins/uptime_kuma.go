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

// Uptime Kuma státusz API integráció.
// Forrás: GET {kuma_url}/api/status-page/{slug}
//         GET {kuma_url}/api/status-page/heartbeat/{slug}
// Riasztás csak állapotváltásra megy a config alert_channels csatornáira
// (alapból #YnM), offline esetén az Uptime Kuma msg mezőjével mint indokkal.
// Spam/flap védelem: ugyanaz a heartbeat nem dolgozódik fel kétszer,
// offline riasztás 2 egymás utáni külön offline heartbeat után megy ki,
// helyreállás csak akkor, ha előtte offline riasztás ment ki.

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	kumaStatusDown        = 0
	kumaStatusUp          = 1
	kumaStatusPending     = 2
	kumaStatusMaintenance = 3
)

type kumaStatusPage struct {
	PublicGroupList []struct {
		Name        string `json:"name"`
		MonitorList []struct {
			ID   int    `json:"id"`
			Name string `json:"name"`
			Type string `json:"type"`
		} `json:"monitorList"`
	} `json:"publicGroupList"`
}

type kumaHeartbeat struct {
	Status int      `json:"status"`
	Time   string   `json:"time"`
	Msg    string   `json:"msg"`
	Ping   *float64 `json:"ping"`
}

type kumaHeartbeatResponse struct {
	HeartbeatList map[string][]kumaHeartbeat `json:"heartbeatList"`
}

type kumaMonitorResult struct {
	ID        int
	Name      string
	Type      string
	Heartbeat kumaHeartbeat
}

type kumaMonitorState struct {
	seenTime    string
	initialized bool
	alertedDown bool
	downCount   int
}

func parseKumaStatus(pageJSON, heartbeatJSON []byte) ([]kumaMonitorResult, error) {
	var page kumaStatusPage
	if err := json.Unmarshal(pageJSON, &page); err != nil {
		return nil, fmt.Errorf("státusz oldal JSON: %w", err)
	}
	var beats kumaHeartbeatResponse
	if err := json.Unmarshal(heartbeatJSON, &beats); err != nil {
		return nil, fmt.Errorf("heartbeat JSON: %w", err)
	}
	var out []kumaMonitorResult
	for _, group := range page.PublicGroupList {
		for _, monitor := range group.MonitorList {
			list := beats.HeartbeatList[strconv.Itoa(monitor.ID)]
			if len(list) == 0 {
				continue
			}
			out = append(out, kumaMonitorResult{
				ID: monitor.ID, Name: monitor.Name, Type: monitor.Type,
				Heartbeat: list[len(list)-1],
			})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	if len(out) == 0 {
		return nil, fmt.Errorf("nincs monitor heartbeat a státusz oldalon")
	}
	return out, nil
}

func sanitizeKumaReason(msg string, status int) string {
	reason := strings.Join(strings.Fields(msg), " ")
	if reason == "" {
		switch status {
		case kumaStatusDown:
			reason = "offline, az Uptime Kuma nem adott külön indokot"
		case kumaStatusPending:
			reason = "függőben (pending), az Uptime Kuma nem adott külön indokot"
		case kumaStatusMaintenance:
			reason = "karbantartás alatt"
		default:
			reason = "elérhető"
		}
	}
	runes := []rune(reason)
	if len(runes) > 220 {
		reason = string(runes[:217]) + "..."
	}
	return reason
}

func kumaResultToUptime(r kumaMonitorResult) uptimeResult {
	hb := r.Heartbeat
	res := uptimeResult{
		Target: uptimeTarget{Name: r.Name},
		Up:     hb.Status == kumaStatusUp,
		At:     time.Now(),
	}
	if hb.Ping != nil {
		res.Latency = time.Duration(*hb.Ping) * time.Millisecond
	}
	switch hb.Status {
	case kumaStatusUp:
		res.Kind = "OK"
		res.Detail = sanitizeKumaReason(hb.Msg, hb.Status)
	case kumaStatusDown:
		res.Kind = "OFFLINE"
		res.Detail = "Indok: " + sanitizeKumaReason(hb.Msg, hb.Status)
	case kumaStatusPending:
		res.Kind = "PENDING"
		res.Detail = "Indok: " + sanitizeKumaReason(hb.Msg, hb.Status)
	case kumaStatusMaintenance:
		res.Kind = "MAINTENANCE"
		res.Detail = "Indok: " + sanitizeKumaReason(hb.Msg, hb.Status)
	default:
		res.Kind = "ISMERETLEN"
		res.Detail = fmt.Sprintf("Indok: ismeretlen Uptime Kuma státuszkód %d", hb.Status)
	}
	return res
}

// applyKumaHeartbeat egy monitor legfrissebb heartbeatjét dolgozza fel.
// initial=true az első (baseline) lekérdezés: nem riaszt, csak állapotot rögzít;
// ha már akkor offline, a következő külön offline heartbeat riaszt.
func applyKumaHeartbeat(st *kumaMonitorState, r kumaMonitorResult, initial bool) string {
	hb := r.Heartbeat
	if hb.Time != "" && hb.Time == st.seenTime {
		return ""
	}
	st.seenTime = hb.Time
	wasInitialized := st.initialized
	st.initialized = true

	switch hb.Status {
	case kumaStatusUp:
		wasAlerted := st.alertedDown
		st.alertedDown = false
		st.downCount = 0
		if wasAlerted && !initial {
			ping := ""
			if hb.Ping != nil {
				ping = fmt.Sprintf(", %d ms", int64(*hb.Ping))
			}
			return fmt.Sprintf("🟢 Uptime Kuma: %s újra elérhető%s | https://up.ynm.hu/status/ynm", r.Name, ping)
		}
		return ""
	case kumaStatusDown:
		st.downCount++
		if initial || !wasInitialized {
			// Baseline: egy offline már megvan, a következő külön
			// offline heartbeat éri el a 2-es küszöböt.
			if st.downCount < 1 {
				st.downCount = 1
			}
			return ""
		}
		if st.alertedDown || st.downCount < 2 {
			return ""
		}
		st.alertedDown = true
		return fmt.Sprintf("🔴 Uptime Kuma: %s offline | Indok: %s | https://up.ynm.hu/status/ynm",
			r.Name, sanitizeKumaReason(hb.Msg, hb.Status))
	default:
		// Pending / karbantartás / ismeretlen: nem riasztunk, nem spam-elünk.
		return ""
	}
}

func (p *UptimeSitesPlugin) fetchKumaJSON(path string) ([]byte, error) {
	url := strings.TrimRight(p.cfg.KumaURL, "/") + path
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "YnM-Go-UptimeKuma/1.0 (+https://ynm-go.ynm.hu)")
	req.Header.Set("Accept", "application/json")
	resp, err := p.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("HTTP státusz %d: %s", resp.StatusCode, sanitizeKumaReason(string(body), kumaStatusDown))
	}
	return body, nil
}

func (p *UptimeSitesPlugin) sendUptimeAlert(alert string) {
	if alert == "" {
		return
	}
	log.Printf("📡 Uptime Kuma riasztás: %s", alert)
	SendWhatsAppAlert(formatMonitorAlertWhatsApp(alert))
	if p.bot == nil {
		return
	}
	for _, ch := range p.cfg.AlertChannels {
		p.bot.SendMessage(ch, "∿∿🤖∿∿ "+alert)
	}
}

// sendUptimeAlerts: IRC egyenként, WhatsApp tömeges leállásnál
// egy összefoglaló sorban (minden névvel), flood nélkül.
func (p *UptimeSitesPlugin) sendUptimeAlerts(alerts []string) {
	for _, alert := range alerts {
		log.Printf("📡 Uptime Kuma riasztás: %s", alert)
		if p.bot != nil {
			for _, ch := range p.cfg.AlertChannels {
				p.bot.SendMessage(ch, "∿∿🤖∿∿ "+alert)
			}
		}
	}
	SendMonitorAlertsWhatsApp(alerts)
}

// pollKuma lekérdezi az API-t, frissíti a cache-t és állapotváltáskor riaszt.
func (p *UptimeSitesPlugin) pollKuma(initial bool) ([]uptimeResult, error) {
	pageJSON, err := p.fetchKumaJSON("/api/status-page/" + p.cfg.KumaSlug)
	if err != nil {
		p.noteKumaAPIError(err, initial)
		return nil, err
	}
	heartbeatJSON, err := p.fetchKumaJSON("/api/status-page/heartbeat/" + p.cfg.KumaSlug)
	if err != nil {
		p.noteKumaAPIError(err, initial)
		return nil, err
	}
	monitors, err := parseKumaStatus(pageJSON, heartbeatJSON)
	if err != nil {
		p.noteKumaAPIError(err, initial)
		return nil, err
	}

	var alerts []string
	results := make([]uptimeResult, 0, len(monitors))
	p.kumaMu.Lock()
	if p.kumaAPIAlerted && !initial {
		alerts = append(alerts, "🟢 Uptime Kuma API újra elérhető: https://up.ynm.hu/status/ynm")
	}
	p.kumaAPIAlerted = false
	p.kumaAPIFailures = 0
	if p.kumaStates == nil {
		p.kumaStates = make(map[int]*kumaMonitorState)
	}
	for _, monitor := range monitors {
		st, ok := p.kumaStates[monitor.ID]
		if !ok {
			st = &kumaMonitorState{}
			p.kumaStates[monitor.ID] = st
		}
		if alert := applyKumaHeartbeat(st, monitor, initial); alert != "" {
			alerts = append(alerts, alert)
		}
		results = append(results, kumaResultToUptime(monitor))
	}
	p.kumaCache = append([]uptimeResult(nil), results...)
	p.kumaLastOK = time.Now()
	p.kumaMu.Unlock()

	p.sendUptimeAlerts(alerts)
	return results, nil
}

func (p *UptimeSitesPlugin) noteKumaAPIError(err error, initial bool) {
	var alert string
	p.kumaMu.Lock()
	p.kumaAPIFailures++
	if !initial && !p.kumaAPIAlerted && p.kumaAPIFailures >= 2 {
		p.kumaAPIAlerted = true
		alert = fmt.Sprintf("🔴 Uptime Kuma API nem elérhető | Indok: %s | https://up.ynm.hu/status/ynm",
			sanitizeKumaReason(err.Error(), kumaStatusDown))
	}
	p.kumaMu.Unlock()
	log.Printf("⚠️ Uptime Kuma API hiba: %v", err)
	p.sendUptimeAlert(alert)
}

func (p *UptimeSitesPlugin) cachedKumaResults() []uptimeResult {
	p.kumaMu.Lock()
	defer p.kumaMu.Unlock()
	if len(p.kumaCache) == 0 || time.Since(p.kumaLastOK) > 5*time.Minute {
		return nil
	}
	return append([]uptimeResult(nil), p.kumaCache...)
}

func (p *UptimeSitesPlugin) kumaLoop() {
	// Első lekérdezés baseline, riasztás nélkül.
	if _, err := p.pollKuma(true); err != nil {
		log.Printf("⚠️ Uptime Kuma baseline hiba: %v", err)
	} else {
		log.Printf("✅ Uptime Kuma API bekötve: %s/status/%s, riasztás: %v",
			p.cfg.KumaURL, p.cfg.KumaSlug, p.cfg.AlertChannels)
	}
	interval := p.cfg.KumaIntervalSeconds
	if interval < 15 {
		interval = 30
	}
	ticker := time.NewTicker(time.Duration(interval) * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-p.stop:
			return
		case <-ticker.C:
			if _, err := p.pollKuma(false); err != nil {
				log.Printf("⚠️ Uptime Kuma poll hiba: %v", err)
			}
		}
	}
}
