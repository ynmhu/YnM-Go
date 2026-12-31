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

func formatPoll(pl *poll, final bool, lang string) []string {
	counts := pollResults(pl)
	total := len(pl.Votes)
	title := ynmPickLang(lang, "🗳️ Szavazás", "🗳️ Vot", "🗳️ Poll", "🗳️ Голосование", "🗳️ Abstimmung")
	if final {
		title = ynmPickLang(lang, "🗳️ Szavazás vége", "🗳️ Sfârșitul votului", "🗳️ Poll ended", "🗳️ Голосование завершено", "🗳️ Abstimmung beendet")
	}
	lines := []string{fmt.Sprintf(ynmPickLang(lang, "%s: %s (%d szavazat)", "%s: %s (%d voturi)", "%s: %s (%d votes)", "%s: %s (%d голосов)", "%s: %s (%d Stimmen)"), title, pl.Question, total)}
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
		lines = append(lines, fmt.Sprintf(ynmPickLang(lang, "%d. %s — %d szavazat (%.0f%%)", "%d. %s — %d voturi (%.0f%%)", "%d. %s — %d votes (%.0f%%)", "%d. %s — %d голосов (%.0f%%)", "%d. %s — %d Stimmen (%.0f%%)"),
			r.idx+1, pl.Options[r.idx], r.count, pct))
	}
	if !final {
		lines = append(lines, fmt.Sprintf(ynmPickLang(lang, "Szavazás: !szavaz <szám> | zárás: %s", "Vot: !szavaz <număr> | închidere: %s", "Vote: !szavaz <number> | closes: %s", "Голосование: !szavaz <номер> | закрытие: %s", "Abstimmen: !szavaz <number> | schließt: %s"),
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
		sendLines(p.bot, pl.Channel, formatPoll(pl, true, "hu"))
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
			return ynmPick(nick, "🗳️ Nincs aktív szavazás ebben a csatornában. Indítás: !szavazas Kérdés? | opció1 | opció2", "🗳️ Nu există vot activ în acest canal. Pornire: !szavazas Întrebare? | opțiunea1 | opțiunea2", "🗳️ No active poll in this channel. Start: !szavazas Question? | option1 | option2", "🗳️ В этом канале нет активного голосования. Запуск: !szavazas Вопрос? | вариант1 | вариант2", "🗳️ Keine aktive Abstimmung in diesem Kanal. Starten: !szavazas Frage? | Option1 | Option2")
		}
		n, err := strconv.Atoi(strings.TrimSpace(args))
		if err != nil || n < 1 || n > len(pl.Options) {
			return fmt.Sprintf(ynmPick(nick, "🗳️ Használat: !szavaz <1-%d>", "🗳️ Utilizare: !szavaz <1-%d>", "🗳️ Usage: !szavaz <1-%d>", "🗳️ Использование: !szavaz <1-%d>", "🗳️ Verwendung: !szavaz <1-%d>"), len(pl.Options))
		}
		pl.Votes[strings.ToLower(nick)] = n - 1
		p.saveLocked()
		return fmt.Sprintf(ynmPick(nick, "🗳️ @%s szavazata rögzítve: %s", "🗳️ Votul lui @%s a fost înregistrat: %s", "🗳️ @%s's vote recorded: %s", "🗳️ Голос @%s записан: %s", "🗳️ Stimme von @%s aufgezeichnet: %s"), nick, pl.Options[n-1])
	}

	// !szavazas
	sub := foldHU(strings.Fields(args + " ")[0])
	if args == "" {
		pl, exists := p.polls[channel]
		if !exists {
			return ynmPick(nick, "🗳️ Nincs aktív szavazás. Indítás: !szavazas Kérdés? | opció1 | opció2", "🗳️ Nu există vot activ. Pornire: !szavazas Întrebare? | opțiunea1 | opțiunea2", "🗳️ No active poll. Start: !szavazas Question? | option1 | option2", "🗳️ Нет активного голосования. Запуск: !szavazas Вопрос? | вариант1 | вариант2", "🗳️ Keine aktive Abstimmung. Starten: !szavazas Frage? | Option1 | Option2")
		}
		return replyLines(p.bot, msg, formatPoll(pl, false, ynmLang(nick)))
	}
	if sub == "zar" || sub == "vege" || sub == "close" {
		pl, exists := p.polls[channel]
		if !exists {
			return ynmPick(nick, "🗳️ Nincs aktív szavazás ebben a csatornában.", "🗳️ Nu există vot activ în acest canal.", "🗳️ No active poll in this channel.", "🗳️ В этом канале нет активного голосования.", "🗳️ Keine aktive Abstimmung in diesem Kanal.")
		}
		if !strings.EqualFold(pl.StartedBy, nick) && !hasLevel(p.admin, msg, 3) {
			return ynmPick(nick, "🗳️ Csak az indító vagy admin zárhatja a szavazást.", "🗳️ Doar inițiatorul sau un admin poate închide votul.", "🗳️ Only the starter or an admin can close the poll.", "🗳️ Закрыть голосование может только создатель или администратор.", "🗳️ Nur der Starter oder ein Admin kann die Abstimmung schließen.")
		}
		delete(p.polls, channel)
		p.saveLocked()
		return replyLines(p.bot, msg, formatPoll(pl, true, ynmLang(nick)))
	}
	if _, exists := p.polls[channel]; exists {
		return ynmPick(nick, "🗳️ Már fut szavazás ebben a csatornában (!szavazas = állás, !szavazas zar = zárás).", "🗳️ Există deja un vot în acest canal (!szavazas = stare, !szavazas zar = închidere).", "🗳️ A poll is already running in this channel (!szavazas = status, !szavazas zar = close).", "🗳️ В этом канале уже идёт голосование (!szavazas = статус, !szavazas zar = закрыть).", "🗳️ In diesem Kanal läuft bereits eine Abstimmung (!szavazas = Status, !szavazas zar = schließen).")
	}
	parts := strings.Split(args, "|")
	if len(parts) < 3 {
		return ynmPick(nick, "🗳️ Használat: !szavazas Kérdés? | opció1 | opció2", "🗳️ Utilizare: !szavazas Întrebare? | opțiunea1 | opțiunea2", "🗳️ Usage: !szavazas Question? | option1 | option2", "🗳️ Использование: !szavazas Вопрос? | вариант1 | вариант2", "🗳️ Verwendung: !szavazas Frage? | Option1 | Option2")
	}
	question := strings.TrimSpace(parts[0])
	var options []string
	for _, part := range parts[1:] {
		if opt := strings.TrimSpace(part); opt != "" {
			options = append(options, opt)
		}
	}
	if question == "" || len(options) < 2 || len(options) > 10 {
		return ynmPick(nick, "🗳️ Kérdés és 2-10 opció kell: !szavazas Kérdés? | opció1 | opció2", "🗳️ Este nevoie de o întrebare și 2-10 opțiuni: !szavazas Întrebare? | opțiunea1 | opțiunea2", "🗳️ A question and 2-10 options are needed: !szavazas Question? | option1 | option2", "🗳️ Нужны вопрос и 2-10 вариантов: !szavazas Вопрос? | вариант1 | вариант2", "🗳️ Eine Frage und 2–10 Optionen sind nötig: !szavazas Frage? | Option1 | Option2")
	}
	pl := &poll{
		Channel: channel, Question: question, Options: options,
		Votes: make(map[string]int), StartedBy: nick,
		StartedAt: time.Now(), EndsAt: time.Now().Add(szavazasDuration),
	}
	p.polls[channel] = pl
	p.saveLocked()
	return replyLines(p.bot, msg, formatPoll(pl, false, ynmLang(nick)))
}
