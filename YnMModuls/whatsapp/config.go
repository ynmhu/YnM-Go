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

package whatsapp

// WhatsApp module configuration.
//
// PRIVACY: the live config (YnMConfig/whatsapp.yaml) contains phone
// numbers, WhatsApp group JIDs and identity mappings. It is private:
// gitignored, mode 0600, never committed, never logged. Only
// YnMConfig/example-whatsapp.yaml (placeholders) is in the repo.

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// Identity maps a WhatsApp phone number to a central YnM account.
// Hostmask is the account's known IRC hostmask (*!*@host) so the
// existing role checks (owner/admin/mod/vip) apply unchanged.
type Identity struct {
	Account  string `yaml:"account"`
	Nick     string `yaml:"nick"`
	Hostmask string `yaml:"hostmask"`
}

// JoinRequestConfig controls WhatsApp group join-request screening:
// pending requests get one private HU/RO/EN question, answers are
// stored privately and an admin/owner decides with !join.
type JoinRequestConfig struct {
	// Enabled defaults to true when omitted.
	Enabled *bool `yaml:"enabled"`
	// PollSeconds between pending-request checks (default 45).
	PollSeconds int `yaml:"poll_seconds"`
	// ExpiryHours before an unanswered question expires (default 24).
	ExpiryHours int `yaml:"expiry_hours"`
	// DBPath is the private join-request store (0600).
	DBPath string `yaml:"db_path"`
}

type TranscribeConfig struct {
	Enabled      bool   `yaml:"enabled"`
	BotURL       string `yaml:"bot_url"`
	SharedSecret string `yaml:"shared_secret"`
	MaxSeconds   int    `yaml:"max_seconds"`
	MaxBytes     int64  `yaml:"max_bytes"`
}

type Config struct {
	// Session database (whatsmeow sqlstore) and sent-message store.
	// Both private, mode 0600, in a 0700 directory.
	DatabasePath string `yaml:"database_path"`
	SentDBPath   string `yaml:"sent_db_path"`
	// YnMAccountDBPath is the second ("YnM") account session store
	// (private 0600). Empty = ynm-account.db next to DatabasePath.
	YnMAccountDBPath string `yaml:"ynm_account_db_path"`

	// GroupChannels maps WhatsApp group JID -> IRC channel.
	GroupChannels map[string]string `yaml:"group_channels"`
	// GroupRelayDirections maps WhatsApp group JID -> relay
	// direction for that pair: both (default), whatsapp_to_irc,
	// irc_to_whatsapp or none. Private like the mapping itself.
	GroupRelayDirections map[string]string `yaml:"group_relay_directions"`
	// Contacts maps phone number -> display nick.
	Contacts map[string]string `yaml:"contacts"`
	// Identities maps phone number -> YnM account identity.
	Identities map[string]Identity `yaml:"identities"`
	// NickToJID maps IRC nick -> WhatsApp JID (mention conversion).
	NickToJID map[string]string `yaml:"nick_to_jid"`

	Admins struct {
		IRC      []string `yaml:"irc"`
		WhatsApp []string `yaml:"whatsapp"`
	} `yaml:"admins"`

	Features struct {
		URLPreviews  bool  `yaml:"url_previews"`
		SenderPrefix *bool `yaml:"sender_prefix"`
		Reactions    bool  `yaml:"reactions"`
		// RelayCommands: WhatsApp !commands run through the bot's
		// normal command dispatch (same permissions as IRC).
		RelayCommands bool `yaml:"relay_commands"`
	} `yaml:"features"`

	Security struct {
		ValidateMentions bool `yaml:"validate_mentions"`
		RateLimit        int  `yaml:"rate_limit"` // msgs/min/sender, 0 = off
	} `yaml:"security"`

	JoinRequests JoinRequestConfig `yaml:"join_requests"`

	Transcribe TranscribeConfig `yaml:"transcribe"`

	DebugBridge bool `yaml:"debug_bridge"`

	// Puppets: per-user IRC puppet clients, own-server allowlist only.
	Puppets PuppetConfig `yaml:"puppets"`
}

// DefaultConfigPath is the private live config location.
const DefaultConfigPath = "YnMConfig/whatsapp.yaml"

// LoadConfig reads and validates the private WhatsApp config.
// It refuses world/group-readable files: phone numbers and group IDs
// must never be exposed.
func LoadConfig(path string) (*Config, error) {
	if path == "" {
		path = DefaultConfigPath
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("whatsapp config: %w", err)
	}
	if perm := info.Mode().Perm(); perm&0o077 != 0 {
		return nil, fmt.Errorf("whatsapp config %s is %o, must be 0600 (private: phone numbers/group IDs)", path, perm)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("whatsapp config: %w", err)
	}
	var cfg Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("whatsapp config parse: %w", err)
	}
	if cfg.DatabasePath == "" {
		cfg.DatabasePath = "data/whatsapp/whatsapp.db"
	}
	if cfg.SentDBPath == "" {
		cfg.SentDBPath = filepath.Join(filepath.Dir(cfg.DatabasePath), "sent_messages.db")
	}
	if cfg.JoinRequests.DBPath == "" {
		cfg.JoinRequests.DBPath = filepath.Join(filepath.Dir(cfg.DatabasePath), "join_requests.db")
	}
	if len(cfg.GroupChannels) == 0 {
		return nil, fmt.Errorf("whatsapp config: group_channels is empty")
	}
	for jid, ch := range cfg.GroupChannels {
		if strings.Contains(jid, "CHANGE_ME") || strings.Contains(ch, "CHANGE_ME") {
			return nil, fmt.Errorf("whatsapp config: placeholder value left in group_channels")
		}
		if !strings.HasPrefix(ch, "#") && !strings.HasPrefix(ch, "&") {
			return nil, fmt.Errorf("whatsapp config: channel %q must start with #", ch)
		}
	}
	if cfg.GroupRelayDirections == nil {
		cfg.GroupRelayDirections = map[string]string{}
	}
	for jid, direction := range cfg.GroupRelayDirections {
		if !strings.HasSuffix(jid, "@g.us") {
			return nil, fmt.Errorf("whatsapp config: group_relay_directions key must be a group JID")
		}
		normalized, ok := normalizeRelayDirection(direction)
		if !ok || strings.TrimSpace(direction) == "" {
			return nil, fmt.Errorf("whatsapp config: invalid relay direction %q", direction)
		}
		cfg.GroupRelayDirections[jid] = normalized
	}
	if cfg.Contacts == nil {
		cfg.Contacts = map[string]string{}
	}
	if cfg.Identities == nil {
		cfg.Identities = map[string]Identity{}
	}
	if cfg.NickToJID == nil {
		cfg.NickToJID = map[string]string{}
	}
	return &cfg, nil
}

// PhoneForNick reverse-looks-up the WhatsApp phone number mapped to
// a YnM account/nick in the private config: identity mapping first
// (account or nick), then contacts, then nick_to_jid. The result is
// private data — callers must gate it (owner/admin only) and never
// log it.
func (c *Config) PhoneForNick(nick string) (string, bool) {
	nick = strings.TrimSpace(nick)
	if nick == "" {
		return "", false
	}
	phones := make([]string, 0, len(c.Identities))
	for phone := range c.Identities {
		phones = append(phones, phone)
	}
	sort.Strings(phones)
	for _, phone := range phones {
		id := c.Identities[phone]
		if strings.EqualFold(id.Account, nick) || strings.EqualFold(id.Nick, nick) {
			return phone, true
		}
	}
	phones = phones[:0]
	for phone := range c.Contacts {
		phones = append(phones, phone)
	}
	sort.Strings(phones)
	for _, phone := range phones {
		if strings.EqualFold(c.Contacts[phone], nick) {
			return phone, true
		}
	}
	for mappedNick, jid := range c.NickToJID {
		if strings.EqualFold(mappedNick, nick) {
			if phone := extractPhoneNumber(jid); phone != "" {
				return phone, true
			}
		}
	}
	return "", false
}

// LookupPhoneForNick loads the private WhatsApp config and returns
// the phone number mapped to nick, if any. A missing/unreadable
// config simply means "no mapping" — never an error to show users.
func LookupPhoneForNick(path, nick string) (string, bool) {
	cfg, err := LoadConfig(path)
	if err != nil {
		return "", false
	}
	return cfg.PhoneForNick(nick)
}

func (c *Config) senderPrefix() bool {
	if c.Features.SenderPrefix == nil {
		return true
	}
	return *c.Features.SenderPrefix
}

// channelForGroupJID returns the IRC channel mapped to a WhatsApp group.
func (c *Config) channelForGroupJID(jid string) (string, bool) {
	ch, ok := c.GroupChannels[jid]
	return ch, ok
}

// groupJIDForChannel returns the first (sorted) WhatsApp group JID
// mapped to a channel; relay fan-out uses groupJIDsForChannel.
func (c *Config) groupJIDForChannel(channel string) (string, bool) {
	jids := c.groupJIDsForChannel(channel)
	if len(jids) == 0 {
		return "", false
	}
	return jids[0], true
}

// isMappedChannel reports whether an IRC channel has a WhatsApp group.
func (c *Config) isMappedChannel(channel string) bool {
	_, ok := c.groupJIDForChannel(channel)
	return ok
}

// joinRequestsEnabled defaults to true: screening is on unless the
// private config explicitly disables it.
func (c *Config) joinRequestsEnabled() bool {
	return c.JoinRequests.Enabled == nil || *c.JoinRequests.Enabled
}

func (c *Config) joinPollInterval() time.Duration {
	seconds := c.JoinRequests.PollSeconds
	if seconds <= 0 {
		seconds = 45
	}
	if seconds < 15 {
		seconds = 15
	}
	if seconds > 600 {
		seconds = 600
	}
	return time.Duration(seconds) * time.Second
}

func (c *Config) joinExpiry() time.Duration {
	hours := c.JoinRequests.ExpiryHours
	if hours <= 0 {
		hours = 24
	}
	if hours > 168 {
		hours = 168
	}
	return time.Duration(hours) * time.Hour
}
