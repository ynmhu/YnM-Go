package YnMIrC

// Belépési szabály (Márkus kérése, 2026-12-28):
// amíg a teljes login be nem fejeződött (SASL 903, NickServ azonosítás,
// 396 logged-in, Undernet X + 396), a bot egyetlen csatornába sem lép
// be, csak a console szobába (config Console, fő botnál #YnM).
// A login előtt kért JOIN-ok sorba állnak, és login után mennek ki,
// a console szobával az élen. Login hiba / 60 mp időtúllépés esetén
// nincs belépés login nélkül: log + console jelzés + reconnect.

import (
	"log"
	"strings"
	"time"
)

const loginGateTimeout = 60 * time.Second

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
	if c.isConsoleChannel(channel) {
		return true
	}
	if !c.loginRequired() || c.authComplete {
		return true
	}
	// Kifejezett config engedély esetén a régi viselkedés (alapból ki).
	return c.config != nil && c.config.AutoJoinWithoutLogin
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
	if console != "" {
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
	c.authComplete = true
	c.authFailed = false
	registered := c.registered
	c.mu.Unlock()
	if !already {
		log.Printf("✅ Login kész (%s), registered=%v — csatornák belépése engedélyezve", source, registered)
	}
	if registered {
		c.flushPendingJoins()
	}
}

// markAuthFailed: login hiba; login nélkül nincs belépés.
func (c *Client) markAuthFailed(source string) {
	c.mu.Lock()
	c.authFailed = true
	registered := c.registered
	console := ""
	if c.config != nil {
		console = strings.TrimSpace(c.config.ConsoleChannel)
	}
	c.mu.Unlock()
	log.Printf("❌ Login sikertelen (%s) — login nélkül nem lépek be csatornákba", source)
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

// loginGateWatchdog: 60 mp alatt nincs kész login -> jelzés + reconnect.
func (c *Client) loginGateWatchdog(gen int) {
	time.Sleep(loginGateTimeout)
	c.mu.RLock()
	stale := gen != c.connectGen
	connected, auth, required, registered := c.connected, c.authComplete, c.loginRequired(), c.registered
	console := ""
	if c.config != nil {
		console = strings.TrimSpace(c.config.ConsoleChannel)
	}
	c.mu.RUnlock()
	if stale || !connected || auth || !required {
		return
	}
	log.Printf("❌ Login időtúllépés (%s): login nélkül nem lépek be, újrapróbálkozom reconnecttel", loginGateTimeout)
	if registered && console != "" {
		c.SendMessage(console, "❌ Login időtúllépés (60 mp), login nélkül nem lépek be a szobákba. Újrapróbálkozom.")
	}
	if c.OnLoginFailed != nil {
		c.OnLoginFailed("login timeout")
	}
	c.Disconnect(false)
}
