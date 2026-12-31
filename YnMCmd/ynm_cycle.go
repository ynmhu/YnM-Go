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

import (
	"fmt"
	"log"
	"strconv"
	"strings"
	"sync"
	"time"

	"git.ynm.hu/markus/YnM-Go/YnMAdmin"
	"git.ynm.hu/markus/YnM-Go/YnMIrC"
	"git.ynm.hu/markus/YnM-Go/YnMModule"
	"git.ynm.hu/markus/YnM-Go/internal/chanserv"
)

type CyclePlugin struct {
	bot         *YnMIrC.Client
	adminPlugin *owner.YnmAdminPlugin
	StopChan    chan struct{}

	// Cycle beállítások
	autoCycleEnabled bool
	checkInterval    time.Duration
	lastCheck        time.Time
	maxUserLimit     int
	// Csatorna állapot követés (thread-safe)
	mu           sync.RWMutex
	ChannelUsers map[string]map[string]bool // channel -> nick -> true
	ChannelOps   map[string]map[string]bool // channel -> opNick -> true

	// Bot nick cache
	botNick      string
	botNickLower string

	// Channel service of this network (ChanServ/X flavour) and
	// the bot identities on it (nick/account), for the sole-op
	// cycle op-regain check before parting.
	serviceKind chanserv.Kind
	identities  []string
}

// SetService records the network channel-service flavour and
// bot identities (Markus, 2026-12-31: check before leaving
// whether op would come back on rejoin).
func (p *CyclePlugin) SetService(kind chanserv.Kind, identities ...string) {
	p.serviceKind = kind
	p.identities = identities
}

func NewCyclePlugin(bot *YnMIrC.Client, adminPlugin *owner.YnmAdminPlugin, stopChan chan struct{}) *CyclePlugin {
	botNick := bot.GetNick()
	plugin := &CyclePlugin{
		bot:              bot,
		adminPlugin:      adminPlugin,
		StopChan:         stopChan,
		autoCycleEnabled: true,
		checkInterval:    30 * time.Second,
		maxUserLimit:     20,
		ChannelUsers:     make(map[string]map[string]bool),
		ChannelOps:       make(map[string]map[string]bool),
		botNick:          botNick,
		botNickLower:     strings.ToLower(botNick),
	}

	go plugin.initializeChannels()
	return plugin
}

// NAMES lista kezelése (353 numeric) - optimált verzió
func (p *CyclePlugin) HandleNamesList(channel string, names []string) {
	p.mu.Lock()
	defer p.mu.Unlock()

	users := make(map[string]bool, len(names))
	ops := make(map[string]bool)

	for _, name := range names {
		nick := name
		isOp := false

		// Prefix ellenőrzése
		for len(nick) > 0 {
			firstChar := nick[0]
			if firstChar == '@' || firstChar == '&' || firstChar == '~' {
				isOp = true
				nick = nick[1:]
			} else if firstChar == '%' || firstChar == '+' {
				nick = nick[1:]
			} else {
				break
			}
		}

		if nick != "" {
			users[nick] = true
			if isOp {
				ops[nick] = true
			}
		}
	}

	p.ChannelUsers[channel] = users
	p.ChannelOps[channel] = ops
}

func (p *CyclePlugin) HandleMessage(msg YnMIrC.Message) string {
	text := strings.ToLower(msg.Text)
	if !strings.HasPrefix(text, "!cycle") {
		return ""
	}

	// Jogosultság: dispatch effektív szint (privát/WhatsApp owner
	// is), különben globális DB jog.
	if msg.HasEffectiveLevel {
		if msg.EffectiveLevel < 4 {
			return ""
		}
	} else {
		nick, hostmask := YnMModule.GetEffectiveNickAndHost(p.adminPlugin, msg.Sender)
		role := YnMModule.GetUserGlobalRoleWithDB(p.adminPlugin.Db, nick, hostmask)
		if role != "owner" {
			return ""
		}
	}

	parts := strings.Fields(text)
	if len(parts) == 0 {
		return ""
	}

	// !cycle auto on/off
	if len(parts) >= 2 && parts[1] == "auto" {
		if len(parts) == 3 {
			switch parts[2] {
			case "on", "be", "enable":
				p.setAutoCycle(true)
				return "✅ Automatikus cycle bekapcsolva."
			case "off", "ki", "disable":
				p.setAutoCycle(false)
				return "✅ Automatikus cycle kikapcsolva."
			}
		}
		return "Használat: !cycle auto on/off"
	}

	// !cycle [másodperc] [#csatorna] — sorrend felcserélhető.
	// Paraméter nélkül régi azonnali (1 mp) cycle.
	channel, delay, ok := ParseCycleArgs(parts[1:])
	if !ok {
		return cycleUsage
	}
	if channel == "" {
		if !strings.HasPrefix(msg.Channel, "#") && !strings.HasPrefix(msg.Channel, "&") {
			return "❌ Használat privátban: !cycle #csatorna [másodperc]"
		}
		channel = msg.Channel
	}
	return p.cycleChannel(channel, delay, msg.Nick, msg.Channel)
}

const cycleUsage = "❌ Használat: !cycle [másodperc] [#csatorna] vagy !cycle auto on/off (max 300 másodperc)"

// MaxCycleDelaySeconds: ennél hosszabb várakozást nem fogadunk el.
const MaxCycleDelaySeconds = 300

// ParseCycleArgs: "!cycle 5" / "!cycle #szoba 10" / "!cycle 10 #szoba"
// -> csatorna ("" ha nincs megadva) és várakozás másodpercben
// (0 = paraméter nélküli, régi azonnali cycle).
func ParseCycleArgs(args []string) (channel string, delaySeconds int, ok bool) {
	seenDelay := false
	for _, arg := range args {
		switch {
		case strings.HasPrefix(arg, "#") || strings.HasPrefix(arg, "&"):
			if channel != "" {
				return "", 0, false
			}
			channel = arg
		default:
			n, err := strconv.Atoi(arg)
			if err != nil || seenDelay || n < 0 || n > MaxCycleDelaySeconds {
				return "", 0, false
			}
			seenDelay = true
			delaySeconds = n
		}
	}
	return channel, delaySeconds, true
}

func (p *CyclePlugin) cycleChannel(channel string, delaySeconds int, requester, replyChannel string) string {
	if !strings.HasPrefix(channel, "#") && !strings.HasPrefix(channel, "&") {
		return "❌ Használat: !cycle #csatorna"
	}
	if p.soleOp(channel) {
		// Sole op: check with the network service (ChanServ/X)
		// BEFORE parting whether op comes back on rejoin.
		// No proven regain = no cycle (Markus, 2026-12-31).
		kind := p.serviceKind
		if kind == "" {
			kind = chanserv.KindGeneric
		}
		ids := append([]string{p.bot.GetNick()}, p.identities...)
		identity := ""
		if len(p.identities) > 0 {
			identity = p.identities[0]
		}
		chanserv.ExpectOpCheck("main", kind, channel, ids, 8*time.Second,
			func(regain bool) {
				if regain {
					p.doCycle(channel, delaySeconds, requester)
					return
				}
				msg := "❌ Nem cyclezek: egyedüli @ vagyok és " +
					kind.ServiceNick() + " szerint visszalépve nem kapnám vissza az op jogot."
				if strings.HasPrefix(replyChannel, "#") || strings.HasPrefix(replyChannel, "&") {
					p.bot.SendMessage(replyChannel, msg)
				} else if requester != "" {
					p.bot.SendMessageDirect(requester, msg)
				}
			})
		for _, q := range chanserv.OpCheckQueries(kind, channel, identity) {
			p.bot.SendMessageDirect(kind.ServiceNick(), q)
		}
		return "🔎 Egyedüli @ vagyok, ellenőrzöm " + kind.ServiceNick() +
			"nél kilépés előtt, visszakapom-e az op jogot…"
	}
	p.doCycle(channel, delaySeconds, requester)
	return ""
}

// soleOp reports the bot is the only op in channel (case-insensitive).
func (p *CyclePlugin) soleOp(channel string) bool {
	p.mu.RLock()
	defer p.mu.RUnlock()
	ops := p.ChannelOps[channel]
	if len(ops) != 1 {
		return false
	}
	for nick := range ops {
		return strings.EqualFold(nick, p.bot.GetNick())
	}
	return false
}

func (p *CyclePlugin) doCycle(channel string, delaySeconds int, requester string) {

	wait := time.Duration(delaySeconds) * time.Second
	if wait < time.Second {
		wait = time.Second // paraméter nélkül régi azonnali cycle
	}
	secs := int(wait / time.Second)
	// Márkus (2026-12-31): nem szobai üzenet, hanem PART reason.
	reason := "🔄 Channel cycle"
	if requester != "" {
		if strings.EqualFold(channel, "#magyar") || strings.EqualFold(channel, "#csalad") {
			reason = fmt.Sprintf("🔄 Cycle %d másodperc múlva vissza, kérte: %s", secs, requester)
		} else {
			reason = fmt.Sprintf("🔄 Cycling in %d seconds, requested by %s", secs, requester)
		}
	}
	// Console watchdog must not rejoin after 2s during the wait.
	p.bot.HoldRejoin(channel, wait+5*time.Second)
	// Async cycle indítása
	go func() {
		time.Sleep(300 * time.Millisecond)
		p.bot.SendRaw(fmt.Sprintf("PART %s :%s", channel, reason))
		time.Sleep(wait)
		p.bot.SendRaw(fmt.Sprintf("JOIN %s", channel))
	}()

	// PART reason mondja el, szobába nem írunk külön
}

func (p *CyclePlugin) setAutoCycle(enabled bool) {
	p.autoCycleEnabled = enabled
}

func (p *CyclePlugin) shouldAutoCycle(channel string) bool {
	if !p.autoCycleEnabled {
		return false
	}

	p.mu.RLock()
	defer p.mu.RUnlock()

	if ops, exists := p.ChannelOps[channel]; exists && ops[p.botNick] {
		return false
	}

	users := p.ChannelUsers[channel]
	userCount := len(users)

	if userCount == 0 {
		return true
	}

	ops := p.ChannelOps[channel]
	totalOps := len(ops)

	if userCount > 20 && totalOps == 0 {
		// Nagyszoba, senkinek sincs @ → felesleges próbálkozni
		return false
	}

	nonBotCount := 0
	for nick := range users {
		if nick != p.botNick {
			nonBotCount++
			if nonBotCount > 0 {
				break
			}
		}
	}
	return nonBotCount == 0
}

func (p *CyclePlugin) OnTick() []YnMIrC.Message {
	now := time.Now()
	if now.Sub(p.lastCheck) < p.checkInterval {
		return nil
	}
	p.lastCheck = now

	if !p.autoCycleEnabled {
		return nil
	}

	// Összes csatorna begyűjtése
	p.mu.RLock()
	channels := make([]string, 0, len(p.ChannelUsers))
	for channel := range p.ChannelUsers {
		channels = append(channels, channel)
	}
	p.mu.RUnlock()

	// Async ellenőrzés minden csatornára
	for _, channel := range channels {
		if p.shouldAutoCycle(channel) {
			log.Printf("Automatikus cycle indítása: %s", channel)
			go p.autoCycleChannel(channel)
			break // Egyszerre csak egyet
		}
	}

	return nil
}

func (p *CyclePlugin) autoCycleChannel(channel string) {
	p.bot.SendRaw(fmt.Sprintf("PART %s :🔄 Auto cycle", channel))
	time.Sleep(1 * time.Second)
	p.bot.SendRaw(fmt.Sprintf("JOIN %s", channel))
}

func (p *CyclePlugin) initializeChannels() {
	time.Sleep(5 * time.Second)
}

// Optimált eseménykezelők
func (p *CyclePlugin) HandleJoin(nick, channel string) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if users, exists := p.ChannelUsers[channel]; exists {
		users[nick] = true
	} else {
		p.ChannelUsers[channel] = map[string]bool{nick: true}
	}
}

func (p *CyclePlugin) HandlePart(nick, channel string) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if users, exists := p.ChannelUsers[channel]; exists {
		delete(users, nick)
	}
	if ops, exists := p.ChannelOps[channel]; exists {
		delete(ops, nick)
	}
}

func (p *CyclePlugin) HandleQuit(nick string) {
	p.mu.Lock()
	defer p.mu.Unlock()

	for _, users := range p.ChannelUsers {
		delete(users, nick)
	}
	for _, ops := range p.ChannelOps {
		delete(ops, nick)
	}
}

func (p *CyclePlugin) HandleMode(channel, mode, nick, setBy string) {

	if !strings.Contains(mode, "o") || nick == "" {
		return
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	ops, exists := p.ChannelOps[channel]
	if !exists {
		ops = make(map[string]bool)
		p.ChannelOps[channel] = ops
	}

	if strings.HasPrefix(mode, "+") {
		ops[nick] = true
	} else if strings.HasPrefix(mode, "-") {
		delete(ops, nick)
	}

	//log.Printf("DEBUG: HandleMode - channel: %s, mode: %s, nick: %s, setBy: %s",
	//    channel, mode, nick, setBy)
}

// Callback-ek bekötése - javított verzió
func (p *CyclePlugin) RegisterCallbacks(bot *YnMIrC.Client) {
	bot.OnJoin = func(channel, nick, hostmask string) {
		p.HandleJoin(nick, channel)
		// Auto-op hozzáadva
		if nick != p.botNick && p.adminPlugin != nil {
			go func() {
				time.Sleep(300 * time.Millisecond)
				// p.adminPlugin.AutoApplyUserModes(nick, hostmask, channel)
			}()
		}
	}

	bot.OnPart = func(channel, nick, reason string) {
		p.HandlePart(nick, channel)
	}

	bot.OnQuit = func(nick, reason string) {
		p.HandleQuit(nick)
	}

	bot.OnMode = func(channel, modes, args, setBy string) {
		// Gyors szűrés
		if strings.Contains(modes, "o") {
			p.HandleMode(channel, modes, args, setBy)
		}
	}

	bot.OnNames = func(channel string, names []string) {
		p.HandleNamesList(channel, names)
	}
}
