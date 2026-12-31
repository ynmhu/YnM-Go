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
	"git.ynm.hu/markus/YnM-Go/YnMModule"
	"strings"
)

type UserRoleWithModes struct {
	Role       string
	AutoOp     bool
	AutoVoice  bool
	AutoHalfop bool
}

// normalizeHostmask helper függvény
func normalizeHostmask(hostmask string) string {
	if strings.Contains(hostmask, "@") {
		parts := strings.Split(hostmask, "@")
		if len(parts) == 2 {
			return "*!*@" + parts[1]
		}
	}
	if strings.HasPrefix(hostmask, "*!*@") {
		return hostmask
	}
	return "*!*@" + hostmask
}

// globMatchHost is a case-insensitive * / ? glob match for hostmasks.
func globMatchHost(pattern, value string) bool {
	pattern = strings.ToLower(pattern)
	value = strings.ToLower(value)
	px, vx, starP, starV := 0, 0, -1, -1
	for vx < len(value) {
		if px < len(pattern) && (pattern[px] == '?' || pattern[px] == value[vx]) {
			px++
			vx++
		} else if px < len(pattern) && pattern[px] == '*' {
			starP = px
			starV = vx
			px++
		} else if starP >= 0 {
			px = starP + 1
			starV++
			vx = starV
		} else {
			return false
		}
	}
	for px < len(pattern) && pattern[px] == '*' {
		px++
	}
	return px == len(pattern)
}

// wildcardHostRole finds a role whose stored hostmask list contains
// a wildcard pattern (e.g. *!*@*.ynm.hu) matching the caller's
// host. Nick must also match the account, so a broad wildcard does
// not hand the role to every other user under the same domain.
func (a *AdminDB) wildcardHostRole(nick, normalizedHost, channel string) string {
	if nick == "" {
		return ""
	}
	queries := []struct {
		q    string
		args []interface{}
	}{
		{`SELECT hostmask, role FROM users WHERE nick = ? COLLATE NOCASE`, []interface{}{nick}},
	}
	if channel != "" {
		queries = append(queries, struct {
			q    string
			args []interface{}
		}{`SELECT hostmask, role FROM channel_users WHERE nick = ? COLLATE NOCASE AND LOWER(channel) = LOWER(?)`, []interface{}{nick, channel}})
	}
	best := ""
	bestLevel := -1
	levels := map[string]int{"owner": 5, "admin": 4, "mod": 3, "operator": 3, "vip": 2, "user": 1}
	for _, query := range queries {
		rows, err := a.db.Query(query.q, query.args...)
		if err != nil {
			continue
		}
		for rows.Next() {
			var hosts, role string
			if err := rows.Scan(&hosts, &role); err != nil {
				continue
			}
			for _, h := range splitHostmaskList(hosts) {
				h = normalizeHostmask(h)
				if !strings.Contains(h, "*") && !strings.Contains(h, "?") {
					continue
				}
				// The canonical *!*@ prefix alone is not a wildcard host.
				hostPart := strings.TrimPrefix(h, "*!*@")
				if !strings.ContainsAny(hostPart, "*?") {
					continue
				}
				if globMatchHost(h, normalizedHost) && levels[strings.ToLower(role)] > bestLevel {
					best = strings.ToLower(role)
					bestLevel = levels[best]
				}
			}
		}
		rows.Close()
	}
	return best
}

func (a *AdminDB) GetUserRoleInChannel(nick, hostmask, channel string) (string, error) {

	normalizedHost := normalizeHostmask(hostmask)

	// ========== SZERVER HOSTMASKEK KISZŰRÉSE ==========
	if YnMModule.IsServerHostmask(normalizedHost) {
		return "", nil
	}

	if YnMModule.ShouldDebugForHostmask(normalizedHost) {
	}

	var roles []string

	// ========== 1. GLOBÁLIS ROLE (users tábla) ==========
	queryGlobal := `
        SELECT role
        FROM users
        WHERE hostmask = ? 
           OR hostmask LIKE ? 
           OR hostmask LIKE ?
           OR hostmask LIKE ?
        LIMIT 1`

	pattern1 := normalizedHost + ",%"
	pattern2 := "%," + normalizedHost
	pattern3 := "%," + normalizedHost + ",%"

	var globalRole string
	err := a.db.QueryRow(queryGlobal, normalizedHost,
		pattern1, pattern2, pattern3).Scan(&globalRole)

	if err == nil && globalRole != "" {
		roles = append(roles, strings.ToLower(globalRole))
		if YnMModule.ShouldDebugForHostmask(normalizedHost) {
		}
	} else if err == sql.ErrNoRows {
		if YnMModule.ShouldDebugForHostmask(normalizedHost) {
		}
	} else if err != nil {
	}

	// ========== 2. LOKÁLIS ROLE (channel_users tábla) ==========
	var localRole string

	if channel != "" {
		// CSAK EGY CSATORNÁBAN keresünk
		queryChannel := `
            SELECT role
            FROM channel_users
            WHERE LOWER(channel) = LOWER(?)
              AND (hostmask = ? 
                   OR hostmask LIKE ? 
                   OR hostmask LIKE ? 
                   OR hostmask LIKE ?)
            LIMIT 1`

		err := a.db.QueryRow(queryChannel, channel, normalizedHost,
			pattern1, pattern2, pattern3).Scan(&localRole)

		if err == nil && localRole != "" {
			roles = append(roles, strings.ToLower(localRole))
			if YnMModule.ShouldDebugForHostmask(normalizedHost) {
			}
		} else if err == sql.ErrNoRows {
			if YnMModule.ShouldDebugForHostmask(normalizedHost) {
			}
		}
	} else {
		// ÜRES CSATORNA -> ÖSSZES CSATORNÁBÓL keresünk a LEGMAGASABBAT
		queryAllChannels := `
            SELECT role
            FROM channel_users
            WHERE hostmask = ? 
               OR hostmask LIKE ? 
               OR hostmask LIKE ?
               OR hostmask LIKE ?
            ORDER BY CASE role 
                WHEN 'owner' THEN 5
                WHEN 'admin' THEN 4
                WHEN 'mod' THEN 3
                WHEN 'operator' THEN 3
                WHEN 'vip' THEN 2
                ELSE 1
            END DESC
            LIMIT 1`

		err := a.db.QueryRow(queryAllChannels, normalizedHost,
			pattern1, pattern2, pattern3).Scan(&localRole)

		if err == nil && localRole != "" {
			roles = append(roles, strings.ToLower(localRole))
			if YnMModule.ShouldDebugForHostmask(normalizedHost) {
			}
		} else if err == sql.ErrNoRows {
			if YnMModule.ShouldDebugForHostmask(normalizedHost) {
			}
		}
	}

	// ========== 2b. WILDCARD HOST (pl. *!*@*.ynm.hu, nick+host) ==========
	if len(roles) == 0 {
		if r := a.wildcardHostRole(nick, normalizedHost, channel); r != "" {
			roles = append(roles, r)
		}
	}

	// ========== 3. LEGMAGASABB ROLE KIVÁLASZTÁSA ==========
	if YnMModule.ShouldDebugForHostmask(normalizedHost) {
	}

	if len(roles) == 0 {
		if YnMModule.ShouldDebugForHostmask(normalizedHost) {
		}
		return "", nil
	}

	// Role hierarchia
	roleHierarchy := map[string]int{
		"owner": 5,
		"admin": 4,
		"mod":   3,
		"operator": 3,
		"vip":   2,
		"user":  1,
		"":      0,
	}

	highestRole := ""
	highestLevel := -1

	for _, role := range roles {
		level, exists := roleHierarchy[strings.ToLower(role)]
		if !exists {
			continue
		}

		if level > highestLevel {
			highestLevel = level
			highestRole = role
		}
	}

	if highestRole == "" {
		return "", nil
	}

	if YnMModule.ShouldDebugForHostmask(normalizedHost) {
	}

	return highestRole, nil
}

func (a *AdminDB) GetUserRoleWithModes(nick, hostmask, channel string) (*UserRoleWithModes, error) {
	// 1. Először role lekérdezése (a meglévő logikával)
	role, err := a.GetUserRoleInChannel(nick, hostmask, channel)
	if err != nil || role == "" {
		return nil, err
	}

	// 2. Auto mode-ok lekérdezése
	simplifiedHostmask := YnMModule.SimplifyHostmask(hostmask)

	query := `SELECT auto_op, auto_voice, auto_halfop 
              FROM channel_users 
              WHERE hostmask = ? AND channel = ? 
              LIMIT 1`

	var autoOp, autoVoice, autoHalfop int
	err = a.db.QueryRow(query, simplifiedHostmask, channel).Scan(
		&autoOp, &autoVoice, &autoHalfop)

	// Ha nincs rekord, akkor false-ok
	if err != nil {
		autoOp, autoVoice, autoHalfop = 0, 0, 0
	}

	return &UserRoleWithModes{
		Role:       role,
		AutoOp:     autoOp == 1,
		AutoVoice:  autoVoice == 1,
		AutoHalfop: autoHalfop == 1,
	}, nil
}
func (a *AdminDB) GetUserPermissionInChannel(nick, channel string) (string, error) {
	query := `
		SELECT CASE WHEN owner = ? THEN 'owner' ELSE 'user' END as role
		FROM channels
		WHERE LOWER(name) = LOWER(?)
		LIMIT 1
	`
	var role string
	err := a.db.QueryRow(query, nick, strings.ToLower(channel)).Scan(&role)
	if err != nil {
		return "", err
	}
	return role, nil
}

// UpdateUserRole - JAVÍTOTT verzió
func (db *AdminDB) UpdateUserRole(nick, hostmask, role string) error {
	normalizedHost := normalizeHostmask(hostmask)

	// Először pontos egyezéssel próbáljuk
	result, err := db.db.Exec(`UPDATE users SET role = ? WHERE LOWER(nick) = LOWER(?) AND hostmask = ?`, role, nick, normalizedHost)

	if err != nil {
		return err
	}

	// Ha nem talált semmit, próbáljuk LIKE-al
	rowsAffected, _ := result.RowsAffected()
	if rowsAffected == 0 {
		_, err = db.db.Exec(`
			UPDATE users 
			SET role = ? 
			WHERE LOWER(nick) = LOWER(?) 
			  AND (hostmask LIKE ? OR hostmask LIKE ?)`,
			role, nick, normalizedHost+",%", "%,"+normalizedHost+"%")
	}

	return err
}

func (a *AdminDB) IsUserInChannel(nick, channel string) (bool, error) {
	channel = strings.ToLower(channel)
	nick = strings.ToLower(nick)
	var count int
	err := a.db.QueryRow(`
		SELECT COUNT(*) 
		FROM channel_users 
		WHERE LOWER(nick) = ? AND LOWER(channel) = ?`,
		nick, channel).Scan(&count)
	if err != nil {
		return false, err
	}
	return count > 0, nil
}

// SetUserVipAutoVoice - JAVÍTOTT verzió
func (db *AdminDB) SetUserVipAutoVoice(nick, hostmask, channel string) error {
	normalizedHost := normalizeHostmask(hostmask)

	// Először megpróbáljuk pontos egyezéssel
	result, err := db.db.Exec(`
		UPDATE channel_users
		SET auto_op = 0, auto_voice = 1, auto_halfop = 0
		WHERE nick = ? AND channel = ? AND hostmask = ?`,
		nick, channel, normalizedHost)

	if err != nil {
		return err
	}

	// Ha nem talált semmit, próbáljuk LIKE-al
	rowsAffected, _ := result.RowsAffected()
	if rowsAffected == 0 {
		_, err = db.db.Exec(`
			UPDATE channel_users
			SET auto_op = 0, auto_voice = 1, auto_halfop = 0
			WHERE nick = ? AND channel = ? AND (hostmask LIKE ? OR hostmask LIKE ?)`,
			nick, channel, normalizedHost+",%", "%,"+normalizedHost+"%")
	}

	return err
}

// GetUserHostmaskInChannel - JAVÍTOTT verzió
func (a *AdminDB) GetUserHostmaskInChannel(nick, channel string) (string, error) {
	var hostmask string
	err := a.db.QueryRow(`SELECT hostmask FROM channel_users WHERE LOWER(nick)=LOWER(?) AND LOWER(channel)=LOWER(?)`, nick, channel).Scan(&hostmask)
	if err == sql.ErrNoRows {
		return "", nil
	}
	return hostmask, err
}

// RemoveUserFromChannel - JAVÍTOTT verzió
func (a *AdminDB) RemoveUserFromChannel(channel, nick, hostmask string) error {
	// 1. Lekérdezzük, hogy a user owner-e
	var role string
	err := a.db.QueryRow(`SELECT role FROM users WHERE nick = ?`, nick).Scan(&role)
	if err != nil {
		return err
	}

	// 2. Ha owner, nem töröljük
	if role == "owner" {
		return fmt.Errorf("az 'owner' felhasználót nem lehet eltávolítani a csatornáról")
	}

	normalizedHost := normalizeHostmask(hostmask)

	// 3. Ha nem owner → törlés mehet (többszörös host támogatással)
	_, err = a.db.Exec(`
		DELETE FROM channel_users
		WHERE LOWER(channel)=LOWER(?) 
		  AND LOWER(nick)=LOWER(?) 
		  AND (hostmask = ? OR hostmask LIKE ? OR hostmask LIKE ?)
	`, channel, nick, normalizedHost, normalizedHost+",%", "%,"+normalizedHost+"%")

	return err
}

// DeleteUser - JAVÍTOTT verzió
func (a *AdminDB) DeleteUser(nick string) error {
	// Első lépés: lekérdezzük a user szerepét
	var role string
	err := a.db.QueryRow(`SELECT role FROM users WHERE nick = ?`, nick).Scan(&role)
	if err != nil {
		return err
	}

	// Ha owner, akkor nem töröljük
	if role == "owner" {
		return fmt.Errorf("az 'owner' felhasználót nem lehet törölni")
	}

	// Ha nem owner, töröljük
	query := `DELETE FROM users WHERE nick = ?`
	_, err = a.db.Exec(query, nick)
	return err
}

// GetAnyownerNick - JAVÍTOTT verzió
func (a *AdminDB) GetAnyownerNick() (string, error) {
	var nick string
	err := a.db.QueryRow(`SELECT nick FROM users WHERE role='owner' LIMIT 1`).Scan(&nick)
	if err != nil {
		return "", err
	}
	return nick, nil
}

func (a *AdminDB) UpdateUserGlobalRole(nick, hostmask, newRole, addedBy string) error {
	normalizedHost := normalizeHostmask(hostmask)

	// ✅ 1. ELLENŐRZÉS: owner-t nem degradálunk!
	var currentRole string
	queryCurrent := `SELECT role FROM users WHERE hostmask = ? LIMIT 1`
	err := a.db.QueryRow(queryCurrent, normalizedHost).Scan(&currentRole)

	if err == nil && strings.ToLower(currentRole) == "owner" {
		return nil
	}
	// Először pontos egyezéssel próbáljuk
	result, err := a.db.Exec(`
        UPDATE users 
        SET role = ?, 
            added_by = ?
        WHERE LOWER(nick) = LOWER(?) AND hostmask = ?
    `, newRole, addedBy, nick, normalizedHost)

	if err != nil {
		return err
	}

	// Ha nem talált semmit, próbáljuk LIKE-al
	rowsAffected, _ := result.RowsAffected()
	if rowsAffected == 0 {
		result, err = a.db.Exec(`
			UPDATE users 
			SET role = ? 
			WHERE LOWER(nick) = LOWER(?) 
			  AND (hostmask LIKE ? OR hostmask LIKE ? OR hostmask LIKE ?)
		`, newRole, nick, normalizedHost+",%", "%,"+normalizedHost, "%,"+normalizedHost+",%")

		if err != nil {
			return err
		}

		rowsAffected, _ = result.RowsAffected()
		if rowsAffected == 0 {
			return fmt.Errorf("nem található felhasználó: %s (%s)", nick, normalizedHost)
		}
	}

	return nil
}
