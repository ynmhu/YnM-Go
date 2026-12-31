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

// !emlekezteto – perzisztens emlékeztető (sqlite: data/emlekezteto.db).
//   !emlekezteto holnap 8:00 orvos
//   !emlekezteto 30 perc mulva kapcsold ki a sütőt
//   !emlekezteto ma 18:00 vacsora
//   !emlekezteto 2026-12-30 8:00 orvos
//   !emlekeztetok          – saját emlékeztetők listája
//   !emlekezteto torol <ID>
// Ékezetes forma is működik (!emlékeztető). Értesítés abba a csatornába
// megy, ahol beállították (így WhatsApp hídon is átmegy), privátban
// kérve privátban. Restart után a lejárt emlékeztető pótlólag kimegy.
// APK értesítés nincs: a bot-manager API APK újraépítés nélkül nem tud
// egyedi push-t küldeni, ezért ez a kör csak IRC/WhatsApp híd értesítést ad.

import (
	"database/sql"
	"fmt"
	"log"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	_ "github.com/mattn/go-sqlite3"

	owner "git.ynm.hu/markus/YnM-Go/YnMAdmin"
	"git.ynm.hu/markus/YnM-Go/YnMIrC"
)

type reminder struct {
	ID       int64
	Nick     string
	Channel  string
	Text     string
	RemindAt time.Time
}

type EmlekeztetoPlugin struct {
	bot       *YnMIrC.Client
	admin     *owner.YnmAdminPlugin
	db        *sql.DB
	mu        sync.Mutex
	stop      chan struct{}
	startOnce sync.Once
	stopOnce  sync.Once
}

func NewEmlekeztetoPlugin(bot *YnMIrC.Client, admin *owner.YnmAdminPlugin) *EmlekeztetoPlugin {
	p := &EmlekeztetoPlugin{bot: bot, admin: admin, stop: make(chan struct{})}
	db, err := sql.Open("sqlite3", "data/emlekezteto.db?_journal_mode=WAL&_sync=NORMAL&_timeout=5000")
	if err != nil {
		log.Printf("❌ Emlékeztető DB hiba: %v", err)
		return p
	}
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS reminders (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		nick TEXT NOT NULL,
		channel TEXT NOT NULL,
		text TEXT NOT NULL,
		remind_at DATETIME NOT NULL,
		created_at DATETIME NOT NULL,
		sent INTEGER NOT NULL DEFAULT 0
	)`); err != nil {
		log.Printf("❌ Emlékeztető tábla hiba: %v", err)
		return p
	}
	p.db = db
	return p
}

func (p *EmlekeztetoPlugin) Name() string             { return "Emlekezteto" }
func (p *EmlekeztetoPlugin) OnTick() []YnMIrC.Message { return nil }

func (p *EmlekeztetoPlugin) Start() {
	p.startOnce.Do(func() {
		go func() {
			select {
			case <-p.stop:
				return
			case <-time.After(40 * time.Second):
			}
			p.fireDue()
			ticker := time.NewTicker(20 * time.Second)
			defer ticker.Stop()
			for {
				select {
				case <-p.stop:
					return
				case <-ticker.C:
					p.fireDue()
				}
			}
		}()
	})
}

func (p *EmlekeztetoPlugin) Stop() {
	p.stopOnce.Do(func() { close(p.stop) })
}

func (p *EmlekeztetoPlugin) fireDue() {
	if p.db == nil || p.bot == nil {
		return
	}
	p.mu.Lock()
	rows, err := p.db.Query(
		"SELECT id, nick, channel, text, remind_at FROM reminders WHERE sent = 0 AND remind_at <= ? ORDER BY remind_at",
		time.Now())
	if err != nil {
		p.mu.Unlock()
		return
	}
	var due []reminder
	for rows.Next() {
		var r reminder
		if err := rows.Scan(&r.ID, &r.Nick, &r.Channel, &r.Text, &r.RemindAt); err == nil {
			due = append(due, r)
		}
	}
	rows.Close()
	for _, r := range due {
		_, _ = p.db.Exec("UPDATE reminders SET sent = 1 WHERE id = ?", r.ID)
	}
	p.mu.Unlock()

	for _, r := range due {
		late := ""
		if time.Since(r.RemindAt) > 5*time.Minute {
			late = ynmPick(r.Nick, " (pótolva, eredetileg ", " (livrat cu întârziere, inițial ", " (delivered late, originally ", " (доставлено с опозданием, изначально ", " (verspätet zugestellt, ursprünglich ") + r.RemindAt.In(bucharestLoc).Format("01-02 15:04") + ")"
		}
		target := r.Channel
		if !strings.HasPrefix(target, "#") {
			target = r.Nick
		}
		p.bot.SendMessage(target, fmt.Sprintf(ynmPick(r.Nick, "⏰ @%s Emlékeztető: %s%s", "⏰ @%s Memento: %s%s", "⏰ @%s Reminder: %s%s", "⏰ @%s Напоминание: %s%s", "⏰ @%s Erinnerung: %s%s"), r.Nick, r.Text, late))
		time.Sleep(400 * time.Millisecond)
	}
}

var (
	reClock  = regexp.MustCompile(`^(\d{1,2}):(\d{2})$`)
	reDate   = regexp.MustCompile(`^(\d{4})-(\d{1,2})-(\d{1,2})$`)
	reRelDur = regexp.MustCompile(`^(\d+)\s*(perc|ora|nap|mp|masodperc)\s*(mulva)?\s+(.*)$`)
)

// parseReminderTime az emlékeztető idejét és szövegét bontja fel.
// Támogatott: "30 perc mulva X", "2 ora mulva X", "ma 18:00 X",
// "holnap 8:00 X", "holnap X" (8:00), "2026-12-30 8:00 X", "18:00 X".
func parseReminderTime(args string, now time.Time, lang string) (time.Time, string, error) {
	now = now.In(bucharestLoc)
	folded := foldHU(args)
	if m := reRelDur.FindStringSubmatch(folded); m != nil {
		n, _ := strconv.Atoi(m[1])
		var d time.Duration
		switch m[2] {
		case "mp", "masodperc":
			d = time.Duration(n) * time.Second
		case "perc":
			d = time.Duration(n) * time.Minute
		case "ora":
			d = time.Duration(n) * time.Hour
		case "nap":
			d = time.Duration(n) * 24 * time.Hour
		}
		text := originalTail(args, m[4])
		if text == "" {
			return time.Time{}, "", fmt.Errorf("%s", ynmPickLang(lang, "hiányzik az emlékeztető szövege", "lipsește textul mementoului", "the reminder text is missing", "отсутствует текст напоминания", "der Erinnerungstext fehlt"))
		}
		return now.Add(d), text, nil
	}

	tokens := strings.Fields(args)
	if len(tokens) == 0 {
		return time.Time{}, "", fmt.Errorf("%s", ynmPickLang(lang, "hiányzik az idő és a szöveg", "lipsesc ora și textul", "the time and text are missing", "отсутствуют время и текст", "Zeit und Text fehlen"))
	}
	day := time.Date(now.Year(), now.Month(), now.Day(), 8, 0, 0, 0, bucharestLoc)
	consumed := 0
	hasDay := false
	switch foldHU(tokens[0]) {
	case "ma":
		hasDay = true
		consumed = 1
	case "holnap":
		day = day.AddDate(0, 0, 1)
		hasDay = true
		consumed = 1
	case "holnaputan":
		day = day.AddDate(0, 0, 2)
		hasDay = true
		consumed = 1
	default:
		if m := reDate.FindStringSubmatch(tokens[0]); m != nil {
			y, _ := strconv.Atoi(m[1])
			mo, _ := strconv.Atoi(m[2])
			d, _ := strconv.Atoi(m[3])
			day = time.Date(y, time.Month(mo), d, 8, 0, 0, 0, bucharestLoc)
			hasDay = true
			consumed = 1
		}
	}
	// Opcionális óra:perc
	if consumed < len(tokens) {
		if m := reClock.FindStringSubmatch(tokens[consumed]); m != nil {
			h, _ := strconv.Atoi(m[1])
			mi, _ := strconv.Atoi(m[2])
			if h > 23 || mi > 59 {
				return time.Time{}, "", fmt.Errorf(ynmPickLang(lang, "érvénytelen idő: %s", "oră invalidă: %s", "invalid time: %s", "неверное время: %s", "ungültige Zeit: %s"), tokens[consumed])
			}
			day = time.Date(day.Year(), day.Month(), day.Day(), h, mi, 0, 0, bucharestLoc)
			consumed++
			hasDay = true
		}
	}
	if !hasDay {
		return time.Time{}, "", fmt.Errorf("%s", ynmPickLang(lang, "nem értem az időt, példa: !emlekezteto holnap 8:00 orvos", "nu înțeleg ora, exemplu: !emlekezteto holnap 8:00 orvos", "I do not understand the time, example: !emlekezteto holnap 8:00 orvos", "не понимаю время, пример: !emlekezteto holnap 8:00 orvos", "Ich verstehe die Zeit nicht, Beispiel: !emlekezteto holnap 8:00 orvos"))
	}
	text := strings.TrimSpace(strings.Join(tokens[consumed:], " "))
	if text == "" {
		return time.Time{}, "", fmt.Errorf("%s", ynmPickLang(lang, "hiányzik az emlékeztető szövege", "lipsește textul mementoului", "the reminder text is missing", "отсутствует текст напоминания", "der Erinnerungstext fehlt"))
	}
	// Csak óra:perc megadásnál, ha ma már elmúlt, holnapra tesszük.
	if consumed == 1 && day.Before(now) {
		day = day.AddDate(0, 0, 1)
	}
	if day.Before(now.Add(-time.Minute)) {
		return time.Time{}, "", fmt.Errorf(ynmPickLang(lang, "ez az időpont már elmúlt: %s", "acest moment a trecut deja: %s", "that time has already passed: %s", "это время уже прошло: %s", "diese Zeit ist bereits vergangen: %s"), day.Format("2006-01-02 15:04"))
	}
	return day, text, nil
}

// originalTail a folded szöveg végéhez tartozó eredeti (ékezetes) részt
// adja vissza közelítőleg: az utolsó szavakat vesszük az eredetiből.
func originalTail(original, foldedTail string) string {
	words := len(strings.Fields(foldedTail))
	tokens := strings.Fields(original)
	if words == 0 || words > len(tokens) {
		return strings.TrimSpace(foldedTail)
	}
	return strings.Join(tokens[len(tokens)-words:], " ")
}

func (p *EmlekeztetoPlugin) HandleMessage(msg YnMIrC.Message) string {
	cmd, args, ok := parseBotCommand(msg.Text, ynmCmdPrefix(p.admin, msg))
	if !ok {
		return ""
	}
	if p.db == nil {
		if cmd == "emlekezteto" || cmd == "emlekeztetok" {
			return ynmPick(ynmMsgNick(msg), "⏰ Emlékeztető nem elérhető (DB hiba).", "⏰ Mementoul nu este disponibil (eroare DB).", "⏰ Reminder unavailable (DB error).", "⏰ Напоминание недоступно (ошибка БД).", "⏰ Erinnerung nicht verfügbar (DB-Fehler).")
		}
		return ""
	}
	nick := msg.Nick
	if nick == "" {
		nick = strings.Split(msg.Sender, "!")[0]
	}

	if cmd == "emlekeztetok" {
		p.mu.Lock()
		rows, err := p.db.Query(
			"SELECT id, channel, text, remind_at FROM reminders WHERE sent = 0 AND lower(nick) = lower(?) ORDER BY remind_at",
			nick)
		p.mu.Unlock()
		if err != nil {
			return ynmPick(nick, "⏰ Hiba: ", "⏰ Eroare: ", "⏰ Error: ", "⏰ Ошибка: ", "⏰ Fehler: ") + err.Error()
		}
		defer rows.Close()
		var lines []string
		for rows.Next() {
			var r reminder
			if err := rows.Scan(&r.ID, &r.Channel, &r.Text, &r.RemindAt); err == nil {
				lines = append(lines, fmt.Sprintf("#%d %s — %s (%s)", r.ID,
					r.RemindAt.In(bucharestLoc).Format("2006-01-02 15:04"), r.Text, r.Channel))
			}
		}
		if len(lines) == 0 {
			return ynmPick(nick, "⏰ Nincs aktív emlékeztetőd. Új: !emlekezteto holnap 8:00 orvos", "⏰ Nu ai mementouri active. Nou: !emlekezteto holnap 8:00 orvos", "⏰ You have no active reminders. New: !emlekezteto holnap 8:00 orvos", "⏰ У вас нет активных напоминаний. Новое: !emlekezteto holnap 8:00 orvos", "⏰ Du hast keine aktiven Erinnerungen. Neu: !emlekezteto holnap 8:00 orvos")
		}
		return replyLines(p.bot, msg, append([]string{ynmPick(nick, "⏰ Emlékeztetőid:", "⏰ Mementourile tale:", "⏰ Your reminders:", "⏰ Ваши напоминания:", "⏰ Deine Erinnerungen:")}, lines...))
	}

	if cmd != "emlekezteto" {
		return ""
	}
	fields := strings.Fields(args)
	if len(fields) >= 2 && foldHU(fields[0]) == "torol" {
		id, err := strconv.ParseInt(fields[1], 10, 64)
		if err != nil {
			return ynmPick(nick, "⏰ Használat: !emlekezteto torol <ID>", "⏰ Utilizare: !emlekezteto torol <ID>", "⏰ Usage: !emlekezteto torol <ID>", "⏰ Использование: !emlekezteto torol <ID>", "⏰ Verwendung: !emlekezteto torol <ID>")
		}
		p.mu.Lock()
		res, err := p.db.Exec("DELETE FROM reminders WHERE id = ? AND lower(nick) = lower(?) AND sent = 0", id, nick)
		p.mu.Unlock()
		if err != nil {
			return ynmPick(nick, "⏰ Hiba: ", "⏰ Eroare: ", "⏰ Error: ", "⏰ Ошибка: ", "⏰ Fehler: ") + err.Error()
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return fmt.Sprintf(ynmPick(nick, "⏰ Nincs ilyen aktív emlékeztetőd: #%d", "⏰ Nu ai un astfel de memento activ: #%d", "⏰ You have no such active reminder: #%d", "⏰ У вас нет такого активного напоминания: #%d", "⏰ Du hast keine solche aktive Erinnerung: #%d"), id)
		}
		return fmt.Sprintf(ynmPick(nick, "⏰ Emlékeztető törölve: #%d", "⏰ Memento șters: #%d", "⏰ Reminder deleted: #%d", "⏰ Напоминание удалено: #%d", "⏰ Erinnerung gelöscht: #%d"), id)
	}

	when, text, err := parseReminderTime(args, time.Now(), ynmLang(nick))
	if err != nil {
		return "⏰ " + err.Error()
	}
	channel := msg.Channel
	if !strings.HasPrefix(channel, "#") {
		channel = nick
	}
	p.mu.Lock()
	res, err := p.db.Exec(
		"INSERT INTO reminders (nick, channel, text, remind_at, created_at) VALUES (?, ?, ?, ?, ?)",
		nick, channel, text, when, time.Now())
	p.mu.Unlock()
	if err != nil {
		return ynmPick(nick, "⏰ Hiba: ", "⏰ Eroare: ", "⏰ Error: ", "⏰ Ошибка: ", "⏰ Fehler: ") + err.Error()
	}
	id, _ := res.LastInsertId()
	return fmt.Sprintf(ynmPick(nick, "⏰ Rendben @%s, szólok: %s — %s (#%d, törlés: !emlekezteto torol %d)", "⏰ Bine @%s, te anunț: %s — %s (#%d, ștergere: !emlekezteto torol %d)", "⏰ OK @%s, I will remind you: %s — %s (#%d, delete: !emlekezteto torol %d)", "⏰ Хорошо @%s, напомню: %s — %s (#%d, удаление: !emlekezteto torol %d)", "⏰ OK @%s, ich erinnere dich: %s — %s (#%d, löschen: !emlekezteto torol %d)"),
		nick, when.In(bucharestLoc).Format("2006-01-02 15:04"), text, id, id)
}
