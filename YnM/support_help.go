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

	"git.ynm.hu/markus/YnM-Go/internal/privatwatch"
	"git.ynm.hu/markus/YnM-Go/internal/supporthelp"
)

// Support !help (Márkus, 2026-12-31): in #YnM-Go / #Help rooms
// (main bot or any slave) !help is a help request, not the
// command list. The bot tells the user to wait 1-5 minutes and
// notifies Márkus everywhere: IRC private, the private watch
// room and WhatsApp private. Flood-guarded in supporthelp.

// NotifySupportRequest alerts the owner. It implements the
// botmanager support-notifier interface for slave rooms.
func (pm *PluginManager) NotifySupportRequest(network, botNick, channel, nick, hostmask string) bool {
	key := strings.ToLower(network + "|" + channel + "|" + hostmask)
	roomKey := strings.ToLower(network + "|" + channel)
	if !supporthelp.Allow(key, roomKey, time.Now()) {
		return false
	}
	text := supporthelp.OwnerText(network, botNick, channel, nick)
	wa := pm.notifyOwnerPrivate(text, nick)
	log.Printf("🆘 Support !help: %s %s %s (WhatsApp owner DM: %d)", network, channel, nick, wa)
	return true
}

// NotifyOwnerSMS delivers an !sms owner message to Márkus:
// IRC private (ML/Csibesz), private watch room and WhatsApp
// private. Returns reply text for the sender (English).
// Email/message never reach the log or a public room.
func (pm *PluginManager) NotifyOwnerSMS(network, botNick, channel, nick, hostmask, email, message string) string {
	key := strings.ToLower(network + "|" + channel + "|" + hostmask)
	roomKey := strings.ToLower(network + "|" + channel)
	if !supporthelp.AllowSMS(key, roomKey, time.Now()) {
		return nick + ": " + supporthelp.OwnerSMSFlood
	}
	text := supporthelp.OwnerSMSText(network, botNick, channel, nick, email, message)
	wa := pm.notifyOwnerPrivate(text, nick)
	log.Printf("📩 SMS owner: %s %s %s (WhatsApp owner DM: %d)", network, channel, nick, wa)
	return nick + ": " + supporthelp.OwnerSMSDone
}

// notifyOwnerPrivate sends text to Márkus only.
func (pm *PluginManager) notifyOwnerPrivate(text, skipNick string) int {
	nick := skipNick
	if pm.client != nil {
		// IRC private to Márkus's own nicks (no relay copy).
		for _, ownerNick := range []string{"ML", "Csibesz"} {
			if !strings.EqualFold(ownerNick, nick) {
				pm.client.SendMessageDirectNoRelay(ownerNick, text)
			}
		}
		// Private watch room copy, so it is visible in one place.
		if cfg := privatwatch.LoadConfig(); cfg.Enabled && cfg.Channel != "" {
			if pm.client.InChannel(cfg.Channel) {
				pm.client.SendMessageDirectNoRelay(cfg.Channel, text)
			} else {
				pm.client.Join(cfg.Channel)
			}
		}
	}
	wa := 0
	if pm.whatsAppPlugin != nil {
		wa = pm.whatsAppPlugin.NotifyOwner(text)
	}
	return wa
}
