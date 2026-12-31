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

package YnM

import (
	"log"
	"strings"
	"time"

	"git.ynm.hu/markus/YnM-Go/internal/webhelp"
)

// Web Help buborék (Márkus, 2026-12-31): egyszerre egy aktív
// beszélgetés, többi sorban vár. Márkus sima válasza IRC cél
// szobában / WhatsApp privátban az aktívnak megy (kód nem kell),
// "!close" lezár és a következő lép elő, "!queue" sor lista.

// NotifyWebHelp delivers a web visitor message to Márkus: IRC
// target channel (panel Bot Control) and, when enabled, WhatsApp
// private. Registered as the ynmapi web-help notify callback.
func (pm *PluginManager) NotifyWebHelp(text string) {
	cfg := webhelp.LoadConfig()
	if pm.client != nil && cfg.Channel != "" {
		if pm.client.InChannel(cfg.Channel) {
			// Két sor: üzenet + válasz módja. NoRelay: WhatsApp
			// csoportba nem megy, privátba külön küldjük.
			for _, line := range strings.Split(text, "\n") {
				pm.client.SendMessageDirectNoRelay(cfg.Channel, line)
			}
		} else {
			pm.client.Join(cfg.Channel)
			// Join után kis késéssel küldjük, hogy ne vesszen el.
			go func(channel, text string) {
				time.Sleep(2 * time.Second)
				if pm.client != nil && pm.client.InChannel(channel) {
					for _, line := range strings.Split(text, "\n") {
						pm.client.SendMessageDirectNoRelay(channel, line)
					}
				}
			}(cfg.Channel, text)
		}
	}
	wa := 0
	if cfg.WhatsApp && pm.whatsAppPlugin != nil {
		wa = pm.whatsAppPlugin.NotifyOwner(text)
	}
	// Üzenet tartalma logba nem kerül, csak a ténye.
	log.Printf("🆘 Web Help üzenet továbbítva (IRC %s, WhatsApp owner DM: %d)", cfg.Channel, wa)
}

// handleWebHelpReply processes Márkus's reply/command from IRC
// (plain text in target channel, !close, !queue, hidden #code /
// !web forms). Returns the confirmation text for Márkus;
// promotion notifications go to IRC target + WhatsApp private.
func (pm *PluginManager) handleWebHelpReply(text string) string {
	reply, notify, _ := webhelp.HandleOwnerText(text, "", time.Now())
	if notify != "" {
		pm.NotifyWebHelp(notify)
	}
	return reply
}

// webHelpSweepLoop: percenként lejárat ellenőrzés; ha az aktív
// lejárt és következő lépett elő, Márkus értesítést kap.
func (pm *PluginManager) webHelpSweepLoop() {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for range ticker.C {
		if promoted, waiting := webhelp.Sweep(time.Now()); promoted != nil {
			pm.NotifyWebHelp(webhelp.PromotedNotifyText(promoted, waiting))
		}
	}
}
