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
	"fmt"
	"git.ynm.hu/markus/YnM-Go/YnMConfig"
	"git.ynm.hu/markus/YnM-Go/YnMIrC"
	"git.ynm.hu/markus/YnM-Go/internal/privatwatch"
	"log"
	"os"
	"strings"
	"time"
)

// Logger struktúra és metódusok
type Logger struct {
	logDir string
}

func NewLogger(logDir string) *Logger {
	return &Logger{
		logDir: logDir,
	}
}

func (l *Logger) LogMessage(msg YnMIrC.Message) {
	date := time.Now().Format("2006-01-02")
	logFile := fmt.Sprintf("%s/%s_%s.log", l.logDir, msg.Channel, date)

	file, err := os.OpenFile(logFile, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer file.Close()

	logLine := fmt.Sprintf("[%s] <%s> %s\n",
		time.Now().Format("15:04:05"),
		msg.Sender,
		redactSensitiveCommand(msg.Text))

	if _, err := file.WriteString(logLine); err != nil {
	}
}

// EventHandler struktúra és metódusok
type EventHandler struct {
	bot                 *YnMIrC.Client
	config              *YnMConfig.Config
	pluginManager       *PluginManager
	logger              *Logger
	loginSuccessHandled bool
}

func NewEventHandler(bot *YnMIrC.Client, cfg *YnMConfig.Config, pm *PluginManager, logger *Logger) *EventHandler {
	return &EventHandler{
		bot:           bot,
		config:        cfg,
		pluginManager: pm,
		logger:        logger,
	}
}

func (h *EventHandler) Setup() {
	log.Println("🔧 EventHandler Setup() - Callbacks beállítása...")
	h.bot.OnConnect = h.handleConnect
	h.bot.OnLoginSuccess = h.handleLoginSuccess
	h.bot.OnLoginFailed = h.handleLoginFailed
	h.bot.OnError = func(level, text string) {
		channel := strings.TrimSpace(h.config.DebugChannel)
		if channel == "" {
			channel = "#YnM-Debug"
		}
		h.bot.SendMessage(channel, "[YnM]["+h.bot.GetNick()+"]["+level+"]: "+text)
	}
	h.bot.OnMessage = h.handleMessage
	go func() {
		// #YnM-Go-Privat szobába indulás után belépünk (login kapu után).
		for i := 0; i < 12; i++ {
			time.Sleep(10 * time.Second)
			cfg := privatwatch.LoadConfig()
			if cfg.Enabled && h.bot.IsConnected() && !h.bot.InChannel(cfg.Channel) {
				h.bot.Join(cfg.Channel)
			}
			if h.bot.InChannel(privatwatch.LoadConfig().Channel) {
				return
			}
		}
	}()
	log.Println("✅ EventHandler Setup() befejezve")
}

func (h *EventHandler) handleConnect() {
	log.Printf("🔍 Connected. Console channel is '%s'", h.config.ConsoleChannel)
}

func (h *EventHandler) handleAuthenticationFlow() {
	// ⚠️ EZ A FÜGGVÉNY MÁR NEM HASZNÁLT
	// Az azonosítást a YnMIrC/client.go handleWelcome() kezeli
}

func (h *EventHandler) handleAutoJoinWithoutLogin() {
	h.bot.SendMessage(h.config.ConsoleChannel, "ℹ️ Nincs authentication, de autojoin engedélyezve — csatlakozás a csatornákhoz...")
	h.bot.SendMessage(h.config.ConsoleChannel, "⚠️ Nincs azonosítás, így nem garantált minden funkció működése.")
}

func (h *EventHandler) handleLoginSuccess() {
	//log.Println("🎉🎉🎉 handleLoginSuccess() MEGHÍVVA!")
	if h.loginSuccessHandled {
		//log.Println("⚠️ handleLoginSuccess már lefutott egyszer, kihagyom")
		return
	}
	h.loginSuccessHandled = true
	//log.Println("✅ loginSuccessHandled = true beállítva")

	// ⚠️ ÚJ: Sikeres auth után küldünk üzenetet
	go func() {
		time.Sleep(2 * time.Second)
		h.bot.SendMessage(h.config.ConsoleChannel, "✅ Autentikáció sikeres!")
		log.Println("📤 Sikeres auth üzenet elküldve")
	}()
}

func (h *EventHandler) handleLoginFailed(reason string) {
	log.Println("❌❌❌ handleLoginFailed() MEGHÍVVA! Reason:", reason)

	h.bot.SendMessage(h.config.ConsoleChannel, "❌ Authentication sikertelen: "+reason)
	h.bot.SendMessage(h.config.ConsoleChannel, "ℹ️ Ellenőrizd a jelszavakat és az IRC szerver beállításait")

	if h.config.AutoJoinWithoutLogin {
		h.bot.SendMessage(h.config.ConsoleChannel, "ℹ️ Autojoin engedélyezve, belépés authentication nélkül...")
		h.bot.SendMessage(h.config.ConsoleChannel, "⚠️ Nincs authentication, így nem garantált minden funkció működése.")
	}
}

func (h *EventHandler) handleMessage(msg YnMIrC.Message) {
	// Puppet-vakság védőháló: IRC puppet üzenet ide sem juthat
	// (private watch/logger sem látja). WhatsApp eredetű valódi
	// üzenet Source="whatsapp", azt nem érinti.
	if msg.Source != "whatsapp" && (YnMIrC.IsPuppetSender(msg.Sender) || YnMIrC.IsPuppetSender(msg.Hostmask)) {
		return
	}
	// #YnM-Go-Privat figyelés (Márkus, 2026-12-31): privát üzenet,
	// CTCP és kulcsszavas csatornaüzenet másolata. WhatsApp privát
	// és puppet soha nem kerül IRC-re, érzékeny parancs maszkolva.
	if msg.Source == "" || msg.Source == "irc" {
		if !msg.Replay && (msg.Command == "PRIVMSG" || msg.Command == "") &&
			!YnMIrC.IsPuppetSender(msg.Sender) && !YnMIrC.IsPuppetSender(msg.Hostmask) {
			privatwatch.Observe(privatwatch.Event{
				Network: privatwatch.NetworkLabel(msg.Network),
				BotNick: h.bot.GetNick(), Channel: msg.Channel,
				Nick: msg.Nick, Host: msg.Hostmask, Text: msg.Text,
			}, h.bot.SendMessageDirectNoRelay, func(ch string) bool {
				if h.bot.InChannel(ch) {
					return true
				}
				h.bot.Join(ch)
				return false
			})
		}
	}
	// Plugin kezelés; a válasz a felhasználó profiljában beállított
	// módban megy (private alapértelmezés, notice vagy channel).
	if response, prepared := h.pluginManager.HandleMainMessage(msg); response != "" {
		h.pluginManager.sendMainReply(prepared, response)
	}
	// Üzenet naplózása
	h.logger.LogMessage(msg)
}

func (h *EventHandler) getAuthMethod() string {
	if h.config.UseSASL {
		return "SASL"
	} else if h.config.NickServLogin { // ← JAVÍTÁS
		return "NickServ"
	}
	return "sima IRC"
}

func (h *EventHandler) retryJoinChannels() {
	// ⚠️ EZ A FÜGGVÉNY MOST MÁR NEM HASZNÁLT
	// Az azonosítást és csatornákba lépést a handleRawMessage() kezeli
	// NE HÍVD MEG SEHONNAN!

	log.Println("⚠️ retryJoinChannels() meghívva - ez már nem használt függvény!")
}

func (h *EventHandler) executeJoinChannels() {
	// ⚠️ VÉDELEM: Ellenőrizzük, hogy van-e aktív azonosítás
	if h.config.Undernet.Enabled && !h.bot.IsUndernetAuthenticated() {
		// Ha Undernet engedélyezve van, de még nincs azonosítva
		log.Println("🔒 executeJoinChannels: Undernet azonosítás még folyamatban, kihagyom")
		return
	}

	if h.config.UseSASL && !h.bot.IsLoggedIn() {
		// Ha SASL engedélyezve van, de még nincs bejelentkezve
		log.Println("🔒 executeJoinChannels: SASL azonosítás még folyamatban, kihagyom")
		return
	}

	if h.config.NickServLogin && !h.bot.IsLoggedIn() {
		log.Println("🔒 executeJoinChannels: NickServ azonosítás még folyamatban, kihagyom")
		return
	}

	log.Println("🚀 executeJoinChannels: Belépés a csatornákba...")
	time.Sleep(500 * time.Millisecond)

	// Csatornákba lépés
	for _, channel := range h.config.Channels {
		// Console channel kihagyása, mert már benne vagyunk
		if channel == h.config.ConsoleChannel {
			continue
		}

		log.Printf("📍 Joining: %s\n", channel)
		h.bot.Join(channel)
		time.Sleep(200 * time.Millisecond) // Rate limiting
	}

	h.bot.SendMessage(h.config.ConsoleChannel, "✅ Belépés az összes csatornába.")
}
