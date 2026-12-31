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
	"strings"
	"time"

	"git.ynm.hu/markus/YnM-Go/internal/webhelp"
	"go.mau.fi/whatsmeow/types/events"
)

// Web Help válasz WhatsApp privátban (Márkus, 2026-12-31):
// sima üzenet mindig az aktív beszélgetésnek megy, kódot nem
// kell írni; "!close" lezár és a sorban következő lép elő,
// "!queue" sor lista. "#A1 szöveg" / idézett válasz rejtett
// lehetőség, csak aktívra. Telefonszám sehol nem jelenik meg.

// isWebHelpOwner: mapped identity owner/admin szereppel, vagy a
// privát config admin listáján szereplő szám.
func (p *Plugin) isWebHelpOwner(senderPhone string) bool {
	if senderPhone == "" {
		return false
	}
	if id, ok := p.cfg.Identities[senderPhone]; ok && p.dispatcher != nil {
		role := p.dispatcher.UserRole(id.Nick, id.Hostmask, "")
		if strings.EqualFold(role, "owner") || strings.EqualFold(role, "admin") {
			return true
		}
	}
	for _, admin := range p.cfg.Admins.WhatsApp {
		if extractPhoneNumber(admin) == senderPhone {
			return true
		}
	}
	return false
}

// handleWebHelpDM returns true when the DM was a Web Help reply
// or command (!close/!queue always, plain text only while a
// conversation is active).
func (p *Plugin) handleWebHelpDM(v *events.Message, senderPhone, text, quoted string) bool {
	if !p.isWebHelpOwner(senderPhone) {
		return false
	}
	reply, notify, handled := webhelp.HandleOwnerText(text, quoted, time.Now())
	if !handled {
		return false
	}
	if notify != "" {
		// Előrelépett látogató: IRC cél szoba + WhatsApp privát.
		cfg := webhelp.LoadConfig()
		if p.dispatcher != nil && cfg.Channel != "" {
			for _, line := range strings.Split(notify, "\n") {
				p.dispatcher.SendIRC(cfg.Channel, line)
			}
		}
		if cfg.WhatsApp {
			p.NotifyOwner(notify)
		}
	}
	if reply != "" {
		if client := p.joinClientOrNil(); client != nil && client.IsConnected() {
			_ = p.sendJoinDM(client, v.Info.Chat, reply)
		}
	}
	return true
}
