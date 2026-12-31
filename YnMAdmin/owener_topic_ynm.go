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

package owner

import (
	"fmt"
	"strings"

)

func (p *YnmAdminPlugin) SetChannelTopic(issuerFullHostmask, channel, topicText string) string {
    effectiveUser, effectiveHost := p.GetEffectiveUser(issuerFullHostmask)
    channelLower := strings.ToLower(channel)
    
    // Ellenőrizzük a jogosultságot (legalább VIP kell)
    issuerRole, _ := p.Db.GetUserRoleInChannel(effectiveUser, effectiveHost, channelLower)
    issuerLevel := RoleHierarchy[strings.ToLower(issuerRole)]
    
    if issuerLevel < RoleHierarchy["vip"] {
        return "Nincs jogosultságod a topic módosításához!"
    }
    
    // Mentés az adatbázisba
    err := p.Db.SetChannelTopic(channel, topicText, effectiveUser)
    if err != nil {
        fmt.Printf("[ERROR] Failed to save topic to database: %v\n", err)
        return "Hiba történt a topic mentése közben!"
    }
    
    // IRC parancs küldése
    p.Bot.SendRaw(fmt.Sprintf("TOPIC %s :%s", channel, topicText))
    
    return ""
}
