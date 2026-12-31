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

// !topic on WhatsApp = pin a message in the group, like the IRC
// channel topic that stays visible on top. WhatsApp has no channel
// topic; the pinned message is its equivalent.
//
//   !topic <szöveg>   bot posts the text and pins it
//   !topic            (as a reply) pins the quoted message
//   !unpin            (as a reply) unpins the quoted message
//   !pin              alias of !topic
//
// Admin/owner only (same scope rule as !join: owner/config admin
// anywhere, bot admin in their mapped room). From IRC, !topic <szöveg>
// in a mapped channel posts+pins in the WhatsApp group.

import (
	"context"
	"fmt"
	"log"
	"strings"
	"time"

	"git.ynm.hu/markus/YnM-Go/YnMIrC"

	waProto "go.mau.fi/whatsmeow/binary/proto"
	"go.mau.fi/whatsmeow/types"
	"google.golang.org/protobuf/proto"
)

const topicUsage = "📌 Használat: !topic <szöveg> (kiírja és kitűzi) | válaszban !topic (idézett üzenetet tűzi ki) | válaszban !unpin (leveszi)"

type topicCommand struct {
	isCommand bool
	unpin     bool
	text      string
}

func parseTopicCommand(message string) topicCommand {
	trimmed := strings.TrimSpace(message)
	fields := strings.Fields(trimmed)
	if len(fields) == 0 {
		return topicCommand{}
	}
	cmd := strings.ToLower(fields[0])
	if cmd != "!topic" && cmd != "!pin" && cmd != "!unpin" {
		return topicCommand{}
	}
	c := topicCommand{isCommand: true, unpin: cmd == "!unpin"}
	rest := strings.TrimSpace(strings.TrimPrefix(trimmed, fields[0]))
	if !c.unpin {
		switch strings.ToLower(rest) {
		case "torol", "töröl", "le", "unpin", "off":
			c.unpin = true
			rest = ""
		}
	}
	c.text = rest
	return c
}

func isTopicCommandText(text string) bool {
	return parseTopicCommand(text).isCommand
}

// quotedMessageKey extracts the MessageKey of the quoted (replied-to)
// message from a WhatsApp message, for pin/unpin.
func quotedMessageKey(msg *waProto.Message, groupJID types.JID) *waProto.MessageKey {
	ctx := messageContextInfo(msg)
	if ctx == nil || ctx.GetStanzaID() == "" {
		return nil
	}
	key := &waProto.MessageKey{
		RemoteJID: proto.String(groupJID.String()),
		ID:        proto.String(ctx.GetStanzaID()),
	}
	if participant := ctx.GetParticipant(); participant != "" {
		key.Participant = proto.String(participant)
	}
	return key
}

func messageContextInfo(msg *waProto.Message) *waProto.ContextInfo {
	if msg == nil {
		return nil
	}
	switch {
	case msg.GetExtendedTextMessage() != nil:
		return msg.GetExtendedTextMessage().GetContextInfo()
	case msg.GetImageMessage() != nil:
		return msg.GetImageMessage().GetContextInfo()
	case msg.GetVideoMessage() != nil:
		return msg.GetVideoMessage().GetContextInfo()
	case msg.GetDocumentMessage() != nil:
		return msg.GetDocumentMessage().GetContextInfo()
	case msg.GetAudioMessage() != nil:
		return msg.GetAudioMessage().GetContextInfo()
	case msg.GetStickerMessage() != nil:
		return msg.GetStickerMessage().GetContextInfo()
	}
	return nil
}

// buildPinMessage builds the PinInChat protocol message. fromMe marks
// a message the bot account itself sent.
func buildPinMessage(key *waProto.MessageKey, unpin bool) *waProto.Message {
	typ := waProto.PinInChatMessage_PIN_FOR_ALL
	if unpin {
		typ = waProto.PinInChatMessage_UNPIN_FOR_ALL
	}
	return &waProto.Message{
		PinInChatMessage: &waProto.PinInChatMessage{
			Key:               key,
			Type:              typ.Enum(),
			SenderTimestampMS: proto.Int64(time.Now().UnixMilli()),
		},
	}
}

// topicScopeAllowed reuses the !join scope rule: owner/config admin
// anywhere, bot admin in their mapped channel.
func (p *Plugin) topicScopeAllowed(msg YnMIrC.Message) bool {
	_, allowed := p.joinCommandScope(msg)
	return allowed
}

// executeTopicPinIRC pins in the first group mapped to channel.
// !topic is a bot action, so the human relay direction does not
// gate it (Márkus, 2026-12-30).
func (p *Plugin) executeTopicPinIRC(channel string, cmd topicCommand, senderNick string) string {
	for _, jidStr := range p.cfg.groupJIDsForChannel(channel) {
		return p.executeTopicPinGroup(channel, jidStr, cmd, nil, senderNick)
	}
	return "📌 !topic: ehhez a szobához nincs WhatsApp csoport kötve."
}

// executeTopicPinGroup pins/unpins in one exact WhatsApp group.
// key is the quoted message key (may be nil when text is given: the
// bot posts the text first and pins its own message).
// Returns a Hungarian summary for the caller.
func (p *Plugin) executeTopicPinGroup(channel, jidStr string, cmd topicCommand, key *waProto.MessageKey, senderNick string) string {
	if p.waClient == nil || !p.waClient.IsConnected() {
		return "📌 !topic: a WhatsApp kapcsolat nem él, próbáld újra később."
	}
	if jidStr == "" {
		return "📌 !topic: ehhez a szobához nincs WhatsApp csoport kötve."
	}
	groupJID, err := types.ParseJID(jidStr)
	if err != nil {
		return "📌 !topic: hibás csoport-konfiguráció."
	}

	if key == nil {
		if cmd.unpin {
			return "📌 !unpin: válaszolj (reply) arra az üzenetre, amit le akarsz venni a kitűzésből."
		}
		if strings.TrimSpace(cmd.text) == "" {
			return topicUsage
		}
		// Post the topic text as the bot, then pin that message.
		text := "📌 " + cmd.text
		id, err := p.sendWhatsAppTextID(groupJID, channel, senderNick, text, cmd.text)
		if err != nil {
			log.Printf("!topic: posting topic text failed in %s: %v", channel, err)
			return "📌 !topic: nem sikerült kiírni a szöveget a csoportba."
		}
		if id == "" {
			return "📌 !topic: a szöveg kiment, de kitűzni nem sikerült (nincs üzenetazonosító)."
		}
		key = &waProto.MessageKey{
			RemoteJID: proto.String(groupJID.String()),
			FromMe:    proto.Bool(true),
			ID:        proto.String(id),
		}
	}

	ctx, cancel := context.WithTimeout(p.ctx, 15*time.Second)
	defer cancel()
	if _, err := p.waClient.SendMessage(ctx, groupJID, buildPinMessage(key, cmd.unpin)); err != nil {
		log.Printf("!topic: pin/unpin failed in %s: %v", channel, err)
		return fmt.Sprintf("📌 !topic: a WhatsApp elutasította a kitűzést (%v). Lehet, hogy a botnak csoportadmin jog kell ehhez a csoportban.", err)
	}
	if cmd.unpin {
		log.Printf("!topic: unpinned message in %s by %s", channel, senderNick)
		return "📌 Kitűzés levéve."
	}
	log.Printf("!topic: pinned message in %s by %s", channel, senderNick)
	return "📌 Kitűzve a csoport tetejére."
}
