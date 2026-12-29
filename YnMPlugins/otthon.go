package ynm

// !otthon – Home Assistant állapot egy-két sorban (VIP szint).
// Config: ha_url (pl. http://192.168.0.x:8123) és ha_token
// (Home Assistant → Profil → Biztonság → Hosszú élettartamú
// hozzáférési token). Token nélkül a parancs érthetően jelzi a hiányt.
// Entitásválasztás domain alapján: climate, light, cover/binary_sensor
// (kapu), temperature szenzorok — nincs hardcode-olt entity_id.

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"

	owner "git.ynm.hu/markus/YnM-Go/YnMAdmin"
	"git.ynm.hu/markus/YnM-Go/YnMConfig"
	"git.ynm.hu/markus/YnM-Go/YnMIrC"
)

type haState struct {
	EntityID   string `json:"entity_id"`
	State      string `json:"state"`
	Attributes struct {
		FriendlyName       string   `json:"friendly_name"`
		CurrentTemperature *float64 `json:"current_temperature"`
		Temperature        *float64 `json:"temperature"`
		HvacAction         string   `json:"hvac_action"`
		DeviceClass        string   `json:"device_class"`
		Unit               string   `json:"unit_of_measurement"`
	} `json:"attributes"`
}

type OtthonPlugin struct {
	bot    *YnMIrC.Client
	admin  *owner.YnmAdminPlugin
	cfg    *YnMConfig.Config
	client *http.Client
}

func NewOtthonPlugin(bot *YnMIrC.Client, admin *owner.YnmAdminPlugin, cfg *YnMConfig.Config) *OtthonPlugin {
	return &OtthonPlugin{bot: bot, admin: admin, cfg: cfg,
		client: &http.Client{Timeout: 10 * time.Second}}
}

func (p *OtthonPlugin) Name() string             { return "Otthon" }
func (p *OtthonPlugin) OnTick() []YnMIrC.Message { return nil }
func (p *OtthonPlugin) Start()                   {}
func (p *OtthonPlugin) Stop()                    {}

// summarizeHAStates domain alapú összegzés a HA /api/states válaszából.
func summarizeHAStates(states []haState) []string {
	var climate []string
	var lightsOn []string
	var gates []string
	var temps []float64
	for _, s := range states {
		domain := strings.SplitN(s.EntityID, ".", 2)[0]
		name := s.Attributes.FriendlyName
		if name == "" {
			name = s.EntityID
		}
		switch domain {
		case "climate":
			part := name + ": " + s.State
			if s.Attributes.CurrentTemperature != nil {
				part += fmt.Sprintf(" %.1f°C", *s.Attributes.CurrentTemperature)
			}
			if s.Attributes.Temperature != nil {
				part += fmt.Sprintf(" → %.1f°C", *s.Attributes.Temperature)
			}
			if s.Attributes.HvacAction != "" {
				part += " (" + s.Attributes.HvacAction + ")"
			}
			climate = append(climate, part)
		case "light":
			if s.State == "on" {
				lightsOn = append(lightsOn, name)
			}
		case "cover", "binary_sensor":
			folded := foldHU(s.EntityID + " " + name)
			if strings.Contains(folded, "kapu") || strings.Contains(folded, "gate") ||
				s.Attributes.DeviceClass == "garage_door" {
				gates = append(gates, fmt.Sprintf("%s: %s", name, s.State))
			}
		case "sensor":
			if s.Attributes.DeviceClass == "temperature" {
				var v float64
				if _, err := fmt.Sscanf(s.State, "%f", &v); err == nil {
					temps = append(temps, v)
				}
			}
		}
	}
	var lines []string
	if len(climate) > 0 {
		sort.Strings(climate)
		lines = append(lines, "🌡️ Fűtés: "+strings.Join(climate, " | "))
	}
	if len(temps) > 0 {
		sort.Float64s(temps)
		lines = append(lines, fmt.Sprintf("🌡️ Hőmérséklet szenzorok: %d db, %.1f–%.1f°C",
			len(temps), temps[0], temps[len(temps)-1]))
	}
	if len(lightsOn) == 0 {
		lines = append(lines, "💡 Lámpák: mind ki van kapcsolva")
	} else {
		sort.Strings(lightsOn)
		shown := lightsOn
		extra := ""
		if len(shown) > 5 {
			extra = fmt.Sprintf(" és még %d", len(shown)-5)
			shown = shown[:5]
		}
		lines = append(lines, fmt.Sprintf("💡 Lámpák bekapcsolva: %d (%s%s)",
			len(lightsOn), strings.Join(shown, ", "), extra))
	}
	if len(gates) > 0 {
		sort.Strings(gates)
		lines = append(lines, "🚪 Kapu: "+strings.Join(gates, " | "))
	}
	if len(lines) == 0 {
		lines = append(lines, "🏠 Otthon: nincs megjeleníthető állapot")
	}
	return lines
}

func (p *OtthonPlugin) HandleMessage(msg YnMIrC.Message) string {
	cmd, _, ok := parseBotCommand(msg.Text, ynmCmdPrefix(p.admin, msg))
	if !ok || cmd != "otthon" {
		return ""
	}
	if !hasLevel(p.admin, msg, 1) {
		return ""
	}
	if p.cfg == nil || strings.TrimSpace(p.cfg.HAURL) == "" || strings.TrimSpace(p.cfg.HAToken) == "" {
		return "🏠 Home Assistant nincs beállítva a botban: configba kell ha_url és ha_token " +
			"(HA → Profil → Biztonság → Hosszú élettartamú hozzáférési token; a tokent ne chatbe küldd, közvetlenül a configba írd)."
	}
	req, err := http.NewRequest(http.MethodGet,
		strings.TrimRight(p.cfg.HAURL, "/")+"/api/states", nil)
	if err != nil {
		return "🏠 Otthon hiba: " + err.Error()
	}
	req.Header.Set("Authorization", "Bearer "+p.cfg.HAToken)
	resp, err := p.client.Do(req)
	if err != nil {
		return "🏠 Home Assistant nem elérhető: " + err.Error()
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Sprintf("🏠 Home Assistant hiba: HTTP %d (token érvényes?)", resp.StatusCode)
	}
	var states []haState
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&states); err != nil {
		return "🏠 Home Assistant válasz hiba: " + err.Error()
	}
	lines := summarizeHAStates(states)
	for i := range lines {
		lines[i] = "🏠 " + lines[i]
	}
	return replyLines(p.bot, msg, lines)
}
