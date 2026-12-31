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

func normalizeChannelName(channel string) string {
	return strings.TrimSpace(channel)
}
func (a *AdminDB) EnsureConsoleChannel(name, owner, ownerHostmask string) error {
	_, err := a.GetChannel(name)
	if err == sql.ErrNoRows || err != nil {
		// Itt is 4 paraméter kell!
		err := a.AddChannel(name, owner, ownerHostmask, ownerHostmask)
		if err != nil {
			return fmt.Errorf("nem sikerült létrehozni a ConsoleChannel-t: %v", err)
		}
	}
	return nil
}

func (db *AdminDB) AssignownerIfMissing(channel string, nick string, hostmask string) error {
	channel = normalizeChannelName(channel)
	var currentowner sql.NullString
	err := db.db.QueryRow(`SELECT owner FROM channels WHERE name = ?`, channel).Scan(&currentowner)
	if err != nil {
		if err == sql.ErrNoRows {
			_, err = db.db.Exec(`
				INSERT INTO channels (name, owner, owner_hostmask, created_at)
				VALUES (?, ?, ?, datetime('now'))
			`, channel, nick, hostmask)
			return err
		}
		return err
	}
	if currentowner.Valid && currentowner.String != "" {
		return nil
	}
	_, err = db.db.Exec(`UPDATE channels SET owner = ?, owner_hostmask = ? WHERE name = ?`, nick, hostmask, channel)
	return err
}

func (a *AdminDB) AddChannel(name, owner, hostmask, addedByHost string) error {
	// 1. Tranzakció indítása
	tx, err := a.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback() // Biztonság

	channelName := strings.ToLower(name)

	// 2. Beszúrás a channels táblába
	result, err := tx.Exec(`
        INSERT INTO channels 
        (name, owner, owner_hostmask, auto_op, auto_voice, auto_halfop, created_at) 
        VALUES (?, ?, ?, 0, 0, 0, datetime('now'))
    `, channelName, owner, hostmask)
	if err != nil {
		return err
	}

	_, err = result.LastInsertId()
	if err != nil {
		return err
	}

	// 3. Beszúrás a channel_users táblába
	_, err = tx.Exec(`
        INSERT INTO channel_users 
        (nick, hostmask, channel, role, auto_op, auto_voice, auto_halfop, added_by, added_by_host, created_at)
        VALUES (?, ?, ?, 'owner', 1, 0, 0, 'YnM-Go', ?, datetime('now'))
    `, owner, hostmask, channelName, addedByHost)
	if err != nil {
		return err
	}

	// 4. Beszúrás a channels_modes táblába - alap +nt módokkal
	_, err = tx.Exec(`
        INSERT INTO channel_modes 
        (channel, modes, mode, mode_params, enabled, set_by, set_by_host, created_at, updated_at, active)
        VALUES (?, '+nt', '', ?, 1, ?, ?, datetime('now'), datetime('now'), 1)
    `, channelName, "{}", owner, hostmask) // JSON stringként a {}
	if err != nil {
		return err
	}

	// 5. Beszúrás a channel_bans táblába - üres induláshoz
	// (ha nem akarsz kezdő bant, akkor ezt az INSERT-et kihagyhatod)
	_, err = tx.Exec(`
        INSERT INTO channel_bans 
        (channel, mask, set_by, set_by_host, reason, created_at, expires_at, active)
        VALUES (?, '', ?, ?, 'Initial empty ban record', datetime('now'), NULL, 0)
    `, channelName, owner, hostmask)
	if err != nil {
		return err
	}

	// 6. Tranzakció véglegesítése
	return tx.Commit()
}

func (a *AdminDB) RemoveChannel(channel string) error {
	tx, err := a.db.Begin()
	if err != nil {
		return err
	}

	// Minden esetben próbáljuk meg végrehajtani a rollback-et
	defer func() {
		if err != nil {
			tx.Rollback()
		}
	}()

	// 1. Törlés channel_bans táblából
	_, err = tx.Exec("DELETE FROM channel_bans WHERE LOWER(channel) = LOWER(?)", channel)
	if err != nil {
		return err
	}

	// 2. Törlés channel_modes táblából (itt volt a hiba: channels_modes helyett channel_modes)
	_, err = tx.Exec("DELETE FROM channel_modes WHERE LOWER(channel) = LOWER(?)", channel)
	if err != nil {
		return err
	}

	// 3. Törlés channel_users táblából
	_, err = tx.Exec("DELETE FROM channel_users WHERE LOWER(channel) = LOWER(?)", channel)
	if err != nil {
		return err
	}

	// 4. Törlés channels táblából (utoljára, mert ez a fő rekord)
	_, err = tx.Exec("DELETE FROM channels WHERE LOWER(name) = LOWER(?)", channel)
	if err != nil {
		return err
	}

	// 5. Tranzakció véglegesítése
	return tx.Commit()
}

func (a *AdminDB) GetAllChannels() ([]string, error) {
	rows, err := a.db.Query("SELECT name FROM channels")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var channels []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		channels = append(channels, name)
	}
	return channels, nil
}

// GetUserGlobalRole resolves the global role by host identity.
// The stored hostmask column is a comma-separated list, so an exact
// SQL equality never matched a grouped nick (ML on markus.ynm.hu
// was not seen as owner while Markus was). A nick alone never
// identifies anyone: the caller's host must be in the account's
// hostmask list, or match a wildcard pattern on the same account
// (nick+host). The only nick-only path is the internal placeholder
// hostmask "nick!*@*" used by session/console lookups after the
// caller was already authenticated.
func (a *AdminDB) GetUserGlobalRole(nick, hostmask string) (string, error) {
	normalizedHost := normalizeHostmask(hostmask)
	levels := map[string]int{"owner": 5, "admin": 4, "mod": 3, "operator": 3, "vip": 2, "user": 1}
	best, bestLevel := "", -1
	consider := func(role string) {
		role = strings.ToLower(strings.TrimSpace(role))
		if levels[role] > bestLevel {
			best, bestLevel = role, levels[role]
		}
	}

	// Exact host inside the stored comma-separated list (any nick:
	// grouped nicks like ML share the account host).
	rows, err := a.db.Query(`SELECT hostmask, role FROM users WHERE hostmask LIKE ?`,
		"%"+normalizedHost+"%")
	if err != nil {
		return "", err
	}
	for rows.Next() {
		var hosts, role string
		if err := rows.Scan(&hosts, &role); err != nil {
			rows.Close()
			return "", err
		}
		for _, h := range splitHostmaskList(hosts) {
			if strings.EqualFold(normalizeHostmask(h), normalizedHost) {
				consider(role)
			}
		}
	}
	rows.Close()
	if best != "" {
		return best, nil
	}

	// Wildcard host pattern on the same account (nick+host).
	if r := a.wildcardHostRole(nick, normalizedHost, ""); r != "" {
		return r, nil
	}

	// Internal authenticated-session placeholder only.
	if strings.HasSuffix(hostmask, "!*@*") && nick != "" {
		var role string
		err := a.db.QueryRow(`SELECT role FROM users WHERE LOWER(nick)=LOWER(?) LIMIT 1`, nick).Scan(&role)
		if err == sql.ErrNoRows {
			return "", nil
		}
		if err != nil {
			return "", err
		}
		return strings.ToLower(role), nil
	}
	return "", nil
}

func (a *AdminDB) IsChannelownerByHost(hostmask, channel string) (bool, error) {
	var count int
	err := a.db.QueryRow(`
		SELECT COUNT(*) FROM channel_users
		WHERE LOWER(name) = LOWER(?) AND owner_hostmask = ?
	`, strings.ToLower(channel), hostmask).Scan(&count)
	return count > 0, err
}

func (a *AdminDB) GetUserPermissionInChannelByHost(hostmask, channel string) (string, error) {
	channel = strings.ToLower(channel)
	hostmask = strings.ToLower(hostmask)

	// First check channel ownership
	var isowner bool
	err := a.db.QueryRow(`
        SELECT 1 FROM channels 
        WHERE LOWER(name) = ? AND LOWER(owner_hostmask) = ?`,
		channel, hostmask).Scan(&isowner)
	if err != nil && err != sql.ErrNoRows {
		return "", err
	}
	if isowner {
		return "owner", nil
	}

	var role string
	err = a.db.QueryRow(`
        SELECT ucr.role 
        FROM channel_users  ucr
        JOIN users u ON u.id = ucr.user_id
        JOIN channels c ON c.id = ucr.channel_id
        WHERE LOWER(u.hostmask) = ? AND LOWER(c.name) = ?`,
		hostmask, channel).Scan(&role)

	if err != nil {
		if err == sql.ErrNoRows {
			// Fallback to checking basic channel permissions
			err = a.db.QueryRow(`
                SELECT CASE WHEN LOWER(c.owner_hostmask) = LOWER(?) THEN 'owner' ELSE 'user' END as role
                FROM channels c
                WHERE LOWER(c.name) = ?
                LIMIT 1
            `, hostmask, channel).Scan(&role)

			if err != nil {
				if err == sql.ErrNoRows {
					return "none", nil
				}
				return "", err
			}
			return role, nil
		}
		return "", err
	}
	return role, nil
}
