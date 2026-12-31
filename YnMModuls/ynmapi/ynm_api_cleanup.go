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


    "fmt"
    "time"
    _ "github.com/mattn/go-sqlite3"
)

func (p *YnMApiPlugin) cleanupLoop() {
    cfg := p.GetConfig()
    ticker := time.NewTicker(time.Duration(cfg.YnM.Session.CleanupInterval) * time.Second)  // ✅ Config
    defer ticker.Stop()
    
    for {
        select {
        case <-ticker.C:
            p.cleanupExpiredPasswords()
            p.cleanupExpiredSessions()
        case <-p.quit:
            return
        }
    }
}

func (p *YnMApiPlugin) cleanupExpiredPasswords() {
    p.mutex.Lock()
    defer p.mutex.Unlock()
    
    now := time.Now()
    cleaned := 0
    
    for username, entry := range p.passwords {
        // Lejárt VAGY (nem unlimited ÉS elérte a maxot)
        if now.After(entry.ExpiresAt) || 
           (!entry.isUnlimited() && entry.UsedCount >= entry.MaxUses) {
            delete(p.passwords, username)
            cleaned++
        }
    }
    
    if cleaned > 0 {
        fmt.Printf("[YnMApI] Cleaned %d expired/used passwords\n", cleaned)
    }
}

func (p *YnMApiPlugin) cleanupExpiredSessions() {
    db, err := p.getDB()
    if err != nil || db == nil {
        return
    }

    result, err := db.Exec(`DELETE FROM web_sessions WHERE expires_at < ?`, time.Now())
    if err != nil {
        fmt.Printf("[YnMApI] Session cleanup error: %v\n", err)
        return
    }

    if rowsAffected, err := result.RowsAffected(); err == nil && rowsAffected > 0 {
        fmt.Printf("[YnMApI] Cleaned %d expired sessions\n", rowsAffected)
    }
}
