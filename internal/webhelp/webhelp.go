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

// Package webhelp: webes Help buborék (Márkus, 2026-12-31).
// A ynm-go.ynm.hu főoldalon és a panel nyitóoldalán lebegő Help
// buborékból írt üzenet IRC cél szobába és WhatsApp privátba megy
// Márkusnak. Egyszerre csak 1 aktív beszélgetés van, a többi
// látogató sorban vár (sorszámmal és markus@ynm.hu e-mail
// tippel). Márkusnak NEM kell kódot írnia: sima üzenete
// WhatsApp privátban / IRC cél szobában mindig az aktívnak megy,
// lezárás "!close", ekkor a sorban következő lép elő. A rövid
// kód (#A1) csak belső azonosító és az értesítésekben látszik;
// "#A1 szöveg" / "!web A1 szöveg" rejtett lehetőségként megmarad,
// de csak aktív beszélgetésre. Beszélgetés 2 óra inaktivitás
// után lejár, aktív lejáratakor a következő automatikusan előrelép.
// IP/telefonszám sehol nem tárolódik és nem jelenik meg; a
// látogató session tokenjének csak a hash-e van meg.
package webhelp

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"

	"gopkg.in/yaml.v3"
)

// ConfigPath: panel Bot Control által írt, bot által figyelt fájl.
const ConfigPath = "YnMConfig/web-help.yaml"

// StorePath: beszélgetések (csak token-hash, név, üzenetek), 0600.
const StorePath = "data/web-help.json"

// ActiveTTL: ennyi inaktivitás után jár le egy beszélgetés.
const ActiveTTL = 2 * time.Hour

// keepTTL: lejárt beszélgetést ennyi ideig tartunk meg, hogy a
// késői válaszra "lejárt" jelzés mehessen, utána törlődik.
const keepTTL = 24 * time.Hour

type Config struct {
	Enabled  bool   `yaml:"enabled" json:"enabled"`
	Channel  string `yaml:"channel" json:"channel"`
	WhatsApp bool   `yaml:"whatsapp" json:"whatsapp"`
}

func DefaultConfig() Config {
	return Config{Enabled: true, Channel: "#YnM-Go-Privat", WhatsApp: true}
}

var channelRe = regexp.MustCompile(`^[#&][^\s,]{1,63}$`)

var (
	cfgMu     sync.Mutex
	cfgCache  Config
	cfgMtime  time.Time
	cfgLoaded bool
)

// LoadConfig reads the panel-written config (mtime-cached).
// Missing/broken file = defaults, bubble works out of the box.
func LoadConfig() Config {
	cfgMu.Lock()
	defer cfgMu.Unlock()
	st, err := os.Stat(ConfigPath)
	if err != nil {
		if !cfgLoaded {
			cfgCache = DefaultConfig()
			cfgLoaded = true
		}
		return cfgCache
	}
	if cfgLoaded && st.ModTime().Equal(cfgMtime) {
		return cfgCache
	}
	data, err := os.ReadFile(ConfigPath)
	if err != nil {
		return cfgCache
	}
	cfg := DefaultConfig()
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return cfgCache
	}
	cfg.Channel = strings.TrimSpace(cfg.Channel)
	if cfg.Channel == "" {
		cfg.Channel = DefaultConfig().Channel
	}
	cfgCache, cfgMtime, cfgLoaded = cfg, st.ModTime(), true
	return cfg
}

// SaveConfig validates and atomically writes the config (0600).
func SaveConfig(cfg Config) (Config, error) {
	cfg.Channel = strings.TrimSpace(cfg.Channel)
	if cfg.Channel == "" {
		cfg.Channel = DefaultConfig().Channel
	}
	if !channelRe.MatchString(cfg.Channel) {
		return cfg, fmt.Errorf("channel: # jellel kezdődő csatorna kell")
	}
	data, err := yaml.Marshal(cfg)
	if err != nil {
		return cfg, err
	}
	dir := filepath.Dir(ConfigPath)
	tmp, err := os.CreateTemp(dir, ".web-help-*.tmp")
	if err != nil {
		return cfg, err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return cfg, err
	}
	if err := tmp.Chmod(0600); err != nil {
		tmp.Close()
		return cfg, err
	}
	if err := tmp.Close(); err != nil {
		return cfg, err
	}
	if err := os.Rename(tmpName, ConfigPath); err != nil {
		return cfg, err
	}
	cfgMu.Lock()
	cfgCache, cfgLoaded = cfg, true
	if st, err := os.Stat(ConfigPath); err == nil {
		cfgMtime = st.ModTime()
	}
	cfgMu.Unlock()
	return cfg, nil
}

// ---- Beszélgetések ----

type Message struct {
	ID   int64     `json:"id"`
	From string    `json:"from"` // visitor | owner | bot
	Text string    `json:"text"`
	Time time.Time `json:"time"`
}

// Beszélgetés állapotok: egyszerre egy aktív, többi sorban.
const (
	StateActive  = "active"
	StateWaiting = "waiting"
	StateClosed  = "closed"
	StateExpired = "expired"
)

// OwnerEmail: további kérdésekre ezt kapja a látogató.
const OwnerEmail = "markus@ynm.hu"

type Session struct {
	Code       string    `json:"code"`
	State      string    `json:"state,omitempty"`
	QueueSeq   int64     `json:"queue_seq,omitempty"`
	QueuePos   int       `json:"-"` // számított sorszám (1 = következő)
	TokenHash  string    `json:"token_hash"`
	Name       string    `json:"name"`
	Lang       string    `json:"lang"`
	Created    time.Time `json:"created"`
	LastActive time.Time `json:"last_active"`
	Messages   []Message `json:"messages"`
	// rate limit ablak (látogató üzenetek időpontjai)
	Recent []time.Time `json:"recent,omitempty"`
	Day    string      `json:"day,omitempty"`
	DayN   int         `json:"day_n,omitempty"`
}

func (s *Session) Active(now time.Time) bool {
	return now.Sub(s.LastActive) <= ActiveTTL
}

func (s *Session) timedOut(now time.Time) bool {
	return now.Sub(s.LastActive) > ActiveTTL
}

// Open: aktív vagy sorban váró (még nem lezárt/lejárt).
func (s *Session) Open() bool {
	return s.State == StateActive || s.State == StateWaiting
}

var (
	ErrRateLimit = errors.New("rate limit")
	ErrExpired   = errors.New("expired")
	ErrNotFound  = errors.New("not found")
	ErrEmpty     = errors.New("empty")
	ErrWaiting   = errors.New("waiting")
	ErrClosed    = errors.New("closed")
	ErrNoActive  = errors.New("no active")
	// ErrJustPromoted: az aktív lejárt és a következő lépett elő;
	// a most küldött válasz/lezárás nem az új aktívra vonatkozott.
	ErrJustPromoted = errors.New("just promoted")
)

type store struct {
	Sessions []*Session `json:"sessions"`
	NextID   int64      `json:"next_id"`
	NextSeq  int64      `json:"next_seq,omitempty"`
}

var (
	mu     sync.Mutex
	loaded bool
	st     store
)

func loadLocked() {
	if loaded {
		return
	}
	loaded = true
	data, err := os.ReadFile(StorePath)
	if err != nil {
		return
	}
	_ = json.Unmarshal(data, &st)
}

func saveLocked() {
	raw, err := json.Marshal(st)
	if err != nil {
		return
	}
	dir := filepath.Dir(StorePath)
	_ = os.MkdirAll(dir, 0755)
	tmp, err := os.CreateTemp(dir, ".web-help-*.tmp")
	if err != nil {
		return
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(raw); err != nil {
		tmp.Close()
		return
	}
	_ = tmp.Chmod(0600)
	if tmp.Close() != nil {
		return
	}
	_ = os.Rename(tmpName, StorePath)
}

// pruneLocked drops sessions inactive for keepTTL.
func pruneLocked(now time.Time) {
	keep := st.Sessions[:0]
	for _, s := range st.Sessions {
		if now.Sub(s.LastActive) <= keepTTL {
			keep = append(keep, s)
		}
	}
	st.Sessions = keep
}

// ---- Sor (queue): egy aktív, többi várakozó ----

func copySession(s *Session) *Session {
	if s == nil {
		return nil
	}
	cp := *s
	cp.Messages = append([]Message(nil), s.Messages...)
	cp.Recent = append([]time.Time(nil), s.Recent...)
	return &cp
}

func sortQueue(list []*Session) {
	sort.Slice(list, func(i, j int) bool {
		if list[i].QueueSeq != list[j].QueueSeq {
			return list[i].QueueSeq < list[j].QueueSeq
		}
		return list[i].Created.Before(list[j].Created)
	})
}

// openLocked: aktív + várakozók sorrendben, QueuePos kitöltve.
func openLocked() (active *Session, waiting []*Session) {
	var open []*Session
	for _, s := range st.Sessions {
		if s.Open() {
			open = append(open, s)
		}
	}
	sortQueue(open)
	for _, s := range open {
		if s.State == StateActive && active == nil {
			active = s
		} else {
			waiting = append(waiting, s)
		}
	}
	for i, s := range waiting {
		s.QueuePos = i + 1
	}
	if active != nil {
		active.QueuePos = 0
	}
	return active, waiting
}

func addBotMsgLocked(s *Session, text string, now time.Time) {
	st.NextID++
	s.Messages = append(s.Messages, Message{ID: st.NextID, From: "bot", Text: text, Time: now})
	if len(s.Messages) > 200 {
		s.Messages = s.Messages[len(s.Messages)-200:]
	}
}

// normalizeLocked: régi (állapot nélküli) beszélgetések besorolása:
// legrégebbi nyitott az aktív, többi sorban; lejárt = expired.
// advance=true esetén lejárt aktív/várakozó expired lesz és a
// sorban következő előrelép (visszatérési érték a promoted).
func normalizeLocked(now time.Time, advance bool) (promoted *Session) {
	// Sorszám pótlása létrehozási sorrendben.
	var noseq []*Session
	for _, s := range st.Sessions {
		if s.QueueSeq == 0 {
			noseq = append(noseq, s)
		}
		if s.QueueSeq > st.NextSeq {
			st.NextSeq = s.QueueSeq
		}
	}
	sort.Slice(noseq, func(i, j int) bool { return noseq[i].Created.Before(noseq[j].Created) })
	for _, s := range noseq {
		st.NextSeq++
		s.QueueSeq = st.NextSeq
	}
	legacy := false
	for _, s := range st.Sessions {
		if s.State == "" {
			legacy = true
			if s.timedOut(now) {
				s.State = StateExpired
			} else {
				s.State = StateWaiting
			}
		}
	}
	if legacy {
		// Több aktív nem lehet: csak a sor eleje marad aktív.
		active, waiting := openLocked()
		if active == nil && len(waiting) > 0 {
			waiting[0].State = StateActive
		}
	}
	if !advance {
		openLocked()
		return nil
	}
	changed := legacy
	for _, s := range st.Sessions {
		if s.Open() && s.timedOut(now) {
			s.State = StateExpired
			changed = true
		}
	}
	active, waiting := openLocked()
	if active == nil && len(waiting) > 0 {
		next := waiting[0]
		next.State = StateActive
		next.LastActive = now // türelmi idő az új aktívnak
		addBotMsgLocked(next, PromotedText(next.Lang), now)
		promoted = copySession(next)
		changed = true
		openLocked()
	}
	if changed {
		saveLocked()
	}
	return promoted
}

// Sweep: lejárat ellenőrzése (percenkénti ticker hívja). Ha az
// aktív lejárt és következő lépett elő, azt adja vissza
// értesítésre, a még várakozók számával.
func Sweep(now time.Time) (promoted *Session, waitingCount int) {
	mu.Lock()
	defer mu.Unlock()
	loadLocked()
	pruneLocked(now)
	promoted = normalizeLocked(now, true)
	_, waiting := openLocked()
	return promoted, len(waiting)
}

// QueueSnapshot: aktív + várakozók (másolatok), promoted értesítésre.
func QueueSnapshot(now time.Time) (active *Session, waiting []*Session, promoted *Session) {
	mu.Lock()
	defer mu.Unlock()
	loadLocked()
	pruneLocked(now)
	promoted = normalizeLocked(now, true)
	a, w := openLocked()
	active = copySession(a)
	for _, s := range w {
		cp := copySession(s)
		cp.Messages = nil
		waiting = append(waiting, cp)
	}
	return active, waiting, promoted
}

// HasActive: van-e aktív beszélgetés (IRC sima válasz kapujához).
func HasActive(now time.Time) bool {
	mu.Lock()
	defer mu.Unlock()
	loadLocked()
	normalizeLocked(now, false)
	active, _ := openLocked()
	return active != nil && !active.timedOut(now)
}

func tokenHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func newToken() string {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b)
}

// newCodeLocked: rövid kód #A1 formában (betű+szám), egyedi az
// aktív és még megőrzött beszélgetések között.
func newCodeLocked() string {
	used := map[string]bool{}
	for _, s := range st.Sessions {
		used[s.Code] = true
	}
	b := make([]byte, 2)
	for i := 0; i < 500; i++ {
		if _, err := rand.Read(b); err != nil {
			break
		}
		code := string(rune('A'+int(b[0])%26)) + string(rune('1'+int(b[1])%9))
		if !used[code] {
			return code
		}
	}
	// Tartalék: sorban az első szabad.
	for l := 'A'; l <= 'Z'; l++ {
		for d := '1'; d <= '9'; d++ {
			code := string(l) + string(d)
			if !used[code] {
				return code
			}
		}
	}
	return "Z9"
}

// SanitizeName: látogató neve egy sorban, max 40 karakter.
func SanitizeName(name string) string {
	name = sanitizeLine(name, 40)
	name = strings.Trim(name, "#: ")
	if name == "" {
		return "Vendég"
	}
	return name
}

// SanitizeText: üzenet egy sorban (IRC/WhatsApp forma), max 500.
func SanitizeText(text string) string {
	return sanitizeLine(text, 500)
}

func sanitizeLine(s string, maxRunes int) string {
	var b strings.Builder
	lastSpace := true
	for _, r := range s {
		if r == '\n' || r == '\r' || r == '\t' {
			r = ' '
		}
		if unicode.IsControl(r) {
			continue
		}
		if r == ' ' && lastSpace {
			continue
		}
		b.WriteRune(r)
		lastSpace = r == ' '
	}
	out := strings.TrimSpace(b.String())
	runes := []rune(out)
	if len(runes) > maxRunes {
		out = strings.TrimSpace(string(runes[:maxRunes]))
	}
	return out
}

func validLang(lang string) string {
	switch strings.ToLower(strings.TrimSpace(lang)) {
	case "hu", "ro", "en", "ru", "de":
		return strings.ToLower(strings.TrimSpace(lang))
	}
	return "en"
}

// AutoReplyText: support szöveg a látogatónak (17-22 owner elérhető).
func AutoReplyText(lang string, now time.Time) string {
	loc, err := time.LoadLocation("Europe/Bucharest")
	if err != nil {
		loc = time.UTC
	}
	hour := now.In(loc).Hour()
	available := hour >= 17 && hour < 22
	texts := map[string][2]string{
		"hu": {
			"Üzeneted megérkezett, az owner értesítve lett. Kérlek várj 1–5 percet, jön és próbál segíteni. Itt tudsz tovább írni.",
			"Üzeneted megérkezett. Az owner most pihen (elérhető 17:00–22:00). Hagyj itt üzenetet vagy e-mail címet, és válaszol, amint tud.",
		},
		"ro": {
			"Mesajul tău a ajuns, proprietarul a fost anunțat. Te rugăm să aștepți 1–5 minute, vine și încearcă să ajute. Poți continua să scrii aici.",
			"Mesajul tău a ajuns. Proprietarul se odihnește acum (disponibil 17:00–22:00). Lasă aici un mesaj sau o adresă de e-mail și va răspunde cât poate de curând.",
		},
		"en": {
			"Your message arrived and the owner was called. Please wait 1–5 minutes, he will come and try to help. You can keep writing here.",
			"Your message arrived. The owner is resting now (available 17:00–22:00). Leave a message or your e-mail here and he will reply as soon as he can.",
		},
		"ru": {
			"Ваше сообщение получено, владелец вызван. Подождите 1–5 минут, он придёт и постарается помочь. Можете продолжать писать здесь.",
			"Ваше сообщение получено. Владелец сейчас отдыхает (доступен 17:00–22:00). Оставьте здесь сообщение или e-mail, и он ответит, как только сможет.",
		},
		"de": {
			"Deine Nachricht ist angekommen, der Owner wurde gerufen. Bitte warte 1–5 Minuten, er kommt und versucht zu helfen. Du kannst hier weiter schreiben.",
			"Deine Nachricht ist angekommen. Der Owner ruht sich gerade aus (erreichbar 17:00–22:00). Hinterlasse hier eine Nachricht oder deine E-Mail, er antwortet so bald wie möglich.",
		},
	}
	t := texts[validLang(lang)]
	if available {
		return t[0]
	}
	return t[1]
}

// QueueText: várakozó látogató automatikus üzenete sorszámmal.
func QueueText(lang string, pos int) string {
	texts := map[string]string{
		"hu": fmt.Sprintf("Az owner éppen mással beszél, sorban vagy: %d. vagy. Kérlek várj, itt tudsz tovább írni, üzeneteid megmaradnak. További kérdésekért írj e-mailt: %s", pos, OwnerEmail),
		"ro": fmt.Sprintf("Proprietarul vorbește acum cu altcineva, ești în coadă: locul %d. Te rugăm să aștepți, poți continua să scrii aici, mesajele tale se păstrează. Pentru alte întrebări scrie e-mail: %s", pos, OwnerEmail),
		"en": fmt.Sprintf("The owner is talking with someone else right now, you are in the queue: position %d. Please wait, you can keep writing here, your messages are kept. For further questions e-mail: %s", pos, OwnerEmail),
		"ru": fmt.Sprintf("Владелец сейчас разговаривает с другим человеком, вы в очереди: %d. Подождите, можете продолжать писать здесь, ваши сообщения сохранятся. По другим вопросам пишите e-mail: %s", pos, OwnerEmail),
		"de": fmt.Sprintf("Der Owner spricht gerade mit jemand anderem, du bist in der Warteschlange: Position %d. Bitte warte, du kannst hier weiter schreiben, deine Nachrichten bleiben erhalten. Für weitere Fragen E-Mail: %s", pos, OwnerEmail),
	}
	return texts[validLang(lang)]
}

// ClosedText: lezárt látogató üzenete e-mail címmel.
func ClosedText(lang string) string {
	texts := map[string]string{
		"hu": "A beszélgetést az owner lezárta. Köszönjük! További kérdésekért írj e-mailt: " + OwnerEmail,
		"ro": "Proprietarul a închis conversația. Mulțumim! Pentru alte întrebări scrie e-mail: " + OwnerEmail,
		"en": "The owner closed this conversation. Thank you! For further questions e-mail: " + OwnerEmail,
		"ru": "Владелец завершил разговор. Спасибо! По другим вопросам пишите e-mail: " + OwnerEmail,
		"de": "Der Owner hat das Gespräch geschlossen. Danke! Für weitere Fragen E-Mail: " + OwnerEmail,
	}
	return texts[validLang(lang)]
}

// PromotedText: sorban következő most aktív lett.
func PromotedText(lang string) string {
	texts := map[string]string{
		"hu": "Most te következel, az owner elérhető. Írj nyugodtan itt.",
		"ro": "Acum e rândul tău, proprietarul este disponibil. Scrie aici liniștit.",
		"en": "You are next now, the owner is available. Feel free to write here.",
		"ru": "Теперь ваша очередь, владелец доступен. Пишите здесь спокойно.",
		"de": "Du bist jetzt dran, der Owner ist erreichbar. Schreib ruhig hier.",
	}
	return texts[validLang(lang)]
}

// AddVisitorMessage creates or resumes a session and appends the
// visitor message. New session: active when nobody is active,
// otherwise waiting in queue. Returns session copy (State +
// QueuePos), plain token (only for new session), first-message
// flag, a just-promoted session (expiry, for owner notification)
// and the currently active session copy. Rate limit 5/perc,
// 100/nap sessionönként. Closed/expired token = new session.
func AddVisitorMessage(token, name, lang, text string, now time.Time) (sess *Session, plainToken string, first bool, promoted, active *Session, err error) {
	text = SanitizeText(text)
	if text == "" {
		return nil, "", false, nil, nil, ErrEmpty
	}
	mu.Lock()
	defer mu.Unlock()
	loadLocked()
	pruneLocked(now)
	promoted = normalizeLocked(now, true)
	var cur *Session
	if strings.TrimSpace(token) != "" {
		h := tokenHash(strings.TrimSpace(token))
		for _, x := range st.Sessions {
			if x.TokenHash == h && x.Open() && !x.timedOut(now) {
				cur = x
				break
			}
		}
	}
	if cur == nil {
		plainToken = newToken()
		st.NextSeq++
		cur = &Session{
			Code:       newCodeLocked(),
			TokenHash:  tokenHash(plainToken),
			Name:       SanitizeName(name),
			Lang:       validLang(lang),
			Created:    now,
			LastActive: now,
			State:      StateWaiting,
			QueueSeq:   st.NextSeq,
		}
		st.Sessions = append(st.Sessions, cur)
		first = true
		// Senki nem aktív -> ő lesz az aktív, különben sorban vár.
		if a, _ := openLocked(); a == nil {
			cur.State = StateActive
		}
	} else {
		if strings.TrimSpace(name) != "" {
			cur.Name = SanitizeName(name)
		}
		cur.Lang = validLang(lang)
	}
	// Rate limit.
	cutoff := now.Add(-time.Minute)
	recent := cur.Recent[:0]
	for _, t := range cur.Recent {
		if t.After(cutoff) {
			recent = append(recent, t)
		}
	}
	cur.Recent = recent
	day := now.Format("2006-01-02")
	if cur.Day != day {
		cur.Day, cur.DayN = day, 0
	}
	if len(cur.Recent) >= 5 || cur.DayN >= 100 {
		saveLocked()
		return nil, "", false, promoted, nil, ErrRateLimit
	}
	cur.Recent = append(cur.Recent, now)
	cur.DayN++
	st.NextID++
	cur.Messages = append(cur.Messages, Message{ID: st.NextID, From: "visitor", Text: text, Time: now})
	cur.LastActive = now
	a, _ := openLocked() // QueuePos frissítése
	if first {
		if cur.State == StateWaiting {
			addBotMsgLocked(cur, QueueText(cur.Lang, cur.QueuePos), now)
		} else {
			addBotMsgLocked(cur, AutoReplyText(cur.Lang, now), now)
		}
	}
	if len(cur.Messages) > 200 {
		cur.Messages = cur.Messages[len(cur.Messages)-200:]
	}
	saveLocked()
	return copySession(cur), plainToken, first, promoted, copySession(a), nil
}

// MessagesAfter returns session messages with ID > after for the
// visitor token, plus state/queue position. closed=true after
// owner !close, expired=true on timeout. Expiry promotion is
// left to the ticker/owner actions (max ~1 perc), so the owner
// notification is not lost here.
func MessagesAfter(token string, after int64, now time.Time) (code, state string, queuePos int, msgs []Message, expired, closed, found bool) {
	if strings.TrimSpace(token) == "" {
		return "", "", 0, nil, false, false, false
	}
	mu.Lock()
	defer mu.Unlock()
	loadLocked()
	pruneLocked(now)
	normalizeLocked(now, false)
	openLocked()
	h := tokenHash(strings.TrimSpace(token))
	for _, s := range st.Sessions {
		if s.TokenHash != h {
			continue
		}
		for _, m := range s.Messages {
			if m.ID > after {
				msgs = append(msgs, m)
			}
		}
		state = s.State
		expired = s.State == StateExpired || (s.Open() && s.timedOut(now))
		if expired && s.Open() {
			state = StateExpired
		}
		return s.Code, state, s.QueuePos, msgs, expired, s.State == StateClosed, true
	}
	return "", "", 0, nil, false, false, false
}

// ActiveSessions lists open conversations (active first, then
// queue order), without messages.
func ActiveSessions(now time.Time) []*Session {
	active, waiting, _ := QueueSnapshot(now)
	var out []*Session
	if active != nil {
		active.Messages = nil
		out = append(out, active)
	}
	return append(out, waiting...)
}

// AddOwnerReply appends Márkus's reply to the session with code,
// only when that session is the active one. Waiting code =
// ErrWaiting (session copy returned with QueuePos), closed =
// ErrClosed, timed out = ErrExpired, unknown = ErrNotFound.
// promoted is set when expiry just promoted the next visitor.
func AddOwnerReply(code, text string, now time.Time) (sess, promoted *Session, err error) {
	code = strings.ToUpper(strings.Trim(strings.TrimSpace(code), "#"))
	text = SanitizeText(text)
	if text == "" {
		return nil, nil, ErrEmpty
	}
	mu.Lock()
	defer mu.Unlock()
	loadLocked()
	pruneLocked(now)
	promoted = normalizeLocked(now, true)
	openLocked()
	for _, s := range st.Sessions {
		if s.Code != code {
			continue
		}
		switch s.State {
		case StateWaiting:
			return copySession(s), promoted, ErrWaiting
		case StateClosed:
			return copySession(s), promoted, ErrClosed
		case StateExpired:
			return copySession(s), promoted, ErrExpired
		}
		st.NextID++
		s.Messages = append(s.Messages, Message{ID: st.NextID, From: "owner", Text: text, Time: now})
		s.LastActive = now
		saveLocked()
		cp := copySession(s)
		cp.Messages = nil
		return cp, promoted, nil
	}
	return nil, promoted, ErrNotFound
}

// ReplyToActive appends Márkus's plain reply to the active
// conversation (no code needed). ErrNoActive when nobody is
// active; ErrJustPromoted when the previous active just expired
// and the next stepped up (reply NOT delivered, repeat it).
func ReplyToActive(text string, now time.Time) (sess, promoted *Session, err error) {
	text = SanitizeText(text)
	if text == "" {
		return nil, nil, ErrEmpty
	}
	mu.Lock()
	defer mu.Unlock()
	loadLocked()
	pruneLocked(now)
	promoted = normalizeLocked(now, true)
	if promoted != nil {
		return nil, promoted, ErrJustPromoted
	}
	active, _ := openLocked()
	if active == nil {
		return nil, nil, ErrNoActive
	}
	st.NextID++
	active.Messages = append(active.Messages, Message{ID: st.NextID, From: "owner", Text: text, Time: now})
	active.LastActive = now
	saveLocked()
	cp := copySession(active)
	cp.Messages = nil
	return cp, nil, nil
}

// CloseActive closes the active conversation (!close): closed
// visitor gets the e-mail text, next in queue becomes active
// (promoted, with its queued visitor messages for notification).
// ErrNoActive when nobody is active; ErrJustPromoted when expiry
// just promoted the next one (nothing was closed).
func CloseActive(now time.Time) (closed, promoted *Session, waitingCount int, err error) {
	mu.Lock()
	defer mu.Unlock()
	loadLocked()
	pruneLocked(now)
	if p := normalizeLocked(now, true); p != nil {
		_, waiting := openLocked()
		return nil, p, len(waiting), ErrJustPromoted
	}
	active, _ := openLocked()
	if active == nil {
		return nil, nil, 0, ErrNoActive
	}
	active.State = StateClosed
	active.LastActive = now
	addBotMsgLocked(active, ClosedText(active.Lang), now)
	closed = copySession(active)
	closed.Messages = nil
	// Következő a sorból automatikusan aktív lesz.
	_, waiting := openLocked()
	if len(waiting) > 0 {
		next := waiting[0]
		next.State = StateActive
		next.LastActive = now
		addBotMsgLocked(next, PromotedText(next.Lang), now)
		promoted = copySession(next)
	}
	_, waiting = openLocked()
	saveLocked()
	return closed, promoted, len(waiting), nil
}

var (
	// "#A1 szöveg" / "#a1: szöveg"
	codeReplyRe = regexp.MustCompile(`(?i)^#([A-Z][1-9])\b[:\s]*(.*)$`)
	// "!web A1 szöveg" / "!web #A1 szöveg" (prefix ! . - is lehet)
	webCmdRe = regexp.MustCompile(`(?i)^[!.\-]?web\s+#?([A-Z][1-9])\b[:\s]*(.*)$`)
	// Kód keresése idézett Web Help üzenetben.
	quotedCodeRe = regexp.MustCompile(`(?i)Web Help\s+#([A-Z][1-9])\b`)
)

// ParseOwnerReply extracts code+body from an owner reply text.
// Forms: "#A1 szöveg", "!web A1 szöveg". When quotedText is a Web
// Help notification, its code is used and the whole text is body.
// hasCode=false means plain text without any code.
func ParseOwnerReply(text, quotedText string) (code, body string, hasCode bool) {
	text = strings.TrimSpace(text)
	if m := webCmdRe.FindStringSubmatch(text); m != nil {
		return strings.ToUpper(m[1]), strings.TrimSpace(m[2]), true
	}
	if m := codeReplyRe.FindStringSubmatch(text); m != nil {
		return strings.ToUpper(m[1]), strings.TrimSpace(m[2]), true
	}
	if quotedText != "" {
		if m := quotedCodeRe.FindStringSubmatch(quotedText); m != nil {
			return strings.ToUpper(m[1]), text, true
		}
	}
	return "", text, false
}

// IsWebCommand reports "!web ..." form (IRC/WhatsApp group use).
func IsWebCommand(text string) bool {
	fields := strings.Fields(strings.TrimSpace(text))
	if len(fields) == 0 {
		return false
	}
	first := strings.ToLower(fields[0])
	first = strings.TrimPrefix(first, "!")
	first = strings.TrimPrefix(first, ".")
	first = strings.TrimPrefix(first, "-")
	return first == "web"
}

// NotifyText: aktív látogató üzenete Márkusnak. Kódot nem kell
// írnia: sima válasz az aktívnak megy, lezárás !close.
func NotifyText(sess *Session, text string) string {
	return "🆘 Web Help #" + sess.Code + " " + sess.Name + ": " + text +
		"\nVálaszolj simán, lezárás: !close"
}

// QueueNotifyText: egyszeri értesítés sorba kerüléskor.
func QueueNotifyText(sess, active *Session) string {
	out := fmt.Sprintf("🆘 Web Help sorban #%s %s (%d. a sorban)", sess.Code, sess.Name, sess.QueuePos)
	if active != nil {
		out += "\nAktív: #" + active.Code + " " + active.Name + " — válaszolj simán, lezárás: !close"
	}
	return out
}

// PromotedNotifyText: sorban következő aktív lett, üzeneteivel.
func PromotedNotifyText(sess *Session, waitingCount int) string {
	var msgs []string
	for _, m := range sess.Messages {
		if m.From == "visitor" {
			msgs = append(msgs, m.Text)
		}
	}
	out := "🆘 Web Help #" + sess.Code + " " + sess.Name + ": " + strings.Join(msgs, " | ") +
		"\nVálaszolj simán, lezárás: !close"
	if waitingCount > 0 {
		out += fmt.Sprintf("\nMég %d vár a sorban.", waitingCount)
	}
	return out
}

// QueueListText: aktív + sor lista (!queue / !web list).
func QueueListText(active *Session, waiting []*Session) string {
	if active == nil && len(waiting) == 0 {
		return "Nincs aktív Web Help beszélgetés, és senki nem vár a sorban."
	}
	var lines []string
	if active != nil {
		lines = append(lines, "Aktív: #"+active.Code+" "+active.Name)
	}
	for _, s := range waiting {
		lines = append(lines, fmt.Sprintf("Sorban %d.: #%s %s", s.QueuePos, s.Code, s.Name))
	}
	return "🆘 Web Help sor:\n" + strings.Join(lines, "\n") +
		"\nVálaszolj simán az aktívnak, lezárás: !close"
}

// ActiveListText: kompatibilitás, a sor listáját adja.
func ActiveListText(now time.Time) string {
	active, waiting, _ := QueueSnapshot(now)
	return QueueListText(active, waiting)
}

func commandName(text string) string {
	fields := strings.Fields(strings.TrimSpace(text))
	if len(fields) == 0 {
		return ""
	}
	first := strings.ToLower(fields[0])
	first = strings.TrimPrefix(first, "!")
	first = strings.TrimPrefix(first, ".")
	first = strings.TrimPrefix(first, "-")
	return first
}

// IsCloseCommand: "!close" (prefix ! . - is lehet).
func IsCloseCommand(text string) bool { return commandName(text) == "close" }

// IsQueueCommand: "!queue" vagy "!web list".
func IsQueueCommand(text string) bool {
	if commandName(text) == "queue" {
		return true
	}
	fields := strings.Fields(strings.TrimSpace(text))
	return len(fields) >= 2 && commandName(text) == "web" &&
		strings.EqualFold(fields[1], "list")
}

// HandleOwnerText: Márkus válasza/parancsa egységesen WhatsApp
// privátból és IRC-ről. Sima szöveg = válasz az aktívnak (kód
// nem kell), "!close" = lezárás + következő előrelép, "!queue" /
// "!web list" = sor lista. "#A1 szöveg" / "!web A1 szöveg" /
// idézett üzenet rejtett lehetőség, csak aktívra. Visszaadja a
// Márkusnak szóló választ és egy esetleges értesítést
// (előrelépett látogató), amit a hívó küld IRC cél szobába +
// WhatsApp privátba. handled=false: nem Web Help üzenet.
func HandleOwnerText(text, quoted string, now time.Time) (reply, notify string, handled bool) {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return "", "", false
	}
	if IsCloseCommand(trimmed) {
		closed, promoted, waiting, err := CloseActive(now)
		switch {
		case err == nil:
			reply = "✅ Web Help #" + closed.Code + " (" + closed.Name + ") lezárva."
			if promoted != nil {
				notify = PromotedNotifyText(promoted, waiting)
				reply += " Következő: #" + promoted.Code + " " + promoted.Name + "."
				if waiting > 0 {
					reply += fmt.Sprintf(" Még %d vár a sorban.", waiting)
				}
			} else {
				reply += " Nincs több várakozó."
			}
		case errors.Is(err, ErrJustPromoted):
			notify = PromotedNotifyText(promoted, waiting)
			reply = "⏰ Az előző beszélgetés lejárt, következő aktív: #" + promoted.Code + " " + promoted.Name + ". Lezáráshoz újra: !close"
		case errors.Is(err, ErrNoActive):
			reply = "Nincs aktív Web Help beszélgetés, nincs mit lezárni."
		default:
			reply = "❌ Web Help lezárás hiba."
		}
		return reply, notify, true
	}
	if IsQueueCommand(trimmed) {
		active, waiting, promoted := QueueSnapshot(now)
		if promoted != nil {
			notify = PromotedNotifyText(promoted, len(waiting))
		}
		return QueueListText(active, waiting), notify, true
	}
	code, body, hasCode := ParseOwnerReply(trimmed, quoted)
	if hasCode {
		if body == "" {
			return "Válaszolj simán, kód nélkül — az aktívnak megy. Lezárás: !close", "", true
		}
		sess, promoted, err := AddOwnerReply(code, body, now)
		if promoted != nil {
			_, waiting, _ := QueueSnapshot(now)
			notify = PromotedNotifyText(promoted, len(waiting))
		}
		switch {
		case err == nil:
			reply = "✅ Web Help #" + sess.Code + " (" + sess.Name + ") válasz elküldve."
		case errors.Is(err, ErrWaiting):
			reply = fmt.Sprintf("⏳ #%s (%s) még sorban van (%d.), előbb !close kell az aktívval. Sima válaszod az aktívnak megy.", sess.Code, sess.Name, sess.QueuePos)
		case errors.Is(err, ErrClosed):
			reply = "🔒 Web Help #" + code + " már le van zárva, a válasz nem ment ki."
		case errors.Is(err, ErrExpired):
			reply = "⏰ Web Help #" + code + " beszélgetés lejárt (2 óra inaktivitás), a válasz nem ment ki."
		case errors.Is(err, ErrNotFound):
			reply = "❓ Web Help #" + code + " nincs ilyen beszélgetés. Válaszolj simán az aktívnak, lezárás: !close"
		default:
			reply = "❌ Web Help válasz hiba."
		}
		return reply, notify, true
	}
	if IsWebCommand(trimmed) {
		active, waiting, promoted := QueueSnapshot(now)
		if promoted != nil {
			notify = PromotedNotifyText(promoted, len(waiting))
		}
		return "Válaszolj simán, kód nélkül — az aktívnak megy. Lezárás: !close\n" +
			QueueListText(active, waiting), notify, true
	}
	// Sima szöveg: válasz az aktívnak, ha van.
	sess, promoted, err := ReplyToActive(trimmed, now)
	switch {
	case err == nil:
		return "✅ Web Help #" + sess.Code + " (" + sess.Name + ") válasz elküldve.", "", true
	case errors.Is(err, ErrJustPromoted):
		_, waiting, _ := QueueSnapshot(now)
		return "⏰ Az előző beszélgetés lejárt, következő aktív: #" + promoted.Code + " " + promoted.Name +
			". Üzeneted nem ment ki, írd újra simán.", PromotedNotifyText(promoted, len(waiting)), true
	case errors.Is(err, ErrNoActive):
		return "", "", false
	default:
		return "❌ Web Help válasz hiba.", "", true
	}
}
