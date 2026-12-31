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

package YnM

import (
	"reflect"
	"strings"

	"git.ynm.hu/markus/YnM-Go/YnMConfig"
	"git.ynm.hu/markus/YnM-Go/internal/command"
)

// Per-channel plugin activation (Márkus, 2026-12-30): in a channel a
// plugin only answers when activated for that channel; owner is the
// only exception. Global disable always wins. Migration seeds the
// channels the bot already knows with the global state, so existing
// rooms keep working; unknown channels start inactive.

func globalPluginStates(cfg *YnMConfig.Config) map[string]bool {
	out := map[string]bool{}
	if cfg == nil {
		return out
	}
	v := reflect.ValueOf(cfg.Plugins)
	t := v.Type()
	for i := 0; i < t.NumField(); i++ {
		if v.Field(i).Kind() != reflect.Bool {
			continue
		}
		tag := strings.Split(t.Field(i).Tag.Get("yaml"), ",")[0]
		if tag == "" || tag == "-" {
			continue
		}
		out[strings.ToLower(tag)] = v.Field(i).Bool()
	}
	return out
}

func (pm *PluginManager) globalPluginEnabled(key string) bool {
	if pm.cfg == nil {
		return true
	}
	states := globalPluginStates(pm.cfg)
	// Vicc plugin két kapcsolóval: enable_vicc ÉS enable_joke.
	if strings.ToLower(key) == "enable_vicc" || strings.ToLower(key) == "enable_joke" {
		return states["enable_vicc"] && states["enable_joke"]
	}
	enabled, ok := states[normalizePluginKey(key)]
	return !ok || enabled
}

// seedChannelPlugins migrates known channels to activated state
// matching the global config. Existing rows are never overwritten.
func (pm *PluginManager) seedChannelPlugins(cfg *YnMConfig.Config) {
	if pm.adminDB == nil || cfg == nil {
		return
	}
	channels := map[string]bool{}
	add := func(ch string) {
		ch = strings.TrimSpace(ch)
		if strings.HasPrefix(ch, "#") || strings.HasPrefix(ch, "&") {
			channels[strings.ToLower(ch)] = true
		}
	}
	add(cfg.ConsoleChannel)
	for _, ch := range cfg.SzekelyhonChannels {
		add(ch)
	}
	for _, ch := range cfg.NevnapChannels {
		add(ch)
	}
	if known, err := pm.adminDB.GetAllChannels(); err == nil {
		for _, ch := range known {
			add(ch)
		}
	}
	globals := globalPluginStates(cfg)
	for ch := range channels {
		for key, enabled := range globals {
			// Tamagotchi alapból minden szobában KI (Márkus,
			// 2026-12-31): csak panel Rooms/Edit aktiválás kapcsolja,
			// a globális kapcsoló önmagában nem élesíti szobákban.
			if key == "enable_tamagotchi" {
				enabled = false
			}
			_ = pm.adminDB.SeedChannelPlugin(key, ch, enabled)
		}
	}
}

// channelPluginActive: may cmd run in this channel at all?
// Server+room hierarchy (Márkus, 2026-12-31): room setting wins,
// then server setting, then legacy Rooms/Edit row, default OFF.
// Commands without a plugin key (login/auth/lang/own-account) are
// not channel-bound.
func (pm *PluginManager) channelPluginActive(cmd, channel string) bool {
	key := command.PluginFor(cmd)
	if key == "" {
		return true
	}
	if !pm.globalPluginEnabled(key) {
		return false
	}
	if pm.adminDB == nil {
		return true
	}
	active, err := pm.adminDB.PluginScopeActive("main", channel, key)
	if err != nil {
		return true // DB hiba ne némítsa el a botot
	}
	return active
}

// pluginScopeMinLevel resolves the scoped minimum level for a
// command on a server/room (room > server > global panel level).
func (pm *PluginManager) pluginScopeMinLevel(botName, channel, cmd string) (int, bool) {
	key := command.PluginFor(cmd)
	if key == "" || pm.adminDB == nil {
		return 0, false
	}
	lvl, ok, err := pm.adminDB.PluginScopeMinLevel(botName, channel, key)
	if err != nil {
		return 0, false
	}
	return lvl, ok
}
