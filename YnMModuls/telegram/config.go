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

// Telegram module configuration (Márkus, 2026-12-31).
//
// PRIVACY: the live config (YnMConfig/telegram.yaml) contains the
// BotFather token and Telegram user/chat IDs. It is private:
// gitignored, mode 0600, never committed, never logged, and the
// token is never returned by the panel/API (write-only). Only
// YnMConfig/example-telegram.yaml (placeholders) is in the repo.

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

// DefaultConfigPath is the private live config location.
const DefaultConfigPath = "YnMConfig/telegram.yaml"

// Relay directions for a Telegram group <-> IRC room pair. The
// direction governs human chat only; the bot's own messages show
// on both sides regardless (same rule as WhatsApp).
const (
	RelayBoth          = "both"
	RelayTelegramToIRC = "telegram_to_irc"
	RelayIRCToTelegram = "irc_to_telegram"
	RelayNone          = "none"
)

// RelayMapping pairs one Telegram group chat with one IRC channel.
type RelayMapping struct {
	TelegramChatID int64 `yaml:"telegram_chat_id,omitempty" json:"telegram_chat_id,omitempty"`
	// TelegramChat is a public @username target (news channel
	// @ynm_go) usable before its numeric ID is known. Bot API
	// sendMessage accepts @username; incoming channel_post is
	// matched by chat username.
	TelegramChat string `yaml:"telegram_chat,omitempty" json:"telegram_chat,omitempty"`
	IRCChannel   string `yaml:"irc_channel" json:"irc_channel"`
	Direction    string `yaml:"direction" json:"direction"`
	// Kind: "group" (conversation relay, default) or "channel"
	// (news: bot posts + admin channel_post -> IRC; ordinary IRC
	// chat is NOT posted to the news channel).
	Kind string `yaml:"kind,omitempty" json:"kind,omitempty"`
}

// Target is the Bot API chat_id value (numeric ID or @username).
func (m RelayMapping) Target() interface{} {
	if m.TelegramChatID != 0 {
		return m.TelegramChatID
	}
	return m.TelegramChat
}

// TargetKey is a stable dedupe/config key for the target.
func (m RelayMapping) TargetKey() string {
	if m.TelegramChatID != 0 {
		return fmt.Sprintf("id:%d", m.TelegramChatID)
	}
	return "user:" + strings.ToLower(strings.TrimPrefix(m.TelegramChat, "@"))
}

func (m RelayMapping) IsChannel() bool { return m.Kind == "channel" }

// UserIdentity maps a Telegram user ID to a central YnM account.
// Hostmask is optional: when empty a synthetic
// nick!telegram@<id>.telegram hostmask is linked to the account in
// the user DB, so the existing role checks apply unchanged.
type UserIdentity struct {
	TelegramID int64  `yaml:"telegram_id" json:"telegram_id"`
	Nick       string `yaml:"nick" json:"nick"`
	Account    string `yaml:"account" json:"account"`
	Hostmask   string `yaml:"hostmask,omitempty" json:"hostmask,omitempty"`
}

// Config is the private Telegram module configuration.
type Config struct {
	Enabled  bool   `yaml:"enabled"`
	BotToken string `yaml:"bot_token"`
	// OwnerUserID is Márkus's numeric Telegram user ID (panel).
	// Messages from this ID resolve to OwnerNick's account.
	OwnerUserID   int64          `yaml:"owner_user_id"`
	OwnerNick     string         `yaml:"owner_nick"`
	OwnerHostmask string         `yaml:"owner_hostmask,omitempty"`
	Users         []UserIdentity `yaml:"users,omitempty"`
	Relay         []RelayMapping `yaml:"relay,omitempty"`
	// PollTimeoutSec is the getUpdates long-poll timeout.
	PollTimeoutSec int `yaml:"poll_timeout_sec,omitempty"`
	// APIDebugBaseURL overrides https://api.telegram.org in tests.
	APIBaseURL string `yaml:"-"`
}

var botTokenRe = regexp.MustCompile(`^\d{5,}:[A-Za-z0-9_-]{30,}$`)
var telegramUsernameRe = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]{4,31}$`)

// ValidBotToken reports whether s looks like a BotFather token.
func ValidBotToken(s string) bool { return botTokenRe.MatchString(strings.TrimSpace(s)) }

// Normalize fills defaults and validates. It never echoes the token.
func (c *Config) Normalize() error {
	c.BotToken = strings.TrimSpace(c.BotToken)
	if c.BotToken != "" && !ValidBotToken(c.BotToken) {
		return fmt.Errorf("telegram config: bot_token formátuma érvénytelen")
	}
	if c.OwnerNick == "" {
		c.OwnerNick = "Markus"
	}
	if c.PollTimeoutSec <= 0 || c.PollTimeoutSec > 50 {
		c.PollTimeoutSec = 25
	}
	seenChat := map[string]bool{}
	for i := range c.Relay {
		m := &c.Relay[i]
		m.IRCChannel = strings.TrimSpace(m.IRCChannel)
		m.TelegramChat = strings.TrimSpace(m.TelegramChat)
		if m.TelegramChat != "" {
			name := strings.TrimPrefix(m.TelegramChat, "@")
			if !telegramUsernameRe.MatchString(name) {
				return fmt.Errorf("telegram config: relay telegram_chat @username érvénytelen")
			}
			m.TelegramChat = "@" + strings.ToLower(name)
		}
		if m.TelegramChatID == 0 && m.TelegramChat == "" {
			return fmt.Errorf("telegram config: relay telegram_chat_id vagy telegram_chat (@username) kell")
		}
		if seenChat[m.TargetKey()] {
			return fmt.Errorf("telegram config: relay cél duplikált")
		}
		seenChat[m.TargetKey()] = true
		switch strings.ToLower(strings.TrimSpace(m.Kind)) {
		case "", "group":
			m.Kind = "group"
		case "channel":
			m.Kind = "channel"
		default:
			return fmt.Errorf("telegram config: relay kind érvénytelen: %q", m.Kind)
		}
		if !strings.HasPrefix(m.IRCChannel, "#") && !strings.HasPrefix(m.IRCChannel, "&") {
			return fmt.Errorf("telegram config: relay irc_channel %q nem csatorna", m.IRCChannel)
		}
		if strings.ContainsAny(m.IRCChannel, " ,\x00") {
			return fmt.Errorf("telegram config: relay irc_channel érvénytelen")
		}
		switch strings.ToLower(strings.TrimSpace(m.Direction)) {
		case "", RelayBoth:
			m.Direction = RelayBoth
		case RelayTelegramToIRC, RelayIRCToTelegram, RelayNone:
			m.Direction = strings.ToLower(strings.TrimSpace(m.Direction))
		default:
			return fmt.Errorf("telegram config: relay direction érvénytelen: %q", m.Direction)
		}
	}
	seenUser := map[int64]bool{}
	for i := range c.Users {
		u := &c.Users[i]
		u.Nick = strings.TrimSpace(u.Nick)
		u.Account = strings.TrimSpace(u.Account)
		if u.TelegramID == 0 || u.Nick == "" {
			return fmt.Errorf("telegram config: users telegram_id és nick kötelező")
		}
		if seenUser[u.TelegramID] {
			return fmt.Errorf("telegram config: users telegram_id duplikált")
		}
		seenUser[u.TelegramID] = true
		if u.Account == "" {
			u.Account = u.Nick
		}
	}
	return nil
}

// LoadConfig reads the private config. A missing file is not an
// error: it returns a disabled default so the panel can create it
// on first save. An existing file must be 0600 (token inside).
func LoadConfig(path string) (*Config, error) {
	if path == "" {
		path = DefaultConfigPath
	}
	info, err := os.Stat(path)
	if err != nil {
		if os.IsNotExist(err) {
			cfg := &Config{}
			_ = cfg.Normalize()
			return cfg, nil
		}
		return nil, fmt.Errorf("telegram config: %w", err)
	}
	if perm := info.Mode().Perm(); perm&0o077 != 0 {
		return nil, fmt.Errorf("telegram config %s is %o, must be 0600 (private: bot token)", path, perm)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("telegram config: %w", err)
	}
	var cfg Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("telegram config parse: %w", err)
	}
	if err := cfg.Normalize(); err != nil {
		return nil, err
	}
	return &cfg, nil
}

// SaveConfig writes the config atomically with mode 0600.
func SaveConfig(path string, cfg *Config) error {
	if path == "" {
		path = DefaultConfigPath
	}
	if err := cfg.Normalize(); err != nil {
		return err
	}
	data, err := yaml.Marshal(cfg)
	if err != nil {
		return fmt.Errorf("telegram config marshal: %w", err)
	}
	header := "# YnM-Go Telegram privát config — token van benne, 0600, gitbe SOHA.\n"
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".telegram-*.yaml")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.WriteString(header + string(data)); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	return os.Chmod(path, 0o600)
}

// MappingForChat returns the relay mapping for a Telegram chat,
// matched by numeric ID and/or public @username.
func (c *Config) MappingForChat(chatID int64, username ...string) (RelayMapping, bool) {
	user := ""
	if len(username) > 0 {
		user = "@" + strings.ToLower(strings.TrimPrefix(strings.TrimSpace(username[0]), "@"))
	}
	for _, m := range c.Relay {
		if chatID != 0 && m.TelegramChatID == chatID {
			return m, true
		}
		if user != "@" && m.TelegramChat != "" && strings.EqualFold(m.TelegramChat, user) {
			return m, true
		}
	}
	return RelayMapping{}, false
}

// MappingsForChannel returns relay mappings for an IRC channel.
func (c *Config) MappingsForChannel(channel string) []RelayMapping {
	var out []RelayMapping
	for _, m := range c.Relay {
		if strings.EqualFold(m.IRCChannel, channel) {
			out = append(out, m)
		}
	}
	return out
}

// IdentityFor resolves a Telegram user ID to nick/account/hostmask.
// Owner first, then the panel user list; unknown users get a plain
// Telegram nick with no account (visitor level).
func (c *Config) IdentityFor(userID int64, displayName string) (nick, account, hostmask string) {
	if c.OwnerUserID != 0 && userID == c.OwnerUserID {
		nick = c.OwnerNick
		account = c.OwnerNick
		hostmask = c.OwnerHostmask
		if hostmask == "" {
			hostmask = syntheticHostmask(nick, userID)
		}
		return nick, account, hostmask
	}
	for _, u := range c.Users {
		if u.TelegramID == userID {
			hostmask = u.Hostmask
			if hostmask == "" {
				hostmask = syntheticHostmask(u.Nick, userID)
			}
			return u.Nick, u.Account, hostmask
		}
	}
	nick = sanitizeNick(displayName)
	if nick == "" {
		nick = "Telegram"
	}
	return nick, "", syntheticHostmask(nick, userID)
}

func syntheticHostmask(nick string, userID int64) string {
	return fmt.Sprintf("%s!telegram@%d.telegram", nick, userID)
}

func sanitizeNick(s string) string {
	s = strings.TrimSpace(s)
	var b strings.Builder
	for _, r := range s {
		if r == ' ' || r == '!' || r == '@' || r == ':' || r == '#' || r == ',' {
			continue
		}
		b.WriteRune(r)
		if b.Len() >= 24 {
			break
		}
	}
	return b.String()
}
