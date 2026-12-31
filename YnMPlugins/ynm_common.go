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

// Közös segédfüggvények az új pluginokhoz (heti jelentés, lista,
// emlékeztető, otthon, időjárás-riasztás, szavazás, fordító, nóta).

import (
	"strings"
	"sync"
	"time"
	_ "time/tzdata"

	owner "git.ynm.hu/markus/YnM-Go/YnMAdmin"
	"git.ynm.hu/markus/YnM-Go/YnMIrC"
	"git.ynm.hu/markus/YnM-Go/YnMModule"
)

// foldHU kisbetűsít és eltávolítja a magyar/román ékezeteket,
// hogy a parancsok ékezettel és ékezet nélkül is működjenek.
func foldHU(s string) string {
	replacer := strings.NewReplacer(
		"á", "a", "é", "e", "í", "i", "ó", "o", "ö", "o", "ő", "o",
		"ú", "u", "ü", "u", "ű", "u",
		"ă", "a", "â", "a", "î", "i", "ș", "s", "ş", "s", "ț", "t", "ţ", "t",
	)
	return replacer.Replace(strings.ToLower(strings.TrimSpace(s)))
}

// parseBotCommand a "!parancs argumentumok" formát bontja fel.
// A parancsnév ékezetmentes kisbetűs formában jön vissza.
func parseBotCommand(text, prefix string) (cmd, args string, ok bool) {
	t := strings.TrimSpace(text)
	if prefix == "" {
		prefix = "!"
	}
	if !strings.HasPrefix(t, prefix) {
		return "", "", false
	}
	t = strings.TrimSpace(strings.TrimPrefix(t, prefix))
	if t == "" {
		return "", "", false
	}
	parts := strings.SplitN(t, " ", 2)
	cmd = foldHU(parts[0])
	if len(parts) > 1 {
		args = strings.TrimSpace(parts[1])
	}
	return cmd, args, true
}

// commandPrefix a küldőre érvényes parancs-prefix (! alapból).
func ynmCmdPrefix(adminPlugin *owner.YnmAdminPlugin, msg YnMIrC.Message) string {
	if adminPlugin != nil {
		if p := adminPlugin.GetPrefixForHost(YnMModule.SimplifyHostmask(msg.Sender)); p != "" {
			return p
		}
	}
	return "!"
}

// hasLevel jogosultság-ellenőrzés a meglévő skálán:
// 0=user, 1=VIP, 2=mod, 3=admin, 4=owner.
func hasLevel(adminPlugin *owner.YnmAdminPlugin, msg YnMIrC.Message, minLevel int) bool {
	if adminPlugin == nil {
		return false
	}
	nick, hostmask := YnMModule.GetEffectiveNickAndHost(adminPlugin, msg.Sender)
	return YnMModule.HasMinAdminLevelWithDB(adminPlugin.Db, nick, hostmask, msg.Channel, minLevel)
}

// replyTarget ahova a válasz megy: csatorna, vagy privátban a kérő nickje.
func replyTarget(msg YnMIrC.Message) string {
	if strings.HasPrefix(msg.Channel, "#") {
		return msg.Channel
	}
	if msg.Nick != "" {
		return msg.Nick
	}
	return strings.Split(msg.Sender, "!")[0]
}

// replyLines több soros választ küld: az utolsó sort visszaadja
// (a hívó keret küldi), a többit közvetlenül küldi a célba.
func replyLines(bot *YnMIrC.Client, msg YnMIrC.Message, lines []string) string {
	if len(lines) == 0 {
		return ""
	}
	target := replyTarget(msg)
	if bot != nil && target != "" {
		for _, line := range lines[:len(lines)-1] {
			bot.SendMessage(target, line)
			time.Sleep(350 * time.Millisecond)
		}
	}
	return lines[len(lines)-1]
}

// sendLines sorokat küld egy célba kis szünetekkel (flood védelem).
func sendLines(bot *YnMIrC.Client, target string, lines []string) {
	if bot == nil || target == "" {
		return
	}
	for _, line := range lines {
		bot.SendMessage(target, line)
		time.Sleep(400 * time.Millisecond)
	}
}

// bucharestLoc a bot helyi időzónája (ütemezésekhez).
var bucharestLoc = func() *time.Location {
	loc, err := time.LoadLocation("Europe/Bucharest")
	if err != nil {
		return time.Local
	}
	return loc
}()

// ynmRateLimiter egyszerű küldőnkénti korlátozás külső API hívásokhoz.
type ynmRateLimiter struct {
	mu     sync.Mutex
	last   map[string]time.Time
	window time.Duration
}

func newYnmRateLimiter(window time.Duration) *ynmRateLimiter {
	return &ynmRateLimiter{last: make(map[string]time.Time), window: window}
}

func (r *ynmRateLimiter) allow(key string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := time.Now()
	if t, ok := r.last[key]; ok && now.Sub(t) < r.window {
		return false
	}
	r.last[key] = now
	return true
}
