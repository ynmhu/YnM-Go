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
	"time"
)

// Denial notices ("jog kell" egyszer, utána csend): Márkus kérése
// 2026-12-28. Aki jog nélkül próbál parancsot, egyszer kap választ, utána
// a bot nem válaszol neki semmilyen parancsra, amíg jogot nem kap.
// Csak a hoszt kerül az adatbázisba (*!*@<a @ utáni rész>), a név nem,
// így nickváltással sem kerülhető meg. Scope: "main" a fő YnM-Go bot,
// slave botoknál a bot neve, így hálózatonként külön számít.

const DenialNoticeTTL = 24 * time.Hour

func denialHost(hostmask string) string {
	hostmask = strings.TrimSpace(hostmask)
	if hostmask == "" {
		return ""
	}
	return strings.ToLower(normalizeHostmask(hostmask))
}

var denialEnsured sync.Map // *sql.DB -> bool; DDL once per handle, not per command

func (a *AdminDB) EnsureDenialNotices() error {
	if a == nil || a.db == nil {
		return fmt.Errorf("database unavailable")
	}
	if _, ok := denialEnsured.Load(a.db); ok {
		return nil
	}
	if _, err := a.db.Exec(`CREATE TABLE IF NOT EXISTS denial_notices (
		scope TEXT NOT NULL COLLATE NOCASE,
		host TEXT NOT NULL COLLATE NOCASE,
		notified_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
		PRIMARY KEY (scope, host)
	)`); err != nil {
		return err
	}
	if _, err := a.db.Exec(`CREATE INDEX IF NOT EXISTS idx_denial_notices_notified_at ON denial_notices(notified_at)`); err != nil {
		return err
	}
	denialEnsured.Store(a.db, true)
	return nil
}

// MarkDenialNotice records the host as told-once. It returns true only
// the first time within the TTL (caller sends the denial message);
// repeats return false and must stay silent.
func (a *AdminDB) MarkDenialNotice(scope, hostmask string) (bool, error) {
	host := denialHost(hostmask)
	if host == "" {
		return true, nil
	}
	if err := a.EnsureDenialNotices(); err != nil {
		return false, err
	}
	cutoff := time.Now().Add(-DenialNoticeTTL).UTC().Format("2006-01-02 15:04:05")
	if _, err := a.db.Exec(`DELETE FROM denial_notices WHERE notified_at < ?`, cutoff); err != nil {
		return false, err
	}
	res, err := a.db.Exec(`INSERT OR IGNORE INTO denial_notices (scope, host) VALUES (?, ?)`,
		strings.ToLower(strings.TrimSpace(scope)), host)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

func (a *AdminDB) DenialNoticeActive(scope, hostmask string) (bool, error) {
	host := denialHost(hostmask)
	if host == "" {
		return false, nil
	}
	if err := a.EnsureDenialNotices(); err != nil {
		return false, err
	}
	cutoff := time.Now().Add(-DenialNoticeTTL).UTC().Format("2006-01-02 15:04:05")
	var count int
	err := a.db.QueryRow(`SELECT COUNT(*) FROM denial_notices
		WHERE scope = ? AND host = ? AND notified_at >= ?`,
		strings.ToLower(strings.TrimSpace(scope)), host, cutoff).Scan(&count)
	return count > 0, err
}

// ClearDenialNotice removes the host from the list, e.g. after rights
// were granted or a successful login, so the bot answers again.
func (a *AdminDB) ClearDenialNotice(scope, hostmask string) error {
	host := denialHost(hostmask)
	if host == "" {
		return nil
	}
	if err := a.EnsureDenialNotices(); err != nil {
		return err
	}
	_, err := a.db.Exec(`DELETE FROM denial_notices WHERE scope = ? AND host = ?`,
		strings.ToLower(strings.TrimSpace(scope)), host)
	return err
}
