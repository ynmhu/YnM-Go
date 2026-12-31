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

package main

import (
	"encoding/json"
	"git.ynm.hu/markus/YnM-Go/YnMCmd"
	"git.ynm.hu/markus/YnM-Go/YnMDb"
	"git.ynm.hu/markus/YnM-Go/YnMIrC"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type ChildChannel struct {
	Name string `json:"name"`
	Key  string `json:"key,omitempty"`
}

func (c *ChildChannel) UnmarshalJSON(data []byte) error {
	var name string
	if err := json.Unmarshal(data, &name); err == nil {
		c.Name = name
		return nil
	}
	type plain ChildChannel
	var v plain
	if err := json.Unmarshal(data, &v); err != nil {
		return err
	}
	*c = ChildChannel(v)
	return nil
}

type SlaveConfig struct {
	Name                string         `json:"name"`
	Network             string         `json:"network,omitempty"`
	Server              string         `json:"server"`
	Port                int            `json:"port"`
	SSL                 bool           `json:"ssl"`
	TLS                 bool           `json:"tls"`
	Nickname            string         `json:"nickname"`
	Username            string         `json:"username"`
	Realname            string         `json:"realname"`
	Channels            []ChildChannel `json:"channels"`
	Language            string         `json:"language,omitempty"`
	ServerPassword      string         `json:"server_password,omitempty"`
	SASLUser            string         `json:"sasl_user,omitempty"`
	SASLPass            string         `json:"sasl_pass,omitempty"`
	NickServBot         string         `json:"nickserv_bot,omitempty"`
	NickServNick        string         `json:"nickserv_nick,omitempty"`
	NickServPass        string         `json:"nickserv_pass,omitempty"`
	UndernetUser        string         `json:"undernet_user,omitempty"`
	UndernetPass        string         `json:"undernet_pass,omitempty"`
	UndernetModes       string         `json:"undernet_modes,omitempty"`
	LoginBeforeJoin     *bool          `json:"login_before_join,omitempty"`
	TopicChannel        string         `json:"topic_channel"`
	ConsoleChannel      string         `json:"console_channel"`
	TopicUpdateInterval string         `json:"topic_update_interval"`
	WebURL              string         `json:"web_url"`
}

// EffectiveConsoleChannel: console_channel, régi topic_channel fallbackkal.
func (c SlaveConfig) EffectiveConsoleChannel() string {
	if strings.TrimSpace(c.ConsoleChannel) != "" {
		return strings.TrimSpace(c.ConsoleChannel)
	}
	return strings.TrimSpace(c.TopicChannel)
}

func (c SlaveConfig) ChannelNames() []string {
	out := make([]string, 0, len(c.Channels))
	for _, ch := range c.Channels {
		out = append(out, ch.Name)
	}
	return out
}

// MasterMessage - Master és Slave közötti üzenet formátum
type MasterMessage struct {
	Type         string      `json:"type"`
	BotName      string      `json:"bot_name,omitempty"`
	Channel      string      `json:"channel,omitempty"`
	User         string      `json:"user,omitempty"`
	Hostmask     string      `json:"hostmask,omitempty"`
	Message      string      `json:"message,omitempty"`
	Command      string      `json:"command,omitempty"`
	Reply        string      `json:"reply,omitempty"`
	ReplyMode    string      `json:"reply_mode,omitempty"`    // private|notice|channel
	Source       string      `json:"source,omitempty"`        // "master" vagy "slave-BotName"
	Data         interface{} `json:"data,omitempty"`          // ÚJ: Session adatok
	Action       string      `json:"action,omitempty"`        // ÚJ: Session műveletek
	DelaySeconds int         `json:"delay_seconds,omitempty"` // !cycle várakozás mp-ben
}

// SlaveBot - Slave bot fő struktúra
type SlaveBot struct {
	config         SlaveConfig
	ircClient      *YnMIrC.Client
	masterConn     net.Conn
	socketPath     string
	running        bool
	reconnecting   bool
	standalone     bool
	handlerMutex   sync.Mutex
	handlerRunning bool
	sessionMutex   sync.RWMutex
	sessions       map[string]*UserSession
	startTime      time.Time
	topicUpdater   *YnMCmd.TopicUpdaterPlugin
	// Master kapcsolat állapota: offline esetén silence + AWAY.
	masterOnline    atomic.Bool
	awaySet         atomic.Bool
	awayGrace       time.Duration
	sendRawOverride func(string) error // csak teszthez
	// Uptime heartbeat állapot (uptime.go).
	uptimeKeyPath  string // csak teszthez felülírható
	uptimeLastErr  string
	uptimeLoggedOK bool
	// Függő uptime nick bizonyítás (csak pending alatt).
	uptimeVerifyCode    string
	uptimeVerifyNick    string
	uptimeVerifyExpires time.Time
	uptimeVerifySent    time.Time
	slaveDB             *YnMDb.SlaveDB
	rescanMu            sync.Mutex
	rescanTimers        map[string]*time.Timer
	// Master offline alatt esedékessé vált automode scanek
	// (kulcs: kisbetűs csatorna); master visszatérésekor futnak.
	rescanPending    map[string]string
	ownModesOverride func(channel string) string // csak teszthez
}

// UserSession - Felhasználói session
type UserSession struct {
	Username  string                 `json:"username"`
	Hostmask  string                 `json:"hostmask"`
	LoggedIn  bool                   `json:"logged_in"`
	LoginTime time.Time              `json:"login_time"`
	LastSeen  time.Time              `json:"last_seen"`
	Data      map[string]interface{} `json:"data"` // Egyéb session adatok
}

// SessionRequest - Session kérés a master felé
type SessionRequest struct {
	Type     string      `json:"type"`
	Action   string      `json:"action"` // "get", "set", "delete", "check", "login"
	BotName  string      `json:"bot_name"`
	Hostmask string      `json:"hostmask"`
	Channel  string      `json:"channel,omitempty"`
	User     string      `json:"user,omitempty"`
	Data     interface{} `json:"data,omitempty"`
}

// SessionResponse - Session válasz a mastertől
type SessionResponse struct {
	Type     string       `json:"type"`
	Action   string       `json:"action"`
	BotName  string       `json:"bot_name"`
	Hostmask string       `json:"hostmask"`
	Success  bool         `json:"success"`
	Session  *UserSession `json:"session,omitempty"`
	Message  string       `json:"message,omitempty"`
}

// NewSlaveBot - Új slave bot létrehozása
func NewSlaveBot(config SlaveConfig, socketPath string) *SlaveBot {
	// ✅ Normalizálás AZONNAL a konstruktorban
	for i := range config.Channels {
		config.Channels[i].Name = strings.ToLower(config.Channels[i].Name)
	}

	config.TopicChannel = strings.TrimSpace(config.TopicChannel)
	config.ConsoleChannel = strings.TrimSpace(config.ConsoleChannel)
	if config.ConsoleChannel == "" {
		config.ConsoleChannel = config.TopicChannel
	}
	if config.TopicChannel == "" {
		config.TopicChannel = config.ConsoleChannel
	}

	return &SlaveBot{
		config:     config,
		socketPath: socketPath,
		running:    true,
		sessions:   make(map[string]*UserSession),
		startTime:  time.Now(),
		awayGrace:  10 * time.Second,
	}
}

// Helper functions for session management

// GetSession - Session lekérése lokális cache-ből
func (sb *SlaveBot) GetSession(hostmask string) *UserSession {
	sb.sessionMutex.RLock()
	defer sb.sessionMutex.RUnlock()

	if session, exists := sb.sessions[hostmask]; exists {
		return session
	}
	return nil
}

// SetSession - Session beállítása lokális cache-ben
func (sb *SlaveBot) SetSession(hostmask string, session *UserSession) {
	sb.sessionMutex.Lock()
	defer sb.sessionMutex.Unlock()

	sb.sessions[hostmask] = session
}

// DeleteSession - Session törlése lokális cache-ből
func (sb *SlaveBot) DeleteSession(hostmask string) {
	sb.sessionMutex.Lock()
	defer sb.sessionMutex.Unlock()

	delete(sb.sessions, hostmask)
}

// IsUserLoggedIn - Ellenőrzi, hogy a felhasználó be van-e jelentkezve
func (sb *SlaveBot) IsUserLoggedIn(hostmask string) bool {
	session := sb.GetSession(hostmask)
	return session != nil && session.LoggedIn
}

// UpdateLastSeen - Frissíti a session last_seen mezőjét
func (sb *SlaveBot) UpdateLastSeen(hostmask string) {
	session := sb.GetSession(hostmask)
	if session != nil {
		session.LastSeen = time.Now()
		sb.SetSession(hostmask, session)
	}
}
