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

// Időjárás-riasztás Csíkszeredára Open-Meteo API-val (kulcs nélkül).
// Ellenőrzés 3 óránként, riasztás #Magyar és #YnM csatornába csak
// érdemi eseménynél, eseményenként naponta egyszer (perzisztens dedup).
// Küszöbök configban: idojaras_riasztas: {fagy_c, szel_kmh, ho_cm, eso_mm}
// A meglévő !ido plugin külön marad, ez csak a riasztás.

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"sync"
	"time"

	owner "git.ynm.hu/markus/YnM-Go/YnMAdmin"
	"git.ynm.hu/markus/YnM-Go/YnMConfig"
	"git.ynm.hu/markus/YnM-Go/YnMIrC"
)

const idojarasStateFile = "data/idojaras_riasztas_state.json"

type weatherForecast struct {
	Hourly struct {
		Time          []string  `json:"time"`
		Temperature   []float64 `json:"temperature_2m"`
		WindGusts     []float64 `json:"wind_gusts_10m"`
		Snowfall      []float64 `json:"snowfall"`
		Precipitation []float64 `json:"precipitation"`
		WeatherCode   []int     `json:"weather_code"`
	} `json:"hourly"`
}

type weatherAlert struct {
	Kind string // fagy | szel | ho | eso | zivatar
	Text string
}

// evaluateWeather a következő 24 óra előrejelzéséből riasztásokat készít.
func evaluateWeather(f weatherForecast, frostC, windKmh, snowCm, rainMm float64) []weatherAlert {
	var alerts []weatherAlert
	minTemp := 999.0
	maxGust := 0.0
	snowSum, rainSum := 0.0, 0.0
	thunder := false
	// Valódi következő 24 óra: az aktuális órától számolunk, nem a
	// naptári nap 00:00-jától (este így a holnapi esemény is látszik).
	loc, err := time.LoadLocation("Europe/Bucharest")
	if err != nil {
		loc = time.Local
	}
	now := time.Now().In(loc).Add(-time.Hour)
	start := 0
	for start < len(f.Hourly.Time) {
		t, perr := time.ParseInLocation("2006-01-02T15:04", f.Hourly.Time[start], loc)
		if perr != nil || !t.Before(now) {
			break
		}
		start++
	}
	end := start + 24
	if end > len(f.Hourly.Time) {
		end = len(f.Hourly.Time)
	}
	for i := start; i < end; i++ {
		if i < len(f.Hourly.Temperature) && f.Hourly.Temperature[i] < minTemp {
			minTemp = f.Hourly.Temperature[i]
		}
		if i < len(f.Hourly.WindGusts) && f.Hourly.WindGusts[i] > maxGust {
			maxGust = f.Hourly.WindGusts[i]
		}
		if i < len(f.Hourly.Snowfall) {
			snowSum += f.Hourly.Snowfall[i]
		}
		if i < len(f.Hourly.Precipitation) {
			rainSum += f.Hourly.Precipitation[i]
		}
		if i < len(f.Hourly.WeatherCode) {
			code := f.Hourly.WeatherCode[i]
			if code == 95 || code == 96 || code == 99 {
				thunder = true
			}
		}
	}
	if minTemp <= frostC {
		alerts = append(alerts, weatherAlert{"fagy",
			fmt.Sprintf("🥶 Erős fagy Csíkszeredán: %.0f°C várható a következő 24 órában", minTemp)})
	}
	if maxGust >= windKmh {
		alerts = append(alerts, weatherAlert{"szel",
			fmt.Sprintf("💨 Viharos szél Csíkszeredán: %.0f km/h széllökések várhatók", maxGust)})
	}
	if snowSum >= snowCm {
		alerts = append(alerts, weatherAlert{"ho",
			fmt.Sprintf("❄️ Jelentős havazás Csíkszeredán: kb. %.0f cm hó 24 óra alatt", snowSum)})
	}
	if rainSum >= rainMm {
		alerts = append(alerts, weatherAlert{"eso",
			fmt.Sprintf("🌧️ Jelentős eső Csíkszeredán: kb. %.0f mm csapadék 24 óra alatt", rainSum)})
	}
	if thunder {
		alerts = append(alerts, weatherAlert{"zivatar",
			"⛈️ Zivatar várható Csíkszeredán a következő 24 órában"})
	}
	return alerts
}

type IdojarasRiasztasPlugin struct {
	bot    *YnMIrC.Client
	admin  *owner.YnmAdminPlugin
	cfg    *YnMConfig.Config
	client *http.Client

	mu        sync.Mutex
	sent      map[string]string // esemény -> dátum (YYYY-MM-DD)
	stop      chan struct{}
	startOnce sync.Once
	stopOnce  sync.Once
}

func NewIdojarasRiasztasPlugin(bot *YnMIrC.Client, admin *owner.YnmAdminPlugin, cfg *YnMConfig.Config) *IdojarasRiasztasPlugin {
	p := &IdojarasRiasztasPlugin{
		bot: bot, admin: admin, cfg: cfg,
		client: &http.Client{Timeout: 15 * time.Second},
		sent:   make(map[string]string),
		stop:   make(chan struct{}),
	}
	if data, err := os.ReadFile(idojarasStateFile); err == nil {
		_ = json.Unmarshal(data, &p.sent)
	}
	return p
}

func (p *IdojarasRiasztasPlugin) Name() string             { return "IdojarasRiasztas" }
func (p *IdojarasRiasztasPlugin) OnTick() []YnMIrC.Message { return nil }

func (p *IdojarasRiasztasPlugin) thresholds() (frost, wind, snow, rain float64) {
	frost, wind, snow, rain = -12, 60, 5, 20
	if p.cfg != nil {
		c := p.cfg.IdojarasRiasztas
		if c.FagyC != 0 {
			frost = c.FagyC
		}
		if c.SzelKmh != 0 {
			wind = c.SzelKmh
		}
		if c.HoCm != 0 {
			snow = c.HoCm
		}
		if c.EsoMm != 0 {
			rain = c.EsoMm
		}
	}
	return
}

func (p *IdojarasRiasztasPlugin) fetchForecast() (weatherForecast, error) {
	var f weatherForecast
	url := "https://api.open-meteo.com/v1/forecast?latitude=46.36&longitude=25.80" +
		"&hourly=temperature_2m,wind_gusts_10m,snowfall,precipitation,weather_code" +
		"&forecast_days=2&timezone=Europe%2FBucharest"
	resp, err := p.client.Get(url)
	if err != nil {
		return f, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return f, fmt.Errorf("Open-Meteo HTTP %d", resp.StatusCode)
	}
	err = json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&f)
	return f, err
}

func (p *IdojarasRiasztasPlugin) check() {
	f, err := p.fetchForecast()
	if err != nil {
		log.Printf("🌦️ Időjárás-riasztás ellenőrzés hiba: %v", err)
		return
	}
	frost, wind, snow, rain := p.thresholds()
	alerts := evaluateWeather(f, frost, wind, snow, rain)
	today := time.Now().In(bucharestLoc).Format("2006-01-02")
	p.mu.Lock()
	var fresh []weatherAlert
	for _, a := range alerts {
		if p.sent[a.Kind] != today {
			p.sent[a.Kind] = today
			fresh = append(fresh, a)
		}
	}
	if len(fresh) > 0 {
		if data, err := json.Marshal(p.sent); err == nil {
			tmp := idojarasStateFile + ".tmp"
			if os.WriteFile(tmp, data, 0644) == nil {
				_ = os.Rename(tmp, idojarasStateFile)
			}
		}
	}
	p.mu.Unlock()
	for _, a := range fresh {
		for _, ch := range []string{"#Magyar", "#YnM"} {
			sendLines(p.bot, ch, []string{"∿∿🤖∿∿ " + a.Text})
		}
		log.Printf("🌦️ Időjárás-riasztás: %s", a.Text)
	}
}

func (p *IdojarasRiasztasPlugin) Start() {
	p.startOnce.Do(func() {
		go func() {
			select {
			case <-p.stop:
				return
			case <-time.After(60 * time.Second):
			}
			p.check()
			ticker := time.NewTicker(3 * time.Hour)
			defer ticker.Stop()
			for {
				select {
				case <-p.stop:
					return
				case <-ticker.C:
					p.check()
				}
			}
		}()
	})
}

func (p *IdojarasRiasztasPlugin) Stop() {
	p.stopOnce.Do(func() { close(p.stop) })
}

func (p *IdojarasRiasztasPlugin) HandleMessage(msg YnMIrC.Message) string {
	cmd, _, ok := parseBotCommand(msg.Text, ynmCmdPrefix(p.admin, msg))
	if !ok || cmd != "riasztas" {
		return ""
	}
	if !hasLevel(p.admin, msg, 3) {
		return ""
	}
	f, err := p.fetchForecast()
	if err != nil {
		return "🌦️ Időjárás nem elérhető: " + err.Error()
	}
	frost, wind, snow, rain := p.thresholds()
	alerts := evaluateWeather(f, frost, wind, snow, rain)
	if len(alerts) == 0 {
		return "🌦️ Csíkszereda: nincs riasztandó időjárási esemény a következő 24 órában."
	}
	var lines []string
	for _, a := range alerts {
		lines = append(lines, a.Text)
	}
	return replyLines(p.bot, msg, lines)
}
