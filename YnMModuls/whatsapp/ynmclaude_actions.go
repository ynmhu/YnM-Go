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

// YnM-Muse CLIENT actions (Márkus 2026-12-31): pin / group
// description ("topic") are done by the YnM-Muse whatsmeow
// client itself, in the group the request came from. This is
// NOT the YnM-Go relay bot's !topic path: nothing is relayed,
// the main account neither sees nor executes these, and replies
// go out only from the YnM-Muse account into the same group.
// Only owner/admin identities may trigger an action; everyone
// else's messages keep the normal Muse-presence queue route.

import (
	"context"
	"log"
	"strings"
	"time"

	waProto "go.mau.fi/whatsmeow/binary/proto"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"
)

type ynmClaudeAction struct {
	kind  string // "pin", "unpin", "description", "capability", "askpin"
	text  string
	topic bool // description requested as topic (also pin the text)
}

// parseYnMClaudeAction recognises explicit commands and the
// natural Hungarian phrasings Márkus used ("Tudsz topicot tenni
// itt?", "vagy kitűzni üzenetet", "topic: <szöveg>").
func parseYnMClaudeAction(text string) (ynmClaudeAction, bool) {
	trimmed := strings.TrimSpace(text)
	lower := strings.ToLower(trimmed)
	fields := strings.Fields(lower)
	if len(fields) == 0 {
		return ynmClaudeAction{}, false
	}
	rest := strings.TrimSpace(trimmed[len(fields[0]):])
	switch fields[0] {
	case "!pin", "!topic":
		if rest == "" {
			return ynmClaudeAction{kind: "pin"}, true
		}
		return ynmClaudeAction{kind: "pin", text: rest, topic: fields[0] == "!topic"}, true
	case "!unpin":
		return ynmClaudeAction{kind: "unpin"}, true
	case "!leiras", "!leírás", "!description", "!desc":
		return ynmClaudeAction{kind: "description", text: rest}, true
	}
	// Natural forms. A colon carries the text to set/pin.
	colonText := ""
	if i := strings.Index(trimmed, ":"); i >= 0 {
		colonText = strings.TrimSpace(trimmed[i+1:])
	}
	mentionsTopic := strings.Contains(lower, "topic") || strings.Contains(lower, "leírás") || strings.Contains(lower, "leiras")
	mentionsPin := strings.Contains(lower, "kitűz") || strings.Contains(lower, "kitüz") || strings.Contains(lower, "kituz") || strings.Contains(lower, "pin")
	if mentionsTopic && colonText != "" {
		return ynmClaudeAction{kind: "description", text: colonText, topic: true}, true
	}
	if mentionsPin && colonText != "" {
		return ynmClaudeAction{kind: "pin", text: colonText}, true
	}
	if mentionsTopic {
		return ynmClaudeAction{kind: "capability"}, true
	}
	if mentionsPin {
		return ynmClaudeAction{kind: "askpin"}, true
	}
	return ynmClaudeAction{}, false
}

// ynmClaudeActorAllowed: owner/admin identity only (same role
// source as the rest of WhatsApp), or a configured WhatsApp admin.
func (p *Plugin) ynmClaudeActorAllowed(phone, nick, hostmask, channel string) bool {
	for _, admin := range p.cfg.Admins.WhatsApp {
		if extractPhoneNumber(admin) == phone && phone != "" {
			return true
		}
	}
	if p.dispatcher == nil {
		return false
	}
	role := strings.ToLower(p.dispatcher.UserRole(nick, hostmask, channel))
	return role == "owner" || role == "admin"
}

// ynmClaudeGroupAdmin reports whether the YnM-Muse account is a
// group admin and whether group info is locked to admins.
func (p *Plugin) ynmClaudeGroupAdmin(groupJID types.JID) (admin, locked, known bool) {
	ctx, cancel := context.WithTimeout(p.ctx, 15*time.Second)
	defer cancel()
	info, err := p.ynm.client.GetGroupInfo(ctx, groupJID)
	if err != nil || info == nil {
		return false, false, false
	}
	own := p.ynmAccountPhone()
	for _, participant := range info.Participants {
		for _, candidate := range []types.JID{participant.PhoneNumber, participant.JID, participant.LID} {
			if candidate.IsEmpty() {
				continue
			}
			candidate = candidate.ToNonAD()
			match := candidate.Server == types.DefaultUserServer && candidate.User == own && own != ""
			if !match && candidate.Server == types.HiddenUserServer {
				if pn, err := p.ynm.client.Store.LIDs.GetPNForLID(ctx, candidate); err == nil && !pn.IsEmpty() {
					match = pn.User == own && own != ""
				}
			}
			if match {
				return participant.IsAdmin || participant.IsSuperAdmin, info.IsLocked, true
			}
		}
	}
	return false, info.IsLocked, true
}

func (p *Plugin) ynmClaudeSend(groupJID types.JID, text string) bool {
	ctx, cancel := context.WithTimeout(p.ctx, waSendTimeout)
	defer cancel()
	_, err := p.ynm.client.SendMessage(ctx, groupJID, &waProto.Message{
		Conversation: proto.String(text),
	})
	if err != nil {
		log.Printf("YnM-Muse action reply send failed: %v", err)
		return false
	}
	return true
}

// handleYnMClaudeAction executes a pin/description request on the
// YnM-Muse client. Returns true when the message was an action
// (handled here, never queued for the presence worker).
func (p *Plugin) handleYnMClaudeAction(v *events.Message, msg *waProto.Message, text, phone, nick, hostmask, channel string) bool {
	action, ok := parseYnMClaudeAction(text)
	if !ok {
		return false
	}
	if !p.ynmClaudeActorAllowed(phone, nick, hostmask, channel) {
		return false // not owner/admin: normal queue route decides
	}
	groupJID := v.Info.Chat
	admin, locked, known := p.ynmClaudeGroupAdmin(groupJID)
	noAdmin := "Ehhez csoportadmin jog kell nekem (YnM-Muse) ebben a csoportban — tedd adminná az YnM-Muse fiókot, utána megcsinálom."
	switch action.kind {
	case "capability":
		if known && locked && !admin {
			p.ynmClaudeSend(groupJID, "Igen, tudok itt topicot/leírást állítani és üzenetet kitűzni. "+noAdmin)
		} else {
			p.ynmClaudeSend(groupJID, "Igen, tudok itt topicot/leírást állítani és üzenetet kitűzni. Írd: topic: <szöveg>, vagy válaszolj (reply) egy üzenetre: kitűzni.")
		}
		return true
	case "askpin":
		if key := quotedMessageKey(msg, groupJID); key != nil {
			return p.ynmClaudePin(groupJID, key, false, admin, noAdmin)
		}
		p.ynmClaudeSend(groupJID, "Tudok üzenetet kitűzni itt. Válaszolj (reply) arra az üzenetre, amit kitűzzek, vagy írd: kitűzni: <szöveg>.")
		return true
	case "pin", "unpin":
		if key := quotedMessageKey(msg, groupJID); key != nil {
			return p.ynmClaudePin(groupJID, key, action.kind == "unpin", admin, noAdmin)
		}
		if action.kind == "unpin" {
			p.ynmClaudeSend(groupJID, "A kitűzés levételéhez válaszolj (reply) a kitűzött üzenetre: !unpin")
			return true
		}
		if action.text == "" {
			p.ynmClaudeSend(groupJID, "Válaszolj (reply) arra az üzenetre, amit kitűzzek, vagy írd: !pin <szöveg>.")
			return true
		}
		// Post the text as YnM-Muse, then pin that message. A
		// !topic text also becomes the group description.
		if action.topic {
			if known && locked && !admin {
				p.ynmClaudeSend(groupJID, noAdmin)
				return true
			}
			if err := p.ynmClaudeSetDescription(groupJID, action.text); err != nil {
				log.Printf("YnM-Muse set description failed: %v", err)
				p.ynmClaudeSend(groupJID, "A csoportleírást nem sikerült állítani. "+noAdmin)
				return true
			}
		}
		ctx, cancel := context.WithTimeout(p.ctx, waSendTimeout)
		resp, err := p.ynm.client.SendMessage(ctx, groupJID, &waProto.Message{
			Conversation: proto.String("📌 " + action.text),
		})
		cancel()
		if err != nil || resp.ID == "" {
			p.ynmClaudeSend(groupJID, "A szöveget nem sikerült kiírni a csoportba, így kitűzni sem tudtam.")
			return true
		}
		key := &waProto.MessageKey{
			RemoteJID: proto.String(groupJID.String()),
			FromMe:    proto.Bool(true),
			ID:        proto.String(resp.ID),
		}
		return p.ynmClaudePin(groupJID, key, false, admin, noAdmin)
	case "description":
		if action.text == "" {
			p.ynmClaudeSend(groupJID, "Írd így: topic: <szöveg> — azt állítom be csoportleírásnak.")
			return true
		}
		if known && locked && !admin {
			p.ynmClaudeSend(groupJID, noAdmin)
			return true
		}
		if err := p.ynmClaudeSetDescription(groupJID, action.text); err != nil {
			log.Printf("YnM-Muse set description failed: %v", err)
			p.ynmClaudeSend(groupJID, "A csoportleírást nem sikerült állítani. "+noAdmin)
			return true
		}
		p.ynmClaudeSend(groupJID, "📌 Csoportleírás (topic) beállítva.")
		return true
	}
	return true
}

func (p *Plugin) ynmClaudeSetDescription(groupJID types.JID, text string) error {
	ctx, cancel := context.WithTimeout(p.ctx, 15*time.Second)
	defer cancel()
	return p.ynm.client.SetGroupTopic(ctx, groupJID, "", "", text)
}

func (p *Plugin) ynmClaudePin(groupJID types.JID, key *waProto.MessageKey, unpin, admin bool, noAdmin string) bool {
	ctx, cancel := context.WithTimeout(p.ctx, 15*time.Second)
	defer cancel()
	if _, err := p.ynm.client.SendMessage(ctx, groupJID, buildPinMessage(key, unpin)); err != nil {
		log.Printf("YnM-Muse pin/unpin failed: %v", err)
		if !admin {
			p.ynmClaudeSend(groupJID, "A kitűzést a WhatsApp elutasította. "+noAdmin)
		} else {
			p.ynmClaudeSend(groupJID, "A kitűzést a WhatsApp elutasította, próbáld újra később.")
		}
		return true
	}
	if unpin {
		p.ynmClaudeSend(groupJID, "📌 Kitűzés levéve.")
	} else {
		p.ynmClaudeSend(groupJID, "📌 Kitűzve a csoport tetejére.")
	}
	return true
}
