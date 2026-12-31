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
	"encoding/json"
	"fmt"
	"log"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"git.ynm.hu/markus/YnM-Go/YnMDebug"
	"git.ynm.hu/markus/YnM-Go/YnMIrC"
	"git.ynm.hu/markus/YnM-Go/YnMLang"
	"git.ynm.hu/markus/YnM-Go/YnMModule"
)

var modeStates = make(map[string]map[string]map[string]bool)
var modeStatesMutex sync.RWMutex

func (bm *BotManagerPlugin) HandleMessage(msg YnMIrC.Message) string {
	text := msg.Text

	// ✅ SZERVER ÜZENETEK SZŰRÉSE
	if msg.Nick == "irc.ynm.hu" || strings.Contains(msg.Sender, "irc.ynm.hu") {
		return ""
	}

	// ✅ CSAK CSATORNA ÜZENETEKET KEZELJÜK A BOTMANAGERBEN!
	//   isPrivate := !strings.HasPrefix(msg.Channel, "#")
	//   if isPrivate {
	//      log.Printf("🔇 [BOTMANAGER] Privát üzenet ignorálva (socket handler dolga): %s -> %s", msg.Nick, text)
	//      return ""
	//  }

	// ✅ CSAK "!bot" PARANCSOKAT KEZELJÜK TOVÁBB
	if !strings.HasPrefix(text, "!bot") {
		return "" // ⬅️ Más parancsokat továbbengedjük
	}

	// Jogosultság: list/status admin+ (3), start/stop/restart/kill owner (4)
	if bm.adminPlugin == nil {
		return ""
	}
	nick, hostmask := YnMModule.GetEffectiveNickAndHost(bm.adminPlugin, msg.Sender)
	sub := ""
	if f := strings.Fields(text); len(f) > 1 {
		sub = f[1]
	}
	minLevel := 4
	if sub == "list" || sub == "status" {
		minLevel = 3
	}
	if !YnMModule.HasMinAdminLevelWithDB(bm.adminPlugin.Db, nick, hostmask, msg.Channel, minLevel) {
		return "⛔ A !bot parancshoz " + map[int]string{3: "Admin", 4: "Owner"}[minLevel] + " jogosultság kell."
	}

	raw := strings.TrimPrefix(text, "!")
	parts := strings.Split(raw, " ")

	if len(parts) == 0 {
		return ""
	}

	cmd := parts[0]
	args := []string{}
	if len(parts) > 1 {
		args = parts[1:]
	}

	// Aszinkron kezelés
	go func() {
		bm.HandleCommand(msg.Channel, msg.Nick, cmd, args)
	}()

	return ""
}

func (bm *BotManagerPlugin) HandleCommand(channel, nick, cmd string, args []string) {
	if cmd != "bot" {
		return
	}

	if len(args) == 0 {
		bm.bot.SendMessage(channel, "Használat: !bot <list|status|start|stop|restart|kill> [név|all]")
		return
	}

	subCmd := args[0]

	switch subCmd {
	case "list":
		bm.cmdList(channel)
	case "status":
		bm.cmdStatus(channel)
	case "start":
		if len(args) < 2 {
			bm.bot.SendMessage(channel, "Használat: !bot start <név>")
			return
		}
		bm.cmdStart(channel, args[1])
	case "stop":
		if len(args) < 2 {
			bm.bot.SendMessage(channel, "Használat: !bot stop <név>")
			return
		}
		bm.cmdStop(channel, args[1])
	case "restart":
		if len(args) < 2 {
			bm.bot.SendMessage(channel, "Használat: !bot restart <név>")
			return
		}
		bm.cmdRestart(channel, args[1])

	// ✅ ÚJ: KILL PARANCS
	case "kill":
		if len(args) < 2 {
			bm.bot.SendMessage(channel, "Használat: !bot kill <név|all>")
			return
		}

		target := args[1]
		if target == "all" {
			bm.cmdKillAll(channel)
		} else {
			bm.cmdKill(channel, target)
		}

	default:
		bm.bot.SendMessage(channel, "Ismeretlen parancs. Használat: !bot <list|status|start|stop|restart|kill>")
	}
}

// ✅ ÚJ FÜGGVÉNY: Egy slave erőszakos leállítása
func (bm *BotManagerPlugin) cmdKill(channel, name string) {
	bm.mutex.RLock()
	slave, exists := bm.slaves[name]
	bm.mutex.RUnlock()

	if !exists {
		bm.bot.SendMessage(channel, fmt.Sprintf("❌ Slave bot '%s' nem található.", name))
		return
	}

	bm.bot.SendMessage(channel, fmt.Sprintf("💀 Slave bot '%s' erőszakos leállítása...", name))

	go func() {
		err := bm.forceKillSlave(name, slave)
		if err != nil {
			bm.bot.SendMessage(channel, fmt.Sprintf("❌ Kill hiba (%s): %v", name, err))
		} else {
			bm.bot.SendMessage(channel, fmt.Sprintf("✅ Slave bot '%s' sikeresen kilőve.", name))
		}
		bm.saveState()
	}()
}

// ✅ ÚJ FÜGGVÉNY: Minden slave erőszakos leállítása
func (bm *BotManagerPlugin) cmdKillAll(channel string) {

	bm.bot.SendMessage(channel, "💀 ÖSSZES SLAVE LEÁLLÍTÁSA (pkill -9 slave)...")

	go func() {
		cmd := exec.Command("pkill", "-9", "slave")

		if err := cmd.Run(); err != nil {
			bm.bot.SendMessage(channel, "❌ Hiba a slave kilövésénél: "+err.Error())
			return
		}

		bm.bot.SendMessage(channel, "✅ Minden slave kilőve (pkill -9 slave).")
	}()
}

// ✅ ÚJ FÜGGVÉNY: Erőszakos kill megvalósítás
func (bm *BotManagerPlugin) forceKillSlave(name string, slave *ManagedSlave) error {
	log.Printf("💀 Force killing slave: %s (PID: %d)", name, slave.PID)

	// 1. Socket kapcsolat bezárása
	bm.mutex.Lock()
	if slave.Conn != nil {
		slave.Conn.Close()
		slave.Conn = nil
		log.Printf("🔌 Socket closed: %s", name)
	}
	bm.mutex.Unlock()

	// 2. Process kill
	killed := false

	// 2a. Process object használata
	if slave.Process != nil {
		log.Printf("💀 Killing via Process object: %s (PID: %d)", name, slave.PID)
		if err := slave.Process.Kill(); err != nil {
			log.Printf("⚠️ Process.Kill() hiba: %v", err)
		} else {
			killed = true
			log.Printf("✅ Process killed via object: %s", name)
		}
	}

	// 2b. PID alapú kill (ha Process object nem működött)
	if !killed && slave.PID > 0 {
		log.Printf("💀 Killing via PID: %s (PID: %d)", name, slave.PID)
		process, err := os.FindProcess(slave.PID)
		if err != nil {
			log.Printf("⚠️ FindProcess hiba: %v", err)
		} else {
			// SIGKILL használata (kill -9)
			if err := process.Signal(syscall.SIGKILL); err != nil {
				log.Printf("⚠️ SIGKILL hiba: %v", err)
			} else {
				killed = true
				log.Printf("✅ Process killed via SIGKILL: %s (PID: %d)", name, slave.PID)
			}
		}
	}

	// 2c. pkill fallback (ha minden más sikertelen)
	if !killed && slave.PID > 0 {
		log.Printf("💀 Using pkill fallback: %s", name)
		cmd := exec.Command("pkill", "-9", "-P", fmt.Sprintf("%d", slave.PID))
		if err := cmd.Run(); err != nil {
			log.Printf("⚠️ pkill hiba: %v", err)
		} else {
			killed = true
			log.Printf("✅ Process killed via pkill: %s", name)
		}
	}

	// 3. Slave törlése a nyilvántartásból
	bm.mutex.Lock()
	delete(bm.slaves, name)
	bm.mutex.Unlock()

	if killed {
		log.Printf("✅ Slave '%s' sikeresen kilőve", name)
		return nil
	} else {
		return fmt.Errorf("nem sikerült kilőni a slave bot-ot (PID: %d)", slave.PID)
	}
}

// sendReplyToSlave is the legacy channel announcement path. User command
// replies use sendReplyToSlaveMode with the profile reply mode instead.
func (bm *BotManagerPlugin) sendReplyToSlave(botName, channel, reply string) {
	bm.sendReplyToSlaveMode(botName, channel, "", "channel", reply)
}

func (bm *BotManagerPlugin) registerSlaveConnection(botName string, conn net.Conn) {
	bm.mutex.Lock()
	defer bm.mutex.Unlock()

	slave, exists := bm.slaves[botName]
	if exists {
		if slave.Conn != nil {
			log.Printf("🔄 Régi kapcsolat lezárása: %s", botName)
			slave.Conn.Close()
		}
		slave.Conn = conn
		slave.LastSeen = time.Now()
		slave.IRCConnected = false
		slave.HealthFails = 0
		slave.HealthAlerted = false
		slave.Stopping = false
		slave.Status = "running"
		log.Printf("✅ Futó slave újracsatlakozott: %s (PID: %d)", botName, slave.PID)
	} else {
		if cfg, configExists := bm.config.Slaves[botName]; configExists {
			bm.slaves[botName] = &ManagedSlave{
				Name:      botName,
				Config:    cfg,
				PID:       0,
				Status:    "running",
				StartedAt: time.Now(),
				Conn:      conn,
				LastSeen:  time.Now(),
			}
			log.Printf("✅ Új slave regisztrálva: %s", botName)
		} else {
			log.Printf("⚠️ Ismeretlen slave próbál regisztrálni: %s", botName)
			conn.Close()
			return
		}
	}

	go bm.saveState()
}

func (bm *BotManagerPlugin) handleStatusUpdate(botName string, data interface{}) {
	bm.mutex.Lock()
	defer bm.mutex.Unlock()

	slave, exists := bm.slaves[botName]
	if exists {
		slave.Status = "running"
		log.Printf("📊 Status update: %s - %v", botName, data)
	} else {
		log.Printf("⚠️ Status update ismeretlen slave botról: %s", botName)
	}
}

func (bm *BotManagerPlugin) handleLoginCommand(botName, channel, user, hostmask, message string) {
	log.Printf("🔐 Login attempt - bot: %s, sender: %s, hostmask: %s, message: %s",
		botName, user, hostmask, redactLogin(message))

	parts := strings.Fields(message)

	if len(parts) < 3 {
		bm.sendLoginResponse(botName, channel, user, false, YnMLang.PickForNick(user, "Használat: login <felhasználónév> <jelszó>", "Utilizare: login <utilizator> <parolă>", "Usage: login <username> <password>", "Использование: login <имя> <пароль>", "Verwendung: login <username> <password>"))
		return
	}

	targetUsername := parts[1]
	password := strings.Join(parts[2:], " ")

	log.Printf("🔐 Login details - username: %s (password not logged)", targetUsername)

	if bm.loginRateLimited(botName, hostmask) {
		bm.sendLoginResponse(botName, channel, user, false, YnMLang.PickForNick(user, "Túl sok sikertelen próbálkozás, várj 10 percet.", "Prea multe încercări eșuate, așteaptă 10 minute.", "Too many failed attempts, wait 10 minutes.", "Слишком много неудачных попыток, подождите 10 минут.", "Zu viele fehlgeschlagene Versuche, warte 10 Minuten."))
		return
	}
	if bm.adminPlugin != nil {
		// Canonical account name (markus -> Markus), password check on it.
		canonical := targetUsername
		if info, err := bm.adminPlugin.Db.GetUserInfoByNick(targetUsername); err == nil && info != nil {
			canonical = info.Nick
		}
		valid, err := bm.adminPlugin.Db.VerifyPassword(canonical, password)
		YnMDebug.AuthAttempt("IRC/"+botName, canonical, len(password), hostmask, err == nil && valid)
		if err != nil || !valid {
			bm.recordLoginFail(botName, hostmask)
			log.Printf("🔐 ❌ Sikertelen login: %s as %s on %s", user, canonical, botName)
			bm.sendLoginResponse(botName, channel, user, false, YnMLang.PickForNick(user, "Hibás felhasználónév vagy jelszó!", "Utilizator sau parolă greșită!", "Wrong username or password!", "Неверное имя пользователя или пароль!", "Falscher Benutzername oder falsches Passwort!"))
			return
		}
		bm.clearLoginFails(botName, hostmask)
		bm.mutex.RLock()
		cfg := bm.config.Slaves[botName]
		bm.mutex.RUnlock()
		network := cfg.NetworkName(botName)
		bm.setSession(botName, network, canonical, user, hostmask)
		bm.clearDenialNotice(botName, user, hostmask)
		hostSaved := false
		if cfg.RememberHostEnabled() {
			// Márkus kérése: bejelentkezés után mentse a hostot a fiókhoz,
			// így legközelebb host alapján is ugyanaz a (globális) jog jár.
			if err := bm.adminPlugin.Db.AddUserHost(canonical, YnMModule.SimplifyHostmask(hostmask)); err == nil {
				hostSaved = true
			} else if strings.Contains(err.Error(), "már hozzá van adva") {
				hostSaved = true
			} else {
				log.Printf("⚠️ Host mentés sikertelen (%s/%s): %v", botName, canonical, err)
			}
		}
		_, role, _ := bm.effectiveRole(botName, user, hostmask, "")
		if role == "" {
			role = "user"
		}
		msg := fmt.Sprintf(YnMLang.PickForNick(user, "✅ Sikeres bejelentkezés %s felhasználóként ezen a hálózaton (%s), jog: %s.", "✅ Autentificare reușită ca %s pe această rețea (%s), drepturi: %s.", "✅ Logged in successfully as %s on this network (%s), rights: %s.", "✅ Вы успешно вошли как %s в этой сети (%s), права: %s.", "✅ Erfolgreich als %s in diesem Netzwerk (%s) angemeldet, Rechte: %s."), canonical, network, role)
		if hostSaved {
			msg += YnMLang.PickForNick(user, " Hostod mentve a fiókodhoz.", " Hostul tău a fost salvat în cont.", " Your host was saved to your account.", " Ваш хост сохранён в аккаунте.", " Dein Host wurde in deinem Konto gespeichert.")
		}
		bm.sendLoginResponse(botName, channel, user, true, msg)
	} else {
		bm.sendLoginResponse(botName, channel, user, false, YnMLang.PickForNick(user, "Login rendszer nem elérhető!", "Sistemul de autentificare nu este disponibil!", "Login system unavailable!", "Система входа недоступна!", "Anmeldesystem nicht verfügbar!"))
	}
}

// handleLogoutCommand - Logout parancs kezelése
func (bm *BotManagerPlugin) handleLogoutCommand(botName, channel, user, hostmask string) {
	log.Printf("🔐 Logout request from %s (%s)", user, botName)

	// ✅ owner PLUGIN SESSION TÖRLÉSE
	if bm.adminPlugin != nil {
		if session, exists := bm.getSession(botName, hostmask); exists {
			bm.deleteSession(botName, hostmask)
			log.Printf("🔐 ✅ Logout successful for %s on %s (was %s)", user, botName, session.Username)
			bm.sendLogoutResponse(botName, channel, user, true, "Sikeres kijelentkezés!")
		} else {
			log.Printf("🔐 ❌ No active session for %s", user)
			bm.sendLogoutResponse(botName, channel, user, false, YnMLang.PickForNick(user, "Nincs aktív session!", "Nu există sesiune activă!", "No active session!", "Нет активной сессии!", "Keine aktive Sitzung!"))
		}
	} else {
		log.Printf("🔐 ❌ owner plugin nincs inicializálva!")
		bm.sendLogoutResponse(botName, channel, user, false, "Logout rendszer nem elérhető!")
	}
}

// sendLoginResponse - Login válasz küldése
func (bm *BotManagerPlugin) sendLoginResponse(botName, channel, user string, success bool, message string) {
	bm.mutex.RLock()
	slave, exists := bm.slaves[botName]
	bm.mutex.RUnlock()

	if !exists || slave.Conn == nil {
		log.Printf("⚠️ Nem lehet login választ küldeni: %s (nincs kapcsolat)", botName)
		return
	}

	responseMsg := map[string]interface{}{
		"type":     "session",
		"action":   "login_response",
		"bot_name": botName,
		"user":     user,
		"channel":  channel,
		"data": map[string]interface{}{
			"success": success,
			"message": message,
		},
	}

	log.Printf("📤 Sending login response - success: %v, message: %s", success, message)

	data, err := json.Marshal(responseMsg)
	if err != nil {
		log.Printf("❌ Login response JSON marshal hiba: %v", err)
		return
	}

	data = append(data, '\n')
	_, err = bm.writeConn(slave.Conn, data)
	if err != nil {
		log.Printf("❌ Login response küldési hiba (%s): %v", botName, err)
		slave.Conn.Close()
		slave.Conn = nil
	} else {
		log.Printf("📤 Login response sent to %s", botName)
	}
}

// sendLogoutResponse - Logout válasz küldése
func (bm *BotManagerPlugin) sendLogoutResponse(botName, channel, user string, success bool, message string) {
	bm.mutex.RLock()
	slave, exists := bm.slaves[botName]
	bm.mutex.RUnlock()

	if !exists || slave.Conn == nil {
		log.Printf("⚠️ Nem lehet logout választ küldeni: %s (nincs kapcsolat)", botName)
		return
	}

	responseMsg := map[string]interface{}{
		"type":     "session",
		"action":   "logout_response",
		"bot_name": botName,
		"user":     user,
		"channel":  channel,
		"data": map[string]interface{}{
			"success": success,
			"message": message,
		},
	}

	log.Printf("📤 Sending logout response - success: %v, message: %s", success, message)

	data, err := json.Marshal(responseMsg)
	if err != nil {
		log.Printf("❌ Logout response JSON marshal hiba: %v", err)
		return
	}

	data = append(data, '\n')
	_, err = bm.writeConn(slave.Conn, data)
	if err != nil {
		log.Printf("❌ Logout response küldési hiba (%s): %v", botName, err)
		slave.Conn.Close()
		slave.Conn = nil
	} else {
		log.Printf("📤 Logout response sent to %s", botName)
	}
}

func (bm *BotManagerPlugin) cmdList(channel string) {
	bm.mutex.RLock()
	defer bm.mutex.RUnlock()

	if len(bm.config.Slaves) == 0 {
		bm.bot.SendMessage(channel, "Nincsenek konfigurált slave botok.")
		return
	}

	var lines []string
	lines = append(lines, fmt.Sprintf("📋 Elérhető slave botok (%d db):", len(bm.config.Slaves)))

	for name, cfg := range bm.config.Slaves {
		status := "🔴 offline"
		socketStatus := "❌"

		if slave, ok := bm.slaves[name]; ok {
			if slave.Status == "running" {
				status = "🟢 online"
				if slave.Conn != nil {
					socketStatus = "✅"
				}
			}
		}

		lines = append(lines, fmt.Sprintf("  • %s (%s:%d) - %s | Socket: %s",
			name, cfg.Server, cfg.Port, status, socketStatus))
	}

	for _, line := range lines {
		bm.bot.SendMessage(channel, line)
	}
}

func (bm *BotManagerPlugin) cmdStatus(channel string) {
	bm.mutex.RLock()
	defer bm.mutex.RUnlock()

	if len(bm.slaves) == 0 {
		bm.bot.SendMessage(channel, "Nincsenek futó slave botok.")
		return
	}

	for name, slave := range bm.slaves {
		uptime := time.Since(slave.StartedAt).Round(time.Second)
		socketStatus := "❌"
		if slave.Conn != nil {
			socketStatus = "✅"
		}

		pidInfo := "PID: ismeretlen"
		if slave.PID > 0 {
			isAlive := "🔴"
			if slave.PID > 0 {
				process, err := os.FindProcess(slave.PID)
				if err == nil {
					if err := process.Signal(syscall.Signal(0)); err == nil {
						isAlive = "🟢"
					}
				}
			}
			pidInfo = fmt.Sprintf("PID: %d %s", slave.PID, isAlive)
		}

		msg := fmt.Sprintf("🤖 %s: %s | Socket: %s | Uptime: %v | %s",
			name, slave.Status, socketStatus, uptime, pidInfo)
		bm.bot.SendMessage(channel, msg)
	}
}

func (bm *BotManagerPlugin) cmdStart(channel, name string) {
	bm.mutex.Lock()

	cfg, exists := bm.config.Slaves[name]
	if !exists {
		bm.mutex.Unlock()
		bm.bot.SendMessage(channel, fmt.Sprintf("❌ Slave bot '%s' nem található a konfigban.", name))
		return
	}
	if !cfg.IsEnabled() {
		bm.mutex.Unlock()
		bm.bot.SendMessage(channel, fmt.Sprintf("⛔ Slave bot '%s' ki van kapcsolva (enabled: false).", name))
		return
	}

	if slave, ok := bm.slaves[name]; ok && slave.Status == "running" {
		bm.mutex.Unlock()
		bm.bot.SendMessage(channel, fmt.Sprintf("⚠️ Slave bot '%s' már fut.", name))
		return
	}

	bm.mutex.Unlock()

	go func() {
		err := bm.startSlaveAsync(name, cfg)
		if err != nil {
			bm.bot.SendMessage(channel, fmt.Sprintf("❌ Slave bot indítási hiba: %v", err))
			return
		}

		bm.bot.SendMessage(channel, fmt.Sprintf("✅ Slave bot '%s' sikeresen elindult.", name))
		bm.saveState()
	}()

	bm.bot.SendMessage(channel, fmt.Sprintf("🔄 Slave bot '%s' indítása folyamatban...", name))
}

func (bm *BotManagerPlugin) startSlaveAsync(name string, cfg SlaveConfig) error {
	if err := bm.slaveChannelConflictError(name, cfg); err != nil {
		return err
	}
	if cfg.EffectiveConsoleChannel() == "" {
		return fmt.Errorf("slave '%s' nem indul el: nincs console csatornája beállítva — állítsd be a panel Multi-bot menüjében (Console chan, pl. #YnM)", name)
	}
	slaveBinary := bm.config.BinaryPath
	if slaveBinary == "" {
		if exe, err := os.Executable(); err == nil {
			slaveBinary = filepath.Join(filepath.Dir(exe), "YnMModuls", "slaves", "slave")
		}
	}
	if _, err := os.Stat(slaveBinary); err != nil {
		slaveBinary = "YnMModuls/slaves/slave"
	}

	log.Printf("🔍 [DEBUG] Starting slave process check...")
	log.Printf("   Slave binary path: %s", slaveBinary)

	if _, err := os.Stat(slaveBinary); os.IsNotExist(err) {
		log.Printf("❌ [DEBUG] Binary does not exist: %s", slaveBinary)
		return fmt.Errorf("slave bináris nem található: %s", slaveBinary)
	}

	fileInfo, err := os.Stat(slaveBinary)
	if err != nil {
		log.Printf("❌ [DEBUG] Stat error: %v", err)
		return fmt.Errorf("stat hiba: %v", err)
	}

	log.Printf("✅ [DEBUG] Binary found: %s", slaveBinary)
	log.Printf("   Size: %d bytes", fileInfo.Size())
	log.Printf("   Permissions: %s", fileInfo.Mode().String())
	log.Printf("   ModTime: %s", fileInfo.ModTime())

	absSocketPath, err := filepath.Abs(bm.socketPath)
	if err != nil {
		return fmt.Errorf("socket path abs hiba: %v", err)
	}

	log.Printf("✅ [DEBUG] Socket path: %s", absSocketPath)

	// Child config: only enabled channels (with keys), auth fields included.
	// Written 0600 below and removed after start; secrets never logged.
	type childChannel struct {
		Name string `json:"name"`
		Key  string `json:"key,omitempty"`
	}
	var childChannels []childChannel
	for _, ch := range cfg.Channels {
		if ch.IsEnabled() {
			childChannels = append(childChannels, childChannel{Name: ch.Name, Key: ch.Key})
		}
	}
	configWithName := map[string]interface{}{
		"name": name, "network": cfg.NetworkName(name),
		"server": cfg.Server, "port": cfg.Port, "ssl": cfg.UseTLS(), "tls": cfg.UseTLS(),
		"nickname": cfg.Nickname, "username": cfg.Username, "realname": cfg.Realname,
		"channels": childChannels, "language": cfg.Language,
		"server_password": cfg.ServerPassword,
		"sasl_user":       cfg.SASLUser, "sasl_pass": cfg.SASLPass,
		"nickserv_bot": cfg.NickServBot, "nickserv_nick": cfg.NickServNick, "nickserv_pass": cfg.NickServPass,
		"undernet_user": cfg.UndernetUser, "undernet_pass": cfg.UndernetPass, "undernet_modes": cfg.UndernetModes,
		"login_before_join": cfg.LoginBeforeJoinEnabled(),
		"topic_channel":     cfg.TopicChannel, "console_channel": cfg.EffectiveConsoleChannel(), "topic_update_interval": cfg.TopicUpdateInterval, "web_url": bm.effectiveSlaveWebURL(cfg),
	}
	configData, err := json.Marshal(configWithName)
	if err != nil {
		return fmt.Errorf("config JSON hiba: %v", err)
	}

	// ✅ Config fájl a data/ mappába
	configFile := filepath.Join(bm.dataDir, fmt.Sprintf("slave_%s_config.json", name))
	if err := os.WriteFile(configFile, configData, 0600); err != nil {
		return fmt.Errorf("config fájl írási hiba: %v", err)
	}

	log.Printf("📝 [DEBUG] Config file created: %s", configFile)

	// ✅ DEBUG: Logoljuk ki a config tartalmat
	log.Printf("📋 [DEBUG] Config content:")
	log.Printf("   TopicChannel: '%s'", cfg.TopicChannel)
	log.Printf("   TopicUpdateInterval: '%s'", cfg.TopicUpdateInterval)

	cmd := exec.Command(slaveBinary,
		"-config", configFile,
		"-socket", absSocketPath,
		"-name", name)

	if wd, err := os.Getwd(); err == nil {
		cmd.Dir = wd
	}
	cmd.Env = os.Environ()

	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	log.Printf("🚀 [DEBUG] Executing command:")
	log.Printf("   Command: %s", cmd.Path)
	log.Printf("   Args: %v", cmd.Args)
	log.Printf("   Dir: %s", cmd.Dir)

	err = cmd.Start()
	if err != nil {
		log.Printf("❌ [DEBUG] Command start failed: %v", err)
		log.Printf("❌ [DEBUG] Error type: %T", err)

		if pathErr, ok := err.(*os.PathError); ok {
			log.Printf("❌ [DEBUG] PathError details: Op=%s, Path=%s, Err=%v",
				pathErr.Op, pathErr.Path, pathErr.Err)
		}

		os.Remove(configFile)
		return fmt.Errorf("process indítási hiba: %v", err)
	}

	log.Printf("✅ [DEBUG] Slave process started successfully!")
	log.Printf("   PID: %d", cmd.Process.Pid)

	bm.mutex.Lock()
	bm.slaves[name] = &ManagedSlave{
		Name:      name,
		Config:    cfg,
		PID:       cmd.Process.Pid,
		Status:    "running",
		StartedAt: time.Now(),
		Process:   cmd.Process,
	}
	bm.mutex.Unlock()

	log.Printf("📝 [DEBUG] Slave registered in manager: %s", name)

	// Auto-restart if the slave process dies (not on intentional stop).
	go func() {
		err := cmd.Wait()
		bm.mutex.Lock()
		slave, ok := bm.slaves[name]
		intentional := bm.shuttingDown || !ok || slave.Stopping || slave.PID != cmd.Process.Pid
		if ok && slave.PID == cmd.Process.Pid {
			slave.Conn = nil
			slave.IRCConnected = false
			slave.Status = "offline"
		}
		bm.mutex.Unlock()
		if intentional {
			return
		}
		log.Printf("❌ Slave %s process kilépett (%v), auto-restart 5 mp múlva", name, err)
		time.Sleep(5 * time.Second)
		bm.restartSlaveQuiet(name)
	}()

	// ✅ NE TÖRÖLJÜK AZONNAL - várjunk 30 mp-et
	go func() {
		time.Sleep(30 * time.Second)
		if err := os.Remove(configFile); err == nil {
			log.Printf("🧹 [DEBUG] Config file cleaned: %s", configFile)
		}
	}()

	return nil
}

func (bm *BotManagerPlugin) cmdStop(channel, name string) {
	bm.mutex.RLock()

	_, exists := bm.slaves[name]
	if !exists {
		bm.mutex.RUnlock()
		bm.bot.SendMessage(channel, fmt.Sprintf("❌ Slave bot '%s' nem fut.", name))
		return
	}

	bm.mutex.RUnlock()

	go func() {
		err := bm.stopSlaveAsync(name)
		if err != nil {
			bm.bot.SendMessage(channel, fmt.Sprintf("❌ Slave bot leállítási hiba: %v", err))
			return
		}

		bm.bot.SendMessage(channel, fmt.Sprintf("✅ Slave bot '%s' sikeresen leállt.", name))
		bm.saveState()
	}()

	bm.bot.SendMessage(channel, fmt.Sprintf("🔄 Slave bot '%s' leállítása folyamatban...", name))
}

func (bm *BotManagerPlugin) stopSlaveAsync(name string) error {
	bm.mutex.Lock()
	defer bm.mutex.Unlock()

	slave, exists := bm.slaves[name]
	if !exists {
		return fmt.Errorf("slave bot nem található")
	}

	slave.Stopping = true
	log.Printf("🛑 Stopping slave bot '%s'", name)

	if slave.Conn != nil {
		slave.Conn.Close()
		slave.Conn = nil
	}

	if slave.Process != nil {
		log.Printf("   Killing process via Process object (PID: %d)", slave.PID)
		if err := slave.Process.Kill(); err != nil {
			log.Printf("⚠️ Process kill hiba: %v", err)
		}
	} else if slave.PID > 0 {
		log.Printf("   Killing process via PID (PID: %d)", slave.PID)
		process, err := os.FindProcess(slave.PID)
		if err != nil {
			log.Printf("⚠️ Process find error: %v", err)
		} else {
			if err := process.Kill(); err != nil {
				log.Printf("⚠️ PID kill error: %v", err)
			} else {
				log.Printf("✅ Process killed via PID: %d", slave.PID)
			}
		}
	} else {
		log.Printf("⚠️ No PID available for slave: %s", name)
	}

	delete(bm.slaves, name)

	go bm.saveState()

	log.Printf("✅ Slave bot '%s' stopped", name)
	return nil
}

func (bm *BotManagerPlugin) cmdRestart(channel, name string) {
	bm.bot.SendMessage(channel, fmt.Sprintf("🔄 Slave bot '%s' újraindítása...", name))

	err := bm.stopSlaveAsync(name)
	if err != nil {
		bm.bot.SendMessage(channel, fmt.Sprintf("❌ Leállítási hiba: %v", err))
		return
	}

	time.Sleep(2 * time.Second)

	bm.mutex.RLock()
	cfg, exists := bm.config.Slaves[name]
	bm.mutex.RUnlock()

	if !exists {
		bm.bot.SendMessage(channel, fmt.Sprintf("❌ Slave bot '%s' config nem található.", name))
		return
	}

	go func() {
		err := bm.startSlaveAsync(name, cfg)
		if err != nil {
			bm.bot.SendMessage(channel, fmt.Sprintf("❌ Indítási hiba: %v", err))
			return
		}
		bm.bot.SendMessage(channel, fmt.Sprintf("✅ Slave bot '%s' újraindult.", name))
		bm.saveState()
	}()
}

func (bm *BotManagerPlugin) autoStartSlaves() {
	for name, cfg := range bm.config.Slaves {
		if cfg.AutoStart && cfg.IsEnabled() {
			bm.mutex.RLock()
			slave, exists := bm.slaves[name]
			alreadyRunning := exists && slave.Status == "running"
			bm.mutex.RUnlock()

			if !alreadyRunning {
				log.Printf("🚀 Auto-start: %s", name)
				go func(n string, c SlaveConfig) {
					if err := bm.startSlaveAsync(n, c); err != nil {
						log.Printf("❌ Auto-start hiba (%s): %v", n, err)
					} else {
						log.Printf("✅ Auto-start sikeres: %s", n)
					}
				}(name, cfg)
			} else {
				log.Printf("ℹ️ Slave %s már fut, auto-start kihagyva", name)
			}
		}
	}
}

func (bm *BotManagerPlugin) loadState() {
	data, err := os.ReadFile(bm.stateFile)
	if err != nil {
		if !os.IsNotExist(err) {
			log.Printf("⚠️ State fájl betöltési hiba: %v", err)
		}
		return
	}

	var state StateFile
	if err := json.Unmarshal(data, &state); err != nil {
		log.Printf("⚠️ State JSON parse hiba: %v", err)
		return
	}

	bm.mutex.Lock()
	defer bm.mutex.Unlock()

	for name, slaveState := range state.Slaves {
		if cfg, exists := bm.config.Slaves[name]; exists {
			isRunning := false
			if slaveState.PID > 0 {
				process, err := os.FindProcess(slaveState.PID)
				if err == nil {
					if err := process.Signal(syscall.Signal(0)); err == nil {
						isRunning = true
						log.Printf("📥 Futó slave felismerve: %s (PID: %d)", name, slaveState.PID)
					}
				}
			}

			if isRunning {
				bm.slaves[name] = &ManagedSlave{
					Name:      name,
					Config:    cfg,
					PID:       slaveState.PID,
					Status:    "running",
					StartedAt: slaveState.StartedAt,
					Process:   nil,
					Conn:      nil,
				}
				log.Printf("✅ Futó slave betöltve state-ből: %s (PID: %d)", name, slaveState.PID)
			} else {
				log.Printf("ℹ️ Slave %s nem fut, state törlése", name)
			}
		}
	}

	log.Printf("📥 State betöltve: %d futó slave", len(bm.slaves))
}

func (bm *BotManagerPlugin) saveState() {
	bm.mutex.RLock()
	defer bm.mutex.RUnlock()

	state := StateFile{
		Slaves: make(map[string]SlaveState),
	}

	for name, slave := range bm.slaves {
		state.Slaves[name] = SlaveState{
			Name:            name,
			PID:             slave.PID,
			Status:          slave.Status,
			SocketConnected: slave.Conn != nil,
			StartedAt:       slave.StartedAt,
		}
	}

	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		log.Printf("❌ State JSON marshal hiba: %v", err)
		return
	}

	if err := os.WriteFile(bm.stateFile, data, 0644); err != nil {
		log.Printf("❌ State fájl írási hiba: %v", err)
		return
	}
}

func (bm *BotManagerPlugin) handleModeCommand(botName, channel, user, hostmask, message, modeType string) {
	log.Printf("🔧 Mode command: %s (type: %s)", message, modeType)

	parts := strings.Fields(message)
	targetUser := user

	if len(parts) >= 2 {
		targetUser = parts[1]
	}

	log.Printf("🔧 Mode toggle: %s -> %s on %s", user, targetUser, channel)

	// ✅ Simplify hostmask BEFORE permission check
	simplifiedHostmask := YnMModule.SimplifyHostmask(hostmask)
	log.Printf("🔍 Permission check - Original: %s, Simplified: %s", hostmask, simplifiedHostmask)

	// Scoped rights: global OR server-global (this bot, any channel) OR
	// channel grant (this bot+channel). !o/!h = mod+, !v = vip+.
	minLevel := 2
	if modeType == "v" {
		minLevel = 1
	}
	username, role, level := bm.effectiveRole(botName, user, hostmask, channel)
	if level < minLevel {
		log.Printf("❌ No permission for mode %s on %s/%s: %s (user=%s role=%s)", modeType, botName, channel, simplifiedHostmask, username, role)
		if bm.markDenialNotice(botName, user, hostmask) {
			bm.sendUserReply(botName, channel, user, hostmask, fmt.Sprintf("%s: ⛔ Ehhez %s jog kell ezen a szerveren/csatornában. Privátban jelentkezz be: login <felhasználónév> <jelszó>", user, map[int]string{1: "VIP", 2: "MOD"}[minLevel]))
		}
		return
	}
	log.Printf("✅ Permission granted for mode %s on %s/%s: %s (%s/%s)", modeType, botName, channel, user, username, role)

	// ✅ CHECK CURRENT STATE
	modeStatesMutex.Lock()

	// Initialize maps if needed
	stateKey := strings.ToLower(botName) + "|" + strings.ToLower(channel)
	if modeStates[stateKey] == nil {
		modeStates[stateKey] = make(map[string]map[string]bool)
	}
	if modeStates[stateKey][targetUser] == nil {
		modeStates[stateKey][targetUser] = make(map[string]bool)
	}

	// Toggle state
	currentState := modeStates[stateKey][targetUser][modeType]

	// ✅ FIX: Ha még nincs beállítva (első használat), akkor az első legyen +mode
	newState := true
	if currentState {
		newState = false
	}

	modeStates[stateKey][targetUser][modeType] = newState

	modeStatesMutex.Unlock()

	// ✅ SEND ONLY ONE MODE COMMAND
	modePrefix := "+"
	if !newState {
		modePrefix = "-"
	}

	commandMsg := map[string]interface{}{
		"type":     "command",
		"action":   "mode",
		"bot_name": botName,
		"channel":  channel,
		"user":     targetUser,
		"message":  fmt.Sprintf("%s%s", modePrefix, modeType),
	}

	bm.sendCommandToSlave(botName, commandMsg)
	log.Printf("📤 Mode toggle sent: %s%s for %s on %s (new state: %v)",
		modePrefix, modeType, targetUser, channel, newState)
}

// effectiveSlaveWebURL: slave saját web_url értéke, különben a fő bot
// ynm.yaml WebURL kulcsa (slaves.yaml melletti fájlból), különben üres
// (a slave ilyenkor az alapértelmezett linket használja).
func (bm *BotManagerPlugin) effectiveSlaveWebURL(cfg SlaveConfig) string {
	if strings.TrimSpace(cfg.WebURL) != "" {
		return strings.TrimSpace(cfg.WebURL)
	}
	mainCfg := filepath.Join(filepath.Dir(bm.configPath), "ynm.yaml")
	data, err := os.ReadFile(mainCfg)
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(data), "\n") {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "WebURL:") {
			v := strings.TrimSpace(strings.TrimPrefix(t, "WebURL:"))
			v = strings.Trim(v, "\"'")
			if i := strings.Index(v, " #"); i >= 0 {
				v = strings.TrimSpace(v[:i])
			}
			return v
		}
	}
	return ""
}
