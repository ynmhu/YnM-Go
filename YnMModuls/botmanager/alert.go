// ╔══════════════════════════════════════════════════════════
// ║                      YnM-Go IRC Bot
// ╠══════════════════════════════════════════════════════════
// ║  Szerzői jog © 2025–2026 Márkus (markus@ynm.hu)
// ║  🌐 https://ynm.hu · 🤖 https://ynm-go.ynm.hu
// ║  Az YnM-Go rendszert Márkus építette és irányítja,
// ║  AI-asszisztens segítségével. Ember áll a rendszer mögött.
// ╚══════════════════════════════════════════════════════════

package botmanager

// Slave bot leállás/visszaállás/újraindítás riasztás csak
// #YnM-Debug IRC-re megy (Márkus, 2026-12-31), WhatsAppra nem:
// se csoportba, se privátba. Más szolgáltatásriasztás változatlan.

import (
	"log"
	"strings"
	"time"
)

// slaveDebugChannel: slave riasztások célja, alap #YnM-Debug.
func (bm *BotManagerPlugin) slaveDebugChannel() string {
	if bm != nil && bm.config != nil && strings.TrimSpace(bm.config.DebugChannel) != "" {
		return strings.TrimSpace(bm.config.DebugChannel)
	}
	return "#YnM-Debug"
}

func formatSlaveDebugAlert(text string, now time.Time) string {
	return text + " – " + now.Format("15:04")
}

// sendSlaveDebugAlert: slave egészség-riasztás kizárólag debug
// csatornára. #YnM-Debug nincs WhatsApp csoporthoz kötve, így
// relay útján sem jut WhatsAppra.
func (bm *BotManagerPlugin) sendSlaveDebugAlert(text string) {
	if bm == nil {
		return
	}
	if bm.config != nil && bm.config.DebugErrors != nil && !*bm.config.DebugErrors {
		return
	}
	line := formatSlaveDebugAlert(text, time.Now())
	log.Printf("🐞 %s", line)
	if bm.bot != nil {
		bm.bot.SendMessage(bm.slaveDebugChannel(), line)
	}
}
