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
)

func (p *YnmAdminPlugin) LogSecurityEvent(username string, hostmask string, action string, details string) {
	db := p.Db
	if db == nil {
		return
	}
	
	// Konzolra is logolhatod (opcionális)
	//fmt.Printf("[BOT-LOG] %s@%s: %s - %s\n", username, hostmask, action, details)
	
	_, err := db.Exec(`
		INSERT INTO bot_logs (username, action, hostmask, details, timestamp)
		VALUES (?, ?, ?, ?, datetime('now'))
	`, username, action, hostmask, details)
	
	// Hiba kezelése (opcionális)
	if err != nil {
		fmt.Printf("[ERROR] Failed to write bot log: %v\n", err)
		
		 if p.Bot != nil && p.Bot.GetConfig().ConsoleChannel != "" {
            errMsg := fmt.Sprintf("🔴 [DB ERROR] Failed to write bot log: %v", err)
             p.Bot.SendMessage(p.Bot.GetConfig().ConsoleChannel, errMsg)
        }
	}
}

// Jogosultság ellenőrzés hibája
//p.LogSecurityEvent(
//    nick,
//    fullHostmask,
//    "PERMISSION_DENIED",
//    fmt.Sprintf("SETPASS command, role: %s, required: vip", userRole),
//)

// Sikeres parancs
//p.LogSecurityEvent(
//    nick, 
//    fullHostmask,
//    "COMMAND_EXECUTED",
//    "SETPASS command successful",
//)
