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

package YnMCmd

import (
	"fmt"
	"git.ynm.hu/markus/YnM-Go/YnMAdmin"
	"git.ynm.hu/markus/YnM-Go/YnMIrC"
	"git.ynm.hu/markus/YnM-Go/YnMModule"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

type ControlPlugin struct {
	bot                  *YnMIrC.Client
	adminPlugin          *owner.YnmAdminPlugin
	StopChan             chan struct{}
	ConfigReloadCallback func() error
	die                  *dieConfirmer
	// dieExit performs the real shutdown after a confirmed !die.
	// Injectable so tests never kill the live bot.
	dieExit func(msg YnMIrC.Message)
	// API token recovery (!apitoken / !api): confirmer plus callbacks
	// into the API plugin, wired by the plugin manager. Nil callbacks
	// mean "restart applies it". apiRotate is injectable for tests.
	apiToken   *dieConfirmer
	apiRotate  func() (string, bool, error)
	apiReload  func() error
	apiStart   func() error
	apiStop    func() error
	apiRunning func() bool
}

// SetAPICallbacks wires the API plugin into !apitoken / !api so a
// rotated token and !api on take effect without a bot restart.
func (p *ControlPlugin) SetAPICallbacks(reload, start, stop func() error, running func() bool) {
	p.apiReload = reload
	p.apiStart = start
	p.apiStop = stop
	p.apiRunning = running
}

func NewControlPlugin(bot *YnMIrC.Client, adminPlugin *owner.YnmAdminPlugin, stopChan chan struct{}) *ControlPlugin {
	p := &ControlPlugin{
		bot:         bot,
		adminPlugin: adminPlugin,
		StopChan:    stopChan,
		die:         newDieConfirmer(),
	}
	p.dieExit = p.executeDie
	return p
}

// executeDie quits IRC and exits with code 42. systemd is configured
// with RestartPreventExitStatus=42, so the bot stays down until it
// is started again from the panel (panel/website are separate
// processes and stay online).
func (p *ControlPlugin) executeDie(msg YnMIrC.Message) {
	time.Sleep(700 * time.Millisecond)
	quitMsg := "🛑 A bot leállt (!die). Panel: https://ynm-go.ynm.hu/panel.php"
	if p.bot != nil {
		if p.bot.OnQuit != nil {
			p.bot.OnQuit("YnM-Go", quitMsg)
		} else {
			p.bot.SendRaw("QUIT :" + quitMsg)
		}
	}
	time.Sleep(500 * time.Millisecond)
	if p.StopChan != nil {
		select {
		case <-p.StopChan:
		default:
			close(p.StopChan)
		}
	}
	os.Exit(42)
}

// SetConfigReloadCallback beállítja a callback függvényt a config újratöltéshez
func (p *ControlPlugin) SetConfigReloadCallback(callback func() error) {
	p.ConfigReloadCallback = callback
}

func (p *ControlPlugin) HandleMessage(msg YnMIrC.Message) string {
	// Parancs azonosítása: első szó a parancs (! . - előtaggal vagy
	// privátban előtag nélkül), a többi argumentum (pl. !die <kód>).
	fields := strings.Fields(strings.TrimSpace(msg.Text))
	if len(fields) == 0 {
		return ""
	}
	// Privát üzenet ellenőrzése (ha a csatorna megegyezik a bot nickével,
	// vagy WhatsApp DM: üres csatorna)
	isPrivate := strings.EqualFold(msg.Channel, p.bot.GetNick()) ||
		(msg.Source == "whatsapp" && msg.Channel == "")

	first := strings.ToLower(fields[0])
	var command string
	if strings.HasPrefix(first, "!") || strings.HasPrefix(first, ".") || strings.HasPrefix(first, "-") {
		command = first[1:]
	} else if isPrivate {
		command = first
	} else {
		return ""
	}
	arg := ""
	if len(fields) > 1 {
		arg = fields[1]
	}

	// Parancs ellenőrzése
	if command != "restart" && command != "die" && command != "reload" && command != "rehash" && command != "reboot" && command != "rebuild" && command != "apitoken" && command != "api" {
		return ""
	}
	if command != "die" && command != "apitoken" && command != "api" && arg != "" {
		return ""
	}

	// Csatorna ellenőrzés - kis/nagybetű érzéketlen
	// Engedélyezett: ConsoleChannel VAGY privát üzenet
	//	if !strings.EqualFold(msg.Channel, p.adminPlugin.Cfg.ConsoleChannel) &&
	//	   !isPrivate {
	//		return ""
	//	}

	// Login Check
	nick, hostmask := YnMModule.GetEffectiveNickAndHost(p.adminPlugin, msg.Sender)
	role := YnMModule.GetUserGlobalRoleWithDB(p.adminPlugin.Db, nick, hostmask)
	if role != "owner" {
		if command == "apitoken" || command == "api" {
			return apiPick(nick,
				"⛔ !"+command+": csak owner használhatja.",
				"⛔ !"+command+": doar ownerul îl poate folosi.",
				"⛔ !"+command+": only the owner can use this.",
				"⛔ !"+command+": только владелец может это использовать.", "⛔ !"+command+": Nur der Owner kann dies verwenden.")
		}
		return ""
	}

	// Válasz céljának meghatározása
	responseTarget := msg.Channel
	if isPrivate {
		responseTarget = msg.Sender // Privát üzenetre válaszoljunk a küldőnek
	}

	switch command {
	case "restart", "reboot":
		go func() {
			p.bot.SendMessage(responseTarget, "♻️ A bot újraindul… https://ynm-go.ynm.hu")
			time.Sleep(500 * time.Millisecond)
			quitMsg := "♻️ A bot újraindul… https://ynm-go.ynm.hu"
			if p.bot.OnQuit != nil {
				p.bot.OnQuit("YnM-Go", quitMsg)
			} else {
				p.bot.SendRaw("QUIT :" + quitMsg)
			}
			time.Sleep(500 * time.Millisecond)
			close(p.StopChan)
			os.Exit(0)
		}()

	case "apitoken":
		// Slave hálózatról főbot API token soha nem adható ki.
		if msg.OriginBot != "" {
			return ""
		}
		return p.handleAPIToken(msg, nick, hostmask, arg)

	case "api":
		if msg.OriginBot != "" {
			return ""
		}
		return p.handleAPICommand(msg, nick, arg)

	case "die":
		// Slave botról főbot die soha nem futhat.
		if msg.OriginBot != "" {
			return ""
		}
		// Kétlépcsős megerősítés: kód privátba, visszaírás privátba.
		// A válasz szöveget a dispatch privátban kézbesíti
		// (alwaysPrivateCommands + WhatsApp directReplyCommands).
		return p.handleDie(msg, nick, hostmask, arg)

	case "reload", "rebuild":
		go func() {
			p.bot.SendMessage(responseTarget, "⚙️ Build és újraindítás folyamatban…")
			// Folyamat futó könyvtár automatikusan
			dir, err := filepath.Abs(filepath.Dir(os.Args[0]))
			if err != nil {
				log.Printf("Hiba a working directory lekérésénél: %v", err)
				dir = "." // fallback
			}
			// PATH bővítése tipikus helyekkel
			paths := []string{"/usr/local/go/bin", "/usr/bin", "/bin"}
			os.Setenv("PATH", strings.Join(paths, ":")+":"+os.Getenv("PATH"))
			// Ellenőrizzük, hogy a go elérhető-e
			goBinary, err := exec.LookPath("go")
			if err != nil {
				p.bot.SendMessage(responseTarget, "🔴 'go' parancs nem található a PATH-ban.")
				return
			}
			// Build
			cmd := exec.Command(goBinary, "build")
			cmd.Dir = dir
			out, err := cmd.CombinedOutput()
			if err != nil {
				// Soronként küldjük a build hibákat a csatornára
				for _, line := range strings.Split(string(out), "\n") {
					line = strings.TrimSpace(line)
					if line != "" {
						p.bot.SendMessage(responseTarget, "🔴 "+line)
						time.Sleep(200 * time.Millisecond)
					}
				}
				return
			}
			p.bot.SendMessage(responseTarget, "✅ Build kész, bot újraindul… https://ynm-go.ynm.hu")
			quitMsg := "♻️ Bot reload && restart ... https://ynm-go.ynm.hu"
			if p.bot.OnQuit != nil {
				p.bot.OnQuit("YnM-Go", quitMsg)
			} else {
				p.bot.SendRaw("QUIT :" + quitMsg)
			}
			time.Sleep(500 * time.Millisecond)
			close(p.StopChan)
			os.Exit(0)
		}()

	case "rehash":
		go func() {
			p.bot.SendMessage(responseTarget, "🔧 Konfiguráció újratöltése folyamatban…")

			if p.ConfigReloadCallback == nil {
				p.bot.SendMessage(responseTarget, "🔴 Config reload callback nincs beállítva!")
				return
			}

			// Config újratöltése
			if err := p.ConfigReloadCallback(); err != nil {
				p.bot.SendMessage(responseTarget, fmt.Sprintf("✅ Nincs változá: %v", err))
				return
			}

			p.bot.SendMessage(responseTarget, "✅ Konfiguráció sikeresen újratöltve!")
		}()
	}
	return ""
}
func (p *ControlPlugin) OnTick() []YnMIrC.Message {
	return nil
}
