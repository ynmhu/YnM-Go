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
	"fmt"
	"git.ynm.hu/markus/YnM-Go/YnMAdmin"
	"git.ynm.hu/markus/YnM-Go/YnMIrC"
	"git.ynm.hu/markus/YnM-Go/YnMModule"
	"strings"
	"sync"
	"time"
)

type PingPlugin struct {
	pingSentAt      map[string]time.Time
	pingChannel     map[string]string
	userPingTimes   map[string][]time.Time
	userBanUntil    map[string]time.Time
	userBanNotified map[string]bool
	mu              sync.Mutex
	bot             *YnMIrC.Client
	cooldown        time.Duration
	adminPlugin     *owner.YnmAdminPlugin
}

// Konstruktor a PingPluginhez
func NewPingPlugin(bot *YnMIrC.Client, cooldown time.Duration, adminPlugin *owner.YnmAdminPlugin) *PingPlugin {
	return &PingPlugin{
		pingSentAt:      make(map[string]time.Time),
		pingChannel:     make(map[string]string),
		userPingTimes:   make(map[string][]time.Time),
		userBanUntil:    make(map[string]time.Time),
		userBanNotified: make(map[string]bool),
		bot:             bot,
		cooldown:        cooldown,
		adminPlugin:     adminPlugin, // beállítva
	}
}

// Kezeli az üzeneteket
func (p *PingPlugin) HandleMessage(msg YnMIrC.Message) string {
	if strings.ToLower(msg.Text) != "!ping" {
		return ""
	}

	// !ping csak IRC-n (főbot/slave): WhatsApp/Discord/Telegram
	// forrásból nem fut le és nem küld IRC PING-et (Márkus, 2026-12-30).
	if msg.Source != "" && msg.Source != "irc" {
		return ""
	}
	if msg.Sender == "" {
		return ""
	}
	nick := strings.Split(msg.Sender, "!")[0]
	hostmask := YnMModule.SimplifyHostmask(msg.Sender)
	// Sima user (látogató és regisztrált VIP nélkül) eszkalálódó
	// rate limittel: 1, 5, 10, 60 perc, utána 24 óránként
	// (Márkus, 2026-12-30). VIP+ korlátlan. Panel plugin-szint
	// ezt nem kerülheti meg és nem is zárhatja ki a látogatót.
	level := 0
	if msg.HasEffectiveLevel {
		level = msg.EffectiveLevel
	} else if YnMModule.HasMinAdminLevelWithDB(p.adminPlugin.Db, nick, hostmask, msg.Channel, 1) {
		level = 1
	}
	registered := msg.Registered || msg.Account != "" || level > 0
	if !registered && p.adminPlugin != nil && p.adminPlugin.Db != nil {
		if info, err := p.adminPlugin.Db.GetUserInfoByHost(hostmask); err == nil && info != nil {
			registered = true
		}
	}
	if level == 0 && p.adminPlugin != nil && p.adminPlugin.Db != nil {
		scope := "main"
		if msg.OriginBot != "" {
			scope = msg.OriginBot
		}
		if res, err := p.adminPlugin.Db.GuestRateCheck(scope, hostmask, "ping", time.Now()); err == nil && !res.Allowed {
			if res.Notify {
				mins := int(res.Wait.Round(time.Minute).Minutes())
				if mins < 1 {
					mins = 1
				}
				return fmt.Sprintf(ynmPick(nick, "⏳ Kérlek várj még kb. %d percet a következő !ping próbálkozásig.", "⏳ Te rog așteaptă încă aprox. %d minute până la următoarea încercare !ping.", "⏳ Please wait about %d more minute(s) before the next !ping attempt.", "⏳ Подождите ещё примерно %d мин. до следующей попытки !ping.", "⏳ Bitte warte noch etwa %d Minute(n) vor dem nächsten !ping-Versuch."), mins)
			}
			return ""
		}
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	now := time.Now()
	user := msg.Sender

	// Kitöröljük az 5 percnél régebbi ping időpontokat
	times := p.userPingTimes[user]
	validTimes := []time.Time{}
	for _, t := range times {
		if now.Sub(t) <= 5*time.Minute {
			validTimes = append(validTimes, t)
		}
	}
	p.userPingTimes[user] = validTimes

	// Tiltás ellenőrzése
	banUntil, banned := p.userBanUntil[user]
	if banned {
		if now.Before(banUntil) {
			// Tiltás alatt van
			if !p.userBanNotified[user] {
				remaining := banUntil.Sub(now).Round(time.Second)
				p.userBanNotified[user] = true // jelezzük, hogy már figyelmeztettünk
				return fmt.Sprintf(ynmPick(nick, "Túl sok !ping parancs, kérlek várj még %s-ig!", "Prea multe comenzi !ping, te rog așteaptă încă %s!", "Too many !ping commands, please wait %s more!", "Слишком много команд !ping, подождите ещё %s!", "Zu viele !ping-Befehle, bitte warte noch %s!"), remaining)
			}
			return "" // már jeleztük, nem válaszolunk többször
		} else {
			// Tiltás lejárt, töröljük az adatokat és a figyelmeztető flag-et
			delete(p.userBanUntil, user)
			delete(p.userBanNotified, user)
		}
	}

	// Ha 3 vagy több hívás van 5 perc alatt, tiltjuk 24 órára
	if len(validTimes) >= 3 {
		p.userBanUntil[user] = now.Add(24 * time.Hour)
		p.userPingTimes[user] = nil    // reseteljük az időpontokat
		p.userBanNotified[user] = true // azonnal jelezzük az új tiltást
		return ynmPick(nick, "Túl sok !ping parancs, ezért 24 órára le vagy tiltva erről a parancsról.", "Prea multe comenzi !ping, ești blocat de la această comandă pentru 24 de ore.", "Too many !ping commands, you are blocked from this command for 24 hours.", "Слишком много команд !ping, команда заблокирована для вас на 24 часа.", "Zu viele !ping-Befehle, du bist für diesen Befehl 24 Stunden gesperrt.")
	}

	// Alap cooldown ellenőrzése (pl. 30s)
	if len(validTimes) > 0 {
		last := validTimes[len(validTimes)-1]
		if now.Sub(last) < p.cooldown {
			return "" // túl gyors, nem válaszolunk
		}
	}

	// Hozzáadjuk az aktuális időpontot
	p.userPingTimes[user] = append(p.userPingTimes[user], now)

	// Ping küldése az IRC szerver felé
	id := fmt.Sprintf("%d", now.UnixNano())
	p.pingSentAt[id] = now
	p.pingChannel[id] = msg.Channel
	p.bot.SendRaw(fmt.Sprintf("PING %s", id))

	return ""
}

// Ezt a függvényt hívja az IRC kliens, amikor PONG üzenet érkezik
func (p *PingPlugin) HandlePong(id string) {
	p.mu.Lock()
	start, ok := p.pingSentAt[id]
	channel, chOk := p.pingChannel[id]
	if !ok || !chOk {
		p.mu.Unlock()
		return
	}
	delete(p.pingSentAt, id)
	delete(p.pingChannel, id)
	p.mu.Unlock()

	elapsed := time.Since(start)
	p.bot.SendMessage(channel, fmt.Sprintf("PING reply of %.3f s", elapsed.Seconds()))
}

func (p *PingPlugin) OnTick() []YnMIrC.Message {
	return nil
}
