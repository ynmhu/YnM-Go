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

package telegram

// Owner console support for the panel Bot Control → Telegram
// section. The token is write-only: Status never contains it,
// ApplySettings accepts a new one (empty = keep, "-" = clear).

import (
	"fmt"
	"strings"
	"sync"
	"time"
)

// ConsoleStatus is the owner-visible Telegram state (no token).
type ConsoleStatus struct {
	Enabled     bool           `json:"enabled"`
	Configured  bool           `json:"configured"` // token set
	Connected   bool           `json:"connected"`  // polling + getMe ok
	BotUsername string         `json:"bot_username,omitempty"`
	OwnerUserID int64          `json:"owner_user_id"`
	OwnerNick   string         `json:"owner_nick"`
	Relay       []RelayMapping `json:"relay"`
	Users       []UserIdentity `json:"users"`
	LastError   string         `json:"last_error,omitempty"`
	LastPollOK  string         `json:"last_poll_ok,omitempty"`
	Message     string         `json:"message,omitempty"`
}

var (
	consoleMu     sync.RWMutex
	consolePlugin *Plugin
)

// RegisterConsole publishes the running plugin for the owner API.
func RegisterConsole(p *Plugin) {
	consoleMu.Lock()
	defer consoleMu.Unlock()
	consolePlugin = p
}

// Console returns the running Telegram plugin, if any.
func Console() *Plugin {
	consoleMu.RLock()
	defer consoleMu.RUnlock()
	return consolePlugin
}

// Status reports the current state for the owner panel.
func (p *Plugin) Status() ConsoleStatus {
	p.mu.Lock()
	defer p.mu.Unlock()
	st := p.statusLocked()
	if !p.lastPollOK.IsZero() {
		st.LastPollOK = p.lastPollOK.Format(time.RFC3339)
	}
	return st
}

// Settings is one panel save. BotToken empty keeps the stored
// token, "-" clears it, anything else must be a valid new token.
type Settings struct {
	Enabled     bool           `json:"enabled"`
	BotToken    string         `json:"bot_token"`
	OwnerUserID int64          `json:"owner_user_id"`
	OwnerNick   string         `json:"owner_nick"`
	Relay       []RelayMapping `json:"relay"`
	Users       []UserIdentity `json:"users"`
}

// ApplySettings validates, saves (0600) and hot-applies settings:
// polling restarts with the new config, no bot restart needed.
func (p *Plugin) ApplySettings(s Settings) (ConsoleStatus, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	next := *p.cfg
	next.Enabled = s.Enabled
	next.OwnerUserID = s.OwnerUserID
	next.OwnerNick = strings.TrimSpace(s.OwnerNick)
	next.Relay = s.Relay
	next.Users = s.Users
	switch token := strings.TrimSpace(s.BotToken); {
	case token == "":
		// keep stored token
	case token == "-":
		next.BotToken = ""
		next.Enabled = false
	default:
		if !ValidBotToken(token) {
			return p.statusLocked(), fmt.Errorf("érvénytelen BotFather token formátum")
		}
		next.BotToken = token
	}
	if next.Enabled && next.BotToken == "" {
		return p.statusLocked(), fmt.Errorf("bekapcsoláshoz BotFather token kell")
	}
	if err := next.Normalize(); err != nil {
		return p.statusLocked(), err
	}
	if err := SaveConfig(p.cfgPath, &next); err != nil {
		return p.statusLocked(), fmt.Errorf("telegram config mentési hiba")
	}
	// Read-back verify (token compared in memory only).
	saved, err := LoadConfig(p.cfgPath)
	if err != nil || saved.BotToken != next.BotToken || saved.Enabled != next.Enabled {
		return p.statusLocked(), fmt.Errorf("telegram config visszaolvasás nem egyezik")
	}
	saved.APIBaseURL = p.cfg.APIBaseURL
	p.stopLocked()
	p.cfg = saved
	p.botID, p.botUser, p.lastError = 0, "", "" // offset kept: replay would re-relay
	p.startLocked()
	st := p.statusLocked()
	st.Message = "Telegram beállítás mentve."
	if saved.Enabled {
		st.Message = "Telegram beállítás mentve, kapcsolódás indul."
	}
	return st, nil
}

func (p *Plugin) statusLocked() ConsoleStatus {
	// Caller holds p.mu; Status() would deadlock, so inline it.
	st := ConsoleStatus{
		Enabled:     p.cfg.Enabled,
		Configured:  p.cfg.BotToken != "",
		Connected:   p.running && p.botUser != "",
		BotUsername: p.botUser,
		OwnerUserID: p.cfg.OwnerUserID,
		OwnerNick:   p.cfg.OwnerNick,
		Relay:       append([]RelayMapping(nil), p.cfg.Relay...),
		Users:       append([]UserIdentity(nil), p.cfg.Users...),
		LastError:   p.lastError,
	}
	if st.Relay == nil {
		st.Relay = []RelayMapping{}
	}
	if st.Users == nil {
		st.Users = []UserIdentity{}
	}
	return st
}
