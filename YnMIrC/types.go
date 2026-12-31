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
	"net"
	"sync"
	"time"
	//	"fmt"
	"database/sql"
	"git.ynm.hu/markus/YnM-Go/YnMConfig"
)

// ──────────────────────── Típusok ────────────────────────────

// Message represents an incoming IRC message
type Message struct {
	Sender      string
	Nick        string
	Hostmask    string
	Channel     string
	Text        string
	Command     string
	IsCommand   bool
	CommandText string
	Params      []string
	Time        time.Time
	// IRCv3 message tags (pl. batch, time). Replay=true, ha az üzenet
	// history visszajátszásból érkezett (belépés előtti régi üzenet);
	// ilyen üzenet parancsként soha nem futhat le.
	Tags       map[string]string
	ServerTime time.Time
	Replay     bool
	// OriginBot is the child/slave bot name when the command arrived on
	// another network. Empty means the main YnM-Go connection.
	OriginBot string
	// Network is the public IRC server host the message arrived on
	// (e.g. irc.ynm.hu, ruschat.net); used to scope per-server stats.
	Network string
	// Account is the resolved central YnM account name, if known. On a
	// slave network this comes from the scoped login session or a linked
	// host; the IRC nick alone is never trusted as the account.
	Account string
	// ReplyMode is the user's profile setting: private, notice or channel.
	ReplyMode string
	// ReplyFunc routes a delayed/asynchronous command reply back through
	// the bot/network the command came from. It returns false when the
	// reply could not be routed.
	ReplyFunc func(text string) bool
	// Source is the transport the message arrived on: "" or "irc"
	// for the main IRC connection, "whatsapp" for the WhatsApp
	// module. SourceID is the transport-native sender id (WhatsApp
	// phone number); private, never logged or shown publicly.
	Source   string
	SourceID string
	// EffectiveLevel is the dispatch-resolved permission level
	// (0=user/visitor, 1=VIP, 2=mod, 3=admin, 4=owner) including
	// slave server/channel scope. HasEffectiveLevel=false means the
	// handler must resolve it itself (e.g. Discord direct dispatch).
	EffectiveLevel    int
	HasEffectiveLevel bool
	// Registered is true when the sender resolved to a registered
	// YnM account (hostmask, login session or WhatsApp identity),
	// even at level 0. Visitors have Registered=false.
	Registered bool
	// AddressedToBot: channel message explicitly addressed to this
	// bot's own nick ("YnM-Beta restart"). Dangerous bot-control
	// commands in a channel require it, so another bot in the same
	// channel never reacts.
	AddressedToBot bool
}

// DailyQuoteTarget egy slave bot csatornája, ahova a napi idézet megy
// (slaves.yaml: daily_quote_channels, pl. undernet bot -> #pestiek).
type DailyQuoteTarget struct {
	BotName string
	Channel string
}

// WhoisData contains information from a WHOIS response
type WhoisData struct {
	Nick     string
	Username string
	Hostname string
	Realname string
	Hostmask string // nick!user@host format

	// Channel információk
	Channels []string // channels the user is in

	// Server információk
	Server     string // server the user is connected to
	ServerInfo string // server description/info

	// Időzítés
	Idle       int   // idle time in seconds
	SignonTime int64 // Unix timestamp when user connected

	// Account/Auth (IRC services)
	Account    string // NickServ account name (RPL_WHOISACCOUNT - 330)
	IsLoggedIn bool   // whether user is identified

	// Kapcsolat információk
	IPAddress string // IP address (if visible, some servers show this)
	IsSecure  bool   // using TLS/SSL connection

	// Operator/Mode információk
	IsOper  bool   // IRC operator
	IsBot   bool   // marked as bot
	IsAway  bool   // away status
	AwayMsg string // away message

	// Extra információk (szerver-specifikus)
	Modes string            // user modes (+i, +x, etc)
	Extra map[string]string // egyéb szerver-specifikus adatok

	// Metaadatok
	Raw []string // raw WHOIS response lines (debugging)
}

// Az irc.Client-hez adjuk hozzá ezt az interfészt:
type JoinHandler interface {
	OnJoin(channel, nick, hostmask string)
}

// ChannelUser represents a user in a channel with their modes
type ChannelUser struct {
	Nick     string
	Hostmask string
	Modes    string // "ov" for op+voice, "o" for just op, etc.
	JoinTime time.Time
}

// Channel represents an IRC channel
type Channel struct {
	Name      string
	Topic     string
	TopicBy   string
	TopicTime time.Time
	Users     map[string]*ChannelUser
	Modes     string
	Key       string // channel key if any
	Limit     int    // user limit if any
	CreatedAt time.Time
	mu        sync.RWMutex
}

// NewChannel creates a new Channel instance
func NewChannel(name string) *Channel {
	return &Channel{
		Name:      name,
		Users:     make(map[string]*ChannelUser),
		CreatedAt: time.Now(),
	}
}

// AddUser adds a user to the channel
func (ch *Channel) AddUser(nick, hostmask, modes string) {
	ch.mu.Lock()
	defer ch.mu.Unlock()

	ch.Users[nick] = &ChannelUser{
		Nick:     nick,
		Hostmask: hostmask,
		Modes:    modes,
		JoinTime: time.Now(),
	}
}

// RemoveUser removes a user from the channel
func (ch *Channel) RemoveUser(nick string) {
	ch.mu.Lock()
	defer ch.mu.Unlock()
	delete(ch.Users, nick)
}

// GetUser gets a user from the channel
func (ch *Channel) GetUser(nick string) (*ChannelUser, bool) {
	ch.mu.RLock()
	defer ch.mu.RUnlock()
	user, exists := ch.Users[nick]
	return user, exists
}

// UpdateUserModes updates a user's modes in the channel
func (ch *Channel) UpdateUserModes(nick, modes string, add bool) {
	ch.mu.Lock()
	defer ch.mu.Unlock()

	user, exists := ch.Users[nick]
	if !exists {
		return
	}

	if add {
		// Add modes that don't exist
		for _, mode := range modes {
			if !containsRune(user.Modes, mode) {
				user.Modes += string(mode)
			}
		}
	} else {
		// Remove modes
		newModes := ""
		for _, existingMode := range user.Modes {
			if !containsRune(modes, existingMode) {
				newModes += string(existingMode)
			} else {
			}
		}
		user.Modes = newModes
	}
}

// GetUserCount returns the number of users in the channel
func (ch *Channel) GetUserCount() int {
	ch.mu.RLock()
	defer ch.mu.RUnlock()
	return len(ch.Users)
}

// GetUserList returns a slice of all user nicks
func (ch *Channel) GetUserList() []string {
	ch.mu.RLock()
	defer ch.mu.RUnlock()

	users := make([]string, 0, len(ch.Users))
	for nick := range ch.Users {
		users = append(users, nick)
	}
	return users
}

// HasUser checks if a user is in the channel
func (ch *Channel) HasUser(nick string) bool {
	ch.mu.RLock()
	defer ch.mu.RUnlock()
	_, exists := ch.Users[nick]
	return exists
}

// SetTopic sets the channel topic
func (ch *Channel) SetTopic(topic, setBy string) {
	ch.mu.Lock()
	defer ch.mu.Unlock()
	ch.Topic = topic
	ch.TopicBy = setBy
	ch.TopicTime = time.Now()
}

// Client represents the main IRC client structure
type Client struct {
	conn          net.Conn
	config        *YnMConfig.Config
	OnConnect     func()
	OnMessage     func(Message)
	OnJoin        func(channel, nick, hostmask string)
	OnPart        func(channel, nick, reason string)
	OnQuit        func(nick, reason string)
	OnKick        func(channel, kicked, kicker, reason string)
	OnNickChange  func(oldNick, newNick string)
	OnTopic       func(channel, topic, setBy string)
	OnMode        func(channel, modes, args string, setBy string)
	OnPong        func(pongID string)
	OnLoginFailed func(reason string)
	// OnError: Error/Warn/info jelzés #YnM-Debug felé (debug_report.go).
	OnError         func(level, msg string)
	OnLoginSuccess  func()
	OnChannelJoined func(channel string)
	OnChannelParted func(channel string)
	OnNames         func(channel string, names []string)
	OnWho           func(channel, nick, hostmask string)
	OnEndOfWho      func(channel string)
	// OnOutgoingChannelMessage fires for every channel PRIVMSG the
	// bot itself sends (announcements, replies), so transports like
	// WhatsApp can relay them. Not fired for relayed incoming
	// transport messages (SendMessageDirectNoRelay).
	OnOutgoingChannelMessage func(channel, text string)
	OutgoingHooks []func(channel, text string)

	mu               sync.RWMutex
	connected        bool
	disconnectChan   chan struct{}
	reconnecting     bool
	loggedIn         bool
	manualDisconnect bool
	// Login kapu (login_gate.go): 001 + teljes azonosítás előtt
	// csak a console szobába szabad belépni.
	registered   bool
	authComplete bool
	authFailed   bool
	// consoleFallbackJoined: 1 perc sikertelen login után a bot
	// belépett a console szobába; Warn egyszer ment, utána csend
	// a sikeres loginig.
	consoleFallbackJoined bool
	// rejoinHold: intentional cycle part — console watchdog must not
	// rejoin before this time (channel lower -> until).
	rejoinHold   map[string]time.Time
	pendingJoins []pendingJoin
	connectGen   int
	//Undernet
	undernetLoginSent bool
	undernetLoggedIn  bool
	// Undernet X online-ellenőrzés (/msg X info) LOGIN előtt:
	// ha X nem válaszol, csendben várunk ritka újraellenőrzéssel,
	// Warn csak állapotváltozáskor megy debugba.
	undernetXOnline       bool
	undernetXProbePending bool
	undernetLoginPending  bool
	undernetAuthAt        time.Time
	lastLoginWarn         string
	// Login hiba oka (szerver/X/NickServ válasz, titok nélkül) és
	// újrapróbálkozások száma — log/console jelzéshez.
	lastAuthError   string
	loginRetryCount int
	debugSeen       map[string]time.Time

	// Enhanced channel and user tracking
	channels           map[string]*Channel
	nick               string
	channelModeHandler ChannelModeHandler

	// SASL settings
	useSASL  bool
	saslUser string
	saslPass string

	// Message sending queue (optimization)
	sendQueue chan string
	sendDone  chan struct{}

	// WHOIS handling
	whoisData     map[string]*WhoisData
	whoisMutex    sync.Mutex
	whoisChannels map[string][]chan *WhoisData
	//bot
	whoBotPrefixMu sync.RWMutex
	whoBotPrefix   map[string]string

	// Rate limiting
	lastMessageTime time.Time
	messageDelay    time.Duration
	lastMessage     time.Time
	messageMutex    sync.Mutex
	startedAt       time.Time
	plugins         []interface{}
	pluginMu        sync.RWMutex
	db              *sql.DB

	// History replay védelem (Ergo autoreplay-on-join): aktív BATCH-ok
	// (batch id -> típus, pl. chathistory), saját csatorna-belépések ideje,
	// és a CAP egyeztetés állapota.
	activeBatches       map[string]string
	channelJoinedAt     map[string]time.Time
	connectedAt         time.Time
	capHistoryRequested bool
	capFallbackTried    bool

	// Short-lived routes for command replies produced by plugins through
	// SendMessage/SendNotice instead of a returned string. This is what
	// keeps a slave-origin reply on the slave's own network.
	replyRoutesMu sync.Mutex
	replyRoutes   []*replyRoute
}

// IRCClient interface for better testability and abstraction
type IRCClient interface {
	Connect() error
	Disconnect()
	SendMessage(target, text string)
	SendRaw(msg string) error
	Join(channel string)
	Part(channel string, reason string)
	GetNick() string
	GetChannels() []string
	GetChannelUsers(channel string) []string
	GetUserModes(channel, nick string) string
	GetChannelUserHostmask(channel, nick string) string
	GetWhoisData(nick string) *WhoisData
	IsConnected() bool
	IsLoggedIn() bool
	IsChannel(name string) bool
	Config() *YnMConfig.Config
}

// Helper function
func containsRune(s string, r rune) bool {
	for _, char := range s {
		if char == r {
			return true
		}
	}
	return false
}

func (c *Client) AddPlugin(plugin interface{}) {
	c.pluginMu.Lock()
	defer c.pluginMu.Unlock()
	c.plugins = append(c.plugins, plugin)
}

type ChannelModeHandler interface {
	HandleModeChange(channel, setter, modes string, args []string)
	GetSavedModes(channel string) (string, error)
}

func (c *Client) SetChannelModeHandler(h ChannelModeHandler) {
	c.channelModeHandler = h
}

func (c *Client) RegisterOutgoingHook(fn func(channel,text string)){c.OutgoingHooks=append(c.OutgoingHooks,fn)}
