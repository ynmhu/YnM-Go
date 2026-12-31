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
func summarizeHAStates(states []haState, lang string) []string {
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
		lines = append(lines, ynmPickLang(lang, "🌡️ Fűtés: ", "🌡️ Încălzire: ", "🌡️ Heating: ", "🌡️ Отопление: ", "🌡️ Heizung: ")+strings.Join(climate, " | "))
	}
	if len(temps) > 0 {
		sort.Float64s(temps)
		lines = append(lines, fmt.Sprintf(ynmPickLang(lang, "🌡️ Hőmérséklet szenzorok: %d db, %.1f–%.1f°C", "🌡️ Senzori de temperatură: %d buc., %.1f–%.1f°C", "🌡️ Temperature sensors: %d, %.1f–%.1f°C", "🌡️ Датчики температуры: %d шт., %.1f–%.1f°C", "🌡️ Temperatursensoren: %d, %.1f–%.1f°C"),
			len(temps), temps[0], temps[len(temps)-1]))
	}
	if len(lightsOn) == 0 {
		lines = append(lines, ynmPickLang(lang, "💡 Lámpák: mind ki van kapcsolva", "💡 Lămpi: toate sunt stinse", "💡 Lights: all are off", "💡 Свет: всё выключено", "💡 Lichter: alle sind aus"))
	} else {
		sort.Strings(lightsOn)
		shown := lightsOn
		extra := ""
		if len(shown) > 5 {
			extra = fmt.Sprintf(ynmPickLang(lang, " és még %d", " și încă %d", " and %d more", " и ещё %d", " und %d weitere"), len(shown)-5)
			shown = shown[:5]
		}
		lines = append(lines, fmt.Sprintf(ynmPickLang(lang, "💡 Lámpák bekapcsolva: %d (%s%s)", "💡 Lămpi aprinse: %d (%s%s)", "💡 Lights on: %d (%s%s)", "💡 Включено ламп: %d (%s%s)", "💡 Lichter an: %d (%s%s)"),
			len(lightsOn), strings.Join(shown, ", "), extra))
	}
	if len(gates) > 0 {
		sort.Strings(gates)
		lines = append(lines, ynmPickLang(lang, "🚪 Kapu: ", "🚪 Poartă: ", "🚪 Gate: ", "🚪 Ворота: ", "🚪 Tor: ")+strings.Join(gates, " | "))
	}
	if len(lines) == 0 {
		lines = append(lines, ynmPickLang(lang, "🏠 Otthon: nincs megjeleníthető állapot", "🏠 Acasă: nu există stare de afișat", "🏠 Home: no state to display", "🏠 Дом: нет состояния для отображения", "🏠 Zuhause: kein Zustand zum Anzeigen"))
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
	nick := ynmMsgNick(msg)
	if p.cfg == nil || strings.TrimSpace(p.cfg.HAURL) == "" || strings.TrimSpace(p.cfg.HAToken) == "" {
		return ynmPick(nick, "🏠 Home Assistant nincs beállítva a botban: configba kell ha_url és ha_token (HA → Profil → Biztonság → Hosszú élettartamú hozzáférési token; a tokent ne chatbe küldd, közvetlenül a configba írd).", "🏠 Home Assistant nu este setat în bot: în config trebuie ha_url și ha_token (HA → Profil → Securitate → Token de acces de lungă durată; nu trimite tokenul în chat, scrie-l direct în config).", "🏠 Home Assistant is not set up in the bot: the config needs ha_url and ha_token (HA → Profile → Security → Long-lived access token; do not send the token in chat, write it directly into the config).", "🏠 Home Assistant не настроен в боте: в конфиге нужны ha_url и ha_token (HA → Профиль → Безопасность → Долгосрочный токен доступа; не отправляйте токен в чат, впишите его прямо в конфиг).", "🏠 Home Assistant ist im Bot nicht eingerichtet: Die Konfiguration braucht ha_url und ha_token (HA → Profile → Security → Long-lived access token; sende das Token nicht im Chat, schreibe es direkt in die Konfiguration).")
	}
	req, err := http.NewRequest(http.MethodGet,
		strings.TrimRight(p.cfg.HAURL, "/")+"/api/states", nil)
	if err != nil {
		return ynmPick(nick, "🏠 Otthon hiba: ", "🏠 Eroare acasă: ", "🏠 Home error: ", "🏠 Ошибка дома: ", "🏠 Zuhause-Fehler: ") + err.Error()
	}
	req.Header.Set("Authorization", "Bearer "+p.cfg.HAToken)
	resp, err := p.client.Do(req)
	if err != nil {
		return ynmPick(nick, "🏠 Home Assistant nem elérhető: ", "🏠 Home Assistant nu este disponibil: ", "🏠 Home Assistant is unavailable: ", "🏠 Home Assistant недоступен: ", "🏠 Home Assistant ist nicht verfügbar: ") + err.Error()
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Sprintf(ynmPick(nick, "🏠 Home Assistant hiba: HTTP %d (token érvényes?)", "🏠 Eroare Home Assistant: HTTP %d (tokenul este valid?)", "🏠 Home Assistant error: HTTP %d (is the token valid?)", "🏠 Ошибка Home Assistant: HTTP %d (токен действителен?)", "🏠 Home-Assistant-Fehler: HTTP %d (ist das Token gültig?)"), resp.StatusCode)
	}
	var states []haState
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&states); err != nil {
		return ynmPick(nick, "🏠 Home Assistant válasz hiba: ", "🏠 Eroare de răspuns Home Assistant: ", "🏠 Home Assistant response error: ", "🏠 Ошибка ответа Home Assistant: ", "🏠 Home-Assistant-Antwortfehler: ") + err.Error()
	}
	lines := summarizeHAStates(states, ynmLang(nick))
	for i := range lines {
		lines[i] = "🏠 " + lines[i]
	}
	return replyLines(p.bot, msg, lines)
}
