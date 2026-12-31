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
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"git.ynm.hu/markus/YnM-Go/YnMDb"
	"gopkg.in/yaml.v3"
)

// The slaves.yaml file stays the source of truth. CRUD edits the YAML node
// tree so unrelated sections/comments survive, then atomically replaces the
// file with 0600 permissions (it may contain IRC service passwords).

func (bm *BotManagerPlugin) reloadConfigLocked() error {
	cfg, err := loadSlavesConfig(bm.configPath)
	if err != nil {
		return err
	}
	bm.config = cfg
	if cfg.Socket.Path != "" {
		bm.socketPath = cfg.Socket.Path
	}
	if cfg.StateFile != "" {
		bm.stateFile = cfg.StateFile
	}
	return nil
}

func yamlMapValue(m *yaml.Node, key string) *yaml.Node {
	if m == nil || m.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return m.Content[i+1]
		}
	}
	return nil
}

func yamlSetMapValue(m *yaml.Node, key string, value *yaml.Node) {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			m.Content[i+1] = value
			return
		}
	}
	m.Content = append(m.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}, value)
}

func yamlDeleteMapValue(m *yaml.Node, key string) bool {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			m.Content = append(m.Content[:i], m.Content[i+2:]...)
			return true
		}
	}
	return false
}

func (bm *BotManagerPlugin) writeSlaveConfig(name string, cfg *SlaveConfig) error {
	data, err := os.ReadFile(bm.configPath)
	if err != nil {
		return err
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return err
	}
	if len(doc.Content) == 0 {
		doc.Content = append(doc.Content, &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"})
	}
	root := doc.Content[0]
	if root.Kind != yaml.MappingNode {
		return fmt.Errorf("slaves.yaml root must be a mapping")
	}
	slaves := yamlMapValue(root, "slaves")
	if slaves == nil {
		slaves = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		yamlSetMapValue(root, "slaves", slaves)
	}
	if slaves.Kind != yaml.MappingNode {
		return fmt.Errorf("slaves must be a mapping")
	}
	if cfg == nil {
		if !yamlDeleteMapValue(slaves, name) {
			return fmt.Errorf("bot not found")
		}
	} else {
		var node yaml.Node
		if err := node.Encode(*cfg); err != nil {
			return err
		}
		yamlSetMapValue(slaves, name, &node)
	}
	out, err := yaml.Marshal(&doc)
	if err != nil {
		return err
	}
	// Validate the exact bytes before replacing the live file.
	var check SlavesConfig
	if err := yaml.Unmarshal(out, &check); err != nil {
		return fmt.Errorf("generated YAML invalid: %w", err)
	}
	for n, c := range check.Slaves {
		normalizeSlaveConfig(&c)
		if err := validateSlaveConfig(n, c); err != nil {
			return fmt.Errorf("%s: %w", n, err)
		}
	}
	dir := filepath.Dir(bm.configPath)
	tmp, err := os.CreateTemp(dir, ".slaves-*.yaml")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(out); err != nil {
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
	// One rolling backup, also private because YAML can hold passwords.
	_ = os.WriteFile(bm.configPath+".bak-multibot", data, 0600)
	if err := os.Rename(tmpName, bm.configPath); err != nil {
		return err
	}
	return os.Chmod(bm.configPath, 0600)
}

func (bm *BotManagerPlugin) upsertBot(name string, cfg SlaveConfig, createOnly bool) (PublicSlaveConfig, error) {
	pub, _, err := bm.upsertBotWithSummary(name, cfg, createOnly)
	return pub, err
}

func (bm *BotManagerPlugin) upsertBotWithSummary(name string, cfg SlaveConfig, createOnly bool) (PublicSlaveConfig, SlaveEditSummary, error) {
	name = strings.TrimSpace(name)
	normalizeSlaveConfig(&cfg)
	if err := validateSlaveConfig(name, cfg); err != nil {
		return PublicSlaveConfig{}, SlaveEditSummary{}, err
	}
	if err := bm.slaveChannelConflictError(name, cfg); err != nil {
		return PublicSlaveConfig{}, SlaveEditSummary{}, err
	}
	bm.mutex.Lock()
	defer bm.mutex.Unlock()
	old, exists := bm.config.Slaves[name]
	if createOnly && exists {
		return PublicSlaveConfig{}, SlaveEditSummary{}, fmt.Errorf("bot already exists")
	}
	if exists {
		preserveSecrets(&cfg, old)
	}
	if err := bm.writeSlaveConfig(name, &cfg); err != nil {
		return PublicSlaveConfig{}, SlaveEditSummary{}, err
	}
	if err := bm.reloadConfigLocked(); err != nil {
		return PublicSlaveConfig{}, SlaveEditSummary{}, err
	}
	if slave, ok := bm.slaves[name]; ok && slave != nil {
		slave.Config = bm.config.Slaves[name]
	}
	cfgCopy := bm.config.Slaves[name]
	summary := diffSlaveEdit(old, cfgCopy, exists)
	slave, running := bm.slaves[name]
	summary.Running = running && slave != nil && slave.Conn != nil
	bm.mutex.Unlock()
	bm.syncSlaveDB(name, cfgCopy)
	// Csatorna/console online szinkron futó slave-nél, restart nélkül:
	// új/engedélyezett csatorna join, törölt/letiltott part, console védve.
	if exists {
		plan := planChannelSync(old, cfgCopy)
		if summary.Running {
			joins := make([]map[string]interface{}, 0, len(plan.Joins))
			for _, join := range plan.Joins {
				joins = append(joins, map[string]interface{}{"name": join.Name, "key": join.Key})
			}
			rejoins := make([]map[string]interface{}, 0, len(plan.Rejoins))
			for _, join := range plan.Rejoins {
				rejoins = append(rejoins, map[string]interface{}{"name": join.Name, "key": join.Key})
			}
			channels := make([]map[string]interface{}, 0, len(cfgCopy.Channels))
			for _, ch := range cfgCopy.Channels {
				if ch.IsEnabled() {
					channels = append(channels, map[string]interface{}{"name": ch.Name, "key": ch.Key})
				}
			}
			err := bm.sendCommandToSlaveErr(name, map[string]interface{}{
				"type": "command", "action": "sync_channels", "bot_name": name,
				"channel": cfgCopy.EffectiveConsoleChannel(),
				"data": map[string]interface{}{
					"console":  cfgCopy.EffectiveConsoleChannel(),
					"channels": channels, "joins": joins, "parts": plan.Parts, "rejoins": rejoins,
				},
			})
			if err != nil {
				summary.Warning = "mentve, de futó slave-nek nem ment át a csatorna-szinkron: " + err.Error()
			} else {
				summary.Applied = true
				log.Printf("📟 Csatorna-szinkron küldve slave-nek: %s join=%v part=%v console=%s", name, summary.Joined, summary.Parted, cfgCopy.EffectiveConsoleChannel())
			}
		} else if len(summary.Joined) > 0 || len(summary.Parted) > 0 || old.EffectiveConsoleChannel() != cfgCopy.EffectiveConsoleChannel() {
			summary.Warning = "mentve; slave nem fut, csatorna-változás induláskor lép érvénybe"
		}
	}
	bm.debugSlaveEdit(name, cfgCopy, summary)
	bm.mutex.Lock()
	return bm.publicConfigLocked(name, bm.config.Slaves[name]), summary, nil
}

func (bm *BotManagerPlugin) deleteBot(name string) error {
	// Futó slave előbb leáll, utána config + saját DB törlődik.
	bm.mutex.RLock()
	slave, running := bm.slaves[name]
	_, exists := bm.config.Slaves[name]
	bm.mutex.RUnlock()
	if !exists {
		return fmt.Errorf("bot not found")
	}
	if running && slave != nil && slave.Status == "running" {
		_ = bm.stopSlaveAsync(name)
	}
	bm.mutex.Lock()
	if err := bm.writeSlaveConfig(name, nil); err != nil {
		bm.mutex.Unlock()
		return err
	}
	err := bm.reloadConfigLocked()
	delete(bm.slaves, name)
	bm.mutex.Unlock()
	if err != nil {
		return err
	}
	// A bot minden adata törlődik a saját adatbázisával együtt.
	return YnMDb.DeleteSlaveDB(bm.dataDir, name)
}

// publicConfigLocked is publicConfig without re-taking bm.mutex.
func (bm *BotManagerPlugin) publicConfigLocked(name string, cfg SlaveConfig) PublicSlaveConfig {
	// Temporarily release is unsafe; build the same view inline by copying
	// status fields first, then delegating with a detached manager view.
	slave := bm.slaves[name]
	p := PublicSlaveConfig{
		Name: name, Enabled: cfg.IsEnabled(), AutoStart: cfg.AutoStart,
		Network: cfg.NetworkName(name), Server: cfg.Server, Port: cfg.Port, TLS: cfg.UseTLS(),
		Nickname: cfg.Nickname, Username: cfg.Username, Realname: cfg.Realname,
		Channels: cfg.Channels, Plugins: cfg.Plugins, Commands: cfg.Commands,
		RememberHost: cfg.RememberHostEnabled(), Language: cfg.Language,
		TopicChannel: cfg.TopicChannel, ConsoleChannel: cfg.EffectiveConsoleChannel(), TopicUpdateInterval: cfg.TopicUpdateInterval,
		HasServerPassword: cfg.ServerPassword != "", SASLUser: cfg.SASLUser,
		HasSASLPassword: cfg.SASLPass != "", NickServBot: cfg.NickServBot, NickServNick: cfg.NickServNick,
		HasNickServPassword: cfg.NickServPass != "", UndernetUser: cfg.UndernetUser,
		HasUndernetPassword: cfg.UndernetPass != "", UndernetModes: cfg.UndernetModes,
		Status: "offline",
	}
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
	if slave != nil {
		p.Status = derivedSlaveStatus(slave)
		p.IRCConnected = slave.IRCConnected
		p.PID = slave.PID
		p.SocketConnected = slave.Conn != nil
		if !slave.StartedAt.IsZero() {
			p.StartedAt = slave.StartedAt.Format("2006-01-02T15:04:05Z07:00")
		}
	}
	info := YnMDb.SlaveDBInfoFor(bm.dataDir, name)
	p.DBSize, p.DBChannels, p.DBRights = info.Size, len(info.Channels), info.Rights
	return p
}

func (bm *BotManagerPlugin) botNames() []string {
	bm.mutex.RLock()
	defer bm.mutex.RUnlock()
	names := make([]string, 0, len(bm.config.Slaves))
	for name := range bm.config.Slaves {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}
