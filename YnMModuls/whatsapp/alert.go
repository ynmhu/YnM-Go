// ╔══════════════════════════════════════════════════════════
// ║                      YnM-Go IRC Bot
// ╠══════════════════════════════════════════════════════════
// ║  Szerzői jog © 2025–2026 Márkus (markus@ynm.hu)
// ║  🌐 https://ynm.hu · 🤖 https://ynm-go.ynm.hu
// ║  Az YnM-Go rendszert Márkus építette és irányítja,
// ║  AI-asszisztens segítségével. Ember áll a rendszer mögött.
// ╚══════════════════════════════════════════════════════════

package whatsapp

// NotifyAlert sends an operational alert to the WhatsApp group
// mapped to #Magyar (www.ynm.hu group) AND privately to the owner
// (Márkus, 2026-12-31: "mindenről szólj", "WhatsApp csoportba jó").
// Returns recipient count (groups queued + owner DMs sent).
// Internal details must already be stripped by the caller.
func (p *Plugin) NotifyAlert(text string) int {
	if text == "" {
		return 0
	}
	n := 0
	groups := p.cfg.groupJIDsForChannel("#Magyar")
	if len(groups) > 0 {
		sender := ""
		if p.dispatcher != nil {
			sender = p.dispatcher.BotNick()
		}
		p.sendBotToWhatsApp("#Magyar", sender, p.convertIRCMentions(stripIRCCodes(text)))
		n += len(groups)
	}
	n += p.NotifyOwner(text)
	return n
}
