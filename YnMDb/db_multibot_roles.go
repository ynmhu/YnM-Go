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
	"fmt"
	"strings"
)

// MultiBotRole is a network-scoped grant. Channel == "" means the role is
// valid in every channel on that one network/bot (server-global), while a
// non-empty Channel limits it to that channel on that network. The existing
// users.role remains the true global role, valid on every network.
type MultiBotRole struct {
	ID        int64  `json:"id"`
	Username  string `json:"username"`
	Hostmask  string `json:"hostmask,omitempty"`
	BotName   string `json:"bot_name"`
	Network   string `json:"network"`
	Channel   string `json:"channel,omitempty"`
	Scope     string `json:"scope"` // server | channel
	Role      string `json:"role"`
	AddedBy   string `json:"added_by,omitempty"`
	CreatedAt string `json:"created_at,omitempty"`
	UpdatedAt string `json:"updated_at,omitempty"`
}

func (a *AdminDB) EnsureMultiBotRoles() error {
	if a == nil || a.db == nil {
		return fmt.Errorf("database unavailable")
	}
	_, err := a.db.Exec(`CREATE TABLE IF NOT EXISTS multibot_roles (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		username TEXT NOT NULL COLLATE NOCASE,
		hostmask TEXT NOT NULL DEFAULT '',
		bot_name TEXT NOT NULL COLLATE NOCASE,
		network TEXT NOT NULL DEFAULT '' COLLATE NOCASE,
		channel TEXT NOT NULL DEFAULT '' COLLATE NOCASE,
		role TEXT NOT NULL,
		added_by TEXT NOT NULL DEFAULT '',
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
		updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
		UNIQUE(username, bot_name, channel)
	);
	CREATE INDEX IF NOT EXISTS idx_multibot_roles_lookup
		ON multibot_roles(username, bot_name, channel);
	CREATE INDEX IF NOT EXISTS idx_multibot_roles_host
		ON multibot_roles(hostmask, bot_name, channel);`)
	return err
}

func normalizeMultiBotRole(r *MultiBotRole) {
	r.Username = strings.TrimSpace(r.Username)
	r.Hostmask = strings.TrimSpace(r.Hostmask)
	if r.Hostmask != "" {
		r.Hostmask = normalizeHostmask(r.Hostmask)
	}
	r.BotName = strings.TrimSpace(r.BotName)
	r.Network = strings.TrimSpace(r.Network)
	r.Channel = strings.ToLower(strings.TrimSpace(r.Channel))
	r.Role = strings.ToLower(strings.TrimSpace(r.Role))
	if r.Channel == "" {
		r.Scope = "server"
	} else {
		r.Scope = "channel"
	}
}

func ValidMultiBotRole(role string) bool {
	switch strings.ToLower(strings.TrimSpace(role)) {
	case "vip", "mod", "admin", "owner":
		return true
	default:
		return false
	}
}

func (a *AdminDB) ListMultiBotRoles() ([]MultiBotRole, error) {
	if err := a.EnsureMultiBotRoles(); err != nil {
		return nil, err
	}
	rows, err := a.db.Query(`SELECT id, username, hostmask, bot_name, network, channel, role, added_by,
		COALESCE(created_at,''), COALESCE(updated_at,'')
		FROM multibot_roles ORDER BY bot_name, channel, username`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []MultiBotRole
	for rows.Next() {
		var r MultiBotRole
		if err := rows.Scan(&r.ID, &r.Username, &r.Hostmask, &r.BotName, &r.Network, &r.Channel, &r.Role, &r.AddedBy, &r.CreatedAt, &r.UpdatedAt); err != nil {
			return nil, err
		}
		normalizeMultiBotRole(&r)
		out = append(out, r)
	}
	return out, rows.Err()
}

func (a *AdminDB) UpsertMultiBotRole(r MultiBotRole) (*MultiBotRole, error) {
	normalizeMultiBotRole(&r)
	if r.Username == "" || r.BotName == "" || !ValidMultiBotRole(r.Role) {
		return nil, fmt.Errorf("username, bot_name and valid role are required")
	}
	if r.Channel != "" && !strings.HasPrefix(r.Channel, "#") && !strings.HasPrefix(r.Channel, "&") {
		return nil, fmt.Errorf("channel must start with #")
	}
	if err := a.EnsureMultiBotRoles(); err != nil {
		return nil, err
	}
	_, err := a.db.Exec(`INSERT INTO multibot_roles
		(username, hostmask, bot_name, network, channel, role, added_by, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, CURRENT_TIMESTAMP)
		ON CONFLICT(username, bot_name, channel) DO UPDATE SET
			hostmask=excluded.hostmask, network=excluded.network, role=excluded.role,
			added_by=excluded.added_by, updated_at=CURRENT_TIMESTAMP`,
		r.Username, r.Hostmask, r.BotName, r.Network, r.Channel, r.Role, r.AddedBy)
	if err != nil {
		return nil, err
	}
	var saved MultiBotRole
	err = a.db.QueryRow(`SELECT id, username, hostmask, bot_name, network, channel, role, added_by,
		COALESCE(created_at,''), COALESCE(updated_at,'') FROM multibot_roles
		WHERE username=? COLLATE NOCASE AND bot_name=? COLLATE NOCASE AND channel=? COLLATE NOCASE`,
		r.Username, r.BotName, r.Channel).Scan(&saved.ID, &saved.Username, &saved.Hostmask, &saved.BotName, &saved.Network, &saved.Channel, &saved.Role, &saved.AddedBy, &saved.CreatedAt, &saved.UpdatedAt)
	if err != nil {
		return nil, err
	}
	normalizeMultiBotRole(&saved)
	return &saved, nil
}

func (a *AdminDB) DeleteMultiBotRole(id int64) (bool, error) {
	if err := a.EnsureMultiBotRoles(); err != nil {
		return false, err
	}
	res, err := a.db.Exec(`DELETE FROM multibot_roles WHERE id=?`, id)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// MultiBotScopedRole returns the highest server-global/channel role for a
// user identity on one bot/network. Username is the authenticated/linked
// account; hostmask additionally matches explicit host grants for that bot.
func (a *AdminDB) MultiBotScopedRole(username, hostmask, botName, channel string) (string, error) {
	if err := a.EnsureMultiBotRoles(); err != nil {
		return "", err
	}
	normalizedHost := ""
	if strings.TrimSpace(hostmask) != "" {
		normalizedHost = normalizeHostmask(hostmask)
	}
	rows, err := a.db.Query(`SELECT role FROM multibot_roles
		WHERE bot_name=? COLLATE NOCASE
		  AND (channel='' OR channel=? COLLATE NOCASE)
		  AND ((? <> '' AND username=? COLLATE NOCASE) OR (? <> '' AND hostmask=? COLLATE NOCASE))`,
		botName, strings.ToLower(strings.TrimSpace(channel)), username, username, normalizedHost, normalizedHost)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	best, bestLevel := "", 0
	levels := map[string]int{"vip": 1, "mod": 2, "operator": 2, "admin": 3, "owner": 4}
	for rows.Next() {
		var role string
		if err := rows.Scan(&role); err != nil {
			return "", err
		}
		role = strings.ToLower(role)
		if levels[role] > bestLevel {
			best, bestLevel = role, levels[role]
		}
	}
	if err := rows.Err(); err != nil {
		return "", err
	}
	return best, nil
}

var _ = sql.ErrNoRows
