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

package owner

import (
	"crypto/rand"
	"fmt"
	"math/big"
	"strings"
	"time"

	"git.ynm.hu/markus/YnM-Go/YnMDb"

	//	"golang.org/x/crypto/bcrypt"
	"git.ynm.hu/markus/YnM-Go/YnMModule"
	// "git.ynm.hu/markus/YnM-Go/YnMConfig"
)

func (p *YnmAdminPlugin) HandleSetMail(nick string, hostmask string, args []string, isPrivate bool) {

	if !isPrivate {
		p.Bot.SendMessage(nick, "Az e-mail beállítása csak privát üzenetben lehetséges. Írj nekem PRIVÁT üzenetben: setmail <uj_email>")
		fmt.Printf("[DEBUG] Parancs elutasítva: nem privát üzenet\n")
		return
	}

	if len(args) == 0 {
		usage := "setmail <uj_email>"
		p.Bot.SendMessage(nick, fmt.Sprintf("Használat: %s", usage))
		return
	}

	newMail := args[0]

	// Egyszerű validáció (ellenőrizzük, hogy van benne @ jel)
	if !strings.Contains(newMail, "@") {
		p.Bot.SendMessage(nick, "Hibás e-mail cím formátum.")
		return
	}

	// Ellenőrizzük, hogy a felhasználó létezik-e
	exists, err := p.Db.UserExists(nick)
	if err != nil {
		fmt.Printf("[DEBUG] Error checking user existence: %v\n", err)
		p.Bot.SendMessage(nick, "Hiba a felhasználó ellenőrzése közben.")
		return
	}

	if !exists {
		// A felhasználó nem található az adatbázisban
		return
	}

	// ✅ JAVÍTVA: Ellenőrizzük, hogy van-e már e-mail cím
	hasMail, err := p.Db.UserHasMail(nick)

	// 🔍 DEBUG: Nézzük meg mit ad vissza
	fmt.Printf("[DEBUG] UserHasMail('%s') returned: hasMail=%v, err=%v\n", nick, hasMail, err)

	if err != nil {
		fmt.Printf("[ERROR] Failed to check email for %s: %v\n", nick, err)
		p.Bot.SendMessage(nick, "Hiba az e-mail ellenőrzése közben.")
		return
	}

	// ✅ Ha már van e-mail, NE engedjük beállítani újra!
	if hasMail {
		p.Bot.SendMessage(nick, "❌ E-mail cím már létezik!")
		p.Bot.SendMessage(nick, "Használd a 'chgmail' parancsot a módosításhoz.")
		fmt.Printf("[INFO] %s tried to set email but already has one\n", nick)
		return
	}

	fmt.Printf("[DEBUG] User exists and has no email yet: %s\n", nick)

	// Mentés az adatbázisba
	err = p.Db.SetUserMail(nick, newMail)
	if err != nil {
		fmt.Printf("[DEBUG] Error saving email: %v\n", err)
		p.Bot.SendMessage(nick, "Hiba az e-mail mentése közben az adatbázisba.")
		return
	}

	fmt.Printf("[DEBUG] Email saved successfully for user: %s\n", nick)
	p.Bot.SendMessage(nick, "✅ E-mail cím sikeresen beállítva.")
}

// ==================================================
// Password change with e-mail code (Márkus, 2026-12-30): changing a
// password from IRC (or anywhere) requires a 6-digit code mailed to
// the registered address. Code: 10 minute expiry, max 5 attempts,
// only its hash is stored; code/password never logged. The new
// password is stored only as bcrypt hash while pending, and is
// never mailed in plaintext.

const passCodeTTL = 10 * time.Minute

// sendPassMail is injectable so tests mock SMTP (no live mail).
var sendPassMail = func(p *YnmAdminPlugin, to, subject, body string) error {
	return YnMModule.SendEmail(p.Cfg, to, subject, body)
}

// passNow is injectable for expiry tests.
var passNow = time.Now

func genPassCode() (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(1000000))
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%06d", n.Int64()), nil
}

// resolvePassAccount maps the sender to its central account by host
// (grouped nick ML -> Markus), falling back to an existing nick.
func (p *YnmAdminPlugin) resolvePassAccount(nick, hostmask string) string {
	if info, err := p.Db.GetUserInfoByHost(YnMModule.SimplifyHostmask(hostmask)); err == nil && info != nil {
		return info.Nick
	}
	if exists, err := p.Db.UserExists(nick); err == nil && exists {
		return nick
	}
	return ""
}

func isSixDigitCode(s string) bool {
	if len(s) != 6 {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// mailPassCode saves + mails a fresh code for account/purpose.
// Returns a user-facing error string, "" on success.
func (p *YnmAdminPlugin) mailPassCode(nick, hostmask, account, purpose, newPassHash string) string {
	email, err := p.Db.GetUserMail(account)
	if err != nil || email == "" {
		return "Nincs e-mail cím beállítva a fiókodhoz, kódot nem tudok küldeni. Állíts be privátban: setmail <email>"
	}
	code, err := genPassCode()
	if err != nil {
		return "Hiba a kód készítése közben."
	}
	ok, err := p.Db.SavePassChangeCode(account, purpose, code, newPassHash,
		"irc", YnMModule.SimplifyHostmask(hostmask), passNow(), passCodeTTL)
	if err != nil {
		return "Hiba a kód mentése közben."
	}
	if !ok {
		return "⛔ Túl sok kód-kérés, várj egy órát."
	}
	body := fmt.Sprintf("YnM-Go jelszócsere kódod: %s\n\nA kód 10 percig érvényes. Írd vissza PRIVÁTBA a botnak: chgpass %s\nHa nem te kérted, hagyd figyelmen kívül.", code, code)
	if purpose == "forgetpass" {
		body = fmt.Sprintf("YnM-Go jelszó-visszaállítás kódod: %s\n\nA kód 10 percig érvényes. Írd vissza PRIVÁTBA a botnak: forgetpass %s <uj_jelszo>\nHa nem te kérted, hagyd figyelmen kívül.", code, code)
	}
	if err := sendPassMail(p, email, "YnM-Go jelszócsere kód", body); err != nil {
		// Burn the pending code: it never reached the mailbox.
		_, _, _ = p.Db.VerifyPassChangeCode(account, purpose, code, passNow())
		return "Hiba történt az e-mail küldésekor, jelszó nem változott."
	}
	return ""
}

func passCodeStatusText(status YnMDb.PassCodeStatus) string {
	switch status {
	case YnMDb.PassCodeExpired:
		return "⏰ A kód lejárt, jelszó nem változott. Kérj újat."
	case YnMDb.PassCodeTooMany:
		return "⛔ Túl sok hibás kód, a kód érvénytelenítve. Kérj újat."
	case YnMDb.PassCodeWrong:
		return "⛔ Hibás kód, jelszó nem változott."
	default:
		return "⛔ Nincs érvényes kód. Előbb kérj kódot."
	}
}

func (p *YnmAdminPlugin) HandleChgPass(nick string, hostmask string, args []string, isPrivate bool) {
	if !isPrivate {
		p.Bot.SendMessage(nick, "⛔ A jelszó módosítása csak privát üzenetben lehetséges, csatornába jelszót/kódot ne írj. Privátban: chgpass <regi_jelszo> <uj_jelszo>")
		return
	}
	account := p.resolvePassAccount(nick, hostmask)
	if account == "" {
		p.Bot.SendMessage(nick, "Nem találom a fiókodat ehhez a hosthoz.")
		return
	}
	// Step 2: chgpass <6-digit code>  (or chgpass confirm <code>)
	code := ""
	if len(args) == 1 && isSixDigitCode(args[0]) {
		code = args[0]
	} else if len(args) == 2 && strings.EqualFold(args[0], "confirm") && isSixDigitCode(args[1]) {
		code = args[1]
	}
	if code != "" {
		newPassHash, status, err := p.Db.VerifyPassChangeCode(account, "chgpass", code, passNow())
		if err != nil {
			p.Bot.SendMessage(nick, "Hiba a kód ellenőrzése közben.")
			return
		}
		if status != YnMDb.PassCodeOK || newPassHash == "" {
			p.Bot.SendMessage(nick, passCodeStatusText(status))
			return
		}
		if err := p.Db.SetUserPassword(account, newPassHash); err != nil {
			p.Bot.SendMessage(nick, "Hiba az új jelszó mentése közben.")
			return
		}
		_ = p.Db.InvalidateOwnerConfirmations(account)
		p.Bot.SendMessage(nick, "✅ Jelszó sikeresen módosítva. Owner megerősítés újra kell veszélyes parancsokhoz: !owner <user> <jelszó> privátban.")
		return
	}
	// Step 1: chgpass <old> <new> -> verify old, mail code.
	if len(args) < 2 {
		p.Bot.SendMessage(nick, "Használat privátban: chgpass <regi_jelszo> <uj_jelszo> — emailben 6 jegyű kódot küldök, utána: chgpass <kód>")
		return
	}
	valid, err := p.Db.VerifyPassword(account, args[0])
	if err != nil {
		p.Bot.SendMessage(nick, "Hiba a régi jelszó ellenőrzése közben.")
		return
	}
	if !valid {
		p.Bot.SendMessage(nick, "Hibás a régi jelszó!")
		return
	}
	hash, err := HashPassword(args[1])
	if err != nil {
		p.Bot.SendMessage(nick, "Hiba az új jelszó hash-elése közben.")
		return
	}
	if msg := p.mailPassCode(nick, hostmask, account, "chgpass", hash); msg != "" {
		p.Bot.SendMessage(nick, msg)
		return
	}
	p.Bot.SendMessage(nick, "📧 6 jegyű kódot küldtem a regisztrált e-mail címedre. Írd vissza PRIVÁTBA 10 percen belül: chgpass <kód>")
}

// HandleForgetPass: forgetpass -> mail code; forgetpass <code>
// <newpass> -> set the new password. No plaintext password is mailed.
func (p *YnmAdminPlugin) HandleForgetPass(nick string, hostmask string, args []string, isPrivate bool) {
	if !isPrivate {
		p.Bot.SendMessage(nick, "⛔ Jelszó-visszaállítás csak privát üzenetben lehetséges.")
		return
	}
	account := p.resolvePassAccount(nick, hostmask)
	if account == "" {
		p.Bot.SendMessage(nick, "Nem találom a fiókodat ehhez a hosthoz.")
		return
	}
	if len(args) >= 2 && isSixDigitCode(args[0]) {
		_, status, err := p.Db.VerifyPassChangeCode(account, "forgetpass", args[0], passNow())
		if err != nil {
			p.Bot.SendMessage(nick, "Hiba a kód ellenőrzése közben.")
			return
		}
		if status != YnMDb.PassCodeOK {
			p.Bot.SendMessage(nick, passCodeStatusText(status))
			return
		}
		hash, err := HashPassword(args[1])
		if err != nil {
			p.Bot.SendMessage(nick, "Hiba az új jelszó hash-elése közben.")
			return
		}
		if err := p.Db.SetUserPassword(account, hash); err != nil {
			p.Bot.SendMessage(nick, "Hiba az új jelszó mentése közben.")
			return
		}
		_ = p.Db.InvalidateOwnerConfirmations(account)
		p.Bot.SendMessage(nick, "✅ Jelszó sikeresen módosítva.")
		return
	}
	count, err := p.Db.CountForgetPassInLast24Hours(account)
	if err != nil {
		return
	}
	if count >= 2 {
		p.Bot.SendMessage(nick, "⛔ Napi limit elérve, holnap próbáld újra.")
		return
	}
	if msg := p.mailPassCode(nick, hostmask, account, "forgetpass", ""); msg != "" {
		p.Bot.SendMessage(nick, msg)
		return
	}
	_ = p.Db.LogForgetPassAttempt(account)
	p.Bot.SendMessage(nick, "📧 6 jegyű kódot küldtem a regisztrált e-mail címedre. Írd vissza PRIVÁTBA 10 percen belül: forgetpass <kód> <uj_jelszo>")
}
