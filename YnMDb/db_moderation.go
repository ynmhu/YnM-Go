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
	"strings"
	"sync"
	"time"
)

// Moderation DB layer (Márkus, 2026-12-30): ban sticky/kind columns on
// the existing channel_bans table (panel bans page keeps working),
// exempt/invite/gag lists, per-channel protection settings and the
// warn->kick->ban strike ladder. Own implementation; ideas only from
// classic Eggdrop/Sopel moderation, no copied code.

var moderationSchemaOnce sync.Once
var moderationSchemaErr error

// EnsureModerationSchema creates/extends the moderation tables once.
func (a *AdminDB) EnsureModerationSchema() error {
	moderationSchemaOnce.Do(func() {
		stmts := []string{
			`ALTER TABLE channel_bans ADD COLUMN sticky INTEGER DEFAULT 0`,
			`ALTER TABLE channel_bans ADD COLUMN kind TEXT DEFAULT 'ban'`,
			`CREATE TABLE IF NOT EXISTS channel_mod_lists (
				id INTEGER PRIMARY KEY AUTOINCREMENT,
				channel TEXT NOT NULL COLLATE NOCASE,
				list_type TEXT NOT NULL,
				mask TEXT NOT NULL,
				set_by TEXT NOT NULL DEFAULT '',
				reason TEXT,
				created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
				expires_at DATETIME,
				active BOOLEAN DEFAULT 1,
				UNIQUE(channel, list_type, mask)
			)`,
			`CREATE INDEX IF NOT EXISTS idx_mod_lists_channel ON channel_mod_lists(channel, list_type, active)`,
			`CREATE TABLE IF NOT EXISTS channel_protection_settings (
				channel TEXT PRIMARY KEY COLLATE NOCASE,
				flood_enabled INTEGER DEFAULT 0,
				flood_count INTEGER DEFAULT 6,
				flood_seconds INTEGER DEFAULT 10,
				repeat_enabled INTEGER DEFAULT 0,
				repeat_count INTEGER DEFAULT 4,
				joinflood_enabled INTEGER DEFAULT 0,
				joinflood_count INTEGER DEFAULT 6,
				joinflood_seconds INTEGER DEFAULT 30,
				nickflood_enabled INTEGER DEFAULT 0,
				nickflood_count INTEGER DEFAULT 4,
				badword_enabled INTEGER DEFAULT 0,
				badwords TEXT DEFAULT '',
				antipub_enabled INTEGER DEFAULT 0,
				caps_enabled INTEGER DEFAULT 0,
				caps_percent INTEGER DEFAULT 80,
				clone_enabled INTEGER DEFAULT 0,
				clone_count INTEGER DEFAULT 4,
				badnick_enabled INTEGER DEFAULT 0,
				badnick_patterns TEXT DEFAULT '',
				badhost_patterns TEXT DEFAULT '',
				ban_minutes INTEGER DEFAULT 60,
				updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
			)`,
			`CREATE TABLE IF NOT EXISTS moderation_strikes (
				channel TEXT NOT NULL COLLATE NOCASE,
				hostmask TEXT NOT NULL,
				nick TEXT DEFAULT '',
				count INTEGER DEFAULT 0,
				last_reason TEXT DEFAULT '',
				updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
				PRIMARY KEY(channel, hostmask)
			)`,
		}
		for _, s := range stmts {
			if _, err := a.db.Exec(s); err != nil {
				// ALTER ... ADD COLUMN fails when the column already
				// exists; that is fine, anything else is reported.
				if strings.Contains(err.Error(), "duplicate column") {
					continue
				}
				moderationSchemaErr = err
				return
			}
		}
	})
	return moderationSchemaErr
}

// ModBan is a channel_bans row with moderation fields.
type ModBan struct {
	ID        int
	Channel   string
	Mask      string
	SetBy     string
	Reason    string
	CreatedAt time.Time
	ExpiresAt *time.Time
	Sticky    bool
	Kind      string
}

// AddModBan inserts or reactivates a ban with sticky/kind support.
func (a *AdminDB) AddModBan(channel, mask, setBy, reason string, expiresAt *time.Time, sticky bool, kind string) (int64, error) {
	if err := a.EnsureModerationSchema(); err != nil {
		return 0, err
	}
	if kind == "" {
		kind = "ban"
	}
	stickyInt := 0
	if sticky {
		stickyInt = 1
	}
	res, err := a.db.Exec(`
		INSERT INTO channel_bans (channel, mask, set_by, reason, expires_at, active, sticky, kind)
		VALUES (?, ?, ?, ?, ?, 1, ?, ?)
		ON CONFLICT(channel, mask) DO UPDATE SET
			set_by=excluded.set_by, reason=excluded.reason,
			expires_at=excluded.expires_at, active=1,
			sticky=excluded.sticky, kind=excluded.kind,
			created_at=CURRENT_TIMESTAMP
	`, channel, mask, setBy, reason, expiresAt, stickyInt, kind)
	if err != nil {
		return 0, err
	}
	id, _ := res.LastInsertId()
	if id == 0 {
		_ = a.db.QueryRow(`SELECT id FROM channel_bans WHERE channel=? AND mask=?`, channel, mask).Scan(&id)
	}
	return id, nil
}

func scanModBans(rows *sql.Rows) ([]ModBan, error) {
	defer rows.Close()
	out := []ModBan{}
	for rows.Next() {
		var b ModBan
		var reason, created, expires sql.NullString
		var sticky sql.NullInt64
		var kind sql.NullString
		if err := rows.Scan(&b.ID, &b.Channel, &b.Mask, &b.SetBy, &reason, &created, &expires, &sticky, &kind); err != nil {
			return nil, err
		}
		b.Reason = reason.String
		b.CreatedAt = parseBanTime(created.String)
		if expires.Valid && expires.String != "" {
			t := parseBanTime(expires.String)
			b.ExpiresAt = &t
		}
		b.Sticky = sticky.Int64 != 0
		b.Kind = kind.String
		if b.Kind == "" {
			b.Kind = "ban"
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

const modBanCols = `id, channel, mask, set_by, reason, created_at, expires_at, COALESCE(sticky,0), COALESCE(kind,'ban')`

// ListModBans returns active, unexpired bans of a channel; search
// filters mask/reason/set_by when non-empty.
func (a *AdminDB) ListModBans(channel, search string, limit int) ([]ModBan, error) {
	if err := a.EnsureModerationSchema(); err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	q := `SELECT ` + modBanCols + ` FROM channel_bans
		WHERE channel=? AND active=1 AND (expires_at IS NULL OR expires_at > CURRENT_TIMESTAMP)`
	args := []interface{}{channel}
	if s := strings.TrimSpace(search); s != "" {
		q += ` AND (mask LIKE ? OR reason LIKE ? OR set_by LIKE ?)`
		like := "%" + s + "%"
		args = append(args, like, like, like)
	}
	q += ` ORDER BY id DESC LIMIT ?`
	args = append(args, limit)
	rows, err := a.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	return scanModBans(rows)
}

// GetModBanByID returns one ban row (any state) by ID.
func (a *AdminDB) GetModBanByID(id int) (*ModBan, error) {
	if err := a.EnsureModerationSchema(); err != nil {
		return nil, err
	}
	rows, err := a.db.Query(`SELECT `+modBanCols+` FROM channel_bans WHERE id=?`, id)
	if err != nil {
		return nil, err
	}
	bans, err := scanModBans(rows)
	if err != nil || len(bans) == 0 {
		return nil, err
	}
	return &bans[0], nil
}

// FindActiveBan returns the active ban for an exact mask, if any.
func (a *AdminDB) FindActiveBan(channel, mask string) (*ModBan, error) {
	if err := a.EnsureModerationSchema(); err != nil {
		return nil, err
	}
	rows, err := a.db.Query(`SELECT `+modBanCols+` FROM channel_bans
		WHERE channel=? AND mask=? AND active=1
		AND (expires_at IS NULL OR expires_at > CURRENT_TIMESTAMP)`, channel, mask)
	if err != nil {
		return nil, err
	}
	bans, err := scanModBans(rows)
	if err != nil || len(bans) == 0 {
		return nil, err
	}
	return &bans[0], nil
}

// DeactivateBan marks a ban inactive (unban/expiry).
func (a *AdminDB) DeactivateBan(channel, mask string) error {
	if err := a.EnsureModerationSchema(); err != nil {
		return err
	}
	_, err := a.db.Exec(`UPDATE channel_bans SET active=0 WHERE channel=? AND mask=?`, channel, mask)
	return err
}

// ExpiredBans returns active bans whose expiry passed (for auto-unban).
func (a *AdminDB) ExpiredBans() ([]ModBan, error) {
	if err := a.EnsureModerationSchema(); err != nil {
		return nil, err
	}
	rows, err := a.db.Query(`SELECT ` + modBanCols + ` FROM channel_bans
		WHERE active=1 AND expires_at IS NOT NULL AND expires_at <= CURRENT_TIMESTAMP
		ORDER BY expires_at ASC LIMIT 100`)
	if err != nil {
		return nil, err
	}
	return scanModBans(rows)
}

// ModListEntry is an exempt/invite/gag list row.
type ModListEntry struct {
	ID        int
	Channel   string
	ListType  string
	Mask      string
	SetBy     string
	Reason    string
	ExpiresAt *time.Time
}

// AddModListEntry inserts/reactivates an exempt/invite/gag entry.
func (a *AdminDB) AddModListEntry(channel, listType, mask, setBy, reason string, expiresAt *time.Time) error {
	if err := a.EnsureModerationSchema(); err != nil {
		return err
	}
	_, err := a.db.Exec(`
		INSERT INTO channel_mod_lists (channel, list_type, mask, set_by, reason, expires_at, active)
		VALUES (?, ?, ?, ?, ?, ?, 1)
		ON CONFLICT(channel, list_type, mask) DO UPDATE SET
			set_by=excluded.set_by, reason=excluded.reason,
			expires_at=excluded.expires_at, active=1,
			created_at=CURRENT_TIMESTAMP
	`, channel, listType, mask, setBy, reason, expiresAt)
	return err
}

// RemoveModListEntry deactivates an exempt/invite/gag entry.
func (a *AdminDB) RemoveModListEntry(channel, listType, mask string) error {
	if err := a.EnsureModerationSchema(); err != nil {
		return err
	}
	_, err := a.db.Exec(`UPDATE channel_mod_lists SET active=0
		WHERE channel=? AND list_type=? AND mask=?`, channel, listType, mask)
	return err
}

// ListModListEntries returns active entries of one list type.
func (a *AdminDB) ListModListEntries(channel, listType string) ([]ModListEntry, error) {
	if err := a.EnsureModerationSchema(); err != nil {
		return nil, err
	}
	rows, err := a.db.Query(`
		SELECT id, channel, list_type, mask, set_by, COALESCE(reason,''), expires_at
		FROM channel_mod_lists
		WHERE channel=? AND list_type=? AND active=1
		AND (expires_at IS NULL OR expires_at > CURRENT_TIMESTAMP)
		ORDER BY id DESC LIMIT 100`, channel, listType)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ModListEntry{}
	for rows.Next() {
		var e ModListEntry
		var expires sql.NullString
		if err := rows.Scan(&e.ID, &e.Channel, &e.ListType, &e.Mask, &e.SetBy, &e.Reason, &expires); err != nil {
			return nil, err
		}
		if expires.Valid && expires.String != "" {
			t := parseBanTime(expires.String)
			e.ExpiresAt = &t
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// ExpiredModListEntries returns expired gag entries (auto-ungag).
// Exempt/invite expiry only deactivates silently in the same pass.
func (a *AdminDB) ExpiredModListEntries() ([]ModListEntry, error) {
	if err := a.EnsureModerationSchema(); err != nil {
		return nil, err
	}
	rows, err := a.db.Query(`
		SELECT id, channel, list_type, mask, set_by, COALESCE(reason,''), expires_at
		FROM channel_mod_lists
		WHERE active=1 AND expires_at IS NOT NULL AND expires_at <= CURRENT_TIMESTAMP
		ORDER BY expires_at ASC LIMIT 100`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ModListEntry{}
	for rows.Next() {
		var e ModListEntry
		var expires sql.NullString
		if err := rows.Scan(&e.ID, &e.Channel, &e.ListType, &e.Mask, &e.SetBy, &e.Reason, &expires); err != nil {
			return nil, err
		}
		if expires.Valid && expires.String != "" {
			t := parseBanTime(expires.String)
			e.ExpiresAt = &t
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// ProtectionSettings is one channel's protection configuration.
// A missing row means everything off (cautious default).
type ProtectionSettings struct {
	Channel          string `json:"channel"`
	FloodEnabled     bool   `json:"flood_enabled"`
	FloodCount       int    `json:"flood_count"`
	FloodSeconds     int    `json:"flood_seconds"`
	RepeatEnabled    bool   `json:"repeat_enabled"`
	RepeatCount      int    `json:"repeat_count"`
	JoinFloodEnabled bool   `json:"joinflood_enabled"`
	JoinFloodCount   int    `json:"joinflood_count"`
	JoinFloodSeconds int    `json:"joinflood_seconds"`
	NickFloodEnabled bool   `json:"nickflood_enabled"`
	NickFloodCount   int    `json:"nickflood_count"`
	BadwordEnabled   bool   `json:"badword_enabled"`
	Badwords         string `json:"badwords"`
	AntipubEnabled   bool   `json:"antipub_enabled"`
	CapsEnabled      bool   `json:"caps_enabled"`
	CapsPercent      int    `json:"caps_percent"`
	CloneEnabled     bool   `json:"clone_enabled"`
	CloneCount       int    `json:"clone_count"`
	BadnickEnabled   bool   `json:"badnick_enabled"`
	BadnickPatterns  string `json:"badnick_patterns"`
	BadhostPatterns  string `json:"badhost_patterns"`
	BanMinutes       int    `json:"ban_minutes"`
}

// DefaultProtectionSettings returns cautious defaults (all off).
func DefaultProtectionSettings(channel string) ProtectionSettings {
	return ProtectionSettings{
		Channel: channel, FloodCount: 6, FloodSeconds: 10,
		RepeatCount: 4, JoinFloodCount: 6, JoinFloodSeconds: 30,
		NickFloodCount: 4, CapsPercent: 80, CloneCount: 4, BanMinutes: 60,
	}
}

// AnyEnabled reports whether any protection is on.
func (s ProtectionSettings) AnyEnabled() bool {
	return s.FloodEnabled || s.RepeatEnabled || s.JoinFloodEnabled ||
		s.NickFloodEnabled || s.BadwordEnabled || s.AntipubEnabled ||
		s.CapsEnabled || s.CloneEnabled || s.BadnickEnabled
}

// GetProtectionSettings loads a channel's settings (defaults if none).
func (a *AdminDB) GetProtectionSettings(channel string) (ProtectionSettings, error) {
	s := DefaultProtectionSettings(channel)
	if err := a.EnsureModerationSchema(); err != nil {
		return s, err
	}
	var flood, repeat, joinf, nickf, badword, antipub, caps, clone, badnick int
	err := a.db.QueryRow(`
		SELECT flood_enabled, flood_count, flood_seconds,
			repeat_enabled, repeat_count,
			joinflood_enabled, joinflood_count, joinflood_seconds,
			nickflood_enabled, nickflood_count,
			badword_enabled, COALESCE(badwords,''),
			antipub_enabled, caps_enabled, caps_percent,
			clone_enabled, clone_count,
			badnick_enabled, COALESCE(badnick_patterns,''), COALESCE(badhost_patterns,''),
			ban_minutes
		FROM channel_protection_settings WHERE channel=?`, channel).Scan(
		&flood, &s.FloodCount, &s.FloodSeconds,
		&repeat, &s.RepeatCount,
		&joinf, &s.JoinFloodCount, &s.JoinFloodSeconds,
		&nickf, &s.NickFloodCount,
		&badword, &s.Badwords,
		&antipub, &caps, &s.CapsPercent,
		&clone, &s.CloneCount,
		&badnick, &s.BadnickPatterns, &s.BadhostPatterns,
		&s.BanMinutes)
	if err == sql.ErrNoRows {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	s.FloodEnabled = flood != 0
	s.RepeatEnabled = repeat != 0
	s.JoinFloodEnabled = joinf != 0
	s.NickFloodEnabled = nickf != 0
	s.BadwordEnabled = badword != 0
	s.AntipubEnabled = antipub != 0
	s.CapsEnabled = caps != 0
	s.CloneEnabled = clone != 0
	s.BadnickEnabled = badnick != 0
	return s, nil
}

// SaveProtectionSettings upserts a channel's settings with clamping.
func (a *AdminDB) SaveProtectionSettings(s ProtectionSettings) error {
	if err := a.EnsureModerationSchema(); err != nil {
		return err
	}
	clamp := func(v, min, max, def int) int {
		if v <= 0 {
			return def
		}
		if v < min {
			return min
		}
		if v > max {
			return max
		}
		return v
	}
	s.FloodCount = clamp(s.FloodCount, 3, 50, 6)
	s.FloodSeconds = clamp(s.FloodSeconds, 3, 300, 10)
	s.RepeatCount = clamp(s.RepeatCount, 2, 20, 4)
	s.JoinFloodCount = clamp(s.JoinFloodCount, 3, 50, 6)
	s.JoinFloodSeconds = clamp(s.JoinFloodSeconds, 5, 600, 30)
	s.NickFloodCount = clamp(s.NickFloodCount, 2, 20, 4)
	s.CapsPercent = clamp(s.CapsPercent, 50, 100, 80)
	s.CloneCount = clamp(s.CloneCount, 2, 20, 4)
	s.BanMinutes = clamp(s.BanMinutes, 5, 10080, 60)
	b := func(v bool) int {
		if v {
			return 1
		}
		return 0
	}
	_, err := a.db.Exec(`
		INSERT INTO channel_protection_settings (
			channel, flood_enabled, flood_count, flood_seconds,
			repeat_enabled, repeat_count,
			joinflood_enabled, joinflood_count, joinflood_seconds,
			nickflood_enabled, nickflood_count,
			badword_enabled, badwords, antipub_enabled,
			caps_enabled, caps_percent, clone_enabled, clone_count,
			badnick_enabled, badnick_patterns, badhost_patterns,
			ban_minutes, updated_at)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,CURRENT_TIMESTAMP)
		ON CONFLICT(channel) DO UPDATE SET
			flood_enabled=excluded.flood_enabled, flood_count=excluded.flood_count,
			flood_seconds=excluded.flood_seconds,
			repeat_enabled=excluded.repeat_enabled, repeat_count=excluded.repeat_count,
			joinflood_enabled=excluded.joinflood_enabled,
			joinflood_count=excluded.joinflood_count,
			joinflood_seconds=excluded.joinflood_seconds,
			nickflood_enabled=excluded.nickflood_enabled,
			nickflood_count=excluded.nickflood_count,
			badword_enabled=excluded.badword_enabled, badwords=excluded.badwords,
			antipub_enabled=excluded.antipub_enabled,
			caps_enabled=excluded.caps_enabled, caps_percent=excluded.caps_percent,
			clone_enabled=excluded.clone_enabled, clone_count=excluded.clone_count,
			badnick_enabled=excluded.badnick_enabled,
			badnick_patterns=excluded.badnick_patterns,
			badhost_patterns=excluded.badhost_patterns,
			ban_minutes=excluded.ban_minutes, updated_at=CURRENT_TIMESTAMP
	`, s.Channel, b(s.FloodEnabled), s.FloodCount, s.FloodSeconds,
		b(s.RepeatEnabled), s.RepeatCount,
		b(s.JoinFloodEnabled), s.JoinFloodCount, s.JoinFloodSeconds,
		b(s.NickFloodEnabled), s.NickFloodCount,
		b(s.BadwordEnabled), s.Badwords, b(s.AntipubEnabled),
		b(s.CapsEnabled), s.CapsPercent, b(s.CloneEnabled), s.CloneCount,
		b(s.BadnickEnabled), s.BadnickPatterns, s.BadhostPatterns,
		s.BanMinutes)
	return err
}

// AddStrike increments the warn ladder for a hostmask in a channel.
// Strikes older than 24h decay to zero first. Returns the new count.
func (a *AdminDB) AddStrike(channel, hostmask, nick, reason string) (int, error) {
	if err := a.EnsureModerationSchema(); err != nil {
		return 0, err
	}
	var count int
	var updated sql.NullString
	err := a.db.QueryRow(`SELECT count, updated_at FROM moderation_strikes
		WHERE channel=? AND hostmask=?`, channel, hostmask).Scan(&count, &updated)
	if err != nil && err != sql.ErrNoRows {
		return 0, err
	}
	if updated.Valid {
		if t := parseBanTime(updated.String); !t.IsZero() && time.Since(t) > 24*time.Hour {
			count = 0
		}
	}
	count++
	_, err = a.db.Exec(`
		INSERT INTO moderation_strikes (channel, hostmask, nick, count, last_reason, updated_at)
		VALUES (?, ?, ?, ?, ?, CURRENT_TIMESTAMP)
		ON CONFLICT(channel, hostmask) DO UPDATE SET
			nick=excluded.nick, count=excluded.count,
			last_reason=excluded.last_reason, updated_at=CURRENT_TIMESTAMP
	`, channel, hostmask, nick, count, reason)
	return count, err
}

// ResetStrikes clears the ladder (e.g. after a ban was served).
func (a *AdminDB) ResetStrikes(channel, hostmask string) error {
	if err := a.EnsureModerationSchema(); err != nil {
		return err
	}
	_, err := a.db.Exec(`DELETE FROM moderation_strikes WHERE channel=? AND hostmask=?`, channel, hostmask)
	return err
}
