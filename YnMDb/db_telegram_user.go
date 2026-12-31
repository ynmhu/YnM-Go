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

// Telegram identity users (Márkus, 2026-12-31): a Telegram user ID
// maps to a YnM account whose hostmask list gains a synthetic
// Telegram hostmask (nick!telegram@<id>.telegram), so the existing
// hostmask-based role checks apply to Telegram senders unchanged.
// The numeric ID lives only in the private telegram.yaml and in
// this hostmask.

import (
	"database/sql"
	"strings"
)

// LinkTelegramUser adds hostmask to nick's account, preserving the
// existing role. A missing account is created with createRole
// ("owner" only for the panel-configured owner ID, else "user").
// One Telegram identity per account: stale *.telegram hostmasks
// are dropped before adding the current one.
func (a *AdminDB) LinkTelegramUser(nick, hostmask, createRole string) error {
	normalizedHost := normalizeHostmask(hostmask)
	var existingNick, existingHosts string
	err := a.db.QueryRow(
		`SELECT nick, hostmask FROM users WHERE nick = ? COLLATE NOCASE`, nick,
	).Scan(&existingNick, &existingHosts)
	if err == sql.ErrNoRows {
		if createRole == "" {
			createRole = "user"
		}
		_, err = a.db.Exec(
			`INSERT INTO users (nick, hostmask, role, added_by, lang, mychar, invites)
			 VALUES (?, ?, ?, 'telegram-panel', 'En', '!', 0)`,
			nick, normalizedHost, createRole)
		return err
	}
	if err != nil {
		return err
	}
	var hosts []string
	for _, h := range splitHostmaskList(existingHosts) {
		if strings.HasSuffix(strings.ToLower(h), ".telegram") && !strings.EqualFold(h, normalizedHost) {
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
		`UPDATE users SET hostmask = ? WHERE nick = ? COLLATE NOCASE`,
		strings.Join(hosts, ","), existingNick)
	return err
}
