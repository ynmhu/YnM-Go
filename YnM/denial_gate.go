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
	"log"
	"strings"
	"time"

	"git.ynm.hu/markus/YnM-Go/YnMCmd"
	"git.ynm.hu/markus/YnM-Go/YnMIrC"
	"git.ynm.hu/markus/YnM-Go/YnMLang"
	"git.ynm.hu/markus/YnM-Go/YnMModule"
	"git.ynm.hu/markus/YnM-Go/internal/claudepresence"
	"git.ynm.hu/markus/YnM-Go/internal/command"
	"git.ynm.hu/markus/YnM-Go/internal/ownerconfirm"
	"git.ynm.hu/markus/YnM-Go/internal/supporthelp"
	"git.ynm.hu/markus/YnM-Go/internal/webhelp"
)

// Jogosultság-modell (Márkus, 2026-12-30):
//   - Látogató (nem regisztrált, jog nélküli): csak IRC !ping és
//     !help, plusz privát login/auth/lang/forgetpass a fiók
//     eléréséhez.
//   - Regisztrált user (fiók/hostmask/WhatsApp identitás, VIP
//     nélkül): saját-fiók parancsok (logout/setpass/chgpass/
//     setmail/addhost/delhost/replymode/lang/auth) + ping/help.
//   - Sima user (látogató és regisztrált VIP nélkül) minden
//     user-szintre (0) visszahúzott parancsot használhat
//     eszkalálódó rate limittel (1, 5, 10, 60 perc, utána
//     24 óránként, parancsonként külön; Márkus, 2026-12-30).
//     VIP+ korlátlan. Saját-fiók/alap parancsok limit nélkül.
//   - VIP (level 1) a legkisebb szolgáltatási jog: vicc, horoszkóp,
//     időjárás, emlékeztető és hasonló normál szolgáltatások.
//   - Szerverinformáció/vezérlés owner (level 4) minimum.
// Csatornában plugin csak aktiválva válaszol (owner kivétel);
// inaktív pluginra csend, hibaüzenet-spam nélkül. DM-ben minden
// parancs megy ugyanazzal a jogmodellel (Márkus, 2026-12-30):
// ha a parancs kifejezetten csatornára vonatkozik argumentummal
// (pl. !stats #szoba, !cycle #szoba), annak a csatornának az
// aktiválása és jogszintje számít; egyébként a globális plugin-
// kapcsoló és a globális jog dönt. A válasz privátban megy vissza.
// Jog nélküli próbálkozásra egyszer megy "jog kell" válasz, utána
// csend, amíg jogot nem kap (denial_notices, 24h TTL).

var denialLevelNames = map[int]string{1: "VIP", 2: "MOD", 3: "ADMIN", 4: "OWNER"}

// visitorCommands: sima user csak !pingre kap választ (ahol
// engedélyezve van, Márkus 2026-12-31), a többi a fiók
// eléréséhez kell privátban. !help sima usernek nem ad listát:
// #YnM-Go/#Help szobában segítségkérés, máshol csend.
var visitorCommands = map[string]bool{
	"ping": true, "lang": true,
	"login": true, "logout": true, "auth": true, "whoami": true,
	"session": true, "forgetpass": true,
}

// registeredCommands: regisztrált user saját-fiók parancsai.
var registeredCommands = map[string]bool{
	"setpass": true, "chgpass": true, "setmail": true,
	"addhost": true, "delhost": true,
	"replymode": true, "reply": true, "valaszmod": true, "válaszmód": true,
}

// channelExemptCommands: nem csatornához kötött parancsok (fiók,
// aktiválás-kezelés). A help/ping pluginaktiváláshoz kötött.
var channelExemptCommands = map[string]bool{
	"login": true, "logout": true, "auth": true, "whoami": true,
	"session": true, "forgetpass": true, "lang": true, "ynm": true,
	"setpass": true, "chgpass": true, "setmail": true,
	"addhost": true, "delhost": true,
}

func (pm *PluginManager) mainUserLevel(nick, hostmask, channel string) int {
	if pm.adminDB == nil {
		return 0
	}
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

// mainRegistered: regisztrált fiók-e a küldő (hostmask, login
// session vagy WhatsApp identitás alapján; nick önmagában nem elég).
func (pm *PluginManager) mainRegistered(msg YnMIrC.Message, hostmask string) bool {
	if msg.Account != "" {
		return true
	}
	if pm.adminPlugin != nil && msg.Nick != "" {
		if _, ok := pm.adminPlugin.GetLoggedInUser(msg.Nick); ok {
			return true
		}
	}
	if pm.adminDB != nil && strings.Contains(hostmask, "@") {
		if info, err := pm.adminDB.GetUserInfoByHost(YnMModule.SimplifyHostmask(hostmask)); err == nil && info != nil {
			return true
		}
	}
	return false
}

// HandleMainMessage is the main YnM-Go entry point (IRC + WhatsApp)
// with channel activation, visitor/registered/VIP/owner gating and
// the denial-once silence.
func (pm *PluginManager) HandleMainMessage(msg YnMIrC.Message) (string, YnMIrC.Message) {
	// ChanServ/X private answer to !register/!cs: forward
	// privately to the owner who asked, never dispatch it.
	if pm.forwardChanServReply(msg) {
		return "", msg
	}
	// Puppet (WhatsApp echo IRC-n) soha nem kap jogot nick/host/
	// account alapján és parancsot sem futtat. A WhatsApp felől
	// érkező valódi parancs Source="whatsapp" identitással fut.
	if msg.Source != "whatsapp" && (YnMIrC.IsPuppetSender(msg.Sender) || YnMIrC.IsPuppetSender(msg.Hostmask)) {
		msg.EffectiveLevel = 0
		msg.HasEffectiveLevel = true
		msg.Registered = false
		msg.Account = ""
		return "", msg
	}
	// Muse presence (Márkus, 2026-12-31): #Magyar messages
	// mentioning Muse queue into the Muse inbox (IRC + WhatsApp;
	// puppet echoes already returned above, so no duplicates).
	claudepresence.Observe(claudepresence.Event{
		Channel: msg.Channel, Nick: msg.Nick, Source: msg.Source,
		Command: msg.Command, Text: msg.Text, BotNick: pm.BotNick(),
		Replay: msg.Replay,
	})
	msg = pm.prepareMainMessage(msg)
	fields := strings.Fields(strings.TrimSpace(msg.Text))
	if len(fields) == 0 {
		return pm.HandleMessage(msg), msg
	}
	cmd := mainCommandName(msg.Text)
	// Bare kapu form ("kapu nyit") is a command too.
	if cmd == "kapu" && len(fields) >= 2 {
		msg.IsCommand = true
	}
	if cmd == "login" || cmd == "logout" {
		return pm.HandleMessage(msg), msg
	}
	// Web Help (Márkus, 2026-12-31): egy aktív beszélgetés, többi
	// sorban. Owner/admin sima üzenete az IRC cél szobában az
	// aktívnak megy (kód nem kell), "!close" lezár + következő
	// előrelép, "!queue"/"!web list" sor lista, "#A1"/"!web A1"
	// rejtett lehetőség. WhatsApp privátot a whatsapp plugin
	// kezeli; WhatsApp csoportból Web Help parancs nem fut.
	{
		trimmed := strings.TrimSpace(msg.Text)
		isWebCmd := len(trimmed) > 1 && (trimmed[0] == '!' || trimmed[0] == '.' || trimmed[0] == '-') && webhelp.IsWebCommand(trimmed)
		_, _, hasCode := webhelp.ParseOwnerReply(trimmed, "")
		isCodeReply := hasCode && strings.HasPrefix(trimmed, "#")
		isChan := strings.HasPrefix(msg.Channel, "#") || strings.HasPrefix(msg.Channel, "&")
		isTarget := isChan && strings.EqualFold(msg.Channel, webhelp.LoadConfig().Channel)
		isCloseQueue := webhelp.IsCloseCommand(trimmed) || webhelp.IsQueueCommand(trimmed)
		isPlain := trimmed != "" && !strings.HasPrefix(trimmed, "!") &&
			!strings.HasPrefix(trimmed, ".") && !strings.HasPrefix(trimmed, "-") &&
			!strings.HasPrefix(trimmed, "/")
		isPlainReply := isPlain && isTarget && msg.Source != "whatsapp" &&
			webhelp.HasActive(time.Now())
		if msg.Source != "whatsapp" && (isWebCmd || isCloseQueue || isPlainReply ||
			(isCodeReply && (isTarget || !isChan))) {
			hostmask := msg.Hostmask
			if hostmask == "" {
				hostmask = msg.Sender
			}
			gateChan := ""
			if isChan {
				gateChan = msg.Channel
			}
			if pm.mainUserLevel(msg.Nick, hostmask, gateChan) >= 3 {
				msg.IsCommand = true
				return pm.handleWebHelpReply(msg.Text), msg
			}
			if isWebCmd {
				return "", msg
			}
		}
	}
	if !msg.IsCommand && cmd != "whoami" && cmd != "auth" && cmd != "session" && cmd != "forgetpass" {
		// Sima csevegés (XP stb.) nem parancs.
		return pm.HandleMessage(msg), msg
	}
	hostmask := msg.Hostmask
	if hostmask == "" {
		hostmask = msg.Sender
	}
	denialScope := "main"
	denialHost := hostmask
	if msg.Source == "whatsapp" && msg.SourceID != "" {
		denialScope = "whatsapp"
		denialHost = "*!*@" + msg.SourceID + ".whatsapp"
	}
	if pm.adminDB == nil || !strings.Contains(hostmask, "@") {
		return pm.HandleMessage(msg), msg
	}

	isChannel := strings.HasPrefix(msg.Channel, "#") || strings.HasPrefix(msg.Channel, "&")
	// DM-ben a kifejezetten megnevezett csatorna (#arg) jogszintje
	// és pluginaktiválása számít; csatornában maga a csatorna.
	gateChannel := msg.Channel
	if !isChannel {
		if arg := explicitChannelArg(msg.Text); arg != "" {
			gateChannel = arg
		} else {
			gateChannel = ""
		}
	}
	level := pm.mainUserLevel(msg.Nick, hostmask, gateChannel)
	registered := level > 0 || pm.mainRegistered(msg, hostmask)
	msg.EffectiveLevel = level
	msg.HasEffectiveLevel = true
	msg.Registered = registered
	if msg.Account == "" && registered {
		if info, err := pm.adminDB.GetUserInfoByHost(YnMModule.SimplifyHostmask(hostmask)); err == nil && info != nil {
			msg.Account = info.Nick
		}
	}

	// Support !help (Márkus, 2026-12-31): #YnM-Go/#Help szobában
	// a sima !help segítségkérés, nem súgólista. A bot szól, hogy
	// várjon 1-5 percet, Márkust IRC+WhatsApp privátban értesíti.
	// Admin/owner ugyanitt a rendes súgót kapja.
	if cmd == "help" && len(fields) == 1 && isChannel && level < 3 &&
		(msg.Source == "" || msg.Source == "irc") && supporthelp.IsSupportRoom(msg.Channel) {
		network := msg.Network
		if network == "" {
			network = "irc.ynm.hu"
		}
		if pm.NotifySupportRequest(network, pm.BotNick(), msg.Channel, msg.Nick, hostmask) {
			return supporthelp.WaitText(msg.Nick), msg
		}
		return "", msg
	}

	// !sms owner <email> <üzenet> (Márkus, 2026-12-31):
	// bárki hagyhat üzenetet az ownernek, jog nélkül is,
	// flood limittel; csak privátba megy Márkusnak.
	if cmd == "sms" && (msg.Source == "" || msg.Source == "irc") {
		if email, message, ok, valid := supporthelp.ParseOwnerSMS(msg.Text); ok {
			if !valid {
				return msg.Nick + ": " + supporthelp.OwnerSMSUsage, msg
			}
			network := msg.Network
			if network == "" {
				network = "irc.ynm.hu"
			}
			return pm.NotifyOwnerSMS(network, pm.BotNick(), msg.Channel, msg.Nick, hostmask, email, message), msg
		}
	}

	// Owner megerősítés (!owner <user> <jelszó> privátban, 24h):
	// veszélyes owner parancsokhoz host-felismerés mellé kell.
	if cmd == "owner" {
		// In a channel/group ANY !owner attempt means a password may
		// have been exposed: revoke all confirmations + warn,
		// regardless of the sender's level. Private stays owner-only.
		if level < 4 && !ownerconfirm.InChannel(msg) {
			return pm.denialReply(msg, denialScope, denialHost, 4), msg
		}
		return ownerconfirm.HandleConfirm(pm.adminDB, msg, time.Now()), msg
	}

	// Globális plugin-kikapcsolás ownernél is nyer (hot reload):
	// kikapcsolt plugin parancsa senkinek nem fut, védett/alap
	// parancsok (login/help/lang/admin) kulcsa nincs kikapcsolva.
	if key := command.PluginFor(cmd); key != "" && !pm.globalPluginEnabled(key) {
		return "", msg
	}

	// Csatorna-pluginaktiválás: inaktív plugin csendben marad,
	// owner kivételével. DM-ben minden parancs megy; ha csatornát
	// nevez meg argumentumban, annak aktiválása számít, egyébként
	// csak a globális kapcsoló (fent) korlátoz.
	if level < 4 && gateChannel != "" {
		if !channelExemptCommands[cmd] && !pm.channelPluginActive(cmd, gateChannel) {
			return "", msg
		}
	}
	// DM ping csak akkor, ha szerver szinten engedélyezve van
	// (szoba-engedély DM-ben nem számít).
	if level < 4 && gateChannel == "" && cmd == "ping" && !pm.channelPluginActive(cmd, "") {
		return "", msg
	}

	// Ping csak IRC-n: WhatsApp/más felületen nem fut le.
	if cmd == "ping" && msg.Source != "" && msg.Source != "irc" {
		return "", msg
	}

	minLevel, known := YnMCmd.CommandMinLevel(cmd)
	if key := command.PluginFor(cmd); key != "" {
		// Minimum jog szerver/szoba szerint (Márkus, 2026-12-31):
		// szoba > szerver > globális panel szint.
		if lvl, ok := pm.pluginScopeMinLevel("main", gateChannel, cmd); ok {
			// Panel szint nem mehet a védett floor alá, és a
			// látogató/regisztrált korlátozást sem kerülheti meg
			// (azt lent külön érvényesítjük).
			minLevel, known = lvl, true
			if floor := command.FloorFor(cmd); minLevel < floor {
				minLevel = floor
			}
		}
	}
	// Floor akkor is érvényes, ha panelen nincs szint beállítva
	// (pl. help tábla és floor eltérése esetén a szigorúbb nyer).
	if floor := command.FloorFor(cmd); floor > minLevel {
		minLevel, known = floor, true
	}
	need := 1
	if known {
		need = minLevel
	}

	// Látogató / regisztrált korlátozás: szinttől függetlenül,
	// kivéve a user-szintre (0) visszahúzott parancsokat, amiket
	// sima user is használhat (rate limittel, lent).
	allowed := level >= 1 || visitorCommands[cmd] ||
		(registered && registeredCommands[cmd])
	if !allowed {
		// Sima usernek a bot semmire nem reagál ping/account
		// kivételével: csend, denial-spam nélkül.
		if level == 0 {
			return "", msg
		}
		need = 1
		if known && minLevel > need {
			need = minLevel
		}
		return pm.denialReply(msg, denialScope, denialHost, need), msg
	}
	if level >= 1 {
		// Jogadás után a némítás és a guest rate állapot törlődik.
		_ = pm.adminDB.ClearDenialNotice(denialScope, denialHost)
		_ = pm.adminDB.ClearGuestRate(denialScope, denialHost)
	}

	if active, err := pm.adminDB.DenialNoticeActive(denialScope, denialHost); err == nil && active {
		if level >= need {
			_ = pm.adminDB.ClearDenialNotice(denialScope, denialHost)
			log.Printf("🔊 Jogot kapott, némítás törölve: %s", msg.Nick)
		} else if !visitorCommands[cmd] && !(registered && registeredCommands[cmd]) {
			return "", msg
		}
	}

	if known && level < minLevel {
		return pm.denialReply(msg, denialScope, denialHost, minLevel), msg
	}

	// Bot-vezérlő parancs csatornában csak megszólítva
	// ("YnM-Beta restart"): megszólítás nélkül csend, hogy másik
	// bot (pl. Docker) ne reagáljon.
	if isChannel && ownerconfirm.BotControl(cmd) && !msg.AddressedToBot {
		return "", msg
	}

	// Veszélyes owner parancs: 24 órás user+pass megerősítés kell
	// a host-felismerés mellé (Márkus, 2026-12-30).
	if level >= 4 && ownerconfirm.Dangerous(cmd) &&
		!ownerconfirm.Confirmed(pm.adminDB, msg, time.Now()) {
		return ownerconfirm.Prompt(msg, cmd), msg
	}

	// Sima user rate limit minden user-szintű parancsra
	// (ping/help a saját handlerében számol, hogy ne duplázódjon;
	// saját-fiók/alap parancsok limit nélkül mennek).
	if level == 0 && known && minLevel == 0 &&
		!visitorCommands[cmd] && !registeredCommands[cmd] {
		if res, err := pm.adminDB.GuestRateCheck(denialScope, denialHost, cmd, time.Now()); err == nil && !res.Allowed {
			if res.Notify {
				mins := int(res.Wait.Round(time.Minute).Minutes())
				if mins < 1 {
					mins = 1
				}
				return fmt.Sprintf(YnMLang.PickForNick(msg.Nick,
					"%s: ⏳ Kérlek várj még kb. %d percet a következő !%s próbálkozásig.",
					"%s: ⏳ Te rog așteaptă încă aprox. %d minute până la următoarea încercare !%s.",
					"%s: ⏳ Please wait about %d more minute(s) before the next !%s attempt.",
					"%s: ⏳ Подождите ещё примерно %d мин. до следующей попытки !%s.", "%s: ⏳ Bitte warte noch etwa %d Minute(n) vor dem nächsten !%s-Versuch."), msg.Nick, mins, cmd), msg
			}
			return "", msg
		}
	}

	response := pm.HandleMessage(msg)
	if strings.Contains(response, "⛔") && level < need {
		if first, err := pm.adminDB.MarkDenialNotice(denialScope, denialHost); err == nil && !first {
			return "", msg
		}
	}
	return response, msg
}

func (pm *PluginManager) denialReply(msg YnMIrC.Message, scope, host string, need int) string {
	if first, err := pm.adminDB.MarkDenialNotice(scope, host); err == nil && !first {
		return ""
	}
	name := denialLevelNames[need]
	if name == "" {
		name = "VIP"
	}
	return fmt.Sprintf(YnMLang.PickForNick(msg.Nick,
		"%s: ⛔ Ehhez %s jog kell ezen a szerveren/csatornában.",
		"%s: ⛔ Pentru asta ai nevoie de drepturi %s pe acest server/canal.",
		"%s: ⛔ This requires %s rights on this server/channel.",
		"%s: ⛔ Для этого нужны права %s на этом сервере/канале.", "%s: ⛔ Dafür sind %s-Rechte auf diesem Server/Kanal erforderlich."), msg.Nick, name)
}
