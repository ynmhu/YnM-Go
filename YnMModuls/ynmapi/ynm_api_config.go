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

package ynmapi

import (
	"log"
	"fmt"
	"git.ynm.hu/markus/YnM-Go/YnMConfig"
)
func (p *YnMApiPlugin) GetConfig() *YnMConfig.YnMApiConfig {
    p.configMutex.RLock()
    defer p.configMutex.RUnlock()
    return p.config
}
func (p *YnMApiPlugin) SetConfigReloadCallback(callback func() error) {
    // Ezt nem használjuk közvetlenül, de a control plugin hívhatja
    // a ReloadConfig metódust
}
func (p *YnMApiPlugin) ReloadConfig() error {
    YnMApiCfg, err := YnMConfig.LoadYnMApiConfig("YnMConfig/ynm-api.yaml")
    if err != nil {
        return fmt.Errorf("failed to load ynm-api.yaml: %v", err)
    }
    
    p.configMutex.Lock()
    oldPort := p.config.YnM.Port
    p.config = YnMApiCfg
    p.configMutex.Unlock()
    
    log.Printf("[YnMApI] ✅ Configuration reloaded from ynm-api.yaml")
    log.Printf("[YnMApI]    Port: %d", YnMApiCfg.YnM.Port)
    log.Printf("[YnMApI]    Session Lifetime: %d seconds", YnMApiCfg.YnM.Session.Lifetime)
    log.Printf("[YnMApI]    Password Expiry: %d minutes", YnMApiCfg.YnM.Password.ExpiryMinutes)
    
    // Ha a port változott, figyelmeztetés
    if oldPort != YnMApiCfg.YnM.Port {
        log.Printf("[YnMApI] ⚠️ Port changed from %d to %d - requires restart!", oldPort, YnMApiCfg.YnM.Port)
    }
    
    return nil
}
