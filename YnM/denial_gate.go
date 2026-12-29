package YnM

import (
	"fmt"
	"log"
	"strings"

	"git.ynm.hu/markus/YnM-Go/YnMCmd"
	"git.ynm.hu/markus/YnM-Go/YnMIrC"
	"git.ynm.hu/markus/YnM-Go/YnMModule"
)

// Fő bot jogosultság-kapu (Márkus kérése, 2026-12-28): akinek nincs joga
// egy parancshoz, egyszer kap "jog kell" választ, utána a bot semmilyen
// parancsra nem válaszol neki. A hosztja (*!*@<@ utáni rész>, név nélkül)
// az adatbázis denial_notices táblájába kerül "main" scope-pal. Ha utólag
// jogot kap, a következő parancsnál a sor törlődik a listából és a bot
// újra válaszol. Privát login/logout mindig mehet, azzal lehet jogot
// szerezni. 24 óra után a némítás magától lejár.

var denialLevelNames = map[int]string{1: "VIP", 2: "MOD", 3: "ADMIN", 4: "OWNER"}

func (pm *PluginManager) mainUserLevel(nick, hostmask, channel string) int {
	if pm.adminDB == nil {
		return 0
	}
	// Cache nélkül, közvetlenül DB-ből: jogadás után azonnal látszódjon.
	switch strings.ToLower(YnMModule.GetUserRoleWithFallbackDB(pm.adminDB, nick, hostmask, channel)) {
	case "owner":
		return 4
	case "admin":
		return 3
	case "mod", "operator":
		return 2
	case "vip":
		return 1
	default:
		return 0
	}
}

// HandleMainMessage is the main YnM-Go IRC entry point with the
// denial-once gate. Slave/Discord traffic keeps using HandleMessage.
func (pm *PluginManager) HandleMainMessage(msg YnMIrC.Message) (string, YnMIrC.Message) {
	msg = pm.prepareMainMessage(msg)
	fields := strings.Fields(strings.TrimSpace(msg.Text))
	if len(fields) == 0 {
		return pm.HandleMessage(msg), msg
	}
	cmd := mainCommandName(msg.Text)
	isCommand := msg.IsCommand
	if cmd == "login" || cmd == "logout" {
		return pm.HandleMessage(msg), msg
	}
	if !isCommand && cmd != "whoami" && cmd != "auth" && cmd != "session" {
		// Sima csevegés (XP stb.) nem parancs, azt nem némítjuk.
		return pm.HandleMessage(msg), msg
	}
	hostmask := msg.Hostmask
	if hostmask == "" {
		hostmask = msg.Sender
	}
	// WhatsApp: mute by phone identity (own scope), level by the
	// mapped account hostmask.
	denialScope := "main"
	denialHost := hostmask
	if msg.Source == "whatsapp" && msg.SourceID != "" {
		denialScope = "whatsapp"
		denialHost = "*!*@" + msg.SourceID + ".whatsapp"
	}
	if pm.adminDB == nil || !strings.Contains(hostmask, "@") {
		return pm.HandleMessage(msg), msg
	}
	minLevel, known := YnMCmd.CommandMinLevel(cmd)
	need := 1
	if known && minLevel > 0 {
		need = minLevel
	}
	level := pm.mainUserLevel(msg.Nick, hostmask, msg.Channel)

	if active, err := pm.adminDB.DenialNoticeActive(denialScope, denialHost); err == nil && active {
		if level >= need {
			// Utólag jogot kapott: töröljük a listából, válaszolunk.
			_ = pm.adminDB.ClearDenialNotice(denialScope, denialHost)
			log.Printf("🔊 Jogot kapott, némítás törölve: %s (%s)", msg.Nick, hostmask)
		} else {
			log.Printf("🔇 Jog nélküli parancs némítva a fő botnál (már szóltunk egyszer): %s !%s", msg.Nick, cmd)
			return "", msg
		}
	}

	if known && minLevel > 0 && level < minLevel {
		first, err := pm.adminDB.MarkDenialNotice(denialScope, denialHost)
		if err == nil && !first {
			return "", msg
		}
		return fmt.Sprintf("%s: ⛔ Ehhez %s jog kell ezen a szerveren/csatornában.", msg.Nick, denialLevelNames[minLevel]), msg
	}

	response := pm.HandleMessage(msg)
	// Alparancs-szintű elutasítás (pl. !stats global, !xp del) is
	// felkerül a listára, ha a felhasználónak nincs elég joga hozzá.
	if strings.Contains(response, "⛔") && level < need {
		if first, err := pm.adminDB.MarkDenialNotice(denialScope, denialHost); err == nil && !first {
			return "", msg
		}
	}
	return response, msg
}
