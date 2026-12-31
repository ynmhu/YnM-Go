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

// Slave DB szinkron + !mode +nt parancs master oldala.
// Igazságforrás: kapcsolat-konfig = slaves.yaml; állapot = per-slave
// sqlite data/slaves/<bot>.db. Törléskor a DB fájl is törlődik.

import (
	"encoding/json"
	"fmt"
	"log"
	"regexp"
	"strings"

	"git.ynm.hu/markus/YnM-Go/YnMDb"
)

var chanModeRegex = regexp.MustCompile(`^!mode\s+(?:(#\S+)\s+)?([+-][a-zA-Z+-]+)(?:\s+(.*))?$`)

// parseChanMode: "!mode +nt", "!mode #szoba +k kulcs", "!mode +l 50".
func parseChanMode(message, currentChannel string) (target, modes, params string, ok bool) {
	m := chanModeRegex.FindStringSubmatch(strings.TrimSpace(message))
	if m == nil {
		return "", "", "", false
	}
	target = m[1]
	if target == "" {
		target = currentChannel
	}
	if target == "" || !strings.HasPrefix(target, "#") {
		return "", "", "", false
	}
	return target, m[2], strings.TrimSpace(m[3]), true
}

// handleChanModeCommand: jogosultságot a socket gate már ellenőrizte
// (mode = admin szint, denial egyszer szól, utána csend).
func (bm *BotManagerPlugin) handleChanModeCommand(botName, channel, user, hostmask, message string) {
	target, modes, params, ok := parseChanMode(message, channel)
	if !ok {
		bm.sendUserReply(botName, channel, user, hostmask,
			"Helytelen mode formátum. Használd: !mode +nt vagy !mode #csatorna +nt")
		return
	}
	bm.sendCommandToSlave(botName, map[string]interface{}{
		"type": "command", "action": "chanmode", "bot_name": botName,
		"channel": target, "user": user, "message": modes, "command": params,
	})
	log.Printf("📤 ChanMode küldve slave-nek: %s %s %s (kérte: %s)", botName, target, modes, user)
}

// syncSlaveDB: bot alapadatok + csatornák + jogok snapshot a slave DB-be.
func (bm *BotManagerPlugin) syncSlaveDB(name string, cfg SlaveConfig) {
	db, err := YnMDb.OpenSlaveDB(bm.dataDir, name)
	if err != nil {
		log.Printf("⚠️ Slave DB sync hiba (%s): %v", name, err)
		return
	}
	defer db.Close()
	_ = db.SetInfo("bot_name", name)
	_ = db.SetInfo("nickname", cfg.Nickname)
	_ = db.SetInfo("username", cfg.Username)
	_ = db.SetInfo("realname", cfg.Realname)
	_ = db.SetInfo("server", cfg.Server)
	_ = db.SetInfo("port", fmt.Sprint(cfg.Port))
	_ = db.SetInfo("tls", fmt.Sprint(cfg.UseTLS()))
	_ = db.SetInfo("network", cfg.NetworkName(name))
	_ = db.SetInfo("console_channel", cfg.EffectiveConsoleChannel())
	if raw, err := json.Marshal(cfg.Plugins); err == nil {
		_ = db.SetInfo("plugins", string(raw))
	}
	if raw, err := json.Marshal(cfg.Commands); err == nil {
		_ = db.SetInfo("commands", string(raw))
	}
	for _, ch := range cfg.Channels {
		if settings, _ := db.ChannelSettings(ch.Name); settings == nil {
			_ = db.SaveChannelTopic(ch.Name, "", "")
		}
	}
	if bm.adminPlugin != nil && bm.adminPlugin.Db != nil {
		if roles, err := bm.adminPlugin.Db.ListMultiBotRoles(); err == nil {
			var mine []YnMDb.MultiBotRole
			for _, r := range roles {
				if strings.EqualFold(r.BotName, name) || r.BotName == "" {
					mine = append(mine, r)
				}
			}
			_ = db.ReplaceRights(mine, func(role string) int {
				return roleLevel(role)
			})
		}
	}
}
