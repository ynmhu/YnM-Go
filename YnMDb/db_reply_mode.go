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

package YnMDb

import (
	"fmt"

	"git.ynm.hu/markus/YnM-Go/YnMIrC"
)

// NormalizeReplyMode is kept here as a convenience for DB/API callers; the
// canonical values live in YnMIrC so every layer agrees on them.
func NormalizeReplyMode(mode string) string {
	return YnMIrC.NormalizeReplyMode(mode)
}

func ReplyModeOrDefault(mode string) string {
	return YnMIrC.ReplyModeOrDefault(mode)
}

// EnsureReplyModeColumn adds users.reply_mode to databases created before
// the profile reply-mode setting existed. The schema checker also knows
// the column; this is a belt-and-braces path for direct DB users/tests.
func (db *AdminDB) EnsureReplyModeColumn() error {
	if db == nil || db.db == nil {
		return fmt.Errorf("database not available")
	}
	rows, err := db.db.Query(`PRAGMA table_info(users)`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var cid int
		var name, typ string
		var notNull, pk int
		var def interface{}
		if err := rows.Scan(&cid, &name, &typ, &notNull, &def, &pk); err != nil {
			return err
		}
		if name == "reply_mode" {
			return rows.Err()
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	_, err = db.db.Exec(`ALTER TABLE users ADD COLUMN reply_mode TEXT NOT NULL DEFAULT 'private'`)
	return err
}

// GetReplyModeByNick returns the stored mode or the default.
func (db *AdminDB) GetReplyModeByNick(nick string) string {
	if db == nil || db.db == nil || nick == "" {
		return YnMIrC.DefaultReplyMode
	}
	var mode string
	err := db.db.QueryRow(
		`SELECT COALESCE(reply_mode, 'private') FROM users WHERE nick = ? COLLATE NOCASE`,
		nick,
	).Scan(&mode)
	if err != nil {
		return YnMIrC.DefaultReplyMode
	}
	return YnMIrC.ReplyModeOrDefault(mode)
}

// UpdateReplyModeByNick validates and stores the profile reply mode.
func (db *AdminDB) UpdateReplyModeByNick(nick, mode string) error {
	normalized := YnMIrC.NormalizeReplyMode(mode)
	if normalized == "" {
		return fmt.Errorf("invalid reply_mode: %s", mode)
	}
	if db == nil || db.db == nil {
		return fmt.Errorf("database not available")
	}
	if err := db.EnsureReplyModeColumn(); err != nil {
		return err
	}
	result, err := db.db.Exec(
		`UPDATE users SET reply_mode = ?, updated_at = CURRENT_TIMESTAMP WHERE nick = ? COLLATE NOCASE`,
		normalized, nick,
	)
	if err != nil {
		return err
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if rows == 0 {
		return fmt.Errorf("no user found with nick: %s", nick)
	}
	return nil
}
