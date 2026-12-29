// ==================================================
//  Szerzői jog © 2025 Markus (markus@ynm.hu)
//  https://ynm.hu   – főoldal
//  https://forum.ynm.hu   – hivatalos fórum
//  https://bot.ynm.hu     – bot oldala és dokumentáció
//
//  Minden jog fenntartva. A kód Markus tulajdona, tilos terjeszteni vagy
//  módosítani a szerző írásos engedélye nélkül.
//
//  Ez a fájl a YnM-Go IRC-bot rendszerének része.
// ==================================================

package botmanager

import (
	"bufio"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// startSocketServer elindítja a Unix socket szervert
func (bm *BotManagerPlugin) startSocketServer() {
	log.Printf("🔌 [1] startSocketServer() ELINDULT! Socket path: %s", bm.socketPath)
	defer log.Printf("🔌 [6] startSocketServer() BEFEJEZVE")

	socketDir := filepath.Dir(bm.socketPath)
	if err := os.MkdirAll(socketDir, 0755); err != nil {
		log.Printf("❌ [2a] Socket könyvtár létrehozási hiba: %v", err)
		return
	}

	if err := os.Remove(bm.socketPath); err != nil && !os.IsNotExist(err) {
		log.Printf("⚠️ [3a] Socket törlése sikertelen: %v", err)
	}

	listener, err := net.Listen("unix", bm.socketPath)
	if err != nil {
		log.Printf("❌❌❌ [4a] SZERVEZŐ HIBA: Socket szerver indítási hiba: %v", err)
		return
	}
	bm.listener = listener

	log.Printf("✅✅✅ [4b] Socket szerver sikeresen létrehozva: %s", bm.socketPath)

	if err := os.Chmod(bm.socketPath, 0600); err != nil {
		log.Printf("⚠️ [5a] Socket jogosultság beállítási hiba: %v", err)
	}

	go bm.acceptConnections()
}

func (bm *BotManagerPlugin) acceptConnections() {
	for {
		select {
		case <-bm.stopChan:
			log.Printf("⏹️ Socket szerver leállítva")
			return
		default:
			if unixListener, ok := bm.listener.(*net.UnixListener); ok {
				unixListener.SetDeadline(time.Now().Add(100 * time.Millisecond))
			}

			conn, err := bm.listener.Accept()
			if err != nil {
				if netErr, ok := err.(net.Error); ok && netErr.Timeout() {
					continue
				}
				if !strings.Contains(err.Error(), "use of closed network connection") {
					log.Printf("⚠️ Kapcsolat elfogadási hiba: %v", err)
				}
				continue
			}

			go bm.handleSlaveConnection(conn)
		}
	}
}

// handleSlaveConnection kezeli a slave bot kapcsolatokat
func (bm *BotManagerPlugin) handleSlaveConnection(conn net.Conn) {
	defer conn.Close()

	remoteAddr := conn.RemoteAddr().String()
	log.Printf("🔗 Új slave kapcsolat: %s", remoteAddr)

	conn.SetReadDeadline(time.Now().Add(5 * time.Minute))

	scanner := bufio.NewScanner(conn)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		message := strings.TrimSpace(scanner.Text())
		if message != "" {
			// Never log raw slave payloads: private login carries a password.
			bm.processSlaveMessage(conn, message)
		}
		conn.SetReadDeadline(time.Now().Add(5 * time.Minute))
	}

	if err := scanner.Err(); err != nil {
		if !strings.Contains(err.Error(), "timeout") && !strings.Contains(err.Error(), "closed") {
			log.Printf("❌ Olvasási hiba (%s): %v", remoteAddr, err)
		}
	}

	log.Printf("🔌 Kapcsolat bontva: %s", remoteAddr)
}

func (bm *BotManagerPlugin) getSlaveUserHostmask(botName, channel, nick string) string {
	return fmt.Sprintf("%s!%s@%s", nick, strings.ToLower(nick), botName)
}

func (bm *BotManagerPlugin) processSlaveMessage(conn net.Conn, message string) {
	var msg struct {
		Type     string      `json:"type"`
		BotName  string      `json:"bot_name"`
		Channel  string      `json:"channel"`
		User     string      `json:"user"`
		Hostmask string      `json:"hostmask"`
		Message  string      `json:"message"`
		Source   string      `json:"source"`
		Data     interface{} `json:"data"`
		Action   string      `json:"action"`
	}

	if err := json.Unmarshal([]byte(message), &msg); err != nil {
		log.Printf("❌ JSON parse hiba: %v", err)
		return
	}

	// Only configured, enabled bots may talk to the master, and after
	// registration only on their own socket connection.
	if msg.Type != "register" {
		bm.mutex.RLock()
		cfg, known := bm.config.Slaves[msg.BotName]
		slave := bm.slaves[msg.BotName]
		bm.mutex.RUnlock()
		if !known || !cfg.IsEnabled() || slave == nil || slave.Conn != conn {
			log.Printf("⛔ Slave message rejected (unknown/disabled/unregistered): %s", msg.BotName)
			return
		}
	}

	// Any valid message proves the slave connection is alive.
	bm.mutex.Lock()
	if slave := bm.slaves[msg.BotName]; slave != nil && slave.Conn == conn {
		slave.LastSeen = time.Now()
	}
	bm.mutex.Unlock()

	switch msg.Type {
	case "pong":
		// Heartbeat answer; LastSeen already refreshed above.

	case "register":
		bm.registerSlaveConnection(msg.BotName, conn)

		// A master BotManager-ben, ahol a help_request-et kezeli:

	case "help_request":
		channel := ""
		text := ""
		user := ""
		hostmask := ""
		forSlave := false

		if dataMap, ok := msg.Data.(map[string]interface{}); ok {
			if ch, ok := dataMap["channel"].(string); ok {
				channel = ch
			}
			if txt, ok := dataMap["text"].(string); ok {
				text = txt
			}
			if u, ok := dataMap["user"].(string); ok {
				user = u
			}
			if h, ok := dataMap["hostmask"].(string); ok {
				hostmask = h
			}
			if fs, ok := dataMap["for_slave"].(bool); ok {
				forSlave = fs
			}
		}

		if bm.slaveDispatchBlocked(msg.BotName, channel) {
			log.Printf("🔇 Slave help eldobva (csatorna-kizárólagosság): %s %s", msg.BotName, channel)
			return
		}
		log.Printf("📖 Help request from slave: %s (channel: %s, user: %s, for_slave: %v)",
			msg.BotName, channel, user, forSlave)

		// Jog nélküli, már egyszer figyelmeztetett felhasználónak help sem jár.
		if bm.denialSilenced(msg.BotName, user, hostmask, channel, "help") {
			log.Printf("🔇 Help némítva (jog nélkül, már szóltunk egyszer): %s %s", msg.BotName, user)
			return
		}
		if ok, why := bm.pluginAllowed(msg.BotName, channel, text); !ok {
			if bm.markDenialNotice(msg.BotName, user, hostmask) {
				bm.sendUserReply(msg.BotName, channel, user, hostmask, why)
			}
			return
		}
		var response string
		// Ellenőrizzük, hogy konkrét parancsot kértek-e
		parts := strings.Fields(text)
		hasSpecificCommand := len(parts) >= 2

		if forSlave && !hasSpecificCommand {
			// ✅ SLAVE általános help - a HelpPlugin fogja generálni, DE ellenőrizzük a jogot
			log.Printf("📖 Slave general help - delegating to HelpPlugin")

			if bm.pluginManager != nil {
				ircMsg := bm.prepareSlaveMessage(msg.BotName, channel, user, hostmask, text, true)

				// A HelpPlugin ellenőrzi a jogosultságot ÉS generálja a választ
				response = bm.pluginManager.HandleMessage(ircMsg)

				// Ha üres a válasz, akkor nincs joga
				if response == "" {
					log.Printf("❌ User %s has no permission (HelpPlugin returned empty)", user)
					return
				}

				log.Printf("✅ HelpPlugin generated response for slave")
				// ❌ NE ÍRJUK FELÜL! A HelpPlugin már generálta a helyes választ
			}
		} else {
			// MASTER válasz VAGY konkrét parancs help (plugin manager-en keresztül)
			log.Printf("📖 Generating help response via pluginManager (specific or master)")
			if bm.pluginManager != nil {
				ircMsg := bm.prepareSlaveMessage(msg.BotName, channel, user, hostmask, text, true)

				log.Printf("🔍 Calling pluginManager.HandleMessage with: Nick=%s, Channel=%s, Text=%s", user, channel, text)
				response = bm.pluginManager.HandleMessage(ircMsg)
				log.Printf("🔍 Response from pluginManager: %q (length: %d)", response, len(response))
			} else {
				log.Printf("❌ Plugin manager is nil!")
			}
		}

		if response != "" {
			log.Printf("📤 Sending response to slave...")
			bm.sendSlaveCommandResponse(msg.BotName, channel, user, hostmask, text, response)
		} else {
			log.Printf("⚠️ Response is empty - user has no permission or command not found")
		}
	case "message":
		if bm.slaveDispatchBlocked(msg.BotName, msg.Channel) {
			log.Printf("🔇 Slave üzenet eldobva (csatorna-kizárólagosság, a fő bot vagy másik slave az elsődleges): %s %s", msg.BotName, msg.Channel)
			return
		}
		log.Printf("📩 [%s/%s] %s: %s",
			msg.BotName, msg.Channel, msg.User, redactLogin(msg.Message))

		// ✅ SZERVER ÜZENETEK SZŰRÉSE
		if msg.User == "irc.ynm.hu" || strings.Contains(msg.Hostmask, "irc.ynm.hu") {
			return
		}

		// ✅ CSAK ISMERT BOTOK ÜZENETEIT SZŰRJÜK
		isKnownBot := false
		knownBotPrefixes := []string{"YnM-", "BT-", "Q-"}

		for _, prefix := range knownBotPrefixes {
			if strings.HasPrefix(msg.User, prefix) {
				isKnownBot = true
				break
			}
		}

		if isKnownBot {
			log.Printf("🔇 Bot üzenet ignorálva: %s", msg.User)
			return
		}

		cmdName := parseCommand(msg.Message)
		isPrivate := !strings.HasPrefix(msg.Channel, "#") && !strings.HasPrefix(msg.Channel, "&")
		// Login/logout: private only, password never accepted in a channel.
		if cmdName == "login" || strings.HasPrefix(strings.ToLower(msg.Message), "login ") {
			if !isPrivate {
				if bm.denialSilenced(msg.BotName, msg.User, msg.Hostmask, msg.Channel, "login") {
					return
				}
				bm.sendReplyToSlave(msg.BotName, msg.Channel, msg.User+": 🔐 Bejelentkezés csak privátban a botnak: login <felhasználónév> <jelszó>")
				return
			}
			bm.handleLoginCommand(msg.BotName, msg.Channel, msg.User, msg.Hostmask, msg.Message)
			return
		}
		if cmdName == "logout" || strings.EqualFold(strings.TrimSpace(msg.Message), "logout") {
			bm.handleLogoutCommand(msg.BotName, msg.Channel, msg.User, msg.Hostmask)
			return
		}
		// Jog nélküli felhasználó egyszer kapott már "jog kell" üzenetet:
		// utána semmilyen parancsra nem válaszolunk, amíg jogot nem kap
		// vagy privátban be nem jelentkezik (az fentebb mindig mehet).
		gateCmd := cmdName
		if gateCmd == "" {
			trimmed := strings.ToLower(strings.TrimSpace(msg.Message))
			if trimmed == "whoami" || trimmed == "session" || trimmed == "auth" {
				gateCmd = "whoami"
			}
		}
		if gateCmd != "" && bm.denialSilenced(msg.BotName, msg.User, msg.Hostmask, msg.Channel, gateCmd) {
			log.Printf("🔇 Jog nélküli parancs némítva (már szóltunk egyszer): %s %s %s", msg.BotName, msg.User, gateCmd)
			return
		}
		if cmdName == "whoami" || cmdName == "session" || cmdName == "auth" {
			username, role, _ := bm.effectiveRole(msg.BotName, msg.User, msg.Hostmask, msg.Channel)
			if username == "" {
				bm.sendUserReply(msg.BotName, msg.Channel, msg.User, msg.Hostmask, msg.User+": 🔐 Nem vagy bejelentkezve ezen a hálózaton. Privátban: login <felhasználónév> <jelszó>")
			} else {
				if role == "" {
					role = "user"
				}
				bm.sendUserReply(msg.BotName, msg.Channel, msg.User, msg.Hostmask, fmt.Sprintf("%s: 🔐 %s, jog itt: %s", msg.User, username, role))
			}
			return
		}
		if isPrivate {
			// Private profile commands are forwarded; the reply route
			// guarantees the answer leaves through this slave bot.
			if cmdName == "help" || cmdName == "lang" || cmdName == "replymode" ||
				cmdName == "reply" || cmdName == "valaszmod" || cmdName == "válaszmód" {
				if ok, why := bm.pluginAllowed(msg.BotName, "", msg.Message); !ok {
					if bm.markDenialNotice(msg.BotName, msg.User, msg.Hostmask) {
						bm.sendUserReply(msg.BotName, msg.User, msg.User, msg.Hostmask, why)
					}
					return
				}
				if bm.pluginManager != nil {
					ircMsg := bm.prepareSlaveMessage(msg.BotName, msg.User, msg.User, msg.Hostmask, msg.Message, true)
					resp := bm.pluginManager.HandleMessage(ircMsg)
					if resp != "" {
						bm.sendSlaveCommandResponse(msg.BotName, msg.User, msg.User, msg.Hostmask, msg.Message, resp)
					}
				}
			}
			return
		}
		// Per-bot/per-channel plugin switches + scoped minimum level.
		if cmdName != "" {
			if ok, why := bm.pluginAllowed(msg.BotName, msg.Channel, msg.Message); !ok {
				if bm.markDenialNotice(msg.BotName, msg.User, msg.Hostmask) {
					bm.sendUserReply(msg.BotName, msg.Channel, msg.User, msg.Hostmask, why)
				}
				return
			}
			if min, known := commandMinLevel[cmdName]; known && min > 0 && !bm.hasLevel(msg.BotName, msg.User, msg.Hostmask, msg.Channel, min) {
				if bm.markDenialNotice(msg.BotName, msg.User, msg.Hostmask) {
					bm.sendUserReply(msg.BotName, msg.Channel, msg.User, msg.Hostmask, fmt.Sprintf("%s: ⛔ Ehhez %s jog kell ezen a szerveren/csatornában.", msg.User, map[int]string{1: "VIP", 2: "MOD", 3: "ADMIN", 4: "OWNER"}[min]))
				}
				return
			}
		}

		// ============================================================

		// ✅ DEBUG SESSIONS COMMAND
		if strings.HasPrefix(msg.Message, "!debugsessions") {
			log.Printf("🔍 DEBUG: Dumping all sessions")
			if bm.adminPlugin != nil {
				bm.adminPlugin.DebugDumpSessions()
				sessionInfo := bm.adminPlugin.GetAllSessionInfo()
				for _, line := range sessionInfo {
					bm.sendUserReply(msg.BotName, msg.Channel, msg.User, msg.Hostmask, line)
				}
			} else {
				bm.sendUserReply(msg.BotName, msg.Channel, msg.User, msg.Hostmask, "❌ Admin plugin not available")
			}
			return
		}

		// ✅ PARANCSOK ÉSZLELÉSE ÉS TOVÁBBÍTÁSA
		if strings.HasPrefix(msg.Message, "!cycle") {
			bm.handleCycleCommand(msg.BotName, msg.Channel, msg.User, msg.Hostmask, msg.Message)
			return
		}

		// ✅ UPTIME PARANCS KEZELÉSE
		if strings.HasPrefix(msg.Message, "!uptime") {
			log.Printf("⏱️ Uptime command from slave %s", msg.BotName)
			bm.handleSlaveUptimeCommand(msg.BotName, msg.Channel, msg.User, msg.Hostmask)
			return
		}

		// ✅ CHANMODE PARANCS: !mode +nt a slave saját hálózatán
		if cmdName == "mode" {
			bm.handleChanModeCommand(msg.BotName, msg.Channel, msg.User, msg.Hostmask, msg.Message)
			return
		}

		// ✅ OP PARANCS
		if strings.HasPrefix(msg.Message, "!op") || strings.HasPrefix(msg.Message, "!o ") || msg.Message == "!o" {
			log.Printf("👑 OP command detected: %s", msg.Message)
			bm.handleModeCommand(msg.BotName, msg.Channel, msg.User, msg.Hostmask, msg.Message, "o")
			return
		}

		// ✅ HALFOP PARANCS
		if strings.HasPrefix(msg.Message, "!halfop") || strings.HasPrefix(msg.Message, "!h ") || msg.Message == "!h" {
			log.Printf("👥 HALFOP command detected: %s", msg.Message)
			bm.handleModeCommand(msg.BotName, msg.Channel, msg.User, msg.Hostmask, msg.Message, "h")
			return
		}

		// ✅ VOICE PARANCS
		if strings.HasPrefix(msg.Message, "!voice") || strings.HasPrefix(msg.Message, "!v ") || msg.Message == "!v" {
			log.Printf("🔊 VOICE command detected: %s", msg.Message)
			bm.handleModeCommand(msg.BotName, msg.Channel, msg.User, msg.Hostmask, msg.Message, "v")
			return
		}

		if cmdName == "" && !bm.pluginGroupAllowed(msg.BotName, msg.Channel, "xp") {
			return
		}
		// ✅ TOVÁBBI CSATORNA ÜZENETEK FELDOLGOZÁSA
		if bm.pluginManager != nil {
			hostmask := msg.Hostmask
			if hostmask == "" {
				hostmask = bm.getSlaveUserHostmask(msg.BotName, msg.Channel, msg.User)
			}
			isCommand := cmdName != ""
			ircMsg := bm.prepareSlaveMessage(msg.BotName, msg.Channel, msg.User, hostmask, msg.Message, isCommand)
			response := bm.pluginManager.HandleMessage(ircMsg)
			if response != "" {
				if isCommand {
					bm.sendSlaveCommandResponse(msg.BotName, msg.Channel, msg.User, hostmask, msg.Message, response)
				} else {
					// Normal chat (XP/welcome) answers stay in the channel.
					bm.sendMultiLineResponseMode(msg.BotName, msg.Channel, msg.User, "channel", response)
				}
			}
		}
	}
}
