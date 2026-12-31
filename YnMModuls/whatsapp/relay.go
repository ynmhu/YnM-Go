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

// Per-pair WhatsApp <-> IRC relay direction (Márkus, 2026-12-30).
// Default is the historical behaviour: both directions. The
// setting governs HUMAN chat only (puppets count as human): the
// bot's own messages always appear on both sides, in every
// setting. IRC mode events (+v/-v/+o/-o/+nt ...) never relay to
// WhatsApp in any direction; they are IRC room state, not chat.

import (
	"regexp"
	"sort"
	"strings"
)

const (
	RelayBoth          = "both"
	RelayWhatsAppToIRC = "whatsapp_to_irc"
	RelayIRCToWhatsApp = "irc_to_whatsapp"
	RelayNone          = "none"
)

func normalizeRelayDirection(direction string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(direction)) {
	case "", RelayBoth:
		return RelayBoth, true
	case RelayWhatsAppToIRC, RelayIRCToWhatsApp, RelayNone:
		return strings.ToLower(strings.TrimSpace(direction)), true
	}
	return "", false
}

func relayDirectionAllowsWhatsAppToIRC(direction string) bool {
	direction, ok := normalizeRelayDirection(direction)
	return ok && (direction == RelayBoth || direction == RelayWhatsAppToIRC)
}

func relayDirectionAllowsIRCToWhatsApp(direction string) bool {
	direction, ok := normalizeRelayDirection(direction)
	return ok && (direction == RelayBoth || direction == RelayIRCToWhatsApp)
}

// relayDirectionForGroup returns the configured direction for one
// WhatsApp group -> IRC room pair; missing means both.
func (c *Config) relayDirectionForGroup(jid string) string {
	if c == nil {
		return RelayBoth
	}
	direction, ok := normalizeRelayDirection(c.GroupRelayDirections[jid])
	if !ok {
		return RelayNone // invalid private config fails closed at runtime
	}
	return direction
}

func (c *Config) allowsWhatsAppToIRCGroup(jid string) bool {
	return relayDirectionAllowsWhatsAppToIRC(c.relayDirectionForGroup(jid))
}

func (c *Config) allowsIRCToWhatsAppGroup(jid string) bool {
	return relayDirectionAllowsIRCToWhatsApp(c.relayDirectionForGroup(jid))
}

// groupJIDsForChannel returns every group mapped to channel, sorted
// for deterministic behaviour when several groups share one room.
func (c *Config) groupJIDsForChannel(channel string) []string {
	var out []string
	for jid, ch := range c.GroupChannels {
		if strings.EqualFold(ch, channel) {
			out = append(out, jid)
		}
	}
	sort.Strings(out)
	return out
}

func (c *Config) allowsWhatsAppToIRCChannel(channel string) bool {
	for _, jid := range c.groupJIDsForChannel(channel) {
		if c.allowsWhatsAppToIRCGroup(jid) {
			return true
		}
	}
	return false
}

func (c *Config) allowsIRCToWhatsAppChannel(channel string) bool {
	for _, jid := range c.groupJIDsForChannel(channel) {
		if c.allowsIRCToWhatsAppGroup(jid) {
			return true
		}
	}
	return false
}

var modeEventTextRe = regexp.MustCompile(`^[+-][A-Za-z]+(?:[+-][A-Za-z]+)*(?:\s+\S+)*$`)

// isModeEventText recognises synthetic IRC MODE lines such as
// "+v Markus", "-v ML", "+o Nick" or "+nt". Such lines must never
// appear on WhatsApp.
func isModeEventText(text string) bool {
	return modeEventTextRe.MatchString(strings.TrimSpace(text))
}

// purgeQueuedRelay drops not-yet-sent relay items that a direction
// change has just disallowed. Command replies (relay=false) stay:
// source-side commands keep working in every direction setting.
func (p *Plugin) purgeQueuedRelay() {
	p.queueMutex.Lock()
	kept := p.sendQueue[:0]
	for _, item := range p.sendQueue {
		if item.relay && (isModeEventText(item.message) ||
			(item.groupJID != "" && !p.cfg.allowsIRCToWhatsAppGroup(item.groupJID)) ||
			(item.groupJID == "" && !p.cfg.allowsIRCToWhatsAppChannel(item.channel))) {
			continue
		}
		kept = append(kept, item)
	}
	p.sendQueue = kept
	p.queueMutex.Unlock()

	p.ircQueueMutex.Lock()
	keptIRC := p.ircQueue[:0]
	for _, item := range p.ircQueue {
		if (item.groupJID != "" && !p.cfg.allowsWhatsAppToIRCGroup(item.groupJID)) ||
			(item.groupJID == "" && !p.cfg.allowsWhatsAppToIRCChannel(item.channel)) {
			continue
		}
		keptIRC = append(keptIRC, item)
	}
	p.ircQueue = keptIRC
	p.ircQueueMutex.Unlock()
}
