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

package botmanager

import (
	"sort"
	"strings"

	"git.ynm.hu/markus/YnM-Go/YnMIrC"
)

// DailyQuoteTargets a napi idézet slave célpontjai: minden engedélyezett
// slave bot daily_quote_channels csatornái (slaves.yaml / panel).
// Példa: undernet bot -> #pestiek. Üres lista = slave-re nem megy idézet.
func (bm *BotManagerPlugin) DailyQuoteTargets() []YnMIrC.DailyQuoteTarget {
	bm.mutex.RLock()
	defer bm.mutex.RUnlock()
	names := make([]string, 0, len(bm.config.Slaves))
	for name := range bm.config.Slaves {
		names = append(names, name)
	}
	sort.Strings(names)
	var out []YnMIrC.DailyQuoteTarget
	for _, name := range names {
		cfg := bm.config.Slaves[name]
		if !cfg.IsEnabled() {
			continue
		}
		for _, channel := range cfg.DailyQuoteChannels {
			channel = strings.TrimSpace(channel)
			if channel != "" {
				out = append(out, YnMIrC.DailyQuoteTarget{BotName: name, Channel: channel})
			}
		}
	}
	return out
}

// SendSlaveChannel üzenetet küld egy slave bot csatornájára; a slave a
// saját hálózatán írja ki. Hamis, ha a slave nincs csatlakozva.
func (bm *BotManagerPlugin) SendSlaveChannel(botName, channel, text string) bool {
	bm.mutex.RLock()
	slave, exists := bm.slaves[botName]
	connected := exists && slave != nil && slave.Conn != nil
	bm.mutex.RUnlock()
	if !connected {
		return false
	}
	bm.sendReplyToSlaveMode(botName, channel, "", YnMIrC.ReplyModeChannel, text)
	return true
}
