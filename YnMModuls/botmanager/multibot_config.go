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

package botmanager

import (
	"encoding/json"
	"fmt"
	"git.ynm.hu/markus/YnM-Go/YnMDb"
	"regexp"
	"sort"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// ChannelConfig accepts both the legacy YAML form ("#Magyar") and the
// multi-bot object form with per-channel plugin/command switches.
type ChannelConfig struct {
	Name     string          `yaml:"name" json:"name"`
	Enabled  *bool           `yaml:"enabled,omitempty" json:"enabled,omitempty"`
	Key      string          `yaml:"key,omitempty" json:"key,omitempty"`
	Plugins  map[string]bool `yaml:"plugins,omitempty" json:"plugins,omitempty"`
	Commands map[string]bool `yaml:"commands,omitempty" json:"commands,omitempty"`
}

func (c *ChannelConfig) UnmarshalYAML(value *yaml.Node) error {
	if value.Kind == yaml.ScalarNode {
		c.Name = value.Value
		return nil
	}
	type plain ChannelConfig
	var p plain
	if err := value.Decode(&p); err != nil {
		return err
	}
	*c = ChannelConfig(p)
	return nil
}

func (c ChannelConfig) MarshalYAML() (interface{}, error) {
	if c.Enabled == nil && c.Key == "" && len(c.Plugins) == 0 && len(c.Commands) == 0 {
		return c.Name, nil
	}
	type plain ChannelConfig
	return plain(c), nil
}

func (c *ChannelConfig) UnmarshalJSON(data []byte) error {
	var name string
	if err := json.Unmarshal(data, &name); err == nil {
		c.Name = name
		return nil
	}
	type plain ChannelConfig
	var p plain
	if err := json.Unmarshal(data, &p); err != nil {
		return err
	}
	*c = ChannelConfig(p)
	return nil
}

func (c ChannelConfig) IsEnabled() bool { return c.Enabled == nil || *c.Enabled }

func boolPtr(v bool) *bool { return &v }

func (cfg SlaveConfig) IsEnabled() bool { return cfg.Enabled == nil || *cfg.Enabled }

// EffectiveConsoleChannel: console_channel, régi topic_channel fallbackkal.
func (cfg SlaveConfig) EffectiveConsoleChannel() string {
	if strings.TrimSpace(cfg.ConsoleChannel) != "" {
		return strings.TrimSpace(cfg.ConsoleChannel)
	}
	return strings.TrimSpace(cfg.TopicChannel)
}
func (cfg SlaveConfig) UseTLS() bool {
	if cfg.TLS != nil {
		return *cfg.TLS
	}
	return cfg.SSL
}
func (cfg SlaveConfig) RememberHostEnabled() bool {
	return cfg.RememberHost == nil || *cfg.RememberHost
}

// LoginBeforeJoinEnabled: alapból true (régi viselkedés nem törik).
func (cfg SlaveConfig) LoginBeforeJoinEnabled() bool {
	return cfg.LoginBeforeJoin == nil || *cfg.LoginBeforeJoin
}
func (cfg SlaveConfig) NetworkName(name string) string {
	if strings.TrimSpace(cfg.Network) != "" {
		return strings.TrimSpace(cfg.Network)
	}
	return name
}
func (cfg SlaveConfig) EnabledChannelNames() []string {
	var out []string
	for _, ch := range cfg.Channels {
		if ch.IsEnabled() && strings.TrimSpace(ch.Name) != "" {
			out = append(out, strings.TrimSpace(ch.Name))
		}
	}
	return out
}
func (cfg SlaveConfig) Channel(name string) (ChannelConfig, bool) {
	for _, ch := range cfg.Channels {
		if strings.EqualFold(strings.TrimSpace(ch.Name), strings.TrimSpace(name)) {
			return ch, true
		}
	}
	return ChannelConfig{}, false
}

var multiBotNameRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$`)

func validateSlaveConfig(name string, cfg SlaveConfig) error {
	if !multiBotNameRE.MatchString(name) {
		return fmt.Errorf("invalid bot name %q (letters, numbers, ._- only)", name)
	}
	if strings.TrimSpace(cfg.Server) == "" || strings.ContainsAny(cfg.Server, " \t\r\n/") {
		return fmt.Errorf("server is required and must be a hostname/IP")
	}
	if cfg.Port < 1 || cfg.Port > 65535 {
		return fmt.Errorf("port must be 1-65535")
	}
	for label, v := range map[string]string{"nickname": cfg.Nickname, "username": cfg.Username, "realname": cfg.Realname} {
		if strings.TrimSpace(v) == "" || strings.ContainsAny(v, "\r\n") {
			return fmt.Errorf("%s is required", label)
		}
	}
	if strings.ContainsAny(cfg.Nickname, " \t!@") || strings.ContainsAny(cfg.Username, " \t!@") {
		return fmt.Errorf("nickname/username cannot contain spaces, ! or @")
	}
	seen := map[string]bool{}
	for _, ch := range cfg.Channels {
		n := strings.TrimSpace(ch.Name)
		if len(n) < 2 || (n[0] != '#' && n[0] != '&') || strings.ContainsAny(n, " \t\r\n,") {
			return fmt.Errorf("invalid channel %q", ch.Name)
		}
		key := strings.ToLower(n)
		if seen[key] {
			return fmt.Errorf("duplicate channel %q", n)
		}
		seen[key] = true
		for k := range ch.Plugins {
			if !regexp.MustCompile(`^[A-Za-z0-9_.-]+$`).MatchString(k) {
				return fmt.Errorf("invalid plugin name %q", k)
			}
		}
		for k := range ch.Commands {
			if !regexp.MustCompile(`^[A-Za-z0-9_.-]+$`).MatchString(k) {
				return fmt.Errorf("invalid command name %q", k)
			}
		}
	}
	if cfg.TopicChannel != "" && !strings.HasPrefix(cfg.TopicChannel, "#") {
		return fmt.Errorf("topic_channel must start with #")
	}
	if cfg.EffectiveConsoleChannel() == "" {
		return fmt.Errorf("console csatorna kötelező: add meg a Console chan mezőt (pl. #YnM), enélkül a slave nem menthető és nem indul el")
	}
	if !strings.HasPrefix(cfg.EffectiveConsoleChannel(), "#") {
		return fmt.Errorf("console csatorna # jellel kell kezdődjön (pl. #YnM)")
	}
	for _, ch := range cfg.DailyQuoteChannels {
		n := strings.TrimSpace(ch)
		if len(n) < 2 || (n[0] != '#' && n[0] != '&') || strings.ContainsAny(n, " \t\r\n,") {
			return fmt.Errorf("invalid daily_quote_channels channel %q", ch)
		}
	}
	return nil
}

func normalizeSlaveConfig(cfg *SlaveConfig) {
	cfg.Server = strings.TrimSpace(cfg.Server)
	cfg.Network = strings.TrimSpace(cfg.Network)
	cfg.Nickname = strings.TrimSpace(cfg.Nickname)
	cfg.Username = strings.TrimSpace(cfg.Username)
	cfg.Realname = strings.TrimSpace(cfg.Realname)
	if cfg.Port == 0 {
		if cfg.UseTLS() {
			cfg.Port = 6697
		} else {
			cfg.Port = 6667
		}
	}
	// Keep ssl/tls in sync for older tooling.
	tls := cfg.UseTLS()
	cfg.SSL = tls
	cfg.TLS = boolPtr(tls)
	for i := range cfg.Channels {
		cfg.Channels[i].Name = strings.TrimSpace(cfg.Channels[i].Name)
		cfg.Channels[i].Plugins = normalizeSwitchMap(cfg.Channels[i].Plugins)
		cfg.Channels[i].Commands = normalizeSwitchMap(cfg.Channels[i].Commands)
	}
	cfg.ConsoleChannel = strings.TrimSpace(cfg.ConsoleChannel)
	cfg.TopicChannel = strings.TrimSpace(cfg.TopicChannel)
	if cfg.ConsoleChannel == "" {
		cfg.ConsoleChannel = cfg.TopicChannel
	}
	if cfg.TopicChannel == "" {
		cfg.TopicChannel = cfg.ConsoleChannel
	}
	cfg.Plugins = normalizeSwitchMap(cfg.Plugins)
	cfg.Commands = normalizeSwitchMap(cfg.Commands)
	if len(cfg.DailyQuoteChannels) > 0 {
		seen := map[string]bool{}
		out := cfg.DailyQuoteChannels[:0]
		for _, ch := range cfg.DailyQuoteChannels {
			ch = strings.TrimSpace(ch)
			if ch == "" || seen[strings.ToLower(ch)] {
				continue
			}
			seen[strings.ToLower(ch)] = true
			out = append(out, ch)
		}
		cfg.DailyQuoteChannels = out
	}
}

func normalizeSwitchMap(in map[string]bool) map[string]bool {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]bool, len(in))
	for k, v := range in {
		k = strings.ToLower(strings.TrimSpace(strings.TrimPrefix(k, "!")))
		if k != "" {
			out[k] = v
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// PublicSlaveConfig is the panel/API view. Secrets are never returned; only
// whether one is set. On update, an empty secret means "keep existing".
type PublicSlaveConfig struct {
	Name                string          `json:"name"`
	Enabled             bool            `json:"enabled"`
	AutoStart           bool            `json:"auto_start"`
	Network             string          `json:"network"`
	Server              string          `json:"server"`
	Port                int             `json:"port"`
	TLS                 bool            `json:"tls"`
	Nickname            string          `json:"nickname"`
	Username            string          `json:"username"`
	Realname            string          `json:"realname"`
	Channels            []ChannelConfig `json:"channels"`
	Plugins             map[string]bool `json:"plugins,omitempty"`
	Commands            map[string]bool `json:"commands,omitempty"`
	RememberHost        bool            `json:"remember_host"`
	LoginBeforeJoin     bool            `json:"login_before_join"`
	Language            string          `json:"language,omitempty"`
	TopicChannel        string          `json:"topic_channel,omitempty"`
	ConsoleChannel      string          `json:"console_channel,omitempty"`
	TopicUpdateInterval string          `json:"topic_update_interval,omitempty"`
	DailyQuoteChannels  []string        `json:"daily_quote_channels,omitempty"`
	HasServerPassword   bool            `json:"has_server_password"`
	SASLUser            string          `json:"sasl_user,omitempty"`
	HasSASLPassword     bool            `json:"has_sasl_password"`
	NickServBot         string          `json:"nickserv_bot,omitempty"`
	NickServNick        string          `json:"nickserv_nick,omitempty"`
	HasNickServPassword bool            `json:"has_nickserv_password"`
	UndernetUser        string          `json:"undernet_user,omitempty"`
	HasUndernetPassword bool            `json:"has_undernet_password"`
	UndernetModes       string          `json:"undernet_modes,omitempty"`
	Status              string          `json:"status"`
	IRCConnected        bool            `json:"irc_connected"`
	PID                 int             `json:"pid,omitempty"`
	SocketConnected     bool            `json:"socket_connected"`
	StartedAt           string          `json:"started_at,omitempty"`
	DBSize              int64           `json:"db_size,omitempty"`
	DBChannels          int             `json:"db_channels,omitempty"`
	DBRights            int             `json:"db_rights,omitempty"`
}

// derivedSlaveStatus: real online only with fresh socket + IRC registration.
func derivedSlaveStatus(slave *ManagedSlave) string {
	if slave == nil || slave.Conn == nil {
		return "offline"
	}
	if !slave.LastSeen.IsZero() && time.Since(slave.LastSeen) > 3*time.Minute {
		return "offline"
	}
	if !slave.IRCConnected {
		return "irc_offline"
	}
	return "running"
}

func (bm *BotManagerPlugin) publicConfig(name string, cfg SlaveConfig) PublicSlaveConfig {
	p := PublicSlaveConfig{
		Name: name, Enabled: cfg.IsEnabled(), AutoStart: cfg.AutoStart,
		Network: cfg.NetworkName(name), Server: cfg.Server, Port: cfg.Port, TLS: cfg.UseTLS(),
		Nickname: cfg.Nickname, Username: cfg.Username, Realname: cfg.Realname,
		Channels: cfg.Channels, Plugins: cfg.Plugins, Commands: cfg.Commands,
		RememberHost: cfg.RememberHostEnabled(), LoginBeforeJoin: cfg.LoginBeforeJoinEnabled(), Language: cfg.Language,
		TopicChannel: cfg.TopicChannel, ConsoleChannel: cfg.EffectiveConsoleChannel(), TopicUpdateInterval: cfg.TopicUpdateInterval,
		DailyQuoteChannels: cfg.DailyQuoteChannels,
		HasServerPassword:  cfg.ServerPassword != "", SASLUser: cfg.SASLUser,
		HasSASLPassword: cfg.SASLPass != "", NickServBot: cfg.NickServBot, NickServNick: cfg.NickServNick,
		HasNickServPassword: cfg.NickServPass != "", UndernetUser: cfg.UndernetUser,
		HasUndernetPassword: cfg.UndernetPass != "", UndernetModes: cfg.UndernetModes,
		Status: "offline",
	}
	// Channel keys are secrets too.
	if len(p.Channels) > 0 {
		channels := make([]ChannelConfig, len(p.Channels))
		copy(channels, p.Channels)
		for i := range channels {
			if channels[i].Key != "" {
				channels[i].Key = "********"
			}
		}
		p.Channels = channels
	}
	bm.mutex.RLock()
	if slave, ok := bm.slaves[name]; ok && slave != nil {
		p.Status = derivedSlaveStatus(slave)
		p.IRCConnected = slave.IRCConnected
		p.PID = slave.PID
		p.SocketConnected = slave.Conn != nil
		if !slave.StartedAt.IsZero() {
			p.StartedAt = slave.StartedAt.Format("2006-01-02T15:04:05Z07:00")
		}
	}
	bm.mutex.RUnlock()
	info := YnMDb.SlaveDBInfoFor(bm.dataDir, name)
	p.DBSize, p.DBChannels, p.DBRights = info.Size, len(info.Channels), info.Rights
	return p
}

func (bm *BotManagerPlugin) publicConfigs() []PublicSlaveConfig {
	bm.mutex.RLock()
	names := make([]string, 0, len(bm.config.Slaves))
	for name := range bm.config.Slaves {
		names = append(names, name)
	}
	sort.Strings(names)
	cfgs := make(map[string]SlaveConfig, len(names))
	for _, name := range names {
		cfgs[name] = bm.config.Slaves[name]
	}
	bm.mutex.RUnlock()
	out := make([]PublicSlaveConfig, 0, len(names))
	for _, name := range names {
		out = append(out, bm.publicConfig(name, cfgs[name]))
	}
	return out
}

func preserveSecrets(newCfg *SlaveConfig, old SlaveConfig) {
	if newCfg.ServerPassword == "" {
		newCfg.ServerPassword = old.ServerPassword
	}
	if newCfg.SASLPass == "" {
		newCfg.SASLPass = old.SASLPass
	}
	if newCfg.NickServPass == "" {
		newCfg.NickServPass = old.NickServPass
	}
	if newCfg.UndernetPass == "" {
		newCfg.UndernetPass = old.UndernetPass
	}
	oldKeys := map[string]string{}
	for _, ch := range old.Channels {
		oldKeys[strings.ToLower(ch.Name)] = ch.Key
	}
	for i := range newCfg.Channels {
		if newCfg.Channels[i].Key == "" || newCfg.Channels[i].Key == "********" {
			newCfg.Channels[i].Key = oldKeys[strings.ToLower(newCfg.Channels[i].Name)]
		}
	}
}
