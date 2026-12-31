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

// Per-channel plugin activation (Márkus, 2026-12-30): a plugin only
// answers in channels where it is activated; unknown channels have
// no rows and are therefore inactive. Existing known channels are
// seeded active with the global config state at startup (migration),
// so nothing that worked goes silent. Owner is exempt in dispatch,
// global disable always wins over channel activation.

var channelPluginsEnsured sync.Map

func (a *AdminDB) ensureChannelPlugins() error {
	if a == nil || a.db == nil {
		return fmt.Errorf("database unavailable")
	}
	if _, ok := channelPluginsEnsured.Load(a.db); ok {
		return nil
	}
	if _, err := a.db.Exec(`CREATE TABLE IF NOT EXISTS channel_plugin_states (
		plugin_key TEXT NOT NULL COLLATE NOCASE,
		channel TEXT NOT NULL COLLATE NOCASE,
		is_active INTEGER NOT NULL DEFAULT 0,
		updated_by TEXT,
		updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
		PRIMARY KEY (plugin_key, channel)
	)`); err != nil {
		return err
	}
	channelPluginsEnsured.Store(a.db, true)
	return nil
}

// ChannelPluginActive reports the stored activation; ok=false means
// no row (unknown channel/plugin) which dispatch treats as inactive.
func (a *AdminDB) ChannelPluginActive(pluginKey, channel string) (active bool, ok bool, err error) {
	if err := a.ensureChannelPlugins(); err != nil {
		return false, false, err
	}
	var v int
	err = a.db.QueryRow(`SELECT is_active FROM channel_plugin_states
		WHERE plugin_key=? AND channel=?`,
		strings.ToLower(strings.TrimSpace(pluginKey)),
		strings.ToLower(strings.TrimSpace(channel))).Scan(&v)
	if err == sql.ErrNoRows {
		return false, false, nil
	}
	if err != nil {
		return false, false, err
	}
	return v != 0, true, nil
}

func (a *AdminDB) SetChannelPluginActive(pluginKey, channel string, active bool, updatedBy string) error {
	if err := a.ensureChannelPlugins(); err != nil {
		return err
	}
	v := 0
	if active {
		v = 1
	}
	_, err := a.db.Exec(`INSERT INTO channel_plugin_states
		(plugin_key, channel, is_active, updated_by, updated_at)
		VALUES (?, ?, ?, ?, CURRENT_TIMESTAMP)
		ON CONFLICT(plugin_key, channel) DO UPDATE SET
			is_active=excluded.is_active, updated_by=excluded.updated_by,
			updated_at=CURRENT_TIMESTAMP`,
		strings.ToLower(strings.TrimSpace(pluginKey)),
		strings.ToLower(strings.TrimSpace(channel)), v, updatedBy)
	return err
}

// SeedChannelPlugin inserts the migration default only when no row
// exists yet; panel/owner changes are never overwritten by seeding.
func (a *AdminDB) SeedChannelPlugin(pluginKey, channel string, active bool) error {
	if err := a.ensureChannelPlugins(); err != nil {
		return err
	}
	v := 0
	if active {
		v = 1
	}
	_, err := a.db.Exec(`INSERT OR IGNORE INTO channel_plugin_states
		(plugin_key, channel, is_active, updated_by) VALUES (?, ?, ?, "migration")`,
		strings.ToLower(strings.TrimSpace(pluginKey)),
		strings.ToLower(strings.TrimSpace(channel)), v)
	return err
}

// ChannelPluginStates returns plugin_key -> active for one channel.
func (a *AdminDB) ChannelPluginStates(channel string) (map[string]bool, error) {
	out := map[string]bool{}
	if err := a.ensureChannelPlugins(); err != nil {
		return out, err
	}
	rows, err := a.db.Query(`SELECT plugin_key, is_active FROM channel_plugin_states
		WHERE channel=?`, strings.ToLower(strings.TrimSpace(channel)))
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var k string
		var v int
		if err := rows.Scan(&k, &v); err == nil {
			out[strings.ToLower(k)] = v != 0
		}
	}
	return out, rows.Err()
}
