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

package telegram

// Full Telegram adapter (Márkus, 2026-12-31): long polling (no
// inbound port), private + group commands through the normal
// dispatch/permission model, Telegram group <-> IRC room relay
// with loop protection, owner identified by Telegram user ID.
// Token lives only in YnMConfig/telegram.yaml (0600); without a
// token the module stays idle and the panel shows "not configured".

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"git.ynm.hu/markus/YnM-Go/YnMIrC"
	"git.ynm.hu/markus/YnM-Go/internal/command"
)

// Dispatcher is the main bot surface the adapter needs.
type Dispatcher interface {
	DispatchTransportMessage(msg YnMIrC.Message) string
	SendIRC(channel, text string)
	IRCConnected() bool
	BotNick() string
	KnownCommand(cmd string) bool
	// LinkTelegramUser links a synthetic telegram hostmask to an
	// account, preserving its role (createRole only if new).
	LinkTelegramUser(nick, hostmask, createRole string) error
}

// Password/account commands never run from a Telegram group and
// are never relayed anywhere (same rule as WhatsApp).
var blockedGroupCommands = map[string]bool{
	"login": true, "logout": true, "setpass": true, "chgpass": true,
	"forgetpass": true, "setmail": true, "addhost": true, "delhost": true,
	"sessiondebug": true, "debugsession": true, "auth": true, "session": true,
	"owner": true, "apitoken": true, "api": true,
}

// Sensitive replies go to the user's Telegram DM, not the group.
var directReplyCommands = map[string]bool{
	"szamla": true, "számla": true, "szamlak": true, "számlák": true,
	"viz": true, "víz": true, "villany": true, "aram": true, "áram": true,
	"gaz": true, "gáz": true, "die": true, "kesz": true, "kész": true,
	"whoami": true, "web": true, "add": true, "join": true, "msg": true,
	"fb": true, "meghivo": true, "meghívó": true, "invite": true,
	"muse": true, "claude": true, "deepseek": true, "gpt": true, "gemini": true,
}

// Never relayed IRC -> Telegram (codes, passwords, private text).
var neverRelayCommands = map[string]bool{
	"fb": true, "apitoken": true, "api": true, "owner": true,
	"chgpass": true, "forgetpass": true, "setpass": true, "login": true,
	"meghivo": true, "meghívó": true, "invite": true, "msg": true, "add": true,
}

// Plugin is the Telegram adapter instance.
type Plugin struct {
	mu         sync.Mutex
	cfg        *Config
	cfgPath    string
	dispatcher Dispatcher
	client     *apiClient
	cancel     context.CancelFunc
	running    bool
	botID      int64
	botUser    string
	lastError  string
	lastPollOK time.Time
	offset     int64
	statePath  string

	seenMu   sync.Mutex
	seen     map[string]time.Time // dedupe fingerprints
	rateMu   sync.Mutex
	rateHits map[int64][]time.Time
}

// New creates the adapter. cfg may be disabled/tokenless.
func New(cfg *Config, dispatcher Dispatcher) *Plugin {
	if cfg == nil {
		cfg = &Config{}
		_ = cfg.Normalize()
	}
	pl := &Plugin{
		cfg: cfg, cfgPath: DefaultConfigPath, dispatcher: dispatcher,
		statePath: defaultStatePath,
		seen:      map[string]time.Time{}, rateHits: map[int64][]time.Time{},
	}
	pl.loadState()
	return pl
}

// SetConfigPath sets where panel saves go.
func (p *Plugin) SetConfigPath(path string) {
	if path != "" {
		p.cfgPath = path
	}
}

// Start begins long polling when enabled with a token.
func (p *Plugin) Start() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.startLocked()
}

func (p *Plugin) startLocked() {
	if p.running {
		return
	}
	if !p.cfg.Enabled || p.cfg.BotToken == "" {
		log.Printf("ℹ️ Telegram adapter: kikapcsolva vagy token nélkül (panel Bot Control → Telegram)")
		return
	}
	p.client = newAPIClient(p.cfg.APIBaseURL, p.cfg.BotToken)
	ctx, cancel := context.WithCancel(context.Background())
	p.cancel = cancel
	p.running = true
	p.linkIdentitiesLocked()
	go p.pollLoop(ctx)
	log.Printf("✅ Telegram adapter indul (long polling)")
}

// Stop halts polling.
func (p *Plugin) Stop() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.stopLocked()
}

func (p *Plugin) stopLocked() {
	if p.cancel != nil {
		p.cancel()
		p.cancel = nil
	}
	p.running = false
}

// linkIdentitiesLocked links owner/mapped users into the user DB
// so role checks resolve by synthetic telegram hostmask.
func (p *Plugin) linkIdentitiesLocked() {
	if p.dispatcher == nil {
		return
	}
	if p.cfg.OwnerUserID != 0 {
		_, _, hostmask := p.cfg.IdentityFor(p.cfg.OwnerUserID, "")
		if err := p.dispatcher.LinkTelegramUser(p.cfg.OwnerNick, hostmask, "owner"); err != nil {
			log.Printf("⚠️ Telegram owner identitás link hiba: %v", err)
		}
	}
	for _, u := range p.cfg.Users {
		_, _, hostmask := p.cfg.IdentityFor(u.TelegramID, "")
		if err := p.dispatcher.LinkTelegramUser(u.Account, hostmask, "user"); err != nil {
			log.Printf("⚠️ Telegram user identitás link hiba (%s): %v", u.Nick, err)
		}
	}
}

func (p *Plugin) pollLoop(ctx context.Context) {
	backoff := 5 * time.Second
	for {
		select {
		case <-ctx.Done():
			return
		default:
		}
		p.mu.Lock()
		client := p.client
		timeout := p.cfg.PollTimeoutSec
		p.mu.Unlock()
		if client == nil {
			return
		}
		// (Re)identify the bot so status shows @username and we
		// can ignore our own messages.
		if p.botUser == "" {
			me, err := client.GetMe(ctx)
			if err != nil {
				p.setError(err)
				if !sleepCtx(ctx, backoff) {
					return
				}
				backoff = nextBackoff(backoff)
				continue
			}
			p.mu.Lock()
			p.botID, p.botUser, p.lastError = me.ID, me.Username, ""
			p.mu.Unlock()
			_ = client.DeleteWebhook(ctx)
			log.Printf("✅ Telegram bot online: @%s", me.Username)
		}
		updates, err := client.GetUpdates(ctx, p.offset, timeout)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			p.setError(err)
			var apiErr *APIError
			if errors.As(err, &apiErr) && apiErr.Code == 401 {
				log.Printf("⛔ Telegram token érvénytelen — polling leáll, panelben javítsd")
				p.mu.Lock()
				p.running = false
				p.mu.Unlock()
				return
			}
			if !sleepCtx(ctx, backoff) {
				return
			}
			backoff = nextBackoff(backoff)
			continue
		}
		backoff = 5 * time.Second
		p.mu.Lock()
		p.lastPollOK, p.lastError = time.Now(), ""
		p.mu.Unlock()
		for _, u := range updates {
			p.mu.Lock()
			if u.UpdateID >= p.offset {
				p.offset = u.UpdateID + 1
			}
			p.mu.Unlock()
			// Persist offset before handling: a crash/restart must
			// not replay (and re-relay) this update.
			p.saveState()
			if u.Message != nil {
				p.handleMessage(u.Message)
			}
			if u.ChannelPost != nil {
				p.handleChannelPost(u.ChannelPost)
			}
		}
	}
}

func (p *Plugin) setError(err error) {
	p.mu.Lock()
	p.lastError = err.Error()
	p.mu.Unlock()
	log.Printf("⚠️ Telegram: %v", err)
}

func nextBackoff(d time.Duration) time.Duration {
	d *= 2
	if d > 60*time.Second {
		return 60 * time.Second
	}
	return d
}

func sleepCtx(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

// rateOK: max 20 commands/minute per Telegram user.
func (p *Plugin) rateOK(userID int64) bool {
	now := time.Now()
	p.rateMu.Lock()
	defer p.rateMu.Unlock()
	hits := p.rateHits[userID][:0]
	for _, at := range p.rateHits[userID] {
		if now.Sub(at) < time.Minute {
			hits = append(hits, at)
		}
	}
	if len(hits) >= 20 {
		p.rateHits[userID] = hits
		return false
	}
	p.rateHits[userID] = append(hits, now)
	return true
}

// dedupe reports whether this fingerprint was seen in the last 10s.
func (p *Plugin) dedupe(key string) bool {
	now := time.Now()
	p.seenMu.Lock()
	defer p.seenMu.Unlock()
	if at, ok := p.seen[key]; ok && now.Sub(at) < 10*time.Second {
		return true
	}
	p.seen[key] = now
	if len(p.seen) > 2000 {
		for k, at := range p.seen {
			if now.Sub(at) > time.Minute {
				delete(p.seen, k)
			}
		}
	}
	return false
}

// normalizeTelegramText converts /cmd@BotName and nick-addressed
// forms to the canonical !cmd form; reports command name.
func (p *Plugin) normalizeTelegramText(text string) (string, string, bool) {
	trimmed := strings.TrimSpace(text)
	if strings.HasPrefix(trimmed, "/") && len(trimmed) > 1 {
		fields := strings.Fields(trimmed)
		cmd := fields[0][1:]
		if at := strings.Index(cmd, "@"); at >= 0 {
			target := cmd[at+1:]
			cmd = cmd[:at]
			p.mu.Lock()
			botUser := p.botUser
			p.mu.Unlock()
			if botUser != "" && !strings.EqualFold(target, botUser) {
				return text, "", false // addressed to another bot
			}
		}
		rest := strings.TrimSpace(trimmed[len(fields[0]):])
		canon := "!" + strings.ToLower(cmd)
		if rest != "" {
			canon += " " + rest
		}
		return canon, strings.ToLower(cmd), true
	}
	botNames := []string{}
	if p.dispatcher != nil && p.dispatcher.BotNick() != "" {
		botNames = append(botNames, p.dispatcher.BotNick())
	}
	p.mu.Lock()
	if p.botUser != "" {
		botNames = append(botNames, p.botUser)
	}
	p.mu.Unlock()
	known := func(cmd string) bool {
		return p.dispatcher != nil && p.dispatcher.KnownCommand(cmd)
	}
	if canon, ok := command.Normalize(trimmed, botNames, known); ok {
		fields := strings.Fields(canon)
		return canon, strings.ToLower(strings.TrimPrefix(fields[0], "!")), true
	}
	return text, "", false
}

// handleMessage processes one Telegram message (private or group).
func (p *Plugin) handleMessage(m *Message) {
	// Anonymous group admin / send-as-channel: Telegram delivers
	// these with From = GroupAnonymousBot/Channel_Bot (is_bot)
	// and SenderChat set. They are human admin posts, not bots
	// (live cause 2026-12-31: group creator is_anonymous=true,
	// so every group message was dropped here before markSeen).
	if m.SenderChat != nil && !m.IsAutomaticForward && (m.From == nil || m.From.IsBot) {
		p.handleSenderChatMessage(m)
		return
	}
	if m.From == nil || m.From.IsBot {
		return // bots (incl. ourselves) never dispatch or relay
	}
	p.mu.Lock()
	botID := p.botID
	cfg := p.cfg
	p.mu.Unlock()
	if botID != 0 && m.From.ID == botID {
		return
	}
	text := strings.TrimSpace(m.Body())
	if text == "" {
		return
	}
	if p.markSeen(fmt.Sprintf("tg:%d:%d", m.Chat.ID, m.MessageID)) {
		return // duplicate / replayed update
	}
	display := strings.TrimSpace(m.From.FirstName + " " + m.From.LastName)
	if m.From.Username != "" {
		display = m.From.Username
	}
	nick, account, hostmask := cfg.IdentityFor(m.From.ID, display)
	isPrivate := m.Chat.Type == "private"
	mapping, mapped := cfg.MappingForChat(m.Chat.ID, m.Chat.Username)
	canon, cmd, isCommand := p.normalizeTelegramText(text)

	if isCommand && (cmd == "chatid" || cmd == "id" || cmd == "start") {
		// Setup helper: shows the IDs the panel needs (owner user
		// ID, group chat ID). IDs go only to the asking chat.
		p.send(m.Chat.ID, fmt.Sprintf("📱 Telegram ID-k — user: %d, chat: %d (%s). Panel: Bot Control → Telegram.", m.From.ID, m.Chat.ID, m.Chat.Type))
		return
	}
	if isCommand {
		if !p.rateOK(m.From.ID) {
			return
		}
		if !isPrivate && blockedGroupCommands[cmd] {
			p.send(m.From.ID, "⛔ Ez a parancs Telegram csoportban nem használható (jelszó/biztonság). Írd privátban a botnak.")
			return
		}
		channel := ""
		if mapped {
			channel = mapping.IRCChannel
		}
		direct := isPrivate || directReplyCommands[cmd]
		replyChat := m.Chat.ID
		if direct && !isPrivate {
			replyChat = m.From.ID
		}
		ircMsg := YnMIrC.Message{
			Sender: hostmask, Nick: nick, Hostmask: hostmask,
			Channel: channel, Text: canon, IsCommand: true,
			Time: time.Now(), Source: "telegram",
			SourceID: fmt.Sprintf("%d", m.From.ID), Account: account,
			ReplyFunc: func(reply string) bool {
				p.send(replyChat, stripIRCCodes(reply))
				return true
			},
		}
		if p.dispatcher == nil {
			return
		}
		if response := p.dispatcher.DispatchTransportMessage(ircMsg); response != "" {
			p.send(replyChat, stripIRCCodes(response))
		}
		return
	}

	// Plain chat: relay mapped group -> IRC (direction permitting).
	if isPrivate {
		p.send(m.Chat.ID, "🤖 YnM-Go Telegram — parancsok: !help (vagy /help). Csoportban a relayezett szobába írt üzenet IRC-re is átmegy.")
		return
	}
	if !mapped || mapping.Direction == RelayNone || mapping.Direction == RelayIRCToTelegram {
		return
	}
	if p.dispatcher != nil && p.dispatcher.IRCConnected() {
		p.dispatcher.SendIRC(mapping.IRCChannel, fmt.Sprintf("[TG] %s: %s", nick, text))
	}
}

func (p *Plugin) send(chatID interface{}, text string) {
	p.mu.Lock()
	client := p.client
	p.mu.Unlock()
	if client == nil || strings.TrimSpace(text) == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	ids, err := client.SendMessage(ctx, chatID, text)
	if err != nil {
		log.Printf("⚠️ Telegram küldési hiba: %v", err)
		return
	}
	// Remember our own sends: their channel_post echo must never
	// relay back to IRC (loop protection, survives restarts).
	targetKey := fmt.Sprintf("%v", chatID)
	p.markSeen(textFingerprint(targetKey, text))
	for _, id := range ids {
		p.markSeen(fmt.Sprintf("sent:%s:%d", targetKey, id))
	}
}

// handleSenderChatMessage relays an anonymous-admin or
// send-as-channel post from a mapped Telegram group to IRC.
// Identity is not verified per user, so commands never dispatch
// here; plain text relays only, sensitive commands are dropped.
func (p *Plugin) handleSenderChatMessage(m *Message) {
	text := strings.TrimSpace(m.Body())
	if text == "" {
		return
	}
	p.mu.Lock()
	cfg := p.cfg
	p.mu.Unlock()
	mapping, mapped := cfg.MappingForChat(m.Chat.ID, m.Chat.Username)
	if !mapped || mapping.IsChannel() || mapping.Direction == RelayNone || mapping.Direction == RelayIRCToTelegram {
		return
	}
	// Sender must be the group itself (anonymous admin) or a
	// mapped news channel (send as linked channel).
	senderOK := m.SenderChat.ID == m.Chat.ID
	if !senderOK {
		if sm, ok := cfg.MappingForChat(m.SenderChat.ID, m.SenderChat.Username); ok && sm.IsChannel() {
			senderOK = true
		}
	}
	if !senderOK {
		return
	}
	if p.wasSeen(fmt.Sprintf("sent:%d:%d", m.Chat.ID, m.MessageID)) {
		return // our own send echo
	}
	if _, cmd, isCommand := p.normalizeTelegramText(text); isCommand && blockedGroupCommands[cmd] {
		return // never relay sensitive commands to IRC
	}
	if p.markSeen(fmt.Sprintf("tg:%d:%d", m.Chat.ID, m.MessageID)) {
		return // duplicate / replayed update
	}
	name := strings.TrimSpace(m.AuthorSignature)
	if name == "" && m.SenderChat.Username != "" {
		name = "@" + m.SenderChat.Username
	}
	if name == "" {
		name = strings.TrimSpace(m.SenderChat.Title)
	}
	if name == "" {
		name = "Admin"
	}
	log.Printf("📱 Telegram csoport üzenet (anonymous/sender_chat) chat=%d sender_chat=%d -> %s", m.Chat.ID, m.SenderChat.ID, mapping.IRCChannel)
	if p.dispatcher != nil && p.dispatcher.IRCConnected() {
		p.dispatcher.SendIRC(mapping.IRCChannel, fmt.Sprintf("[TG] %s: %s", name, text))
	}
}

// handleChannelPost relays a human admin post from a mapped news
// channel (e.g. @ynm_go) to IRC. Our own posts (sent IDs / text
// fingerprint / bot author signature) are ignored: no loop.
// Channel posts never dispatch commands (no verified identity).
func (p *Plugin) handleChannelPost(m *Message) {
	text := strings.TrimSpace(m.Body())
	if text == "" {
		return
	}
	p.mu.Lock()
	cfg := p.cfg
	botUser := p.botUser
	p.mu.Unlock()
	mapping, mapped := cfg.MappingForChat(m.Chat.ID, m.Chat.Username)
	if !mapped || mapping.Direction == RelayNone || mapping.Direction == RelayIRCToTelegram {
		return
	}
	if botUser != "" && strings.EqualFold(strings.TrimPrefix(m.AuthorSignature, "@"), botUser) {
		return
	}
	// Own-send echo? Checked by numeric chat id, @username and text.
	for _, key := range []string{
		fmt.Sprintf("sent:%d:%d", m.Chat.ID, m.MessageID),
		fmt.Sprintf("sent:@%s:%d", strings.ToLower(m.Chat.Username), m.MessageID),
		textFingerprint(fmt.Sprintf("%d", m.Chat.ID), text),
		textFingerprint("@"+strings.ToLower(m.Chat.Username), text),
		textFingerprint(mapping.TargetKey(), text),
	} {
		if p.wasSeen(key) {
			return
		}
	}
	if p.markSeen(fmt.Sprintf("tg:%d:%d", m.Chat.ID, m.MessageID)) {
		return
	}
	name := strings.TrimSpace(m.AuthorSignature)
	if name == "" {
		name = "@" + m.Chat.Username
	}
	if p.dispatcher != nil && p.dispatcher.IRCConnected() {
		p.dispatcher.SendIRC(mapping.IRCChannel, fmt.Sprintf("[TG] %s: %s", name, text))
	}
}

// HandleMessage is the IRC-side entry: relay mapped-channel human
// messages to Telegram and answer !telegram. Always returns ""
// except for !telegram so other plugins still process the message.
func (p *Plugin) HandleMessage(msg YnMIrC.Message) string {
	if msg.Source == "telegram" || msg.Source == "whatsapp" || msg.Replay {
		return ""
	}
	if YnMIrC.IsPuppetSender(msg.Sender) || YnMIrC.IsPuppetSender(msg.Hostmask) {
		return ""
	}
	if strings.EqualFold(msg.Nick, "YnM-Muse") || strings.HasPrefix(strings.TrimSpace(stripIRCCodes(msg.Text)), "[Muse] ") {
		return "" // Muse replies are IRC-only
	}
	if msg.Command != "" && !strings.EqualFold(msg.Command, "PRIVMSG") {
		return ""
	}
	cmd := commandName(msg.Text)
	if cmd == "telegram" {
		st := p.Status()
		if !st.Configured {
			return "📱 Telegram: nincs beállítva (panel Bot Control → Telegram, BotFather token kell)."
		}
		if st.Connected {
			return fmt.Sprintf("📱 Telegram: online @%s, %d relay szoba.", st.BotUsername, len(st.Relay))
		}
		return "📱 Telegram: beállítva, de nem fut (panel Bot Control → Telegram)."
	}
	if neverRelayCommands[cmd] {
		return ""
	}
	p.mu.Lock()
	cfg := p.cfg
	p.mu.Unlock()
	mappings := cfg.MappingsForChannel(msg.Channel)
	if len(mappings) == 0 {
		return ""
	}
	if p.dispatcher != nil && msg.Nick == p.dispatcher.BotNick() {
		return "" // bot's own lines relay via RelayOutgoing
	}
	text := stripIRCCodes(msg.Text)
	if strings.TrimSpace(text) == "" {
		return ""
	}
	if p.dedupe("irc:" + msg.Channel + ":" + msg.Nick + ":" + text) {
		return ""
	}
	for _, m := range mappings {
		if m.Direction == RelayNone || m.Direction == RelayTelegramToIRC {
			continue
		}
		if m.IsChannel() {
			continue // news channel: ordinary IRC chat goes to the group, not @ynm_go
		}
		p.send(m.Target(), fmt.Sprintf("[IRC] %s: %s", msg.Nick, text))
	}
	return ""
}

// RelayOutgoing mirrors the bot's own IRC channel messages to the
// mapped Telegram group(s) in every direction setting (human relay
// direction does not govern the bot itself, same as WhatsApp).
func (p *Plugin) RelayOutgoing(channel, text string) {
	p.mu.Lock()
	cfg := p.cfg
	p.mu.Unlock()
	mappings := cfg.MappingsForChannel(channel)
	if len(mappings) == 0 || isModeEventText(text) {
		return
	}
	clean := stripIRCCodes(text)
	if strings.TrimSpace(clean) == "" || strings.HasPrefix(strings.TrimSpace(clean), "[Muse] ") {
		return // Muse replies are IRC-only, never mirrored
	}
	if p.dedupe("bot:" + channel + ":" + clean) {
		return
	}
	for _, m := range mappings {
		p.send(m.Target(), clean)
	}
}

// OnTick implements the plugin interface.
func (p *Plugin) OnTick() []YnMIrC.Message { return nil }

func commandName(text string) string {
	fields := strings.Fields(strings.TrimSpace(text))
	if len(fields) == 0 {
		return ""
	}
	first := fields[0]
	for _, prefix := range []string{"!", ".", "-", "/"} {
		if strings.HasPrefix(first, prefix) && len(first) > 1 {
			return strings.ToLower(first[len(prefix):])
		}
	}
	return ""
}

func isModeEventText(text string) bool {
	t := strings.TrimSpace(stripIRCCodes(text))
	return strings.HasPrefix(t, "*** ") && (strings.Contains(t, " sets mode") || strings.Contains(t, "mode:"))
}

// stripIRCCodes removes mIRC colour/format codes.
func stripIRCCodes(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch c {
		case 0x03: // colour: skip up to 2 digits + optional ,bg
			j := i + 1
			digits := 0
			for j < len(s) && digits < 2 && s[j] >= '0' && s[j] <= '9' {
				j++
				digits++
			}
			if j < len(s) && s[j] == ',' {
				k := j + 1
				digits = 0
				for k < len(s) && digits < 2 && s[k] >= '0' && s[k] <= '9' {
					k++
					digits++
				}
				if digits > 0 {
					j = k
				}
			}
			i = j - 1
		case 0x02, 0x0f, 0x16, 0x1d, 0x1f, 0x01:
			// bold/reset/reverse/italic/underline/CTCP marker
		default:
			b.WriteByte(c)
		}
	}
	return strings.TrimSpace(b.String())
}
