package ynm

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"git.ynm.hu/markus/YnM-Go/YnMIrC"
	"gopkg.in/yaml.v3"
)

const (
	nctaskDefaultStateFile = "./data/nctasks_state.json"
	nctaskDefaultLogFile   = "./logs/nctasks.log"
	nctaskStartDelay       = 30 * time.Second // idő az IRC csatlakozásra
	nctaskMaxMsgs          = 10
)

type NCTasksConfig struct {
	Enabled             bool     `yaml:"enabled"`
	URL                 string   `yaml:"url"`
	Username            string   `yaml:"username"`
	Password            string   `yaml:"password"`
	PollIntervalSeconds int      `yaml:"poll_interval_seconds"`
	TimeoutSeconds      int      `yaml:"timeout_seconds"`
	StateFile           string   `yaml:"state_file"`
	LogFile             string   `yaml:"log_file"`
	IgnoreInitialState  bool     `yaml:"ignore_initial_state"`
	Notify              []string `yaml:"notify"`
	Events              struct {
		New                bool `yaml:"new"`
		Completed          bool `yaml:"completed"`
		Modified           bool `yaml:"modified"`
		Reopened           bool `yaml:"reopened"`
		Deleted            bool `yaml:"deleted"`
		NotifyOtherChanges bool `yaml:"notify_other_changes"`
	} `yaml:"events"`
}

type nctaskRecord struct {
	UID       string `json:"uid"`
	ETag      string `json:"etag"`
	Status    string `json:"status"`
	Summary   string `json:"summary"`
	Completed string `json:"completed"`
}

type nctaskState struct {
	URL   string                  `json:"url"`
	Items map[string]nctaskRecord `json:"items"`
	// Az utolsó feldolgozott lekérdezés ideje
	Checked time.Time `json:"checked"`
}

type davMultistatus struct {
	Responses []davResponse `xml:"response"`
}

type davResponse struct {
	Propstats []davPropstat `xml:"propstat"`
}

type davPropstat struct {
	Prop davProp `xml:"prop"`
}

type davProp struct {
	GetETag      string `xml:"getetag"`
	CalendarData string `xml:"calendar-data"`
}

type NextcloudTasksPlugin struct {
	bot        *YnMIrC.Client
	configPath string
	stopCh     chan struct{}
	startOnce  sync.Once
	stopOnce   sync.Once

	// tickMu védi: state, hasState, lastPoll, lastConfigErr
	tickMu         sync.Mutex
	state          nctaskState
	hasState       bool
	stateLoaded    bool
	lastPoll       time.Time
	lastConfigErr  string
	lastFetchErr   string
	lastFetchErrAt time.Time
	authBackoffUntil time.Time // 401/403 után eddig nem próbálkozunk újra

	logMu   sync.Mutex
	logFile string
}

const nctaskReportXML = `<?xml version="1.0" encoding="utf-8"?>
<c:calendar-query xmlns:d="DAV:" xmlns:c="urn:ietf:params:xml:ns:caldav">
  <d:prop>
    <d:getetag/>
    <c:calendar-data/>
  </d:prop>
  <c:filter>
    <c:comp-filter name="VCALENDAR">
      <c:comp-filter name="VTODO"/>
    </c:comp-filter>
  </c:filter>
</c:calendar-query>`

func NewNextcloudTasksPlugin(bot *YnMIrC.Client) *NextcloudTasksPlugin {
	return &NextcloudTasksPlugin{
		bot:        bot,
		configPath: "YnMConfig/nctasks.yaml",
		stopCh:     make(chan struct{}),
		logFile:    nctaskDefaultLogFile,
	}
}

func (p *NextcloudTasksPlugin) Name() string {
	return "NCTasks"
}

// Start nem blokkol. A konfigurációt minden körben újraolvassa,
// így az enabled átállításához nem kell újraindítani a botot.
func (p *NextcloudTasksPlugin) Start() {
	p.startOnce.Do(func() {
		p.logLine("INFO", "NCTasks plugin elindult.")
		go func() {
			wait := nctaskStartDelay
			for {
				select {
				case <-p.stopCh:
					return
				case <-time.After(wait):
				}
				p.OnTick()

				cfg, err := p.readConfig()
				wait = 60 * time.Second
				if err == nil {
					wait = time.Duration(cfg.PollIntervalSeconds) * time.Second
				}
			}
		}()
	})
}

func (p *NextcloudTasksPlugin) Stop() {
	p.stopOnce.Do(func() { close(p.stopCh) })
}

func (p *NextcloudTasksPlugin) HandleMessage(msg YnMIrC.Message) string {
	return ""
}

// OnTick-et a bot is hívhatja, ezért nem fut párhuzamosan,
// és a beállított időköznél sűrűbben nem kérdez le.
func (p *NextcloudTasksPlugin) OnTick() []YnMIrC.Message {
	if !p.tickMu.TryLock() {
		return nil
	}
	defer p.tickMu.Unlock()

	cfg, err := p.readConfig()
	if err != nil {
		p.logConfigProblem(fmt.Sprintf("Config hiba (%s): %v", p.configPath, err))
		return nil
	}
	p.setLogFile(cfg.LogFile)

	if !cfg.Enabled {
		p.logConfigProblem("A plugin ki van kapcsolva (enabled: false).")
		return nil
	}
	if cfg.URL == "" || cfg.Password == "" {
		p.logConfigProblem("Hiányzik az url vagy a password (NCTASKS_PASSWORD).")
		return nil
	}
	p.lastConfigErr = ""
	if time.Now().Before(p.authBackoffUntil) {
		return nil // CalDAV auth hiba: ritka újrapróbálás, spam nélkül
	}

	// 1 mp ráhagyás az időzítő pontatlanságára
	interval := time.Duration(cfg.PollIntervalSeconds) * time.Second
	if !p.lastPoll.IsZero() && time.Since(p.lastPoll) < interval-time.Second {
		return nil
	}
	p.lastPoll = time.Now()

	if !p.stateLoaded {
		p.loadState(cfg.StateFile)
		p.stateLoaded = true
	}

	client := &http.Client{Timeout: time.Duration(cfg.TimeoutSeconds) * time.Second}
	fetched, err := fetchNCTasks(client, cfg)
	if err != nil {
		if isNCTaskAuthError(err) {
			// 401/403: új Nextcloud app jelszó kell. 6 óránként próbáljuk
			// újra, és csak egyszer figyelmeztetünk, nem óránként spammelünk.
			p.authBackoffUntil = time.Now().Add(6 * time.Hour)
			if err.Error() != p.lastFetchErr || time.Since(p.lastFetchErrAt) > 6*time.Hour {
				p.logLine("ERROR", "CalDAV 401/403: érvénytelen Nextcloud app jelszó, új app jelszó kell az nctasks.yaml-ba. Újrapróbálás 6 óra múlva.")
				p.lastFetchErr = err.Error()
				p.lastFetchErrAt = time.Now()
			}
			return nil
		}
		if err.Error() != p.lastFetchErr || time.Since(p.lastFetchErrAt) > time.Hour {
			p.logLine("ERROR", fmt.Sprintf("CalDAV lekérdezési hiba: %v", err))
			p.lastFetchErr = err.Error()
			p.lastFetchErrAt = time.Now()
		}
		return nil
	}
	p.authBackoffUntil = time.Time{}
	p.lastFetchErr = ""
	p.logLine("INFO", fmt.Sprintf("Lekérdezés OK: %d feladat.", len(fetched)))

	// Első futás, vagy megváltozott a lista címe
	initial := !p.hasState || (p.state.URL != "" && p.state.URL != cfg.URL)

	prev := p.state.Items
	if initial {
		prev = map[string]nctaskRecord{}
	}

	var messages []string
	if initial && cfg.IgnoreInitialState {
		p.logLine("INFO", "Kezdeti állapot rögzítve, értesítés kihagyva.")
	} else {
		messages = buildNCTaskDiffMessages(prev, fetched, cfg, nil)
		if len(messages) > 0 {
			// Ha ez nem sikerül, az üzenet név nélkül megy ki
			actors, err := fetchNCTaskActors(client, cfg, p.state.Checked)
			if err != nil {
				p.logLine("WARN", fmt.Sprintf("A módosító neve nem kérhető le: %v", err))
			} else {
				messages = buildNCTaskDiffMessages(prev, fetched, cfg, actors)
			}
		}
	}

	// Ha nincs bot, nem mentünk, hogy a változás ne vesszen el
	if len(messages) > 0 && p.bot == nil {
		p.logLine("ERROR", "Nincs IRC kliens, az üzenetek nem küldhetők el.")
		return nil
	}

	for _, msg := range messages {
		for _, target := range cfg.Notify {
			for _, part := range splitIRCMessageRunes(msg, 400) {
				p.logLine("INFO", fmt.Sprintf("Küldés -> %s: %s", target, part))
				p.bot.SendMessage(target, part)
			}
		}
	}

	p.state = nctaskState{URL: cfg.URL, Items: fetched, Checked: p.lastPoll}
	p.hasState = true
	if err := saveNCTaskStateAtomic(cfg.StateFile, p.state); err != nil {
		p.logLine("ERROR", fmt.Sprintf("Állapotmentési hiba: %v", err))
	}
	return nil
}

func (p *NextcloudTasksPlugin) readConfig() (NCTasksConfig, error) {
	cfg := NCTasksConfig{
		PollIntervalSeconds: 60,
		TimeoutSeconds:      15,
		StateFile:           nctaskDefaultStateFile,
		LogFile:             nctaskDefaultLogFile,
		IgnoreInitialState:  true,
		Notify:              []string{"#Csalad"},
	}
	cfg.Events.New = true
	cfg.Events.Completed = true
	cfg.Events.Modified = true
	cfg.Events.Reopened = true
	cfg.Events.Deleted = true
	cfg.Events.NotifyOtherChanges = true

	data, err := os.ReadFile(p.configPath)
	if err != nil {
		return cfg, err
	}
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return cfg, err
	}

	// A környezeti változó felülírja a YAML jelszót
	pass := strings.TrimSpace(cfg.Password)
	if env := strings.TrimSpace(os.Getenv("NCTASKS_PASSWORD")); env != "" {
		cfg.Password = env
	} else if strings.HasPrefix(pass, "${") && strings.HasSuffix(pass, "}") {
		cfg.Password = strings.TrimSpace(os.Getenv(pass[2 : len(pass)-1]))
	}

	cfg.URL = strings.TrimSpace(cfg.URL)
	if cfg.PollIntervalSeconds < 15 {
		cfg.PollIntervalSeconds = 15
	}
	if cfg.TimeoutSeconds <= 0 {
		cfg.TimeoutSeconds = 15
	}
	if strings.TrimSpace(cfg.StateFile) == "" {
		cfg.StateFile = nctaskDefaultStateFile
	}
	if len(cfg.Notify) == 0 {
		cfg.Notify = []string{"#Csalad"}
	}
	return cfg, nil
}

func (p *NextcloudTasksPlugin) loadState(path string) {
	data, err := os.ReadFile(path)
	if err != nil {
		if !os.IsNotExist(err) {
			p.logLine("ERROR", fmt.Sprintf("Állapot olvasási hiba: %v", err))
		}
		return
	}
	var st nctaskState
	if err := json.Unmarshal(data, &st); err != nil {
		p.logLine("ERROR", fmt.Sprintf("Sérült állapotfájl: %v", err))
		return
	}
	if st.Items != nil {
		p.state = st
		p.hasState = true
	}
}

// Ugyanazt a config hibát csak egyszer írja ki.
func (p *NextcloudTasksPlugin) logConfigProblem(msg string) {
	if msg != p.lastConfigErr {
		p.lastConfigErr = msg
		p.logLine("ERROR", msg)
	}
}

func (p *NextcloudTasksPlugin) setLogFile(path string) {
	p.logMu.Lock()
	defer p.logMu.Unlock()
	p.logFile = path
}

func (p *NextcloudTasksPlugin) logLine(level, msg string) {
	p.logMu.Lock()
	defer p.logMu.Unlock()

	line := fmt.Sprintf("[%s] [%s] %s\n", time.Now().Format("2006-01-02 15:04:05"), level, msg)
	// A konzolra is, hogy rossz logútvonal esetén se maradjon néma
	fmt.Fprint(os.Stderr, "[NCTasks] "+line)

	if strings.TrimSpace(p.logFile) == "" {
		return
	}
	_ = os.MkdirAll(filepath.Dir(p.logFile), 0o750)
	f, err := os.OpenFile(p.logFile, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.WriteString(line)
}

func isNCTaskAuthError(err error) bool {
	if err == nil {
		return false
	}
	s := err.Error()
	return strings.Contains(s, "státusz 401") || strings.Contains(s, "státusz 403")
}

func fetchNCTasks(client *http.Client, cfg NCTasksConfig) (map[string]nctaskRecord, error) {
	req, err := http.NewRequest("REPORT", cfg.URL, bytes.NewBufferString(nctaskReportXML))
	if err != nil {
		return nil, err
	}
	req.SetBasicAuth(cfg.Username, cfg.Password)
	req.Header.Set("Depth", "1")
	req.Header.Set("Content-Type", "application/xml; charset=utf-8")

	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusMultiStatus {
		snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return nil, fmt.Errorf("váratlan HTTP státusz %d: %s", resp.StatusCode, strings.TrimSpace(string(snippet)))
	}

	var ms davMultistatus
	if err := xml.NewDecoder(resp.Body).Decode(&ms); err != nil {
		return nil, fmt.Errorf("XML feldolgozási hiba: %w", err)
	}

	out := make(map[string]nctaskRecord)
	for _, r := range ms.Responses {
		for _, ps := range r.Propstats {
			if strings.TrimSpace(ps.Prop.CalendarData) == "" {
				continue
			}
			rec := parseVTodoMaster(ps.Prop.CalendarData, normalizeETag(ps.Prop.GetETag))
			if rec.UID != "" {
				out[rec.UID] = rec
			}
		}
	}
	return out, nil
}

// fetchNCTaskActors feladat UID -> a legutóbbi módosító neve,
// a Nextcloud Activity API alapján.
func fetchNCTaskActors(client *http.Client, cfg NCTasksConfig, since time.Time) (map[string]string, error) {
	i := strings.Index(cfg.URL, "/remote.php/")
	if i < 0 {
		return nil, fmt.Errorf("az url-ben nincs /remote.php/")
	}
	endpoint := cfg.URL[:i] + "/ocs/v2.php/apps/activity/api/v2/activity/all?format=json&limit=50"

	req, err := http.NewRequest("GET", endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.SetBasicAuth(cfg.Username, cfg.Password)
	req.Header.Set("OCS-APIRequest", "true")

	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP státusz %d", resp.StatusCode)
	}

	var body struct {
		OCS struct {
			Data []struct {
				Type        string            `json:"type"`
				SubjectRich []json.RawMessage `json:"subject_rich"`
				Datetime    time.Time         `json:"datetime"`
			} `json:"data"`
		} `json:"ocs"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return nil, err
	}

	actors := make(map[string]string)
	// A lista a legújabbal kezdődik
	for _, a := range body.OCS.Data {
		if a.Type != "calendar_todo" || len(a.SubjectRich) < 2 {
			continue
		}
		// 2 perc ráhagyás az órák eltérésére
		if !since.IsZero() && a.Datetime.Before(since.Add(-2*time.Minute)) {
			continue
		}
		var params struct {
			Actor struct {
				ID   string `json:"id"`
				Name string `json:"name"`
			} `json:"actor"`
			Todo struct {
				ID string `json:"id"`
			} `json:"todo"`
		}
		if err := json.Unmarshal(a.SubjectRich[1], &params); err != nil {
			continue
		}
		name := nctaskTitle(params.Actor.Name, params.Actor.ID)
		if _, seen := actors[params.Todo.ID]; !seen && params.Todo.ID != "" {
			actors[params.Todo.ID] = strings.Join(strings.Fields(name), " ")
		}
	}
	return actors, nil
}

func normalizeETag(raw string) string {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "W/")
	s = strings.TrimPrefix(s, "w/")
	return strings.Trim(strings.TrimSpace(s), "\"")
}

// parseVTodoMaster a fő VTODO-t adja vissza (RECURRENCE-ID nélkülit).
func parseVTodoMaster(ics string, etag string) nctaskRecord {
	s := strings.ReplaceAll(ics, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	// Folded sorok összefűzése
	s = strings.ReplaceAll(s, "\n ", "")
	s = strings.ReplaceAll(s, "\n\t", "")

	var rec nctaskRecord
	inTodo, inAlarm, isOverride := false, false, false

	for _, line := range strings.Split(s, "\n") {
		switch strings.TrimSpace(line) {
		case "BEGIN:VTODO":
			rec = nctaskRecord{ETag: etag}
			inTodo, inAlarm, isOverride = true, false, false
			continue
		case "END:VTODO":
			if inTodo && !isOverride && rec.UID != "" {
				return rec
			}
			inTodo = false
			continue
		case "BEGIN:VALARM":
			inAlarm = true
			continue
		case "END:VALARM":
			inAlarm = false
			continue
		}
		if !inTodo || inAlarm {
			continue
		}

		name, val := splitICalProperty(line)
		val = strings.TrimSpace(val)
		switch name {
		case "UID":
			rec.UID = val
		case "RECURRENCE-ID":
			isOverride = true
		case "SUMMARY":
			rec.Summary = unescapeICalText(val)
		case "STATUS":
			rec.Status = strings.ToUpper(val)
		case "COMPLETED":
			rec.Completed = val
		}
	}
	return nctaskRecord{}
}

// splitICalProperty figyel az idézőjeles paraméterekben lévő ':' és ';' jelekre.
func splitICalProperty(line string) (string, string) {
	quoted := false
	nameEnd := -1
	for i := 0; i < len(line); i++ {
		switch line[i] {
		case '"':
			quoted = !quoted
		case ';':
			if !quoted && nameEnd < 0 {
				nameEnd = i
			}
		case ':':
			if !quoted {
				if nameEnd < 0 {
					nameEnd = i
				}
				return strings.ToUpper(strings.TrimSpace(line[:nameEnd])), line[i+1:]
			}
		}
	}
	return "", ""
}

func unescapeICalText(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			i++
			if s[i] == 'n' || s[i] == 'N' {
				b.WriteByte(' ')
			} else {
				b.WriteByte(s[i])
			}
			continue
		}
		b.WriteByte(s[i])
	}
	// Vezérlőkarakter ne kerülhessen az IRC sorba
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return ' '
		}
		return r
	}, b.String()))
}

func sortedUIDs(m map[string]nctaskRecord) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func nctaskTitle(candidates ...string) string {
	for _, c := range candidates {
		if c != "" {
			return c
		}
	}
	return "(névtelen)"
}

func buildNCTaskDiffMessages(prev, curr map[string]nctaskRecord, cfg NCTasksConfig, actors map[string]string) []string {
	var msgs []string
	by := func(uid string) string {
		if name := actors[uid]; name != "" {
			return " (" + name + ")"
		}
		return ""
	}

	for _, uid := range sortedUIDs(curr) {
		cur := curr[uid]
		old, exists := prev[uid]
		if !exists {
			if cfg.Events.New {
				msgs = append(msgs, "🆕 Új feladat: "+nctaskTitle(cur.Summary, uid)+by(uid))
			}
			continue
		}
		if old == cur {
			continue
		}

		title := nctaskTitle(cur.Summary, old.Summary, uid)
		wasDone := old.Status == "COMPLETED" || old.Completed != ""
		isDone := cur.Status == "COMPLETED" || cur.Completed != ""

		switch {
		case !wasDone && isDone:
			if cfg.Events.Completed {
				msgs = append(msgs, "✅ Teljesítve: "+title+by(uid))
			}
		case wasDone && !isDone:
			if cfg.Events.Reopened {
				msgs = append(msgs, "🔄 Újranyitva: "+title+by(uid))
			}
		case old.Summary != cur.Summary && old.Summary != "" && cur.Summary != "":
			if cfg.Events.Modified {
				msgs = append(msgs, fmt.Sprintf("✏️ Átnevezve: %s → %s%s", old.Summary, cur.Summary, by(uid)))
			}
		default:
			if cfg.Events.Modified && cfg.Events.NotifyOtherChanges {
				msgs = append(msgs, "✏️ Módosítva: "+title+by(uid))
			}
		}
	}

	if cfg.Events.Deleted {
		for _, uid := range sortedUIDs(prev) {
			if _, exists := curr[uid]; !exists {
				msgs = append(msgs, "🗑️ Törölve: "+nctaskTitle(prev[uid].Summary, uid)+by(uid))
			}
		}
	}

	if len(msgs) > nctaskMaxMsgs {
		extra := len(msgs) - nctaskMaxMsgs
		msgs = append(msgs[:nctaskMaxMsgs], fmt.Sprintf("(+%d további változás)", extra))
	}
	return msgs
}

func saveNCTaskStateAtomic(path string, st nctaskState) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	tmpPath := path + ".tmp"
	if err := os.WriteFile(tmpPath, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmpPath, path)
}

func splitIRCMessageRunes(s string, maxRunes int) []string {
	runes := []rune(s)
	if maxRunes <= 0 || len(runes) <= maxRunes {
		return []string{s}
	}
	var parts []string
	for len(runes) > maxRunes {
		parts = append(parts, string(runes[:maxRunes]))
		runes = runes[maxRunes:]
	}
	return append(parts, string(runes))
}
