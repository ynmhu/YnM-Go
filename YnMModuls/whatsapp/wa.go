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

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	"git.ynm.hu/markus/YnM-Go/YnMIrC"

	waProto "go.mau.fi/whatsmeow/binary/proto"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
)

// Commands that must never run from a WhatsApp group: they carry or
// change credentials, and group members would see them.
var blockedWhatsAppCommands = map[string]bool{
	"login": true, "logout": true, "setpass": true, "chgpass": true,
	"forgetpass": true, "setmail": true, "addhost": true, "delhost": true,
	"sessiondebug": true, "debugsession": true, "auth": true, "session": true,
}

// Sensitive commands whose reply goes as a WhatsApp direct message,
// not into the group (bills, account data).
var directReplyCommands = map[string]bool{
	"szamla": true, "számla": true, "szamlak": true, "számlák": true, "viz": true, "víz": true,
	"villany": true, "aram": true, "áram": true, "gaz": true, "gáz": true,
	"die": true, "kesz": true, "kész": true, "whoami": true, "web": true, "add": true, "join": true, "msg": true, "fb": true, "apitoken": true, "api": true, "meghivo": true, "meghívó": true, "invite": true,
	"muse": true, "claude": true, "deepseek": true, "gpt": true, "gemini": true,
}

// isYnmInfoText reports "!ynm info ..." — account data, so the
// reply goes as a WhatsApp direct message, not into the group.
func isYnmInfoText(text string) bool {
	fields := strings.Fields(strings.TrimSpace(text))
	if len(fields) < 2 {
		return false
	}
	first := strings.ToLower(fields[0])
	if !strings.HasPrefix(first, "!") && !strings.HasPrefix(first, ".") && !strings.HasPrefix(first, "-") {
		return false
	}
	return commandName(text) == "ynm" && strings.EqualFold(fields[1], "info")
}

func commandName(text string) string {
	fields := strings.Fields(strings.TrimSpace(text))
	if len(fields) == 0 {
		return ""
	}
	first := strings.ToLower(fields[0])
	first = strings.TrimPrefix(first, "!")
	first = strings.TrimPrefix(first, ".")
	first = strings.TrimPrefix(first, "-")
	return first
}

// waCommandName is commandName plus nick-addressed forms
// ("YnM-Go msg Lajos Szia", "YnM-Beta: .msg ...").
func waCommandName(text string) string {
	fields := strings.Fields(strings.TrimSpace(text))
	if len(fields) >= 2 {
		first := strings.ToLower(strings.TrimSuffix(strings.TrimSuffix(strings.TrimPrefix(fields[0], "@"), ":"), ","))
		if first == "ynm-go" || first == "ynm-beta" || strings.HasPrefix(first, "ynm-") {
			return commandName(strings.Join(fields[1:], " "))
		}
	}
	return commandName(text)
}

// isMsgCommandText: owner !msg in any prefix/nick/bare-DM form.
// Its body must never be relayed to IRC or logged.
func isMsgCommandText(text string) bool {
	if waCommandName(text) != "msg" {
		return false
	}
	if isCommandText(text) {
		return true
	}
	// Nick-addressed: "YnM-Beta: !msg ..." / "YnM-Go msg ..."
	fields := strings.Fields(strings.TrimSpace(text))
	if len(fields) >= 2 {
		first := strings.ToLower(strings.TrimSuffix(strings.TrimSuffix(strings.TrimPrefix(fields[0], "@"), ":"), ","))
		if first == "ynm-go" || first == "ynm-beta" || strings.HasPrefix(first, "ynm-") {
			return true
		}
	}
	return false
}

// isJoinChannelCommandText: "!join #channel [key]" — the IRC
// channel form (owner, main bot), not the WhatsApp join-request
// form (!join list/approve/reject/status).
func isJoinChannelCommandText(text string) bool {
	if waCommandName(text) != "join" {
		return false
	}
	fields := strings.Fields(strings.TrimSpace(text))
	// Skip nick-addressed first field if present.
	if len(fields) >= 2 {
		first := strings.ToLower(strings.TrimSuffix(strings.TrimSuffix(strings.TrimPrefix(fields[0], "@"), ":"), ","))
		if first == "ynm-go" || first == "ynm-beta" || strings.HasPrefix(first, "ynm-") {
			fields = fields[1:]
		}
	}
	return len(fields) >= 2 && (strings.HasPrefix(fields[1], "#") || strings.HasPrefix(fields[1], "&"))
}

func isCommandText(text string) bool {
	// Every line counts: a command on the second line of a WhatsApp
	// message must not slip through the puppet echo either.
	for _, line := range strings.Split(text, "\n") {
		fields := strings.Fields(strings.TrimSpace(line))
		if len(fields) == 0 {
			continue
		}
		first := fields[0]
		lower := strings.ToLower(first)
		if strings.HasPrefix(first, "!") || strings.HasPrefix(first, "??") ||
			(strings.HasPrefix(first, ".") && len(first) > 1) ||
			(strings.HasPrefix(first, "-") && len(first) > 1) {
			return true
		}
		switch lower {
		case "kapu", "login", "logout", "whoami", "auth", "session",
			"setpass", "chgpass", "addhost", "delhost", "forgetpass",
			"ynm-go", "ynm-beta", "ynm":
			return true
		}
	}
	return false
}

// --- Connection events / reconnect ---

func (p *Plugin) handleWhatsAppEvents(evt interface{}) {
	switch v := evt.(type) {
	case *events.Connected:
		log.Println("WhatsApp connected")
		p.waReconnectMutex.Lock()
		p.waLoggedOut = false
		p.waReconnectMutex.Unlock()
	case *events.Disconnected:
		p.pairingMutex.Lock()
		manual := p.manualDisconnected
		p.pairingMutex.Unlock()
		if manual {
			log.Println("WhatsApp disconnected (manual, owner console)")
			return
		}
		log.Println("WhatsApp disconnected, scheduling reconnect...")
		go p.scheduleWAReconnect()
	case *events.LoggedOut:
		log.Printf("⚠️ WhatsApp logged out: %v", v.Reason)
		log.Println("⚠️ WhatsApp session lost: re-pairing (QR) is a manual step")
		p.waReconnectMutex.Lock()
		p.waLoggedOut = true
		p.waReconnectMutex.Unlock()
	}
}

func (p *Plugin) scheduleWAReconnect() {
	p.waReconnectMutex.Lock()
	if p.waReconnecting || p.waLoggedOut {
		p.waReconnectMutex.Unlock()
		return
	}
	p.waReconnecting = true
	p.waReconnectMutex.Unlock()
	defer func() {
		p.waReconnectMutex.Lock()
		p.waReconnecting = false
		p.waReconnectMutex.Unlock()
	}()

	delay := 5 * time.Second
	for {
		select {
		case <-p.stopped:
			return
		case <-time.After(delay):
		}
		p.waReconnectMutex.Lock()
		loggedOut := p.waLoggedOut
		p.waReconnectMutex.Unlock()
		p.pairingMutex.Lock()
		manual := p.manualDisconnected
		p.pairingMutex.Unlock()
		if loggedOut || manual || p.waClient == nil || p.waClient.IsConnected() {
			return
		}
		if err := p.waClient.Connect(); err != nil {
			log.Printf("WhatsApp reconnect failed (retry in %s): %v", delay*2, err)
			delay *= 2
			if delay > 60*time.Second {
				delay = 60 * time.Second
			}
			continue
		}
		log.Println("WhatsApp reconnected")
		return
	}
}

// --- Incoming WhatsApp messages ---

// relayHumanToIRC shows one human WhatsApp message on IRC: through
// the sender's own puppet nick for VIP+ identities (any text,
// command prefixes included), otherwise as a nick-only "[<nick>]"
// line from the main bot. Phone number, JID and role never appear.
func (p *Plugin) relayHumanToIRC(channel, groupJID, senderPhone, displayName, text string) {
	if nick, account, hostmask := p.identityFor(senderPhone); account != "" && p.dispatcher != nil {
		switch strings.ToLower(p.dispatcher.UserRole(nick, hostmask, channel)) {
		case "vip", "mod", "operator", "admin", "owner":
			if p.puppetSendFromGroup(nick, channel, groupJID, text) {
				return
			}
		default:
			p.puppetStop(nick, channel)
		}
	}
	p.sendToIRC(channel, groupJID, p.relayPrefix(channel, senderPhone, displayName), text)
}

func (p *Plugin) handleWhatsAppMessage(evt interface{}) {
	v, ok := evt.(*events.Message)
	if !ok {
		return
	}
	// EARLIEST filter (Markus 2026-12-31): YnM-Beta must not even
	// see what YnM-Muse writes on WhatsApp. Drop by phone JID/LID
	// (incl. LID->phone resolution) before anything else: no log,
	// no queue, no relay/puppet, no command, no recent-store.
	if p.isYnMAccountEvent(v) {
		return
	}
	if v.Message == nil {
		return
	}
	targetChannel, isAllowed := p.cfg.channelForGroupJID(v.Info.Chat.String())
	if !isAllowed {
		// Private DM: only join-request answers and admin !join
		// commands are handled; other DMs stay ignored.
		p.handleWhatsAppDM(v)
		return
	}
	senderPhone := extractPhoneNumberFromMessage(v)
	if v.Info.Sender.Server == "lid" && v.Info.SenderAlt.IsEmpty() && p.waClient != nil {
		if pn, err := p.waClient.Store.LIDs.GetPNForLID(p.ctx, v.Info.Sender); err == nil && !pn.IsEmpty() {
			senderPhone = pn.User
		}
	}
	if p.isYnMAccountPhone(senderPhone) {
		return // YnM account's own messages: no queue/relay/command
	}
	msg := unwrapMessage(v.Message)

	// Own messages (bridge account from a linked device): only
	// !clear and !topic/!unpin are honoured; everything else is
	// ignored (loop guard).
	if v.Info.IsFromMe {
		if text := plainText(msg); text != "" {
			if cmd := parseClearCommand(text); cmd.isCommand && cmd.valid {
				log.Printf("!clear received from WhatsApp account in %s", targetChannel)
				go p.executeClear(targetChannel, cmd, "WhatsApp account")
			} else if cmd := parseTopicCommand(text); cmd.isCommand {
				log.Printf("!topic received from WhatsApp account in %s", targetChannel)
				key := quotedMessageKey(msg, v.Info.Chat)
				go func() {
					summary := p.executeTopicPinGroup(targetChannel, v.Info.Chat.String(), cmd, key, "")
					p.sendReply(targetChannel, "", summary, false)
				}()
			}
		}
		return
	}

	displayName := p.displayName(senderPhone)

	// !clear / !del from a WhatsApp admin: execute, do not relay.
	if text := plainText(msg); text != "" {
		if cmd := parseClearCommand(text); cmd.isCommand {
			if p.isWhatsAppAdmin(senderPhone) && cmd.valid {
				log.Printf("!clear received from WhatsApp admin in %s", targetChannel)
				go func() {
					summary := p.executeClear(targetChannel, cmd, displayName)
					// Bot summary on both sides, any direction.
					p.sendReply(targetChannel, "", summary, false)
				}()
			}
			return
		}
	}

	// !topic / !unpin from a WhatsApp admin/owner: pin/unpin in the
	// group (reply quotes the target, or text is posted+pinned).
	// Not relayed to IRC as a command; the summary goes to both.
	if text := plainText(msg); text != "" {
		if cmd := parseTopicCommand(text); cmd.isCommand {
			nick, account, hostmask := p.identityFor(senderPhone)
			ircMsg := YnMIrC.Message{
				Sender: hostmask, Nick: nick, Hostmask: hostmask,
				Channel: targetChannel, Text: text, Source: "whatsapp",
				SourceID: senderPhone, Account: account,
			}
			if !p.topicScopeAllowed(ircMsg) {
				p.sendReply(targetChannel, senderPhone, "⛔ !topic: csak admin/owner használhatja.", true)
				return
			}
			key := quotedMessageKey(msg, v.Info.Chat)
			groupJID := v.Info.Chat.String()
			go func() {
				summary := p.executeTopicPinGroup(targetChannel, groupJID, cmd, key, nick)
				// sendReply mirrors the bot summary to IRC too.
				p.sendReply(targetChannel, senderPhone, summary, false)
			}()
			return
		}
	}

	// Protocol messages: revoke / edit.
	if protoMsg := msg.GetProtocolMessage(); protoMsg != nil {
		switch protoMsg.GetType() {
		case waProto.ProtocolMessage_REVOKE:
			p.relayHumanToIRC(targetChannel, v.Info.Chat.String(), senderPhone, displayName, "[Üzenet visszavonva]")
		case waProto.ProtocolMessage_MESSAGE_EDIT:
			if edited := protoMsg.GetEditedMessage(); edited != nil {
				if text := extractMessageText(unwrapMessage(edited)); text != "" {
					p.relayHumanToIRC(targetChannel, v.Info.Chat.String(), senderPhone, displayName, "[Szerkesztve] "+text)
				}
			}
		}
		return
	}
	if v.Info.Edit == types.EditAttributeSenderRevoke || v.Info.Edit == types.EditAttributeAdminRevoke {
		p.relayHumanToIRC(targetChannel, v.Info.Chat.String(), senderPhone, displayName, "[Üzenet visszavonva]")
		return
	}

	// Reactions (only when enabled).
	if reaction := msg.GetReactionMessage(); reaction != nil {
		if !p.cfg.Features.Reactions {
			return
		}
		emoji := reaction.GetText()
		var line string
		if emoji == "" {
			line = "[Reakció eltávolítva]"
		} else {
			line = "[Reakció] " + emoji
		}
		if orig := p.getRecentMessage(reaction.GetKey().GetID()); orig != nil && orig.Text != "" {
			line += fmt.Sprintf(" (\"%s\")", truncateRunes(orig.Text, 60))
		}
		p.relayHumanToIRC(targetChannel, v.Info.Chat.String(), senderPhone, displayName, line)
		return
	}

	// Voice transcription (off by default; paid, needs approval).
	if p.transcribeVoiceMessage(targetChannel, v.Info.Chat.String(), senderPhone, displayName, msg) {
		return
	}

	text := extractMessageText(msg)
	if text == "" {
		return
	}
	if v.Info.Edit == types.EditAttributeMessageEdit {
		text = "[Szerkesztve] " + text
	}
	if quoted := quotedText(msg); quoted != "" {
		text = "↩️ „" + truncateRunes(quoted, 60) + "” " + text
	}
	p.storeRecentMessage(v.Info.ID, displayName, targetChannel, text)

	// !add carries a phone number, !die/!apitoken/!owner may carry a
	// confirmation code or password, blocked credential commands
	// (login/chgpass/...) carry passwords and !join replies carry
	// phone/answer data: never relay them to IRC, only run them
	// (DM reply).
	if isAddCommandText(plainText(msg)) || isJoinCommandText(plainText(msg)) || isMsgCommandText(plainText(msg)) || commandName(plainText(msg)) == "die" || waCommandName(plainText(msg)) == "fb" || waCommandName(plainText(msg)) == "apitoken" || waCommandName(plainText(msg)) == "api" || waCommandName(plainText(msg)) == "owner" || waCommandName(plainText(msg)) == "meghivo" || waCommandName(plainText(msg)) == "meghívó" || waCommandName(plainText(msg)) == "invite" || blockedWhatsAppCommands[waCommandName(plainText(msg))] {
		go p.dispatch(targetChannel, senderPhone, displayName, plainText(msg), true)
		return
	}

	// Relay to IRC first (chat continuity), then run commands through
	// the bot dispatch. Commands work even when IRC is down: dispatch
	// is in-process, the reply goes back to WhatsApp. Human text of
	// every form (plain, !ping, -ping, .ping, !ssh) goes through the
	// user's puppet when possible; the puppet echo is inert for the
	// main bot, so dispatch below runs the command exactly once.
	p.relayHumanToIRC(targetChannel, v.Info.Chat.String(), senderPhone, displayName, text)

	if !p.cfg.Features.RelayCommands || p.dispatcher == nil {
		return
	}
	plain := plainText(msg)
	if plain == "" || !isCommandText(plain) {
		// Non-command chat still goes through dispatch for XP etc.
		go p.dispatch(targetChannel, senderPhone, displayName, text, false)
		return
	}
	go p.dispatch(targetChannel, senderPhone, displayName, plain, true)
}

// handleWhatsAppDM handles private messages only for join-request
// screening: an applicant's answer to the trilingual question, or an
// admin/owner !join command. Everything else in DM is ignored.
func (p *Plugin) handleWhatsAppDM(v *events.Message) {
	if v.Info.IsFromMe || v.Info.IsGroup {
		return
	}
	if p.isYnMAccountSender(v.Info.Sender, v.Info.SenderAlt, v.Info.Chat, false) {
		return // YnM-Muse client: relay nowhere, no DM commands
	}
	if v.Info.Chat.Server != types.DefaultUserServer && v.Info.Chat.Server != types.HiddenUserServer {
		return
	}
	msg := unwrapMessage(v.Message)
	text := plainText(msg)
	if strings.TrimSpace(text) == "" {
		return
	}
	senderPhone := ""
	for _, jid := range []types.JID{v.Info.Sender, v.Info.SenderAlt, v.Info.Chat} {
		if jid.Server == types.DefaultUserServer && jid.User != "" {
			senderPhone = jid.User
			break
		}
	}
	if senderPhone == "" && v.Info.Sender.Server == types.HiddenUserServer && p.waClient != nil {
		if pn, err := p.waClient.Store.LIDs.GetPNForLID(p.ctx, v.Info.Sender); err == nil && !pn.IsEmpty() {
			senderPhone = pn.User
		}
	}
	senderJIDs := []string{
		v.Info.Sender.ToNonAD().String(),
		v.Info.Chat.ToNonAD().String(),
	}
	if !v.Info.SenderAlt.IsEmpty() {
		senderJIDs = append(senderJIDs, v.Info.SenderAlt.ToNonAD().String())
	}

	if isJoinChannelCommandText(text) {
		// Owner "!join #channel" from WhatsApp DM: main bot joins.
		go p.dispatch("", senderPhone, v.Info.PushName, text, true)
		return
	}
	if isJoinCommandText(text) {
		nick, account, hostmask := p.identityFor(senderPhone)
		go func() {
			reply, handled := p.handleJoinCommand(YnMIrC.Message{
				Sender: hostmask, Nick: nick, Hostmask: hostmask,
				Channel: "", Text: text, Source: "whatsapp",
				SourceID: senderPhone, Account: account,
			})
			if handled && reply != "" {
				if client := p.joinClientOrNil(); client != nil && client.IsConnected() {
					_ = p.sendJoinDM(client, v.Info.Chat, reply)
				}
			}
		}()
		return
	}
	// DM-ben !help/!lang megy (látogatónak jog/regisztráció üzenet
	// rate limittel), owner !msg is (IRC főbotról küld), a többi
	// DM továbbra is join-szűrés.
	if cmd := waCommandName(text); cmd == "help" || cmd == "lang" || cmd == "die" || cmd == "msg" || cmd == "fb" || cmd == "apitoken" || cmd == "api" || cmd == "meghivo" || cmd == "meghívó" || cmd == "invite" {
		go p.dispatch("", senderPhone, v.Info.PushName, text, true)
		return
	}
	// Web Help válasz owner privátban: "#A1 szöveg", idézve, vagy
	// kód nélkül egy aktív beszélgetésnél (Márkus, 2026-12-31).
	if p.handleWebHelpDM(v, senderPhone, text, quotedText(msg)) {
		return
	}
	go p.handleJoinAnswerDM(senderJIDs, senderPhone, v.Info.PushName, text)
}

// dispatch runs one WhatsApp message through the bot's command
// dispatch with the sender's mapped identity and sends the reply
// back to WhatsApp (group, or DM for sensitive commands).
func (p *Plugin) dispatch(channel, senderPhone, displayName, text string, isCommand bool) {
	if p.isYnMAccountPhone(senderPhone) {
		return // YnM-Muse client never runs commands
	}
	if isCommand {
		// "Bot is typing" in the group while the command runs; the
		// reply (group or private DM) clears it.
		p.sendTypingGroup(channel)
	}
	cmd := waCommandName(text)
	if isCommand && blockedWhatsAppCommands[cmd] {
		p.sendReply(channel, senderPhone,
			"⛔ Ez a parancs WhatsApp csoportban nem használható (jelszó/biztonság). IRC privátban igen.", true)
		return
	}
	nick, account, hostmask := p.identityFor(senderPhone)
	if isCommand && cmd == "join" && !isJoinChannelCommandText(text) {
		reply, _ := p.handleJoinCommand(YnMIrC.Message{
			Sender: hostmask, Nick: nick, Hostmask: hostmask,
			Channel: channel, Text: text, Source: "whatsapp",
			SourceID: senderPhone, Account: account,
		})
		p.sendReply(channel, senderPhone, reply, true)
		return
	}
	if isCommand && cmd == "add" {
		reply, _ := p.handleAddCommand(YnMIrC.Message{
			Sender: hostmask, Nick: nick, Hostmask: hostmask,
			Channel: channel, Text: text, Source: "whatsapp",
			SourceID: senderPhone, Account: account,
		})
		p.sendReply(channel, senderPhone, reply, true)
		return
	}
	direct := directReplyCommands[cmd] || isYnmInfoText(text) || channel == ""
	ircMsg := YnMIrC.Message{
		Sender:    hostmask,
		Nick:      nick,
		Hostmask:  hostmask,
		Channel:   channel,
		Text:      text,
		IsCommand: isCommand,
		Time:      time.Now(),
		Source:    "whatsapp",
		SourceID:  senderPhone,
		Account:   account,
		ReplyFunc: func(reply string) bool {
			p.sendReply(channel, senderPhone, reply, direct)
			return true
		},
	}
	response := p.dispatcher.DispatchTransportMessage(ircMsg)
	if response != "" {
		p.sendReply(channel, senderPhone, response, direct)
	}
}

func extractPhoneNumberFromMessage(msg *events.Message) string {
	if !msg.Info.SenderAlt.IsEmpty() {
		return extractPhoneNumber(msg.Info.SenderAlt.String())
	}
	return extractPhoneNumber(msg.Info.Sender.String())
}

func unwrapMessage(msg *waProto.Message) *waProto.Message {
	for msg != nil {
		switch {
		case msg.GetEphemeralMessage() != nil:
			msg = msg.GetEphemeralMessage().GetMessage()
		case msg.GetViewOnceMessage() != nil:
			msg = msg.GetViewOnceMessage().GetMessage()
		case msg.GetViewOnceMessageV2() != nil:
			msg = msg.GetViewOnceMessageV2().GetMessage()
		case msg.GetDocumentWithCaptionMessage() != nil:
			msg = msg.GetDocumentWithCaptionMessage().GetMessage()
		case msg.GetDeviceSentMessage() != nil:
			msg = msg.GetDeviceSentMessage().GetMessage()
		case msg.GetEditedMessage() != nil:
			msg = msg.GetEditedMessage().GetMessage()
		default:
			return msg
		}
	}
	return msg
}

func plainText(msg *waProto.Message) string {
	if msg == nil {
		return ""
	}
	if msg.GetConversation() != "" {
		return msg.GetConversation()
	}
	if ext := msg.GetExtendedTextMessage(); ext != nil {
		return ext.GetText()
	}
	return ""
}

func quotedText(msg *waProto.Message) string {
	var ctx *waProto.ContextInfo
	switch {
	case msg.GetExtendedTextMessage() != nil:
		ctx = msg.GetExtendedTextMessage().GetContextInfo()
	case msg.GetImageMessage() != nil:
		ctx = msg.GetImageMessage().GetContextInfo()
	case msg.GetVideoMessage() != nil:
		ctx = msg.GetVideoMessage().GetContextInfo()
	case msg.GetDocumentMessage() != nil:
		ctx = msg.GetDocumentMessage().GetContextInfo()
	case msg.GetAudioMessage() != nil:
		ctx = msg.GetAudioMessage().GetContextInfo()
	}
	if ctx == nil || ctx.GetQuotedMessage() == nil {
		return ""
	}
	return extractMessageText(unwrapMessage(ctx.GetQuotedMessage()))
}

func extractMessageText(msg *waProto.Message) string {
	if msg == nil {
		return ""
	}
	switch {
	case msg.GetConversation() != "":
		return msg.GetConversation()
	case msg.GetExtendedTextMessage() != nil:
		return msg.GetExtendedTextMessage().GetText()
	case msg.GetImageMessage() != nil:
		return withCaption("[Kép]", msg.GetImageMessage().GetCaption())
	case msg.GetVideoMessage() != nil:
		return withCaption("[Videó]", msg.GetVideoMessage().GetCaption())
	case msg.GetAudioMessage() != nil:
		if msg.GetAudioMessage().GetPTT() {
			return "[Hangüzenet]"
		}
		return "[Hang]"
	case msg.GetDocumentMessage() != nil:
		doc := msg.GetDocumentMessage()
		label := "[Dokumentum]"
		if doc.GetFileName() != "" {
			label = "[Dokumentum: " + doc.GetFileName() + "]"
		}
		return withCaption(label, doc.GetCaption())
	case msg.GetStickerMessage() != nil:
		return "[Matrica]"
	case msg.GetLocationMessage() != nil:
		loc := msg.GetLocationMessage()
		if loc.GetName() != "" {
			return "[Hely: " + loc.GetName() + "]"
		}
		if loc.GetAddress() != "" {
			return "[Hely: " + loc.GetAddress() + "]"
		}
		return "[Hely]"
	case msg.GetContactMessage() != nil:
		if msg.GetContactMessage().GetDisplayName() != "" {
			return "[Névjegy: " + msg.GetContactMessage().GetDisplayName() + "]"
		}
		return "[Névjegy]"
	case msg.GetPollCreationMessage() != nil:
		return "[Szavazás: " + msg.GetPollCreationMessage().GetName() + "]"
	case msg.GetReactionMessage() != nil:
		return "[Reakció] " + msg.GetReactionMessage().GetText()
	default:
		return ""
	}
}

func withCaption(label, caption string) string {
	if strings.TrimSpace(caption) != "" {
		return label + " " + caption
	}
	return label
}

// --- Voice transcription (off by default) ---

func (p *Plugin) transcribeVoiceMessage(channel, groupJID, senderPhone, displayName string, msg *waProto.Message) bool {
	if !p.cfg.allowsWhatsAppToIRCGroup(groupJID) {
		return true // relay direction off: no paid transcription, no IRC line
	}
	cfg := p.cfg.Transcribe
	if !cfg.Enabled || cfg.BotURL == "" || cfg.SharedSecret == "" {
		return false
	}
	audio := msg.GetAudioMessage()
	if audio == nil || !audio.GetPTT() {
		return false
	}
	maxSeconds := cfg.MaxSeconds
	if maxSeconds <= 0 {
		maxSeconds = 300
	}
	maxBytes := cfg.MaxBytes
	if maxBytes <= 0 {
		maxBytes = 10 << 20
	}
	if int(audio.GetSeconds()) > maxSeconds || int64(audio.GetFileLength()) > maxBytes {
		return false
	}
	go func() {
		text, err := p.requestTranscription(audio, maxBytes)
		if err != nil {
			log.Printf("Transcribe failed, fallback label: %v", err)
			p.relayHumanToIRC(channel, groupJID, senderPhone, displayName, "[Hangüzenet]")
			return
		}
		p.relayHumanToIRC(channel, groupJID, senderPhone, displayName, "[Hangüzenet] "+text)
	}()
	return true
}

func (p *Plugin) requestTranscription(audio *waProto.AudioMessage, maxBytes int64) (string, error) {
	data, err := p.waClient.Download(p.ctx, audio)
	if err != nil {
		return "", fmt.Errorf("download: %w", err)
	}
	if int64(len(data)) > maxBytes {
		return "", fmt.Errorf("audio too large: %d bytes", len(data))
	}
	req, err := http.NewRequest(http.MethodPost, p.cfg.Transcribe.BotURL, bytes.NewReader(data))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "audio/ogg")
	req.Header.Set("X-YnM-Secret", p.cfg.Transcribe.SharedSecret)
	req.Header.Set("X-Audio-Seconds", fmt.Sprintf("%d", audio.GetSeconds()))
	client := &http.Client{Timeout: 100 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("bot transcribe: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("bot transcribe HTTP %d", resp.StatusCode)
	}
	var result struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(body, &result); err != nil || strings.TrimSpace(result.Text) == "" {
		return "", fmt.Errorf("empty transcription")
	}
	return strings.TrimSpace(result.Text), nil
}
