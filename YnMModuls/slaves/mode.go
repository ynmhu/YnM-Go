package main

// !mode +nt slave oldali végrehajtás és mentett módok visszaállítása.
// A jogosultságot a master ellenőrzi (multibot authz, admin szint);
// ide már csak engedélyezett parancs érkezik socketen.

import (
	"fmt"
	"log"
	"strings"
	"time"

	"git.ynm.hu/markus/YnM-Go/YnMDb"
)

// modeRestoreDecision: vissza kell-e állítani a mentett módokat.
// Csak ha van mentett mód és a slave op a szobában.
func modeRestoreDecision(savedModes string, ownModes string) bool {
	if strings.TrimSpace(savedModes) == "" {
		return false
	}
	return strings.ContainsAny(ownModes, "oOqQa")
}

func (sb *SlaveBot) openDB() *YnMDb.SlaveDB {
	if sb.slaveDB != nil {
		return sb.slaveDB
	}
	db, err := YnMDb.OpenSlaveDB("data", sb.config.Name)
	if err != nil {
		log.Printf("[%s] ❌ Slave DB hiba: %v", sb.config.Name, err)
		return nil
	}
	sb.slaveDB = db
	_ = db.SetInfo("bot_name", sb.config.Name)
	_ = db.SetInfo("nickname", sb.config.Nickname)
	_ = db.SetInfo("server", sb.config.Server)
	_ = db.SetInfo("network", sb.config.Network)
	for _, ch := range sb.config.Channels {
		// Csak hiányzó csatorna sort hozunk létre; meglévő mentett
		// topicot/módot restartkor SOHA nem törlünk.
		if settings, _ := db.ChannelSettings(ch.Name); settings == nil {
			_ = db.SaveChannelTopic(ch.Name, "", "")
		}
	}
	return db
}

// executeChanMode: MODE végrehajtása a slave saját hálózatán + mentés.
func (sb *SlaveBot) executeChanMode(channel, modes, params, by string) {
	if sb.ircClient == nil {
		return
	}
	own := sb.ircClient.GetUserModes(channel, sb.ircClient.GetNick())
	if !strings.ContainsAny(own, "oOqQa") {
		log.Printf("[%s] ⚠️ !mode %s %s: nincs op jogom a szobában (saját módok: %q)", sb.config.Name, channel, modes, own)
		sb.ircClient.SendMessage(channel, fmt.Sprintf("⚠️ Nem tudom beállítani a módot (%s %s): nincs op jogom ebben a szobában.", channel, modes))
		return
	}
	cmd := fmt.Sprintf("MODE %s %s", channel, modes)
	if strings.TrimSpace(params) != "" {
		cmd += " " + strings.TrimSpace(params)
	}
	sb.ircClient.SendRaw(cmd)
	if db := sb.openDB(); db != nil {
		// +k kulcsot nem mentünk visszaállításra paraméterként logba;
		// a DB fájl 0600, a paraméter ott tárolódik.
		if err := db.SaveChannelModes(channel, modes, params, by); err != nil {
			log.Printf("[%s] ❌ Mód mentés DB hiba: %v", sb.config.Name, err)
		}
	}
	log.Printf("[%s] ✅ MODE végrehajtva: %s %s (kérte: %s)", sb.config.Name, channel, modes, by)
	sb.ircClient.SendMessage(channel, fmt.Sprintf("✅ Mód beállítva és elmentve: %s %s", channel, modes))
}

// restoreChannelSettings join után: mentett módok + topic visszaállítása,
// ha op jog van; különben egyszer logol, nem próbálkozik végtelenül.
func (sb *SlaveBot) restoreChannelSettings(channel string) {
	db := sb.openDB()
	if db == nil {
		return
	}
	settings, err := db.ChannelSettings(channel)
	if err != nil || settings == nil {
		return
	}
	// Kis várakozás, hogy a NAMES/módok megérkezzenek.
	time.Sleep(3 * time.Second)
	if sb.ircClient == nil {
		return
	}
	own := sb.ircClient.GetUserModes(channel, sb.ircClient.GetNick())
	if modeRestoreDecision(settings.Modes, own) {
		cmd := fmt.Sprintf("MODE %s %s", channel, settings.Modes)
		if strings.TrimSpace(settings.ModeParams) != "" {
			cmd += " " + strings.TrimSpace(settings.ModeParams)
		}
		sb.ircClient.SendRaw(cmd)
		log.Printf("[%s] 🔁 Mentett módok visszaállítva: %s %s", sb.config.Name, channel, settings.Modes)
	} else if strings.TrimSpace(settings.Modes) != "" {
		log.Printf("[%s] ⚠️ Mentett módok (%s %s) nem állíthatók vissza: nincs op jogom", sb.config.Name, channel, settings.Modes)
	}
	if strings.TrimSpace(settings.Topic) != "" && strings.ContainsAny(own, "oOqQa") {
		sb.ircClient.SendRaw(fmt.Sprintf("TOPIC %s :%s", channel, settings.Topic))
	}
}
