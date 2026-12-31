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

package ynm

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"sync"
	"time"

	"git.ynm.hu/markus/YnM-Go/YnMAdmin"
	"git.ynm.hu/markus/YnM-Go/YnMDb"
	"git.ynm.hu/markus/YnM-Go/YnMIrC"
	"git.ynm.hu/markus/YnM-Go/YnMModule"
)

// Rate limiter thread-safe implementáció
type RateLimiter struct {
	mu            sync.Mutex
	lastExecution map[string]time.Time
	defaultCD     time.Duration
}

func NewRateLimiter(defaultCooldown time.Duration) *RateLimiter {
	return &RateLimiter{
		lastExecution: make(map[string]time.Time),
		defaultCD:     defaultCooldown,
	}
}

func (rl *RateLimiter) CanExecute(userID, command string) (bool, time.Duration) {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	key := fmt.Sprintf("%s:%s", userID, command)

	if last, exists := rl.lastExecution[key]; exists {
		remaining := rl.defaultCD - time.Since(last)
		if remaining > 0 {
			return false, remaining
		}
	}
	rl.lastExecution[key] = time.Now()
	return true, 0
}

// Service Manager plugin
type ServiceManager struct {
	bot         *YnMIrC.Client
	adminPlugin *owner.YnmAdminPlugin
	Db          *YnMDb.AdminDB
	rateLimiter *RateLimiter
	timeout     time.Duration
}

func NewServiceManager(bot *YnMIrC.Client, adminPlugin *owner.YnmAdminPlugin, db *YnMDb.AdminDB) *ServiceManager {
	return &ServiceManager{
		bot:         bot,
		adminPlugin: adminPlugin,
		Db:          db,
		rateLimiter: NewRateLimiter(5 * time.Second),
		timeout:     30 * time.Second,
	}
}

func (sm *ServiceManager) HandleMessage(msg YnMIrC.Message) string {
	var nick, hostmask string
	if msg.Sender != "" {
		// IRC user
		nick = strings.Split(msg.Sender, "!")[0]
		hostmask = YnMModule.SimplifyHostmask(msg.Sender)
	} else if msg.Nick != "" {
		// Discord user - lookup by Discord ID
		userInfo, err := sm.adminPlugin.Db.GetUserByDiscordID(msg.Nick)
		if err != nil {
			//fmt.Printf("[ServiceManager] Discord user not found: %s\n", msg.Nick)
			return "❌ You need to link your Discord account first. Use !register"
		}
		nick = userInfo.Nick
		hostmask = userInfo.Hostmask
		// fmt.Printf("[ServiceManager] Discord user resolved: %s -> %s (role: %s)\n", msg.Nick, nick, userInfo.Role)
	} else {
		return ""
	}

	prefix := sm.adminPlugin.GetPrefixForHost(hostmask)

	if !strings.HasPrefix(strings.ToLower(msg.Text), prefix+"service") {
		return ""
	}

	// ✅ FIX: Bot saját parancsai mindig engedélyezettek
	botNick := sm.bot.GetNick() // vagy hardcode: "YnM-Beta"
	isSelfCommand := (nick == botNick) || strings.HasSuffix(hostmask, "Beta.ynm.hu")

	minLevel := 3

	if !isSelfCommand && !YnMModule.HasMinAdminLevelWithDB(sm.adminPlugin.Db, nick, hostmask, msg.Channel, minLevel) {
		//   fmt.Printf("[ServiceManager] Permission denied for %s\n", nick)
		return "❌ You need VIP or higher permissions."
	}

	//  fmt.Printf("[ServiceManager] ✅ Access granted for %s (hostmask: %s, self: %v)\n", nick, hostmask, isSelfCommand)

	parts := strings.Fields(msg.Text)
	if len(parts) != 3 {
		return "❌ Használat: !service <szolgáltatás> <művelet>"
	}

	service := sm.resolveServiceAlias(strings.ToLower(parts[1]))
	action := strings.ToLower(parts[2])

	if !allowedService(service) {
		return "❌ Ez a szolgáltatás nem kezelhető innen. Engedélyezett: ynm-go, nginx, php8.4-fpm, ssh, cron"
	}

	// Rate limit - Discord esetén a Discord ID-t használjuk
	userID := nick
	if msg.Nick != "" {
		userID = msg.Nick
	}

	if can, remaining := sm.rateLimiter.CanExecute(userID, action+"_"+service); !can {
		return fmt.Sprintf("❌ Rate limit: várj még %.1f másodpercet", remaining.Seconds())
	}

	if !sm.isValidAction(action) {
		return fmt.Sprintf("❌ Érvénytelen művelet. Engedélyezett: start, stop, restart, status, reload")
	}

	return sm.executeCommand(action, service)
}

func (sm *ServiceManager) executeCommand(action, service string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if !allowedService(service) || !sm.isValidAction(action) {
		return "❌ Nem engedélyezett szolgáltatás vagy művelet."
	}
	// Sudo nélkül: polkit szabály ad jogot az ynm felhasználónak
	// kizárólag az allowlist egységekre (NoNewPrivileges mellett is működik).
	cmd := exec.CommandContext(ctx, "systemctl", "--no-pager", "--plain", action, service)

	output, err := cmd.CombinedOutput()
	outputStr := strings.TrimSpace(string(output))

	if err != nil {
		if strings.Contains(outputStr, "Interactive authentication required") ||
			strings.Contains(outputStr, "Access denied") {
			return "❌ Nincs polkit jog ehhez az egységhez (allowlist: ynm-go, nginx, php8.4-fpm, ssh, cron)."
		}
		return fmt.Sprintf("❌ Hiba: %v - %s", err, outputStr)
	}

	resp := sm.formatSuccessMessage(action, service)

	if action == "status" {
		lines := strings.Split(outputStr, "\n")
		for _, line := range lines {
			lineTrim := strings.TrimSpace(line)
			if strings.HasPrefix(lineTrim, "Active:") {
				resp += " | " + lineTrim
				break
			}
		}
	}

	return resp
}

// allowedServices: csak ezek kezelhetők IRC-ről; a polkit szabály
// ugyanezt a listát engedi az ynm felhasználónak.
var allowedServices = map[string]bool{
	"ynm-go":     true,
	"nginx":      true,
	"php8.4-fpm": true,
	"ssh":        true,
	"cron":       true,
}

func allowedService(service string) bool {
	return allowedServices[strings.ToLower(strings.TrimSpace(service))]
}

func (sm *ServiceManager) resolveServiceAlias(service string) string {
	switch service {
	case "php", "php-fpm", "php8.4":
		return "php8.4-fpm"
	case "sshd":
		return "ssh"
	case "bot", "ynm":
		return "ynm-go"
	}
	return service
}

func (sm *ServiceManager) isValidAction(action string) bool {
	switch action {
	case "start", "stop", "restart", "status", "reload":
		return true
	default:
		return false
	}
}

func (sm *ServiceManager) formatSuccessMessage(action, service string) string {
	switch action {
	case "status":
		return fmt.Sprintf("📊 %s státusza:", service)
	case "start":
		return fmt.Sprintf("✅ %s elindítva", service)
	case "stop":
		return fmt.Sprintf("⏹️ %s leállítva", service)
	case "restart":
		return fmt.Sprintf("🔄 %s újraindítva", service)
	case "reload":
		return fmt.Sprintf("🔃 %s konfiguráció újratöltve", service)
	default:
		return fmt.Sprintf("✅ %s %s művelet végrehajtva", service, action)
	}
}

func (sm *ServiceManager) OnTick() []YnMIrC.Message {
	return nil
}
