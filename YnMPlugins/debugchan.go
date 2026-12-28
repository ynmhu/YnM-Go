// ==================================================
//  Szerzői jog © 2025 Markus (markus@ynm.hu)
//  https://ynm.hu   – főoldal
//  https://forum.ynm.hu   – hivatalos fórum
//  https://ynm-go.ynm.hu – bot oldala és dokumentáció
//
//  Minden jog fenntartva. A kód Markus tulajdona, tilos terjeszteni vagy
//  módosítani a szerző írásos engedélye nélkül.
//
//  Ez a fájl a YnM-Go IRC-bot rendszerének része.
// ==================================================
package ynm

import (
	"log"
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
	first time.Time
	count int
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

func (p *DebugChanPlugin) enqueue(line string) {
	if len(line) > 400 {
		line = line[:400] + "..."
	}
	now := time.Now()

	p.mu.Lock()
	// Ismétlődő sor összevonása 5 percen belül
	if s, ok := p.seen[line]; ok && now.Sub(s.first) < 5*time.Minute {
		s.count++
		p.mu.Unlock()
		return
	}
	p.seen[line] = &debugSeen{first: now, count: 1}
	// Régi bejegyzések takarítása
	if len(p.seen) > 500 {
		for k, s := range p.seen {
			if now.Sub(s.first) >= 5*time.Minute {
				delete(p.seen, k)
			}
		}
	}
	// Percenkénti limit
	if now.Sub(p.window) > time.Minute {
		dropped := p.dropped
		p.window, p.sentInWin, p.dropped = now, 0, 0
		p.mu.Unlock()
		if dropped > 0 && p.isJoined() {
			p.bot.SendMessage(p.channel, "🐛 [debug] "+itoa(dropped)+" további hiba sor elnyomva (flood védelem)")
		}
		p.mu.Lock()
	}
	if p.sentInWin >= 10 {
		p.dropped++
		p.mu.Unlock()
		return
	}
	p.sentInWin++
	p.mu.Unlock()

	if p.botJoined() {
		p.bot.SendMessage(p.channel, "🐛 "+line)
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
