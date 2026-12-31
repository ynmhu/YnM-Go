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

package main

import (
	"fmt"
	"log"
	"strings"
	"time"

	"git.ynm.hu/markus/YnM-Go/internal/chanserv"
)

// In slave's commands.go, replace handleMasterCommand with this:

func (sb *SlaveBot) handleMasterCommand(msg MasterMessage) {
	log.Printf("[%s] 🔧 Executing master command: %s", sb.config.Name, msg.Action)

	switch msg.Action {
	case "cycle":
		sb.executeCycleCommand(msg.Channel, msg.DelaySeconds, msg.User)

	case "join":
		// Owner "!join #channel [key]" via master: join on this
		// network. Key (msg.Message) is never logged.
		if sb.ircClient != nil && (strings.HasPrefix(msg.Channel, "#") || strings.HasPrefix(msg.Channel, "&")) {
			if msg.Message != "" {
				sb.ircClient.SendRaw("JOIN " + msg.Channel + " " + msg.Message)
			} else {
				sb.ircClient.Join(msg.Channel)
			}
			log.Printf("[%s] ✅ JOIN %s (owner kérésre)", sb.config.Name, msg.Channel)
		}

	case "chanserv":
		// Owner !register chan / !cs via master: send to
		// ChanServ/X on this network. Message may carry a
		// generated channel password: never log it.
		if sb.ircClient != nil && msg.Channel != "" && msg.Message != "" {
			sb.ircClient.SendMessageDirect(msg.Channel, msg.Message)
			log.Printf("[%s] 📨 ChanServ parancs elküldve: %s", sb.config.Name, msg.Channel)
		}

	case "mode":
		// ✅ NEW: Generic mode handler
		// msg.Message contains the mode type: "o", "h", "v"
		modeType := msg.Message
		if modeType == "" {
			log.Printf("[%s] ❌ Mode command missing mode type", sb.config.Name)
			return
		}

		log.Printf("[%s] 🔧 Executing MODE %s for %s on %s",
			sb.config.Name, modeType, msg.User, msg.Channel)
		sb.executeModeCommand(msg.Channel, msg.User, modeType)

	default:
		log.Printf("[%s] ❌ Unknown command: %s", sb.config.Name, msg.Action)
	}
}

// ✅ NEW: Generic mode execution
func (sb *SlaveBot) executeModeCommand(channel, user, modeType string) {
	if sb.ircClient == nil {
		log.Printf("[%s] ❌ IRC client not available", sb.config.Name)
		return
	}

	sign := "+"
	modeChar := modeType
	if len(modeType) == 2 && (modeType[0] == '+' || modeType[0] == '-') {
		sign = string(modeType[0])
		modeChar = string(modeType[1])
	}
	modeName := modeChar
	switch modeChar {
	case "o":
		modeName = "OP"
	case "h":
		modeName = "HALFOP"
	case "v":
		modeName = "VOICE"
	}
	if modeChar != "o" && modeChar != "h" && modeChar != "v" {
		log.Printf("[%s] ❌ Invalid mode %q", sb.config.Name, modeType)
		return
	}
	// Csak op joggal hajtunk végre módot (autovoice +v/-v is): op nélkül
	// a szerver úgyis elutasítaná, feleslegesen nem küldjük.
	if !sb.ircClient.IsOpInChannel(channel) {
		log.Printf("[%s] ⚠️ MODE %s%s %s %s kihagyva: nincs op jogom a csatornában",
			sb.config.Name, sign, modeChar, channel, user)
		return
	}
	// A usernek bent kell lennie a csatornában.
	present := false
	for _, u := range sb.ircClient.GetChannelUsers(channel) {
		if strings.EqualFold(u, user) {
			present = true
			break
		}
	}
	if !present {
		log.Printf("[%s] ⚠️ MODE %s%s %s %s kihagyva: user nincs a csatornában",
			sb.config.Name, sign, modeChar, channel, user)
		return
	}
	// Nincs változás, nincs MODE (pl. +v már megvan, -v már nincs meg).
	currentModes := sb.ircClient.GetUserModes(channel, user)
	if sign == "+" && strings.Contains(currentModes, modeChar) {
		return
	}
	if sign == "-" && !strings.Contains(currentModes, modeChar) {
		return
	}
	modeCmd := fmt.Sprintf("MODE %s %s%s %s", channel, sign, modeChar, user)
	sb.ircClient.SendRaw(modeCmd)

	log.Printf("[%s] ✅ %s given to %s on %s", sb.config.Name, modeName, user, channel)
}

// Keep the old executeOpCommand for backward compatibility
func (sb *SlaveBot) executeOpCommand(channel, user string) {
	sb.executeModeCommand(channel, user, "o")
}

// Keep the old executeVoiceCommand for backward compatibility
func (sb *SlaveBot) executeVoiceCommand(channel, user string) {
	sb.executeModeCommand(channel, user, "v")
}

// executeCycleCommand: PART, majd delaySeconds várakozás után JOIN.
// Paraméter nélkül (0) a régi azonnali cycle (2 mp). A várakozás
// goroutine-ban megy, hogy a master-parancskezelő ne blokkoljon.
// cycleAnnounce: room-language notice before parting (Markus,
// 2026-12-31): "Cycling in 10 seconds, requested by Csibesz".
func (sb *SlaveBot) cycleAnnounce(channel string, seconds int, requester string) string {
	lang := strings.ToLower(strings.TrimSpace(sb.config.Language))
	if strings.EqualFold(channel, "#magyar") || strings.EqualFold(channel, "#csalad") {
		lang = "hu"
	}
	switch lang {
	case "hu":
		return fmt.Sprintf("🔄 Cycle %d másodperc múlva vissza, kérte: %s", seconds, requester)
	case "ro":
		return fmt.Sprintf("🔄 Cycle, revin în %d secunde, cerut de %s", seconds, requester)
	case "ru":
		return fmt.Sprintf("🔄 Cycle, вернусь через %d секунд, запросил %s", seconds, requester)
	case "de":
		return fmt.Sprintf("🔄 Cycle, ich komme in %d Sekunden zurück, angefordert von %s", seconds, requester)
	default:
		return fmt.Sprintf("🔄 Cycling in %d seconds, requested by %s", seconds, requester)
	}
}

// soleOpInChannel: bot is the only op in channel.
func (sb *SlaveBot) soleOpInChannel(channel string) bool {
	if sb.ircClient == nil || !sb.ircClient.IsOpInChannel(channel) {
		return false
	}
	for _, u := range sb.ircClient.GetChannelUsers(channel) {
		if strings.EqualFold(u, sb.ircClient.GetNick()) {
			continue
		}
		if strings.ContainsAny(sb.ircClient.GetUserModes(channel, u), "oqa") {
			return false
		}
	}
	return true
}

func (sb *SlaveBot) executeCycleCommand(channel string, delaySeconds int, requester string) {
	// Sole op: ask this network's service (ChanServ/X) BEFORE
	// parting whether op comes back on rejoin. No proven
	// regain = no cycle (Markus, 2026-12-31).
	if sb.soleOpInChannel(channel) {
		kind := chanserv.Detect(sb.config.Server, sb.config.Network, sb.config.Name)
		ids := []string{sb.ircClient.GetNick(), sb.config.SASLUser,
			sb.config.NickServNick, sb.config.UndernetUser, sb.config.Nickname}
		identity := sb.config.UndernetUser
		if identity == "" {
			identity = sb.config.SASLUser
		}
		chanserv.ExpectOpCheck(sb.config.Name, kind, channel, ids, 8*time.Second,
			func(regain bool) {
				if regain {
					sb.doCycleCommand(channel, delaySeconds, requester)
					return
				}
				log.Printf("[%s] Cycle denied %s: sole op, %s gives no op back",
					sb.config.Name, channel, kind.ServiceNick())
				sb.ircClient.SendMessage(channel,
					"❌ Nem cyclezek: egyedüli @ vagyok és "+kind.ServiceNick()+
						" szerint visszalépve nem kapnám vissza az op jogot.")
			})
		for _, q := range chanserv.OpCheckQueries(kind, channel, identity) {
			sb.ircClient.SendMessageDirect(kind.ServiceNick(), q)
		}
		sb.ircClient.SendMessage(channel, "🔎 Egyedüli @ vagyok, ellenőrzöm "+
			kind.ServiceNick()+"nél kilépés előtt, visszakapom-e az op jogot…")
		return
	}
	sb.doCycleCommand(channel, delaySeconds, requester)
}

func (sb *SlaveBot) doCycleCommand(channel string, delaySeconds int, requester string) {
	if delaySeconds < 0 {
		delaySeconds = 0
	}
	if delaySeconds > 300 {
		delaySeconds = 300
	}
	wait := time.Duration(delaySeconds) * time.Second
	if wait < 2*time.Second {
		wait = 2 * time.Second
	}
	log.Printf("[%s] 🔄 Executing CYCLE for channel: %s (vissza %s múlva)", sb.config.Name, channel, wait)

	if sb.ircClient == nil {
		return
	}
	secs := int(wait / time.Second)
	// Márkus (2026-12-31): nem szobai üzenet, hanem PART reason.
	reason := "Cycle"
	if requester != "" {
		reason = sb.cycleAnnounce(channel, secs, requester)
	}
	// Console watchdog must not rejoin after 2s during the wait.
	sb.ircClient.HoldRejoin(channel, wait+5*time.Second)
	go func() {
		sb.ircClient.Part(channel, reason)
		time.Sleep(wait)
		sb.ircClient.Join(channel)
		log.Printf("[%s] ✅ CYCLE completed for %s", sb.config.Name, channel)
	}()
}

// syncChannels applies a panel save immediately: removed/disabled channels
// are parted, added/enabled channels are joined, and the console channel
// is never parted. Channel keys are never logged.
func (sb *SlaveBot) syncChannels(msg MasterMessage) {
	data, _ := msg.Data.(map[string]interface{})
	console, _ := data["console"].(string)
	console = strings.TrimSpace(console)
	if console == "" {
		console = strings.TrimSpace(msg.Channel)
	}
	parseJoins := func(key string) []ChildChannel {
		var out []ChildChannel
		items, _ := data[key].([]interface{})
		for _, item := range items {
			m, _ := item.(map[string]interface{})
			name, _ := m["name"].(string)
			channelKey, _ := m["key"].(string)
			name = strings.TrimSpace(name)
			if strings.HasPrefix(name, "#") || strings.HasPrefix(name, "&") {
				out = append(out, ChildChannel{Name: name, Key: channelKey})
			}
		}
		return out
	}
	channels := parseJoins("channels")
	joins := parseJoins("joins")
	rejoins := parseJoins("rejoins")
	var parts []string
	if items, ok := data["parts"].([]interface{}); ok {
		for _, item := range items {
			if name, ok := item.(string); ok {
				name = strings.TrimSpace(name)
				if name != "" && !strings.EqualFold(name, console) {
					parts = append(parts, name)
				}
			}
		}
	}
	if console != "" {
		sb.config.ConsoleChannel = console
		sb.config.TopicChannel = console
		if sb.ircClient != nil {
			sb.ircClient.SetConsoleChannel(console)
		} else {
			sb.sendRawIRC("JOIN " + console)
		}
		if sb.topicUpdater != nil {
			sb.topicUpdater.SetConsoleChannel(console)
		}
	}
	if channels != nil {
		sb.config.Channels = channels
	}
	for _, part := range parts {
		if sb.ircClient != nil {
			sb.ircClient.Part(part, "Panel: csatorna törölve")
		} else {
			sb.sendRawIRC("PART " + part + " :Panel: csatorna törölve")
		}
		log.Printf("[%s] 📟 PART %s (panel mentés)", sb.config.Name, part)
	}
	joinOne := func(ch ChildChannel) {
		if sb.ircClient != nil {
			sb.ircClient.JoinWithKey(ch.Name, ch.Key)
		} else if ch.Key != "" {
			sb.sendRawIRC("JOIN " + ch.Name + " " + ch.Key)
		} else {
			sb.sendRawIRC("JOIN " + ch.Name)
		}
		log.Printf("[%s] 📟 JOIN %s (panel mentés)", sb.config.Name, ch.Name)
	}
	for _, join := range joins {
		joinOne(join)
	}
	for _, rejoin := range rejoins {
		if sb.ircClient != nil {
			sb.ircClient.Part(rejoin.Name, "Panel: csatornakulcs változott")
		} else {
			sb.sendRawIRC("PART " + rejoin.Name + " :Panel: csatornakulcs változott")
		}
		joinOne(rejoin)
	}
}
