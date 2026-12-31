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

package whatsapp

import (
	"database/sql"
	"fmt"
	"log"
	"os"
	"time"

	_ "github.com/mattn/go-sqlite3"
)

// sentStore persists every WhatsApp message the bot sends, so !clear can
// revoke them (delete for everyone) even after a bridge restart.
// WhatsApp only honours revocation for roughly 2.5 days, but rows are kept
// for 7 days and then cleaned up.
type sentStore struct {
	db *sql.DB
}

type sentMessage struct {
	MessageID  string
	GroupJID   string
	Channel    string
	SenderNick string
	Timestamp  time.Time
}

const sentStoreRetention = 7 * 24 * time.Hour

func openSentStore(path string) (*sentStore, error) {
	db, err := sql.Open("sqlite3", path+"?_journal_mode=WAL&_busy_timeout=5000&_synchronous=NORMAL")
	if err != nil {
		return nil, fmt.Errorf("open sent store: %w", err)
	}
	db.SetMaxOpenConns(1)
	_, err = db.Exec(`CREATE TABLE IF NOT EXISTS sent_messages (
		message_id  TEXT NOT NULL,
		group_jid   TEXT NOT NULL,
		channel     TEXT NOT NULL,
		sender_nick TEXT NOT NULL DEFAULT '',
		ts          INTEGER NOT NULL,
		PRIMARY KEY (message_id, group_jid)
	);
	CREATE INDEX IF NOT EXISTS idx_sent_channel_ts ON sent_messages(channel, ts);`)
	if err != nil {
		db.Close()
		return nil, fmt.Errorf("create sent_messages table: %w", err)
	}
	// The store maps message IDs to groups/senders; keep it private.
	_ = os.Chmod(path, 0600)
	return &sentStore{db: db}, nil
}

func (s *sentStore) add(m sentMessage) {
	if s == nil || m.MessageID == "" {
		return
	}
	_, err := s.db.Exec(
		`INSERT OR REPLACE INTO sent_messages (message_id, group_jid, channel, sender_nick, ts)
		 VALUES (?, ?, ?, ?, ?)`,
		m.MessageID, m.GroupJID, m.Channel, m.SenderNick, m.Timestamp.Unix())
	if err != nil {
		log.Printf("sent store: failed to record message: %v", err)
	}
}

// list returns stored bot messages for a channel, newest first. If nick is
// non-empty only messages relayed from that IRC nick are returned. If limit
// > 0 only the newest limit messages are returned.
func (s *sentStore) list(channel, nick string, limit int) ([]sentMessage, error) {
	if s == nil {
		return nil, fmt.Errorf("sent store not available")
	}
	query := `SELECT message_id, group_jid, channel, sender_nick, ts
		FROM sent_messages WHERE channel = ? COLLATE NOCASE`
	args := []interface{}{channel}
	if nick != "" {
		query += ` AND sender_nick = ? COLLATE NOCASE`
		args = append(args, nick)
	}
	query += ` ORDER BY ts DESC`
	if limit > 0 {
		query += ` LIMIT ?`
		args = append(args, limit)
	}
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []sentMessage
	for rows.Next() {
		var m sentMessage
		var ts int64
		if err := rows.Scan(&m.MessageID, &m.GroupJID, &m.Channel, &m.SenderNick, &ts); err != nil {
			return nil, err
		}
		m.Timestamp = time.Unix(ts, 0)
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *sentStore) remove(messageID, groupJID string) {
	if s == nil {
		return
	}
	if _, err := s.db.Exec(`DELETE FROM sent_messages WHERE message_id = ? AND group_jid = ?`,
		messageID, groupJID); err != nil {
		log.Printf("sent store: failed to delete row: %v", err)
	}
}

func (s *sentStore) cleanup() {
	if s == nil {
		return
	}
	cutoff := time.Now().Add(-sentStoreRetention).Unix()
	res, err := s.db.Exec(`DELETE FROM sent_messages WHERE ts < ?`, cutoff)
	if err != nil {
		log.Printf("sent store: cleanup failed: %v", err)
		return
	}
	if n, _ := res.RowsAffected(); n > 0 {
		log.Printf("sent store: cleaned up %d expired rows", n)
	}
}

func (s *sentStore) count() int {
	if s == nil {
		return 0
	}
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM sent_messages`).Scan(&n); err != nil {
		return 0
	}
	return n
}

func (s *sentStore) close() {
	if s != nil && s.db != nil {
		s.db.Close()
	}
}
