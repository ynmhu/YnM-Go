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
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"git.ynm.hu/markus/YnM-Go/YnMConfig"
	"git.ynm.hu/markus/YnM-Go/YnMIrC"
	"git.ynm.hu/markus/YnM-Go/YnMModule"
	"git.ynm.hu/markus/YnM-Go/YnMAdmin"
	_ "github.com/mattn/go-sqlite3"
)

type OraReminder struct {
	ID        int64
	Nick      string
	Message   string
	RemindAt  time.Time
	CreatedAt time.Time
}

type OraPlugin struct {
	db          *sql.DB
	mutex       sync.Mutex
	timers      map[int64]*time.Timer
	ircClient   *YnMIrC.Client
	usageCount  map[string]int
	channels    []string
	adminPlugin *owner.YnmAdminPlugin // Fixed package name
}

func NewOraPlugin(client *YnMIrC.Client, adminPlugin *owner.YnmAdminPlugin, cfg *YnMConfig.Config) *OraPlugin {
	p := &OraPlugin{
		timers:      make(map[int64]*time.Timer),
		ircClient:   client,
		channels:    cfg.OraChan,
		adminPlugin: adminPlugin,
		usageCount:  make(map[string]int),
	}

	dbPath := cfg.OraDBFile
	if dbPath == "" {
		dbPath = filepath.Join("data", "ora_reminders.db")
	}
	_ = os.MkdirAll(filepath.Dir(dbPath), 0755)

	db, err := sql.Open("sqlite3", dbPath+"?_journal_mode=WAL&_busy_timeout=5000&_synchronous=NORMAL")
	if err != nil {
		panic(fmt.Errorf("Adatbázis megnyitási hiba: %v", err))
	}
	p.db = db

	db.Exec(`CREATE TABLE IF NOT EXISTS reminders (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		nick TEXT NOT NULL,
		message TEXT NOT NULL,
		remind_at TIMESTAMP NOT NULL
	);`)

	var statusExists int
	db.QueryRow("SELECT COUNT(*) FROM pragma_table_info('reminders') WHERE name='status'").Scan(&statusExists)
	if statusExists == 0 {
		db.Exec(`ALTER TABLE reminders ADD COLUMN status TEXT DEFAULT 'active';`)
	}

	var createdAtExists int
	db.QueryRow("SELECT COUNT(*) FROM pragma_table_info('reminders') WHERE name='created_at'").Scan(&createdAtExists)
	if createdAtExists == 0 {
		db.Exec(`ALTER TABLE reminders ADD COLUMN created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP;`)
	}

	p.loadAndSchedule()
	return p
}

func (p *OraPlugin) Name() string { return "OraPlugin" }

var timeRegex = regexp.MustCompile(`(?i)(\d+d)?(\d+h)?(\d+m)?`)

func parseDuration(input, lang string) (time.Duration, error) {
	m := timeRegex.FindStringSubmatch(input)
	if m == nil {
		return 0, fmt.Errorf("%s", ynmPickLang(lang, "Hibás formátum", "Format invalid", "Invalid format", "Неверный формат", "Ungültiges Format"))
	}
	d, h, min := 0, 0, 0
	for _, s := range m[1:] {
		if s == "" {
			continue
		}
		v, _ := strconv.Atoi(s[:len(s)-1])
		switch s[len(s)-1] {
		case 'd', 'D':
			d = v
		case 'h', 'H':
			h = v
		case 'm', 'M':
			min = v
		}
	}
	dur := time.Duration(d)*24*time.Hour + time.Duration(h)*time.Hour + time.Duration(min)*time.Minute
	if dur == 0 {
		return 0, fmt.Errorf("%s", ynmPickLang(lang, "Időtartam nem lehet nulla", "Durata nu poate fi zero", "Duration cannot be zero", "Длительность не может быть нулевой", "Die Dauer darf nicht null sein"))
	}
	return dur, nil
}

// Helper function to get user role directly from database
func (p *OraPlugin) getUserRole(nick, hostmask, channel string) string {
	if p.adminPlugin.Db != nil {
		role, err := p.adminPlugin.Db.GetUserGlobalRole(nick, hostmask)
		if err == nil {
			return role
		}
	}
	return ""
}

// Helper function to get admin level based on role
func (p *OraPlugin) getUserAdminLevel(nick, hostmask, channel string) int {
	role := p.getUserRole(nick, hostmask, channel)
	switch role {
	case "owner":
		return 4
	case "admin":
		return 3
	case "mod":
		return 2
	case "vip":
		return 1
	default:
		return 0
	}
}

// Helper function to check if user has minimum required admin level
func (p *OraPlugin) hasMinAdminLevel(nick, hostmask, channel string, minLevel int) bool {
	adminLevel := p.getUserAdminLevel(nick, hostmask, channel)
	return adminLevel >= minLevel
}

func (p *OraPlugin) loadAndSchedule() {
	p.mutex.Lock()
	defer p.mutex.Unlock()

	var createdAtExists int
	p.db.QueryRow("SELECT COUNT(*) FROM pragma_table_info('reminders') WHERE name='created_at'").Scan(&createdAtExists)

	var query string
	if createdAtExists > 0 {
		query = "SELECT id, nick, message, remind_at, created_at FROM reminders WHERE status = 'active'"
	} else {
		query = "SELECT id, nick, message, remind_at FROM reminders WHERE status = 'active'"
	}

	rows, err := p.db.Query(query)
	if err != nil {
		fmt.Printf("Hiba az emlékeztetők betöltésekor: %v\n", err)
		return
	}
	if rows == nil {
		return
	}
	defer rows.Close()

	now := time.Now()
	for rows.Next() {
		var r OraReminder
		var remindAtStr sql.NullString
		var createdAtStr sql.NullString

		var err error
		if createdAtExists > 0 {
			err = rows.Scan(&r.ID, &r.Nick, &r.Message, &remindAtStr, &createdAtStr)
		} else {
			err = rows.Scan(&r.ID, &r.Nick, &r.Message, &remindAtStr)
		}
		if err != nil {
			fmt.Printf("Hiba az emlékeztető beolvasásakor: %v\n", err)
			continue
		}

		if remindAtStr.Valid {
			r.RemindAt, _ = time.Parse(time.RFC3339, remindAtStr.String)
		} else {
			continue
		}

		if createdAtExists > 0 && createdAtStr.Valid && createdAtStr.String != "" {
			r.CreatedAt, _ = time.Parse(time.RFC3339, createdAtStr.String)
		} else {
			r.CreatedAt = r.RemindAt
		}

		if r.RemindAt.Before(now) {
			go p.sendReminder(r)
		} else {
			p.scheduleReminder(r)
		}
	}
}

func (p *OraPlugin) scheduleReminder(r OraReminder) {
	delay := time.Until(r.RemindAt)
	t := time.AfterFunc(delay, func() { p.sendReminder(r) })
	p.timers[r.ID] = t
}

func (p *OraPlugin) sendReminder(r OraReminder) {
	p.mutex.Lock()
	defer p.mutex.Unlock()

	msg := fmt.Sprintf(ynmPick(r.Nick, "@%s emlékeztető: %s (beállítva: %s)", "@%s memento: %s (setat: %s)", "@%s reminder: %s (set: %s)", "@%s напоминание: %s (установлено: %s)", "@%s Erinnerung: %s (gesetzt: %s)"), r.Nick, r.Message, r.CreatedAt.Format("2006-01-02 15:04:05"))

	for _, ch := range p.channels {
		p.ircClient.SendMessage(ch, msg)
	}

	p.db.Exec("UPDATE reminders SET status = 'expired' WHERE id = ?", r.ID)

	if t, ok := p.timers[r.ID]; ok {
		t.Stop()
		delete(p.timers, r.ID)
	}
}

func (p *OraPlugin) HandleMessage(msg YnMIrC.Message) string {
	text := strings.TrimSpace(msg.Text)
	textLower := strings.ToLower(text)
	nick := strings.SplitN(msg.Sender, "!", 2)[0]
	channel := msg.Channel
	hostmask := YnMModule.SimplifyHostmask(msg.Sender)
	prefix := p.adminPlugin.GetPrefixForHost(hostmask)
	effectiveNick, effectiveHostmask := YnMModule.GetEffectiveNickAndHost(p.adminPlugin, msg.Sender)
	//role := YnMModule.GetUserGlobalRoleWithDB(p.adminPlugin.Db, nick, hostmask)

	minLevel := 1

	// Use effective values consistently
	_ = nick // Keep original for backward compatibility if needed
	nick = effectiveNick
	hostmask = effectiveHostmask

		switch {
		case textLower == strings.ToLower(prefix+"ora"):
		if !YnMModule.HasMinAdminLevelWithDB(p.adminPlugin.Db, nick, hostmask, channel, minLevel) {
			return ""
		}
		count := p.usageCount[nick]
		if count < 2 {
			p.usageCount[nick] = count + 1
			return fmt.Sprintf(ynmPick(nick, "@%s Használat: !ora <idő> <üzenet> (pl: !ora 1h30m Emlékeztető szöveg | !ora 2d Figyelmeztetés | !ora 15m Gyors emlékeztető)", "@%s Utilizare: !ora <timp> <mesaj> (ex: !ora 1h30m Text memento | !ora 2d Avertisment | !ora 15m Memento rapid)", "@%s Usage: !ora <time> <message> (e.g. !ora 1h30m Reminder text | !ora 2d Warning | !ora 15m Quick reminder)", "@%s Использование: !ora <время> <сообщение> (напр. !ora 1h30m Текст напоминания | !ora 2d Предупреждение | !ora 15m Быстрое напоминание)", "@%s Verwendung: !ora <Zeit> <Nachricht> (z. B. !ora 1h30m Erinnerungstext | !ora 2d Warnung | !ora 15m Schnelle Erinnerung)"), nick)
		}
		return ""

	case strings.HasPrefix(textLower, strings.ToLower(prefix+"ora ")):
		// Require VIP level or higher (admin level 3 or lower)
		if !YnMModule.HasMinAdminLevelWithDB(p.adminPlugin.Db, nick, hostmask, channel, minLevel) {
			return ""
		}
		parts := strings.Fields(text)
		if len(parts) < 3 {
			return fmt.Sprintf(ynmPick(nick, "@%s Használat: !ora <idő> <üzenet>", "@%s Utilizare: !ora <timp> <mesaj>", "@%s Usage: !ora <time> <message>", "@%s Использование: !ora <время> <сообщение>", "@%s Verwendung: !ora <Zeit> <Nachricht>"), nick)
		}

		dur, err := parseDuration(parts[1], ynmLang(nick))
		if err != nil {
			return fmt.Sprintf(ynmPick(nick, "@%s Hiba: %v", "@%s Eroare: %v", "@%s Error: %v", "@%s Ошибка: %v", "@%s Fehler: %v"), nick, err)
		}

		message := strings.Join(parts[2:], " ")
		now := time.Now()
		remindAt := now.Add(dur)

		res, err := p.db.Exec(
			"INSERT INTO reminders (nick, message, remind_at, created_at) VALUES (?, ?, ?, ?)",
			nick, message, remindAt.Format(time.RFC3339), now.Format(time.RFC3339),
		)
		if err != nil {
			return fmt.Sprintf(ynmPick(nick, "@%s Hiba az adatbázisba íráskor: %v", "@%s Eroare la scrierea în baza de date: %v", "@%s Error writing to the database: %v", "@%s Ошибка записи в базу данных: %v", "@%s Fehler beim Schreiben in die Datenbank: %v"), nick, err)
		}

		id, _ := res.LastInsertId()
		p.scheduleReminder(OraReminder{
			ID:        id,
			Nick:      nick,
			Message:   message,
			RemindAt:  remindAt,
			CreatedAt: now,
		})

		prettyDuration := formatDurationPretty(dur, ynmLang(nick))
		return fmt.Sprintf(ynmPick(nick, "@%s Emlékeztető mentve 🌐 ->  https://bot.ynm.hu/memo  %s múlva, jelez %s-kor.", "@%s Memento salvat 🌐 ->  https://bot.ynm.hu/memo  peste %s, anunță la %s.", "@%s Reminder saved 🌐 ->  https://bot.ynm.hu/memo  in %s, alerts at %s.", "@%s Напоминание сохранено 🌐 ->  https://bot.ynm.hu/memo  через %s, оповещение в %s.", "@%s Erinnerung gespeichert 🌐 ->  https://bot.ynm.hu/memo  in %s, meldet sich um %s."), nick, prettyDuration, remindAt.Format("15:04:05"))

	case textLower == strings.ToLower(prefix+"orak"):
		// Only bot owner can list all reminders
		if !YnMModule.HasMinAdminLevelWithDB(p.adminPlugin.Db, nick, hostmask, channel, minLevel) {
			return ""
		}

		// Betöltjük, majd lekérdezzük az emlékeztetőket
		var createdAtExists int
		p.db.QueryRow("SELECT COUNT(*) FROM pragma_table_info('reminders') WHERE name='created_at'").Scan(&createdAtExists)

		var query string
		if createdAtExists > 0 {
			query = "SELECT id, nick, message, remind_at, status, created_at FROM reminders ORDER BY remind_at ASC"
		} else {
			query = "SELECT id, nick, message, remind_at, status FROM reminders ORDER BY remind_at ASC"
		}

		rows, err := p.db.Query(query)
		if err != nil {
			return fmt.Sprintf(ynmPick(nick, "@%s Hiba az adatbázis lekérdezéskor: %v", "@%s Eroare la interogarea bazei de date: %v", "@%s Error querying the database: %v", "@%s Ошибка запроса к базе данных: %v", "@%s Fehler bei der Datenbankabfrage: %v"), nick, err)
		}
		if rows == nil {
			return fmt.Sprintf(ynmPick(nick, "@%s Nincs emlékeztető.", "@%s Nu există memento.", "@%s No reminders.", "@%s Напоминаний нет.", "@%s Keine Erinnerungen."), nick)
		}
		defer rows.Close()

		var lines []string
		now := time.Now()
		for rows.Next() {
			var r OraReminder
			var remindAtStr, status sql.NullString
			var createdAtStr sql.NullString

			if createdAtExists > 0 {
				err = rows.Scan(&r.ID, &r.Nick, &r.Message, &remindAtStr, &status, &createdAtStr)
			} else {
				err = rows.Scan(&r.ID, &r.Nick, &r.Message, &remindAtStr, &status)
			}
			if err != nil || !remindAtStr.Valid {
				continue
			}
			r.RemindAt, _ = time.Parse(time.RFC3339, remindAtStr.String)
			if createdAtExists > 0 && createdAtStr.Valid && createdAtStr.String != "" {
				r.CreatedAt, _ = time.Parse(time.RFC3339, createdAtStr.String)
			} else {
				r.CreatedAt = r.RemindAt
			}

		if nick != r.Nick {
			userAdminLevel := p.getUserAdminLevel(nick, hostmask, channel)
			ownerAdminLevel := p.getUserAdminLevel(r.Nick, "", channel)
			
			switch userAdminLevel {
			case 1: // VIP - csak a sajátját látja
				continue
			case 2: // Mod - látja VIP és saját emlékeztetőket
				if ownerAdminLevel > 1 {
					continue
				}
			case 3: // Admin - látja mindenki kivéve owner
				if ownerAdminLevel >= 4 {
					continue
				}
			case 4: // Owner - látja mindenkiét
				// Nem kell continue
			default:
				continue
			}
		}

			dur := r.RemindAt.Sub(now)
			statusText := ynmPick(nick, "Aktív", "Activ", "Active", "Активно", "Aktiv")
			if status.Valid && status.String != "active" {
				statusText = ynmPick(nick, "Lejárt", "Expirat", "Expired", "Истекло", "Abgelaufen")
			}

			lines = append(lines, fmt.Sprintf(ynmPick(nick, "ID:%d - @%s (%s) - Beállítva: %s - Állapot: %s - Üzenet: %s", "ID:%d - @%s (%s) - Setat: %s - Stare: %s - Mesaj: %s", "ID:%d - @%s (%s) - Set: %s - Status: %s - Message: %s", "ID:%d - @%s (%s) - Установлено: %s - Статус: %s - Сообщение: %s", "ID:%d - @%s (%s) - Gesetzt: %s - Status: %s - Nachricht: %s"),
				r.ID, r.Nick, dur.Truncate(time.Second), r.CreatedAt.Format("2006-01-02 15:04:05"), statusText, r.Message))
		}

		if len(lines) == 0 {
			return fmt.Sprintf(ynmPick(nick, "@%s Nincs emlékeztető.", "@%s Nu există memento.", "@%s No reminders.", "@%s Напоминаний нет.", "@%s Keine Erinnerungen."), nick)
		}

		for _, line := range lines {
			p.ircClient.SendMessage(channel, line)
		}
		return ""
	// Fix the delora command condition

	case strings.HasPrefix(textLower, strings.ToLower(prefix+"delora")):

		
		parts := strings.Fields(text)
		if len(parts) != 2 {
			return "" //return fmt.Sprintf("@%s Használat: !delora <ID>", nick)
		}

		id, err := strconv.ParseInt(parts[1], 10, 64)
		if err != nil {
			return "" //return fmt.Sprintf("@%s Hibás ID: %v", nick, err)
		}
		
		var ownerNick string
		err = p.db.QueryRow("SELECT nick FROM reminders WHERE id = ?", id).Scan(&ownerNick)
		if err == sql.ErrNoRows {
			return "" //return fmt.Sprintf("@%s Nincs ilyen ID-jú emlékeztető.", nick)
		} else if err != nil {
			return fmt.Sprintf(ynmPick(nick, "@%s Hiba történt: %v", "@%s A apărut o eroare: %v", "@%s An error occurred: %v", "@%s Произошла ошибка: %v", "@%s Ein Fehler ist aufgetreten: %v"), nick, err)
		}

		adminLevel := p.getUserAdminLevel(nick, hostmask, channel)
		if adminLevel != 4 { // Only owner (level 4) can delete
			return "" //return fmt.Sprintf("@%s Csak a tulajdonos törölhet emlékeztetőket.", nick)
		}

		_, err = p.db.Exec("DELETE FROM reminders WHERE id = ?", id)
		if err != nil {
			return fmt.Sprintf(ynmPick(nick, "@%s Hiba törlés közben: %v", "@%s Eroare la ștergere: %v", "@%s Error while deleting: %v", "@%s Ошибка при удалении: %v", "@%s Fehler beim Löschen: %v"), nick, err)
		}

		if t, ok := p.timers[id]; ok {
			t.Stop()
			delete(p.timers, id)
		}

		return fmt.Sprintf(ynmPick(nick, "@%s Törölve: %d", "@%s Șters: %d", "@%s Deleted: %d", "@%s Удалено: %d", "@%s Gelöscht: %d"), nick, id)
	}
	return ""
}

func formatDurationPretty(d time.Duration, lang string) string {
	d = d.Round(time.Second)
	seconds := int(d.Seconds())

	if seconds < 60 {
		return fmt.Sprintf(ynmPickLang(lang, "%d másodperc", "%d secunde", "%d seconds", "%d секунд", "%d Sekunden"), seconds)
	}
	minutes := seconds / 60
	seconds = seconds % 60
	if minutes < 60 {
		if seconds == 0 {
			return fmt.Sprintf(ynmPickLang(lang, "%d perc", "%d minute", "%d minutes", "%d минут", "%d Minuten"), minutes)
		}
		return fmt.Sprintf(ynmPickLang(lang, "%d perc %d másodperc", "%d minute %d secunde", "%d minutes %d seconds", "%d минут %d секунд", "%d Minuten %d Sekunden"), minutes, seconds)
	}
	hours := minutes / 60
	minutes = minutes % 60
	if minutes == 0 {
		return fmt.Sprintf(ynmPickLang(lang, "%d óra", "%d ore", "%d hours", "%d часов", "%d Stunden"), hours)
	}
	return fmt.Sprintf(ynmPickLang(lang, "%d óra %d perc", "%d ore %d minute", "%d hours %d minutes", "%d часов %d минут", "%d Stunden %d Minuten"), hours, minutes)
}

func (p *OraPlugin) OnTick() []YnMIrC.Message { return nil }
