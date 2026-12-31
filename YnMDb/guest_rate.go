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

// Simple-user (level 0: visitor or registered without VIP)
// escalating rate limit (Márkus, 2026-12-30) for !ping, !help and
// every command whose minimum level is pulled down to user level.
// Per command, per identity (IRC host or WhatsApp phone identity,
// hashed before storage), persisted in SQLite so it survives
// restarts; nick changes do not reset it. VIP and above are exempt
// (callers only check level 0).
//
// Cycle: 1st use runs, next after 1 minute, then after 5, 10 and
// 60 minutes, after that only once every 24 hours. Blocked retries
// do not escalate and get at most one short notice per block.
// 24 hours without an allowed use resets to a fresh first use
// (except at the 24h stage, where every use re-arms 24 hours).

type GuestRateResult struct {
	Allowed bool
	// Notify is true when the caller should send the one short
	// "wait" notice for this block; later retries stay silent.
	Notify bool
	// Wait is the remaining block time when not allowed.
	Wait time.Duration
}

var guestRateEnsured sync.Map
var guestRateMu sync.Mutex

func (a *AdminDB) ensureGuestRate() error {
	if a == nil || a.db == nil {
		return fmt.Errorf("database unavailable")
	}
	if _, ok := guestRateEnsured.Load(a.db); ok {
		return nil
	}
	if _, err := a.db.Exec(`CREATE TABLE IF NOT EXISTS guest_rate_limits (
		scope TEXT NOT NULL,
		identity_hash TEXT NOT NULL,
		command TEXT NOT NULL,
		stage INTEGER NOT NULL,
		last_used_at INTEGER NOT NULL,
		next_allowed_at INTEGER NOT NULL,
		notified INTEGER NOT NULL DEFAULT 0,
		PRIMARY KEY (scope, identity_hash, command)
	)`); err != nil {
		return err
	}
	guestRateEnsured.Store(a.db, true)
	return nil
}

func guestIdentityHash(scope, identity string) string {
	sum := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(scope)) + "|" +
		strings.ToLower(strings.TrimSpace(identity))))
	return hex.EncodeToString(sum[:])
}

// GuestRateCheck records one simple-user command attempt at now and
// reports whether it may run. identity is the stable sender identity
// (hostmask or transport id); only its hash is stored.
func (a *AdminDB) GuestRateCheck(scope, identity, command string, now time.Time) (GuestRateResult, error) {
	if err := a.ensureGuestRate(); err != nil {
		return GuestRateResult{}, err
	}
	scope = strings.ToLower(strings.TrimSpace(scope))
	command = strings.ToLower(strings.TrimSpace(command))
	hash := guestIdentityHash(scope, identity)

	guestRateMu.Lock()
	defer guestRateMu.Unlock()

	var stage int
	var lastUsed, nextAllowed int64
	var notified int
	err := a.db.QueryRow(`SELECT stage, last_used_at, next_allowed_at, notified
		FROM guest_rate_limits WHERE scope=? AND identity_hash=? AND command=?`,
		scope, hash, command).Scan(&stage, &lastUsed, &nextAllowed, &notified)
	if err == sql.ErrNoRows {
		// First use: allowed.
		_, err = a.db.Exec(`INSERT INTO guest_rate_limits
			(scope, identity_hash, command, stage, last_used_at, next_allowed_at, notified)
			VALUES (?, ?, ?, 1, ?, ?, 0)`, scope, hash, command, now.Unix(), now.Add(time.Minute).Unix())
		return GuestRateResult{Allowed: true}, err
	}
	if err != nil {
		return GuestRateResult{}, err
	}

	save := func(stage int, last, next time.Time, notified int) error {
		_, err := a.db.Exec(`UPDATE guest_rate_limits
			SET stage=?, last_used_at=?, next_allowed_at=?, notified=?
			WHERE scope=? AND identity_hash=? AND command=?`,
			stage, last.Unix(), next.Unix(), notified, scope, hash, command)
		return err
	}
	last := time.Unix(lastUsed, 0)
	next := time.Unix(nextAllowed, 0)

	// Wait after the use that moved the counter to this stage:
	// stage 1 -> 1m, 2 -> 5m, 3 -> 10m, 4 -> 60m, 5+ -> 24h.
	waitAfter := func(stage int) time.Duration {
		switch stage {
		case 1:
			return time.Minute
		case 2:
			return 5 * time.Minute
		case 3:
			return 10 * time.Minute
		case 4:
			return time.Hour
		default:
			return 24 * time.Hour
		}
	}

	// First use was stored with next_allowed_at == last_used_at
	// (legacy rows from the old cycle too): arm the 1m wait from
	// the last use so old rows migrate into the new cycle.
	if stage == 1 && nextAllowed == lastUsed {
		next = last.Add(waitAfter(1))
	}

	// 24h without an allowed use resets the escalation, except at
	// the 24h stage itself where the wait is the rule.
	if stage < 5 && now.Sub(last) >= 24*time.Hour {
		return GuestRateResult{Allowed: true}, save(1, now, now.Add(waitAfter(1)), 0)
	}

	if now.Before(next) {
		res := GuestRateResult{Wait: next.Sub(now)}
		if notified == 0 {
			res.Notify = true
			return res, save(stage, last, next, 1)
		}
		return res, nil
	}
	// Wait expired: this use runs and escalates (capped at stage 5,
	// which re-arms 24 hours after every use).
	nextStage := stage + 1
	if nextStage > 5 {
		nextStage = 5
	}
	return GuestRateResult{Allowed: true}, save(nextStage, now, now.Add(waitAfter(nextStage)), 0)
}

// ClearGuestRate drops the guest escalation state for an identity
// (e.g. after rights are granted it simply no longer applies, and a
// later loss of rights starts from a clean first use).
func (a *AdminDB) ClearGuestRate(scope, identity string) error {
	if err := a.ensureGuestRate(); err != nil {
		return err
	}
	guestRateMu.Lock()
	defer guestRateMu.Unlock()
	_, err := a.db.Exec(`DELETE FROM guest_rate_limits WHERE scope=? AND identity_hash=?`,
		strings.ToLower(strings.TrimSpace(scope)), guestIdentityHash(scope, identity))
	return err
}
