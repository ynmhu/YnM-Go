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
