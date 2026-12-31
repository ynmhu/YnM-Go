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

package YnMCmd

// Two-step !die confirmation (Márkus, 2026-12-30): !die alone never
// stops the bot. It generates a one-time random code that is sent to
// the owner privately; the bot only exits when the owner sends the
// code back in a private message (!die <code>) within the expiry.
// The code is kept only as a SHA-256 hash in memory, is bound to the
// requesting owner identity + transport, allows a few attempts, and
// is never logged.

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"math/big"
	"strings"
	"sync"
	"time"

	"git.ynm.hu/markus/YnM-Go/YnMIrC"
	"git.ynm.hu/markus/YnM-Go/YnMLang"
)

const (
	dieCodeTTL      = 2 * time.Minute
	dieMaxAttempts  = 3
	dieCodeLength   = 8
	dieCodeAlphabet = "ABCDEFGHJKMNPQRSTUVWXYZ23456789" // no 0/O/1/I/L
)

type diePending struct {
	hash     string
	identity string
	expires  time.Time
	attempts int
}

type dieConfirmer struct {
	mu      sync.Mutex
	pending *diePending
	now     func() time.Time
}

func newDieConfirmer() *dieConfirmer {
	return &dieConfirmer{now: time.Now}
}

func hashDieCode(code string) string {
	sum := sha256.Sum256([]byte(strings.ToUpper(strings.TrimSpace(code))))
	return hex.EncodeToString(sum[:])
}

func generateDieCode() (string, error) {
	var b strings.Builder
	max := big.NewInt(int64(len(dieCodeAlphabet)))
	for i := 0; i < dieCodeLength; i++ {
		n, err := rand.Int(rand.Reader, max)
		if err != nil {
			return "", err
		}
		b.WriteByte(dieCodeAlphabet[n.Int64()])
	}
	return b.String(), nil
}

// issue creates a fresh code for identity, replacing any previous one.
func (d *dieConfirmer) issue(identity string) (string, error) {
	code, err := generateDieCode()
	if err != nil {
		return "", err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.pending = &diePending{
		hash:     hashDieCode(code),
		identity: identity,
		expires:  d.now().Add(dieCodeTTL),
	}
	return code, nil
}

type dieResult int

const (
	dieNoPending dieResult = iota
	dieExpired
	dieWrongIdentity
	dieWrongCode
	dieTooManyAttempts
	dieConfirmed
)

// confirm checks a code. A correct code is consumed (single use);
// wrong codes count towards the attempt limit, after which the
// pending code is destroyed.
func (d *dieConfirmer) confirm(identity, code string) dieResult {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.pending == nil {
		return dieNoPending
	}
	if d.now().After(d.pending.expires) {
		d.pending = nil
		return dieExpired
	}
	if identity != d.pending.identity {
		return dieWrongIdentity
	}
	if subtle.ConstantTimeCompare([]byte(hashDieCode(code)), []byte(d.pending.hash)) == 1 {
		d.pending = nil
		return dieConfirmed
	}
	d.pending.attempts++
	if d.pending.attempts >= dieMaxAttempts {
		d.pending = nil
		return dieTooManyAttempts
	}
	return dieWrongCode
}

// invalidate burns any pending code (e.g. it was typed in a channel).
func (d *dieConfirmer) invalidate() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.pending = nil
}

// dieIdentity binds a code to the owner account/nick, hostmask and
// transport, so a code issued on IRC cannot be confirmed from a
// different identity. The WhatsApp SourceID (phone) is only hashed
// into the binding, never stored or shown.
func dieIdentity(msg YnMIrC.Message, nick, hostmask string) string {
	who := msg.Account
	if who == "" {
		who = nick
	}
	raw := strings.ToLower(who) + "|" + strings.ToLower(hostmask) + "|" + msg.Source
	if msg.SourceID != "" {
		raw += "|" + msg.SourceID
	}
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

// isPrivateDieContext: IRC private message (channel is the bot nick
// or otherwise not a channel) or WhatsApp DM (empty channel).
func isPrivateDieContext(msg YnMIrC.Message, botNick string) bool {
	if msg.Source == "whatsapp" {
		return msg.Channel == ""
	}
	if strings.HasPrefix(msg.Channel, "#") || strings.HasPrefix(msg.Channel, "&") {
		return false
	}
	return true
}

// handleDie implements the !die flow. It returns the private reply
// text; the actual shutdown runs through p.dieExit (injectable for
// tests so the live bot is never killed by a test).
func (p *ControlPlugin) handleDie(msg YnMIrC.Message, nick, hostmask, codeArg string) string {
	if p.die == nil {
		p.die = newDieConfirmer()
	}
	identity := dieIdentity(msg, nick, hostmask)
	private := isPrivateDieContext(msg, "")

	if codeArg == "" {
		code, err := p.die.issue(identity)
		if err != nil {
			return YnMLang.PickForNick(nick,
				"🔴 Nem sikerült megerősítő kódot készíteni, a bot nem áll le.",
				"🔴 Nu s-a putut genera codul de confirmare, botul nu se oprește.",
				"🔴 Could not generate a confirmation code, the bot will not stop.",
				"🔴 Не удалось создать код подтверждения, бот не остановится.", "🔴 Bestätigungscode konnte nicht erzeugt werden, der Bot wird nicht gestoppt.")
		}
		return YnMLang.PickForNick(nick,
			fmt.Sprintf("🛑 Biztosan leállítod a botot? A panel és a weboldal online marad, onnan bármikor visszaindíthatod. Megerősítéshez írd vissza PRIVÁTBA %d percen belül: !die %s", int(dieCodeTTL.Minutes()), code),
			fmt.Sprintf("🛑 Sigur oprești botul? Panoul și site-ul rămân online, îl poți reporni oricând de acolo. Pentru confirmare scrie ÎN PRIVAT în %d minute: !die %s", int(dieCodeTTL.Minutes()), code),
			fmt.Sprintf("🛑 Really stop the bot? The panel and website stay online, you can start it again from there anytime. To confirm, send PRIVATELY within %d minutes: !die %s", int(dieCodeTTL.Minutes()), code),
			fmt.Sprintf("🛑 Точно остановить бота? Панель и сайт останутся онлайн, оттуда можно запустить снова. Для подтверждения отправь ЛИЧНО в течение %d минут: !die %s", int(dieCodeTTL.Minutes()), code), fmt.Sprintf("🛑 Den Bot wirklich stoppen? Panel und Website bleiben online, du kannst ihn von dort jederzeit wieder starten. Zum Bestätigen sende PRIVAT innerhalb von %d Minuten: !die %s", int(dieCodeTTL.Minutes()), code))
	}

	// A code typed in a channel/group is exposed: burn it, never die.
	if !private {
		p.die.invalidate()
		return YnMLang.PickForNick(nick,
			"⛔ A megerősítő kódot csak privátban fogadom el. A kód érvénytelenítve, kérj újat !die paranccsal.",
			"⛔ Codul de confirmare este acceptat doar în privat. Codul a fost invalidat, cere unul nou cu !die.",
			"⛔ The confirmation code is only accepted privately. The code was invalidated, request a new one with !die.",
			"⛔ Код подтверждения принимается только лично. Код аннулирован, запроси новый командой !die.", "⛔ Der Bestätigungscode wird nur privat akzeptiert. Der Code wurde ungültig gemacht, fordere mit !die einen neuen an.")
	}

	switch p.die.confirm(identity, codeArg) {
	case dieConfirmed:
		exit := p.dieExit
		if exit == nil {
			exit = p.executeDie
		}
		go exit(msg)
		return YnMLang.PickForNick(nick,
			"🛑 Kód elfogadva, a bot leáll. Panel/weboldal online marad: https://ynm-go.ynm.hu/panel.php",
			"🛑 Cod acceptat, botul se oprește. Panoul/site-ul rămân online: https://ynm-go.ynm.hu/panel.php",
			"🛑 Code accepted, the bot is stopping. Panel/website stay online: https://ynm-go.ynm.hu/panel.php",
			"🛑 Код принят, бот останавливается. Панель/сайт остаются онлайн: https://ynm-go.ynm.hu/panel.php", "🛑 Code akzeptiert, der Bot stoppt. Panel/Website bleiben online: https://ynm-go.ynm.hu/panel.php")
	case dieExpired:
		return YnMLang.PickForNick(nick,
			"⏰ A megerősítő kód lejárt, a bot nem áll le. Kérj újat: !die",
			"⏰ Codul de confirmare a expirat, botul nu se oprește. Cere unul nou: !die",
			"⏰ The confirmation code expired, the bot will not stop. Request a new one: !die",
			"⏰ Код подтверждения истёк, бот не остановится. Запроси новый: !die", "⏰ Der Bestätigungscode ist abgelaufen, der Bot wird nicht gestoppt. Fordere einen neuen an: !die")
	case dieTooManyAttempts:
		return YnMLang.PickForNick(nick,
			"⛔ Túl sok hibás kód, a kód érvénytelenítve. A bot nem áll le. Kérj újat: !die",
			"⛔ Prea multe coduri greșite, codul a fost invalidat. Botul nu se oprește. Cere unul nou: !die",
			"⛔ Too many wrong codes, the code was invalidated. The bot will not stop. Request a new one: !die",
			"⛔ Слишком много неверных кодов, код аннулирован. Бот не остановится. Запроси новый: !die", "⛔ Zu viele falsche Codes, der Code wurde ungültig gemacht. Der Bot wird nicht gestoppt. Fordere einen neuen an: !die")
	case dieWrongCode:
		return YnMLang.PickForNick(nick,
			"⛔ Hibás kód, a bot nem áll le.",
			"⛔ Cod greșit, botul nu se oprește.",
			"⛔ Wrong code, the bot will not stop.",
			"⛔ Неверный код, бот не остановится.", "⛔ Falscher Code, der Bot wird nicht gestoppt.")
	default: // no pending / wrong identity: do not reveal which
		return YnMLang.PickForNick(nick,
			"⛔ Nincs érvényes megerősítő kód. Előbb küldd: !die",
			"⛔ Nu există cod de confirmare valid. Trimite mai întâi: !die",
			"⛔ No valid confirmation code. Send !die first.",
			"⛔ Нет действительного кода подтверждения. Сначала отправь: !die", "⛔ Kein gültiger Bestätigungscode. Sende zuerst !die.")
	}
}
