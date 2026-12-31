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

package YnMIrC

import "strings"

// OwnOpChange parses a channel MODE line (modes + space-joined args)
// and reports whether ownNick gained or lost op-level status
// (o/q/a). Arg-consuming letters (o,h,v,q,a,b,e,I,k; l on +) are
// walked in order so combined modes like "+ov-v nick1 nick2" map
// args to the right nicks.
func OwnOpChange(modes, args, ownNick string) (gained, lost bool) {
	argList := strings.Fields(args)
	argIdx := 0
	sign := byte('+')
	for i := 0; i < len(modes); i++ {
		m := modes[i]
		if m == '+' || m == '-' {
			sign = m
			continue
		}
		consumes := strings.ContainsRune("ohvqabeIk", rune(m)) || (m == 'l' && sign == '+')
		arg := ""
		if consumes {
			if argIdx < len(argList) {
				arg = argList[argIdx]
			}
			argIdx++
		}
		if arg == "" || !strings.EqualFold(arg, ownNick) {
			continue
		}
		if m == 'o' || m == 'q' || m == 'a' {
			if sign == '+' {
				gained = true
			} else {
				lost = true
			}
		}
	}
	return gained, lost
}
