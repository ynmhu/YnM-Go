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

package YnMDb

import (

	"time"
	"strings"
)
func (a *AdminDB) SetChannelTopic(channel, topic, setBy string) error {
    channelLower := strings.ToLower(channel)
    now := time.Now().Format("2006-01-02 15:04:05")
    
    _, err := a.db.Exec(`
        UPDATE channels 
        SET current_topic = ?, topic_set_by = ?, topic_set_at = ?
        WHERE LOWER(name) = ?
    `, topic, setBy, now, channelLower)
    
    return err
}
// SaveTopic elmenti a channel topicját
func (a *AdminDB) SaveTopic(channel, topic, setBy string) error {
	_, err := a.db.Exec(`
		UPDATE channels SET 
			current_topic = ?,
			topic_set_by = ?,
			topic_set_at = CURRENT_TIMESTAMP
		WHERE name = ?
	`, topic, setBy, channel)
	return err
}
