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
	"bufio"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"git.ynm.hu/markus/YnM-Go/YnMIrC"
	"git.ynm.hu/markus/YnM-Go/YnMLang"
	"git.ynm.hu/markus/YnM-Go/internal/chanserv"
	"git.ynm.hu/markus/YnM-Go/internal/command"
	"git.ynm.hu/markus/YnM-Go/internal/ownerconfirm"
	"git.ynm.hu/markus/YnM-Go/internal/privatwatch"
	"git.ynm.hu/markus/YnM-Go/internal/supporthelp"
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
	case "error":
		bm.handleSlaveError(msg.BotName, msg.Data)

	case "pong":
		// Heartbeat answer; LastSeen already refreshed above.
		if dataMap, ok := msg.Data.(map[string]interface{}); ok {
			if v, ok := dataMap["irc_connected"].(bool); ok {
				bm.mutex.Lock()
				if slave := bm.slaves[msg.BotName]; slave != nil && slave.Conn == conn {
					slave.IRCConnected = v
					if v {
						slave.HealthFails = 0
						if slave.HealthAlerted {
							go bm.sendSlaveDebugAlert("🟢 Rendben: " + msg.BotName + " slave bot újra elérhető")
						}
						slave.HealthAlerted = false
					}
				}
				bm.mutex.Unlock()
			}
		} else {
			// Legacy slave pong without IRC state: assume online until upgraded.
			bm.mutex.Lock()
			if slave := bm.slaves[msg.BotName]; slave != nil && slave.Conn == conn {
				slave.IRCConnected = true
			}
			bm.mutex.Unlock()
		}

	case "status_response":
		bm.deliverSlaveStatus(msg.BotName, msg.Message, msg.Data)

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

		// Support !help (Márkus, 2026-12-31): #YnM-Go/#Help
		// szobában segítségkérés, nem súgólista. Várjon 1-5
		// percet, Márkus IRC+WhatsApp privátban értesül.
		if len(strings.Fields(text)) == 1 && supporthelp.IsSupportRoom(channel) {
			_, _, supLvl := bm.effectiveRole(msg.BotName, user, hostmask, channel)
			if supLvl < 3 {
				if notifier, ok := bm.pluginManager.(interface {
					NotifySupportRequest(network, botNick, channel, nick, hostmask string) bool
				}); ok && notifier.NotifySupportRequest(bm.slaveNetworkHost(msg.BotName), bm.slaveNick(msg.BotName), channel, user, hostmask) {
					bm.sendReplyToSlaveMode(msg.BotName, channel, user, YnMIrC.ReplyModeChannel, supporthelp.WaitText(user))
				}
				return
			}
		}
		// Sima usernek !help máshol nem ad listát: csend.
		if _, _, plainLvl := bm.effectiveRole(msg.BotName, user, hostmask, channel); plainLvl == 0 {
			return
		}

		// Jog nélküli, már egyszer figyelmeztetett felhasználónak help sem jár.
		if bm.denialSilenced(msg.BotName, user, hostmask, channel, "help") {
			log.Printf("🔇 Help némítva (jog nélkül, már szóltunk egyszer): %s %s", msg.BotName, user)
			return
		}
		_, _, helpLvl := bm.effectiveRole(msg.BotName, user, hostmask, channel)
		if ok, why := bm.pluginAllowedLevel(msg.BotName, channel, text, helpLvl); !ok {
			if why != "" && bm.markDenialNotice(msg.BotName, user, hostmask) {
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

				log.Printf("🔍 Calling pluginManager.HandleMessage with: Nick=%s, Channel=%s, Text=%s", user, channel, redactLogin(text))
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
	case "join":
		// VIP autovoice: a slave minden JOIN/WHO eseményt jelent; a master
		// az effektív (global/server/channel scope) jog alapján dönt +v/-v-ről.
		if bm.slaveDispatchBlocked(msg.BotName, msg.Channel) {
			return
		}
		if msg.User == "" || !isChannelName(msg.Channel) {
			return
		}
		bm.mutex.RLock()
		slaveNick := bm.config.Slaves[msg.BotName].Nickname
		bm.mutex.RUnlock()
		if slaveNick != "" && strings.EqualFold(msg.User, slaveNick) {
			return
		}
		recordSlavePresence(msg.BotName, msg.Channel, msg.User, msg.Hostmask)
		bm.applySlaveAutoVoice(msg.BotName, msg.Channel, msg.User, msg.Hostmask)

	case "message":
		// #YnM-Go-Privat figyelés slavekről is (Márkus, 2026-12-31):
		// privát/CTCP/kulcsszó minden hálózatról, dispatch-blokk
		// előtt, duplikációvédelemmel a privatwatch csomagban.
		// ChanServ/X private answers are summarized for the
		// requester, never copied line by line here (flood).
		if bm.bot != nil && bm.config != nil && msg.User != "" &&
			!chanserv.IsServiceNick(msg.User) && !YnMIrC.IsPuppetSender(msg.Hostmask) {
			bm.mutex.RLock()
			slaveCfg := bm.config.Slaves[msg.BotName]
			bm.mutex.RUnlock()
			network := slaveCfg.Network
			if network == "" {
				network = slaveCfg.Server
			}
			botNick := slaveCfg.Nickname
			if botNick == "" {
				botNick = msg.BotName
			}
			privatwatch.Observe(privatwatch.Event{
				Network: privatwatch.NetworkLabel(network),
				BotNick: botNick, Channel: msg.Channel,
				Nick: msg.User, Host: msg.Hostmask, Text: msg.Message,
			}, bm.bot.SendMessageDirectNoRelay, func(ch string) bool {
				if bm.bot.InChannel(ch) {
					return true
				}
				bm.bot.Join(ch)
				return false
			})
		}
		// ChanServ/X private answer to !register/!cs on this
		// network: forward privately to the owner who asked.
		if bm.forwardSlaveChanServReply(msg.BotName, msg.Channel, msg.User, msg.Message) {
			return
		}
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

		isPrivate := !strings.HasPrefix(msg.Channel, "#") && !strings.HasPrefix(msg.Channel, "&")
		msg.Message = bm.normalizeSlaveText(msg.BotName, msg.Message)
		if isPrivate {
			// Bare known command in DM ("help", "msg Lajos Szia",
			// "join #szoba", "cycle #szoba") is a command too.
			if canon, ok := normalizeSlavePrivateBare(msg.Message); ok {
				msg.Message = canon
			}
		}
		cmdName := parseCommand(msg.Message)
		// gateChannel scopes activation + level: the issuing
		// channel, or in DM the explicitly named #channel argument
		// ("" = bot-level/global). replyChannel is where answers
		// go: the channel, or the user nick in DM (private reply).
		gateChannel := msg.Channel
		replyChannel := msg.Channel
		if isPrivate {
			gateChannel = explicitSlaveChannelArg(msg.Message)
			replyChannel = msg.User
		}
		// Support !help általános üzenetként is (Márkus,
		// 2026-12-31): #YnM-Go/#Help szobában segítségkérés.
		if cmdName == "help" && !isPrivate && len(strings.Fields(msg.Message)) == 1 &&
			supporthelp.IsSupportRoom(msg.Channel) {
			_, _, supLvl := bm.effectiveRole(msg.BotName, msg.User, msg.Hostmask, msg.Channel)
			if supLvl < 3 {
				if notifier, ok := bm.pluginManager.(interface {
					NotifySupportRequest(network, botNick, channel, nick, hostmask string) bool
				}); ok && notifier.NotifySupportRequest(bm.slaveNetworkHost(msg.BotName), bm.slaveNick(msg.BotName), msg.Channel, msg.User, msg.Hostmask) {
					bm.sendReplyToSlaveMode(msg.BotName, msg.Channel, msg.User, YnMIrC.ReplyModeChannel, supporthelp.WaitText(msg.User))
				}
				return
			}
		}
		// !sms owner <email> <üzenet> slave-ről is: bárki,
		// flood limittel, csak privátba Márkusnak.
		if cmdName == "sms" {
			if email, message, ok, valid := supporthelp.ParseOwnerSMS(msg.Message); ok {
				if !valid {
					bm.sendReplyToSlaveMode(msg.BotName, replyChannel, msg.User, YnMIrC.ReplyModeChannel, msg.User+": "+supporthelp.OwnerSMSUsage)
					return
				}
				if notifier, ok2 := bm.pluginManager.(interface {
					NotifyOwnerSMS(network, botNick, channel, nick, hostmask, email, message string) string
				}); ok2 {
					reply := notifier.NotifyOwnerSMS(bm.slaveNetworkHost(msg.BotName), bm.slaveNick(msg.BotName), msg.Channel, msg.User, msg.Hostmask, email, message)
					bm.sendReplyToSlaveMode(msg.BotName, replyChannel, msg.User, YnMIrC.ReplyModeChannel, reply)
				}
				return
			}
		}
		// Login/logout: private only, password never accepted in a channel.
		if cmdName == "login" || strings.HasPrefix(strings.ToLower(msg.Message), "login ") {
			if !isPrivate {
				// Új slave szobában usernek semmi parancs nem jár,
				// figyelmeztetés sem; ownernek marad a privát figyelmeztetés.
				_, _, loginLvl := bm.effectiveRole(msg.BotName, msg.User, msg.Hostmask, msg.Channel)
				if ok, why := bm.pluginAllowedLevel(msg.BotName, msg.Channel, "!login", loginLvl); !ok && why == "" {
					return
				}
				if bm.denialSilenced(msg.BotName, msg.User, msg.Hostmask, msg.Channel, "login") {
					return
				}
				bm.sendReplyToSlave(msg.BotName, msg.Channel, msg.User+": "+YnMLang.PickForNick(msg.User, "🔐 Bejelentkezés csak privátban a botnak: login <felhasználónév> <jelszó>", "🔐 Autentificare doar în privat la bot: login <utilizator> <parolă>", "🔐 Log in privately to the bot only: login <username> <password>", "🔐 Вход только в личном сообщении боту: login <имя> <пароль>", "🔐 Melde dich nur privat beim Bot an: login <username> <password>"))
				return
			}
			bm.handleLoginCommand(msg.BotName, msg.Channel, msg.User, msg.Hostmask, msg.Message)
			// Azonosítás után autovoice újraellenőrzés minden ismert csatornára.
			bm.applySlaveAutoVoiceEverywhere(msg.BotName, msg.User, msg.Hostmask)
			return
		}
		if cmdName == "logout" || strings.EqualFold(strings.TrimSpace(msg.Message), "logout") {
			bm.handleLogoutCommand(msg.BotName, msg.Channel, msg.User, msg.Hostmask)
			// Kijelentkezés után a jog csökkenhet: +v levétele, ha már nem jár.
			bm.applySlaveAutoVoiceEverywhere(msg.BotName, msg.User, msg.Hostmask)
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
		if gateCmd != "" && bm.denialSilenced(msg.BotName, msg.User, msg.Hostmask, gateChannel, gateCmd) {
			log.Printf("🔇 Jog nélküli parancs némítva (már szóltunk egyszer): %s %s %s", msg.BotName, msg.User, gateCmd)
			return
		}
		if cmdName == "whoami" || cmdName == "session" || cmdName == "auth" || gateCmd == "whoami" {
			username, role, whoLvl := bm.effectiveRole(msg.BotName, msg.User, msg.Hostmask, gateChannel)
			if ok, _ := bm.pluginAllowedLevel(msg.BotName, gateChannel, "!whoami", whoLvl); !ok {
				return // all-off default: csend usernek, owner mehet
			}
			if username == "" {
				bm.sendUserReply(msg.BotName, replyChannel, msg.User, msg.Hostmask, msg.User+": "+YnMLang.PickForNick(msg.User, "🔐 Nem vagy bejelentkezve ezen a hálózaton. Privátban: login <felhasználónév> <jelszó>", "🔐 Nu ești autentificat pe această rețea. În privat: login <utilizator> <parolă>", "🔐 You are not logged in on this network. Privately: login <username> <password>", "🔐 Вы не вошли в этой сети. В личном сообщении: login <имя> <пароль>", "🔐 Du bist in diesem Netzwerk nicht angemeldet. Privat: login <username> <password>"))
			} else {
				if role == "" {
					role = "user"
				}
				bm.sendUserReply(msg.BotName, replyChannel, msg.User, msg.Hostmask, fmt.Sprintf(YnMLang.PickForNick(msg.User, "%s: 🔐 %s, jog itt: %s", "%s: 🔐 %s, drepturi aici: %s", "%s: 🔐 %s, rights here: %s", "%s: 🔐 %s, права здесь: %s", "%s: 🔐 %s, Rechte hier: %s"), msg.User, username, role))
			}
			return
		}
		if isPrivate && cmdName == "" {
			// Private chat that is not a known command: no dispatch
			// (no XP/chat plugins in DM), same as before.
			return
		}
		// Per-bot/per-channel plugin switches + scoped minimum level.
		// Inaktív plugin csatornában csend (owner kivétel, de a
		// master-only parancsok ownernek is tiltottak slave-ről).
		if cmdName != "" {
			username, _, lvl := bm.effectiveRole(msg.BotName, msg.User, msg.Hostmask, gateChannel)
			if masterOnlyCommands[cmdName] {
				if bm.markDenialNotice(msg.BotName, msg.User, msg.Hostmask) {
					bm.sendUserReply(msg.BotName, replyChannel, msg.User, msg.Hostmask, YnMLang.PickForNick(msg.User, "⛔ !"+cmdName+" csak a fő YnM-Go botnál használható.", "⛔ !"+cmdName+" poate fi folosit doar la botul principal YnM-Go.", "⛔ !"+cmdName+" can only be used on the main YnM-Go bot.", "⛔ !"+cmdName+" можно использовать только у основного бота YnM-Go.", "⛔ !"+cmdName+" kann nur auf dem Haupt-YnM-Go-Bot verwendet werden."))
				}
				return
			}
			minLevel, knownLevel := commandMinLevel[cmdName]
			if key := command.PluginFor(cmdName); key != "" && bm.adminPlugin != nil && bm.adminPlugin.Db != nil {
				if plvl, ok, err := bm.adminPlugin.Db.PluginScopeMinLevel(msg.BotName, gateChannel, key); err == nil && ok {
					minLevel, knownLevel = plvl, true
					if floor := command.FloorFor(cmdName); minLevel < floor {
						minLevel = floor
					}
				}
			}
			if floor := command.FloorFor(cmdName); floor > minLevel {
				minLevel, knownLevel = floor, true
			}
			if lvl < 4 {
				if ok, _ := bm.pluginAllowedLevel(msg.BotName, gateChannel, msg.Message, lvl); !ok {
					return
				}
				registered := username != "" || lvl > 0
				// Sima usernek a bot csak !pingre reagál (ahol
				// engedélyezve van) + saját-fiók parancsokra;
				// minden másra csend (Márkus, 2026-12-31).
				if lvl == 0 && !slaveVisitorCommands[cmdName] &&
					!(registered && slaveRegisteredCommands[cmdName]) {
					return
				}
			}
			// Sima user rate limit user-szintű parancsra (ping/help
			// a saját handlerében számol; alap/saját-fiók limit nélkül).
			if lvl == 0 && knownLevel && minLevel == 0 &&
				!slaveVisitorCommands[cmdName] && !slaveRegisteredCommands[cmdName] &&
				bm.adminPlugin != nil && bm.adminPlugin.Db != nil {
				identity := msg.Hostmask
				if identity == "" {
					identity = bm.getSlaveUserHostmask(msg.BotName, replyChannel, msg.User)
				}
				if res, err := bm.adminPlugin.Db.GuestRateCheck(msg.BotName, identity, cmdName, time.Now()); err == nil && !res.Allowed {
					if res.Notify {
						mins := int(res.Wait.Round(time.Minute).Minutes())
						if mins < 1 {
							mins = 1
						}
						bm.sendUserReply(msg.BotName, replyChannel, msg.User, msg.Hostmask, fmt.Sprintf(YnMLang.PickForNick(msg.User,
							"%s: ⏳ Kérlek várj még kb. %d percet a következő !%s próbálkozásig.",
							"%s: ⏳ Te rog așteaptă încă aprox. %d minute până la următoarea încercare !%s.",
							"%s: ⏳ Please wait about %d more minute(s) before the next !%s attempt.",
							"%s: ⏳ Подождите ещё примерно %d мин. до следующей попытки !%s.", "%s: ⏳ Bitte warte noch etwa %d Minute(n) vor dem nächsten !%s-Versuch."), msg.User, mins, cmdName))
					}
					return
				}
			}
			if knownLevel && minLevel > 0 && !bm.hasLevel(msg.BotName, msg.User, msg.Hostmask, gateChannel, minLevel) {
				min := minLevel
				if bm.markDenialNotice(msg.BotName, msg.User, msg.Hostmask) {
					bm.sendUserReply(msg.BotName, replyChannel, msg.User, msg.Hostmask, fmt.Sprintf(YnMLang.PickForNick(msg.User, "%s: ⛔ Ehhez %s jog kell ezen a szerveren/csatornában.", "%s: ⛔ Pentru asta ai nevoie de drepturi %s pe acest server/canal.", "%s: ⛔ This requires %s rights on this server/channel.", "%s: ⛔ Для этого нужны права %s на этом сервере/канале.", "%s: ⛔ Dafür sind %s-Rechte auf diesem Server/Kanal erforderlich."), msg.User, map[int]string{1: "VIP", 2: "MOD", 3: "ADMIN", 4: "OWNER"}[min]))
				}
				return
			}
		}

		// ============================================================

		// 🔐 Owner megerősítés slave hálózaton is: !owner user+pass
		// privátban 24h, veszélyes owner parancs enélkül nem fut.
		if cmdName == "owner" || ownerconfirm.Dangerous(cmdName) {
			_, _, lvl := bm.effectiveRole(msg.BotName, msg.User, msg.Hostmask, gateChannel)
			if (lvl >= 4 || (cmdName == "owner" && (strings.HasPrefix(replyChannel, "#") || strings.HasPrefix(replyChannel, "&")))) && bm.adminPlugin != nil && bm.adminPlugin.Db != nil {
				ircMsg := bm.prepareSlaveMessage(msg.BotName, replyChannel, msg.User, msg.Hostmask, msg.Message, true)
				if cmdName == "owner" {
					// Channel: password exposed -> revoke all + warn
					// visibly in the channel. Private: private reply.
					mode := YnMIrC.ReplyModePrivate
					if strings.HasPrefix(replyChannel, "#") || strings.HasPrefix(replyChannel, "&") {
						mode = YnMIrC.ReplyModeChannel
					}
					bm.sendReplyToSlaveMode(msg.BotName, replyChannel, msg.User, mode,
						ownerconfirm.HandleConfirm(bm.adminPlugin.Db, ircMsg, time.Now()))
					return
				}
				if !ownerconfirm.Confirmed(bm.adminPlugin.Db, ircMsg, time.Now()) {
					bm.sendReplyToSlaveMode(msg.BotName, replyChannel, msg.User, YnMIrC.ReplyModePrivate,
						ownerconfirm.Prompt(ircMsg, cmdName))
					return
				}
			} else if cmdName == "owner" {
				return
			}
		}

		// ✅ STATUS: főbot sor + uptime, utána a slave saját adatai.
		if bm.handleSlaveStatusCommand(msg.BotName, replyChannel, msg.User, msg.Hostmask, msg.Message) {
			return
		}

		// ✅ !msg (owner): slave nickről megy ki ezen a hálózaton,
		// a szöveg sehol nem naplózódik.
		if cmdName == "msg" {
			bm.handleSlaveMsgCommand(msg.BotName, replyChannel, msg.User, msg.Hostmask, msg.Message)
			return
		}

		// ✅ !meghivo (owner): meghívó privátba / e-mailre / nicknek
		// ezen a hálózaton; kód sehol nem naplózódik.
		if isSlaveInviteCommand(cmdName) {
			bm.handleSlaveInviteCommand(msg.BotName, replyChannel, msg.User, msg.Hostmask, msg.Message)
			return
		}

		// ✅ !register chan / !cs (owner): ChanServ/X ezen a
		// hálózaton, válasz privátban az ownernek.
		if isSlaveChanServCommand(cmdName) {
			bm.handleSlaveChanServCommand(msg.BotName, replyChannel, msg.User, msg.Hostmask, msg.Message)
			return
		}

		// ✅ !join #csatorna (owner): a slave lép be; a WhatsApp
		// join-kérelem formák (!join list/...) a pluginláncba mennek.
		if cmdName == "join" && explicitSlaveChannelArg(msg.Message) != "" {
			bm.handleSlaveJoinCommand(msg.BotName, replyChannel, msg.User, msg.Hostmask, msg.Message)
			return
		}

		// ✅ CYCLE: csatornában argumentum nélkül, privátban
		// !cycle #csatorna formában.
		if cmdName == "cycle" {
			bm.handleCycleCommand(msg.BotName, replyChannel, msg.User, msg.Hostmask, msg.Message)
			return
		}

		// ✅ UPTIME PARANCS KEZELÉSE
		if cmdName == "uptime" {
			bm.handleSlaveUptimeCommand(msg.BotName, replyChannel, msg.User, msg.Hostmask)
			return
		}

		// ✅ CHANMODE: !mode +nt csatornában, !mode #csatorna +nt privátban
		if cmdName == "mode" {
			bm.handleChanModeCommand(msg.BotName, replyChannel, msg.User, msg.Hostmask, msg.Message)
			return
		}

		// ✅ OP/HALFOP/VOICE: csatornában !o [nick], privátban
		// !o #csatorna [nick] (ugyanígy !h/!v és hosszú formák).
		if modeType, ok := map[string]string{
			"o": "o", "op": "o", "h": "h", "halfop": "h", "v": "v", "voice": "v",
		}[cmdName]; ok {
			modeChannel, modeMessage := replyChannel, msg.Message
			if isPrivate {
				arg := explicitSlaveChannelArg(msg.Message)
				if arg == "" {
					bm.sendUserReply(msg.BotName, replyChannel, msg.User, msg.Hostmask,
						"❌ Használat privátban: !"+cmdName+" #csatorna [nick]")
					return
				}
				fields := strings.Fields(msg.Message)
				modeMessage = "!" + cmdName
				if len(fields) > 2 {
					modeMessage += " " + strings.Join(fields[2:], " ")
				}
				modeChannel = arg
			}
			bm.handleModeCommand(msg.BotName, modeChannel, msg.User, msg.Hostmask, modeMessage, modeType)
			return
		}

		if cmdName == "automode" {
			bm.handleSlaveAutomodeCommand(msg.BotName, replyChannel, msg.User, msg.Hostmask, msg.Message)
			return
		}

		if cmdName == "" && !bm.pluginGroupAllowed(msg.BotName, msg.Channel, "xp") {
			return
		}
		// ✅ TOVÁBBI ÜZENETEK: csatorna csevegés és minden parancs
		// (privátban is) a pluginláncba, a válasz a kérőhöz megy
		// vissza ezen a slave-en (privátban privátban).
		if bm.pluginManager != nil {
			hostmask := msg.Hostmask
			if hostmask == "" {
				hostmask = bm.getSlaveUserHostmask(msg.BotName, replyChannel, msg.User)
			}
			isCommand := cmdName != ""
			ircMsg := bm.prepareSlaveMessage(msg.BotName, replyChannel, msg.User, hostmask, msg.Message, isCommand)
			response := bm.pluginManager.HandleMessage(ircMsg)
			if response != "" {
				if isCommand {
					bm.sendSlaveCommandResponse(msg.BotName, replyChannel, msg.User, hostmask, msg.Message, response)
				} else {
					// Normal chat (XP/welcome) answers stay in the channel.
					bm.sendMultiLineResponseMode(msg.BotName, msg.Channel, msg.User, "channel", response)
				}
			}
		}
	}
}

// handleSlaveError: slave hiba -> #YnM-Debug a fő szerveren,
// [Szerver][Nick][Error/Warn/info]: üzenet formátumban.
// Floodvédelem: azonos üzenet 60 mp-en belül egyszer, összesen
// max 6 üzenet/perc. Redaktálás kötelező.
func (bm *BotManagerPlugin) handleSlaveError(botName string, data interface{}) {
	if bm.config != nil && bm.config.DebugErrors != nil && !*bm.config.DebugErrors {
		return
	}
	channel := "#YnM-Debug"
	if bm.config != nil && strings.TrimSpace(bm.config.DebugChannel) != "" {
		channel = strings.TrimSpace(bm.config.DebugChannel)
	}
	level, text, server, nick := "Error", "", botName, botName
	if m, ok := data.(map[string]interface{}); ok {
		if v, ok := m["level"].(string); ok && v != "" {
			level = v
		}
		if v, ok := m["text"].(string); ok {
			text = v
		}
		if v, ok := m["server"].(string); ok && v != "" {
			server = v
		}
		if v, ok := m["nick"].(string); ok && v != "" {
			nick = v
		}
	}
	text = YnMIrC.RedactSecrets(text)
	if text == "" || bm.bot == nil {
		return
	}
	// Szerver címke szépítése: eu.undernet.org -> Undernet
	label := server
	low := strings.ToLower(server)
	switch {
	case strings.Contains(low, "undernet"):
		label = "Undernet"
	case strings.Contains(low, "libera"):
		label = "Libera"
	case strings.Contains(low, "ynm"):
		label = "YnM"
	}
	line := fmt.Sprintf("[%s][%s][%s]: %s", label, nick, level, text)
	// Saját szerverről érkező slave hiba: flood védelem nélkül azonnal.
	// Külső szerver (Undernet/Libera stb.) hibái védve maradnak.
	if label == "YnM" || YnMIrC.IsOwnServerHost(server) {
		log.Printf("🐞 %s", line)
		bm.bot.SendMessage(channel, line)
		return
	}
	bm.debugMu.Lock()
	if bm.debugSeen == nil {
		bm.debugSeen = make(map[string]time.Time)
	}
	now := time.Now()
	if t, ok := bm.debugSeen[line]; ok && now.Sub(t) < time.Minute {
		bm.debugMu.Unlock()
		return
	}
	cut := now.Add(-time.Minute)
	kept := bm.debugSent[:0]
	for _, t := range bm.debugSent {
		if t.After(cut) {
			kept = append(kept, t)
		}
	}
	bm.debugSent = kept
	if len(bm.debugSent) >= 6 {
		bm.debugMu.Unlock()
		log.Printf("🔇 Debug floodvédelem: %s", line)
		return
	}
	bm.debugSeen[line] = now
	bm.debugSent = append(bm.debugSent, now)
	bm.debugMu.Unlock()
	log.Printf("🐞 %s", line)
	bm.bot.SendMessage(channel, line)
}

// slaveNick is the slave bot's configured nick on its network,
// for the support !help owner alert.
func (bm *BotManagerPlugin) slaveNick(botName string) string {
	bm.mutex.RLock()
	defer bm.mutex.RUnlock()
	if bm.config != nil {
		if cfg, ok := bm.config.Slaves[botName]; ok && cfg.Nickname != "" {
			return cfg.Nickname
		}
	}
	return botName
}
