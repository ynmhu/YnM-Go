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

// Slave plugin default (Márkus, 2026-12-30): a new slave bot /
// new slave room has every plugin OFF for users - no command at
// all, only the owner may use anything. Plugins are switched on
// per room by the owner in the panel
// Rooms/Edit view (channel_plugin_states) or with explicit
// slaves.yaml switches. Slave rooms that already existed when
// this rule was introduced keep working as before: they are
// recorded once, at migration time, in slave_plugin_legacy.
// A slave or room added afterwards has no legacy row and starts
// all-off for users.

var slaveLegacyEnsured sync.Map

func (a *AdminDB) ensureSlaveLegacy() (created bool, err error) {
	if a == nil || a.db == nil {
		return false, fmt.Errorf("database unavailable")
	}
	if _, ok := slaveLegacyEnsured.Load(a.db); ok {
		return false, nil
	}
	var name string
	err = a.db.QueryRow(`SELECT name FROM sqlite_master
		WHERE type='table' AND name='slave_plugin_legacy'`).Scan(&name)
	created = err != nil
	if _, err := a.db.Exec(`CREATE TABLE IF NOT EXISTS slave_plugin_legacy (
		bot_name TEXT NOT NULL COLLATE NOCASE,
		channel TEXT NOT NULL COLLATE NOCASE,
		created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
		PRIMARY KEY (bot_name, channel)
	)`); err != nil {
		return false, err
	}
	slaveLegacyEnsured.Store(a.db, true)
	return created, nil
}

// SeedSlaveLegacy records the slave rooms that exist at migration
// time. It only seeds when the table is first created; later
// calls (restarts, new slaves) never add rows, so new slave rooms
// start all-off. Returns how many rows were seeded.
func (a *AdminDB) SeedSlaveLegacy(pairs [][2]string) (int, error) {
	created, err := a.ensureSlaveLegacy()
	if err != nil || !created {
		return 0, err
	}
	n := 0
	for _, pair := range pairs {
		bot := strings.TrimSpace(pair[0])
		channel := strings.ToLower(strings.TrimSpace(pair[1]))
		if bot == "" || channel == "" {
			continue
		}
		res, err := a.db.Exec(`INSERT OR IGNORE INTO slave_plugin_legacy
			(bot_name, channel) VALUES (?, ?)`, bot, channel)
		if err != nil {
			return n, err
		}
		if rows, _ := res.RowsAffected(); rows > 0 {
			n++
		}
	}
	return n, nil
}

// SlaveLegacyAllowed reports whether this slave room predates the
// all-off default and therefore keeps all plugins allowed
// (explicit switches and global disable still win in dispatch).
func (a *AdminDB) SlaveLegacyAllowed(botName, channel string) bool {
	if _, err := a.ensureSlaveLegacy(); err != nil {
		// DB error must not silence existing rooms.
		return true
	}
	var v int
	err := a.db.QueryRow(`SELECT 1 FROM slave_plugin_legacy
		WHERE bot_name=? AND channel=?`,
		strings.TrimSpace(botName),
		strings.ToLower(strings.TrimSpace(channel))).Scan(&v)
	return err == nil && v == 1
}

// SlaveLegacyPairs lists the recorded legacy slave rooms, for
// migrating them to explicit room plugin activations.
func (a *AdminDB) SlaveLegacyPairs() ([][2]string, error) {
	if _, err := a.ensureSlaveLegacy(); err != nil {
		return nil, err
	}
	rows, err := a.db.Query(`SELECT bot_name, channel FROM slave_plugin_legacy`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out [][2]string
	for rows.Next() {
		var bot, channel string
		if err := rows.Scan(&bot, &channel); err == nil {
			out = append(out, [2]string{bot, channel})
		}
	}
	return out, rows.Err()
}
