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
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"strings"
	"sync"
	"time"
)

// Owner confirmation (Márkus, 2026-12-30): dangerous owner commands
// need a user+password confirmation in private, valid 24 hours per
// identity+transport. Only a hash of the identity is stored; the
// password itself is never stored or logged.
//
// Password change by e-mail code: a 6-digit code is mailed to the
// registered address; only its hash is stored, with expiry and a
// small attempt budget. The pending new password is stored only as
// its bcrypt hash.

const OwnerConfirmTTL = 24 * time.Hour

// WrapSQLDB builds an AdminDB around an existing handle (tests).
func WrapSQLDB(sqlDB *sql.DB) *AdminDB { return &AdminDB{db: sqlDB, SQL: sqlDB} }

var ownerConfirmEnsured sync.Map
var ownerConfirmMu sync.Mutex

func (a *AdminDB) ensureOwnerConfirm() error {
	if a == nil || a.db == nil {
		return fmt.Errorf("database unavailable")
	}
	if _, ok := ownerConfirmEnsured.Load(a.db); ok {
		return nil
	}
	for _, q := range []string{
		`CREATE TABLE IF NOT EXISTS owner_confirmations (
			identity_hash TEXT PRIMARY KEY,
			account TEXT NOT NULL,
			transport TEXT NOT NULL,
			confirmed_at INTEGER NOT NULL,
			expires_at INTEGER NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS owner_confirm_attempts (
			identity_hash TEXT NOT NULL,
			attempted_at INTEGER NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS pass_change_codes (
			account TEXT NOT NULL,
			purpose TEXT NOT NULL,
			code_hash TEXT NOT NULL,
			new_pass_hash TEXT NOT NULL DEFAULT '',
			identity_hash TEXT NOT NULL DEFAULT '',
			expires_at INTEGER NOT NULL,
			attempts INTEGER NOT NULL DEFAULT 0,
			created_at INTEGER NOT NULL,
			PRIMARY KEY (account, purpose)
		)`,
		`CREATE TABLE IF NOT EXISTS pass_code_requests (
			account TEXT NOT NULL,
			identity_hash TEXT NOT NULL,
			requested_at INTEGER NOT NULL
		)`,
	} {
		if _, err := a.db.Exec(q); err != nil {
			return err
		}
	}
	ownerConfirmEnsured.Store(a.db, true)
	return nil
}

// OwnerIdentityHash hashes transport+identity+account for storage.
func OwnerIdentityHash(transport, identity, account string) string {
	sum := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(transport)) + "|" +
		strings.ToLower(strings.TrimSpace(identity)) + "|" +
		strings.ToLower(strings.TrimSpace(account))))
	return hex.EncodeToString(sum[:])
}

// IsOwnerConfirmed reports whether this identity+transport confirmed
// user+password within the last 24 hours.
func (a *AdminDB) IsOwnerConfirmed(transport, identity, account string, now time.Time) bool {
	if err := a.ensureOwnerConfirm(); err != nil {
		return false
	}
	var expires int64
	err := a.db.QueryRow(`SELECT expires_at FROM owner_confirmations WHERE identity_hash=?`,
		OwnerIdentityHash(transport, identity, account)).Scan(&expires)
	return err == nil && now.Unix() < expires
}

// SaveOwnerConfirmation stores a fresh 24h confirmation.
func (a *AdminDB) SaveOwnerConfirmation(transport, identity, account string, now time.Time) error {
	if err := a.ensureOwnerConfirm(); err != nil {
		return err
	}
	ownerConfirmMu.Lock()
	defer ownerConfirmMu.Unlock()
	_, err := a.db.Exec(`INSERT INTO owner_confirmations
		(identity_hash, account, transport, confirmed_at, expires_at)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(identity_hash) DO UPDATE SET account=excluded.account,
			transport=excluded.transport, confirmed_at=excluded.confirmed_at,
			expires_at=excluded.expires_at`,
		OwnerIdentityHash(transport, identity, account), account,
		strings.ToLower(strings.TrimSpace(transport)), now.Unix(), now.Add(OwnerConfirmTTL).Unix())
	if err == nil {
		_, _ = a.db.Exec(`DELETE FROM owner_confirm_attempts WHERE identity_hash=?`,
			OwnerIdentityHash(transport, identity, account))
	}
	return err
}

// RevokeOwnerConfirmation drops one identity's confirmation (e.g.
// password typed in a channel).
func (a *AdminDB) RevokeOwnerConfirmation(transport, identity, account string) error {
	if err := a.ensureOwnerConfirm(); err != nil {
		return err
	}
	_, err := a.db.Exec(`DELETE FROM owner_confirmations WHERE identity_hash=?`,
		OwnerIdentityHash(transport, identity, account))
	return err
}

// RevokeAllOwnerConfirmations drops EVERY confirmation on every
// identity+transport (password exposed in a channel, 2026-12-31).
func (a *AdminDB) RevokeAllOwnerConfirmations() (int64, error) {
	if err := a.ensureOwnerConfirm(); err != nil {
		return 0, err
	}
	res, err := a.db.Exec(`DELETE FROM owner_confirmations`)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return n, nil
}

// InvalidateOwnerConfirmations drops every confirmation for an
// account (after a password change).
func (a *AdminDB) InvalidateOwnerConfirmations(account string) error {
	if err := a.ensureOwnerConfirm(); err != nil {
		return err
	}
	_, err := a.db.Exec(`DELETE FROM owner_confirmations WHERE LOWER(account)=LOWER(?)`, account)
	return err
}

const (
	ownerConfirmMaxFails = 5
	ownerConfirmWindow   = 15 * time.Minute
)

// OwnerConfirmRateLimited: true when too many failed confirmations
// in the window; wait is the remaining lockout.
func (a *AdminDB) OwnerConfirmRateLimited(transport, identity, account string, now time.Time) (bool, time.Duration) {
	if err := a.ensureOwnerConfirm(); err != nil {
		return false, 0
	}
	hash := OwnerIdentityHash(transport, identity, account)
	var count int
	var oldest int64
	err := a.db.QueryRow(`SELECT COUNT(*), COALESCE(MIN(attempted_at),0)
		FROM owner_confirm_attempts WHERE identity_hash=? AND attempted_at>?`,
		hash, now.Add(-ownerConfirmWindow).Unix()).Scan(&count, &oldest)
	if err != nil || count < ownerConfirmMaxFails {
		return false, 0
	}
	wait := time.Unix(oldest, 0).Add(ownerConfirmWindow).Sub(now)
	if wait < time.Minute {
		wait = time.Minute
	}
	return true, wait
}

// RecordOwnerConfirmFailure notes one failed user+pass attempt.
func (a *AdminDB) RecordOwnerConfirmFailure(transport, identity, account string, now time.Time) {
	if err := a.ensureOwnerConfirm(); err != nil {
		return
	}
	hash := OwnerIdentityHash(transport, identity, account)
	_, _ = a.db.Exec(`INSERT INTO owner_confirm_attempts (identity_hash, attempted_at) VALUES (?, ?)`,
		hash, now.Unix())
	_, _ = a.db.Exec(`DELETE FROM owner_confirm_attempts WHERE attempted_at<?`,
		now.Add(-24*time.Hour).Unix())
}

// --- password-change e-mail codes ---

func passCodeHash(account, purpose, code string) string {
	sum := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(account)) + "|" +
		strings.ToLower(strings.TrimSpace(purpose)) + "|" + strings.TrimSpace(code)))
	return hex.EncodeToString(sum[:])
}

const (
	passCodeMaxRequestsPerHour = 5
	passCodeMaxAttempts        = 5
)

// SavePassChangeCode stores a pending code (hash only). Returns
// false when the hourly request limit is hit.
func (a *AdminDB) SavePassChangeCode(account, purpose, code, newPassHash, transport, identity string, now time.Time, ttl time.Duration) (bool, error) {
	if err := a.ensureOwnerConfirm(); err != nil {
		return false, err
	}
	ownerConfirmMu.Lock()
	defer ownerConfirmMu.Unlock()
	idHash := OwnerIdentityHash(transport, identity, account)
	var count int
	err := a.db.QueryRow(`SELECT COUNT(*) FROM pass_code_requests
		WHERE LOWER(account)=LOWER(?) AND requested_at>?`,
		account, now.Add(-time.Hour).Unix()).Scan(&count)
	if err != nil {
		return false, err
	}
	if count >= passCodeMaxRequestsPerHour {
		return false, nil
	}
	if _, err := a.db.Exec(`INSERT INTO pass_code_requests (account, identity_hash, requested_at)
		VALUES (?, ?, ?)`, account, idHash, now.Unix()); err != nil {
		return false, err
	}
	_, err = a.db.Exec(`INSERT INTO pass_change_codes
		(account, purpose, code_hash, new_pass_hash, identity_hash, expires_at, attempts, created_at)
		VALUES (?, ?, ?, ?, ?, ?, 0, ?)
		ON CONFLICT(account, purpose) DO UPDATE SET code_hash=excluded.code_hash,
			new_pass_hash=excluded.new_pass_hash, identity_hash=excluded.identity_hash,
			expires_at=excluded.expires_at, attempts=0, created_at=excluded.created_at`,
		account, purpose, passCodeHash(account, purpose, code), newPassHash, idHash,
		now.Add(ttl).Unix(), now.Unix())
	return err == nil, err
}

type PassCodeStatus int

const (
	PassCodeOK PassCodeStatus = iota
	PassCodeNone
	PassCodeExpired
	PassCodeWrong
	PassCodeTooMany
)

// VerifyPassChangeCode checks a code once: expiry, attempt budget,
// hash compare. On success the pending row is deleted and the
// stored new-password hash (may be "") is returned.
func (a *AdminDB) VerifyPassChangeCode(account, purpose, code string, now time.Time) (string, PassCodeStatus, error) {
	if err := a.ensureOwnerConfirm(); err != nil {
		return "", PassCodeNone, err
	}
	ownerConfirmMu.Lock()
	defer ownerConfirmMu.Unlock()
	var hash, newPassHash string
	var expires int64
	var attempts int
	err := a.db.QueryRow(`SELECT code_hash, new_pass_hash, expires_at, attempts
		FROM pass_change_codes WHERE LOWER(account)=LOWER(?) AND purpose=?`,
		account, purpose).Scan(&hash, &newPassHash, &expires, &attempts)
	if err == sql.ErrNoRows {
		return "", PassCodeNone, nil
	}
	if err != nil {
		return "", PassCodeNone, err
	}
	del := func() {
		_, _ = a.db.Exec(`DELETE FROM pass_change_codes WHERE LOWER(account)=LOWER(?) AND purpose=?`,
			account, purpose)
	}
	if now.Unix() >= expires {
		del()
		return "", PassCodeExpired, nil
	}
	if attempts >= passCodeMaxAttempts {
		del()
		return "", PassCodeTooMany, nil
	}
	if hash != passCodeHash(account, purpose, code) {
		attempts++
		if attempts >= passCodeMaxAttempts {
			del()
			return "", PassCodeTooMany, nil
		}
		_, _ = a.db.Exec(`UPDATE pass_change_codes SET attempts=? WHERE LOWER(account)=LOWER(?) AND purpose=?`,
			attempts, account, purpose)
		return "", PassCodeWrong, nil
	}
	del()
	return newPassHash, PassCodeOK, nil
}
