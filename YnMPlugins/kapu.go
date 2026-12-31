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
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"gopkg.in/yaml.v3"

	"git.ynm.hu/markus/YnM-Go/YnMAdmin"
	"git.ynm.hu/markus/YnM-Go/YnMIrC"
	"git.ynm.hu/markus/YnM-Go/YnMModule"
)

// Kapu plugin: Home Assistant REST API-n keresztül nyitja/zárja a kaput,
// és figyeli, hogy nyitva maradt-e.
//
// Felismert alakok (kis/nagybetű, ékezet és a "!" utáni szóköz mindegy):
//   !kapu nyit  | kapu nyit  | ! kapu nyit
//   !kapu zar   | kapu zár   | ! kapu zár   ...
//   !kapu allapot / status / statusz  (és "!" nélkül is)
//
// Csak a YnMConfig/kapu.yaml "channels" listájában szereplő IRC csatornákon,
// legalább min_level jogosultsággal. A config módosítását a plugin magától
// újratölti, új csatorna felvételéhez nem kell újraindítás.

const kapuConfigPath = "./YnMConfig/kapu.yaml"

// --------------------------------------------------
// KONFIG STRUKTÚRA
// --------------------------------------------------

type KapuAction struct {
	Domain   string `yaml:"domain"`    // pl. cover, switch, button, script
	Service  string `yaml:"service"`   // pl. open_cover, turn_on, press
	EntityID string `yaml:"entity_id"` // pl. cover.kapu
}

// KapuPresence egy figyelt személy (telefon device_tracker / person entitása + név).
type KapuPresence struct {
	Entity string `yaml:"entity"`
	Name   string `yaml:"name"`
}

// kapuPresState egy személy utolsó megerősített állapota.
// A state a HA nyers állapota (home / not_home / zónanév), ez a korábbi "old_state".
type kapuPresState struct {
	state   string // utolsó megerősített nyers állapot
	pending string // függő, még nem megerősített új állapot
	count   int    // hány egymás utáni mérés erősítette meg a függő állapotot
}

type KapuConfig struct {
	// Köztes zónák (pl. a ház körüli külső zónák): ha a telefon ilyenben van,
	// a jelenlét-figyelő nem tekinti sem hazaérkezésnek, sem távozásnak (GPS-pattogás ellen)
	PresenceNeutralZones []string `yaml:"presence_neutral_zones"`

	// Kapu bezáródásának jelzése az IRC csatornában (nyitva → zárva váltáskor, alapból be)
	GateCloseNotify          *bool `yaml:"gate_close_notify"`
	GateWatchIntervalSeconds int   `yaml:"gate_watch_interval_seconds"`

	HAURL           string                `yaml:"ha_url"`
	HAToken         string                `yaml:"ha_token"`
	StateEntity     string                `yaml:"state_entity"` // állapotlekérdezéshez (ha üres: a "nyit" akció entitása)
	Channels        []string              `yaml:"channels"`
	MinLevel        int                   `yaml:"min_level"` // 1=VIP, 2=MOD, 3=ADMIN, 4=OWNER
	CooldownSeconds int                   `yaml:"cooldown_seconds"`
	TimeoutSeconds  int                   `yaml:"timeout_seconds"`
	LogFile         string                `yaml:"log_file"`
	Actions         map[string]KapuAction `yaml:"actions"`

	// Nyitva maradt kapu figyelése
	MonitorEnabled         *bool    `yaml:"monitor_enabled"`          // alapból true
	MonitorIntervalMinutes int      `yaml:"monitor_interval_minutes"` // ellenőrzés gyakorisága
	MonitorConfirmChecks   int      `yaml:"monitor_confirm_checks"`   // ennyi egymás utáni "nyitva" mérés után riaszt
	MonitorRepeatMinutes   int      `yaml:"monitor_repeat_minutes"`   // ismételt emlékeztető legfeljebb ennyi percenként
	MonitorChannels        []string `yaml:"monitor_channels"`         // ha üres: channels

	// Jelenlét figyelése (hazaérkezés / távozás jelzése)
	Presences               []KapuPresence `yaml:"presences"` // figyelt személyek listája
	PresenceEntity          string   `yaml:"presence_entity"`           // pl. device_tracker.sm_s928b vagy person.markus (üres = kikapcsolva)
	PresenceName            string   `yaml:"presence_name"`             // a név, ami az üzenetben szerepel
	PresenceIntervalSeconds int      `yaml:"presence_interval_seconds"` // lekérdezés gyakorisága
	PresenceConfirmChecks   int      `yaml:"presence_confirm_checks"`   // ennyi egymás utáni azonos mérés kell (GPS-ugrás ellen)
	PresenceChannels        []string `yaml:"presence_channels"`         // ha üres: monitor_channels / channels
}

func (c *KapuConfig) channelAllowed(channel string) bool {
	channel = strings.TrimSpace(channel)
	if channel == "" {
		return false
	}
	for _, ch := range c.Channels {
		if strings.EqualFold(strings.TrimSpace(ch), channel) {
			return true
		}
	}
	return false
}

func (c *KapuConfig) monitorOn() bool {
	return c.MonitorEnabled == nil || *c.MonitorEnabled
}

func (c *KapuConfig) gateCloseNotifyOn() bool {
	return c.GateCloseNotify == nil || *c.GateCloseNotify
}

// presenceChannelList: ahova a jelenlét- és kapuzárás-üzenetek mennek.
func (c *KapuConfig) presenceChannelList() []string {
	if len(c.PresenceChannels) > 0 {
		return c.PresenceChannels
	}
	return c.alertChannels()
}

func (c *KapuConfig) alertChannels() []string {
	if len(c.MonitorChannels) > 0 {
		return c.MonitorChannels
	}
	return c.Channels
}

func (c *KapuConfig) stateEntityID() string {
	if e := strings.TrimSpace(c.StateEntity); e != "" {
		return e
	}
	if a, ok := c.Actions["nyit"]; ok {
		return a.EntityID
	}
	return ""
}

func LoadKapuConfig() (*KapuConfig, error) {
	data, err := os.ReadFile(kapuConfigPath)
	if err != nil {
		return nil, fmt.Errorf("nem sikerült megnyitni a config fájlt (%s): %w", kapuConfigPath, err)
	}

	var cfg KapuConfig
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("YAML feldolgozási hiba: %w", err)
	}

	cfg.HAURL = strings.TrimRight(strings.TrimSpace(cfg.HAURL), "/")
	cfg.HAToken = strings.TrimSpace(cfg.HAToken)

	if cfg.HAURL == "" {
		return nil, fmt.Errorf("ha_url nincs megadva")
	}
	if cfg.HAToken == "" || cfg.HAToken == "IDE_A_TOKEN" {
		return nil, fmt.Errorf("ha_token nincs beállítva (Home Assistant → Profil → Biztonság → Hosszú élettartamú token)")
	}
	if len(cfg.Channels) == 0 {
		return nil, fmt.Errorf("a channels lista üres")
	}

	// Biztonsági minimum: legalább VIP kell, "bárki" nem engedélyezhető.
	if cfg.MinLevel < 1 {
		cfg.MinLevel = 1
	}
	if cfg.CooldownSeconds <= 0 {
		cfg.CooldownSeconds = 10
	}
	if cfg.TimeoutSeconds <= 0 {
		cfg.TimeoutSeconds = 8
	}
	if cfg.LogFile == "" {
		cfg.LogFile = "./data/kapu.log"
	}
	if cfg.MonitorIntervalMinutes <= 0 {
		cfg.MonitorIntervalMinutes = 10
	}
	if cfg.MonitorConfirmChecks <= 0 {
		cfg.MonitorConfirmChecks = 2
	}
	if cfg.MonitorRepeatMinutes <= 0 {
		cfg.MonitorRepeatMinutes = 30
	}
	if cfg.PresenceIntervalSeconds <= 0 {
		cfg.PresenceIntervalSeconds = 60
	}
	if cfg.GateWatchIntervalSeconds <= 0 {
		cfg.GateWatchIntervalSeconds = 10
	}
	if cfg.PresenceConfirmChecks <= 0 {
		cfg.PresenceConfirmChecks = 2
	}
	if strings.TrimSpace(cfg.PresenceName) == "" {
		cfg.PresenceName = "Valaki"
	}

	// Régi, egyszemélyes forma (presence_entity) is működik, ha nincs presences lista
	if len(cfg.Presences) == 0 && strings.TrimSpace(cfg.PresenceEntity) != "" {
		cfg.Presences = []KapuPresence{{Entity: cfg.PresenceEntity, Name: cfg.PresenceName}}
	}
	cleaned := make([]KapuPresence, 0, len(cfg.Presences))
	seen := make(map[string]bool)
	for _, pr := range cfg.Presences {
		pr.Entity = strings.TrimSpace(pr.Entity)
		pr.Name = strings.TrimSpace(pr.Name)
		if pr.Entity == "" || seen[pr.Entity] {
			continue
		}
		if pr.Name == "" {
			pr.Name = "Valaki"
		}
		seen[pr.Entity] = true
		cleaned = append(cleaned, pr)
	}
	cfg.Presences = cleaned

	// Akciók normalizálása (kisbetű, ékezet nélkül) és ellenőrzése
	valid := make(map[string]KapuAction)
	for name, a := range cfg.Actions {
		key := kapuNormalize(strings.TrimSpace(name))
		a.Domain = strings.TrimSpace(a.Domain)
		a.Service = strings.TrimSpace(a.Service)
		a.EntityID = strings.TrimSpace(a.EntityID)
		if key == "" || a.Domain == "" || a.Service == "" || a.EntityID == "" {
			log.Printf("[Kapu] hibás akció kihagyva: %q", name)
			continue
		}
		valid[key] = a
	}
	if len(valid) == 0 {
		return nil, fmt.Errorf("nincs érvényes akció az actions alatt")
	}
	cfg.Actions = valid

	return &cfg, nil
}

// --------------------------------------------------
// PARANCS FELISMERÉS
// --------------------------------------------------

var kapuAccentReplacer = strings.NewReplacer(
	"á", "a", "é", "e", "í", "i", "ó", "o", "ö", "o", "ő", "o", "ú", "u", "ü", "u", "ű", "u",
)

// kapuNormalize kisbetűsít és eltávolítja a magyar ékezeteket.
func kapuNormalize(s string) string {
	return kapuAccentReplacer.Replace(strings.ToLower(s))
}

func isKapuStatusSub(sub string) bool {
	return sub == "allapot" || sub == "status" || sub == "statusz"
}

// parseKapuCommand felismeri a "!kapu nyit", "kapu nyit", "! kapu nyit" stb. alakokat.
//
// "!" előtaggal a "!kapu" önmagában is parancs (súgó), és az alparancs után lehet még szöveg.
// "!" nélkül csak a pontosan kétszavas, ismert alparancsú üzenet számít parancsnak,
// hogy a sima csevegés ("kapu nyitva van") ne váltson ki semmit.
func parseKapuCommand(text string, cfg *KapuConfig) (sub string, ok bool) {
	norm := kapuNormalize(strings.TrimSpace(text))
	bang := false
	if strings.HasPrefix(norm, "!") {
		bang = true
		norm = strings.TrimSpace(norm[1:])
	}

	fields := strings.Fields(norm)
	if len(fields) == 0 || fields[0] != "kapu" {
		return "", false
	}

	if bang {
		if len(fields) == 1 {
			return "", true // súgó
		}
		return fields[1], true
	}

	if len(fields) != 2 {
		return "", false
	}
	sub = fields[1]
	if _, known := cfg.Actions[sub]; known || isKapuStatusSub(sub) {
		return sub, true
	}
	return "", false
}

// --------------------------------------------------
// PLUGIN STRUCT
// --------------------------------------------------

type KapuPlugin struct {
	bot         *YnMIrC.Client
	adminPlugin *owner.YnmAdminPlugin

	mu      sync.Mutex
	config  *KapuConfig
	cfgMod  time.Time
	lastUse map[string]time.Time
	logMu   sync.Mutex

	// nyitva maradás figyelése
	monMu      sync.Mutex
	openChecks int
	alerted    bool
	lastAlert  time.Time
	stopChan   chan struct{}
	stopOnce   sync.Once

	// jelenlét figyelése
	presMu     sync.Mutex
	presStates map[string]*kapuPresState

	// kapu bezáródásának figyelése
	gateMu   sync.Mutex
	lastGate string

	// HA zónák friendly_name cache-e (jelenlét-üzenetekhez)
	zoneMu    sync.Mutex
	zoneNames map[string]string // normalizált név / slug -> friendly_name
	zoneFetch time.Time
}

func NewKapuPlugin(bot *YnMIrC.Client, adminPlugin *owner.YnmAdminPlugin) (*KapuPlugin, error) {
	cfg, err := LoadKapuConfig()
	if err != nil {
		return nil, err
	}

	p := &KapuPlugin{
		bot:         bot,
		adminPlugin: adminPlugin,
		config:      cfg,
		lastUse:     make(map[string]time.Time),
		stopChan:    make(chan struct{}),
	}
	if info, err := os.Stat(kapuConfigPath); err == nil {
		p.cfgMod = info.ModTime()
	}
	return p, nil
}

func (p *KapuPlugin) Name() string {
	return "Kapu"
}

// currentConfig visszaadja az aktuális configot; ha a fájl módosult, újratölti.
func (p *KapuPlugin) currentConfig() *KapuConfig {
	p.mu.Lock()
	defer p.mu.Unlock()

	if info, err := os.Stat(kapuConfigPath); err == nil && info.ModTime().After(p.cfgMod) {
		p.cfgMod = info.ModTime()
		if cfg, err := LoadKapuConfig(); err != nil {
			log.Printf("[Kapu] config újratöltési hiba, a régi marad: %v", err)
		} else {
			p.config = cfg
			log.Printf("[Kapu] config újratöltve (%d csatorna, %d akció)", len(cfg.Channels), len(cfg.Actions))
		}
	}
	return p.config
}

// --------------------------------------------------
// START / STOP (nyitva maradt kapu figyelése)
// --------------------------------------------------

func (p *KapuPlugin) Start() {
	go p.presenceLoop()
	go p.gateWatchLoop()
	go func() {
		// percenként ébred, de a configban megadott időközönként ellenőriz,
		// így az időköz módosítása is újraindítás nélkül érvénybe lép
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()

		var last time.Time
		for {
			select {
			case <-ticker.C:
				cfg := p.currentConfig()
				if !cfg.monitorOn() {
					continue
				}
				interval := time.Duration(cfg.MonitorIntervalMinutes) * time.Minute
				if !last.IsZero() && time.Since(last) < interval-5*time.Second {
					continue
				}
				last = time.Now()
				p.checkGate(cfg)
			case <-p.stopChan:
				return
			}
		}
	}()
}

func (p *KapuPlugin) Stop() {
	p.stopOnce.Do(func() {
		close(p.stopChan)
	})
}

func (p *KapuPlugin) checkGate(cfg *KapuConfig) {
	state, err := p.fetchState(cfg)
	if err != nil {
		// Hiba esetén a számlálókat nem nullázzuk, nem is riasztunk
		log.Printf("[Kapu] figyelés: állapot lekérdezési hiba: %v", err)
		return
	}
	state = strings.ToLower(state)

	switch state {
	case "open":
		now := time.Now()
		repeat := time.Duration(cfg.MonitorRepeatMinutes) * time.Minute

		p.monMu.Lock()
		p.openChecks++
		checks := p.openChecks
		shouldAlert := false
		if checks >= cfg.MonitorConfirmChecks && (!p.alerted || now.Sub(p.lastAlert) >= repeat) {
			p.alerted = true
			p.lastAlert = now
			shouldAlert = true
		}
		p.monMu.Unlock()

		if shouldAlert {
			msg := "⚠️ Figyelem! A kapu nyitva maradt"
			if mins := (checks - 1) * cfg.MonitorIntervalMinutes; mins > 0 {
				msg += fmt.Sprintf(" (legalább %d perce)", mins)
			}
			msg += "!"
			if _, ok := cfg.Actions["zar"]; ok {
				msg += " Zárás: !kapu zar"
			}
			p.broadcast(cfg, msg)
			p.appendLog(cfg, "MONITOR | nyitva maradt riasztás")
		}

	case "closed":
		p.monMu.Lock()
		wasAlerted := p.alerted
		p.openChecks = 0
		p.alerted = false
		p.monMu.Unlock()

		if wasAlerted {
			// ha a kapuzárás-jelzés (gateWatchLoop) be van kapcsolva, az önállóan jelez, ezért itt nem duplikáljuk
			if !cfg.gateCloseNotifyOn() {
				p.broadcast(cfg, "🟢 A kapu újra zárva.")
			}
			p.appendLog(cfg, "MONITOR | kapu újra zárva")
		}

	default:
		// opening / closing / unavailable / unknown: nem csinálunk semmit
	}
}

// gateWatchLoop sűrűn nézi a kapu állapotát, hogy a bezáródást azonnal jelezni tudja.
func (p *KapuPlugin) gateWatchLoop() {
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()

	var last time.Time
	for {
		select {
		case <-ticker.C:
			cfg := p.currentConfig()
			if !cfg.gateCloseNotifyOn() {
				continue
			}
			interval := time.Duration(cfg.GateWatchIntervalSeconds) * time.Second
			if !last.IsZero() && time.Since(last) < interval-time.Second {
				continue
			}
			last = time.Now()
			p.checkGateClosed(cfg)
		case <-p.stopChan:
			return
		}
	}
}

// checkGateClosed jelzi, ha a kapu nyitott/nyitódó/záródó állapotból "closed" lett.
// Az első mérés csak alapállapot; unavailable/unknown esetén az előző állapot marad.
func (p *KapuPlugin) checkGateClosed(cfg *KapuConfig) {
	raw, err := p.fetchState(cfg)
	if err != nil {
		log.Printf("[Kapu] kapu-figyelés: állapot lekérdezési hiba: %v", err)
		return
	}
	state := strings.ToLower(strings.TrimSpace(raw))
	switch state {
	case "open", "opening", "closing", "closed":
	default:
		return
	}

	p.gateMu.Lock()
	prev := p.lastGate
	p.lastGate = state
	p.gateMu.Unlock()

	var msg string
	switch {
	case prev == "closed" && (state == "opening" || state == "open"):
		msg = "🔓 A kapu nyílik."
	case state == "closed" && (prev == "open" || prev == "opening" || prev == "closing"):
		msg = "🔒 A kapu bezáródott."
	default:
		return
	}
	if p.bot != nil {
		for _, ch := range cfg.presenceChannelList() {
			ch = strings.TrimSpace(ch)
			if ch == "" {
				continue
			}
			p.bot.SendMessage(ch, msg)
		}
	}
	p.appendLog(cfg, "GATE | "+msg)
}

// presenceLoop időnként lekérdezi a jelenlét entitást (device_tracker / person).
func (p *KapuPlugin) presenceLoop() {
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()

	var last time.Time
	for {
		select {
		case <-ticker.C:
			cfg := p.currentConfig()
			if len(cfg.Presences) == 0 {
				continue
			}
			interval := time.Duration(cfg.PresenceIntervalSeconds) * time.Second
			if !last.IsZero() && time.Since(last) < interval-time.Second {
				continue
			}
			last = time.Now()
			p.checkPresence(cfg)
		case <-p.stopChan:
			return
		}
	}
}

// checkPresence jelez, ha az entitás "home" és más állapot között vált.
// Az első mérés csak alapállapot (indításkor nem szól), a váltást pedig
// csak akkor jelenti, ha PresenceConfirmChecks egymás utáni mérés megerősíti.
func (p *KapuPlugin) checkPresence(cfg *KapuConfig) {
	for _, person := range cfg.Presences {
		p.checkPerson(cfg, person)
	}
}

// checkPerson egy személy jelenlétét ellenőrzi.
func (p *KapuPlugin) checkPerson(cfg *KapuConfig, person KapuPresence) {
	entity := person.Entity
	raw, err := p.fetchEntityState(cfg, entity)
	if err != nil {
		log.Printf("[Kapu] jelenlét lekérdezési hiba: %v", err)
		return
	}
	rawState := strings.TrimSpace(raw)
	state := kapuNormalize(rawState)
	if state == "" || state == "unavailable" || state == "unknown" {
		return
	}
	for _, z := range cfg.PresenceNeutralZones {
		if kapuNormalize(strings.TrimSpace(z)) == state {
			return // köztes zóna: az utolsó megerősített állapot marad
		}
	}

	p.presMu.Lock()
	if p.presStates == nil {
		p.presStates = make(map[string]*kapuPresState)
	}
	st := p.presStates[entity]
	if st == nil {
		// első mérés: csak alapállapot, nem jelez
		p.presStates[entity] = &kapuPresState{state: rawState}
		p.presMu.Unlock()
		return
	}
	if kapuNormalize(st.state) == state {
		st.pending, st.count = "", 0
		p.presMu.Unlock()
		return
	}
	// ugyanazt az új állapotot kell PresenceConfirmChecks-szer egymás után mérni
	if st.count == 0 || kapuNormalize(st.pending) != state {
		st.pending, st.count = rawState, 0
	}
	st.count++
	if st.count < cfg.PresenceConfirmChecks {
		p.presMu.Unlock()
		return
	}
	prev := st.state // az előző megerősített állapot (old_state)
	st.state = rawState
	st.pending, st.count = "", 0
	p.presMu.Unlock()

	msgs := p.presenceMessages(cfg, person.Name, prev, rawState)
	if len(msgs) == 0 {
		return
	}

	channels := cfg.PresenceChannels
	if len(channels) == 0 {
		channels = cfg.alertChannels()
	}
	for _, msg := range msgs {
		if p.bot != nil {
			for _, ch := range channels {
				ch = strings.TrimSpace(ch)
				if ch == "" {
					continue
				}
				p.bot.SendMessage(ch, msg)
			}
		}
		p.appendLog(cfg, fmt.Sprintf("PRESENCE | %s | %s -> %s | %s", entity, prev, rawState, msg))
	}
}

// presenceMessages összeállítja az indulás / érkezés üzeneteket az előző és az új állapot alapján.
//   - új állapot "home": "hazaért" (zónából jövet a zóna nevével kiegészítve), indulás-üzenet nincs
//   - különben: indulás az előző állapotból (home -> "hazulról", zóna -> "innen: zóna",
//     egyéb előző állapot -> semmi), majd ha az új állapot zóna, "megérkezett: zóna"
func (p *KapuPlugin) presenceMessages(cfg *KapuConfig, name, prev, cur string) []string {
	prevZone, prevIsZone := p.zoneName(cfg, prev)
	curZone, curIsZone := p.zoneName(cfg, cur)

	if kapuNormalize(cur) == "home" {
		msg := fmt.Sprintf("🏠 %s hazaért", name)
		if prevIsZone {
			msg += fmt.Sprintf(" (%s felől)", prevZone)
		}
		return []string{msg}
	}

	var out []string
	switch {
	case kapuNormalize(prev) == "home":
		out = append(out, fmt.Sprintf("🚗 %s elindult hazulról", name))
	case prevIsZone:
		out = append(out, fmt.Sprintf("🚗 %s elindult innen: %s", name, prevZone))
	}
	if curIsZone {
		out = append(out, fmt.Sprintf("📍 %s megérkezett: %s", name, curZone))
	}
	return out
}

// zoneName: ha az állapot egy HA zóna (nem home / not_home / unknown / unavailable),
// visszaadja a zóna friendly_name-ét.
func (p *KapuPlugin) zoneName(cfg *KapuConfig, state string) (string, bool) {
	state = strings.TrimSpace(state)
	switch kapuNormalize(state) {
	case "", "home", "not_home", "unknown", "unavailable":
		return "", false
	}
	zones := p.zones(cfg)
	if len(zones) == 0 {
		// a zónalista nem elérhető: a HA a zóna nevét adja állapotként, azt használjuk
		return state, true
	}
	name, ok := zones[kapuNormalize(state)]
	return name, ok
}

// zones a HA zóna entitásainak friendly_name-jeit adja (10 percig cache-elve).
func (p *KapuPlugin) zones(cfg *KapuConfig) map[string]string {
	p.zoneMu.Lock()
	defer p.zoneMu.Unlock()

	if p.zoneNames != nil && time.Since(p.zoneFetch) < 10*time.Minute {
		return p.zoneNames
	}
	m, err := p.fetchZones(cfg)
	if err != nil {
		log.Printf("[Kapu] zónalista lekérdezési hiba: %v", err)
		p.zoneFetch = time.Now().Add(-9 * time.Minute) // egy perc múlva újrapróbál
		return p.zoneNames
	}
	p.zoneNames, p.zoneFetch = m, time.Now()
	return m
}

func (p *KapuPlugin) fetchZones(cfg *KapuConfig) (map[string]string, error) {
	req, err := http.NewRequest("GET", cfg.HAURL+"/api/states", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+cfg.HAToken)

	client := &http.Client{Timeout: time.Duration(cfg.TimeoutSeconds) * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %s", resp.Status)
	}

	var all []struct {
		EntityID   string `json:"entity_id"`
		Attributes struct {
			FriendlyName string `json:"friendly_name"`
		} `json:"attributes"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&all); err != nil {
		return nil, fmt.Errorf("érvénytelen válasz: %w", err)
	}

	m := make(map[string]string)
	for _, s := range all {
		if !strings.HasPrefix(s.EntityID, "zone.") || s.EntityID == "zone.home" {
			continue
		}
		slug := strings.TrimPrefix(s.EntityID, "zone.")
		fn := strings.TrimSpace(s.Attributes.FriendlyName)
		if fn == "" {
			fn = slug
		}
		m[kapuNormalize(fn)] = fn
		m[kapuNormalize(slug)] = fn
	}
	return m, nil
}

func (p *KapuPlugin) broadcast(cfg *KapuConfig, text string) {
	if p.bot == nil {
		return
	}
	for _, ch := range cfg.alertChannels() {
		ch = strings.TrimSpace(ch)
		if ch == "" {
			continue
		}
		p.bot.SendMessage(ch, text)
	}
}

// --------------------------------------------------
// PARANCSKEZELÉS
// --------------------------------------------------

func (p *KapuPlugin) HandleMessage(msg YnMIrC.Message) string {
	// gyors előszűrés, hogy ne olvassuk a configot minden üzenetnél
	if !strings.Contains(kapuNormalize(msg.Text), "kapu") {
		return ""
	}

	cfg := p.currentConfig()

	sub, ok := parseKapuCommand(msg.Text, cfg)
	if !ok {
		return ""
	}

	// Csak IRC (hostmask nélkül nincs megbízható azonosítás), és csak az engedélyezett csatornákon.
	// Máshol szó nélkül figyelmen kívül hagyjuk, hogy ne áruljuk el a parancs létezését.
	if msg.Sender == "" || !cfg.channelAllowed(msg.Channel) {
		return ""
	}

	nick, hostmask := p.adminPlugin.GetEffectiveUser(msg.Sender)
	if !YnMModule.HasMinAdminLevelWithDB(p.adminPlugin.Db, nick, hostmask, msg.Channel, cfg.MinLevel) {
		p.logEvent(cfg, msg, "DENIED", "nincs jogosultság")
		return ynmPick(nick, "❌ Nincs jogosultságod a kapu kezeléséhez.", "❌ Nu ai dreptul să gestionezi poarta.", "❌ You do not have permission to control the gate.", "❌ У вас нет прав на управление воротами.", "❌ Du hast keine Berechtigung, das Tor zu steuern.")
	}

	if sub == "" {
		return p.usage(cfg, ynmLang(nick))
	}

	// Állapot lekérdezés
	if isKapuStatusSub(sub) {
		return p.handleStatus(cfg, ynmLang(nick))
	}

	action, ok := cfg.Actions[sub]
	if !ok {
		return p.usage(cfg, ynmLang(nick))
	}

	// Cooldown akciónként (spam ellen)
	if left := p.cooldownLeft(sub, time.Duration(cfg.CooldownSeconds)*time.Second); left > 0 {
		return fmt.Sprintf(ynmPick(nick, "⏳ Várj még %d másodpercet, %s.", "⏳ Așteaptă încă %d secunde, %s.", "⏳ Wait %d more seconds, %s.", "⏳ Подождите ещё %d секунд, %s.", "⏳ Warte noch %d Sekunden, %s."), int(left.Seconds())+1, msg.Nick)
	}

	if err := p.callService(cfg, action); err != nil {
		log.Printf("[Kapu] Home Assistant hiba (%s, %s): %v", sub, msg.Nick, err)
		p.logEvent(cfg, msg, "ERROR", fmt.Sprintf("%s: %v", sub, err))
		return ynmPick(nick, "❌ A kapu parancs nem sikerült (Home Assistant nem válaszolt rendesen).", "❌ Comanda porții a eșuat (Home Assistant nu a răspuns corect).", "❌ The gate command failed (Home Assistant did not respond properly).", "❌ Команда ворот не удалась (Home Assistant не ответил корректно).", "❌ Der Tor-Befehl ist fehlgeschlagen (Home Assistant hat nicht richtig geantwortet).")
	}

	p.logEvent(cfg, msg, "OK", sub)
	switch sub {
	case "nyit":
		return fmt.Sprintf(ynmPick(nick, "🚪 Kapunyitás elküldve, %s!", "🚪 Deschiderea porții trimisă, %s!", "🚪 Gate opening sent, %s!", "🚪 Открытие ворот отправлено, %s!", "🚪 Tor-Öffnung gesendet, %s!"), msg.Nick)
	case "zar":
		return fmt.Sprintf(ynmPick(nick, "🔒 Kapuzárás elküldve, %s!", "🔒 Închiderea porții trimisă, %s!", "🔒 Gate closing sent, %s!", "🔒 Закрытие ворот отправлено, %s!", "🔒 Tor-Schließung gesendet, %s!"), msg.Nick)
	default:
		return fmt.Sprintf(ynmPick(nick, "✅ Kapu parancs (%s) elküldve, %s!", "✅ Comanda porții (%s) trimisă, %s!", "✅ Gate command (%s) sent, %s!", "✅ Команда ворот (%s) отправлена, %s!", "✅ Tor-Befehl (%s) gesendet, %s!"), sub, msg.Nick)
	}
}

func (p *KapuPlugin) usage(cfg *KapuConfig, lang string) string {
	names := make([]string, 0, len(cfg.Actions)+1)
	for name := range cfg.Actions {
		names = append(names, "!kapu "+name)
	}
	sort.Strings(names)
	names = append(names, "!kapu allapot")
	return ynmPickLang(lang, "Használat: ", "Utilizare: ", "Usage: ", "Использование: ", "Verwendung: ") + strings.Join(names, " | ")
}

func (p *KapuPlugin) cooldownLeft(key string, d time.Duration) time.Duration {
	p.mu.Lock()
	defer p.mu.Unlock()

	if last, ok := p.lastUse[key]; ok {
		if left := d - time.Since(last); left > 0 {
			return left
		}
	}
	p.lastUse[key] = time.Now()
	return 0
}

// --------------------------------------------------
// HOME ASSISTANT API
// --------------------------------------------------

func (p *KapuPlugin) callService(cfg *KapuConfig, a KapuAction) error {
	body, err := json.Marshal(map[string]string{"entity_id": a.EntityID})
	if err != nil {
		return err
	}

	url := fmt.Sprintf("%s/api/services/%s/%s", cfg.HAURL, a.Domain, a.Service)
	req, err := http.NewRequest("POST", url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+cfg.HAToken)
	req.Header.Set("Content-Type", "application/json")

	client := &http.Client{Timeout: time.Duration(cfg.TimeoutSeconds) * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, resp.Body)

	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		return fmt.Errorf("HTTP %s", resp.Status)
	}
	return nil
}

// fetchState lekérdezi a kapu entitás nyers állapotát (open, closed, opening, ...).
func (p *KapuPlugin) fetchState(cfg *KapuConfig) (string, error) {
	entity := cfg.stateEntityID()
	if entity == "" {
		return "", fmt.Errorf("nincs beállítva állapot entitás (state_entity)")
	}
	return p.fetchEntityState(cfg, entity)
}

// fetchEntityState lekérdezi egy tetszőleges HA entitás nyers állapotát.
func (p *KapuPlugin) fetchEntityState(cfg *KapuConfig, entity string) (string, error) {

	req, err := http.NewRequest("GET", fmt.Sprintf("%s/api/states/%s", cfg.HAURL, entity), nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+cfg.HAToken)

	client := &http.Client{Timeout: time.Duration(cfg.TimeoutSeconds) * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("HTTP %s", resp.Status)
	}

	var st struct {
		State string `json:"state"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&st); err != nil {
		return "", fmt.Errorf("érvénytelen válasz: %w", err)
	}
	return st.State, nil
}

func (p *KapuPlugin) handleStatus(cfg *KapuConfig, lang string) string {
	state, err := p.fetchState(cfg)
	if err != nil {
		log.Printf("[Kapu] állapot lekérdezési hiba: %v", err)
		return ynmPickLang(lang, "❌ Az állapot nem kérdezhető le (a Home Assistant nem elérhető, vagy az entitás nem található).", "❌ Starea nu poate fi preluată (Home Assistant nu este disponibil sau entitatea nu a fost găsită).", "❌ The state cannot be fetched (Home Assistant is unavailable, or the entity was not found).", "❌ Не удалось получить состояние (Home Assistant недоступен или сущность не найдена).", "❌ Der Zustand kann nicht abgerufen werden (Home Assistant ist nicht verfügbar oder die Entität wurde nicht gefunden).")
	}
	return ynmPickLang(lang, "🚪 Kapu állapota: ", "🚪 Starea porții: ", "🚪 Gate state: ", "🚪 Состояние ворот: ", "🚪 Tor-Zustand: ") + kapuStateLabel(state, lang)
}

func kapuStateLabel(state, lang string) string {
	switch strings.ToLower(state) {
	case "open":
		return ynmPickLang(lang, "nyitva", "deschisă", "open", "открыты", "offen")
	case "closed":
		return ynmPickLang(lang, "zárva", "închisă", "closed", "закрыты", "geschlossen")
	case "opening":
		return ynmPickLang(lang, "nyílik", "se deschide", "opening", "открываются", "öffnet")
	case "closing":
		return ynmPickLang(lang, "záródik", "se închide", "closing", "закрываются", "schließt")
	case "on":
		return ynmPickLang(lang, "be (on)", "pornit (on)", "on", "включено (on)", "an")
	case "off":
		return ynmPickLang(lang, "ki (off)", "oprit (off)", "off", "выключено (off)", "aus")
	case "unavailable":
		return ynmPickLang(lang, "nem elérhető", "indisponibil", "unavailable", "недоступно", "nicht verfügbar")
	case "unknown", "":
		return ynmPickLang(lang, "ismeretlen", "necunoscut", "unknown", "неизвестно", "unbekannt")
	default:
		return state
	}
}

// --------------------------------------------------
// NAPLÓZÁS
// --------------------------------------------------

func (p *KapuPlugin) logEvent(cfg *KapuConfig, msg YnMIrC.Message, result, detail string) {
	p.appendLog(cfg, fmt.Sprintf("%s | %s | %s | %s | %s", result, msg.Channel, msg.Nick, msg.Sender, detail))
}

func (p *KapuPlugin) appendLog(cfg *KapuConfig, line string) {
	p.logMu.Lock()
	defer p.logMu.Unlock()

	f, err := os.OpenFile(cfg.LogFile, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		log.Printf("[Kapu] log fájl hiba: %v", err)
		return
	}
	defer f.Close()

	fmt.Fprintf(f, "[%s] %s\n", time.Now().Format("2006-01-02 15:04:05"), line)
}

func (p *KapuPlugin) OnTick() []YnMIrC.Message {
	return nil
}
