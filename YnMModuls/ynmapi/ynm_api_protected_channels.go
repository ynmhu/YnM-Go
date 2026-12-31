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


package ynmapi

// Védett csatornák (Márkus, 2026-12-31): a console, a debug és a
// privat-watch szoba automatikusan bekerül a csatornalistába,
// jelöléssel. A listában nem törölhetők és nem nevezhetők át —
// csak a Bot vezérlés (Bot Control) oldalon cserélhetők/törölhetők.
// Console minden körülmények között kell (üres nem menthető).
// Debug/privat szoba nélkül a hozzá tartozó plugin/figyelés nem
// aktiválható, szoba törlésekor automatikusan deaktiválódik.

import (
	"database/sql"
	"fmt"
	"strings"

	"git.ynm.hu/markus/YnM-Go/internal/privatwatch"
)

type protectedRoom struct {
	Kind    string // console | debug | privat
	Channel string
}

// protectedRooms: a configból származó védett szobák. Console mindig
// (ha be van állítva, és kötelező), debug/privat csak ha van szoba
// kiválasztva.
func (p *YnMApiPlugin) protectedRooms() []protectedRoom {
	var out []protectedRoom
	if p.cfg != nil {
		if ch := strings.TrimSpace(p.cfg.ConsoleChannel); ch != "" {
			out = append(out, protectedRoom{"console", ch})
		}
		if ch := strings.TrimSpace(p.cfg.DebugChannel); ch != "" {
			out = append(out, protectedRoom{"debug", ch})
		}
	}
	if ch := strings.TrimSpace(privatwatch.LoadConfig().Channel); ch != "" {
		out = append(out, protectedRoom{"privat", ch})
	}
	return out
}

func protectedKindOf(rooms []protectedRoom, channel string) string {
	for _, r := range rooms {
		if strings.EqualFold(r.Channel, strings.TrimSpace(channel)) {
			return r.Kind
		}
	}
	return ""
}

func (p *YnMApiPlugin) protectedKind(channel string) string {
	return protectedKindOf(p.protectedRooms(), channel)
}

// ensureProtectedChannels: a védett szobák sora mindig ott van a
// channels táblában (hiányzó automatikusan létrejön, owner/hostmask
// a console sorról öröklődik, ha van).
func (p *YnMApiPlugin) ensureProtectedChannels(db *sql.DB) {
	if db == nil {
		return
	}
	owner, hostmask := "Markus", ""
	var o, h sql.NullString
	if p.cfg != nil && p.cfg.ConsoleChannel != "" {
		_ = db.QueryRow("SELECT owner, owner_hostmask FROM channels WHERE name = ? COLLATE NOCASE",
			p.cfg.ConsoleChannel).Scan(&o, &h)
		if o.Valid && o.String != "" {
			owner = o.String
		}
		if h.Valid {
			hostmask = h.String
		}
	}
	for _, r := range p.protectedRooms() {
		var n int
		if err := db.QueryRow("SELECT COUNT(*) FROM channels WHERE name = ? COLLATE NOCASE", r.Channel).Scan(&n); err != nil || n > 0 {
			continue
		}
		roomOwner := owner
		if r.Kind == "privat" {
			if on := strings.TrimSpace(privatwatch.LoadConfig().OwnerName); on != "" {
				roomOwner = on
			}
		}
		if _, err := db.Exec(`INSERT INTO channels (name, owner, owner_hostmask, auto_op, auto_voice, auto_halfop, created_at)
			VALUES (?, ?, ?, 0, 0, 0, datetime('now'))`, r.Channel, roomOwner, hostmask); err == nil {
			_, _ = db.Exec(`INSERT INTO channel_users (nick, hostmask, channel, role, auto_op, auto_voice, auto_halfop, added_by, created_at)
				VALUES (?, ?, ?, 'owner', 1, 0, 0, 'system', datetime('now'))`, roomOwner, hostmask, r.Channel)
		}
	}
}

// syncProtectedRoomChange: Bot Control mentés után a védett szoba
// változása azonnal érvényes: új szobába belép a bot és bekerül a
// listába, a régi (ha már nem védett és nem autojoin csatorna)
// kikerül a listából és a bot kilép belőle.
func (p *YnMApiPlugin) syncProtectedRoomChange(oldChannel, newChannel string) {
	oldChannel = strings.TrimSpace(oldChannel)
	newChannel = strings.TrimSpace(newChannel)
	db, _ := p.getDB()
	if db != nil {
		p.ensureProtectedChannels(db)
	}
	if newChannel != "" && p.client != nil && p.client.IsConnected() && !p.client.InChannel(newChannel) {
		p.client.Join(newChannel)
	}
	if oldChannel == "" || strings.EqualFold(oldChannel, newChannel) {
		return
	}
	if p.protectedKind(oldChannel) != "" {
		return // másik szerepben továbbra is védett
	}
	if p.cfg != nil {
		for _, ch := range p.cfg.Channels {
			if strings.EqualFold(strings.TrimSpace(ch), oldChannel) {
				return // autojoin csatorna marad a listában
			}
		}
	}
	if db != nil {
		_, _ = db.Exec("DELETE FROM channels WHERE name = ? COLLATE NOCASE", oldChannel)
		_, _ = db.Exec("DELETE FROM channel_users WHERE channel = ? COLLATE NOCASE", oldChannel)
	}
	if p.client != nil && p.client.IsConnected() && p.client.InChannel(oldChannel) {
		p.client.Part(oldChannel, "Channel changed in Bot Control")
	}
}

// protectedDeleteError: a listából törlés/átnevezés tiltásának üzenete.
func protectedDeleteError(kind, channel string) string {
	return fmt.Sprintf("%s (%s) nem törölhető itt — csak a Bot vezérlés oldalon cserélhető/törölhető", channel, kind)
}
