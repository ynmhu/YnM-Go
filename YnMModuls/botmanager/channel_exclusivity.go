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
	"sort"
	"strings"
)

// Channel exclusivity (Márkus szabálya, 2026-12-29):
//   - a fő bot (YnM-Go) és egy slave SOHA nem lehet ugyanabban a
//     csatornában ugyanazon a szerveren;
//   - két slave SOHA nem lehet ugyanabban a csatornában ugyanazon a
//     szerveren.
// Ugyanaz a csatornanév másik hálózaton/szerveren másik hely, az nem
// ütközés. A console csatorna is foglaltnak számít, mert a bot ott is
// jelen van. Kikapcsolt slave/csatorna nem foglal helyet.
//
// A szabály három helyen érvényesül:
//  1. panel/API mentéskor (upsertBot) — ütköző config nem menthető;
//  2. slave indításkor (startSlaveAsync) — ütköző slave nem indul;
//  3. parancs-dispatchkor (processSlaveMessage) — ha mégis két bot
//     ülne egy szobában (pl. kézzel szerkesztett config), a slave
//     üzenete eldobódik, így nem lesz dupla válasz.

func normalizeServerKey(server string) string {
	s := strings.ToLower(strings.TrimSpace(server))
	s = strings.TrimSuffix(s, ".")
	// host:port alaknál a port nem része a szerverazonosságnak.
	if i := strings.LastIndex(s, ":"); i > 0 && !strings.Contains(s[i+1:], "]") {
		if _, err := fmt.Sscanf(s[i+1:], "%d", new(int)); err == nil {
			s = s[:i]
		}
	}
	return s
}

func normalizeChannelKey(channel string) string {
	return strings.ToLower(strings.TrimSpace(channel))
}

func isChannelName(channel string) bool {
	c := strings.TrimSpace(channel)
	return len(c) > 1 && (c[0] == '#' || c[0] == '&')
}

// slaveClaimedChannels: enabled csatornák + console csatorna.
func slaveClaimedChannels(cfg SlaveConfig) []string {
	seen := map[string]bool{}
	var out []string
	add := func(ch string) {
		ch = strings.TrimSpace(ch)
		if !isChannelName(ch) {
			return
		}
		key := normalizeChannelKey(ch)
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, ch)
	}
	for _, ch := range cfg.EnabledChannelNames() {
		add(ch)
	}
	add(cfg.EffectiveConsoleChannel())
	sort.Strings(out)
	return out
}

// mainBotClaim: a fő bot szervere és foglalt csatornái (config +
// console + élőben joinolt szobák).
func (bm *BotManagerPlugin) mainBotClaim() (server string, channels []string) {
	if bm == nil || bm.bot == nil {
		return "", nil
	}
	seen := map[string]bool{}
	add := func(ch string) {
		ch = strings.TrimSpace(ch)
		if !isChannelName(ch) {
			return
		}
		key := normalizeChannelKey(ch)
		if seen[key] {
			return
		}
		seen[key] = true
		channels = append(channels, ch)
	}
	if cfg := bm.bot.Config(); cfg != nil {
		server = cfg.Server
		for _, ch := range cfg.Channels {
			add(ch)
		}
		add(cfg.ConsoleChannel)
		add(cfg.ConsoleChannelAlias)
	}
	for _, ch := range bm.bot.GetChannels() {
		add(ch)
	}
	sort.Strings(channels)
	return server, channels
}

// channelConflictsFor: ütközések egy adott (name, cfg) slave és a fő
// bot, illetve a többi enabled slave között. Üres lista = rendben.
func channelConflictsFor(name string, cfg SlaveConfig, slaves map[string]SlaveConfig, mainServer string, mainChannels []string) []string {
	if !cfg.IsEnabled() {
		return nil
	}
	serverKey := normalizeServerKey(cfg.Server)
	claimed := slaveClaimedChannels(cfg)
	var conflicts []string

	if mainServer != "" && normalizeServerKey(mainServer) == serverKey {
		mainSet := map[string]string{}
		for _, ch := range mainChannels {
			mainSet[normalizeChannelKey(ch)] = ch
		}
		for _, ch := range claimed {
			if _, ok := mainSet[normalizeChannelKey(ch)]; ok {
				conflicts = append(conflicts, fmt.Sprintf(
					"%s: a fő bot (YnM-Go) is ebben a csatornában van ezen a szerveren (%s) — slave és fő bot nem lehet egy helyen, kapcsold ki vagy nevezd át a csatornát",
					ch, cfg.Server))
			}
		}
	}

	otherNames := make([]string, 0, len(slaves))
	for other := range slaves {
		if other != name {
			otherNames = append(otherNames, other)
		}
	}
	sort.Strings(otherNames)
	for _, other := range otherNames {
		otherCfg := slaves[other]
		if !otherCfg.IsEnabled() || normalizeServerKey(otherCfg.Server) != serverKey {
			continue
		}
		otherSet := map[string]bool{}
		for _, ch := range slaveClaimedChannels(otherCfg) {
			otherSet[normalizeChannelKey(ch)] = true
		}
		for _, ch := range claimed {
			if otherSet[normalizeChannelKey(ch)] {
				conflicts = append(conflicts, fmt.Sprintf(
					"%s: a(z) %s slave is ebben a csatornában van ezen a szerveren (%s) — két slave nem lehet egy csatornában",
					ch, other, cfg.Server))
			}
		}
	}
	return conflicts
}

// slaveChannelConflictError: mentés/indítás előtti ellenőrzés.
func (bm *BotManagerPlugin) slaveChannelConflictError(name string, cfg SlaveConfig) error {
	bm.mutex.RLock()
	slaves := make(map[string]SlaveConfig, len(bm.config.Slaves))
	for n, c := range bm.config.Slaves {
		slaves[n] = c
	}
	bm.mutex.RUnlock()
	mainServer, mainChannels := bm.mainBotClaim()
	conflicts := channelConflictsFor(name, cfg, slaves, mainServer, mainChannels)
	if len(conflicts) == 0 {
		return nil
	}
	return fmt.Errorf("csatorna-ütközés (%s): %s", name, strings.Join(conflicts, "; "))
}

// allChannelConflicts: induláskori naplózáshoz minden ütközés.
func (bm *BotManagerPlugin) allChannelConflicts() []string {
	bm.mutex.RLock()
	slaves := make(map[string]SlaveConfig, len(bm.config.Slaves))
	names := make([]string, 0, len(bm.config.Slaves))
	for n, c := range bm.config.Slaves {
		slaves[n] = c
		names = append(names, n)
	}
	bm.mutex.RUnlock()
	sort.Strings(names)
	mainServer, mainChannels := bm.mainBotClaim()
	seen := map[string]bool{}
	var out []string
	for _, name := range names {
		for _, c := range channelConflictsFor(name, slaves[name], slaves, mainServer, mainChannels) {
			line := name + ": " + c
			if !seen[line] {
				seen[line] = true
				out = append(out, line)
			}
		}
	}
	return out
}

// slaveDispatchBlocked: dispatch-védelem. Igaz, ha a slave üzenetét
// el kell dobni, mert a csatornában a fő bot is ott van (ő válaszol),
// vagy egy másik slave az elsődleges abban a szobában.
func (bm *BotManagerPlugin) slaveDispatchBlocked(botName, channel string) bool {
	if !isChannelName(channel) {
		return false
	}
	bm.mutex.RLock()
	cfg, ok := bm.config.Slaves[botName]
	slaves := make(map[string]SlaveConfig, len(bm.config.Slaves))
	for n, c := range bm.config.Slaves {
		slaves[n] = c
	}
	bm.mutex.RUnlock()
	if !ok {
		return true
	}
	serverKey := normalizeServerKey(cfg.Server)
	channelKey := normalizeChannelKey(channel)

	mainServer, mainChannels := bm.mainBotClaim()
	if mainServer != "" && normalizeServerKey(mainServer) == serverKey {
		for _, ch := range mainChannels {
			if normalizeChannelKey(ch) == channelKey {
				return true
			}
		}
	}

	// Slave-slave: név szerint az első enabled slave az elsődleges,
	// a többi ugyanabban a szobában nem válaszol.
	owner := ""
	names := make([]string, 0, len(slaves))
	for n := range slaves {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		c := slaves[n]
		if !c.IsEnabled() || normalizeServerKey(c.Server) != serverKey {
			continue
		}
		for _, ch := range slaveClaimedChannels(c) {
			if normalizeChannelKey(ch) == channelKey {
				owner = n
				break
			}
		}
		if owner != "" {
			break
		}
	}
	return owner != "" && owner != botName
}
