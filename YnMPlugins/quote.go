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
	_ "embed"
	"fmt"
	"log"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"git.ynm.hu/markus/YnM-Go/YnMIrC"
)

//go:embed quotes_hu.txt
var embeddedQuotes string

// DailyQuoteTarget egy slave bot csatornája, ahova a napi idézet megy.
// A fő bot saját csatornái a QuotePlugin configból jönnek; a slave
// célpontokat a BotManager adja a slaves.yaml daily_quote_channels
// beállítása alapján (pl. undernet bot -> #pestiek).
type DailyQuoteTarget = YnMIrC.DailyQuoteTarget

// SlaveQuoteSender a BotManager felülete a napi idézet slave-ekre
// küldéséhez. A slave a saját hálózatán írja ki az üzenetet.
type SlaveQuoteSender interface {
	DailyQuoteTargets() []DailyQuoteTarget
	SendSlaveChannel(botName, channel, text string) bool
}

// QuotePlugin - napi idézet helyi gyűjteményből (régi API-s változat
// helyett). 500 egyedi magyar Muse & YnM tanács beágyazva
// (quotes_hu.txt), naponta egyszer, alapból reggel 07:30-kor
// (Europe/Bucharest) kiküldve a beállított csatornákra.
// A kiválasztás dátum alapján determinisztikus: 500 napos ciklusban
// minden idézet pontosan egyszer jön, ismétlés nélkül, restart után is
// ugyanaz a napi idézet. A !quote / !idezet parancs a mai idézetet adja.
type QuotePlugin struct {
	bot      *YnMIrC.Client
	quotes   []string
	channels []string
	loc      *time.Location
	hour     int
	minute   int

	mu          sync.Mutex
	slaveSender SlaveQuoteSender
	lastSent    string // "2026-12-29" formátum, memóriában
	stateFile   string // data/quote_last.txt, restart utáni duplikáció ellen
	nowFunc     func() time.Time
}

// QuoteConfig a plugin beállításai (YnMConfig/ynm.yaml -> QuotePlugin).
type QuoteConfig struct {
	Channels   []string
	PostTime   string // "07:30"
	Timezone   string // "Europe/Bucharest"
	QuotesFile string // opcionális külső idézetfájl; üres = beágyazott 500
	StateFile  string // opcionális; alap: data/quote_last.txt
}

func parseQuotes(raw string) []string {
	var out []string
	seen := map[string]bool{}
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key := strings.ToLower(line)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, line)
	}
	return out
}

// NewQuotePlugin létrehozza a plugint a config alapján.
func NewQuotePlugin(bot *YnMIrC.Client, cfg QuoteConfig) (*QuotePlugin, error) {
	locName := strings.TrimSpace(cfg.Timezone)
	if locName == "" {
		locName = "Europe/Bucharest"
	}
	loc, err := time.LoadLocation(locName)
	if err != nil {
		return nil, fmt.Errorf("QuotePlugin: érvénytelen időzóna (%s): %v", locName, err)
	}
	postTime := strings.TrimSpace(cfg.PostTime)
	if postTime == "" {
		postTime = "07:30"
	}
	t, err := time.ParseInLocation("15:04", postTime, loc)
	if err != nil {
		return nil, fmt.Errorf("QuotePlugin: érvénytelen idő formátum (%s): %v", postTime, err)
	}

	raw := embeddedQuotes
	if strings.TrimSpace(cfg.QuotesFile) != "" {
		data, err := os.ReadFile(cfg.QuotesFile)
		if err != nil {
			return nil, fmt.Errorf("QuotePlugin: idézetfájl nem olvasható (%s): %v", cfg.QuotesFile, err)
		}
		raw = string(data)
	}
	quotes := parseQuotes(raw)
	if len(quotes) == 0 {
		return nil, fmt.Errorf("QuotePlugin: nincs idézet a gyűjteményben")
	}

	stateFile := strings.TrimSpace(cfg.StateFile)
	if stateFile == "" {
		stateFile = filepath.Join("data", "quote_last.txt")
	}

	q := &QuotePlugin{
		bot:       bot,
		quotes:    quotes,
		channels:  cfg.Channels,
		loc:       loc,
		hour:      t.Hour(),
		minute:    t.Minute(),
		stateFile: stateFile,
		nowFunc:   time.Now,
	}
	if data, err := os.ReadFile(stateFile); err == nil {
		q.lastSent = strings.TrimSpace(string(data))
	}
	log.Printf("📜 Quote plugin: %d idézet, küldés %02d:%02d (%s), csatornák: %s",
		len(quotes), q.hour, q.minute, locName, strings.Join(cfg.Channels, ", "))
	return q, nil
}

func (q *QuotePlugin) Name() string { return "QuotePlugin" }

// SetSlaveSender beköti a BotManagert, hogy a napi idézet a slave
// botok beállított csatornáira is kimenjen (slaves.yaml:
// daily_quote_channels). BotManager nélkül csak a fő bot csatornái mennek.
func (q *QuotePlugin) SetSlaveSender(s SlaveQuoteSender) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.slaveSender = s
}

// quoteIndexForDate determinisztikus index: a napok számából ciklus +
// cikluson belüli permutáció. Egy cikluson (len(quotes) nap) belül
// minden idézet pontosan egyszer szerepel.
func (q *QuotePlugin) quoteIndexForDate(date time.Time) int {
	n := len(q.quotes)
	d := date.In(q.loc)
	day := time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, time.UTC)
	epoch := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	days := int(day.Sub(epoch).Hours() / 24)
	pos := days % n
	if pos < 0 {
		pos += n
	}
	// Fix permutáció: bármely 500 egymást követő napban minden idézet
	// pontosan egyszer jön, ciklushatáron sem ismétlődik.
	perm := rand.New(rand.NewSource(20261228)).Perm(n)
	return perm[pos]
}

// QuoteForDate a megadott nap idézete formázott üzenetként.
func (q *QuotePlugin) QuoteForDate(date time.Time) string {
	text := q.quotes[q.quoteIndexForDate(date)]
	return fmt.Sprintf("📜 Napi idézet: „%s” — Muse & YnM 🤖", text)
}

// TodayQuote a mai idézet (a plugin időzónája szerint).
func (q *QuotePlugin) TodayQuote() string {
	return q.QuoteForDate(q.nowFunc())
}

// HandleMessage - a !quote (illetve !idezet/!idézet) parancs a mai
// idézetet adja vissza, ugyanazt, ami reggel kiment a csatornára.
func (q *QuotePlugin) HandleMessage(msg YnMIrC.Message) string {
	cmd := strings.TrimSpace(strings.ToLower(msg.Text))
	if cmd != "!quote" && cmd != "!idezet" && cmd != "!idézet" {
		return ""
	}
	return q.TodayQuote()
}

// dueNow igaz, ha most kell kiküldeni: a beállított időponttól számított
// 2 órás ablakban (így a 07:30-kor éppen újrainduló bot 07:31-kor még
// kiküldi, de este már nem pótolja), és ma még nem ment ki.
func (q *QuotePlugin) dueNow(now time.Time) bool {
	local := now.In(q.loc)
	todayKey := local.Format("2006-01-02")
	if q.lastSent == todayKey {
		return false
	}
	start := time.Date(local.Year(), local.Month(), local.Day(), q.hour, q.minute, 0, 0, q.loc)
	return !local.Before(start) && local.Before(start.Add(2*time.Hour))
}

func (q *QuotePlugin) markSent(todayKey string) {
	q.lastSent = todayKey
	if err := os.MkdirAll(filepath.Dir(q.stateFile), 0o755); err != nil {
		log.Printf("⚠️ Quote plugin: state mappa hiba: %v", err)
		return
	}
	if err := os.WriteFile(q.stateFile, []byte(todayKey+"\n"), 0o644); err != nil {
		log.Printf("⚠️ Quote plugin: state fájl írási hiba: %v", err)
	}
}

// OnTick - percenként hívja a bot. Esedékességkor a fő bot csatornáira
// üzenetet ad vissza, a slave célpontokra pedig a BotManageren
// keresztül küldi ki ugyanazt a napi idézetet.
func (q *QuotePlugin) OnTick() []YnMIrC.Message {
	q.mu.Lock()
	defer q.mu.Unlock()

	now := q.nowFunc()
	if !q.dueNow(now) {
		return nil
	}
	text := q.QuoteForDate(now)
	todayKey := now.In(q.loc).Format("2006-01-02")

	var messages []YnMIrC.Message
	for _, channel := range q.channels {
		channel = strings.TrimSpace(channel)
		if channel == "" {
			continue
		}
		messages = append(messages, YnMIrC.Message{Channel: channel, Text: text})
	}
	if q.slaveSender != nil {
		for _, target := range q.slaveSender.DailyQuoteTargets() {
			if q.slaveSender.SendSlaveChannel(target.BotName, target.Channel, text) {
				log.Printf("📜 Napi idézet elküldve slave botnak: %s -> %s", target.BotName, target.Channel)
			} else {
				log.Printf("⚠️ Napi idézet nem ment ki slave botnak (offline?): %s -> %s", target.BotName, target.Channel)
			}
		}
	}
	q.markSent(todayKey)
	log.Printf("📜 Napi idézet kiküldve (%s): %s", todayKey, text)
	return messages
}
