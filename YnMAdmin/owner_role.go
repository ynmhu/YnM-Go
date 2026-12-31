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
	"git.ynm.hu/markus/YnM-Go/YnMModule"
	"log"
	"strings"
)

var RoleHierarchy = map[string]int{
	"owner":    5,
	"admin":    4,
	"mod":      3,
	"operator": 3,
	"vip":      2,
	"user":     1,
	"":         0,
}

// canManageRole: grant ladder (Markus, 2026-12-31): owner anything;
// admin -> operator/mod/vip; operator -> mod/vip; mod -> vip;
// vip/user -> nobody. Demotion to "user" follows the same ladder.
func canManageRole(issuerRole, targetRole, desiredRole string) bool {
	levels := map[string]int{"owner": 5, "admin": 4, "operator": 3, "mod": 2, "vip": 1, "user": 0, "": 0}
	issuer, okI := levels[strings.ToLower(strings.TrimSpace(issuerRole))]
	target, okT := levels[strings.ToLower(strings.TrimSpace(targetRole))]
	desired, okD := levels[strings.ToLower(strings.TrimSpace(desiredRole))]
	if !okI || !okT || !okD {
		return false
	}
	if issuer == 5 {
		return true
	}
	if issuer <= 1 {
		return false // vip/user grant nothing
	}
	// New role strictly below issuer, current target below issuer
	// (unchanged role is a no-op and always allowed).
	if desired >= issuer {
		return desired == target
	}
	return target < issuer || desired == target
}
func (p *YnmAdminPlugin) GetHostmaskByNick(nick string) (string, error) {
	return p.Db.GetHostmaskByNick(nick)
}

func (p *YnmAdminPlugin) GetUserLevel(nick, hostmask, channel string) int {
	globalRole, err := p.Db.GetUserGlobalRole(nick, hostmask)
	globalLevel := 0

	if err == nil && globalRole != "" {
		if level, exists := RoleHierarchy[strings.ToLower(globalRole)]; exists {
			globalLevel = level
			log.Printf("[DEBUG GetUserLevel] Found global level %d for role %s", globalLevel, globalRole)
		}
	}

	// ✅ MÁSODSZOR: Csatorna role lekérdezése
	channelRole, err := p.Db.GetUserRoleInChannel(nick, hostmask, channel)
	channelLevel := 0

	if err != nil {
		log.Printf("[DEBUG GetUserLevel] Error getting channel role: %v", err)
	}

	if channelRole != "" {
		if level, exists := RoleHierarchy[strings.ToLower(channelRole)]; exists {
			channelLevel = level
			log.Printf("[DEBUG GetUserLevel] Found channel level %d for role %s", channelLevel, channelRole)
		}
	}

	log.Printf("[DEBUG GetUserLevel] nick=%s, host=%s, channel=%s, globalRole=%s (level=%d), channelRole=%s (level=%d)",
		nick, hostmask, channel, globalRole, globalLevel, channelRole, channelLevel)

	// ✅ A MAGASABBAT HASZNÁLJUK
	if globalLevel > channelLevel {
		log.Printf("[DEBUG GetUserLevel] Using global level %d", globalLevel)
		return globalLevel
	}

	if channelLevel > 0 {
		log.Printf("[DEBUG GetUserLevel] Using channel level %d", channelLevel)
		return channelLevel
	}

	// ✅ FALLBACK: Ha egyik sem adott eredményt
	log.Printf("[DEBUG GetUserLevel] No role found, checking with HasMinAdminLevelWithDB")

	if YnMModule.HasMinAdminLevelWithDB(p.Db, nick, hostmask, channel, 5) {
		log.Printf("[DEBUG GetUserLevel] Fallback: owner level")
		return 5
	} else if YnMModule.HasMinAdminLevelWithDB(p.Db, nick, hostmask, channel, 4) {
		log.Printf("[DEBUG GetUserLevel] Fallback: admin level")
		return 4
	} else if YnMModule.HasMinAdminLevelWithDB(p.Db, nick, hostmask, channel, 3) {
		log.Printf("[DEBUG GetUserLevel] Fallback: mod level")
		return 3
	} else if YnMModule.HasMinAdminLevelWithDB(p.Db, nick, hostmask, channel, 2) {
		log.Printf("[DEBUG GetUserLevel] Fallback: vip level")
		return 2
	} else if YnMModule.HasMinAdminLevelWithDB(p.Db, nick, hostmask, channel, 1) {
		log.Printf("[DEBUG GetUserLevel] Fallback: user level")
		return 1
	}

	log.Printf("[DEBUG GetUserLevel] No permissions found, returning 0")
	return 0
}

//Innen Uj
