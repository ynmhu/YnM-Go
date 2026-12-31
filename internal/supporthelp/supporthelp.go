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

// Package supporthelp: Márkus szabálya (2026-12-31) — a #YnM-Go
// és #Help szobákban a !help nem súgólistát ad, hanem
// segítségkérés: a bot szól, hogy várjon 1-5 percet, és értesíti
// Márkust mindenhol (IRC privát + WhatsApp privát), hogy xy
// szerveren segítséget kértek. Más szobában a !help a jogszint
// szerinti súgó (VIP csak VIP parancsokat lát), sima usernek
// pedig a bot csak !pingre reagál, ahol az engedélyezve van.
package supporthelp

import (
	"net/mail"
	"strings"
	"sync"
	"time"
)

// IsSupportRoom reports whether channel is a support room where
// !help means "I need help" instead of the command list.
func IsSupportRoom(channel string) bool {
	switch strings.ToLower(strings.TrimSpace(channel)) {
	case "#ynm-go", "#help":
		return true
	}
	return false
}

// WaitTextAt is the in-room answer, always in English
// (Márkus, 2026-12-31). Between 17:00 and 22:00
// Europe/Bucharest the owner is called and the user waits
// 1-5 minutes; outside that window the owner rests and the
// user is told to leave an !sms message.
func WaitTextAt(nick string, now time.Time) string {
	loc, err := time.LoadLocation("Europe/Bucharest")
	if err != nil {
		loc = time.Local
	}
	h := now.In(loc).Hour()
	if h >= 17 && h < 22 {
		return nick + ": Owner was called, please wait 1-5 minutes. If he doesn't appear or you don't have time, leave a message: !sms owner your@email.com I want to talk with you"
	}
	return nick + ": Owner is resting now (available 17:00-22:00). Leave a message: !sms owner your@email.com I want to talk with you"
}

// WaitText is WaitTextAt at the current time.
func WaitText(nick string) string { return WaitTextAt(nick, time.Now()) }

// ParseOwnerSMS parses "!sms owner <email> <message>".
// ok=false means it is not an owner SMS at all (ordinary
// !sms <nick> handling applies); valid=false with ok=true
// means usage error. Message is capped and control-free.
func ParseOwnerSMS(text string) (email, message string, ok, valid bool) {
	fields := strings.Fields(strings.TrimSpace(text))
	if len(fields) < 2 || !strings.EqualFold(strings.TrimLeft(fields[0], "!.-"), "sms") || !strings.EqualFold(fields[1], "owner") {
		return "", "", false, false
	}
	if len(fields) < 4 {
		return "", "", true, false
	}
	email = fields[2]
	addr, err := mail.ParseAddress(email)
	if err != nil || addr.Address != email || !strings.Contains(email, ".") {
		return "", "", true, false
	}
	message = strings.Join(fields[3:], " ")
	message = strings.Map(func(r rune) rune {
		if r < 32 || r == 127 {
			return -1
		}
		return r
	}, message)
	if len([]rune(message)) < 3 || len([]rune(message)) > 300 {
		return "", "", true, false
	}
	return email, message, true, true
}

const OwnerSMSUsage = "Usage: !sms owner your@email.com I want to talk with you"
const OwnerSMSDone = "Message left for the owner. He will contact you at your email address."
const OwnerSMSFlood = "Please wait a few minutes before leaving another message for the owner."

// OwnerSMSText is the private alert to Márkus. It contains
// the sender's own email/message, so it must only go to
// private destinations, never a public room or the log.
func OwnerSMSText(network, botNick, channel, nick, email, message string) string {
	if network == "" {
		network = "YnM-Go"
	}
	where := "[" + network + "]"
	if botNick != "" {
		where += "[" + botNick + "]"
	}
	if channel != "" {
		where += "[" + channel + "]"
	}
	return "📩 SMS owner " + where + " " + nick + " <" + email + ">: " + message
}

// OwnerText is the private alert to Márkus: who asked, on which
// server, in which room. Never contains phone numbers.
func OwnerText(network, botNick, channel, nick string) string {
	if network == "" {
		network = "YnM"
	}
	if botNick != "" {
		return "🆘 Segítségkérés [" + network + "][" + botNick + "][" + channel + "] " + nick + " írta: !help — vár 1-5 percet."
	}
	return "🆘 Segítségkérés [" + network + "][" + channel + "] " + nick + " írta: !help — vár 1-5 percet."
}

// Flood guard: one alert per user+room per cooldown, and a cap
// per room, so !help spam cannot flood Márkus everywhere.
const (
	userCooldown = 5 * time.Minute
	roomWindow   = time.Minute
	roomMax      = 3
)

var (
	mu       sync.Mutex
	lastUser = map[string]time.Time{}
	roomHits = map[string][]time.Time{}
)

// Allow reports whether this support request may alert now.
// key identifies server+room+user, roomKey server+room.
func Allow(key, roomKey string, now time.Time) bool {
	mu.Lock()
	defer mu.Unlock()
	if t, ok := lastUser[key]; ok && now.Sub(t) < userCooldown {
		return false
	}
	cut := now.Add(-roomWindow)
	kept := roomHits[roomKey][:0]
	for _, t := range roomHits[roomKey] {
		if t.After(cut) {
			kept = append(kept, t)
		}
	}
	roomHits[roomKey] = kept
	if len(kept) >= roomMax {
		return false
	}
	lastUser[key] = now
	roomHits[roomKey] = append(kept, now)
	// Opportunistic cleanup so the maps stay small.
	if len(lastUser) > 512 {
		for k, t := range lastUser {
			if now.Sub(t) > userCooldown {
				delete(lastUser, k)
			}
		}
	}
	return true
}

var (
	smsMu       sync.Mutex
	smsLastUser = map[string]time.Time{}
	smsRoomHits = map[string][]time.Time{}
)

// AllowSMS flood-guards !sms owner: one per user per
// 5 minutes, max 3 per room per minute.
func AllowSMS(key, roomKey string, now time.Time) bool {
	smsMu.Lock()
	defer smsMu.Unlock()
	if t, ok := smsLastUser[key]; ok && now.Sub(t) < userCooldown {
		return false
	}
	cut := now.Add(-roomWindow)
	kept := smsRoomHits[roomKey][:0]
	for _, t := range smsRoomHits[roomKey] {
		if t.After(cut) {
			kept = append(kept, t)
		}
	}
	smsRoomHits[roomKey] = kept
	if len(kept) >= roomMax {
		return false
	}
	smsLastUser[key] = now
	smsRoomHits[roomKey] = append(kept, now)
	return true
}
