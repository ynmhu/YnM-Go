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
    "crypto/rand"
    "encoding/hex"
	"golang.org/x/crypto/bcrypt"
	"fmt"
    _ "github.com/mattn/go-sqlite3"
)

// generateSecretKey - biztonságos random token generálás (session token-hez)
func generateSecretKey() string {
    key := make([]byte, 32) // 256 bit
    rand.Read(key) // crypto/rand - kriptográfiailag biztonságos
    return hex.EncodeToString(key)
}

// hashPassword - jelszó hash-elése SHA256-al
func (p *YnMApiPlugin) checkPasswordHash(password, hash string) bool {
    err := bcrypt.CompareHashAndPassword([]byte(hash), []byte(password))
    if err == nil {
        return true
    }
    
    // Debug log sikertelen ellenőrzésnél
    if err != bcrypt.ErrMismatchedHashAndPassword {
        fmt.Printf("[YnMApI] bcrypt error: %v\n", err)
    }
    
    return false
}
func (p *YnMApiPlugin) hashPassword(password string) string {
    hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
    if err != nil {
        fmt.Printf("[YnMApI] Failed to hash password: %v\n", err)
        return ""
    }
    return string(hash)
}
