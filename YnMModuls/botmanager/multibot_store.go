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
	name = strings.TrimSpace(name)
	normalizeSlaveConfig(&cfg)
	if err := validateSlaveConfig(name, cfg); err != nil {
		return PublicSlaveConfig{}, err
	}
	if err := bm.slaveChannelConflictError(name, cfg); err != nil {
		return PublicSlaveConfig{}, err
	}
	bm.mutex.Lock()
	defer bm.mutex.Unlock()
	old, exists := bm.config.Slaves[name]
	if createOnly && exists {
		return PublicSlaveConfig{}, fmt.Errorf("bot already exists")
	}
	if exists {
		preserveSecrets(&cfg, old)
	}
	if err := bm.writeSlaveConfig(name, &cfg); err != nil {
		return PublicSlaveConfig{}, err
	}
	if err := bm.reloadConfigLocked(); err != nil {
		return PublicSlaveConfig{}, err
	}
	if slave, ok := bm.slaves[name]; ok && slave != nil {
		slave.Config = bm.config.Slaves[name]
	}
	cfgCopy := bm.config.Slaves[name]
	bm.mutex.Unlock()
	bm.syncSlaveDB(name, cfgCopy)
	// Console csatorna online átvétel futó slave-nél, újraindítás nélkül.
	if exists && old.EffectiveConsoleChannel() != cfgCopy.EffectiveConsoleChannel() {
		bm.sendCommandToSlave(name, map[string]interface{}{
			"type": "command", "action": "set_console", "bot_name": name,
			"channel": cfgCopy.EffectiveConsoleChannel(),
		})
		log.Printf("📟 Console csatorna online küldve slave-nek: %s -> %s", name, cfgCopy.EffectiveConsoleChannel())
	}
	bm.mutex.Lock()
	return bm.publicConfigLocked(name, bm.config.Slaves[name]), nil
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
		p.Status = slave.Status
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
