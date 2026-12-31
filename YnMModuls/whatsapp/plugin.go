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

// YnM-Go WhatsApp module: the former YnM-Bridge, merged into the bot.
//
// One process, two transports: IRC and WhatsApp. WhatsApp group
// messages relay to the mapped IRC channel and run through the bot's
// normal command dispatch (same permissions, phone -> account identity
// mapping), so commands work on WhatsApp even if the IRC server is
// down. IRC channel messages (including the bot's own announcements)
// relay to the mapped WhatsApp group with link previews; !clear revokes
// bot-sent WhatsApp messages.
//
// Privacy: config, session DB and sent-message DB are private files
// (0600, gitignored). Phone numbers and group JIDs are never logged.

import (
	"context"
	"crypto/sha256"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"git.ynm.hu/markus/YnM-Go/YnMIrC"

	_ "github.com/mattn/go-sqlite3"
	"go.mau.fi/whatsmeow"
	waProto "go.mau.fi/whatsmeow/binary/proto"
	"go.mau.fi/whatsmeow/store/sqlstore"
	"go.mau.fi/whatsmeow/types"
	waLog "go.mau.fi/whatsmeow/util/log"
	"google.golang.org/protobuf/proto"
)

// Dispatcher is implemented by the bot's PluginManager.
type Dispatcher interface {
	// DispatchTransportMessage runs a WhatsApp-origin message through
	// the normal command dispatch and returns the reply text.
	DispatchTransportMessage(msg YnMIrC.Message) string
	// SendIRC delivers a relayed WhatsApp message to an IRC channel
	// without re-relaying it back to WhatsApp.
	SendIRC(channel, text string)
	// IRCConnected reports whether the IRC transport is up.
	IRCConnected() bool
	// BotNick is the bot's current IRC nick.
	BotNick() string
	// UserRole returns the account role for nick/hostmask in a
	// channel ("" = no rights).
	UserRole(nick, hostmask, channel string) string
	// UpsertWhatsAppUser saves a WhatsApp identity account + role.
	UpsertWhatsAppUser(nick, hostmask, role, addedBy string) (string, error)
	// RemoveWhatsAppUser unlinks a WhatsApp identity account.
	RemoveWhatsAppUser(nick, hostmask string) error
	// UpsertHostUser saves an IRC host/hostmask account + role
	// (IRC !add form), preserving any WhatsApp identity.
	UpsertHostUser(nick, hostmask, role, addedBy string) (string, error)
	// RemoveHostUser removes the IRC (non-WhatsApp) hostmasks of
	// nick and returns them.
	RemoveHostUser(nick string) ([]string, error)
	// ListHostUsers lists accounts with IRC hostmasks.
	ListHostUsers() ([]HostUser, error)
}

// HostUser is one IRC host-bound account for !add list on IRC.
type HostUser struct {
	Nick      string
	Role      string
	Hostmasks []string
}

type recentMessage struct {
	MessageID  string
	SenderName string
	Channel    string
	Text       string
	Timestamp  time.Time
}

type queuedMessage struct {
	channel    string
	groupJID   string // exact target pair (private, never logged)
	relay      bool   // false = source-side command reply (direction-exempt)
	senderNick string
	message    string
	enqueuedAt time.Time
}

type ircQueuedMessage struct {
	channel  string
	groupJID string // exact source pair (private, never logged)
	text     string
	at       time.Time
}

type Plugin struct {
	cfg        *Config
	cfgPath    string
	cfgMutex   sync.Mutex
	dispatcher Dispatcher
	ctx        context.Context
	cancel     context.CancelFunc

	waClient *whatsmeow.Client
	store    *sentStore

	// Second WhatsApp account ("YnM"); nil until init. Existing
	// session/relay/puppet/alert behaviour is unchanged.
	ynm *ynmAccount

	// Join-request screening (private store + group-admin state).
	joinClient     joinWhatsAppClient
	joinStore      *joinStore
	joinAdminMutex sync.Mutex
	joinGroupAdmin map[string]joinAdminState

	recentMessages map[string]*recentMessage
	messageMutex   sync.RWMutex

	previewCache map[string]*previewCacheEntry
	previewMutex sync.Mutex

	sendQueue  []queuedMessage
	queueMutex sync.Mutex
	queueWake  chan struct{}

	ircQueue      []ircQueuedMessage
	ircQueueMutex sync.Mutex

	rateTracker map[string][]time.Time
	rateMutex   sync.Mutex

	// Private-reply group warning throttle (channel+phone -> last).
	privateWarnMutex sync.Mutex
	privateWarnLast  map[string]time.Time

	ircMsgTracker map[string]time.Time
	trackerMutex  sync.Mutex

	waReconnectMutex sync.Mutex
	waReconnecting   bool
	waLoggedOut      bool

	// Owner console QR pairing state (code never logged/stored).
	pairingMutex       sync.Mutex
	pairing            bool
	qrCode             string
	qrExpiry           time.Time
	manualDisconnected bool

	puppets *puppetManager

	startOnce sync.Once
	stopOnce  sync.Once
	stopped   chan struct{}
}

func New(cfg *Config, dispatcher Dispatcher) *Plugin {
	ctx, cancel := context.WithCancel(context.Background())
	return &Plugin{
		cfg:             cfg,
		cfgPath:         DefaultConfigPath,
		dispatcher:      dispatcher,
		ctx:             ctx,
		cancel:          cancel,
		recentMessages:  make(map[string]*recentMessage),
		previewCache:    make(map[string]*previewCacheEntry),
		queueWake:       make(chan struct{}, 1),
		rateTracker:     make(map[string][]time.Time),
		privateWarnLast: make(map[string]time.Time),
		ircMsgTracker:   make(map[string]time.Time),
		joinGroupAdmin:  make(map[string]joinAdminState),
		stopped:         make(chan struct{}),
	}
}

// SetConfigPath records where the private config lives so !add can
// persist identity changes back to it.
func (p *Plugin) SetConfigPath(path string) {
	if path != "" {
		p.cfgPath = path
	}
}

// Name for scheduled-plugin bookkeeping.
func (p *Plugin) Name() string { return "whatsapp" }

// Start connects WhatsApp using the stored private session. With no
// session it does NOT print a QR code into the bot journal (the code
// would leak into logs); pairing is a deliberate manual step.
func (p *Plugin) Start() {
	p.startOnce.Do(func() {
		if err := p.initWhatsApp(); err != nil {
			log.Printf("⚠️ WhatsApp modul inicializálási hiba: %v", err)
			return
		}
		if err := p.initYnMAccount(); err != nil {
			log.Printf("⚠️ YnM WhatsApp fiók inicializálási hiba (meglévő út marad): %v", err)
		}
		go p.sendQueueWorker()
		go p.cleanupLoop()
		go p.joinRequestLoop()
		go p.puppetAutoLoop()
		if p.waClient.Store.ID == nil {
			log.Println("⚠️ WhatsApp: nincs tárolt session, párosítás kell (QR) — modul várakozik")
			return
		}
		if err := p.waClient.Connect(); err != nil {
			log.Printf("⚠️ WhatsApp csatlakozás hiba, újrapróbálkozom: %v", err)
			go p.scheduleWAReconnect()
			return
		}
		log.Println("✅ WhatsApp modul elindítva")
	})
}

func (p *Plugin) Stop() {
	p.stopOnce.Do(func() {
		if p.puppets != nil {
			seen := map[string]bool{}
			for _, st := range p.puppetStates() {
				if !seen[st.Nick] {
					seen[st.Nick] = true
					p.puppetStop(st.Nick, "")
				}
			}
		}
		close(p.stopped)
		p.cancel()
		if p.waClient != nil {
			p.waClient.Disconnect()
		}
		if p.ynm != nil && p.ynm.client != nil {
			p.ynm.client.Disconnect()
		}
		if p.store != nil {
			p.store.close()
		}
		if p.joinStore != nil {
			p.joinStore.close()
		}
		log.Println("🛑 WhatsApp modul leállítva")
	})
}

// Close is an alias for Stop (plugin shutdown interface).
func (p *Plugin) Close() { p.Stop() }

func (p *Plugin) initWhatsApp() error {
	dir := filepath.Dir(p.cfg.DatabasePath)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	_ = os.Chmod(dir, 0o700)

	store, err := openSentStore(p.cfg.SentDBPath)
	if err != nil {
		return err
	}
	p.store = store
	p.store.cleanup()

	if p.cfg.joinRequestsEnabled() {
		joinStore, err := openJoinStore(p.cfg.JoinRequests.DBPath)
		if err != nil {
			return err
		}
		p.joinStore = joinStore
		for _, suffix := range []string{"", "-wal", "-shm"} {
			_ = os.Chmod(p.cfg.JoinRequests.DBPath+suffix, 0o600)
		}
		log.Println("WhatsApp join-request screening ready (!join list/approve/reject/status, admin/owner)")
	}
	log.Printf("WhatsApp sent-message store ready (%d stored messages)", store.count())

	dbPath := p.cfg.DatabasePath
	if !strings.Contains(dbPath, "?") {
		dbPath += "?"
	} else {
		dbPath += "&"
	}
	dbPath += "_foreign_keys=on&_journal_mode=WAL&_busy_timeout=5000&_synchronous=NORMAL"

	dbLog := waLog.Stdout("Database", "WARN", true)
	container, err := sqlstore.New(p.ctx, "sqlite3", dbPath, dbLog)
	if err != nil {
		return fmt.Errorf("whatsapp session db: %w", err)
	}
	deviceStore, err := container.GetFirstDevice(p.ctx)
	if err != nil {
		return fmt.Errorf("whatsapp device store: %w", err)
	}
	// Session files are credentials: keep them private.
	for _, suffix := range []string{"", "-wal", "-shm"} {
		_ = os.Chmod(p.cfg.DatabasePath+suffix, 0o600)
		_ = os.Chmod(p.cfg.SentDBPath+suffix, 0o600)
	}
	clientLog := waLog.Stdout("Client", "ERROR", true)
	p.waClient = whatsmeow.NewClient(deviceStore, clientLog)
	p.joinClient = joinClientAdapter{p.waClient}
	p.waClient.AddEventHandler(p.handleWhatsAppMessage)
	p.waClient.AddEventHandler(p.handleWhatsAppEvents)
	return nil
}

func (p *Plugin) cleanupLoop() {
	ticker := time.NewTicker(10 * time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-p.stopped:
			return
		case <-ticker.C:
		}
		p.messageMutex.Lock()
		cutoff := time.Now().Add(-24 * time.Hour)
		for id, m := range p.recentMessages {
			if m.Timestamp.Before(cutoff) {
				delete(p.recentMessages, id)
			}
		}
		p.messageMutex.Unlock()
		if p.store != nil {
			p.store.cleanup()
		}
		p.trackerMutex.Lock()
		for fp, at := range p.ircMsgTracker {
			if time.Since(at) > time.Minute {
				delete(p.ircMsgTracker, fp)
			}
		}
		p.trackerMutex.Unlock()
	}
}

// OnTick flushes WhatsApp->IRC messages queued while IRC was down.
func (p *Plugin) OnTick() []YnMIrC.Message {
	p.flushIRCQueue()
	return nil
}

func (p *Plugin) flushIRCQueue() {
	if p.dispatcher == nil || !p.dispatcher.IRCConnected() {
		return
	}
	p.ircQueueMutex.Lock()
	queue := p.ircQueue
	p.ircQueue = nil
	p.ircQueueMutex.Unlock()
	for _, item := range queue {
		if time.Since(item.at) > 30*time.Minute {
			continue
		}
		if item.groupJID != "" && !p.cfg.allowsWhatsAppToIRCGroup(item.groupJID) {
			continue
		}
		p.dispatcher.SendIRC(item.channel, item.text)
	}
}

// sendToIRC relays a WhatsApp message to IRC with the nick-only
// sender prefix ([<nick>]), queueing while IRC is down
// instead of dropping it. The pair direction must allow
// WhatsApp->IRC; commands still dispatch on WhatsApp regardless.
func (p *Plugin) sendToIRC(channel, groupJID, prefix, message string) {
	if groupJID != "" {
		if !p.cfg.allowsWhatsAppToIRCGroup(groupJID) {
			return
		}
	} else if !p.cfg.allowsWhatsAppToIRCChannel(channel) {
		return
	}
	message = convertWAFormatting(p.convertWhatsAppMentionsToIRC(message))
	parts := splitIRCMessage(message, 400)
	for i, part := range parts {
		text := part
		if i == 0 && prefix != "" {
			text = prefix + " " + part
		}
		if p.dispatcher != nil && p.dispatcher.IRCConnected() {
			p.dispatcher.SendIRC(channel, text)
			continue
		}
		p.ircQueueMutex.Lock()
		if len(p.ircQueue) < 200 {
			p.ircQueue = append(p.ircQueue, ircQueuedMessage{channel: channel, groupJID: groupJID, text: text, at: time.Now()})
		}
		p.ircQueueMutex.Unlock()
	}
}

// HandleMessage is the IRC-side entry: relay mapped-channel messages
// to WhatsApp and handle !clear. Always returns "" so other plugins
// still process the message (commands included).
func (p *Plugin) HandleMessage(msg YnMIrC.Message) string {
	if msg.Source == "whatsapp" || msg.Replay {
		return ""
	}
	if YnMIrC.IsPuppetSender(msg.Sender) || YnMIrC.IsPuppetSender(msg.Hostmask) {
		return "" // puppet echo: no command, no relay back to WhatsApp
	}
	// YnM-Muse nick is IRC-only (Markus 2026-12-31): its lines
	// (and any [Muse] line) never relay to WhatsApp as human chat.
	if strings.EqualFold(msg.Nick, "YnM-Muse") {
		return ""
	}
	if _, ok := claudeReplyText(msg.Text); ok {
		return ""
	}
	if msg.Command != "" && !strings.EqualFold(msg.Command, "PRIVMSG") {
		return "" // MODE/JOIN/... room events never relay to WhatsApp
	}
	// !add (owner-only WhatsApp user/role management) works from any
	// IRC channel/private and is never relayed to WhatsApp: it
	// carries a phone number.
	if reply, handled := p.handleAddCommand(msg); handled {
		return reply
	}
	// !join (admin/owner join-request decisions) is never relayed to
	// WhatsApp; the reply is private (phone/answer data). Decisions
	// call WhatsApp, so answer asynchronously when a reply route exists.
	if isJoinCommandText(msg.Text) {
		if msg.ReplyFunc != nil {
			go func() {
				if reply, handled := p.handleJoinCommand(msg); handled && reply != "" {
					msg.ReplyFunc(reply)
				}
			}()
			return "📥 !join feldolgozás, a válasz privátban érkezik."
		}
		reply, _ := p.handleJoinCommand(msg)
		return reply
	}
	// !fb (owner Facebook posting) is never relayed to WhatsApp:
	// it carries the unpublished post text / confirmation code.
	if waCommandName(msg.Text) == "fb" {
		return ""
	}
	// !apitoken / !api is never relayed to WhatsApp: the confirmation
	// code must not land in a group.
	if waCommandName(msg.Text) == "apitoken" || waCommandName(msg.Text) == "api" || waCommandName(msg.Text) == "owner" || waCommandName(msg.Text) == "chgpass" || waCommandName(msg.Text) == "forgetpass" || waCommandName(msg.Text) == "meghivo" || waCommandName(msg.Text) == "meghívó" || waCommandName(msg.Text) == "invite" {
		return ""
	}
	channel := msg.Channel
	// !clean / !clear (admin): revoke bot WhatsApp messages in the
	// mapped group AND clean the bot's own logs. Works from any
	// room/private too; unmapped rooms just clean the logs.
	if cmd := parseClearCommand(msg.Text); cmd.isCommand {
		if !p.isIRCAdmin(msg) {
			return "🧹 !clean: csak admin/owner használhatja."
		}
		if !cmd.valid {
			return "🧹 Használat: !clean | !clean <darab> | !clean @nick (WhatsApp üzenetek + bot napló tisztítása)"
		}
		nick, replyFunc := msg.Nick, msg.ReplyFunc
		go func() {
			summary := p.executeClear(channel, cmd, nick)
			switch {
			case strings.HasPrefix(channel, "#") && p.dispatcher != nil:
				p.dispatcher.SendIRC(channel, summary)
			case replyFunc != nil:
				replyFunc(summary)
			}
		}()
		return ""
	}
	if !p.cfg.isMappedChannel(channel) {
		return ""
	}
	// !topic <szöveg> from IRC: post+pins in the mapped WhatsApp
	// group (WhatsApp has no channel topic; the pin is its place).
	if cmd := parseTopicCommand(msg.Text); cmd.isCommand {
		if !p.topicScopeAllowed(msg) {
			return "⛔ !topic: csak admin/owner használhatja."
		}
		if cmd.unpin || strings.TrimSpace(cmd.text) == "" {
			return "📌 IRC-ről: !topic <szöveg> — kiírja és kitűzi a WhatsApp csoportban. Levenni WhatsAppon lehet reply + !unpin paranccsal."
		}
		go func() {
			summary := p.executeTopicPinIRC(channel, cmd, msg.Nick)
			if p.dispatcher != nil {
				p.dispatcher.SendIRC(channel, summary)
			}
		}()
		return ""
	}
	if p.dispatcher != nil && msg.Nick == p.dispatcher.BotNick() {
		return "" // bot's own lines relay via RelayOutgoing
	}
	text := msg.Text
	p.relayIRCMessage(channel, msg.Nick, text)
	return ""
}

// RelayOutgoing mirrors the bot's own IRC channel messages to the
// mapped WhatsApp group(s) in EVERY relay-direction setting
// (Márkus, 2026-12-30): the direction setting governs human chat
// only; the bot itself always shows on both sides. Mode events
// (+v/-v/...) are room state, not bot chat, and never mirror.
func (p *Plugin) RelayOutgoing(channel, text string) {
	if !p.cfg.isMappedChannel(channel) || isModeEventText(text) {
		return // mode events (+v/-v/...) never go to WhatsApp
	}
	// Muse replies (Markus 2026-12-31): a [Muse] bot line is
	// IRC-ONLY here. It must NEVER go to WhatsApp from the bot
	// outgoing path, not even via the YnM-Muse account: an
	// IRC-origin Muse reply stays on IRC. WhatsApp-origin
	// replies are sent explicitly by the Claude webhook
	// (Source=whatsapp/both) via SendClaudeWhatsApp, from the
	// YnM-Muse account only, no prefix, never bot-mirrored.
	if _, ok := claudeReplyText(text); ok {
		return
	}
	sender := ""
	if p.dispatcher != nil {
		sender = p.dispatcher.BotNick()
	}
	p.sendBotToWhatsApp(channel, sender, p.convertIRCMentions(stripIRCCodes(text)))
}

// sendBotToWhatsApp queues a bot-originated message for every group
// mapped to channel, exempt from the human relay direction
// (relay=false, so queue purge/drain never drops it on a direction
// change). Mode-event text is still dropped.
func (p *Plugin) sendBotToWhatsApp(channel, senderNick, message string) {
	if isModeEventText(message) {
		return
	}
	for _, jid := range p.cfg.groupJIDsForChannel(channel) {
		p.enqueueWhatsApp(channel, jid, false, senderNick, message)
	}
}

func (p *Plugin) relayIRCMessage(channel, sender, message string) {
	if strings.HasPrefix(message, "\x01ACTION ") && strings.HasSuffix(message, "\x01") {
		message = "* " + sender + " " + strings.TrimSuffix(strings.TrimPrefix(message, "\x01ACTION "), "\x01")
	}
	message = stripIRCCodes(message)
	if strings.TrimSpace(message) == "" {
		return
	}
	fingerprint := fmt.Sprintf("%x", sha256.Sum256([]byte(channel+":"+sender+":"+message)))
	p.trackerMutex.Lock()
	if lastSeen, exists := p.ircMsgTracker[fingerprint]; exists && time.Since(lastSeen) < 5*time.Second {
		p.trackerMutex.Unlock()
		return
	}
	p.ircMsgTracker[fingerprint] = time.Now()
	p.trackerMutex.Unlock()

	if !p.rateLimitAllow(sender) {
		log.Printf("WhatsApp relay rate limit: dropping message from %s in %s", sender, channel)
		return
	}
	p.sendToWhatsAppRelay(channel, sender, p.convertIRCMentions(message))
}

// --- Admin checks ---

func (p *Plugin) isIRCAdmin(msg YnMIrC.Message) bool {
	if YnMIrC.IsPuppetSender(msg.Sender) || YnMIrC.IsPuppetSender(msg.Hostmask) {
		return false
	}
	for _, admin := range p.cfg.Admins.IRC {
		if strings.EqualFold(msg.Nick, admin) {
			return true
		}
	}
	// Mapped identity with a known account also counts via role check
	// in dispatch; here the config list is the bridge-era rule.
	return false
}

func (p *Plugin) isWhatsAppAdmin(phone string) bool {
	phone = extractPhoneNumber(phone)
	for _, admin := range p.cfg.Admins.WhatsApp {
		if phone != "" && phone == extractPhoneNumber(admin) {
			return true
		}
	}
	return false
}

// --- !clear / !del ---

type clearCommand struct {
	isCommand bool
	valid     bool
	limit     int
	nick      string
}

func parseClearCommand(message string) clearCommand {
	fields := strings.Fields(strings.TrimSpace(message))
	if len(fields) == 0 {
		return clearCommand{}
	}
	cmd := strings.ToLower(fields[0])
	if cmd != "!clear" && cmd != "!clean" && cmd != "!del" {
		return clearCommand{}
	}
	c := clearCommand{isCommand: true, valid: true}
	if len(fields) == 1 {
		return c
	}
	if len(fields) > 2 {
		c.valid = false
		return c
	}
	arg := fields[1]
	if strings.EqualFold(arg, "all") {
		return c
	}
	if strings.HasPrefix(arg, "@") && len(arg) > 1 {
		c.nick = strings.TrimPrefix(arg, "@")
		return c
	}
	if n, err := strconv.Atoi(arg); err == nil && n > 0 {
		c.limit = n
		return c
	}
	c.valid = false
	return c
}

func (p *Plugin) executeClear(channel string, cmd clearCommand, actor string) string {
	// Bot log cleaning always runs (Márkus, 2026-12-31), even if
	// WhatsApp is down or there is nothing to revoke.
	logRes := cleanBotLogs(actor, channel)
	if p.waClient == nil || !p.waClient.IsConnected() {
		return "🧹 !clean: WhatsApp kapcsolat nem él, üzenet nem törölve; " + logRes.summary() + "."
	}
	msgs, err := p.store.list(channel, cmd.nick, cmd.limit)
	if err != nil {
		log.Printf("!clear: store query failed: %v", err)
		return "🧹 !clean: hiba az üzenettár olvasásakor; " + logRes.summary() + "."
	}
	if len(msgs) == 0 {
		return "🧹 !clean: nincs törölhető bot-üzenet ebben a szobában; " + logRes.summary() + "."
	}
	for i, j := 0, len(msgs)-1; i < j; i, j = i+1, j-1 {
		msgs[i], msgs[j] = msgs[j], msgs[i]
	}
	deleted, failed, tooOld := 0, 0, 0
	for i, m := range msgs {
		if i > 0 {
			time.Sleep(400 * time.Millisecond)
		}
		groupJID, err := types.ParseJID(m.GroupJID)
		if err != nil {
			failed++
			continue
		}
		ctx, cancel := context.WithTimeout(p.ctx, 15*time.Second)
		_, err = p.waClient.SendMessage(ctx, groupJID,
			p.waClient.BuildRevoke(groupJID, types.EmptyJID, m.MessageID))
		cancel()
		if err != nil {
			failed++
			log.Printf("!clear: revoke failed in %s: %v", channel, err)
			continue
		}
		deleted++
		if time.Since(m.Timestamp) > 60*time.Hour {
			tooOld++
		}
		p.store.remove(m.MessageID, m.GroupJID)
		p.messageMutex.Lock()
		delete(p.recentMessages, m.MessageID)
		p.messageMutex.Unlock()
	}
	log.Printf("!clear %s: %d revoked, %d failed, %d older than ~2.5 days", channel, deleted, failed, tooOld)
	summary := fmt.Sprintf("🧹 !clean: %d üzenet visszavonva mindenkinek; %s", deleted, logRes.summary())
	if failed > 0 {
		summary += fmt.Sprintf(", %d hiba", failed)
	}
	if tooOld > 0 {
		summary += fmt.Sprintf(" (%d túl régi volt, ~2,5 napnál idősebbet a WhatsApp nem töröl mindenkinek)", tooOld)
	}
	return summary + "."
}

// --- Mentions ---

func (p *Plugin) convertIRCMentions(message string) string {
	words := strings.Fields(message)
	for i, word := range words {
		if strings.HasPrefix(word, "@") {
			nick := strings.TrimRight(strings.TrimPrefix(word, "@"), ":,.")
			phone := ""
			if jid, ok := p.cfg.NickToJID[nick]; ok {
				phone = extractPhoneNumber(jid)
			}
			if phone == "" {
				// Fallback: contact display nick (e.g. @Markus) -> owner identity.
				if number, ok := p.phoneByNick(nick); ok {
					phone = number
				}
			}
			if phone != "" {
				words[i] = "@" + phone + strings.TrimPrefix(word, "@"+nick)
			}
		}
	}
	return strings.Join(words, " ")
}

func (p *Plugin) parseMentions(message string) []string {
	var mentionedJIDs []string
	seen := map[string]bool{}
	for _, word := range strings.Fields(message) {
		if !strings.HasPrefix(word, "@") {
			continue
		}
		mentioned := strings.TrimRight(strings.TrimPrefix(word, "@"), ":,.")
		var phone string
		if _, exists := p.cfg.Contacts[mentioned]; exists {
			phone = mentioned
		} else if isPhoneNumber(mentioned) {
			// Raw WhatsApp mention format: @<phone number>.
			phone = mentioned
		} else if number, exists := p.phoneByNick(mentioned); exists {
			phone = number
		}
		if phone != "" && !seen[phone] {
			seen[phone] = true
			mentionedJIDs = append(mentionedJIDs, phone+"@s.whatsapp.net")
		}
	}
	return mentionedJIDs
}

func (p *Plugin) phoneByNick(nick string) (string, bool) {
	for phone, name := range p.cfg.Contacts {
		if strings.EqualFold(name, nick) {
			return phone, true
		}
	}
	return "", false
}

var waMentionRe = regexp.MustCompile(`@(\+?[0-9]+)`)

func (p *Plugin) convertWhatsAppMentionsToIRC(message string) string {
	if !p.cfg.Security.ValidateMentions {
		return message
	}
	return waMentionRe.ReplaceAllStringFunc(message, func(match string) string {
		phone := strings.TrimPrefix(strings.TrimPrefix(match, "@"), "+")
		if nick, found := p.cfg.Contacts[phone]; found {
			return "@" + nick
		}
		return match
	})
}

// --- Identity ---

// identityFor resolves a WhatsApp sender to nick/account/hostmask.
// Unmapped senders get a display nick and a synthetic hostmask with
// no role; mapped senders carry their account's hostmask so existing
// permission checks apply.
func (p *Plugin) identityFor(phone string) (nick, account, hostmask string) {
	if id, ok := p.cfg.Identities[phone]; ok {
		nick = id.Nick
		account = id.Account
		hostmask = id.Hostmask
	}
	if nick == "" {
		nick = p.cfg.Contacts[phone]
	}
	if nick == "" {
		nick = "WhatsApp"
	}
	if hostmask == "" {
		hostmask = nick + "!whatsapp@" + phone + ".whatsapp"
	}
	return nick, account, hostmask
}

func (p *Plugin) displayName(phone string) string {
	if name, found := p.cfg.Contacts[phone]; found {
		return name
	}
	if id, ok := p.cfg.Identities[phone]; ok && id.Nick != "" {
		return id.Nick
	}
	return "WhatsApp"
}

// --- Sending to WhatsApp (queued, ordered) ---

const (
	sendQueueMax    = 100
	sendQueueExpiry = 10 * time.Minute
	waSendTimeout   = 30 * time.Second
)

// sendToWhatsAppRelay queues a HUMAN IRC->WhatsApp relay message
// for every mapped group whose pair direction allows it. Bot
// messages use sendBotToWhatsApp instead and ignore direction.
// Mode-event text is dropped in every direction.
func (p *Plugin) sendToWhatsAppRelay(channel, senderNick, message string) {
	if isModeEventText(message) {
		return
	}
	for _, jid := range p.cfg.groupJIDsForChannel(channel) {
		if p.cfg.allowsIRCToWhatsAppGroup(jid) {
			p.enqueueWhatsApp(channel, jid, true, senderNick, message)
		}
	}
}

// sendToWhatsApp queues a source-side WhatsApp command reply /
// warning. Direction settings do not block replies to a command
// asked on WhatsApp; mode-event text still never goes out.
func (p *Plugin) sendToWhatsApp(channel, senderNick, message string) {
	if isModeEventText(message) {
		return
	}
	jid, _ := p.cfg.groupJIDForChannel(channel)
	p.enqueueWhatsApp(channel, jid, false, senderNick, message)
}

func (p *Plugin) enqueueWhatsApp(channel, groupJID string, relay bool, senderNick, message string) {
	p.queueMutex.Lock()
	if len(p.sendQueue) >= sendQueueMax {
		p.queueMutex.Unlock()
		log.Printf("WhatsApp send queue full (%d), dropping message for %s", sendQueueMax, channel)
		return
	}
	p.sendQueue = append(p.sendQueue, queuedMessage{
		channel: channel, groupJID: groupJID, relay: relay,
		senderNick: senderNick, message: message, enqueuedAt: time.Now(),
	})
	p.queueMutex.Unlock()
	select {
	case p.queueWake <- struct{}{}:
	default:
	}
}

func (p *Plugin) sendQueueWorker() {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-p.stopped:
			return
		case <-ticker.C:
		case <-p.queueWake:
		}
		p.drainSendQueue()
	}
}

func (p *Plugin) drainSendQueue() {
	for {
		p.queueMutex.Lock()
		for len(p.sendQueue) > 0 && time.Since(p.sendQueue[0].enqueuedAt) > sendQueueExpiry {
			log.Printf("WhatsApp send queue: dropping expired message for %s", p.sendQueue[0].channel)
			p.sendQueue = p.sendQueue[1:]
		}
		if len(p.sendQueue) == 0 {
			p.queueMutex.Unlock()
			return
		}
		item := p.sendQueue[0]
		p.queueMutex.Unlock()

		if p.waClient == nil || !p.waClient.IsConnected() {
			return
		}
		if item.relay && (isModeEventText(item.message) ||
			(item.groupJID != "" && !p.cfg.allowsIRCToWhatsAppGroup(item.groupJID))) {
			// Direction changed while queued: drop, do not send.
			p.queueMutex.Lock()
			if len(p.sendQueue) > 0 && p.sendQueue[0].enqueuedAt.Equal(item.enqueuedAt) &&
				p.sendQueue[0].message == item.message {
				p.sendQueue = p.sendQueue[1:]
			}
			p.queueMutex.Unlock()
			continue
		}
		if err := p.sendToWhatsAppDirect(item.channel, item.groupJID, item.senderNick, item.message); err != nil {
			log.Printf("Failed to send to WhatsApp (%s): %v", item.channel, err)
			return
		}
		p.queueMutex.Lock()
		if len(p.sendQueue) > 0 && p.sendQueue[0].enqueuedAt.Equal(item.enqueuedAt) &&
			p.sendQueue[0].message == item.message {
			p.sendQueue = p.sendQueue[1:]
		}
		p.queueMutex.Unlock()
	}
}

func (p *Plugin) sendToWhatsAppDirect(channel, groupJID, senderNick, message string) error {
	jidStr := groupJID
	if jidStr == "" {
		var ok bool
		jidStr, ok = p.cfg.groupJIDForChannel(channel)
		if !ok {
			return fmt.Errorf("no WhatsApp group mapped to channel %s", channel)
		}
	}
	jid, err := types.ParseJID(jidStr)
	if err != nil {
		return err
	}
	text := message
	if p.cfg.senderPrefix() && senderNick != "" {
		text = "<" + senderNick + "> " + message
	}
	return p.sendWhatsAppText(jid, channel, senderNick, text, message)
}

// sendWhatsAppText sends one message with mentions/link preview and
// records it for !clear. originalText is used for URL/mention parsing.
func (p *Plugin) sendWhatsAppText(jid types.JID, channel, senderNick, text, originalText string) error {
	_, err := p.sendWhatsAppTextID(jid, channel, senderNick, text, originalText)
	return err
}

// sendWhatsAppTextID is sendWhatsAppText plus the sent message ID
// (needed to pin the bot's own topic message).
func (p *Plugin) sendWhatsAppTextID(jid types.JID, channel, senderNick, text, originalText string) (string, error) {
	mentions := p.parseMentions(originalText)
	url := extractFirstURL(originalText)

	var msg *waProto.Message
	if url != "" && p.cfg.Features.URLPreviews {
		if preview := p.fetchPreview(url); preview != nil {
			ext := &waProto.ExtendedTextMessage{
				Text:        proto.String(text),
				MatchedText: proto.String(url),
				Title:       proto.String(preview.Title),
				Description: proto.String(preview.Description),
			}
			if len(preview.Thumbnail) > 0 {
				ext.JPEGThumbnail = preview.Thumbnail
				ext.PreviewType = waProto.ExtendedTextMessage_IMAGE.Enum()
				ext.ThumbnailWidth = proto.Uint32(uint32(preview.ThumbWidth))
				ext.ThumbnailHeight = proto.Uint32(uint32(preview.ThumbHeight))
			}
			msg = &waProto.Message{ExtendedTextMessage: ext}
		}
	}
	if msg == nil && url != "" {
		msg = &waProto.Message{ExtendedTextMessage: &waProto.ExtendedTextMessage{
			Text: proto.String(text), MatchedText: proto.String(url),
		}}
	}
	if msg == nil && len(mentions) > 0 {
		msg = &waProto.Message{ExtendedTextMessage: &waProto.ExtendedTextMessage{
			Text: proto.String(text),
		}}
	}
	if msg == nil {
		msg = &waProto.Message{Conversation: proto.String(text)}
	}
	if len(mentions) > 0 {
		msg.ExtendedTextMessage.ContextInfo = &waProto.ContextInfo{MentionedJID: mentions}
	}

	ctx, cancel := context.WithTimeout(p.ctx, waSendTimeout)
	defer cancel()
	resp, err := p.waClient.SendMessage(ctx, jid, msg)
	if err != nil {
		return "", fmt.Errorf("send to %s: %w", channel, err)
	}
	if resp.ID != "" && p.store != nil {
		p.store.add(sentMessage{
			MessageID: resp.ID, GroupJID: jid.String(), Channel: channel,
			SenderNick: senderNick, Timestamp: time.Now(),
		})
		p.storeRecentMessage(resp.ID, senderNick, channel, originalText)
	}
	return resp.ID, nil
}

// isPhoneNumber reports a bare international phone number (digits
// only, plausible length) as used in WhatsApp @mentions.
func isPhoneNumber(s string) bool {
	if len(s) < 7 || len(s) > 15 {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// privateReplyWarning is the bold red group notice posted when a
// group command's answer went as a private (secret) DM instead.
// WhatsApp has no red text; the red circle + warning sign carry it,
// *...* is WhatsApp bold, and @<phone> is a real mention.
func privateReplyWarning(phone string) string {
	return "🔴⚠️ @" + phone + " *Privát üzenetben válaszoltam, mert titkos információkat tartalmaz.*"
}

// privateWarnCooldown stops multi-line / multi-reply secret answers
// from repeating the group warning for the same person.
const privateWarnCooldown = 30 * time.Second

func (p *Plugin) shouldWarnPrivateReply(channel, phone string, now time.Time) bool {
	if channel == "" || phone == "" {
		return false
	}
	p.privateWarnMutex.Lock()
	defer p.privateWarnMutex.Unlock()
	if p.privateWarnLast == nil {
		p.privateWarnLast = make(map[string]time.Time)
	}
	key := channel + "|" + phone
	if last, ok := p.privateWarnLast[key]; ok && now.Sub(last) < privateWarnCooldown {
		return false
	}
	p.privateWarnLast[key] = now
	return true
}

// sendTyping shows the "typing..." indicator in one WhatsApp chat.
// Sending the actual message clears it; WhatsApp also expires it on
// its own, so no explicit paused presence is needed.
func (p *Plugin) sendTyping(jid types.JID) {
	if p.waClient == nil || !p.waClient.IsConnected() || jid.IsEmpty() {
		return
	}
	ctx, cancel := context.WithTimeout(p.ctx, 5*time.Second)
	defer cancel()
	_ = p.waClient.SendChatPresence(ctx, jid, types.ChatPresenceComposing, types.ChatPresenceMediaText)
}

// sendTypingGroup shows typing in the WhatsApp group mapped to an
// IRC channel (where the command was written).
func (p *Plugin) sendTypingGroup(channel string) {
	jidStr, ok := p.cfg.groupJIDForChannel(channel)
	if !ok {
		return
	}
	if jid, err := types.ParseJID(jidStr); err == nil {
		p.sendTyping(jid)
	}
}

// sendTypingDM shows typing in the sender's private chat, where a
// secret reply is about to land.
func (p *Plugin) sendTypingDM(phone string) {
	if phone == "" {
		return
	}
	p.sendTyping(types.NewJID(phone, types.DefaultUserServer))
}

// sendReply delivers a command reply to the WhatsApp group, or as a
// direct message for sensitive commands (bills, account). A direct
// (secret) reply also posts a bold red warning into the group,
// mentioning who asked, so the group sees why nothing appeared.
func (p *Plugin) sendReply(channel, senderPhone, text string, direct bool) {
	if text == "" {
		return
	}
	if direct && senderPhone != "" {
		p.sendTypingDM(senderPhone)
		jid := types.NewJID(senderPhone, types.DefaultUserServer)
		for _, line := range strings.Split(text, "\n") {
			line = strings.TrimSpace(line)
			if line == "" {
				continue
			}
			if err := p.sendWhatsAppText(jid, channel, "", line, line); err != nil {
				log.Printf("WhatsApp direct reply failed (%s): %v", channel, err)
			}
		}
		if p.shouldWarnPrivateReply(channel, senderPhone, time.Now()) {
			p.sendToWhatsApp(channel, "", privateReplyWarning(senderPhone))
		}
		return
	}
	p.sendTypingGroup(channel)
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		p.sendToWhatsApp(channel, "", line)
		// Bot replies show on BOTH sides in every relay-direction
		// setting (Márkus, 2026-12-30); direction governs human
		// chat only. SendIRC is NoRelay, so this cannot loop back
		// to WhatsApp. Direct/secret replies above never mirror.
		if p.dispatcher != nil && p.cfg.isMappedChannel(channel) && !isModeEventText(line) {
			p.dispatcher.SendIRC(channel, line)
		}
	}
}

// --- Recent messages / rate limit / text helpers ---

func (p *Plugin) storeRecentMessage(messageID, senderName, channel, text string) {
	if messageID == "" {
		return
	}
	p.messageMutex.Lock()
	defer p.messageMutex.Unlock()
	p.recentMessages[messageID] = &recentMessage{
		MessageID: messageID, SenderName: senderName, Channel: channel,
		Text: text, Timestamp: time.Now(),
	}
}

func (p *Plugin) getRecentMessage(messageID string) *recentMessage {
	p.messageMutex.RLock()
	defer p.messageMutex.RUnlock()
	return p.recentMessages[messageID]
}

func (p *Plugin) rateLimitAllow(sender string) bool {
	limit := p.cfg.Security.RateLimit
	if limit <= 0 {
		return true
	}
	now := time.Now()
	cutoff := now.Add(-time.Minute)
	p.rateMutex.Lock()
	defer p.rateMutex.Unlock()
	var kept []time.Time
	for _, ts := range p.rateTracker[sender] {
		if ts.After(cutoff) {
			kept = append(kept, ts)
		}
	}
	if len(kept) >= limit {
		p.rateTracker[sender] = kept
		return false
	}
	p.rateTracker[sender] = append(kept, now)
	return true
}

func extractPhoneNumber(jidFull string) string {
	user := strings.Split(jidFull, "@")[0]
	user = strings.Split(user, ":")[0]
	return strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, user)
}

var urlRe = regexp.MustCompile(`(?i)(?:https?://|www\.)[^\s<>"']+`)

func extractFirstURL(text string) string {
	match := urlRe.FindString(text)
	if match == "" {
		return ""
	}
	for len(match) > 0 {
		last := match[len(match)-1]
		if strings.ContainsRune(".,!?;:", rune(last)) {
			match = match[:len(match)-1]
			continue
		}
		if last == ')' && strings.Count(match, ")") > strings.Count(match, "(") {
			match = match[:len(match)-1]
			continue
		}
		if last == ']' && strings.Count(match, "]") > strings.Count(match, "[") {
			match = match[:len(match)-1]
			continue
		}
		break
	}
	if strings.HasPrefix(strings.ToLower(match), "www.") {
		match = "https://" + match
	}
	return match
}

var (
	ircColorRe  = regexp.MustCompile("\x03(?:\\d{1,2}(?:,\\d{1,2})?)?")
	ircHexRe    = regexp.MustCompile("\x04[0-9a-fA-F]{6}(?:,[0-9a-fA-F]{6})?")
	ircFormatRe = regexp.MustCompile("[\x02\x1d\x1f\x1e\x0f\x16]")
)

func stripIRCCodes(s string) string {
	s = ircHexRe.ReplaceAllString(s, "")
	s = ircColorRe.ReplaceAllString(s, "")
	s = ircFormatRe.ReplaceAllString(s, "")
	return s
}

var (
	waBoldRe   = regexp.MustCompile(`(?m)(^|\s)\*([^\*\n]+)\*`)
	waItalicRe = regexp.MustCompile(`(?m)(^|\s)_([^_\n]+)_`)
	waStrikeRe = regexp.MustCompile(`(?m)(^|\s)~([^~\n]+)~`)
)

func convertWAFormatting(s string) string {
	s = waBoldRe.ReplaceAllString(s, "$1\x02$2\x02")
	s = waItalicRe.ReplaceAllString(s, "$1\x1d$2\x1d")
	s = waStrikeRe.ReplaceAllString(s, "$1\x1e$2\x1e")
	return s
}

func splitIRCMessage(text string, maxBytes int) []string {
	if maxBytes <= 0 {
		maxBytes = 400
	}
	var out []string
	for _, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		line = strings.TrimRight(line, "\r")
		if line == "" {
			continue
		}
		for len(line) > maxBytes {
			cut := maxBytes
			if idx := strings.LastIndex(line[:cut], " "); idx > maxBytes/2 {
				cut = idx
			}
			for cut > 0 && cut < len(line) && (line[cut]&0xC0) == 0x80 {
				cut--
			}
			out = append(out, strings.TrimSpace(line[:cut]))
			line = strings.TrimSpace(line[cut:])
		}
		if line != "" {
			out = append(out, line)
		}
	}
	return out
}

func truncateRunes(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	if max <= 3 {
		return string(r[:max])
	}
	return string(r[:max-3]) + "..."
}
