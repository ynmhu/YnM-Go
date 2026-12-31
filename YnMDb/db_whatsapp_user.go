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

// WhatsApp identity users: a phone number maps to a YnM account whose
// hostmask list gains a synthetic WhatsApp hostmask
// (*!*@<phone>.whatsapp), so the existing hostmask-based role checks
// apply to WhatsApp senders. The phone number itself lives only in
// the private WhatsApp config and in this hostmask; callers must
// never log it.

import (
	"database/sql"
	"fmt"
	"strings"
)

// UpsertWhatsAppUser creates or updates the account for a WhatsApp
// identity: nick gets role, and hostmask (the synthetic WhatsApp
// hostmask) is added to the account's hostmask list if missing.
// An existing owner account keeps its owner role: linking with
// role "owner" (panel owner editing everyone, incl. themselves)
// only adds the WhatsApp hostmask; any other role is rejected so
// !add can never downgrade the owner. Returns the previous
// role ("" for a new account).
func (a *AdminDB) UpsertWhatsAppUser(nick, hostmask, role, addedBy string) (string, error) {
	normalizedHost := normalizeHostmask(hostmask)
	var existingNick, existingHosts, existingRole string
	err := a.db.QueryRow(
		`SELECT nick, hostmask, role FROM users WHERE nick = ? COLLATE NOCASE`, nick,
	).Scan(&existingNick, &existingHosts, &existingRole)
	if err == sql.ErrNoRows {
		_, err = a.db.Exec(
			`INSERT INTO users (nick, hostmask, role, added_by, lang, mychar, invites)
			 VALUES (?, ?, ?, ?, 'En', '!', 0)`,
			nick, normalizedHost, role, addedBy)
		if err != nil {
			return "", err
		}
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if strings.EqualFold(existingRole, "owner") && !strings.EqualFold(role, "owner") {
		return existingRole, fmt.Errorf("owner fiókot nem lehet módosítani")
	}
	// One WhatsApp identity per account: drop stale *.whatsapp
	// hostmasks (old number) before adding the current one.
	var hosts []string
	for _, h := range splitHostmaskList(existingHosts) {
		if strings.HasSuffix(strings.ToLower(h), ".whatsapp") && !strings.EqualFold(h, normalizedHost) {
			continue
		}
		hosts = append(hosts, h)
	}
	found := false
	for _, h := range hosts {
		if strings.EqualFold(h, normalizedHost) {
			found = true
			break
		}
	}
	if !found {
		hosts = append(hosts, normalizedHost)
	}
	_, err = a.db.Exec(
		`UPDATE users SET hostmask = ?, role = ?, added_by = ? WHERE nick = ? COLLATE NOCASE`,
		strings.Join(hosts, ","), role, addedBy, existingNick)
	if err != nil {
		return existingRole, err
	}
	return existingRole, nil
}

// RemoveWhatsAppUser unlinks the synthetic WhatsApp hostmask from an
// account. If it was the account's only hostmask, the role drops to
// plain "user" (no rights); with other hostmasks left, the account
// role is kept (only the WhatsApp link goes). Owner keeps the
// owner role even when unlinking (panel owner edit).
func (a *AdminDB) RemoveWhatsAppUser(nick, hostmask string) error {
	normalizedHost := normalizeHostmask(hostmask)
	var existingHosts, existingRole string
	err := a.db.QueryRow(
		`SELECT hostmask, role FROM users WHERE nick = ? COLLATE NOCASE`, nick,
	).Scan(&existingHosts, &existingRole)
	if err == sql.ErrNoRows {
		return nil
	}
	if err != nil {
		return err
	}
	var kept []string
	for _, h := range splitHostmaskList(existingHosts) {
		if !strings.EqualFold(h, normalizedHost) {
			kept = append(kept, h)
		}
	}
	if len(kept) == 0 {
		if strings.EqualFold(existingRole, "owner") {
			_, err = a.db.Exec(
				`UPDATE users SET hostmask = '' WHERE nick = ? COLLATE NOCASE`, nick)
			return err
		}
		_, err = a.db.Exec(
			`UPDATE users SET role = 'user' WHERE nick = ? COLLATE NOCASE`, nick)
		return err
	}
	_, err = a.db.Exec(
		`UPDATE users SET hostmask = ? WHERE nick = ? COLLATE NOCASE`,
		strings.Join(kept, ","), nick)
	return err
}

func splitHostmaskList(list string) []string {
	var out []string
	for _, h := range strings.Split(list, ",") {
		if h = strings.TrimSpace(h); h != "" {
			out = append(out, h)
		}
	}
	return out
}

// HostUser is one IRC host-bound account (!add list on IRC).
type HostUser struct {
	Nick      string
	Role      string
	Hostmasks []string
}

func isWhatsAppHostmask(h string) bool {
	return strings.HasSuffix(strings.ToLower(h), ".whatsapp")
}

// UpsertHostUser creates or updates the account for an IRC
// host/hostmask identity (!add on IRC): nick gets role, hostmask is
// added to the account's hostmask list if missing. WhatsApp
// hostmasks are preserved. An existing owner account is never
// modified here. Returns the previous role ("" for a new account).
func (a *AdminDB) UpsertHostUser(nick, hostmask, role, addedBy string) (string, error) {
	normalizedHost := normalizeHostmask(hostmask)
	if isWhatsAppHostmask(normalizedHost) {
		return "", fmt.Errorf("WhatsApp hostmask IRC-n nem adható meg")
	}
	var existingNick, existingHosts, existingRole string
	err := a.db.QueryRow(
		`SELECT nick, hostmask, role FROM users WHERE nick = ? COLLATE NOCASE`, nick,
	).Scan(&existingNick, &existingHosts, &existingRole)
	if err == sql.ErrNoRows {
		_, err = a.db.Exec(
			`INSERT INTO users (nick, hostmask, role, added_by, lang, mychar, invites)
			 VALUES (?, ?, ?, ?, 'En', '!', 0)`,
			nick, normalizedHost, role, addedBy)
		if err != nil {
			return "", err
		}
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if strings.EqualFold(existingRole, "owner") {
		return existingRole, fmt.Errorf("owner fiókot nem lehet módosítani")
	}
	hosts := splitHostmaskList(existingHosts)
	found := false
	for _, h := range hosts {
		if strings.EqualFold(h, normalizedHost) {
			found = true
			break
		}
	}
	if !found {
		hosts = append(hosts, normalizedHost)
	}
	_, err = a.db.Exec(
		`UPDATE users SET hostmask = ?, role = ?, added_by = ? WHERE nick = ? COLLATE NOCASE`,
		strings.Join(hosts, ","), role, addedBy, existingNick)
	if err != nil {
		return existingRole, err
	}
	return existingRole, nil
}

// RemoveHostUser removes the IRC (non-WhatsApp) hostmasks of nick
// (!add del on IRC) and returns them. If no hostmask remains the
// role drops to plain "user"; a remaining WhatsApp hostmask keeps
// the role (only the IRC link goes). Owner is never modified.
func (a *AdminDB) RemoveHostUser(nick string) ([]string, error) {
	var existingHosts, existingRole string
	err := a.db.QueryRow(
		`SELECT hostmask, role FROM users WHERE nick = ? COLLATE NOCASE`, nick,
	).Scan(&existingHosts, &existingRole)
	if err == sql.ErrNoRows {
		return nil, fmt.Errorf("%s nincs IRC hosthoz kötve", nick)
	}
	if err != nil {
		return nil, err
	}
	if strings.EqualFold(existingRole, "owner") {
		return nil, fmt.Errorf("owner fiókot nem lehet módosítani")
	}
	var kept, removed []string
	for _, h := range splitHostmaskList(existingHosts) {
		if isWhatsAppHostmask(h) {
			kept = append(kept, h)
		} else {
			removed = append(removed, h)
		}
	}
	if len(removed) == 0 {
		return nil, fmt.Errorf("%s nincs IRC hosthoz kötve", nick)
	}
	if len(kept) == 0 {
		_, err = a.db.Exec(
			`UPDATE users SET hostmask = '', role = 'user' WHERE nick = ? COLLATE NOCASE`, nick)
	} else {
		_, err = a.db.Exec(
			`UPDATE users SET hostmask = ? WHERE nick = ? COLLATE NOCASE`,
			strings.Join(kept, ","), nick)
	}
	if err != nil {
		return nil, err
	}
	return removed, nil
}

// ListHostUsers lists accounts that have at least one IRC
// (non-WhatsApp) hostmask, with role and IRC hostmasks only.
func (a *AdminDB) ListHostUsers() ([]HostUser, error) {
	rows, err := a.db.Query(`SELECT nick, hostmask, role FROM users ORDER BY nick COLLATE NOCASE`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []HostUser
	for rows.Next() {
		var nick, hosts, role string
		if err := rows.Scan(&nick, &hosts, &role); err != nil {
			return nil, err
		}
		var ircHosts []string
		for _, h := range splitHostmaskList(hosts) {
			if !isWhatsAppHostmask(h) {
				ircHosts = append(ircHosts, h)
			}
		}
		if len(ircHosts) > 0 {
			out = append(out, HostUser{Nick: nick, Role: role, Hostmasks: ircHosts})
		}
	}
	return out, rows.Err()
}
