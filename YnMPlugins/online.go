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

package ynm

import (
	"git.ynm.hu/markus/YnM-Go/YnMConfig"
	"git.ynm.hu/markus/YnM-Go/YnMIrC"
	"git.ynm.hu/markus/YnM-Go/YnMModuls/discord"
	"log"
	"os"
	"strings"
	"sync"
	"time"
)

type JoinMessagePlugin struct {
	cfg                     *YnMConfig.Config
	bot                     *YnMIrC.Client
	discordAdapter          *discord.DiscordAdapter
	ircChannels             []string // Több IRC csatorna
	discordChannels         []string // Több Discord csatorna
	delay                   time.Duration
	mu                      sync.Mutex
	resolvedDetailedMessage string // részletes indok a detailed szobákba
	resolvedOnlineMessage   string // csak "Online <idő>" a többi szobába
	joinReasonPending       bool   // van törlendő data/join_reason.txt a küldések után
	enableDiscord           bool
	hasSent                 map[string]bool // Nyomon követjük mely csatornákba küldtünk már
	enabled                 bool            // hot reload: kikapcsolt példány callbackje nem küld
}

func NewJoinMessagePluginWithDiscord(bot *YnMIrC.Client, cfg *YnMConfig.Config, discordAdapter *discord.DiscordAdapter) *JoinMessagePlugin {
	// Normalizáljuk az IRC csatorna neveket (kisbetűssé)
	var ircChannels []string
	for _, channel := range cfg.JoinMessageRecipients() {
		ircChannels = append(ircChannels, strings.ToLower(channel))
	}

	// Inicializáljuk a sent tracker-t
	sentTracker := make(map[string]bool)
	for _, channel := range ircChannels {
		sentTracker[channel] = false
	}

	return &JoinMessagePlugin{
		cfg:             cfg,
		bot:             bot,
		discordAdapter:  discordAdapter,
		ircChannels:     ircChannels,
		discordChannels: cfg.JoinMessageDiscordChannels,
		delay:           cfg.JoinMessageDelay,
		enableDiscord:   cfg.Plugins.EnableJoinMessageDiscord,
		hasSent:         sentTracker,
	}
}

const joinDecoration = "∿∿🤖∿∿"
const joinReasonFile = "data/join_reason.txt"

// resolveJoinMessages összeállítja a belépő üzeneteket, egyszer: a részletes
// indokot a joinmessage_detailed_channels szobáiba, és a csak
// "Online <idő>" üzenetet minden más címzettnek.
// Ha van data/join_reason.txt nem üres tartalommal, az a részletes indok,
// különben a részletes üzenet is sima "Online <idő>". A reason fájl törlése
// a küldések után történik, a finishJoinAnnouncement hívással.
func (p *JoinMessagePlugin) resolveJoinMessages() (detailed, online string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.resolvedOnlineMessage != "" {
		return p.resolvedDetailedMessage, p.resolvedOnlineMessage
	}
	p.resolvedOnlineMessage = joinDecoration + " Online " + time.Now().Format("15:04:05")
	p.resolvedDetailedMessage = p.resolvedOnlineMessage
	if data, err := os.ReadFile(joinReasonFile); err == nil {
		reason := strings.Join(strings.Fields(string(data)), " ")
		if reason != "" {
			p.joinReasonPending = true
			if strings.HasPrefix(reason, joinDecoration) {
				p.resolvedDetailedMessage = reason
			} else {
				p.resolvedDetailedMessage = joinDecoration + " Javítás volt: " + reason
			}
		} else {
			_ = os.Remove(joinReasonFile)
		}
	}
	return p.resolvedDetailedMessage, p.resolvedOnlineMessage
}

// messageForChannel a csatornának járó belépő üzenet: részletes indok csak
// a YAML-ban detailed szobáknak, minden másnak csak "Online <idő>".
func (p *JoinMessagePlugin) messageForChannel(channel string) string {
	detailed, online := p.resolveJoinMessages()
	if p.cfg.IsJoinMessageDetailed(channel) {
		return detailed
	}
	return online
}

// finishJoinAnnouncement törli a join_reason fájlt, miután minden csatornára kiment az üzenet.
func (p *JoinMessagePlugin) finishJoinAnnouncement() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.joinReasonPending {
		_ = os.Remove(joinReasonFile)
		p.joinReasonPending = false
	}
}

// HandleMessage - Plugin interfész implementációja
func (p *JoinMessagePlugin) HandleMessage(msg YnMIrC.Message) string {
	return ""
}

// OnTick - Plugin interfész implementációja
func (p *JoinMessagePlugin) OnTick() []YnMIrC.Message {
	return nil
}

func (p *JoinMessagePlugin) Start() {
	p.mu.Lock()
	p.enabled = true
	p.mu.Unlock()
	//log.Printf("ℹ️ JoinMessage plugin elindult. IRC csatornák: %v, Discord csatornák: %v, Késleltetés: %v",
	//	p.ircChannels, p.discordChannels, p.delay)

	// Használd az OnConnect callback-et - ez biztonságosabb
	originalOnConnect := p.bot.OnConnect
	p.bot.OnConnect = func() {
		// Hívd meg az eredeti callback-et ha van
		if originalOnConnect != nil {
			originalOnConnect()
		}

		p.mu.Lock()
		enabled := p.enabled
		p.mu.Unlock()
		if !enabled {
			return
		}
		// Join message küldése MINDEN IRC csatornába
		go func() {
			time.Sleep(p.delay)
			p.mu.Lock()
			enabled := p.enabled
			p.mu.Unlock()
			if !enabled {
				return
			}

			for _, ircChannel := range p.ircChannels {
				if !p.hasSent[ircChannel] {
					message := p.messageForChannel(ircChannel)
					p.bot.SendMessage(ircChannel, message)
					log.Printf("✅ IRC csatlakozási üzenet elküldve a %s csatornába: %s", ircChannel, message)
					p.hasSent[ircChannel] = true
				}
			}

			// Discord üzenet küldése MINDEN Discord csatornába
			if p.enableDiscord && p.discordAdapter != nil && len(p.discordChannels) > 0 {
				for _, discordChannel := range p.discordChannels {
					err := p.discordAdapter.SendMessage(discordChannel, p.messageForChannel(discordChannel))
					if err != nil {
						log.Printf("❌ Discord csatlakozási üzenet küldési hiba a %s csatornába: %v", discordChannel, err)
					} else {
						log.Printf("✅ Discord csatlakozási üzenet elküldve a %s csatornába: %s", discordChannel, p.messageForChannel(discordChannel))
					}
				}
			}
			// A join_reason fájl csak az összes küldés után törlődik.
			p.finishJoinAnnouncement()
		}()
	}
}

func (p *JoinMessagePlugin) Stop() {
	p.mu.Lock()
	p.enabled = false
	for channel := range p.hasSent {
		p.hasSent[channel] = false
	}
	p.mu.Unlock()
	log.Printf("🛑 JoinMessage plugin leállt")
}

func (p *JoinMessagePlugin) handleBotJoin(channel, nick, hostmask string) {
	// Ellenőrizzük, hogy a bot saját maga csatlakozott-e
	if nick != p.bot.GetNick() {
		return
	}

	// Ellenőrizzük, hogy a csatlakozott csatorna a mi listánkban van-e
	channelLower := strings.ToLower(channel)

	for _, targetChannel := range p.ircChannels {
		if channelLower == targetChannel {
			// Megakadályozzuk többszöri küldést erre a csatornára
			if p.hasSent[targetChannel] {
				log.Printf("ℹ️ JoinMessage már elküldve a %s csatornába korábban, újraküldés kihagyva", targetChannel)
				return
			}

			log.Printf("🤖 Bot csatlakozott a %s csatornára, üzenet küldése %v késleltetéssel", targetChannel, p.delay)
			p.hasSent[targetChannel] = true

			// Várakozás a megadott ideig aszinkron módon
			go p.sendJoinMessages(targetChannel)
			break
		}
	}
}

func (p *JoinMessagePlugin) sendJoinMessages(ircChannel string) {
	time.Sleep(p.delay)

	message := p.messageForChannel(ircChannel)

	// Üzenet küldése IRC-re a megadott csatornába
	p.bot.SendMessage(ircChannel, message)
	log.Printf("✅ IRC csatlakozási üzenet elküldve a %s csatornába: %s", ircChannel, message)

	// Discord üzenet küldése MINDEN megadott Discord csatornába, ha engedélyezve van
	if p.enableDiscord && p.discordAdapter != nil && len(p.discordChannels) > 0 {
		for _, discordChannel := range p.discordChannels {
			err := p.discordAdapter.SendMessage(discordChannel, p.messageForChannel(discordChannel))
			if err != nil {
				log.Printf("❌ Discord csatlakozási üzenet küldési hiba a %s csatornába: %v", discordChannel, err)
			} else {
				log.Printf("✅ Discord csatlakozási üzenet elküldve a %s csatornába", discordChannel)
			}
		}
	}

	allSent := true
	for _, ch := range p.ircChannels {
		if !p.hasSent[ch] {
			allSent = false
		}
	}
	if allSent {
		p.finishJoinAnnouncement()
	}
}

func (p *JoinMessagePlugin) Name() string {
	return "Join Message"
}
