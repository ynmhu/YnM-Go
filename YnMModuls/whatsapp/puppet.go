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

package whatsapp

// Per-user IRC puppet clients for WhatsApp group members
// (Márkus, 2026-12-30).
//
// Safety model:
//   - OFF by default. Enabled only when the private YAML config
//     turns it on AND names an explicit allowlist of own IRC
//     servers (host:port). The puppet only ever dials a server
//     from that allowlist; any other network (Libera, Undernet,
//     ...) is refused before dialing, so there is no G-line risk
//     from many connections on foreign networks.
//   - No user password/SASL secret is asked or stored. The puppet
//     connects as a plain client with username "wa-<nick>", so it
//     is recognisable as WhatsApp-sourced and cannot gain another
//     user's authenticated rights.
//   - Nick collision: if the real user is already on IRC with the
//     nick (433), the puppet retries once as "<nick>-wa"; if that
//     is taken too, it stops and the message falls back to the
//     main-bot relay. It never kicks or steals a nick.
//   - Command text is never echoed through the puppet, so a
//     WhatsApp command cannot trigger the bot twice; commands run
//     once through the normal dispatch.
//   - Membership: a puppet auto-joins a mapped room ONLY if the
//     identity is an actual participant of that room's WhatsApp
//     group (whatsmeow group participants; family group -> #Csalad,
//     www.ynm.hu group -> #Magyar, generally per mapping). Unknown
//     membership = no auto-join (fail closed). Leaving/removal from
//     the group parts the puppet from that room on the next
//     reconcile (30s); joining/mapping joins automatically.
//   - Lifecycle: by default every known VIP+ identity auto-connects
//     at bot startup to its mapped, puppet-enabled rooms and stays
//     online (no idle exit), reconnecting with capped backoff.
//     Panel/config can switch auto-connect+persistent off, restoring
//     message-triggered puppets with the idle timeout. Rights loss,
//     unmapping or disabling a room removes that room/puppet.

import (
	"bufio"
	"context"
	"crypto/tls"
	"fmt"
	"log"
	"net"
	"sort"
	"strings"
	"sync"
	"time"

	"git.ynm.hu/markus/YnM-Go/YnMIrC"
	"go.mau.fi/whatsmeow/types"
)

// PuppetConfig is the private-config puppet section.
type PuppetConfig struct {
	Enabled        bool     `yaml:"enabled"`
	Server         string   `yaml:"server"`          // host:port to dial
	TLS            bool     `yaml:"tls"`             // dial with TLS
	TLSServerName  string   `yaml:"tls_server_name"` // cert name when Server is an IP
	AllowedServers []string `yaml:"allowed_servers"` // explicit allowlist host:port
	MaxClients     int      `yaml:"max_clients"`     // default 40
	IdleMinutes    int      `yaml:"idle_minutes"`    // default 30, only when not persistent
	// AutoConnect/Persistent default to true when omitted (Márkus:
	// every known puppet comes online automatically and stays).
	AutoConnect      *bool  `yaml:"auto_connect"`
	Persistent       *bool  `yaml:"persistent"`
	NickRetryMinutes int    `yaml:"nick_retry_minutes"` // exact-nick retry from -wa, default 5
	WebIRCPassword   string `yaml:"webirc_password"`
	WebIRCCertFile   string `yaml:"webirc_cert_file"`
	WebIRCKeyFile    string `yaml:"webirc_key_file"`
	WebIRCHostSuffix string `yaml:"webirc_hostname_suffix"` // default ynm.hu
	// Markus puppet: separate client cert, SASL EXTERNAL into the
	// Markus account (exact nick + markus.ynm.hu vhost, no oper).
	// Never WEBIRC for Markus; the human operator nick is ML.
	MarkusCertFile string `yaml:"markus_cert_file"`
	MarkusKeyFile  string `yaml:"markus_key_file"`
	MarkusAccount  string `yaml:"markus_account"` // default Markus
	// Channels: per-channel on/off from the panel. Missing = off.
	Channels map[string]bool `yaml:"channels"`
}

// puppetServerAllowed is the hard allowlist gate: puppet may only
// dial a server explicitly listed in the private config.
func puppetServerAllowed(cfg PuppetConfig) bool {
	if !cfg.Enabled || cfg.Server == "" {
		return false
	}
	for _, allowed := range cfg.AllowedServers {
		if strings.EqualFold(strings.TrimSpace(allowed), strings.TrimSpace(cfg.Server)) {
			return true
		}
	}
	return false
}

// puppetHostname builds the WEBIRC hostname for a nick:
// lower-case ASCII label + suffix, e.g. Iza -> iza.ynm.hu.
func puppetHostname(nick, suffix string) string {
	repl := map[rune]rune{'á': 'a', 'é': 'e', 'í': 'i', 'ó': 'o', 'ö': 'o', 'ő': 'o', 'ú': 'u', 'ü': 'u', 'ű': 'u'}
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(nick)) {
		if v, ok := repl[r]; ok {
			r = v
		}
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' {
			b.WriteRune(r)
		} else if b.Len() > 0 {
			b.WriteRune('-')
		}
	}
	label := strings.Trim(b.String(), "-")
	if label == "" {
		label = "puppet"
	}
	suffix = strings.Trim(strings.ToLower(strings.TrimSpace(suffix)), ".")
	if suffix == "" {
		suffix = "ynm.hu"
	}
	return label + "." + suffix
}

// puppetUsername is an ASCII-safe ident (wa-<label>); accented
// nicks like Balázs otherwise get 468 Malformed username.
func puppetUsername(nick string) string {
	host := puppetHostname(nick, "ynm.hu")
	label := strings.SplitN(host, ".", 2)[0]
	return "wa-" + label
}

// normalizePuppetNick converts a WhatsApp display nick to a safe
// ASCII IRC nick for every puppet: Hungarian accents are
// transliterated (áéíóöőúüű -> aeiooouuu, capitals likewise, case
// preserved: Cséri -> Cseri, Balázs -> Balazs), spaces and unsafe
// symbols are removed, IRC-safe punctuation (-_[]{}\|`^) is kept.
// Host labels use the same transliteration via puppetHostname.
func normalizePuppetNick(nick string) string {
	repl := map[rune]rune{
		'á': 'a', 'é': 'e', 'í': 'i', 'ó': 'o', 'ö': 'o', 'ő': 'o', 'ú': 'u', 'ü': 'u', 'ű': 'u',
		'Á': 'A', 'É': 'E', 'Í': 'I', 'Ó': 'O', 'Ö': 'O', 'Ő': 'O', 'Ú': 'U', 'Ü': 'U', 'Ű': 'U',
	}
	var b strings.Builder
	for _, r := range strings.TrimSpace(nick) {
		if v, ok := repl[r]; ok {
			r = v
		}
		switch {
		case (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9'):
			b.WriteRune(r)
		case strings.ContainsRune("-_[]{}\\|`^", r):
			b.WriteRune(r)
		default:
			// space / symbol / other accent: removed safely
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		return "Puppet"
	}
	if out[0] >= '0' && out[0] <= '9' {
		out = "W" + out
	}
	return out
}

func asciiNick(nick string) string { return normalizePuppetNick(nick) }

// webircLine is sent before NICK/USER. The password comes only from
// the private 0600 config and is never logged.
func webircLine(cfg PuppetConfig, nick, ip string) string {
	if strings.TrimSpace(cfg.WebIRCPassword) == "" {
		return ""
	}
	if ip == "" {
		ip = "127.0.0.1"
	}
	return fmt.Sprintf("WEBIRC %s ynm-puppet %s %s secure", cfg.WebIRCPassword, puppetHostname(nick, cfg.WebIRCHostSuffix), ip)
}

// isMarkusPuppet: only the Markus identity uses the cert-login path.
func isMarkusPuppet(cfg PuppetConfig, nick string) bool {
	return strings.EqualFold(strings.TrimSpace(nick), "Markus") &&
		cfg.MarkusCertFile != "" && cfg.MarkusKeyFile != ""
}

func (c PuppetConfig) maxClients() int {
	if c.MaxClients > 0 {
		return c.MaxClients
	}
	return 40
}

func (c PuppetConfig) autoConnect() bool {
	return c.AutoConnect == nil || *c.AutoConnect
}

func (c PuppetConfig) persistent() bool {
	return c.Persistent == nil || *c.Persistent
}

func (c PuppetConfig) nickRetryInterval() time.Duration {
	if c.NickRetryMinutes > 0 {
		return time.Duration(c.NickRetryMinutes) * time.Minute
	}
	return 5 * time.Minute
}

func (c PuppetConfig) idleTimeout() time.Duration {
	if c.IdleMinutes > 0 {
		return time.Duration(c.IdleMinutes) * time.Minute
	}
	return 30 * time.Minute
}

// PuppetState is the panel-visible puppet status (no phone/JID).
type PuppetState struct {
	Nick       string `json:"nick"`
	ActualNick string `json:"actual_nick,omitempty"`
	Host       string `json:"host,omitempty"`
	Channel    string `json:"channel"`
	State      string `json:"state"` // online|fallback|offline
	Detail     string `json:"detail,omitempty"`
}

type puppetClient struct {
	nick       string            // requested (exact) nick
	channels   map[string]string // lower channel -> display channel (desired)
	joined     map[string]bool   // lower channel -> joined on current conn
	conn       net.Conn
	actualNick string
	auto       bool
	mu         sync.Mutex
	writeMu    sync.Mutex
	state      string
	detail     string
	failedAt   time.Time
	lastUse    time.Time
	stop       chan struct{}
	stopOnce   sync.Once
}

type puppetManager struct {
	mu      sync.Mutex
	clients map[string]*puppetClient // lower nick (one client joins all its rooms)
}

func newPuppetManager() *puppetManager {
	return &puppetManager{clients: map[string]*puppetClient{}}
}

func puppetKey(nick string) string {
	return strings.ToLower(strings.TrimSpace(nick))
}

func (c *puppetClient) closeStop() {
	c.stopOnce.Do(func() { close(c.stop) })
}

func (c *puppetClient) writeLine(format string, args ...interface{}) bool {
	c.mu.Lock()
	conn := c.conn
	c.mu.Unlock()
	if conn == nil {
		return false
	}
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	_, err := fmt.Fprintf(conn, format+"\r\n", args...)
	return err == nil
}

func (c *puppetClient) desiredChannels() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]string, 0, len(c.channels))
	for _, ch := range c.channels {
		out = append(out, ch)
	}
	sort.Strings(out)
	return out
}

func (c *puppetClient) isJoined(channel string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.conn != nil && c.joined[strings.ToLower(channel)]
}

// ensurePuppet creates (or extends) the one puppet client for nick.
// delay staggers auto-connect starts so ~27 clients do not flood
// Ergo in the same instant at bot startup.
func (p *Plugin) ensurePuppet(nick string, channels []string, auto bool, delay time.Duration) *puppetClient {
	// Puppet-vakság: a főbot IRC handlére ismerje a puppet
	// nicket, hogy üzeneteit feldolgozás előtt eldobja.
	YnMIrC.RegisterPuppetNick(nick)
	YnMIrC.RegisterPuppetNick(nick + "-wa")
	cfg := p.cfg.Puppets
	if !puppetServerAllowed(cfg) || strings.TrimSpace(nick) == "" || len(channels) == 0 {
		return nil
	}
	if p.puppets == nil {
		p.puppets = newPuppetManager()
	}
	pm := p.puppets
	pm.mu.Lock()
	key := puppetKey(nick)
	client := pm.clients[key]
	if client != nil && !auto {
		// Replace a terminally failed message-triggered client after
		// a cooldown (auto clients reconnect forever on their own).
		client.mu.Lock()
		terminal := client.conn == nil && client.state == "offline" && client.detail != "" && !client.auto
		stale := client.failedAt.IsZero() || time.Since(client.failedAt) > 10*time.Second
		client.mu.Unlock()
		if terminal && stale {
			delete(pm.clients, key)
			client.closeStop()
			client = nil
		}
	}
	if client == nil {
		if len(pm.clients) >= cfg.maxClients() {
			pm.mu.Unlock()
			log.Printf("WhatsApp puppet %s: max_clients (%d) elérve, kihagyva", nick, cfg.maxClients())
			return nil
		}
		client = &puppetClient{
			nick: nick, channels: map[string]string{}, joined: map[string]bool{},
			state: "offline", stop: make(chan struct{}), auto: auto,
		}
		pm.clients[key] = client
		go func() {
			if delay > 0 {
				select {
				case <-client.stop:
					return
				case <-time.After(delay):
				}
			}
			p.puppetRun(client)
		}()
	}
	pm.mu.Unlock()

	var joinNow []string
	client.mu.Lock()
	if auto {
		client.auto = true
	}
	for _, ch := range channels {
		lower := strings.ToLower(ch)
		if _, ok := client.channels[lower]; !ok {
			client.channels[lower] = ch
			if client.conn != nil && !client.joined[lower] {
				joinNow = append(joinNow, ch)
			}
		}
	}
	client.mu.Unlock()
	for _, ch := range joinNow {
		client.writeLine("JOIN %s", ch)
	}
	return client
}

// send delivers one chat line through the user's puppet. Returns
// false when the caller must fall back to the main-bot relay.
func (p *Plugin) puppetSend(nick, channel, text string) bool {
	return p.puppetSendFromGroup(nick, channel, "", text)
}

// puppetSendFromGroup is puppetSend for one exact WhatsApp group
// pair: the direction must allow WhatsApp->IRC.
func (p *Plugin) puppetSendFromGroup(nick, channel, groupJID, text string) bool {
	cfg := p.cfg.Puppets
	if groupJID != "" {
		if !p.cfg.allowsWhatsAppToIRCGroup(groupJID) {
			return false
		}
	} else if !p.cfg.allowsWhatsAppToIRCChannel(channel) {
		return false
	}
	if !puppetServerAllowed(cfg) || !cfg.Channels[strings.ToLower(channel)] {
		return false
	}
	if strings.TrimSpace(text) == "" {
		return false
	}
	// Command text echoes via puppet too (Márkus: !ping/-ping/.ping
	// must appear under the puppet nick, never in the old
	// phone-tagged relay form). No double trigger: the main bot
	// treats puppet senders as inert (YnMIrC handler guard, denial
	// gate, WhatsApp echo guard), so a command runs exactly once,
	// from the WhatsApp-side dispatch.
	client := p.ensurePuppet(nick, []string{channel}, false, 0)
	if client == nil {
		return false
	}
	// Wait briefly for a just-started puppet to join this room, so
	// the first message already goes out under the user nick.
	deadline := time.Now().Add(12 * time.Second)
	for {
		if client.isJoined(channel) || time.Now().After(deadline) {
			break
		}
		client.mu.Lock()
		terminal := client.state == "offline" && client.detail != "" && !client.auto
		client.mu.Unlock()
		if terminal {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if !client.isJoined(channel) {
		client.mu.Lock()
		log.Printf("WhatsApp puppet %s %s: relay fallback (state=%s detail=%q)", nick, channel, client.state, client.detail)
		client.mu.Unlock()
		return false
	}
	client.mu.Lock()
	client.lastUse = time.Now()
	client.mu.Unlock()
	for _, part := range splitIRCMessage(convertWAFormatting(text), 400) {
		if !client.writeLine("PRIVMSG %s :%s", channel, part) {
			return false
		}
	}
	return true
}

// puppetStop removes one room from a puppet (PART if other rooms
// remain), or stops the whole client when channel is empty / it was
// the last room.
func (p *Plugin) puppetStop(nick, channel string) {
	if p.puppets == nil {
		return
	}
	pm := p.puppets
	pm.mu.Lock()
	key := puppetKey(nick)
	client := pm.clients[key]
	if client == nil {
		pm.mu.Unlock()
		return
	}
	stopAll := channel == ""
	if !stopAll {
		client.mu.Lock()
		delete(client.channels, strings.ToLower(channel))
		delete(client.joined, strings.ToLower(channel))
		stopAll = len(client.channels) == 0
		client.mu.Unlock()
	}
	if stopAll {
		delete(pm.clients, key)
	}
	pm.mu.Unlock()
	if stopAll {
		client.closeStop()
		client.writeLine("QUIT :WhatsApp puppet leállítva")
		client.mu.Lock()
		if client.conn != nil {
			client.conn.Close()
		}
		client.mu.Unlock()
	} else {
		client.writeLine("PART %s :WhatsApp puppet kikapcsolva ebben a szobában", channel)
	}
}

func (p *Plugin) puppetStates() []PuppetState {
	if p.puppets == nil {
		return nil
	}
	cfg := p.cfg.Puppets
	pm := p.puppets
	pm.mu.Lock()
	defer pm.mu.Unlock()
	out := []PuppetState{}
	for _, c := range pm.clients {
		c.mu.Lock()
		actual := c.actualNick
		if actual == "" {
			actual = c.nick
		}
		host := puppetHostname(c.nick, cfg.WebIRCHostSuffix)
		channels := make([]string, 0, len(c.channels))
		for _, ch := range c.channels {
			channels = append(channels, ch)
		}
		sort.Strings(channels)
		for _, ch := range channels {
			state := c.state
			if c.conn != nil && !c.joined[strings.ToLower(ch)] && state != "offline" {
				state = "offline"
			}
			out = append(out, PuppetState{
				Nick: c.nick, ActualNick: actual, Host: host, Channel: ch,
				State: state, Detail: c.detail,
			})
		}
		c.mu.Unlock()
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Nick == out[j].Nick {
			return out[i].Channel < out[j].Channel
		}
		return out[i].Nick < out[j].Nick
	})
	return out
}

func isVIPRole(role string) bool {
	switch strings.ToLower(strings.TrimSpace(role)) {
	case "vip", "mod", "operator", "admin", "owner":
		return true
	}
	return false
}

// groupMemberPhones returns the phone-number set of actual
// participants of the WhatsApp group mapped to channel, and whether
// membership could be determined at all. Phone numbers/JIDs are
// never logged or returned outside this check.
func (p *Plugin) groupMemberPhones(channel string) (map[string]bool, bool) {
	if p.waClient == nil || !p.waClient.IsConnected() {
		return nil, false
	}
	// Only pairs whose direction allows WhatsApp->IRC count for
	// puppet presence; several groups may share one room (union).
	var jidStrs []string
	for _, jidStr := range p.cfg.groupJIDsForChannel(channel) {
		if p.cfg.allowsWhatsAppToIRCGroup(jidStr) {
			jidStrs = append(jidStrs, jidStr)
		}
	}
	if len(jidStrs) == 0 {
		return nil, false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	members := map[string]bool{}
	knownAny := false
	for _, jidStr := range jidStrs {
		jid, err := types.ParseJID(jidStr)
		if err != nil {
			continue
		}
		info, err := p.waClient.GetGroupInfo(ctx, jid)
		if err != nil || info == nil {
			log.Printf("WhatsApp puppet: tagság nem állapítható meg %s szobához, auto-join kihagyva", channel)
			continue
		}
		knownAny = true
		for _, participant := range info.Participants {
			for _, candidate := range []types.JID{participant.PhoneNumber, participant.JID, participant.LID} {
				if candidate.IsEmpty() {
					continue
				}
				candidate = candidate.ToNonAD()
				switch candidate.Server {
				case types.DefaultUserServer:
					if candidate.User != "" {
						members[candidate.User] = true
					}
				case types.HiddenUserServer:
					// LID-only participant: resolve to phone if known.
					if pn, err := p.waClient.Store.LIDs.GetPNForLID(ctx, candidate); err == nil && !pn.IsEmpty() && pn.Server == types.DefaultUserServer {
						members[pn.User] = true
					} else if alt, err := p.waClient.Store.GetAltJID(ctx, candidate); err == nil && !alt.IsEmpty() && alt.Server == types.DefaultUserServer {
						members[alt.User] = true
					}
				}
			}
		}
	}
	if !knownAny {
		return nil, false
	}
	return members, true
}

// desiredPuppets computes nick -> rooms for every known VIP+
// identity that is an actual participant of the WhatsApp group
// mapped to each room (per mapping, generally: family group members
// -> #Csalad, www.ynm.hu group members -> #Magyar, a member of
// several groups joins each matching room). It also returns the
// set of channels (lower-case) whose membership is known; unknown
// membership fails closed for joining. Phone numbers/JIDs are only
// map keys here and are never logged or returned.
func (p *Plugin) desiredPuppets() (map[string][]string, map[string]bool) {
	cfg := p.cfg.Puppets
	known := map[string]bool{}
	if p.dispatcher == nil || !puppetServerAllowed(cfg) {
		return nil, known
	}
	// Unique mapped channels with puppets enabled.
	var channels []string
	seenChan := map[string]bool{}
	for jid, ch := range p.cfg.GroupChannels {
		lower := strings.ToLower(ch)
		if cfg.Channels[lower] && p.cfg.allowsWhatsAppToIRCGroup(jid) && !seenChan[lower] {
			seenChan[lower] = true
			channels = append(channels, ch)
		}
	}
	sort.Strings(channels)
	membersByChannel := map[string]map[string]bool{}
	for _, ch := range channels {
		members, ok := p.groupMemberPhones(ch)
		if ok {
			known[strings.ToLower(ch)] = true
			membersByChannel[ch] = members
		}
	}
	return p.desiredPuppetsWithMembers(channels, membersByChannel), known
}

func (p *Plugin) desiredPuppetsWithMembers(channels []string, membersByChannel map[string]map[string]bool) map[string][]string {
	desired := map[string]map[string]string{} // lower nick -> lower chan -> display
	displayNick := map[string]string{}
	type ident struct{ phone, nick, account, hostmask string }
	var idents []ident
	for phone, id := range p.cfg.Identities {
		if strings.TrimSpace(id.Nick) == "" || strings.TrimSpace(id.Account) == "" {
			continue
		}
		idents = append(idents, ident{strings.TrimPrefix(phone, "+"), id.Nick, id.Account, id.Hostmask})
	}
	sort.Slice(idents, func(i, j int) bool {
		if idents[i].nick == idents[j].nick {
			return idents[i].account < idents[j].account
		}
		return idents[i].nick < idents[j].nick
	})
	for _, id := range idents {
		for _, ch := range channels {
			members, ok := membersByChannel[ch]
			if !ok || !members[id.phone] {
				continue // not a member of this group (or unknown): no join
			}
			if !isVIPRole(p.dispatcher.UserRole(id.nick, id.hostmask, ch)) {
				continue
			}
			key := puppetKey(id.nick)
			if desired[key] == nil {
				desired[key] = map[string]string{}
				displayNick[key] = id.nick
			}
			desired[key][strings.ToLower(ch)] = ch
		}
	}
	out := map[string][]string{}
	for key, chans := range desired {
		list := make([]string, 0, len(chans))
		for _, ch := range chans {
			list = append(list, ch)
		}
		sort.Strings(list)
		out[displayNick[key]] = list
	}
	return out
}

// reconcilePuppets aligns running puppets with config+rights:
// auto-connects every desired VIP+ puppet (staggered), removes
// rooms/clients that are no longer desired.
func (p *Plugin) reconcilePuppets() {
	cfg := p.cfg.Puppets
	if !cfg.autoConnect() || !puppetServerAllowed(cfg) {
		// Auto off: stop auto-created clients; message-triggered
		// puppets keep the old idle lifecycle.
		if p.puppets != nil {
			p.puppets.mu.Lock()
			var autos []string
			for _, c := range p.puppets.clients {
				c.mu.Lock()
				if c.auto {
					autos = append(autos, c.nick)
				}
				c.mu.Unlock()
			}
			p.puppets.mu.Unlock()
			for _, nick := range autos {
				p.puppetStop(nick, "")
			}
		}
		return
	}
	desired, known := p.desiredPuppets()
	// Remove undesired rooms/clients first.
	if p.puppets != nil {
		p.puppets.mu.Lock()
		type removal struct{ nick, channel string }
		var removals []removal
		for _, c := range p.puppets.clients {
			c.mu.Lock()
			want := map[string]bool{}
			for _, ch := range desired[c.nick] {
				want[strings.ToLower(ch)] = true
			}
			// desiredPuppets keys are display nicks; also match by key.
			if len(want) == 0 {
				for nick, chans := range desired {
					if puppetKey(nick) == puppetKey(c.nick) {
						for _, ch := range chans {
							want[strings.ToLower(ch)] = true
						}
					}
				}
			}
			for lower, display := range c.channels {
				if want[lower] {
					continue
				}
				// Part when membership is known and they are not a
				// member/desired, or the room is unmapped/disabled.
				// Unknown membership alone does not kick a puppet
				// that is already in (transient WA outage), but it
				// never auto-joins a new room either.
				_, mapped := p.cfg.groupJIDForChannel(display)
				if known[lower] || !mapped || !cfg.Channels[lower] || !p.cfg.allowsWhatsAppToIRCChannel(display) {
					removals = append(removals, removal{c.nick, display})
				}
			}
			c.mu.Unlock()
		}
		p.puppets.mu.Unlock()
		for _, r := range removals {
			p.puppetStop(r.nick, r.channel)
		}
	}
	nicks := make([]string, 0, len(desired))
	for nick := range desired {
		nicks = append(nicks, nick)
	}
	sort.Strings(nicks)
	for i, nick := range nicks {
		p.ensurePuppet(nick, desired[nick], true, time.Duration(i)*250*time.Millisecond)
	}
}

// puppetAutoLoop reconciles at startup and every 30 seconds
// (membership, rights, mapping or panel-toggle changes take
// effect without restart; new group/room mappings auto-join by
// membership, leaving a group parts the puppet from that room).
func (p *Plugin) puppetAutoLoop() {
	p.reconcilePuppets()
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-p.stopped:
			return
		case <-ticker.C:
			p.reconcilePuppets()
		}
	}
}

// puppetRun owns one puppet connection. Auto/persistent puppets
// reconnect forever with capped backoff; message-triggered ones
// keep the old bounded attempts.
func (p *Plugin) puppetRun(c *puppetClient) {
	backoff := 5 * time.Second
	for attempt := 0; ; attempt++ {
		cfg := p.cfg.Puppets
		if !puppetServerAllowed(cfg) {
			return // allowlist removed: never dial
		}
		select {
		case <-c.stop:
			return
		default:
		}
		joined, err := p.puppetSession(c)
		select {
		case <-c.stop:
			return
		default:
		}
		c.mu.Lock()
		auto := c.auto
		c.mu.Unlock()
		persistent := auto && cfg.autoConnect() && cfg.persistent()
		if err != nil {
			log.Printf("WhatsApp puppet %s: %v (újrapróbálás %s múlva)", c.nick, err, backoff)
		}
		if !persistent && attempt >= 4 {
			break
		}
		if joined {
			backoff = 5 * time.Second
		}
		select {
		case <-c.stop:
			return
		case <-time.After(backoff):
		}
		if backoff < 5*time.Minute {
			backoff *= 2
			if backoff > 5*time.Minute {
				backoff = 5 * time.Minute
			}
		}
	}
	c.mu.Lock()
	c.state = "offline"
	if c.detail == "" {
		c.detail = "reconnect limit"
	}
	c.failedAt = time.Now()
	c.mu.Unlock()
}

// puppetSession runs one connection. It returns whether any room
// was joined (for backoff reset) and the disconnect/error reason.
func (p *Plugin) puppetSession(c *puppetClient) (bool, error) {
	cfg := p.cfg.Puppets
	dialer := &net.Dialer{Timeout: 15 * time.Second}
	var conn net.Conn
	var err error
	if cfg.TLS {
		host, _, _ := net.SplitHostPort(cfg.Server)
		serverName := strings.TrimSpace(cfg.TLSServerName)
		if serverName == "" {
			serverName = host
		}
		tlsCfg := &tls.Config{ServerName: serverName, MinVersion: tls.VersionTLS12}
		certFile, keyFile := cfg.WebIRCCertFile, cfg.WebIRCKeyFile
		if isMarkusPuppet(cfg, c.nick) {
			certFile, keyFile = cfg.MarkusCertFile, cfg.MarkusKeyFile
		}
		if certFile != "" && keyFile != "" {
			cert, cerr := tls.LoadX509KeyPair(certFile, keyFile)
			if cerr != nil {
				return false, fmt.Errorf("puppet cert: %w", cerr)
			}
			tlsCfg.Certificates = []tls.Certificate{cert}
			// Always present the puppet cert: Go otherwise may skip
			// a self-signed cert when the server lists acceptable CAs,
			// which breaks certfp SASL/WEBIRC identification.
			tlsCfg.GetClientCertificate = func(*tls.CertificateRequestInfo) (*tls.Certificate, error) {
				return &cert, nil
			}
		}
		conn, err = tls.DialWithDialer(dialer, "tcp", cfg.Server, tlsCfg)
	} else {
		conn, err = dialer.Dial("tcp", cfg.Server)
	}
	if err != nil {
		return false, err
	}
	defer func() {
		c.mu.Lock()
		if c.conn == conn {
			c.conn = nil
			c.joined = map[string]bool{}
			if c.state != "offline" {
				c.state = "offline"
			}
		}
		c.mu.Unlock()
		conn.Close()
	}()

	nick := normalizePuppetNick(c.nick)
	c.mu.Lock()
	c.actualNick = nick
	if nick != c.nick {
		c.detail = "ASCII nickre normalizálva"
	}
	c.mu.Unlock()
	markusLogin := isMarkusPuppet(cfg, c.nick)
	if markusLogin {
		// SASL EXTERNAL with the Markus puppet cert; no WEBIRC.
		fmt.Fprintf(conn, "CAP REQ :sasl\r\n")
	} else {
		if line := webircLine(cfg, nick, localIP(conn)); line != "" {
			fmt.Fprintf(conn, "%s\r\n", line)
		}
		fmt.Fprintf(conn, "NICK %s\r\nUSER %s 0 * :%s (WhatsApp)\r\n", nick, puppetUsername(nick), nick)
	}
	reader := bufio.NewReader(conn)
	joinedAny := false
	fallbackTried := nick != c.nick // ASCII-normalized: exact accented nick is impossible on Ergo, do not retry it
	asciiTried := nick != c.nick
	registered := false

	// Idle exit only for non-persistent puppets.
	var idleC <-chan time.Time
	var idle *time.Timer
	if !cfg.persistent() {
		idle = time.NewTimer(cfg.idleTimeout())
		defer idle.Stop()
		idleC = idle.C
	}
	// Exact-nick retry while on the -wa fallback (e.g. after the
	// registered account is ERASEd): try NICK <exact> periodically,
	// never kick/steal; a 433 simply schedules the next try.
	nickRetry := time.NewTicker(cfg.nickRetryInterval())
	defer nickRetry.Stop()

	lines := make(chan string, 64)
	go func() {
		for {
			line, err := reader.ReadString('\n')
			if err != nil {
				close(lines)
				return
			}
			lines <- strings.TrimRight(line, "\r\n")
		}
	}()
	for {
		select {
		case <-c.stop:
			return joinedAny, nil
		case <-nickRetry.C:
			if registered && fallbackTried {
				fmt.Fprintf(conn, "NICK %s\r\n", c.nick)
			}
		case <-idleC:
			c.mu.Lock()
			idleFor := time.Since(c.lastUse)
			auto := c.auto
			c.mu.Unlock()
			if joinedAny && !auto && idleFor >= cfg.idleTimeout() {
				fmt.Fprintf(conn, "QUIT :idle\r\n")
				p.puppetStop(c.nick, "")
				return joinedAny, nil
			}
			idle.Reset(time.Minute)
		case line, ok := <-lines:
			if !ok {
				return joinedAny, fmt.Errorf("kapcsolat megszakadt")
			}
			fields := strings.Fields(line)
			if len(fields) == 0 {
				continue
			}
			if markusLogin && len(fields) >= 4 && fields[1] == "CAP" && fields[3] == "ACK" {
				fmt.Fprintf(conn, "AUTHENTICATE EXTERNAL\r\n")
				continue
			}
			if markusLogin && len(fields) >= 4 && fields[1] == "CAP" && fields[3] == "NAK" {
				c.mu.Lock()
				c.state = "offline"
				c.detail = "Markus puppet CAP sasl NAK"
				c.failedAt = time.Now()
				c.mu.Unlock()
				fmt.Fprintf(conn, "QUIT :cap hiba\r\n")
				return joinedAny, fmt.Errorf("CAP sasl NAK")
			}
			if markusLogin && fields[0] == "AUTHENTICATE" {
				fmt.Fprintf(conn, "AUTHENTICATE +\r\n")
				continue
			}
			if markusLogin && len(fields) >= 2 && fields[1] == "903" {
				fmt.Fprintf(conn, "CAP END\r\nNICK %s\r\nUSER %s 0 * :%s (WhatsApp)\r\n", nick, puppetUsername(nick), nick)
				continue
			}
			if markusLogin && len(fields) >= 2 && (fields[1] == "904" || fields[1] == "905") {
				c.mu.Lock()
				c.state = "offline"
				c.detail = "Markus puppet SASL EXTERNAL sikertelen"
				c.failedAt = time.Now()
				c.mu.Unlock()
				log.Printf("WhatsApp puppet %s SASL hiba: %s", c.nick, line)
				fmt.Fprintf(conn, "QUIT :sasl hiba\r\n")
				return joinedAny, fmt.Errorf("SASL EXTERNAL sikertelen")
			}
			if fields[0] == "PING" {
				fmt.Fprintf(conn, "PONG %s\r\n", strings.Join(fields[1:], " "))
				continue
			}
			if len(fields) < 2 {
				continue
			}
			// Own NICK change (exact nick retaken from -wa).
			if fields[1] == "NICK" && len(fields) >= 3 {
				newNick := strings.TrimPrefix(fields[2], ":")
				c.mu.Lock()
				wasActual := c.actualNick
				c.mu.Unlock()
				if strings.HasPrefix(fields[0], ":"+wasActual+"!") || strings.EqualFold(newNick, c.nick) {
					c.mu.Lock()
					c.actualNick = newNick
					if strings.EqualFold(newNick, c.nick) {
						fallbackTried = false
						if joinedAny {
							c.state = "online"
							c.detail = ""
						}
					}
					c.mu.Unlock()
					if strings.EqualFold(newNick, c.nick) {
						log.Printf("WhatsApp puppet %s: exact nick visszavéve", c.nick)
					}
				}
				continue
			}
			// Kicked from a desired room: rejoin after a pause.
			if fields[1] == "KICK" && len(fields) >= 4 {
				channel := fields[2]
				target := fields[3]
				c.mu.Lock()
				actual := c.actualNick
				_, desired := c.channels[strings.ToLower(channel)]
				if strings.EqualFold(target, actual) {
					delete(c.joined, strings.ToLower(channel))
				}
				c.mu.Unlock()
				if desired && strings.EqualFold(target, actual) {
					go func(ch string) {
						select {
						case <-c.stop:
						case <-time.After(30 * time.Second):
							c.writeLine("JOIN %s", ch)
						}
					}(channel)
				}
				continue
			}
			switch fields[1] {
			case "001": // welcome: join every desired mapped room
				registered = true
				c.mu.Lock()
				c.conn = conn
				c.mu.Unlock()
				for _, ch := range c.desiredChannels() {
					fmt.Fprintf(conn, "JOIN %s\r\n", ch)
				}
			case "366": // end of NAMES: in channel (fields[3] = channel)
				joinedAny = true
				channel := ""
				if len(fields) >= 4 {
					channel = fields[3]
				}
				c.mu.Lock()
				c.conn = conn
				c.lastUse = time.Now()
				if channel != "" {
					c.joined[strings.ToLower(channel)] = true
				}
				if fallbackTried {
					c.state = "fallback"
					if !asciiTried {
						c.detail = "nick foglalt volt, -wa jelöléssel"
					}
				} else {
					c.state = "online"
					c.detail = ""
				}
				c.mu.Unlock()
			case "432":
				if registered && fallbackTried {
					continue // exact-nick retry rejected (accented): stay on fallback
				}
				if !asciiTried && asciiNick(c.nick) != c.nick {
					asciiTried = true
					fallbackTried = true
					nick = asciiNick(c.nick)
					c.mu.Lock()
					c.actualNick = nick
					c.detail = "ASCII nickre normalizálva"
					c.mu.Unlock()
					fmt.Fprintf(conn, "NICK %s\r\n", nick)
					continue
				}
				c.mu.Lock()
				c.state = "offline"
				c.detail = "puppet hiba " + fields[1]
				c.failedAt = time.Now()
				c.mu.Unlock()
				fmt.Fprintf(conn, "QUIT :puppet hiba\r\n")
				return joinedAny, fmt.Errorf("puppet numeric %s: %s", fields[1], line)
			case "468", "403", "471", "473", "474", "475", "477":
				// Erroneous nick / cannot join a room. If another
				// room already joined, stay; else retry with backoff.
				c.mu.Lock()
				c.detail = "puppet hiba " + fields[1]
				c.failedAt = time.Now()
				if !joinedAny {
					c.state = "offline"
				}
				c.mu.Unlock()
				if !joinedAny {
					fmt.Fprintf(conn, "QUIT :puppet hiba\r\n")
					return joinedAny, fmt.Errorf("puppet numeric %s: %s", fields[1], line)
				}
			case "433": // nick in use
				if registered && fallbackTried {
					// Exact-nick retry failed; stay on -wa, try
					// again at the next nick-retry tick. Never steal.
					continue
				}
				if fallbackTried {
					c.mu.Lock()
					c.state = "offline"
					c.detail = "nick és -wa nick is foglalt, relay fallback"
					c.failedAt = time.Now()
					c.mu.Unlock()
					fmt.Fprintf(conn, "QUIT :nick foglalt\r\n")
					return joinedAny, fmt.Errorf("nick es -wa nick is foglalt")
				}
				fallbackTried = true
				nick = normalizePuppetNick(c.nick) + "-wa"
				c.mu.Lock()
				c.actualNick = nick
				c.mu.Unlock()
				fmt.Fprintf(conn, "NICK %s\r\n", nick)
			}
		}
	}
}

func localIP(conn net.Conn) string {
	if a, ok := conn.LocalAddr().(*net.TCPAddr); ok && a.IP != nil {
		return a.IP.String()
	}
	return ""
}
