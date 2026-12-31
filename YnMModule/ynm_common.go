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

package YnMModule

import (
	"strings"
)
func SimplifyHostmask(fullHostmask string) string {

    parts := strings.Split(fullHostmask, "!")
    if len(parts) < 2 {
        return fullHostmask
    }
    
    userHost := parts[1]
    atPos := strings.Index(userHost, "@")
    if atPos == -1 {
        return fullHostmask
    }
    
    host := userHost[atPos+1:]
    return "*!*@" + host
}

func IsServerHostmask(hostmask string) bool {
    // Ha nincs "!" a hostmask-ban, akkor valószínűleg szerver
    if !strings.Contains(hostmask, "!") {
        return true
    }
    
    serverPatterns := []string{
        "irc.ynm.hu",
        "services.",
        "authserv.",
        "chanserv.",
        "nickserv.", 
        "memoserv.",
        "operserv.",
        "hostserv.",
    }
    
    lowerHostmask := strings.ToLower(hostmask)
    for _, pattern := range serverPatterns {
        if strings.Contains(lowerHostmask, strings.ToLower(pattern)) {
            return true
        }
    }
    return false
}

func ShouldDebugForHostmask(hostmask string) bool {
    return !IsServerHostmask(hostmask)
}

func IsServerMessage(sender string) bool {
    serverHosts := []string{
        "irc.ynm.hu",
        "services.",
        "authserv.",
        "chanserv.",
        "nickserv.",
        "memoserv.",
        "operserv.",
        "hostserv.",
    }

    sender = strings.ToLower(sender)

    for _, server := range serverHosts {
        if strings.Contains(sender, strings.ToLower(server)) {
            return true
        }
    }
    return false
}
