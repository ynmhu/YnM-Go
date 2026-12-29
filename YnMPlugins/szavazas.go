package ynm

// !szavazas – csatornánkénti szavazás, perzisztens állapottal
// (data/szavazas.json), alapból 1 órás időlimittel.
//   !szavazas Kérdés? | opció1 | opció2
//   !szavaz 1
//   !szavazas          – állás
//   !szavazas zar      – zárás (indító vagy admin), eredménnyel

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	owner "git.ynm.hu/markus/YnM-Go/YnMAdmin"
	"git.ynm.hu/markus/YnM-Go/YnMIrC"
)

const szavazasStateFile = "data/szavazas.json"
const szavazasDuration = time.Hour

type poll struct {
	Channel   string         `json:"channel"`
	Question  string         `json:"question"`
	Options   []string       `json:"options"`
	Votes     map[string]int `json:"votes"` // nick (kisbetűs) -> opció index
	StartedBy string         `json:"started_by"`
	StartedAt time.Time      `json:"started_at"`
	EndsAt    time.Time      `json:"ends_at"`
}

type SzavazasPlugin struct {
	bot       *YnMIrC.Client
	admin     *owner.YnmAdminPlugin
	mu        sync.Mutex
	polls     map[string]*poll
	stop      chan struct{}
	startOnce sync.Once
	stopOnce  sync.Once
}

func NewSzavazasPlugin(bot *YnMIrC.Client, admin *owner.YnmAdminPlugin) *SzavazasPlugin {
	p := &SzavazasPlugin{bot: bot, admin: admin, polls: make(map[string]*poll),
		stop: make(chan struct{})}
	if data, err := os.ReadFile(szavazasStateFile); err == nil {
		_ = json.Unmarshal(data, &p.polls)
	}
	return p
}

func (p *SzavazasPlugin) Name() string             { return "Szavazas" }
func (p *SzavazasPlugin) OnTick() []YnMIrC.Message { return nil }

func (p *SzavazasPlugin) Start() {
	p.startOnce.Do(func() {
		go func() {
			ticker := time.NewTicker(30 * time.Second)
			defer ticker.Stop()
			for {
				select {
				case <-p.stop:
					return
				case <-ticker.C:
					p.closeExpired()
				}
			}
		}()
	})
}

func (p *SzavazasPlugin) Stop() {
	p.stopOnce.Do(func() { close(p.stop) })
}

func (p *SzavazasPlugin) saveLocked() {
	data, err := json.Marshal(p.polls)
	if err != nil {
		return
	}
	tmp := szavazasStateFile + ".tmp"
	if os.WriteFile(tmp, data, 0644) == nil {
		_ = os.Rename(tmp, szavazasStateFile)
	}
}

// pollResults az opciók szavazatszámát adja vissza sorrendben.
func pollResults(pl *poll) []int {
	counts := make([]int, len(pl.Options))
	for _, idx := range pl.Votes {
		if idx >= 0 && idx < len(counts) {
			counts[idx]++
		}
	}
	return counts
}

func formatPoll(pl *poll, final bool) []string {
	counts := pollResults(pl)
	total := len(pl.Votes)
	title := "🗳️ Szavazás"
	if final {
		title = "🗳️ Szavazás vége"
	}
	lines := []string{fmt.Sprintf("%s: %s (%d szavazat)", title, pl.Question, total)}
	type row struct {
		idx, count int
	}
	var rows []row
	for i, c := range counts {
		rows = append(rows, row{i, c})
	}
	if final {
		sort.SliceStable(rows, func(i, j int) bool { return rows[i].count > rows[j].count })
	}
	for _, r := range rows {
		pct := 0.0
		if total > 0 {
			pct = 100 * float64(r.count) / float64(total)
		}
		lines = append(lines, fmt.Sprintf("%d. %s — %d szavazat (%.0f%%)",
			r.idx+1, pl.Options[r.idx], r.count, pct))
	}
	if !final {
		lines = append(lines, fmt.Sprintf("Szavazás: !szavaz <szám> | zárás: %s",
			pl.EndsAt.In(bucharestLoc).Format("15:04")))
	}
	return lines
}

func (p *SzavazasPlugin) closeExpired() {
	now := time.Now()
	p.mu.Lock()
	var expired []*poll
	for ch, pl := range p.polls {
		if now.After(pl.EndsAt) {
			expired = append(expired, pl)
			delete(p.polls, ch)
		}
	}
	if len(expired) > 0 {
		p.saveLocked()
	}
	p.mu.Unlock()
	for _, pl := range expired {
		sendLines(p.bot, pl.Channel, formatPoll(pl, true))
	}
}

func (p *SzavazasPlugin) HandleMessage(msg YnMIrC.Message) string {
	cmd, args, ok := parseBotCommand(msg.Text, ynmCmdPrefix(p.admin, msg))
	if !ok || (cmd != "szavazas" && cmd != "szavaz") {
		return ""
	}
	channel := replyTarget(msg)
	nick := msg.Nick
	if nick == "" {
		nick = strings.Split(msg.Sender, "!")[0]
	}
	p.mu.Lock()
	defer p.mu.Unlock()

	if cmd == "szavaz" {
		pl, exists := p.polls[channel]
		if !exists {
			return "🗳️ Nincs aktív szavazás ebben a csatornában. Indítás: !szavazas Kérdés? | opció1 | opció2"
		}
		n, err := strconv.Atoi(strings.TrimSpace(args))
		if err != nil || n < 1 || n > len(pl.Options) {
			return fmt.Sprintf("🗳️ Használat: !szavaz <1-%d>", len(pl.Options))
		}
		pl.Votes[strings.ToLower(nick)] = n - 1
		p.saveLocked()
		return fmt.Sprintf("🗳️ @%s szavazata rögzítve: %s", nick, pl.Options[n-1])
	}

	// !szavazas
	sub := foldHU(strings.Fields(args + " ")[0])
	if args == "" {
		pl, exists := p.polls[channel]
		if !exists {
			return "🗳️ Nincs aktív szavazás. Indítás: !szavazas Kérdés? | opció1 | opció2"
		}
		return replyLines(p.bot, msg, formatPoll(pl, false))
	}
	if sub == "zar" || sub == "vege" || sub == "close" {
		pl, exists := p.polls[channel]
		if !exists {
			return "🗳️ Nincs aktív szavazás ebben a csatornában."
		}
		if !strings.EqualFold(pl.StartedBy, nick) && !hasLevel(p.admin, msg, 3) {
			return "🗳️ Csak az indító vagy admin zárhatja a szavazást."
		}
		delete(p.polls, channel)
		p.saveLocked()
		return replyLines(p.bot, msg, formatPoll(pl, true))
	}
	if _, exists := p.polls[channel]; exists {
		return "🗳️ Már fut szavazás ebben a csatornában (!szavazas = állás, !szavazas zar = zárás)."
	}
	parts := strings.Split(args, "|")
	if len(parts) < 3 {
		return ynmTr(msg.Nick, "🗳️ Használat: !szavazas Kérdés? | opció1 | opció2", "🗳️ Utilizare: !szavazas Întrebare? | opțiunea1 | opțiunea2", "🗳️ Usage: !szavazas Question? | option1 | option2")
	}
	question := strings.TrimSpace(parts[0])
	var options []string
	for _, part := range parts[1:] {
		if opt := strings.TrimSpace(part); opt != "" {
			options = append(options, opt)
		}
	}
	if question == "" || len(options) < 2 || len(options) > 10 {
		return "🗳️ Kérdés és 2-10 opció kell: !szavazas Kérdés? | opció1 | opció2"
	}
	pl := &poll{
		Channel: channel, Question: question, Options: options,
		Votes: make(map[string]int), StartedBy: nick,
		StartedAt: time.Now(), EndsAt: time.Now().Add(szavazasDuration),
	}
	p.polls[channel] = pl
	p.saveLocked()
	return replyLines(p.bot, msg, formatPoll(pl, false))
}
