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
	"strings"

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

	// GroupChannels maps WhatsApp group JID -> IRC channel.
	GroupChannels map[string]string `yaml:"group_channels"`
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

	Transcribe TranscribeConfig `yaml:"transcribe"`

	DebugBridge bool `yaml:"debug_bridge"`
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
	if len(cfg.GroupChannels) == 0 {
		return nil, fmt.Errorf("whatsapp config: group_channels is empty")
	}
	for jid, ch := range cfg.GroupChannels {
		if strings.Contains(jid, "CHANGE_ME") || strings.Contains(ch, "CHANGE_ME") {
			return nil, fmt.Errorf("whatsapp config: placeholder value left in group_channels")
		}
		if !strings.HasPrefix(ch, "#") {
			return nil, fmt.Errorf("whatsapp config: channel %q must start with #", ch)
		}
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

// groupJIDForChannel returns the WhatsApp group JID mapped to a channel.
func (c *Config) groupJIDForChannel(channel string) (string, bool) {
	for jid, ch := range c.GroupChannels {
		if strings.EqualFold(ch, channel) {
			return jid, true
		}
	}
	return "", false
}

// isMappedChannel reports whether an IRC channel has a WhatsApp group.
func (c *Config) isMappedChannel(channel string) bool {
	_, ok := c.groupJIDForChannel(channel)
	return ok
}
