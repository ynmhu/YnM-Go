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
	"sync"
)

// Plugin activation + minimum level per server and per room
// (Márkus, 2026-12-31): a plugin is OFF by default everywhere.
// The owner switches it on either for a whole server (every room
// on that network) or for single rooms. A room setting wins over
// the server setting; with the server off, a room can still be
// enabled on its own. The same hierarchy carries the minimum
// level: room > server > global panel level > built-in default,
// so e.g. !dns set to admin in one room stays admin there even
// for a VIP. Legacy channel_plugin_states rows (panel Rooms/Edit
// before this) still count as a room setting when no scoped row
// exists, so nothing that was switched on goes silent.

const (
	PluginScopeServer = "server"
	PluginScopeRoom   = "room"
)

// PluginScopeKeyServer is the scope key of a bot/network:
// "main" for the main bot, the slave bot name for a slave.
func PluginScopeKeyServer(botName string) string {
	botName = strings.ToLower(strings.TrimSpace(botName))
	if botName == "" {
		return "main"
	}
	return botName
}

// PluginScopeKeyRoom is the scope key of one room on one server.
func PluginScopeKeyRoom(botName, channel string) string {
	return PluginScopeKeyServer(botName) + "|" + strings.ToLower(strings.TrimSpace(channel))
}

type PluginScopeState struct {
	Active   *bool `json:"active,omitempty"`
	MinLevel *int  `json:"min_level,omitempty"`
}

var pluginScopesEnsured sync.Map

func (a *AdminDB) ensurePluginScopes() error {
	if a == nil || a.db == nil {
		return fmt.Errorf("database unavailable")
	}
	if _, ok := pluginScopesEnsured.Load(a.db); ok {
		return nil
	}
	if _, err := a.db.Exec(`CREATE TABLE IF NOT EXISTS plugin_scope_states (
		scope_kind TEXT NOT NULL CHECK (scope_kind IN ('server','room')),
		scope_key TEXT NOT NULL COLLATE NOCASE,
		plugin_key TEXT NOT NULL COLLATE NOCASE,
		is_active INTEGER CHECK (is_active IN (0,1)),
		min_level INTEGER CHECK (min_level BETWEEN 0 AND 4),
		updated_by TEXT,
		updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
		PRIMARY KEY (scope_kind, scope_key, plugin_key)
	)`); err != nil {
		return err
	}
	pluginScopesEnsured.Store(a.db, true)
	return nil
}

func (a *AdminDB) pluginScopeRow(kind, key, pluginKey string) (PluginScopeState, bool, error) {
	var st PluginScopeState
	if err := a.ensurePluginScopes(); err != nil {
		return st, false, err
	}
	var active, minLevel sql.NullInt64
	err := a.db.QueryRow(`SELECT is_active, min_level FROM plugin_scope_states
		WHERE scope_kind=? AND scope_key=? AND plugin_key=?`,
		kind, strings.ToLower(strings.TrimSpace(key)),
		strings.ToLower(strings.TrimSpace(pluginKey))).Scan(&active, &minLevel)
	if err == sql.ErrNoRows {
		return st, false, nil
	}
	if err != nil {
		return st, false, err
	}
	if active.Valid {
		v := active.Int64 != 0
		st.Active = &v
	}
	if minLevel.Valid {
		v := int(minLevel.Int64)
		st.MinLevel = &v
	}
	return st, true, nil
}

// PluginScopeActive resolves activation for bot+channel: room
// setting, then server setting, then a legacy Rooms/Edit row,
// then OFF (the default). channel "" resolves the server level
// only (DM to a slave / server-wide question).
func (a *AdminDB) PluginScopeActive(botName, channel, pluginKey string) (bool, error) {
	pluginKey = strings.ToLower(strings.TrimSpace(pluginKey))
	if channel != "" {
		if st, ok, err := a.pluginScopeRow(PluginScopeRoom, PluginScopeKeyRoom(botName, channel), pluginKey); err != nil {
			return false, err
		} else if ok && st.Active != nil {
			return *st.Active, nil
		}
	}
	if st, ok, err := a.pluginScopeRow(PluginScopeServer, PluginScopeKeyServer(botName), pluginKey); err != nil {
		return false, err
	} else if ok && st.Active != nil {
		return *st.Active, nil
	}
	if channel != "" {
		if active, ok, err := a.ChannelPluginActive(pluginKey, channel); err == nil && ok {
			return active, nil
		}
	}
	return false, nil
}

// PluginScopeMinLevel resolves the minimum level override for
// bot+channel: room, then server, then the global panel level.
// ok=false means no override anywhere (built-in default/floor).
func (a *AdminDB) PluginScopeMinLevel(botName, channel, pluginKey string) (int, bool, error) {
	pluginKey = strings.ToLower(strings.TrimSpace(pluginKey))
	if channel != "" {
		if st, ok, err := a.pluginScopeRow(PluginScopeRoom, PluginScopeKeyRoom(botName, channel), pluginKey); err != nil {
			return 0, false, err
		} else if ok && st.MinLevel != nil {
			return *st.MinLevel, true, nil
		}
	}
	if st, ok, err := a.pluginScopeRow(PluginScopeServer, PluginScopeKeyServer(botName), pluginKey); err != nil {
		return 0, false, err
	} else if ok && st.MinLevel != nil {
		return *st.MinLevel, true, nil
	}
	return a.PluginMinLevel(pluginKey)
}

// SetPluginScope writes one scope row. A nil field clears that
// field back to inherit; both nil deletes the row.
func (a *AdminDB) SetPluginScope(kind, key, pluginKey string, active *bool, minLevel *int, updatedBy string) error {
	if kind != PluginScopeServer && kind != PluginScopeRoom {
		return fmt.Errorf("invalid scope kind %q", kind)
	}
	if minLevel != nil && (*minLevel < 0 || *minLevel > 4) {
		return fmt.Errorf("invalid level %d", *minLevel)
	}
	if err := a.ensurePluginScopes(); err != nil {
		return err
	}
	key = strings.ToLower(strings.TrimSpace(key))
	pluginKey = strings.ToLower(strings.TrimSpace(pluginKey))
	if active == nil && minLevel == nil {
		_, err := a.db.Exec(`DELETE FROM plugin_scope_states
			WHERE scope_kind=? AND scope_key=? AND plugin_key=?`, kind, key, pluginKey)
		return err
	}
	var activeVal, minVal interface{}
	if active != nil {
		if *active {
			activeVal = 1
		} else {
			activeVal = 0
		}
	}
	if minLevel != nil {
		minVal = *minLevel
	}
	_, err := a.db.Exec(`INSERT INTO plugin_scope_states
		(scope_kind, scope_key, plugin_key, is_active, min_level, updated_by, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, CURRENT_TIMESTAMP)
		ON CONFLICT(scope_kind, scope_key, plugin_key) DO UPDATE SET
			is_active=excluded.is_active, min_level=excluded.min_level,
			updated_by=excluded.updated_by, updated_at=CURRENT_TIMESTAMP`,
		kind, key, pluginKey, activeVal, minVal, updatedBy)
	return err
}

// PluginScopeStates returns plugin_key -> state for one scope,
// for the panel.
func (a *AdminDB) PluginScopeStates(kind, key string) (map[string]PluginScopeState, error) {
	out := map[string]PluginScopeState{}
	if err := a.ensurePluginScopes(); err != nil {
		return out, err
	}
	rows, err := a.db.Query(`SELECT plugin_key, is_active, min_level FROM plugin_scope_states
		WHERE scope_kind=? AND scope_key=?`, kind, strings.ToLower(strings.TrimSpace(key)))
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var k string
		var active, minLevel sql.NullInt64
		if err := rows.Scan(&k, &active, &minLevel); err != nil {
			continue
		}
		var st PluginScopeState
		if active.Valid {
			v := active.Int64 != 0
			st.Active = &v
		}
		if minLevel.Valid {
			v := int(minLevel.Int64)
			st.MinLevel = &v
		}
		out[strings.ToLower(k)] = st
	}
	return out, rows.Err()
}

// SeedPluginScopeRoomActive records explicit room activations
// (legacy slave rooms) only where no scoped row exists yet, so
// panel changes are never overwritten by seeding.
func (a *AdminDB) SeedPluginScopeRoomActive(botName, channel string, pluginKeys []string) (int, error) {
	if err := a.ensurePluginScopes(); err != nil {
		return 0, err
	}
	n := 0
	for _, key := range pluginKeys {
		res, err := a.db.Exec(`INSERT OR IGNORE INTO plugin_scope_states
			(scope_kind, scope_key, plugin_key, is_active, updated_by)
			VALUES ('room', ?, ?, 1, 'migration')`,
			PluginScopeKeyRoom(botName, channel),
			strings.ToLower(strings.TrimSpace(key)))
		if err != nil {
			return n, err
		}
		if rows, _ := res.RowsAffected(); rows > 0 {
			n++
		}
	}
	return n, nil
}
