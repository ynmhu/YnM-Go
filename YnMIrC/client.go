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

import (
	"crypto/tls"
	"fmt"
	"log"
	"net"
	"sort"
	"strings"
	"time"

	"git.ynm.hu/markus/YnM-Go/YnMConfig"
	"git.ynm.hu/markus/YnM-Go/YnMDebug"
)

// ─────────────────────── Konstruktor ─────────────────────────

func NewClient(cfg *YnMConfig.Config) *Client {
	c := &Client{
		config:          cfg,
		disconnectChan:  make(chan struct{}, 1),
		useSASL:         cfg.UseSASL,
		saslUser:        cfg.SASLUser,
		saslPass:        cfg.SASLPass,
		channels:        make(map[string]*Channel),
		nick:            cfg.NickName,
		sendQueue:       make(chan string, 100),
		sendDone:        make(chan struct{}),
		whoisData:       make(map[string]*WhoisData),
		whoisChannels:   make(map[string][]chan *WhoisData),
		whoBotPrefix:    make(map[string]string),
		activeBatches:   make(map[string]string),
		channelJoinedAt: make(map[string]time.Time),
		//messageDelay:   time.Duration(client.messageDelay) * time.Millisecond,
		messageDelay: 1 * time.Second,
	}

	// Start send queue handler
	go c.sendQueueHandler()

	// Start reconnect loop if enabled
	if cfg.ReconnectOnDisconnect > 0 {
		go c.reconnectLoop()
	}
	return c
}

// ─────────────────────── Configuration and State ─────────────────────────

func (c *Client) Config() *YnMConfig.Config {
	return c.config
}
func normalizeChannel(name string) string {
	return strings.ToLower(name)
}

func (c *Client) GetConfig() *YnMConfig.Config {
	c.mu.Lock()
	defer c.mu.Unlock()

	// Make a copy to prevent external modifications
	cfgCopy := *c.config

	// Set default version if empty
	if cfgCopy.Version == "" {
		cfgCopy.Version = "1.0.0" // Your default version here
	}

	return &cfgCopy
}

func (c *Client) GetNick() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.nick
}
func (c *Client) GetLoggedUsers() map[string]bool {
	// Return a map of logged users if you track them
	// For now, return empty map or implement user tracking
	return make(map[string]bool)
}

func (c *Client) GetJoinedChannels() map[string]*Channel {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.channels
}

func (c *Client) IsLoggedIn() bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.loggedIn
}

func (c *Client) IsConnected() bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.connected
}

// IsRegistered: true only after IRC registration (001 welcome).
// TCP alone (e.g. plain socket to a TLS port) is NOT online.
func (c *Client) IsRegistered() bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.connected && c.registered
}

func (c *Client) GetStartedAt() time.Time {
	return c.startedAt
}

func (c *Client) IsChannel(name string) bool {
	return len(name) > 0 && (name[0] == '#' || name[0] == '&' || name[0] == '+' || name[0] == '!')
}

func (c *Client) Channels() map[string]*Channel {
	return c.channels
}

func (c *Client) IsTLS() bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.conn == nil {
		return false
	}
	_, ok := c.conn.(*tls.Conn)
	return ok
}
func (c *Client) GetDisconnectChan() <-chan struct{} {
	return c.disconnectChan
}

// ─────────────────────── Channel Management ─────────────────────────

func (c *Client) GetChannels() []string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	channels := make([]string, 0, len(c.channels))
	for _, ch := range c.channels {
		// Pontos írásmód (#YnM), nem a kisbetűs map kulcs.
		channels = append(channels, ch.Name)
	}
	sort.Strings(channels)
	return channels
}

func (c *Client) GetChannelUsers(channel string) []string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	key := strings.ToLower(channel)
	if ch, exists := c.channels[key]; exists {
		return ch.GetUserList()
	}
	return nil
}

func (c *Client) GetUserModes(channel, nick string) string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	key := strings.ToLower(channel)
	if ch, exists := c.channels[key]; exists {
		if user, userExists := ch.GetUser(nick); userExists {
			return user.Modes
		}
	}
	return ""
}

// IsOpInChannel: a bot saját op joga az adott csatornában (o/q/a).
func (c *Client) IsOpInChannel(channel string) bool {
	modes := c.GetUserModes(channel, c.GetNick())
	return strings.ContainsAny(modes, "oqa")
}

// InChannel: bent van-e a bot a csatornában (saját user szerepel benne).
func (c *Client) InChannel(channel string) bool {
	for _, u := range c.GetChannelUsers(channel) {
		if strings.EqualFold(u, c.GetNick()) {
			return true
		}
	}
	return false
}

// SetConsoleChannel: console csatorna online cseréje (slave panelről):
// új console-ba azonnal belép (login előtt is szabad), régiből nem lép ki.
func (c *Client) SetConsoleChannel(channel string) {
	channel = strings.TrimSpace(channel)
	if channel == "" || c.config == nil {
		return
	}
	c.config.ConsoleChannel = channel
	log.Printf("📟 Console csatorna online állítva: %s", channel)
	c.Join(channel)
}

func (c *Client) GetChannelUserHostmask(channel, nick string) string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	key := strings.ToLower(channel)
	if ch, exists := c.channels[key]; exists {
		if user, userExists := ch.GetUser(nick); userExists {
			if user.Hostmask != "" {
				return user.Hostmask
			}
		}
	}
	return nick + "!*@*" // fallback
}

func (c *Client) getOrCreateChannel(name string) *Channel {
	key := strings.ToLower(name)
	if ch, exists := c.channels[key]; exists {
		return ch
	}
	ch := NewChannel(name)
	ch.Name = name // eredeti, esetérzékeny név tárolása
	c.channels[key] = ch
	return ch
}

// ─────────────────────── Connection Management ─────────────────────────

func (c *Client) Connect() error {
	var conn net.Conn
	var err error
	var tlsConfig *tls.Config

	server := c.config.Server
	port := c.config.Port
	if c.config.UseTLS && c.config.TLSPort != "" {
		port = c.config.TLSPort
	}

	addr := server + ":" + port

	if c.config.UseTLS {
		serverName := c.config.TLSServerName
		if serverName == "" {
			serverName = server
		}
		tlsConfig = &tls.Config{
			ServerName: serverName,
			MinVersion: tls.VersionTLS12,
		}

		if c.config.TLSCert != "" && c.config.TLSKey != "" {
			cert, certErr := tls.LoadX509KeyPair(c.config.TLSCert, c.config.TLSKey)
			if certErr == nil {
				tlsConfig.Certificates = []tls.Certificate{cert}
			} else {
				fmt.Printf("⚠️ TLS cert/key betöltési hiba: %v\n", certErr)
			}
		}

		dialer := &net.Dialer{Timeout: 15 * time.Second}
		conn, err = tls.DialWithDialer(dialer, "tcp", addr, tlsConfig)
	} else {
		conn, err = net.DialTimeout("tcp", addr, 15*time.Second)
	}
	if err != nil {
		return fmt.Errorf("kapcsolódási hiba: %v", err)
	}

	c.mu.Lock()
	if c.conn != nil {
		c.conn.Close()
	}
	c.conn = conn
	c.connected = true
	c.loggedIn = false
	c.registered = false
	c.authComplete = false
	c.authFailed = false
	c.consoleFallbackJoined = false
	// Új kapcsolat: Undernet X login újra kell, különben a régi
	// undernetLoginSent=true miatt login soha nem megy ki újra és
	// a login-gate watchdog végtelen reconnect loopba visz.
	c.undernetLoginSent = false
	c.undernetLoggedIn = false
	c.undernetXOnline = false
	c.undernetXProbePending = false
	c.undernetLoginPending = false
	c.undernetAuthAt = time.Time{}
	c.lastLoginWarn = ""
	c.pendingJoins = nil
	c.connectGen++
	gen := c.connectGen
	c.reconnecting = false
	c.connectedAt = time.Now()
	c.activeBatches = make(map[string]string)
	c.channelJoinedAt = make(map[string]time.Time)
	c.capHistoryRequested = true
	c.capFallbackTried = false
	c.mu.Unlock()

	go c.readLoop()
	go c.loginGateWatchdog(gen)

	if c.config.ServerPassword != "" {
		c.SendRaw("PASS " + c.config.ServerPassword)
	}
	// batch + server-time: így a szerver (pl. Ergo autoreplay-on-join)
	// megjelöli a belépés előtti, visszajátszott üzeneteket, és a bot
	// nem futtatja le őket újra parancsként (pl. régi "!kapu nyit").
	// A NICK/USER azonnal megy: ha a szerver nem ismeri a CAP-et,
	// a regisztráció akkor is halad; NAK esetén handleSASL visszaesik
	// csak-sasl kérésre, illetve CAP END-del zár.
	caps := "batch server-time"
	if c.useSASL {
		caps += " sasl"
	}
	c.SendRaw("CAP REQ :" + caps)
	c.SendRaw(fmt.Sprintf("NICK %s", c.config.NickName))
	c.SendRaw(fmt.Sprintf("USER %s 0 * :%s", c.config.UserName, c.config.RealName))

	if c.OnConnect != nil {
		c.OnConnect()
	}
	return nil
}

func (c *Client) Disconnect(manual bool) {
	c.DisconnectWithReason(manual, "Client disconnecting")
}

func (c *Client) DisconnectWithReason(manual bool, reason string) {
	if reason == "" {
		reason = "Client disconnecting"
	}
	c.mu.Lock()
	c.manualDisconnect = manual
	wasConnected := c.connected || c.conn != nil

	if c.conn != nil {
		c.conn.Write([]byte("QUIT :" + reason + "\r\n"))
		c.conn.Close()
		c.conn = nil
	}
	c.connected = false
	c.loggedIn = false
	c.registered = false
	c.authComplete = false
	c.consoleFallbackJoined = false
	c.undernetLoginSent = false
	c.undernetLoggedIn = false
	c.undernetXOnline = false
	c.undernetXProbePending = false
	c.undernetLoginPending = false
	c.undernetAuthAt = time.Time{}
	c.lastLoginWarn = ""
	c.pendingJoins = nil
	c.connectGen++
	c.channels = make(map[string]*Channel)
	c.mu.Unlock()

	// Csak akkor jelezzük az auto reconnectet, ha nem manuális és
	// tényleg volt kapcsolat: a readLoop/watchdog/write-error
	// többszörös Disconnect hívása nem indíthat párhuzamos
	// reconnecteket (nick ütközés, join/quit spam).
	if !manual && wasConnected {
		select {
		case c.disconnectChan <- struct{}{}:
		default:
		}
	}
}
func (c *Client) reconnectLoop() {
	for range c.disconnectChan {
		c.mu.Lock()
		if c.manualDisconnect {
			c.manualDisconnect = false
			c.reconnecting = false
			c.mu.Unlock()
			continue
		}
		if c.reconnecting || c.connected {
			c.mu.Unlock()
			continue
		}
		c.reconnecting = true
		c.mu.Unlock()

		log.Println("🔄 Újracsatlakozás...")
		delay := c.config.ReconnectOnDisconnect
		if delay < time.Second {
			delay = 5 * time.Second
		}
		for {
			time.Sleep(delay)
			if err := c.Connect(); err == nil {
				log.Println("✔️ Újracsatlakozás sikeres")
				c.mu.Lock()
				c.reconnecting = false
				c.mu.Unlock()
				break
			} else {
				log.Printf("❌ Újracsatlakozás hiba: %v (következő próba %s múlva)", err, delay)
			}
			delay *= 2
			if delay > 60*time.Second {
				delay = 60 * time.Second
			}
		}
	}
}

// ─────────────────────── Message Sending ─────────────────────────

func (c *Client) sendQueueHandler() {
	for {
		select {
		case msg, ok := <-c.sendQueue:
			if !ok {
				return
			}
			c.sendRawDirect(msg)
			// Rate limiting
			time.Sleep(c.messageDelay)
		case <-c.sendDone:
			return
		}
	}
}

func (c *Client) sendRawDirect(msg string) error {
	c.mu.RLock()
	conn := c.conn
	connected := c.connected
	c.mu.RUnlock()

	if !connected || conn == nil {
		return fmt.Errorf("not connected")
	}

	_, err := conn.Write([]byte(msg + "\r\n"))
	if err != nil {
		log.Printf("❌ Write hiba: %v", err)
		go c.Disconnect(false)
		return err
	}

	return nil
}

func (c *Client) SendRaw(msg string) error {
	// Some plugins answer with a raw PRIVMSG/NOTICE instead of
	// SendMessage. Route those through the same command reply route so
	// a slave-origin answer never leaves on the main connection.
	upper := strings.ToUpper(msg)
	// Login kapu: nyers JOIN sem mehet ki login előtt (csak console).
	if strings.HasPrefix(upper, "JOIN ") {
		rest := strings.TrimSpace(msg[len("JOIN "):])
		channel := strings.Fields(rest)[0]
		channel = strings.Split(channel, ",")[0]
		c.queueOrSendJoin(msg, channel)
		return nil
	}
	// Undernet X védelem: üres/username nélküli INFO vagy LOGIN
	// parancs soha ne menjen ki (X SYNTAX hibát adna).
	if strings.Contains(upper, "X@CHANNELS.UNDERNET.ORG") {
		parts := strings.Fields(msg)
		// PRIVMSG X@... :LOGIN user pass  /  :INFO user
		cmd := ""
		if i := strings.Index(msg, " :"); i >= 0 {
			f := strings.Fields(msg[i+2:])
			if len(f) > 0 {
				cmd = strings.ToUpper(f[0])
				if (cmd == "INFO" && len(f) < 2) || (cmd == "LOGIN" && len(f) < 3) {
					log.Printf("⛔ X parancs blokkolva (hiányzó username): %s", cmd)
					return nil
				}
			}
		}
		_ = parts
	}
	for _, command := range []string{"PRIVMSG ", "NOTICE "} {
		if strings.HasPrefix(upper, command) {
			rest := msg[len(command):]
			idx := strings.Index(rest, " :")
			if idx > 0 {
				target := strings.TrimSpace(rest[:idx])
				text := rest[idx+2:]
				if c.routeReply(target, text, command == "NOTICE ") {
					return nil
				}
				// Bot's own public channel line (e.g. forum plugin
				// via raw PRIVMSG): mirror to WhatsApp like
				// SendMessageDirect does (Markus, 2026-12-31).
				// Private nick targets never fire the hook.
				c.fireOutgoingChannelHooks(target, text)
			}
			break
		}
	}
	return c.sendRawDirect(msg)
}

// fireOutgoingChannelHooks notifies WhatsApp relay (and other
// outgoing hooks) about a bot channel message. Channel targets
// only; private replies stay private.
func (c *Client) fireOutgoingChannelHooks(target, text string) {
	if !(strings.HasPrefix(target, "#") || strings.HasPrefix(target, "&")) {
		return
	}
	if c.OnOutgoingChannelMessage != nil {
		go c.OnOutgoingChannelMessage(target, text)
	}
	for _, h := range c.OutgoingHooks {
		go h(target, text)
	}
}

// SendMessage sends a PRIVMSG, unless an active command reply route
// consumes it (slave-origin replies must leave through the slave bot).
func (c *Client) SendMessage(target, text string) {
	if c.routeReply(target, text, false) {
		return
	}
	c.SendMessageDirect(target, text)
}

// SendNotice sends a NOTICE, with the same reply-route handling.
func (c *Client) SendNotice(target, text string) {
	if c.routeReply(target, text, true) {
		return
	}
	c.SendNoticeDirect(target, text)
}

// SendMessageDirect always sends on this connection, bypassing reply
// routes. Dispatchers use it for the final, already-routed answer.
// Channel messages also fire OnOutgoingChannelMessage (WhatsApp relay).
func (c *Client) SendMessageDirect(target, text string) {
	c.sendTextDirect("PRIVMSG", target, text, true)
}

// SendMessageDirectNoRelay sends without firing the outgoing relay
// hook. Transports use it for messages relayed INTO IRC, so they do
// not loop back to the originating transport.
func (c *Client) SendMessageDirectNoRelay(target, text string) {
	c.sendTextDirect("PRIVMSG", target, text, false)
}

// SendNoticeDirect always sends a NOTICE on this connection.
func (c *Client) SendNoticeDirect(target, text string) {
	c.sendTextDirect("NOTICE", target, text, true)
}

func (c *Client) sendTextDirect(command, target, text string, relay bool) {
	if relay {
		// Async inside: hook may queue/sleep, must not block sending.
		c.fireOutgoingChannelHooks(target, text)
	}
	c.messageMutex.Lock()
	defer c.messageMutex.Unlock()

	if !c.lastMessageTime.IsZero() {
		elapsed := time.Since(c.lastMessageTime)
		if elapsed < c.messageDelay {
			time.Sleep(c.messageDelay - elapsed)
		}
	}

	const maxLength = 500

	if len(text) <= maxLength {
		c.sendRawDirect(fmt.Sprintf("%s %s :%s", command, target, text))
		c.lastMessageTime = time.Now()
		return
	}

	for len(text) > 0 {
		end := maxLength
		if end > len(text) {
			end = len(text)
		}

		if end < len(text) {
			lastSpace := strings.LastIndex(text[:end], " ")
			if lastSpace > end/2 {
				end = lastSpace
			}
		}

		c.sendRawDirect(fmt.Sprintf("%s %s :%s", command, target, text[:end]))
		text = strings.TrimSpace(text[end:])
		c.lastMessageTime = time.Now()

		if len(text) > 0 {
			time.Sleep(c.messageDelay)
		}
	}
}

// ─────────────────────── Channel Operations ─────────────────────────

func (c *Client) Join(channel string) {
	c.JoinWithKey(channel, "")
}

func (c *Client) JoinWithKey(channel, key string) {
	if !c.IsChannel(channel) {
		return
	}

	c.mu.RLock()
	_, alreadyIn := c.channels[strings.ToLower(channel)]
	c.mu.RUnlock()

	if !alreadyIn {
		raw := "JOIN " + channel
		if key != "" {
			raw += " " + key
		}
		c.queueOrSendJoin(raw, channel)
	}
}

// HoldRejoin suppresses the console-channel auto-rejoin watchdog for
// an intentional cycle part until the delay elapses.
func (c *Client) HoldRejoin(channel string, d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.rejoinHold == nil {
		c.rejoinHold = make(map[string]time.Time)
	}
	c.rejoinHold[strings.ToLower(channel)] = time.Now().Add(d)
}

func (c *Client) rejoinHeld(channel string) bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	until, ok := c.rejoinHold[strings.ToLower(channel)]
	return ok && time.Now().Before(until)
}

func (c *Client) Part(channel string, reason string) {
	if !c.IsChannel(channel) {
		return
	}

	c.mu.Lock()
	key := strings.ToLower(channel)
	delete(c.channels, key)
	c.mu.Unlock()

	if reason != "" {
		c.SendRaw(fmt.Sprintf("PART %s :%s", channel, reason))
	} else {
		c.SendRaw("PART " + channel)
	}

	if c.OnChannelParted != nil {
		c.OnChannelParted(channel)
	}
}

// ─────────────────────── WHOIS Handling ─────────────────────────

func (c *Client) GetWhoisData(nick string) *WhoisData {
	nickKey := strings.ToLower(strings.TrimSpace(nick))
	respChan := make(chan *WhoisData, 1)

	c.whoisMutex.Lock()
	if c.whoisChannels == nil {
		c.whoisChannels = make(map[string][]chan *WhoisData)
	}
	c.whoisChannels[nickKey] = append(c.whoisChannels[nickKey], respChan)
	c.whoisMutex.Unlock()

	// WHOIS küldése a lock UTÁN
	c.SendRawSilent(fmt.Sprintf("WHOIS %s", nickKey))

	select {
	case data := <-respChan:
		return data
	case <-time.After(5 * time.Second):
		// cleanup
		c.whoisMutex.Lock()
		if chans, ok := c.whoisChannels[nickKey]; ok {
			newChans := make([]chan *WhoisData, 0, len(chans))
			for _, ch := range chans {
				if ch != respChan {
					newChans = append(newChans, ch)
				}
			}
			if len(newChans) == 0 {
				delete(c.whoisChannels, nickKey)
			} else {
				c.whoisChannels[nickKey] = newChans
			}
		}
		c.whoisMutex.Unlock()

		close(respChan)
		return nil
	}
}

func (c *Client) GetWhoisChannel(nick string) chan *WhoisData {
	nickKey := strings.ToLower(strings.TrimSpace(nick))

	c.whoisMutex.Lock()
	defer c.whoisMutex.Unlock()

	if c.whoisChannels == nil {
		c.whoisChannels = make(map[string][]chan *WhoisData)
	}

	respChan := make(chan *WhoisData, 1)
	c.whoisChannels[nickKey] = append(c.whoisChannels[nickKey], respChan)

	return respChan
}

func (c *Client) CleanupWhoisChannel(nick string) {
	nickKey := strings.ToLower(strings.TrimSpace(nick))

	c.whoisMutex.Lock()
	defer c.whoisMutex.Unlock()

	if c.whoisChannels != nil {
		delete(c.whoisChannels, nickKey)
	}
}

func (c *Client) RequestWhois(nick string) {
	nickKey := strings.ToLower(strings.TrimSpace(nick))
	c.SendRawSilent("WHOIS " + nickKey)
}

func (c *Client) HandleWhoisData(whois *WhoisData) {
	nickKey := strings.ToLower(strings.TrimSpace(whois.Nick))

	c.whoisMutex.Lock()
	chans, ok := c.whoisChannels[nickKey]
	if ok {
		delete(c.whoisChannels, nickKey)
	}
	c.whoisMutex.Unlock()

	if ok {
		for _, ch := range chans {
			select {
			case ch <- whois:
			default:
			}
			close(ch)
		}
	}
}

// ─────────────────────── NickServ Authentication ─────────────────────────

func (c *Client) IdentifyNickServ() error {
	if !c.config.NickServLogin { // ← JAVÍTÁS
		return nil
	}
	if c.config.NickservBotnick == "" || c.config.NickservNick == "" || c.config.NickservPass == "" {
		return fmt.Errorf("NickServ adatok hiányoznak a konfigurációból")
	}
	// Non-blocking authentication
	go func() {
		time.Sleep(3 * time.Second)
		// Change to registered nick if needed
		if c.GetNick() != c.config.NickservNick {
			nickChangeCmd := fmt.Sprintf("NICK %s", c.config.NickservNick)
			if err := c.SendRaw(nickChangeCmd); err != nil {
				fmt.Printf("❌ Nem sikerült nicket váltani: %v\n", err)
			}
		}
		// Identify
		identifyCmd := fmt.Sprintf("PRIVMSG %s :IDENTIFY %s %s",
			c.config.NickservBotnick, c.config.NickservNick, c.config.NickservPass)
		if err := c.SendRaw(identifyCmd); err != nil {
			fmt.Printf("❌ Nem sikerült azonosítani: %v\n", err)
			if c.OnLoginFailed != nil {
				c.OnLoginFailed("Nem sikerült azonosítani: " + err.Error())
			}
		}
	}()
	return nil
}

// ─────────────────────── Undernet Authentication ─────────────────────────
// UndernetLogin: LOGIN csak akkor megy ki, ha X online.
// Előbb /msg X info ellenőrzés; ha X nem válaszol 5 mp-en belül,
// csendben várunk, INFO újraellenőrzés backoffal: 1, 5, 10, 30,
// majd 60 percenként, amíg login nem sikerül. Login siker után
// a backoff resetelődik (új probe az elejéről indul).
// Warn csak állapotváltozáskor (első sikertelenség, majd helyreállás).
// Ha már loginolva vagyunk (X auth OK vagy 396), semmit nem küldünk.
func (c *Client) UndernetLogin() {
	cfg := c.config.Undernet
	if !cfg.Enabled {
		return
	}
	c.mu.RLock()
	already := c.undernetLoggedIn || c.authComplete
	xOnline := c.undernetXOnline
	c.mu.RUnlock()
	if already {
		return
	}
	if cfg.Modes != "" {
		go func() {
			time.Sleep(1 * time.Second)
			c.mu.RLock()
			done := c.undernetLoggedIn || c.authComplete
			c.mu.RUnlock()
			if done {
				return
			}
			_ = c.SendRaw(fmt.Sprintf("MODE %s %s", c.GetNick(), cfg.Modes))
		}()
	}
	if cfg.Username == "" || cfg.Password == "" {
		YnMDebug.Log("🔍 DEBUG: No login credentials, skipping X login")
		return
	}
	if xOnline {
		c.sendUndernetLogin()
		return
	}
	c.mu.Lock()
	if c.undernetXProbePending {
		c.undernetLoginPending = true
		c.mu.Unlock()
		return
	}
	c.undernetXProbePending = true
	c.undernetLoginPending = true
	gen := c.connectGen
	c.mu.Unlock()
	c.probeUndernetX(gen)
}

// undernetXProbeDelays: INFO újraellenőrzési várakozások percben,
// az utolsó (60) ismétlődik, amíg X elérhető nem lesz / login kész.
var undernetXProbeDelays = []time.Duration{
	1 * time.Minute,
	5 * time.Minute,
	10 * time.Minute,
	30 * time.Minute,
	60 * time.Minute,
}

func undernetXProbeDelay(attempt int) time.Duration {
	if attempt < 0 {
		attempt = 0
	}
	if attempt >= len(undernetXProbeDelays) {
		return undernetXProbeDelays[len(undernetXProbeDelays)-1]
	}
	return undernetXProbeDelays[attempt]
}

// probeUndernetX: INFO küldése X-nek, válaszra várás.
// Válasz esetén noteUndernetXOnline küldi a LOGIN-t.
func (c *Client) probeUndernetX(gen int) {
	cfg := c.config.Undernet
	_ = c.SendRaw(fmt.Sprintf("PRIVMSG X@channels.undernet.org :INFO %s", cfg.Username))
	log.Printf("📤 Undernet X INFO ellenőrzés elküldve (user: %s)", cfg.Username)
	go func() {
		warned := false
		attempt := 0
		for {
			time.Sleep(5 * time.Second)
			c.mu.RLock()
			stale := gen != c.connectGen
			connected, online, logged, auth := c.connected, c.undernetXOnline, c.undernetLoggedIn, c.authComplete
			c.mu.RUnlock()
			if stale || !connected || online || logged || auth {
				return
			}
			if !warned {
				warned = true
				c.mu.Lock()
				c.lastLoginWarn = "Undernet X nem válaszolt INFO-ra"
				c.mu.Unlock()
				log.Printf("⏳ Undernet X nem válaszolt INFO-ra, csendben várok, újraellenőrzés backoffal: 1/5/10/30/60 perc")
				c.ReportError("Warn", "Undernet X nem válaszolt INFO-ra (X valószínűleg nem elérhető), LOGIN nem küldve, csendes újraellenőrzés 1/5/10/30/60 percenként")
			}
			// Backoff: 1, 5, 10, 30, majd 60 perc, spam nélkül.
			delay := undernetXProbeDelay(attempt)
			attempt++
			log.Printf("⏳ Undernet X INFO következő ellenőrzés %s múlva", delay)
			time.Sleep(delay)
			c.mu.RLock()
			stale = gen != c.connectGen
			connected, online, logged, auth = c.connected, c.undernetXOnline, c.undernetLoggedIn, c.authComplete
			c.mu.RUnlock()
			if stale || !connected || online || logged || auth {
				return
			}
			_ = c.SendRaw(fmt.Sprintf("PRIVMSG X@channels.undernet.org :INFO %s", cfg.Username))
			log.Printf("📤 Undernet X INFO újraellenőrzés elküldve")
		}
	}()
}

// noteUndernetXOnline: X válaszolt (NOTICE/PRIVMSG), online van.
// Ha LOGIN-ra vártunk, most küldjük. Helyreálláskor egy info jelzés.
func (c *Client) noteUndernetXOnline() {
	c.mu.Lock()
	wasWarned := c.lastLoginWarn == "Undernet X nem válaszolt INFO-ra"
	c.undernetXOnline = true
	c.undernetXProbePending = false
	pending := c.undernetLoginPending
	logged, auth := c.undernetLoggedIn, c.authComplete
	if wasWarned {
		c.lastLoginWarn = ""
	}
	c.mu.Unlock()
	if wasWarned {
		log.Printf("✅ Undernet X újra elérhető (INFO válasz megérkezett)")
		c.ReportError("info", "Undernet X újra elérhető, LOGIN küldése")
	}
	if pending && !logged && !auth {
		c.sendUndernetLogin()
	}
}

// sendUndernetLogin: maga a LOGIN parancs, csak loginolatlan állapotban.
func (c *Client) sendUndernetLogin() {
	cfg := c.config.Undernet
	c.mu.Lock()
	if c.undernetLoggedIn || c.authComplete {
		c.undernetLoginPending = false
		c.mu.Unlock()
		return
	}
	c.undernetLoginPending = false
	c.undernetXProbePending = false
	c.mu.Unlock()
	loginCmd := fmt.Sprintf(
		"PRIVMSG X@channels.undernet.org :LOGIN %s %s",
		cfg.Username, cfg.Password,
	)
	if err := c.SendRaw(loginCmd); err != nil {
		return
	}
	log.Printf("📤 Undernet X login parancs elküldve (user: %s)", cfg.Username)
}

// markUndernetLoggedIn: X auth sikeres. 396 hidden hostra várunk,
// de ha 20 mp-en belül nem érkezik, az X auth-ot elfogadjuk
// kész loginnak: nincs újra LOGIN, nincs Warn spam.
func (c *Client) markUndernetLoggedIn(source string) {
	c.mu.Lock()
	already := c.undernetLoggedIn
	c.undernetLoggedIn = true
	c.undernetXOnline = true
	c.undernetXProbePending = false
	c.undernetLoginPending = false
	c.undernetAuthAt = time.Now()
	c.lastLoginWarn = ""
	gen := c.connectGen
	auth := c.authComplete
	c.mu.Unlock()
	if already || auth {
		return
	}
	log.Printf("✅ Undernet X auth OK (%s). 396 hidden hostra várok.", source)
	if c.config != nil && c.config.Undernet.Modes != "" {
		_ = c.SendRaw(fmt.Sprintf("MODE %s %s", c.GetNick(), c.config.Undernet.Modes))
	}
	go func() {
		time.Sleep(20 * time.Second)
		c.mu.RLock()
		stale := gen != c.connectGen
		connected, logged, auth := c.connected, c.undernetLoggedIn, c.authComplete
		c.mu.RUnlock()
		if stale || !connected || !logged || auth {
			return
		}
		log.Printf("✅ Undernet X auth kész, 396 nem érkezett 20 mp alatt, login elfogadva")
		c.markAuthComplete("Undernet X auth OK (396 nélkül)")
		if c.OnLoginSuccess != nil {
			c.OnLoginSuccess()
		}
	}()
}

func (c *Client) handleNotice(prefix, target, message string) {
	// Csak az X szolgáltatás üzenetei
	if strings.Contains(prefix, "cservice@undernet.org") {
		// Sikeres login
		if strings.Contains(message, "*SUCCESS*") {
			c.SetUndernetAuthenticated(true)
			YnMDebug.Log("✅ Undernet X login successful (flag set)")
		}

		// Sikertelen login
		if strings.Contains(message, "Invalid password") || strings.Contains(message, "*FAILED*") {
			c.SetUndernetAuthenticated(false)
			YnMDebug.Log("❌ Undernet X login failed (flag set)")
		}

		// Sikertelen login
		if strings.Contains(message, "Invalid password") || strings.Contains(message, "*FAILED*") {
			c.SetUndernetAuthenticated(false)
			YnMDebug.Log("❌ Undernet X login failed (flag set)")
		}
	}
}

func (c *Client) IsUndernetAuthenticated() bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.undernetLoggedIn
}

func (c *Client) SetUndernetAuthenticated(status bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.undernetLoggedIn = status
}

// Opcionális: Getter az eredeti undernetLoggedIn mezőhöz
func (c *Client) GetUndernetLoggedIn() bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.undernetLoggedIn
}

// ─────────────────────── Event Handlers ─────────────────────────

func (c *Client) AddHandler(event string, handler func(*Client, Message)) {
	existingHandler := c.OnMessage

	c.OnMessage = func(msg Message) {
		if existingHandler != nil {
			existingHandler(msg)
		}

		if msg.Command == event {
			handler(c, msg)
		}
	}
}

// ─────────────────────── Cleanup ─────────────────────────
func (c *Client) SendRawSilent(message string) error {
	c.mu.RLock()
	conn := c.conn
	connected := c.connected
	c.mu.RUnlock()

	if !connected || conn == nil {
		return fmt.Errorf("not connected")
	}

	// Send directly without going through sendQueue and without any logging
	_, err := conn.Write([]byte(message + "\r\n"))
	return err
}
func (c *Client) Close() {
	c.Disconnect(true)
	close(c.sendDone)
	close(c.sendQueue)
}
