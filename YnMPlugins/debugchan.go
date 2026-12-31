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
	"log"
	"regexp"
	"strings"
	"sync"
	"time"

	"git.ynm.hu/markus/YnM-Go/YnMIrC"
)

// DebugChanPlugin: a bot debug/hiba jellegű naplósorait (log csomag)
// továbbítja egy IRC csatornára (alapból #ynm-debug), ha az
// enable_debug config kapcsoló be van kapcsolva.
//
// Flood védelem:
//   - csak hiba/figyelmeztetés/debug jellegű sorok mennek ki,
//   - percenként legfeljebb 10 sor, a többi összevonva jelződik,
//   - ugyanaz a sor 5 percen belül csak egyszer megy ki, utána
//     darabszámmal összevonva.
type DebugChanPlugin struct {
	bot     *YnMIrC.Client
	channel string

	mu        sync.Mutex
	window    time.Time
	sentInWin int
	dropped   int
	seen      map[string]*debugSeen
	joined    bool
	helloSent bool
}

type debugSeen struct {
	first    time.Time
	last     time.Time
	lastSent time.Time
	count    int
	pending  int
	line     string
}

func NewDebugChanPlugin(bot *YnMIrC.Client, channel string) *DebugChanPlugin {
	if channel == "" {
		channel = "#ynm-debug"
	}
	return &DebugChanPlugin{
		bot:     bot,
		channel: channel,
		seen:    make(map[string]*debugSeen),
	}
}

func (p *DebugChanPlugin) Name() string { return "DebugChan" }

func (p *DebugChanPlugin) HandleMessage(msg YnMIrC.Message) string { return "" }

func (p *DebugChanPlugin) OnTick() []YnMIrC.Message { return nil }

func (p *DebugChanPlugin) Start() {
	log.Printf("[DebugChan] Debug csatorna plugin indul: %s", p.channel)
	go p.joinLoop()
	go p.forwardLoop()
	go p.flushLoop()
}

// joinLoop: csatlakozik a debug csatornához, és újracsatlakozás után is visszamegy.
func (p *DebugChanPlugin) joinLoop() {
	for {
		if p.bot.IsConnected() {
			joined := false
			for ch := range p.bot.GetJoinedChannels() {
				if strings.EqualFold(ch, p.channel) {
					joined = true
					break
				}
			}
			p.mu.Lock()
			p.joined = joined
			hello := joined && !p.helloSent
			if hello {
				p.helloSent = true
			}
			p.mu.Unlock()
			if !joined {
				log.Printf("[DebugChan] Csatlakozás a debug csatornához: %s", p.channel)
				p.bot.Join(p.channel)
			} else if hello {
				log.Printf("[DebugChan] Debug csatorna aktív: %s", p.channel)
			}
		}
		time.Sleep(30 * time.Second)
	}
}

var debugMarkers = []string{
	"error", "hiba", "❌", "⚠️", "warn", "debug", "panic",
	"failed", "sikertelen", "nem lehet", "unable", "refused",
	"denied", "⛔", "🚨", "timeout", "401", "403", "404", "500",
}

func isDebugLine(line string) bool {
	lower := strings.ToLower(line)
	// Saját és ismert zajos sorok kihagyása
	if strings.Contains(lower, "[debugchan]") || strings.Contains(lower, "debug csatorna") {
		return false
	}
	// Debug szobából visszaolvasott botüzenet nem új hiba. Ez második
	// védvonal az echo-loop ellen, ha egy raw PRIVMSG mégis naplóba kerül.
	if strings.Contains(lower, " privmsg #") &&
		(strings.Contains(lower, "undernet login hint") || strings.Contains(line, "🐛") || strings.Contains(lower, "[debug]")) {
		return false
	}
	for _, m := range debugMarkers {
		if strings.Contains(lower, m) {
			return true
		}
	}
	return false
}

func (p *DebugChanPlugin) forwardLoop() {
	ch := globalLogBroadcaster.Subscribe()
	defer globalLogBroadcaster.Unsubscribe(ch)
	for line := range ch {
		line = strings.TrimSpace(line)
		if line == "" || !isDebugLine(line) {
			continue
		}
		p.enqueue(line)
	}
}

var (
	debugTimestampRe = regexp.MustCompile(`^\d{4}/\d{2}/\d{2} \d{2}:\d{2}:\d{2}\s+`)
	debugIPPortRe    = regexp.MustCompile(`(\b\d{1,3}(?:\.\d{1,3}){3}):\d+\b`)
)

// normalizeDebugLine: az időbélyeg és a forrásport nem tesz egy hibát
// különbözővé; ugyanaz a hiba új porttal is összevonódik.
func normalizeDebugLine(line string) string {
	line = debugTimestampRe.ReplaceAllString(strings.TrimSpace(line), "")
	return debugIPPortRe.ReplaceAllString(line, "$1")
}

func (p *DebugChanPlugin) enqueue(line string) {
	if len(line) > 400 {
		line = line[:400] + "..."
	}
	now := time.Now()
	key := normalizeDebugLine(line)

	p.mu.Lock()
	if seen, ok := p.seen[key]; ok && now.Sub(seen.last) < 5*time.Minute {
		seen.last = now
		seen.count++
		seen.pending++
		// Folyamatos ismétlésnél percenként egy összefoglaló megy ki,
		// nem minden egyes sor. Saját szerveren is ez a szabály: az első
		// hiba azonnali, az azonos ismétlés összevonódik.
		if seen.pending > 0 && now.Sub(seen.lastSent) >= time.Minute && p.botJoined() {
			summary := "🐛 " + seen.line + " (ismétlődött " + itoa(seen.pending) + "x, összevonva)"
			seen.pending = 0
			seen.lastSent = now
			p.sentInWin++
			p.mu.Unlock()
			p.bot.SendMessage(p.channel, summary)
			return
		}
		p.mu.Unlock()
		return
	}

	seen := &debugSeen{first: now, last: now, lastSent: now, count: 1, line: line}
	p.seen[key] = seen
	if len(p.seen) > 500 {
		for k, old := range p.seen {
			if now.Sub(old.last) >= 5*time.Minute {
				delete(p.seen, k)
			}
		}
	}

	// Különböző hibák saját szerveren azonnal mennek. Idegen szerveren
	// marad a percenkénti korlát.
	if p.bot == nil || !p.bot.IsOwnServer() {
		if now.Sub(p.window) > time.Minute {
			dropped := p.dropped
			p.window, p.sentInWin, p.dropped = now, 0, 0
			if dropped > 0 && p.botJoined() {
				p.mu.Unlock()
				p.bot.SendMessage(p.channel, "🐛 [debug] "+itoa(dropped)+" további hiba sor elnyomva (flood védelem)")
				p.mu.Lock()
			}
		}
		if p.sentInWin >= 10 {
			p.dropped++
			seen.pending = 1
			p.mu.Unlock()
			return
		}
	}
	p.sentInWin++
	if !p.botJoined() {
		// Csatornához csatlakozásig rövid ideig megőrizzük; a flushLoop
		// küldi ki, régi sor nem ragad be végtelenül.
		seen.pending = 1
		p.mu.Unlock()
		return
	}
	p.mu.Unlock()
	p.bot.SendMessage(p.channel, "🐛 "+line)
}

// flushLoop: az összevont ismétlések és a csatlakozás előtt érkezett
// első hibák összefoglalóját küldi ki, majd takarít.
func (p *DebugChanPlugin) flushLoop() {
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()
	for now := range ticker.C {
		var summaries []string
		p.mu.Lock()
		joined := p.botJoined()
		for key, seen := range p.seen {
			if seen.pending > 0 && joined &&
				(seen.count == seen.pending || now.Sub(seen.lastSent) >= time.Minute || now.Sub(seen.last) >= 30*time.Second) {
				if seen.count == seen.pending && seen.pending == 1 {
					summaries = append(summaries, "🐛 "+seen.line)
				} else {
					summaries = append(summaries, "🐛 "+seen.line+" (ismétlődött "+itoa(seen.pending)+"x, összevonva)")
				}
				seen.pending = 0
				seen.lastSent = now
				p.sentInWin++
			}
			if now.Sub(seen.last) >= 5*time.Minute && seen.pending == 0 {
				delete(p.seen, key)
			}
		}
		p.mu.Unlock()
		for _, summary := range summaries {
			p.bot.SendMessage(p.channel, summary)
		}
	}
}

func (p *DebugChanPlugin) isJoined() bool {
	return p.botJoined()
}

// botJoined: a bot tényleges csatornalistája alapján (nem cache-elt flag).
func (p *DebugChanPlugin) botJoined() bool {
	if p.bot == nil {
		return false
	}
	for ch := range p.bot.GetJoinedChannels() {
		if strings.EqualFold(ch, p.channel) {
			return true
		}
	}
	return false
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	digits := ""
	for n > 0 {
		digits = string(rune('0'+n%10)) + digits
		n /= 10
	}
	return digits
}
