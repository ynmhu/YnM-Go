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
	"strings"
	"sync"
	"time"

	_ "github.com/mattn/go-sqlite3"
	"git.ynm.hu/markus/YnM-Go/YnMIrC"
)

const (
    MaxMessageLength    = 300
    MaxMessagesPerUser  = 5
)

type SmsPlugin struct {
	bot     *YnMIrC.Client
	db      *sql.DB
	dbMutex sync.RWMutex
}

func NewSmsPlugin(bot *YnMIrC.Client, dbPath string) (*SmsPlugin, error) {
	p := &SmsPlugin{
		bot: bot,
	}
	if err := p.initDB(dbPath); err != nil {
		return nil, err
	}
	return p, nil
}

func (p *SmsPlugin) initDB(dbPath string) error {
    absPath, err := filepath.Abs(dbPath)
    if err != nil {
        return fmt.Errorf("nem sikerült abszolút útvonalat képezni: %w", err)
    }

    dir := filepath.Dir(absPath)

    if err := os.MkdirAll(dir, 0755); err != nil {
        return fmt.Errorf("nem sikerült könyvtárat létrehozni: %w", err)
    }

    db, err := sql.Open("sqlite3", absPath+"?_journal_mode=WAL&_sync=NORMAL&_timeout=5000")
    if err != nil {
        return fmt.Errorf("adatbázis megnyitási hiba: %w", err)
    }
    p.db = db

    _, err = p.db.Exec(`
        CREATE TABLE IF NOT EXISTS sms (
            target TEXT NOT NULL,
            sender TEXT NOT NULL,
            message TEXT NOT NULL,
            timestamp DATETIME NOT NULL
        );
        CREATE INDEX IF NOT EXISTS idx_sms_target ON sms(target);
    `)
    return err
}

func (p *SmsPlugin) HandleMessage(msg YnMIrC.Message) string {
	text := strings.TrimSpace(msg.Text)

	// SMS parancsok kezelése
	if strings.HasPrefix(text, "!sms ") {
		// !sms help parancs
		if text == "!sms help" {
			return ynmPick(msg.Nick, "📧 SMS parancsok: !sms <nick> <üzenet> | !sms list | !sms list detail | !sms clear | !sms help", "📧 Comenzi SMS: !sms <nick> <mesaj> | !sms list | !sms list detail | !sms clear | !sms help", "📧 SMS commands: !sms <nick> <message> | !sms list | !sms list detail | !sms clear | !sms help", "📧 Команды SMS: !sms <nick> <сообщение> | !sms list | !sms list detail | !sms clear | !sms help", "📧 SMS-Befehle: !sms <nick> <message> | !sms list | !sms list detail | !sms clear | !sms help")
		}

		// !sms list parancs
		if text == "!sms list" {
			target := strings.ToLower(msg.Nick)
			count, _ := p.countMessages(target)
			return fmt.Sprintf(ynmPick(msg.Nick, "📧 %d várakozó üzeneted van.", "📧 Ai %d mesaje în așteptare.", "📧 You have %d pending message(s).", "📧 У вас %d ожидающих сообщений.", "📧 Du hast %d ausstehende Nachricht(en)."), count)
		}

		// !sms list detail parancs
		if text == "!sms list detail" {
			target := strings.ToLower(msg.Nick)
			return p.getDetailedMessageList(target, ynmLang(msg.Nick))
		}

		// !sms clear parancs
		if text == "!sms clear" {
			target := strings.ToLower(msg.Nick)
			p.dbMutex.Lock()
			defer p.dbMutex.Unlock()
			
			result, err := p.db.Exec("DELETE FROM sms WHERE target = ?", target)
			if err != nil {
				return ynmPick(msg.Nick, "Hiba az üzenetek törlésekor.", "Eroare la ștergerea mesajelor.", "Error deleting the messages.", "Ошибка при удалении сообщений.", "Fehler beim Löschen der Nachrichten.")
			}
			
			affected, _ := result.RowsAffected()
			return fmt.Sprintf(ynmPick(msg.Nick, "🗑️ %d üzenet törölve.", "🗑️ %d mesaje șterse.", "🗑️ %d message(s) deleted.", "🗑️ Удалено сообщений: %d.", "🗑️ %d Nachricht(en) gelöscht."), affected)
		}

		// !sms <nick> <üzenet> parancs
		parts := strings.SplitN(text, " ", 3)
		if len(parts) < 3 {
			return ynmPick(msg.Nick, "Használat: !sms <nick> <üzenet> vagy !sms help", "Utilizare: !sms <nick> <mesaj> sau !sms help", "Usage: !sms <nick> <message> or !sms help", "Использование: !sms <nick> <сообщение> или !sms help", "Verwendung: !sms <nick> <message> oder !sms help")
		}
		
		target := strings.ToLower(parts[1])
		message := parts[2]
		sender := msg.Nick

		// Üzenet hossz ellenőrzés
		if len(message) > MaxMessageLength {
			return fmt.Sprintf(ynmPick(msg.Nick, "⚠️ Az üzenet túl hosszú! Max %d karakter.", "⚠️ Mesajul este prea lung! Max %d caractere.", "⚠️ The message is too long! Max %d characters.", "⚠️ Сообщение слишком длинное! Макс. %d символов.", "⚠️ Die Nachricht ist zu lang! Max. %d Zeichen."), MaxMessageLength)
		}

		// Felhasználónkénti üzenet limit ellenőrzés
		if count, _ := p.countMessages(target); count >= MaxMessagesPerUser {
			return fmt.Sprintf(ynmPick(msg.Nick, "⚠️ @%s postaládája megtelt! (%d/%d)", "⚠️ Căsuța poștală a lui @%s este plină! (%d/%d)", "⚠️ @%s's mailbox is full! (%d/%d)", "⚠️ Почтовый ящик @%s переполнен! (%d/%d)", "⚠️ Das Postfach von @%s ist voll! (%d/%d)"), parts[1], count, MaxMessagesPerUser)
		}

		if err := p.storeSms(target, sender, message); err != nil {
			return ynmPick(msg.Nick, "Hiba az üzenet mentésekor.", "Eroare la salvarea mesajului.", "Error saving the message.", "Ошибка при сохранении сообщения.", "Fehler beim Speichern der Nachricht.")
		}
		return fmt.Sprintf(ynmPick(msg.Nick, "✉️ Üzenet elmentve @%s számára.", "✉️ Mesaj salvat pentru @%s.", "✉️ Message saved for @%s.", "✉️ Сообщение сохранено для @%s.", "✉️ Nachricht für @%s gespeichert."), parts[1])
	}

	// Ha a címzett ír bármit, küldjük vissza az üzenetet, ha van elmentve
	if msg.Nick != "" && text != "" && !strings.HasPrefix(text, "!") {
		target := strings.ToLower(msg.Nick)

		p.dbMutex.Lock()
		defer p.dbMutex.Unlock()

		rows, err := p.db.Query("SELECT sender, message, timestamp FROM sms WHERE target = ?", target)
		if err != nil {
			return ""
		}
		defer rows.Close()

		var responses []string
		for rows.Next() {
			var sender, message, timestampStr string
			if err := rows.Scan(&sender, &message, &timestampStr); err == nil {
				// Először próbáljuk a TimeFormat konstanssal
				if ts, err := time.Parse(TimeFormat, timestampStr); err == nil {
					timeFormatted := ts.Format(DisplayTimeFormat)
					responses = append(responses, fmt.Sprintf(ynmPick(msg.Nick, "✉️ @%s, @%s üzenetet hagyott: \"%s\" (%s)", "✉️ @%s, @%s ți-a lăsat un mesaj: \"%s\" (%s)", "✉️ @%s, @%s left you a message: \"%s\" (%s)", "✉️ @%s, @%s оставил(а) вам сообщение: \"%s\" (%s)", "✉️ @%s, @%s hat dir eine Nachricht hinterlassen: \"%s\" (%s)"), msg.Nick, sender, message, timeFormatted))
				} else if ts, err := time.Parse(time.RFC3339, timestampStr); err == nil {
					// Ha az nem megy, próbáljuk RFC3339 formátummal
					timeFormatted := ts.Format(DisplayTimeFormat)
					responses = append(responses, fmt.Sprintf(ynmPick(msg.Nick, "✉️ @%s, @%s üzenetet hagyott: \"%s\" (%s)", "✉️ @%s, @%s ți-a lăsat un mesaj: \"%s\" (%s)", "✉️ @%s, @%s left you a message: \"%s\" (%s)", "✉️ @%s, @%s оставил(а) вам сообщение: \"%s\" (%s)", "✉️ @%s, @%s hat dir eine Nachricht hinterlassen: \"%s\" (%s)"), msg.Nick, sender, message, timeFormatted))
				} else {
					// Fallback - időbélyeg nélkül is küldjük el
					responses = append(responses, fmt.Sprintf(ynmPick(msg.Nick, "✉️ @%s, @%s üzenetet hagyott: \"%s\"", "✉️ @%s, @%s ți-a lăsat un mesaj: \"%s\"", "✉️ @%s, @%s left you a message: \"%s\"", "✉️ @%s, @%s оставил(а) вам сообщение: \"%s\"", "✉️ @%s, @%s hat dir eine Nachricht hinterlassen: \"%s\""), msg.Nick, sender, message))
				}
			}
		}

		if len(responses) > 0 {
			// Üzenetek törlése a küldés után
			_, _ = p.db.Exec("DELETE FROM sms WHERE target = ?", target)
			return strings.Join(responses, " | ")
		}
	}

	return ""
}

func (p *SmsPlugin) countMessages(target string) (int, error) {
    p.dbMutex.RLock()
    defer p.dbMutex.RUnlock()
    
    var count int
    err := p.db.QueryRow("SELECT COUNT(*) FROM sms WHERE target = ?", target).Scan(&count)
    return count, err
}

func (p *SmsPlugin) getDetailedMessageList(target, lang string) string {
    p.dbMutex.RLock()
    defer p.dbMutex.RUnlock()
    
    rows, err := p.db.Query("SELECT sender, message, timestamp FROM sms WHERE target = ? ORDER BY timestamp", target)
    if err != nil {
        return ynmPickLang(lang, "Hiba az üzenetek lekérésekor.", "Eroare la preluarea mesajelor.", "Error fetching the messages.", "Ошибка при получении сообщений.", "Fehler beim Abrufen der Nachrichten.")
    }
    defer rows.Close()
    
    var messages []string
    for rows.Next() {
        var sender, message, timestampStr string
        if err := rows.Scan(&sender, &message, &timestampStr); err == nil {
            if ts, err := time.Parse(TimeFormat, timestampStr); err == nil {
                timeFormatted := ts.Format(DisplayTimeFormat)
                preview := message
                if len(preview) > 50 {
                    preview = preview[:50] + "..."
                }
                messages = append(messages, fmt.Sprintf("@%s: \"%s\" (%s)", sender, preview, timeFormatted))
            } else if ts, err := time.Parse(time.RFC3339, timestampStr); err == nil {
                timeFormatted := ts.Format(DisplayTimeFormat)
                preview := message
                if len(preview) > 50 {
                    preview = preview[:50] + "..."
                }
                messages = append(messages, fmt.Sprintf("@%s: \"%s\" (%s)", sender, preview, timeFormatted))
            } else {
                // Fallback - időbélyeg nélkül
                preview := message
                if len(preview) > 50 {
                    preview = preview[:50] + "..."
                }
                messages = append(messages, fmt.Sprintf(ynmPickLang(lang, "@%s: \"%s\" (időbélyeg hiba)", "@%s: \"%s\" (eroare de marcaj temporal)", "@%s: \"%s\" (timestamp error)", "@%s: \"%s\" (ошибка метки времени)", "@%s: \"%s\" (Zeitstempel-Fehler)"), sender, preview))
            }
        }
    }
    
    if len(messages) == 0 {
        return ynmPickLang(lang, "📧 Nincs várakozó üzeneted.", "📧 Nu ai mesaje în așteptare.", "📧 You have no pending messages.", "📧 У вас нет ожидающих сообщений.", "📧 Du hast keine ausstehenden Nachrichten.")
    }
    
    return fmt.Sprintf(ynmPickLang(lang, "📧 Várakozó üzenetek (%d): %s", "📧 Mesaje în așteptare (%d): %s", "📧 Pending messages (%d): %s", "📧 Ожидающие сообщения (%d): %s", "📧 Ausstehende Nachrichten (%d): %s"), len(messages), strings.Join(messages, " | "))
}

func (p *SmsPlugin) storeSms(target, sender, message string) error {
	p.dbMutex.Lock()
	defer p.dbMutex.Unlock()

	_, err := p.db.Exec(
		"INSERT INTO sms (target, sender, message, timestamp) VALUES (?, ?, ?, ?)",
		target, sender, message, time.Now().UTC().Format(time.RFC3339),
	)
	return err
}

func (p *SmsPlugin) Close() error {
	if p.db != nil {
		return p.db.Close()
	}
	return nil
}

func (p *SmsPlugin) OnTick() []YnMIrC.Message {
	return nil
}
