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

type AdminInterface interface {
    GetLoggedInUser(nick string) (string, bool)
    GetHostmaskByNick(nick string) (string, error)
}

func GetEffectiveNickAndHost(admin AdminInterface, sender string) (string, string) {
    nick := strings.Split(sender, "!")[0]
    hostmask := SimplifyHostmask(sender)

    if loginNick, loggedIn := admin.GetLoggedInUser(nick); loggedIn {
        nick = loginNick
        if hostFromDB, err := admin.GetHostmaskByNick(nick); err == nil {
            hostmask = hostFromDB
        }
    }

    return nick, hostmask
}
