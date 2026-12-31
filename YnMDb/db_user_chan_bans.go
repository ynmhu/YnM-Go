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
	"database/sql"
	"time"
)
// AddChannelBan hozzáad egy bant a channelhez
func (a *AdminDB) AddChannelBan(channel, mask, setBy, reason string, expiresAt *time.Time) error {
	_, err := a.db.Exec(`
		INSERT OR REPLACE INTO channel_bans 
		(channel, mask, set_by, reason, expires_at, active)
		VALUES (?, ?, ?, ?, ?, 1)
	`, channel, mask, setBy, reason, expiresAt)
	return err
}

// RemoveChannelBan eltávolít egy bant
func (a *AdminDB) RemoveChannelBan(channel, mask string) error {
	_, err := a.db.Exec(`
		UPDATE channel_bans SET active = 0
		WHERE channel = ? AND mask = ?
	`, channel, mask)
	return err
}

// GetActiveBans visszaadja az aktív banokat
func (a *AdminDB) GetActiveBans(channel string) ([]ChannelBan, error) {
	rows, err := a.db.Query(`
		SELECT id, channel, mask, set_by, reason, created_at, expires_at, active
		FROM channel_bans
		WHERE channel = ? 
			AND active = 1
			AND (expires_at IS NULL OR expires_at > CURRENT_TIMESTAMP)
		ORDER BY created_at DESC
	`, channel)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var bans []ChannelBan
	for rows.Next() {
		var cb ChannelBan
		var reason sql.NullString
		var expiresAt sql.NullTime
		
		if err := rows.Scan(&cb.ID, &cb.Channel, &cb.Mask, &cb.SetBy, &reason, &cb.CreatedAt, &expiresAt, &cb.Active); err != nil {
			return nil, err
		}
		
		if reason.Valid {
			cb.Reason = &reason.String
		}
		if expiresAt.Valid {
			cb.ExpiresAt = &expiresAt.Time
		}
		
		bans = append(bans, cb)
	}
	return bans, nil
}

// GetAllActiveBans visszaadja az összes csatorna aktív banjait,
// csatorna, majd létrehozás ideje szerint rendezve (panel Channels Bans oldal).
func (a *AdminDB) GetAllActiveBans() ([]ChannelBan, error) {
	rows, err := a.db.Query(`
		SELECT id, channel, mask, set_by, reason, created_at, expires_at, active
		FROM channel_bans
		WHERE active = 1
			AND (expires_at IS NULL OR expires_at > CURRENT_TIMESTAMP)
		ORDER BY channel COLLATE NOCASE ASC, created_at DESC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	bans := []ChannelBan{}
	for rows.Next() {
		var cb ChannelBan
		var reason sql.NullString
		var createdAt, expiresAt sql.NullString

		if err := rows.Scan(&cb.ID, &cb.Channel, &cb.Mask, &cb.SetBy, &reason, &createdAt, &expiresAt, &cb.Active); err != nil {
			return nil, err
		}

		if reason.Valid {
			cb.Reason = &reason.String
		}
		cb.CreatedAt = parseBanTime(createdAt.String)
		if expiresAt.Valid && expiresAt.String != "" {
			t := parseBanTime(expiresAt.String)
			cb.ExpiresAt = &t
		}

		bans = append(bans, cb)
	}
	return bans, rows.Err()
}

// parseBanTime a channel_bans DATETIME mezőit alakítja time.Time-má
// (SQLite CURRENT_TIMESTAMP és RFC3339 formátumot is elfogad).
func parseBanTime(s string) time.Time {
	for _, layout := range []string{
		"2006-01-02 15:04:05",
		time.RFC3339,
		"2006-01-02T15:04:05Z",
		"2006-01-02 15:04:05.999999999-07:00",
	} {
		if t, err := time.Parse(layout, s); err == nil {
			return t
		}
	}
	return time.Time{}
}
