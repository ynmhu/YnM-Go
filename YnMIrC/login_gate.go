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

package YnMIrC

// Belépési szabály (Márkus kérése, 2026-12-28):
// amíg a teljes login be nem fejeződött (SASL 903, NickServ azonosítás,
// 396 logged-in, Undernet X + 396), a bot egyetlen csatornába sem lép
// be, a console szobába sem. A login előtt kért JOIN-ok sorba állnak,
// és login után mennek ki, a console szobával az élen. Ha az első
// 1 percben nem sikerül a login, csak a console szobába lép be
// hibajelzésre; más szobába login nélkül továbbra sem.

import (
	"log"
	"strings"
	"time"
)

const loginGateTimeout = 60 * time.Second

// consoleFallbackAfter: console chanba login nélkül csak ennyi
// sikertelen login-próbálkozás után léphet be (Márkus szabálya).
const consoleFallbackAfter = time.Minute

type loginGateStep struct {
	wait        time.Duration
	joinConsole bool
}

// loginGateSteps: 5 mp múlva login újra, összesen 1 perc után
// console fallback, utána ritkuló login újrapróbálkozás.
func loginGateSteps() []loginGateStep {
	return []loginGateStep{
		{5 * time.Second, false},
		{consoleFallbackAfter - 5*time.Second, true},
		{time.Minute, false},
		{2 * time.Minute, false},
		{5 * time.Minute, false},
		{10 * time.Minute, false},
	}
}

type pendingJoin struct {
	raw     string
	channel string
}

// loginRequired: kell-e azonosítás ezen a hálózaton.
func (c *Client) loginRequired() bool {
	if c.config == nil {
		return false
	}
	return c.useSASL || c.config.NickServLogin || c.config.Undernet.Enabled
}

func (c *Client) isConsoleChannel(channel string) bool {
	return c.config != nil && c.config.ConsoleChannel != "" &&
		strings.EqualFold(strings.TrimSpace(channel), strings.TrimSpace(c.config.ConsoleChannel))
}

// joinAllowedLocked: a hívó tartja a c.mu zárat (legalább olvasásra).
func (c *Client) joinAllowedLocked(channel string) bool {
	if !c.registered {
		return false
	}
	if !c.loginRequired() || c.authComplete {
		return true
	}
	// Login-before-join bekapcsolva: console szobába sem lépünk be
	// login előtt. Sorrend: csatlakozás -> login -> console -> többi.
	// (AutoJoinWithoutLogin=true esetén az opció ki van kapcsolva.)
	// Kifejezett config engedély esetén a régi viselkedés (alapból ki).
	if c.consoleFallbackJoined && c.isConsoleChannel(channel) {
		return true
	}
	return c.config != nil && c.config.AutoJoinWithoutLogin
}

// joinConsoleFallback: 1 perc sikertelen login után belépés csak a
// console szobába, egyszeri Warn jelzéssel #YnM-Debug felé. Utána
// csend, amíg a login nem sikerül.
func (c *Client) joinConsoleFallback(console string) {
	c.mu.Lock()
	already := c.consoleFallbackJoined
	c.consoleFallbackJoined = true
	c.mu.Unlock()
	if !c.InChannel(console) {
		log.Printf("⏳ 1 perc login nélkül: csak console szobába (%s) lépek be, ott várok loginra", console)
		_ = c.sendRawDirect("JOIN " + console)
	}
	if !already {
		c.ReportError("Warn", "belépett console chanba, de nem sikerült loginolni")
	}
}

// queueOrSendJoin: JOIN küldése, vagy sorba állítás loginig.
func (c *Client) queueOrSendJoin(raw, channel string) {
	c.mu.Lock()
	if c.joinAllowedLocked(channel) {
		c.mu.Unlock()
		_ = c.sendRawDirect(raw)
		return
	}
	for _, p := range c.pendingJoins {
		if strings.EqualFold(p.channel, channel) {
			c.mu.Unlock()
			return
		}
	}
	c.pendingJoins = append(c.pendingJoins, pendingJoin{raw: raw, channel: channel})
	registered, auth := c.registered, c.authComplete
	c.mu.Unlock()
	log.Printf("🔒 JOIN sorba állítva loginig: %s (registered=%v, login kész=%v, console=%q)",
		channel, registered, auth, c.config.ConsoleChannel)
}

// flushPendingJoins: az engedélyezett JOIN-ok kiküldése, console elöl.
func (c *Client) flushPendingJoins() {
	c.mu.Lock()
	var send, keep []pendingJoin
	for _, p := range c.pendingJoins {
		if c.joinAllowedLocked(p.channel) {
			send = append(send, p)
		} else {
			keep = append(keep, p)
		}
	}
	c.pendingJoins = keep
	c.mu.Unlock()
	// Console szoba mindig elsőként.
	for i, p := range send {
		if c.isConsoleChannel(p.channel) && i != 0 {
			send[0], send[i] = send[i], send[0]
			break
		}
	}
	for _, p := range send {
		log.Printf("📍 JOIN (login után): %s", p.channel)
		_ = c.sendRawDirect(p.raw)
	}
}

// markRegistered: 001 megérkezett; a szerver által visszaadott nick a
// valódi, pontos írásmód (pl. Docker), ezt tároljuk.
func (c *Client) markRegistered(actualNick string) {
	c.mu.Lock()
	c.registered = true
	c.loggedIn = true
	if actualNick != "" {
		c.nick = actualNick
	}
	auth := c.authComplete
	required := c.loginRequired()
	console := ""
	if c.config != nil {
		console = strings.TrimSpace(c.config.ConsoleChannel)
	}
	c.mu.Unlock()
	log.Printf("✅ 001 regisztráció kész, valódi nick: %s (login kész=%v, login kell=%v)",
		c.GetNick(), auth, required)
	if console != "" && (auth || !required || (c.config != nil && c.config.AutoJoinWithoutLogin)) {
		c.Join(console)
	}
	if auth || !required {
		if !required && !auth {
			c.markAuthComplete("001 (nincs azonosítás beállítva)")
		} else {
			c.flushPendingJoins()
		}
	}
}

// markAuthComplete: a teljes login befejeződött.
func (c *Client) markAuthComplete(source string) {
	c.mu.Lock()
	already := c.authComplete
	wasConsoleFallback := c.consoleFallbackJoined
	c.consoleFallbackJoined = false
	c.authComplete = true
	c.authFailed = false
	c.lastAuthError = ""
	c.lastLoginWarn = ""
	c.loginRetryCount = 0
	registered := c.registered
	c.mu.Unlock()
	if !already {
		log.Printf("✅ Login kész (%s), registered=%v — csatornák belépése engedélyezve", source, registered)
		if wasConsoleFallback {
			c.ReportError("info", "login sikerült, belép többi szobába")
		} else {
			c.ReportError("info", "Login kész ("+source+")")
		}
	}
	if registered {
		c.flushPendingJoins()
	}
}

// markAuthFailed: login hiba; login nélkül nincs belépés.
func (c *Client) markAuthFailed(source string) {
	c.mu.Lock()
	c.authFailed = true
	c.lastAuthError = source
	registered := c.registered
	consoleFallback := c.consoleFallbackJoined
	console := ""
	if c.config != nil {
		console = strings.TrimSpace(c.config.ConsoleChannel)
	}
	c.mu.Unlock()
	log.Printf("❌ Login sikertelen (%s) — login nélkül nem lépek be csatornákba", source)
	if !consoleFallback {
		c.ReportError("Error", "Login sikertelen: "+source)
	}
	if registered && console != "" {
		c.SendMessage(console, "❌ Login sikertelen ("+source+"), login nélkül nem lépek be a szobákba.")
	}
}

// IsAuthComplete: befejeződött-e a teljes login.
func (c *Client) IsAuthComplete() bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.authComplete
}

// loginGateWatchdog (Márkus szabálya): login-before-join esetén
// csatlakozás -> login -> console -> többi szoba. Ha login nem
// sikerül: 5 mp múlva login parancs újra; ha az első 1 percben
// akkor sem sikerül, csak console chanba lép be és ott vár, más szobába
// login nélkül nem lép be. Ezután login ritkán, backoffal
// (1m, 2m, 5m, 10m), restart/nickváltás/join-quit spam nélkül,
// ok logolva. Sikeres login után JOIN-ok automatikusan kimennek.
func (c *Client) loginGateWatchdog(gen int) {
	// Regisztrációra (001) várunk, onnan indul az ütemezés.
	for {
		c.mu.RLock()
		stale := gen != c.connectGen
		connected, registered, auth, required := c.connected, c.registered, c.authComplete, c.loginRequired()
		c.mu.RUnlock()
		if stale || !connected || auth || !required {
			return
		}
		if registered {
			break
		}
		time.Sleep(time.Second)
	}
	steps := loginGateSteps()
	for attempt := 0; ; attempt++ {
		step := steps[len(steps)-1]
		if attempt < len(steps) {
			step = steps[attempt]
		}
		time.Sleep(step.wait)
		c.mu.RLock()
		stale := gen != c.connectGen
		connected, auth, required, registered := c.connected, c.authComplete, c.loginRequired(), c.registered
		reason := c.lastAuthError
		console := ""
		autoJoin := false
		if c.config != nil {
			console = strings.TrimSpace(c.config.ConsoleChannel)
			autoJoin = c.config.AutoJoinWithoutLogin
		}
		c.mu.RUnlock()
		if stale || !connected || auth || !required {
			return
		}
		c.mu.RLock()
		xDone := c.undernetLoggedIn
		probePending := c.undernetXProbePending || c.undernetLoginPending
		c.mu.RUnlock()
		if xDone {
			// Már loginolva vagyunk (X auth OK), csak 396 hiányzik:
			// csendben várunk, nincs újra LOGIN, nincs Warn.
			// 20 mp után markUndernetLoggedIn elfogadja késznek.
			continue
		}
		if probePending {
			// X INFO ellenőrzés folyamatban: a probe kezeli a
			// csendes várakozást és az állapotváltozás jelzést.
			continue
		}
		if reason == "" {
			if c.config != nil && c.config.Undernet.Enabled {
				reason = "Undernet X login válasz nem érkezett, 396 hidden host nincs"
			} else {
				reason = "login válasz nem érkezett"
			}
		}
		c.mu.Lock()
		c.loginRetryCount++
		count := c.loginRetryCount
		c.mu.Unlock()
		next := steps[len(steps)-1].wait
		if attempt+1 < len(steps) {
			next = steps[attempt+1].wait
		}
		// Warn/console jelzés csak állapotváltozáskor, nem minden próbánál.
		c.mu.Lock()
		stateChanged := c.lastLoginWarn != reason
		if stateChanged {
			c.lastLoginWarn = reason
		}
		c.mu.Unlock()
		c.mu.RLock()
		consoleFallback := c.consoleFallbackJoined
		c.mu.RUnlock()
		if step.joinConsole && !autoJoin && registered && console != "" {
			c.joinConsoleFallback(console)
		} else if stateChanged && !consoleFallback {
			log.Printf("⏳ Login várakozás (%d. próbálkozás): %s — login parancs újra, következő próba %s múlva", count, reason, next)
			c.ReportError("Warn", "Login várakozás: "+reason+" (login újra, következő próba "+next.String()+" múlva)")
			if registered && console != "" && c.InChannel(console) {
				c.SendMessage(console, "⏳ Login várakozás: "+reason+". Login újrapróbálva, következő próba "+next.String()+" múlva.")
			}
		}
		c.retryLogin()
	}
}

// retryLogin: csak a login parancs újraküldése, reconnect nélkül.
func (c *Client) retryLogin() {
	if c.config == nil {
		return
	}
	if c.config.Undernet.Enabled {
		c.mu.RLock()
		loggedIn := c.undernetLoggedIn || c.authComplete
		probePending := c.undernetXProbePending || c.undernetLoginPending
		c.mu.RUnlock()
		if loggedIn || probePending {
			// Már loginolva, vagy X INFO ellenőrzés fut:
			// nincs újra LOGIN, nincs MODE spam.
			return
		}
		c.mu.Lock()
		c.undernetLoginSent = false
		c.mu.Unlock()
		c.UndernetLogin()
		return
	}
	if c.config.NickServLogin {
		c.IdentifyNickServ()
		return
	}
	// SASL csak reconnecttel próbálható újra; azt login hiba miatt
	// nem tesszük (spam), csak logolunk a watchdogban.
	log.Printf("⏳ SASL login újrapróbálás reconnect nélkül nem lehetséges, várakozás")
}

// LastAuthError: utolsó login hiba oka (titok nélkül), státuszhoz.
func (c *Client) LastAuthError() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.lastAuthError
}
