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
	"sort"
	"strings"

	"git.ynm.hu/markus/YnM-Go/YnMIrC"
)

// SlaveEditSummary is returned to the panel after a save. It contains no
// secret values: password/key changes are reported only as changed.
type SlaveEditSummary struct {
	Changes         []string `json:"changes"`
	Joined          []string `json:"joined"`
	Parted          []string `json:"parted"`
	RestartRequired bool     `json:"restart_required"`
	RestartReasons  []string `json:"restart_reasons"`
	Running         bool     `json:"running"`
	Applied         bool     `json:"applied"`
	Warning         string   `json:"warning,omitempty"`
}

type channelJoin struct {
	Name string `json:"name"`
	Key  string `json:"key,omitempty"`
}

type channelSyncPlan struct {
	Joins   []channelJoin
	Parts   []string
	Rejoins []channelJoin
}

func desiredChannels(cfg SlaveConfig) map[string]ChannelConfig {
	out := map[string]ChannelConfig{}
	for _, ch := range cfg.Channels {
		if ch.IsEnabled() && strings.TrimSpace(ch.Name) != "" {
			out[strings.ToLower(strings.TrimSpace(ch.Name))] = ch
		}
	}
	if console := cfg.EffectiveConsoleChannel(); console != "" {
		key := strings.ToLower(console)
		if _, ok := out[key]; !ok {
			out[key] = ChannelConfig{Name: console}
		}
	}
	return out
}

func planChannelSync(oldCfg, newCfg SlaveConfig) channelSyncPlan {
	oldDesired := desiredChannels(oldCfg)
	newDesired := desiredChannels(newCfg)
	var plan channelSyncPlan
	for key, ch := range newDesired {
		oldCh, existed := oldDesired[key]
		if !existed {
			plan.Joins = append(plan.Joins, channelJoin{Name: ch.Name, Key: ch.Key})
		} else if oldCh.Key != ch.Key {
			plan.Rejoins = append(plan.Rejoins, channelJoin{Name: ch.Name, Key: ch.Key})
		}
	}
	newConsole := strings.ToLower(newCfg.EffectiveConsoleChannel())
	for key, ch := range oldDesired {
		if _, ok := newDesired[key]; !ok && key != newConsole {
			plan.Parts = append(plan.Parts, ch.Name)
		}
	}
	sort.Slice(plan.Joins, func(i, j int) bool { return strings.ToLower(plan.Joins[i].Name) < strings.ToLower(plan.Joins[j].Name) })
	sort.Slice(plan.Rejoins, func(i, j int) bool {
		return strings.ToLower(plan.Rejoins[i].Name) < strings.ToLower(plan.Rejoins[j].Name)
	})
	sort.Strings(plan.Parts)
	return plan
}

func boolText(v bool) string {
	if v {
		return "be"
	}
	return "ki"
}

func diffSwitches(label string, oldMap, newMap map[string]bool, changes *[]string) {
	keys := map[string]bool{}
	for k := range oldMap {
		keys[k] = true
	}
	for k := range newMap {
		keys[k] = true
	}
	sorted := make([]string, 0, len(keys))
	for k := range keys {
		sorted = append(sorted, k)
	}
	sort.Strings(sorted)
	for _, k := range sorted {
		oldV, oldOK := oldMap[k]
		newV, newOK := newMap[k]
		if oldOK != newOK || oldV != newV {
			oldText, newText := "alap", "alap"
			if oldOK {
				oldText = boolText(oldV)
			}
			if newOK {
				newText = boolText(newV)
			}
			*changes = append(*changes, fmt.Sprintf("%s %s: %s -> %s", label, k, oldText, newText))
		}
	}
}

func diffSlaveEdit(oldCfg, newCfg SlaveConfig, existed bool) SlaveEditSummary {
	summary := SlaveEditSummary{Changes: []string{}, Joined: []string{}, Parted: []string{}, RestartReasons: []string{}}
	add := func(format string, args ...interface{}) {
		summary.Changes = append(summary.Changes, fmt.Sprintf(format, args...))
	}
	restart := func(reason string) {
		summary.RestartRequired = true
		summary.RestartReasons = append(summary.RestartReasons, reason)
	}
	if !existed {
		add("új slave létrehozva")
		for _, ch := range desiredChannels(newCfg) {
			summary.Joined = append(summary.Joined, ch.Name)
		}
		sort.Strings(summary.Joined)
		return summary
	}
	if oldCfg.IsEnabled() != newCfg.IsEnabled() {
		add("enabled: %s -> %s", boolText(oldCfg.IsEnabled()), boolText(newCfg.IsEnabled()))
		restart("enabled")
	}
	if oldCfg.AutoStart != newCfg.AutoStart {
		add("auto_start: %s -> %s", boolText(oldCfg.AutoStart), boolText(newCfg.AutoStart))
	}
	if oldCfg.Network != newCfg.Network {
		add("network: %s -> %s", oldCfg.Network, newCfg.Network)
	}
	if oldCfg.Server != newCfg.Server {
		add("server: %s -> %s", oldCfg.Server, newCfg.Server)
		restart("server")
	}
	if oldCfg.Port != newCfg.Port {
		add("port: %d -> %d", oldCfg.Port, newCfg.Port)
		restart("port")
	}
	if oldCfg.UseTLS() != newCfg.UseTLS() {
		add("tls: %s -> %s", boolText(oldCfg.UseTLS()), boolText(newCfg.UseTLS()))
		restart("tls")
	}
	if oldCfg.Nickname != newCfg.Nickname {
		add("nick: %s -> %s", oldCfg.Nickname, newCfg.Nickname)
		restart("nick")
	}
	if oldCfg.Username != newCfg.Username {
		add("username: %s -> %s", oldCfg.Username, newCfg.Username)
		restart("username")
	}
	if oldCfg.Realname != newCfg.Realname {
		add("realname: %s -> %s", oldCfg.Realname, newCfg.Realname)
		restart("realname")
	}
	if oldCfg.Language != newCfg.Language {
		add("language: %s -> %s", oldCfg.Language, newCfg.Language)
		restart("language")
	}
	if oldCfg.EffectiveConsoleChannel() != newCfg.EffectiveConsoleChannel() {
		add("console: %s -> %s", oldCfg.EffectiveConsoleChannel(), newCfg.EffectiveConsoleChannel())
	}
	if oldCfg.LoginBeforeJoinEnabled() != newCfg.LoginBeforeJoinEnabled() {
		add("login_before_join: %s -> %s", boolText(oldCfg.LoginBeforeJoinEnabled()), boolText(newCfg.LoginBeforeJoinEnabled()))
		restart("login_before_join")
	}
	if oldCfg.RememberHostEnabled() != newCfg.RememberHostEnabled() {
		add("remember_host: %s -> %s", boolText(oldCfg.RememberHostEnabled()), boolText(newCfg.RememberHostEnabled()))
	}
	if strings.Join(oldCfg.DailyQuoteChannels, ",") != strings.Join(newCfg.DailyQuoteChannels, ",") {
		add("daily_quote_channels: %s -> %s", strings.Join(oldCfg.DailyQuoteChannels, ","), strings.Join(newCfg.DailyQuoteChannels, ","))
	}
	// Secret values never enter changes/debug; only the fact of change.
	if oldCfg.ServerPassword != newCfg.ServerPassword {
		add("server_password: megváltozott")
		restart("server_password")
	}
	if oldCfg.SASLUser != newCfg.SASLUser {
		add("sasl_user: megváltozott")
		restart("sasl_user")
	}
	if oldCfg.SASLPass != newCfg.SASLPass {
		add("sasl_pass: megváltozott")
		restart("sasl_pass")
	}
	if oldCfg.NickServBot != newCfg.NickServBot || oldCfg.NickServNick != newCfg.NickServNick {
		add("nickserv: megváltozott")
		restart("nickserv")
	}
	if oldCfg.NickServPass != newCfg.NickServPass {
		add("nickserv_pass: megváltozott")
		restart("nickserv_pass")
	}
	if oldCfg.UndernetUser != newCfg.UndernetUser || oldCfg.UndernetModes != newCfg.UndernetModes {
		add("undernet: megváltozott")
		restart("undernet")
	}
	if oldCfg.UndernetPass != newCfg.UndernetPass {
		add("undernet_pass: megváltozott")
		restart("undernet_pass")
	}
	diffSwitches("plugin", oldCfg.Plugins, newCfg.Plugins, &summary.Changes)
	diffSwitches("command", oldCfg.Commands, newCfg.Commands, &summary.Changes)

	oldByName := map[string]ChannelConfig{}
	for _, ch := range oldCfg.Channels {
		oldByName[strings.ToLower(ch.Name)] = ch
	}
	newByName := map[string]ChannelConfig{}
	for _, ch := range newCfg.Channels {
		newByName[strings.ToLower(ch.Name)] = ch
	}
	plan := planChannelSync(oldCfg, newCfg)
	for _, join := range plan.Joins {
		summary.Joined = append(summary.Joined, join.Name)
		add("csatorna join: %s", join.Name)
	}
	for _, part := range plan.Parts {
		summary.Parted = append(summary.Parted, part)
		add("csatorna part: %s", part)
	}
	for _, rejoin := range plan.Rejoins {
		summary.Joined = append(summary.Joined, rejoin.Name)
		add("csatorna kulcs megváltozott, rejoin: %s", rejoin.Name)
	}
	for key, ch := range newByName {
		oldCh, ok := oldByName[key]
		if !ok {
			if !ch.IsEnabled() {
				add("csatorna hozzáadva kikapcsolva: %s", ch.Name)
			}
			continue
		}
		if oldCh.IsEnabled() != ch.IsEnabled() {
			add("csatorna %s: %s -> %s", ch.Name, boolText(oldCh.IsEnabled()), boolText(ch.IsEnabled()))
		}
		diffSwitches("csatorna "+ch.Name+" plugin", oldCh.Plugins, ch.Plugins, &summary.Changes)
		diffSwitches("csatorna "+ch.Name+" command", oldCh.Commands, ch.Commands, &summary.Changes)
	}
	for key, ch := range oldByName {
		if _, ok := newByName[key]; !ok && strings.ToLower(ch.Name) == strings.ToLower(newCfg.EffectiveConsoleChannel()) {
			add("csatorna törölve listából, de console marad: %s", ch.Name)
		}
	}
	sort.Strings(summary.Joined)
	sort.Strings(summary.Parted)
	sort.Strings(summary.RestartReasons)
	if len(summary.Changes) == 0 {
		summary.Changes = append(summary.Changes, "nincs változás")
	}
	return summary
}

func (bm *BotManagerPlugin) debugSlaveEdit(name string, cfg SlaveConfig, summary SlaveEditSummary) {
	if bm.config != nil && bm.config.DebugErrors != nil && !*bm.config.DebugErrors {
		return
	}
	channel := "#YnM-Debug"
	if bm.config != nil && strings.TrimSpace(bm.config.DebugChannel) != "" {
		channel = strings.TrimSpace(bm.config.DebugChannel)
	}
	lines := []string{fmt.Sprintf("[Slave][%s][Edit]: %s", name, strings.Join(summary.Changes, "; "))}
	if len(summary.Joined) > 0 {
		lines = append(lines, fmt.Sprintf("[Slave][%s][Join]: %s", name, strings.Join(summary.Joined, ", ")))
	}
	if len(summary.Parted) > 0 {
		lines = append(lines, fmt.Sprintf("[Slave][%s][Part]: %s", name, strings.Join(summary.Parted, ", ")))
	}
	if summary.RestartRequired {
		lines = append(lines, fmt.Sprintf("[Slave][%s][Restart]: restart kell érvénybe lépéshez: %s", name, strings.Join(summary.RestartReasons, ", ")))
	}
	if summary.Warning != "" {
		lines = append(lines, fmt.Sprintf("[Slave][%s][Warn]: %s", name, summary.Warning))
	}
	for _, line := range lines {
		line = YnMIrC.RedactSecrets(line)
		log.Printf("🐞 %s", line)
		if bm.bot != nil {
			bm.bot.SendMessage(channel, line)
		}
	}
}
