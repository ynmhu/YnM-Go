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

package YnMDebug

import (
	"fmt"
	"strings"
	"sync"
	"time"
)

// AuthAttempt: bejelentkezési kísérlet debug sor Márkus formátumában:
// [Login:Web/IRC/WhatsApp/Discord][User:...][Pass:******][IP:...][Failed/Authenticated]
// FONTOS: a próbált jelszó SOHA nem kerül kiírásra, sikertelen kísérletnél
// sem (lehet valós jelszó elütéssel vagy másik oldalról, a debug szoba
// kiszivárogtatná). Csak fix csillag + hossz megy ki; sikeres belépésnél
// jelszómező egyáltalán nincs. Telefonszám maszkolva.
// Flood védelem: forrásonként+userenként percenként max 5 sor, ezen felül
// a sendToChannel globális limitje (10/perc) is érvényes.
var (
	authMu     sync.Mutex
	authWindow = map[string][]time.Time{}
)

func maskPhone(s string) string {
	// Csak telefonszám-szerű érték maszkolódik; IP/host érintetlen.
	if !strings.HasPrefix(s, "+") && !strings.Contains(strings.ToLower(s), "whatsapp") {
		return s
	}
	digits := 0
	for _, r := range s {
		if r >= '0' && r <= '9' {
			digits++
		}
	}
	if digits < 9 {
		return s
	}
	// Telefonszám-szerű: csak első 3 és utolsó 2 számjegy marad.
	var b strings.Builder
	seen := 0
	for _, r := range s {
		if r >= '0' && r <= '9' {
			seen++
			if seen <= 3 || seen > digits-2 {
				b.WriteRune(r)
			} else {
				b.WriteByte('*')
			}
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func cleanField(s string) string {
	s = strings.Map(func(r rune) rune {
		if r == '[' || r == ']' || r == '\n' || r == '\r' {
			return -1
		}
		return r
	}, s)
	if len(s) > 80 {
		s = s[:80]
	}
	if s == "" {
		s = "-"
	}
	return s
}

// AuthAttempt naplózza a bejelentkezési kísérletet. passLen a próbált
// jelszó hossza (maga a jelszó soha nem adható át ide).
func AuthAttempt(source, user string, passLen int, ipHost string, success bool) {
	key := source + "|" + strings.ToLower(user) + "|" + ipHost
	authMu.Lock()
	now := time.Now()
	kept := authWindow[key][:0]
	for _, t := range authWindow[key] {
		if now.Sub(t) < time.Minute {
			kept = append(kept, t)
		}
	}
	if len(kept) >= 5 {
		authWindow[key] = kept
		authMu.Unlock()
		return
	}
	authWindow[key] = append(kept, now)
	authMu.Unlock()

	result := "Failed"
	if success {
		result = "Authenticated"
	}
	ts := now.Format("2006-01-02 15:04:05")
	var line string
	if success {
		line = fmt.Sprintf("[Login:%s][User:%s][IP:%s][%s] %s",
			cleanField(source), cleanField(user), cleanField(maskPhone(ipHost)), result, ts)
	} else {
		line = fmt.Sprintf("[Login:%s][User:%s][Pass:****** (len=%d)][IP:%s][%s] %s",
			cleanField(source), cleanField(user), passLen, cleanField(maskPhone(ipHost)), result, ts)
	}
	fmt.Println(line)
	sendToChannel(line)
}
