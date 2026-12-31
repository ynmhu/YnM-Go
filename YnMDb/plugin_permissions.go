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
	"strings"
	"sync"
)

// Plugin permission levels (Márkus, 2026-12-29): every plugin/module can
// be bound to a minimum role level from the panel. Levels use the common
// scale 0=user, 1=VIP, 2=mod, 3=admin, 4=owner. No row = built-in default.

var pluginPermEnsured sync.Map

func (a *AdminDB) EnsurePluginPermissions() error {
	if a == nil || a.db == nil {
		return fmt.Errorf("database unavailable")
	}
	if _, ok := pluginPermEnsured.Load(a.db); ok {
		return nil
	}
	if _, err := a.db.Exec(`CREATE TABLE IF NOT EXISTS plugin_permissions (
		plugin_key TEXT PRIMARY KEY COLLATE NOCASE,
		min_level INTEGER NOT NULL CHECK (min_level BETWEEN 0 AND 4),
		updated_by TEXT,
		updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
	)`); err != nil {
		return err
	}
	pluginPermEnsured.Store(a.db, true)
	return nil
}

// PluginMinLevel returns the panel-set level for a plugin key
// (e.g. "enable_status"); ok=false means no override.
func (a *AdminDB) PluginMinLevel(pluginKey string) (int, bool, error) {
	if err := a.EnsurePluginPermissions(); err != nil {
		return 0, false, err
	}
	var lvl int
	err := a.db.QueryRow(`SELECT min_level FROM plugin_permissions WHERE plugin_key = ?`,
		strings.ToLower(strings.TrimSpace(pluginKey))).Scan(&lvl)
	if err != nil {
		return 0, false, nil // no row (or unreadable): fall back to default
	}
	return lvl, true, nil
}

func (a *AdminDB) SetPluginMinLevel(pluginKey string, level int, updatedBy string) error {
	if level < 0 || level > 4 {
		return fmt.Errorf("invalid level %d", level)
	}
	if err := a.EnsurePluginPermissions(); err != nil {
		return err
	}
	_, err := a.db.Exec(`INSERT INTO plugin_permissions (plugin_key, min_level, updated_by, updated_at)
		VALUES (?, ?, ?, CURRENT_TIMESTAMP)
		ON CONFLICT(plugin_key) DO UPDATE SET min_level=excluded.min_level,
			updated_by=excluded.updated_by, updated_at=CURRENT_TIMESTAMP`,
		strings.ToLower(strings.TrimSpace(pluginKey)), level, updatedBy)
	return err
}

func (a *AdminDB) PluginMinLevels() (map[string]int, error) {
	out := map[string]int{}
	if err := a.EnsurePluginPermissions(); err != nil {
		return out, err
	}
	rows, err := a.db.Query(`SELECT plugin_key, min_level FROM plugin_permissions`)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var k string
		var lvl int
		if err := rows.Scan(&k, &lvl); err == nil {
			out[strings.ToLower(k)] = lvl
		}
	}
	return out, rows.Err()
}
