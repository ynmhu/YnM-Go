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

// YnM-Muse WhatsApp CLIENT (Márkus 2026-12-31): a separate
// whatsmeow session with its own private store. Two WhatsApps,
// kept apart: YnM-Go is the relay bot (group relay directions,
// puppets, alerts unchanged); YnM-Muse is only a client and
// relays NOWHERE. Muse presence is dynamic (Márkus: "mindenhol
// válaszoljon, ahol YnM-Muse bent van WhatsAppon"): the YnM-Muse
// client itself queues human messages from EVERY group it is a
// member of, and replies go back into that same group from the
// YnM-Muse account (no [Muse] prefix), never to IRC. Its own
// messages and the main bot's messages never queue, commands
// never run from this client, and the main YnM-Go account ignores
// everything sent by YnM-Muse (group, DM, phone JID and LID
// alike: YnM-Beta must not even see it). Relay direction settings
// belong to YnM-Go only. Phone number/JID never logged; groups
// are identified to the inbox/webhook by an opaque key only.

import (
	"context"
	"encoding/base64"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"git.ynm.hu/markus/YnM-Go/internal/claudepresence"
	"github.com/skip2/go-qrcode"
	"go.mau.fi/whatsmeow"
	waProto "go.mau.fi/whatsmeow/binary/proto"
	"go.mau.fi/whatsmeow/store/sqlstore"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	waLog "go.mau.fi/whatsmeow/util/log"
	"google.golang.org/protobuf/proto"
)

// YnMAccountStatus is the owner-visible second-account state.
// No phone number, no group JID.
type YnMAccountStatus struct {
	Connected          bool   `json:"connected"`
	LoggedIn           bool   `json:"logged_in"`
	Pairing            bool   `json:"pairing"`
	ManualDisconnected bool   `json:"manual_disconnected"`
	InGroup            bool   `json:"in_group"`
	QRPngBase64        string `json:"qr_png_base64,omitempty"`
	QRExpiresInSec     int    `json:"qr_expires_in_sec,omitempty"`
	Message            string `json:"message,omitempty"`
}

type ynmAccount struct {
	client *whatsmeow.Client

	mu                 sync.Mutex
	pairing            bool
	qrCode             string
	qrExpiry           time.Time
	manualDisconnected bool
	loggedOut          bool
	reconnecting       bool
	// groupJID -> member, with check time (private, never logged)
	member     map[string]bool
	memberAt   map[string]time.Time
	memberBusy bool
	// groupJID -> display name cache for inbox context labels.
	groupNames map[string]string
	// groupJID -> name/count/member display names (no phone/JID)
	groupCtx map[string]ynmGroupCtx
}

type ynmGroupCtx struct {
	name    string
	count   int
	members []string
	at      time.Time
}

func (p *Plugin) ynmAccountDBPath() string {
	if p.cfg.YnMAccountDBPath != "" {
		return p.cfg.YnMAccountDBPath
	}
	return filepath.Join(filepath.Dir(p.cfg.DatabasePath), "ynm-account.db")
}

// initYnMAccount opens the second session store. Failure only
// disables the YnM account; the main WhatsApp session is untouched.
func (p *Plugin) initYnMAccount() error {
	dbPath := p.ynmAccountDBPath()
	dir := filepath.Dir(dbPath)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	_ = os.Chmod(dir, 0o700)
	dsn := dbPath
	if !strings.Contains(dsn, "?") {
		dsn += "?"
	} else {
		dsn += "&"
	}
	dsn += "_foreign_keys=on&_journal_mode=WAL&_busy_timeout=5000&_synchronous=NORMAL"
	container, err := sqlstore.New(p.ctx, "sqlite3", dsn, waLog.Stdout("YnMDatabase", "WARN", true))
	if err != nil {
		return fmt.Errorf("ynm whatsapp session db: %w", err)
	}
	deviceStore, err := container.GetFirstDevice(p.ctx)
	if err != nil {
		return fmt.Errorf("ynm whatsapp device store: %w", err)
	}
	for _, suffix := range []string{"", "-wal", "-shm"} {
		_ = os.Chmod(dbPath+suffix, 0o600)
	}
	acct := &ynmAccount{
		client:     whatsmeow.NewClient(deviceStore, waLog.Stdout("YnMClient", "ERROR", true)),
		member:     map[string]bool{},
		memberAt:   map[string]time.Time{},
		groupNames: map[string]string{},
		groupCtx:   map[string]ynmGroupCtx{},
	}
	// Connection events + Muse presence queueing for every group
	// this account is in. No relay, no commands from this client.
	acct.client.AddEventHandler(p.handleYnMAccountEvents)
	p.ynm = acct
	if acct.client.Store.ID == nil {
		log.Println("YnM WhatsApp fiók: nincs tárolt session, párosítás kell (panel QR) — várakozik")
		return nil
	}
	if err := acct.client.Connect(); err != nil {
		log.Printf("YnM WhatsApp fiók csatlakozás hiba, újrapróbálkozom: %v", err)
		go p.scheduleYnMReconnect()
		return nil
	}
	log.Println("✅ YnM WhatsApp fiók elindítva")
	return nil
}

func (p *Plugin) handleYnMAccountEvents(evt interface{}) {
	if p.ynm == nil {
		return
	}
	switch v := evt.(type) {
	case *events.Message:
		p.handleYnMClaudeGroupMessage(v)
	case *events.Connected:
		log.Println("YnM WhatsApp fiók connected")
		p.ynm.mu.Lock()
		p.ynm.loggedOut = false
		p.ynm.memberAt = map[string]time.Time{} // recheck membership
		p.ynm.mu.Unlock()
	case *events.Disconnected:
		p.ynm.mu.Lock()
		manual := p.ynm.manualDisconnected
		p.ynm.mu.Unlock()
		if manual {
			log.Println("YnM WhatsApp fiók disconnected (manual, owner console)")
			return
		}
		log.Println("YnM WhatsApp fiók disconnected, scheduling reconnect...")
		go p.scheduleYnMReconnect()
	case *events.LoggedOut:
		log.Printf("⚠️ YnM WhatsApp fiók logged out: %v", v.Reason)
		p.ynm.mu.Lock()
		p.ynm.loggedOut = true
		p.ynm.mu.Unlock()
	}
}

func (p *Plugin) scheduleYnMReconnect() {
	if p.ynm == nil {
		return
	}
	p.ynm.mu.Lock()
	if p.ynm.reconnecting || p.ynm.loggedOut {
		p.ynm.mu.Unlock()
		return
	}
	p.ynm.reconnecting = true
	p.ynm.mu.Unlock()
	defer func() {
		p.ynm.mu.Lock()
		p.ynm.reconnecting = false
		p.ynm.mu.Unlock()
	}()
	delay := 5 * time.Second
	for {
		select {
		case <-p.stopped:
			return
		case <-time.After(delay):
		}
		p.ynm.mu.Lock()
		blocked := p.ynm.loggedOut || p.ynm.manualDisconnected
		p.ynm.mu.Unlock()
		if blocked || p.ynm.client == nil || p.ynm.client.IsConnected() {
			return
		}
		if err := p.ynm.client.Connect(); err != nil {
			log.Printf("YnM WhatsApp fiók reconnect failed (retry in %s): %v", delay*2, err)
			delay *= 2
			if delay > 60*time.Second {
				delay = 60 * time.Second
			}
			continue
		}
		log.Println("YnM WhatsApp fiók reconnected")
		return
	}
}

// ynmAccountPhone is the second account's own number (private,
// only for the loop guard; never logged or returned).
func (p *Plugin) ynmAccountPhone() string {
	if p.ynm == nil || p.ynm.client == nil || p.ynm.client.Store.ID == nil {
		return ""
	}
	return p.ynm.client.Store.ID.User
}

// isYnMAccountPhone: main YnM-Go account must ignore YnM-Muse's
// own messages (no queue, no relay, no command).
func (p *Plugin) isYnMAccountPhone(phone string) bool {
	own := p.ynmAccountPhone()
	return own != "" && phone != "" && extractPhoneNumber(phone) == own
}

// ynmAccountJIDs is YnM-Muse's own phone JID + LID (private, only
// for the ignore guard; never logged or returned).
func (p *Plugin) ynmAccountJIDs() []types.JID {
	if p.ynm == nil || p.ynm.client == nil {
		return nil
	}
	var out []types.JID
	if p.ynm.client.Store.ID != nil && !p.ynm.client.Store.ID.IsEmpty() {
		out = append(out, p.ynm.client.Store.ID.ToNonAD())
	}
	if !p.ynm.client.Store.LID.IsEmpty() {
		out = append(out, p.ynm.client.Store.LID.ToNonAD())
	}
	return out
}

// ynmJIDMatches reports whether any candidate JID is one of
// YnM-Muse's own JIDs (device part ignored).
func ynmJIDMatches(own []types.JID, candidates ...types.JID) bool {
	for _, candidate := range candidates {
		if candidate.IsEmpty() {
			continue
		}
		candidate = candidate.ToNonAD()
		for _, o := range own {
			if candidate == o {
				return true
			}
		}
	}
	return false
}

// isYnMAccountSender: YnM-Muse relays nowhere, so the main
// YnM-Go account drops its messages in groups AND in DM, whether
// WhatsApp addresses it by phone JID or by LID.
func (p *Plugin) isYnMAccountSender(sender, senderAlt, chat types.JID, isGroup bool) bool {
	own := p.ynmAccountJIDs()
	if len(own) == 0 {
		return false
	}
	if ynmJIDMatches(own, sender, senderAlt) {
		return true
	}
	// In DM the chat JID is the other party; in a group it is the
	// group itself and must not be compared.
	return !isGroup && ynmJIDMatches(own, chat)
}

// isYnMAccountEvent is the earliest incoming filter: true when
// the event sender is YnM-Muse by phone JID, LID, SenderAlt, or
// a LID that resolves (either client's store) to its phone.
// Callers drop silently: no log/queue/relay/command.
func (p *Plugin) isYnMAccountEvent(v *events.Message) bool {
	if v == nil {
		return false
	}
	if p.isYnMAccountSender(v.Info.Sender, v.Info.SenderAlt, v.Info.Chat, v.Info.IsGroup) {
		return true
	}
	own := p.ynmAccountPhone()
	if own == "" {
		return false
	}
	for _, jid := range []types.JID{v.Info.Sender, v.Info.SenderAlt} {
		if jid.IsEmpty() {
			continue
		}
		if jid.Server == types.DefaultUserServer && jid.User == own {
			return true
		}
		if jid.Server == types.HiddenUserServer {
			for _, client := range []*whatsmeow.Client{p.waClient, func() *whatsmeow.Client {
				if p.ynm != nil {
					return p.ynm.client
				}
				return nil
			}()} {
				if client == nil {
					continue
				}
				if pn, err := client.Store.LIDs.GetPNForLID(p.ctx, jid.ToNonAD()); err == nil && !pn.IsEmpty() && pn.User == own {
					return true
				}
			}
		}
	}
	return false
}

// ynmInGroup reports (cached) whether the YnM account is a member
// of the given mapped group. Unknown/stale triggers one async
// refresh and reports the last known value.
func (p *Plugin) ynmInGroup(groupJID string) bool {
	if p.ynm == nil || p.ynm.client == nil || !p.ynm.client.IsConnected() || p.ynm.client.Store.ID == nil {
		return false
	}
	p.ynm.mu.Lock()
	known, at := p.ynm.member[groupJID], p.ynm.memberAt[groupJID]
	stale := time.Since(at) > 5*time.Minute
	if stale && !p.ynm.memberBusy {
		p.ynm.memberBusy = true
		go p.refreshYnMMembership(groupJID)
	}
	p.ynm.mu.Unlock()
	return known && !stale
}

func (p *Plugin) refreshYnMMembership(groupJID string) {
	defer func() {
		p.ynm.mu.Lock()
		p.ynm.memberBusy = false
		p.ynm.mu.Unlock()
	}()
	jid, err := types.ParseJID(groupJID)
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(p.ctx, 15*time.Second)
	defer cancel()
	info, err := p.ynm.client.GetGroupInfo(ctx, jid)
	member := false
	if err == nil && info != nil {
		own := p.ynmAccountPhone()
		for _, participant := range info.Participants {
			for _, candidate := range []types.JID{participant.PhoneNumber, participant.JID, participant.LID} {
				if candidate.IsEmpty() {
					continue
				}
				candidate = candidate.ToNonAD()
				if candidate.Server == types.DefaultUserServer && candidate.User == own && own != "" {
					member = true
				}
				if candidate.Server == types.HiddenUserServer {
					if pn, err := p.ynm.client.Store.LIDs.GetPNForLID(ctx, candidate); err == nil && !pn.IsEmpty() && pn.User == own && own != "" {
						member = true
					}
				}
			}
		}
	}
	p.ynm.mu.Lock()
	p.ynm.member[groupJID] = member
	p.ynm.memberAt[groupJID] = time.Now()
	p.ynm.mu.Unlock()
}

// handleYnMClaudeGroupMessage queues one human group message for
// Muse presence. Dynamic membership: this client only receives
// messages from groups YnM-Muse is actually in, so every group
// counts (mapped #Magyar/#Csalad and unmapped alike). Own and
// main-bot messages never queue; commands are filtered in
// claudepresence. Nothing is relayed anywhere from here.
func (p *Plugin) handleYnMClaudeGroupMessage(v *events.Message) {
	if v == nil || v.Message == nil || !v.Info.IsGroup || v.Info.IsFromMe {
		return
	}
	if p.isYnMAccountEvent(v) {
		return // own message: never queue
	}
	senderPhone := extractPhoneNumberFromMessage(v)
	if v.Info.Sender.Server == types.HiddenUserServer && v.Info.SenderAlt.IsEmpty() && p.ynm.client != nil {
		if pn, err := p.ynm.client.Store.LIDs.GetPNForLID(p.ctx, v.Info.Sender); err == nil && !pn.IsEmpty() {
			senderPhone = pn.User
		}
	}
	if senderPhone == "" || p.isYnMAccountPhone(senderPhone) {
		return
	}
	// Main YnM-Go bot account messages never queue either.
	if p.waClient != nil && p.waClient.Store.ID != nil && senderPhone == p.waClient.Store.ID.User {
		return
	}
	msg := unwrapMessage(v.Message)
	if msg.GetProtocolMessage() != nil || msg.GetReactionMessage() != nil {
		return
	}
	text := extractMessageText(msg)
	if strings.TrimSpace(text) == "" {
		return
	}
	nick, _, hostmask := p.identityFor(senderPhone)
	if nick == "" {
		nick = strings.TrimSpace(v.Info.PushName)
	}
	if nick == "" {
		nick = "valaki"
	}
	groupJID := v.Info.Chat.String()
	channel, _ := p.cfg.channelForGroupJID(groupJID)
	// YnM-Muse client actions (pin/topic) execute here, on this
	// client only; handled requests never enter the presence queue.
	if p.handleYnMClaudeAction(v, msg, text, senderPhone, nick, hostmask, channel) {
		return
	}
	ctxInfo := p.ynmGroupContext(groupJID)
	label := ctxInfo.name
	if label == "" {
		label = channel
	}
	claudepresence.Observe(claudepresence.Event{
		Channel: channel, Nick: nick, Source: "whatsapp",
		Text: text, BotNick: "YnM-Muse",
		Group: claudepresence.GroupKey(groupJID), GroupName: label,
		GroupCount: ctxInfo.count, GroupMembers: ctxInfo.members,
	})
}

// ynmGroupContext returns cached group name, member count and
// member display names (identity nick or contact push/full name;
// phone/JID never returned). Refreshes at most every 10 minutes;
// a stale/empty cache triggers one async refresh, and the first
// message in a group fetches synchronously (bounded) so the
// worker can answer count/member questions right away.
func (p *Plugin) ynmGroupContext(groupJID string) ynmGroupCtx {
	p.ynm.mu.Lock()
	cached, known := p.ynm.groupCtx[groupJID]
	p.ynm.mu.Unlock()
	if known && time.Since(cached.at) < 10*time.Minute {
		return cached
	}
	fresh := p.fetchYnMGroupContext(groupJID)
	if fresh.count > 0 || fresh.name != "" {
		return fresh
	}
	return cached
}

func (p *Plugin) fetchYnMGroupContext(groupJID string) ynmGroupCtx {
	out := ynmGroupCtx{at: time.Now()}
	jid, err := types.ParseJID(groupJID)
	if err != nil || p.ynm.client == nil {
		return out
	}
	ctx, cancel := context.WithTimeout(p.ctx, 15*time.Second)
	defer cancel()
	info, err := p.ynm.client.GetGroupInfo(ctx, jid)
	if err != nil || info == nil {
		return out
	}
	out.name = info.Name
	out.count = len(info.Participants)
	seen := map[string]bool{}
	for _, participant := range info.Participants {
		name := ""
		for _, candidate := range []types.JID{participant.PhoneNumber, participant.JID, participant.LID} {
			if candidate.IsEmpty() {
				continue
			}
			candidate = candidate.ToNonAD()
			if candidate.Server == types.DefaultUserServer && candidate.User != "" {
				if nick, _, _ := p.identityFor(candidate.User); nick != "" {
					name = nick
					break
				}
			}
			if contact, err := p.ynm.client.Store.Contacts.GetContact(ctx, candidate); err == nil && contact.Found {
				name = contact.FullName
				if name == "" {
					name = contact.PushName
				}
				if name == "" {
					name = contact.BusinessName
				}
				if name != "" {
					break
				}
			}
		}
		name = strings.TrimSpace(name)
		if name == "" || seen[strings.ToLower(name)] {
			continue
		}
		seen[strings.ToLower(name)] = true
		out.members = append(out.members, name)
	}
	p.ynm.mu.Lock()
	if p.ynm.groupCtx == nil {
		p.ynm.groupCtx = map[string]ynmGroupCtx{}
	}
	p.ynm.groupCtx[groupJID] = out
	if out.name != "" {
		p.ynm.groupNames[groupJID] = out.name
	}
	p.ynm.mu.Unlock()
	return out
}

// ynmGroupName returns the cached WhatsApp group name (context
// label only), refreshing asynchronously when unknown.
func (p *Plugin) ynmGroupName(groupJID string) string {
	p.ynm.mu.Lock()
	name, known := p.ynm.groupNames[groupJID]
	if !known {
		p.ynm.groupNames[groupJID] = "" // mark refresh in flight
		go func() {
			jid, err := types.ParseJID(groupJID)
			if err != nil {
				return
			}
			ctx, cancel := context.WithTimeout(p.ctx, 15*time.Second)
			defer cancel()
			if info, err := p.ynm.client.GetGroupInfo(ctx, jid); err == nil && info != nil {
				p.ynm.mu.Lock()
				p.ynm.groupNames[groupJID] = info.Name
				p.ynm.mu.Unlock()
			}
		}()
	}
	p.ynm.mu.Unlock()
	return name
}

// claudeGroupAliasChannel maps webhook group aliases to mapped
// IRC channels (test/manual sends); "" for opaque group keys.
func claudeGroupAliasChannel(group string) string {
	switch strings.ToLower(strings.TrimSpace(group)) {
	case "magyar", "#magyar":
		return "#Magyar"
	case "csalad", "család", "#csalad":
		return "#Csalad"
	}
	return ""
}

// resolveClaudeGroupJID resolves a webhook group target (alias or
// opaque key) to a group JID YnM-Muse is a member of. Membership
// is proven by the YnM-Muse client's joined-groups list (mapped
// groups fall back to a membership check). Raw JID never logged.
func (p *Plugin) resolveClaudeGroupJID(group string) (string, bool) {
	group = strings.TrimSpace(group)
	if group == "" {
		// Fail closed: a WhatsApp reply without its origin group
		// key must NEVER default to another group (2026-12-31
		// wrong-group reply). Explicit alias/key required.
		return "", false
	}
	if channel := claudeGroupAliasChannel(group); channel != "" {
		for _, jid := range p.cfg.groupJIDsForChannel(channel) {
			if !p.ynmInGroup(jid) {
				p.refreshYnMMembership(jid)
			}
			if p.ynmInGroup(jid) {
				return jid, true
			}
		}
		return "", false
	}
	// Opaque key: match against joined groups (dynamic membership).
	ctx, cancel := context.WithTimeout(p.ctx, 15*time.Second)
	defer cancel()
	if groups, err := p.ynm.client.GetJoinedGroups(ctx); err == nil {
		for _, g := range groups {
			if g != nil && claudepresence.GroupKey(g.JID.String()) == group {
				return g.JID.String(), true
			}
		}
	}
	// Fallback: mapped groups, membership-checked.
	for jid := range p.cfg.GroupChannels {
		if claudepresence.GroupKey(jid) == group {
			if !p.ynmInGroup(jid) {
				p.refreshYnMMembership(jid)
			}
			if p.ynmInGroup(jid) {
				return jid, true
			}
			return "", false
		}
	}
	return "", false
}

// SendClaudeWhatsApp is the ONLY WhatsApp route for a Muse
// reply: explicit, WhatsApp-origin only (webhook Source), sent
// from the YnM-Muse account into the SAME group the message came
// from (group = opaque key or magyar/csalad alias). IRC-origin
// [Muse] lines never reach here (RelayOutgoing drops them), and
// WhatsApp-origin replies never go to IRC.
func (p *Plugin) SendClaudeWhatsApp(group, text string) bool {
	if p.ynm == nil || p.ynm.client == nil || !p.ynm.client.IsConnected() {
		return false
	}
	// group=all: broadcast into EVERY group YnM-Muse is a member
	// of (Markus explicit request only, e.g. "Itt vagyok").
	if strings.EqualFold(strings.TrimSpace(group), "all") || strings.EqualFold(strings.TrimSpace(group), "all-dry") {
		ctx, cancel := context.WithTimeout(p.ctx, 30*time.Second)
		groups, err := p.ynm.client.GetJoinedGroups(ctx)
		cancel()
		if err != nil || len(groups) == 0 {
			log.Printf("YnM-Muse all-groups küldés: nincs elérhető csoport")
			return false
		}
		if strings.EqualFold(strings.TrimSpace(group), "all-dry") {
			for _, g := range groups {
				if g != nil {
					log.Printf("YnM-Muse csoport: %s kulcs=%s tag=%d announce=%v suspended=%v parent=%v", g.Name, claudepresence.GroupKey(g.JID.String()), len(g.Participants), g.IsAnnounce, g.Suspended, !g.LinkedParentJID.IsEmpty())
				}
			}
			return true
		}
		sent := 0
		for _, g := range groups {
			if g == nil {
				continue
			}
			sctx, scancel := context.WithTimeout(p.ctx, waSendTimeout)
			_, serr := p.ynm.client.SendMessage(sctx, g.JID, &waProto.Message{
				Conversation: proto.String(text),
			})
			scancel()
			if serr != nil {
				log.Printf("YnM-Muse all-groups küldés hiba egy csoportba: %s kulcs=%s hiba=%s", g.Name, claudepresence.GroupKey(g.JID.String()), strings.Map(func(r rune) rune {
					if r >= 48 && r <= 57 {
						return 35
					}
					return r
				}, serr.Error()))
				continue
			}
			sent++
			log.Printf("YnM-Muse üzenet elküldve csoportba: %s kulcs=%s", g.Name, claudepresence.GroupKey(g.JID.String()))
		}
		log.Printf("YnM-Muse all-groups küldés kész: %d/%d csoport", sent, len(groups))
		return sent == len(groups)
	}
	jidStr, ok := p.resolveClaudeGroupJID(group)
	if !ok {
		log.Printf("YnM-Muse küldés: célcsoport nem elérhető (nem tag?), üzenet nem ment ki")
		return false
	}
	jid, err := types.ParseJID(jidStr)
	if err != nil {
		return false
	}
	ctx, cancel := context.WithTimeout(p.ctx, waSendTimeout)
	_, err = p.ynm.client.SendMessage(ctx, jid, &waProto.Message{
		Conversation: proto.String(text),
	})
	cancel()
	if err != nil {
		log.Printf("YnM-Muse WhatsApp küldés hiba group=%s hiba=%s", group, strings.Map(func(r rune) rune {
			if r >= 48 && r <= 57 {
				return 35
			}
			return r
		}, err.Error()))
		return false
	}
	return true
}

// sendClaudeViaYnMAccount kept for tests/compat: channel form.
func (p *Plugin) sendClaudeViaYnMAccount(channel, text string) bool {
	alias := strings.ToLower(strings.TrimPrefix(channel, "#"))
	return p.SendClaudeWhatsApp(alias, text)
}

// claudeReplyText strips the [Muse] prefix for the YnM account
// route; ok=false for non-Claude bot lines (existing route).
func claudeReplyText(text string) (string, bool) {
	trimmed := strings.TrimSpace(stripIRCCodes(text))
	if !strings.HasPrefix(trimmed, "[Muse] ") {
		return "", false
	}
	body := strings.TrimSpace(strings.TrimPrefix(trimmed, "[Muse] "))
	return body, body != ""
}

// --- Owner console (second account) ---

func (p *Plugin) YnMAccountStatus() YnMAccountStatus {
	st := YnMAccountStatus{}
	if p.ynm == nil || p.ynm.client == nil {
		st.Message = "YnM-Muse kliens modul nem fut."
		return st
	}
	st.Connected = p.ynm.client.IsConnected()
	st.LoggedIn = p.ynm.client.Store.ID != nil
	if st.LoggedIn {
		for _, jid := range p.cfg.groupJIDsForChannel("#Magyar") {
			if p.ynmInGroup(jid) {
				st.InGroup = true
			}
		}
	}
	p.ynm.mu.Lock()
	st.Pairing = p.ynm.pairing
	st.ManualDisconnected = p.ynm.manualDisconnected
	if p.ynm.pairing && p.ynm.qrCode != "" && time.Now().Before(p.ynm.qrExpiry) {
		if png, err := qrcode.Encode(p.ynm.qrCode, qrcode.Medium, 320); err == nil {
			st.QRPngBase64 = base64.StdEncoding.EncodeToString(png)
			st.QRExpiresInSec = int(time.Until(p.ynm.qrExpiry).Seconds())
		}
	}
	p.ynm.mu.Unlock()
	return st
}

// StartYnMPairing begins QR pairing for the YnM account only.
func (p *Plugin) StartYnMPairing() (YnMAccountStatus, error) {
	if p.ynm == nil || p.ynm.client == nil {
		return p.YnMAccountStatus(), fmt.Errorf("YnM-Muse kliens modul nem fut")
	}
	if p.ynm.client.Store.ID != nil {
		st := p.YnMAccountStatus()
		st.Message = "YnM-Muse már párosítva van, QR nem kell."
		return st, nil
	}
	p.ynm.mu.Lock()
	if p.ynm.pairing {
		p.ynm.mu.Unlock()
		return p.YnMAccountStatus(), nil
	}
	p.ynm.pairing = true
	p.ynm.manualDisconnected = false
	p.ynm.qrCode = ""
	p.ynm.mu.Unlock()

	qrChan, err := p.ynm.client.GetQRChannel(p.ctx)
	if err != nil {
		p.endYnMPairing()
		return p.YnMAccountStatus(), fmt.Errorf("QR csatorna hiba: %w", err)
	}
	if err := p.ynm.client.Connect(); err != nil {
		p.endYnMPairing()
		return p.YnMAccountStatus(), fmt.Errorf("YnM WhatsApp csatlakozás hiba: %w", err)
	}
	log.Println("YnM WhatsApp fiók QR párosítás indítva owner console-ból (kód nem logolódik)")

	firstCode := make(chan struct{}, 1)
	go func() {
		timeout := time.After(3 * time.Minute)
		for {
			select {
			case <-timeout:
				log.Println("YnM WhatsApp fiók QR párosítás lejárt (3 perc)")
				p.ynm.client.Disconnect()
				p.endYnMPairing()
				return
			case evt, ok := <-qrChan:
				if !ok {
					p.endYnMPairing()
					return
				}
				switch evt.Event {
				case "code":
					p.ynm.mu.Lock()
					p.ynm.qrCode = evt.Code
					p.ynm.qrExpiry = time.Now().Add(60 * time.Second)
					p.ynm.mu.Unlock()
					select {
					case firstCode <- struct{}{}:
					default:
					}
				case "success":
					log.Println("✅ YnM WhatsApp fiók QR párosítás sikeres")
					p.endYnMPairing()
					return
				default:
					if strings.HasPrefix(evt.Event, "err-") {
						log.Printf("YnM WhatsApp fiók QR párosítás hiba: %s", evt.Event)
						p.endYnMPairing()
						return
					}
				}
			}
		}
	}()

	select {
	case <-firstCode:
	case <-time.After(25 * time.Second):
		return p.YnMAccountStatus(), fmt.Errorf("QR kód nem érkezett időben, próbáld újra")
	}
	return p.YnMAccountStatus(), nil
}

func (p *Plugin) endYnMPairing() {
	p.ynm.mu.Lock()
	p.ynm.pairing = false
	p.ynm.qrCode = ""
	p.ynm.mu.Unlock()
}

func (p *Plugin) ConnectYnMAccount() (YnMAccountStatus, error) {
	if p.ynm == nil || p.ynm.client == nil {
		return p.YnMAccountStatus(), fmt.Errorf("YnM-Muse kliens modul nem fut")
	}
	p.ynm.mu.Lock()
	p.ynm.manualDisconnected = false
	p.ynm.mu.Unlock()
	if p.ynm.client.Store.ID == nil {
		return p.YnMAccountStatus(), fmt.Errorf("nincs tárolt YnM session, QR párosítás kell")
	}
	if !p.ynm.client.IsConnected() {
		if err := p.ynm.client.Connect(); err != nil {
			return p.YnMAccountStatus(), err
		}
	}
	st := p.YnMAccountStatus()
	st.Message = "YnM-Muse csatlakozás indítva."
	return st, nil
}

func (p *Plugin) DisconnectYnMAccount() YnMAccountStatus {
	if p.ynm != nil && p.ynm.client != nil {
		p.ynm.mu.Lock()
		p.ynm.manualDisconnected = true
		p.ynm.mu.Unlock()
		p.ynm.client.Disconnect()
	}
	st := p.YnMAccountStatus()
	st.Message = "YnM-Muse leválasztva (kézi). Muse válaszok a meglévő úton mennek."
	return st
}
