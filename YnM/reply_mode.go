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
	"strings"
	"time"

	"git.ynm.hu/markus/YnM-Go/YnMCmd"
	"git.ynm.hu/markus/YnM-Go/YnMIrC"
	"git.ynm.hu/markus/YnM-Go/YnMLang"
	"git.ynm.hu/markus/YnM-Go/YnMModule"
	"git.ynm.hu/markus/YnM-Go/internal/command"
)

// Sensitive commands answer privately on WhatsApp, whatever the
// profile reply mode says. On IRC the commands in this map also stay
// private; !ynm info is the exception handled by resolveReplyMode.
var alwaysPrivateCommands = map[string]bool{
	"login": true, "logout": true, "setpass": true, "chgpass": true,
	"forgetpass": true, "setmail": true, "addhost": true, "delhost": true,
	"sessiondebug": true, "debugsession": true, "web": true,
	"die": true, "szamla": true, "számla": true, "szamlak": true, "számlák": true, "viz": true, "víz": true,
	"villany": true, "aram": true, "áram": true, "gaz": true, "gáz": true, "kesz": true, "kész": true, "add": true, "join": true,
	"msg": true, "fb": true, "apitoken": true, "api": true, "owner": true,
	"meghivo": true, "meghívó": true, "invite": true,
	"register": true, "cs": true,
}

var bareCommands = map[string]bool{
	"login": true, "logout": true, "whoami": true, "auth": true,
	"session": true, "setpass": true, "chgpass": true, "forgetpass": true,
	"setmail": true, "addhost": true, "delhost": true,
	"sessiondebug": true, "debugsession": true, "owner": true,
}

// isYnmInfoCommand reports "!ynm info ..." — account data (and, for
// the owner, the WhatsApp number). WhatsApp always answers it in a
// private DM; IRC follows the user's profile reply mode, so
// !reply channel answers in the room (Márkus, 2026-12-29).
func isYnmInfoCommand(text string) bool {
	fields := strings.Fields(strings.TrimSpace(text))
	if len(fields) < 2 {
		return false
	}
	first := strings.ToLower(fields[0])
	if !strings.HasPrefix(first, "!") && !strings.HasPrefix(first, ".") && !strings.HasPrefix(first, "-") {
		return false
	}
	first = strings.TrimPrefix(first, "!")
	first = strings.TrimPrefix(first, ".")
	first = strings.TrimPrefix(first, "-")
	return first == "ynm" && strings.EqualFold(fields[1], "info")
}

// isSensitiveReplyCommand covers every command whose answer must go
// privately on WhatsApp: the always-private set plus !ynm info.
// isAIProviderCommand: owner-only AI commands. Márkus (2026-12-29):
// answers are PUBLIC, in the same WhatsApp group / IRC channel where
// the command arrived; in a private chat they stay private.
func isAIProviderCommand(text string) bool {
	switch mainCommandName(text) {
	case "muse", "claude", "deepseek", "gpt", "gemini":
		return true
	}
	return false
}

func isSensitiveReplyCommand(text string) bool {
	return alwaysPrivateCommands[mainCommandName(text)] || isYnmInfoCommand(text)
}

// resolveReplyMode is source-dependent for sensitive answers:
//   - WhatsApp: sensitive commands always answer in a private DM,
//     everything else in the group.
//   - IRC: !ynm info follows the profile reply mode (channel answers
//     in the room, notice/private stay out of it); the other sensitive
//     commands (bills, join, add, login/password, ...) stay private.
func resolveReplyMode(source, text, profileMode string) string {
	if source == "whatsapp" {
		if isSensitiveReplyCommand(text) {
			return YnMIrC.ReplyModePrivate
		}
		return YnMIrC.ReplyModeChannel
	}
	if alwaysPrivateCommands[mainCommandName(text)] {
		return YnMIrC.ReplyModePrivate
	}
	if isAIProviderCommand(text) {
		// Public answer in the originating channel (Márkus,
		// 2026-12-29); a private message has no channel, so
		// sendMainReplyText falls back to the sender nick.
		return YnMIrC.ReplyModeChannel
	}
	return YnMIrC.ReplyModeOrDefault(profileMode)
}

func mainCommandName(text string) string {
	fields := strings.Fields(strings.TrimSpace(text))
	if len(fields) == 0 {
		return ""
	}
	first := strings.ToLower(fields[0])
	first = strings.TrimPrefix(first, "!")
	first = strings.TrimPrefix(first, ".")
	first = strings.TrimPrefix(first, "-")
	return first
}

func isMainCommand(msg YnMIrC.Message, myChar string) bool {
	if msg.IsCommand {
		return true
	}
	fields := strings.Fields(strings.TrimSpace(msg.Text))
	if len(fields) == 0 {
		return false
	}
	first := fields[0]
	if strings.HasPrefix(first, "!") || strings.HasPrefix(first, "??") {
		return true
	}
	if myChar != "" && myChar != "!" && strings.HasPrefix(first, myChar) && len(first) > len(myChar) {
		return true
	}
	if (strings.HasPrefix(first, ".") || strings.HasPrefix(first, "-")) && len(first) > 1 {
		return true
	}
	return bareCommands[strings.ToLower(first)]
}

// knownMainCommand reports whether cmd is a real bot command, for
// the ambiguous forms (.cmd, -cmd, "Nick cmd", bare DM command).
// The help table is the base; plugin-mapped and a few unlisted
// commands count too.
func knownMainCommand(cmd string) bool {
	cmd = strings.ToLower(strings.TrimSpace(cmd))
	if _, known := YnMCmd.CommandMinLevel(cmd); known {
		return true
	}
	if command.PluginFor(cmd) != "" {
		return true
	}
	switch cmd {
	case "msg", "bot", "clear", "clean", "ping", "kapu", "szekelyhon", "hirek",
		"youtube", "yt", "git", "torrent", "xes0", "adduser", "deluser":
		return true
	}
	return bareCommands[cmd]
}

// normalizePrivateBare turns a bare known command in a private
// message ("help", "msg Lajos Szia", "join #szoba", "cycle #szoba")
// into canonical "!cmd ..." form. In a channel bare words stay
// chat, except the long-standing bare account commands.
func normalizePrivateBare(text string) (string, bool) {
	trimmed := strings.TrimSpace(text)
	fields := strings.Fields(trimmed)
	if len(fields) == 0 {
		return text, false
	}
	first := strings.ToLower(fields[0])
	if strings.HasPrefix(first, "!") || strings.HasPrefix(first, ".") ||
		strings.HasPrefix(first, "-") || strings.HasPrefix(first, "??") {
		return text, false
	}
	if bareCommands[first] || !knownMainCommand(first) {
		// Bare account commands (login/logout/...) keep their
		// long-standing form; their handlers expect it.
		return text, false
	}
	if len(fields) == 1 {
		return "!" + first, true
	}
	return "!" + first + " " + strings.TrimSpace(trimmed[len(fields[0]):]), true
}

func isPrivateTarget(channel string) bool {
	return !strings.HasPrefix(channel, "#") && !strings.HasPrefix(channel, "&")
}

// prepareMainMessage resolves account + reply mode for a main-network
// message and installs the delayed-reply route used by async plugins.
func (pm *PluginManager) prepareMainMessage(msg YnMIrC.Message) YnMIrC.Message {
	if msg.Network == "" {
		msg.Network = "irc.ynm.hu"
	}
	// ! . - prefixes and nick-addressed commands ("YnM-Go status")
	// all normalize to canonical !command form (Márkus, 2026-12-29).
	// Only THIS bot's own nick addresses it: hardcoded aliases made
	// the Docker bot react to "YnM-Beta restart" (2026-12-30).
	if fields := strings.Fields(msg.Text); len(fields) >= 2 && pm.BotNick() != "" {
		addr := strings.TrimSuffix(strings.TrimSuffix(strings.TrimPrefix(fields[0], "@"), ":"), ",")
		msg.AddressedToBot = strings.EqualFold(addr, pm.BotNick())
	}
	if canon, ok := command.Normalize(msg.Text, []string{pm.BotNick()}, knownMainCommand); ok {
		msg.Text = canon
		msg.IsCommand = true
	} else if isPrivateTarget(msg.Channel) {
		// Private message to the bot: a bare known command is a
		// command too ("help", "msg Lajos Szia", "join #szoba").
		// WhatsApp groups arrive with a #channel, so bare words
		// there stay chat; a WhatsApp DM has Channel="".
		if canon, ok := normalizePrivateBare(msg.Text); ok {
			msg.Text = canon
			msg.IsCommand = true
		}
	}
	if msg.Source == "whatsapp" {
		// Identity (nick/account/hostmask) was resolved by the
		// WhatsApp module from the private phone->account mapping;
		// the reply route back to WhatsApp is already installed.
		msg.IsCommand = isMainCommand(msg, "!")
		msg.ReplyMode = resolveReplyMode(msg.Source, msg.Text, "")
		return msg
	}
	account := ""
	mode := YnMIrC.DefaultReplyMode
	myChar := "!"
	if pm.adminDB != nil && msg.Sender != "" {
		effNick, effHost := msg.Nick, YnMModule.SimplifyHostmask(msg.Sender)
		if pm.adminPlugin != nil {
			effNick, effHost = YnMModule.GetEffectiveNickAndHost(pm.adminPlugin, msg.Sender)
		}
		if info, err := pm.adminDB.GetUserInfoByHost(effHost); err == nil && info != nil {
			account = info.Nick
			mode = YnMIrC.ReplyModeOrDefault(info.ReplyMode)
			if info.MyChar != nil && *info.MyChar != "" {
				myChar = *info.MyChar
			}
		} else if effNick != "" && pm.adminPlugin != nil {
			// Logged-in account whose host row was not found above.
			if loginNick, loggedIn := pm.adminPlugin.GetLoggedInUser(msg.Nick); loggedIn {
				account = loginNick
				mode = pm.adminDB.GetReplyModeByNick(account)
			}
		}
	}
	msg.Account = account
	msg.IsCommand = isMainCommand(msg, myChar)
	msg.ReplyMode = resolveReplyMode(msg.Source, msg.Text, mode)
	if msg.IsCommand && isPrivateTarget(msg.Channel) {
		// Asked in private, answered in private — the profile
		// reply mode only governs channel commands.
		msg.ReplyMode = YnMIrC.ReplyModePrivate
	}
	if msg.IsCommand && pm.client != nil {
		routed := msg
		msg.ReplyFunc = func(text string) bool {
			pm.sendMainReplyText(routed, text)
			return true
		}
	}
	return msg
}

// sendMainReplyText sends one (possibly multi-line) answer in the user's
// reply mode on the main connection.
func (pm *PluginManager) sendMainReplyText(msg YnMIrC.Message, response string) {
	if pm.client == nil || response == "" {
		return
	}
	var lines []string
	if strings.Contains(response, "~~~") {
		lines = strings.Split(response, "~~~")
	} else {
		lines = strings.Split(response, "\n")
	}
	isChannel := strings.HasPrefix(msg.Channel, "#") || strings.HasPrefix(msg.Channel, "&")
	mode := YnMIrC.ReplyModeOrDefault(msg.ReplyMode)
	if !msg.IsCommand {
		mode = YnMIrC.ReplyModeChannel
	}
	for i, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if i > 0 {
			time.Sleep(200 * time.Millisecond)
		}
		switch {
		case mode == YnMIrC.ReplyModeNotice && msg.Nick != "":
			pm.client.SendNoticeDirect(msg.Nick, line)
		case mode == YnMIrC.ReplyModeChannel && isChannel:
			pm.client.SendMessageDirect(msg.Channel, line)
		case msg.Nick != "":
			pm.client.SendMessageDirect(msg.Nick, line)
		case isChannel:
			pm.client.SendMessageDirect(msg.Channel, line)
		}
	}
}

// sendMainReply delivers a command response, keeping the old channel
// announcement for multi-line help that goes privately/by notice.
func (pm *PluginManager) sendMainReply(msg YnMIrC.Message, response string) {
	if response == "" || pm.client == nil {
		return
	}
	isChannel := strings.HasPrefix(msg.Channel, "#") || strings.HasPrefix(msg.Channel, "&")
	if msg.IsCommand && isChannel && mainCommandName(msg.Text) == "help" &&
		YnMIrC.ReplyModeOrDefault(msg.ReplyMode) != YnMIrC.ReplyModeChannel &&
		strings.Contains(response, "\n") {
		lang := YnMLang.GlobalDefaultLang()
		if pm.adminDB != nil && msg.Account != "" {
			if info, err := pm.adminDB.GetUserInfoByNick(msg.Account); err == nil && info != nil {
				lang = YnMLang.ResolveUserLang(msg.Nick, info.Lang)
			}
		}
		key := YnMLang.MsgHelpSentPrivate
		if YnMIrC.ReplyModeOrDefault(msg.ReplyMode) == YnMIrC.ReplyModeNotice {
			key = YnMLang.MsgHelpSentNotice
		}
		pm.client.SendMessageDirect(msg.Channel, YnMLang.T(lang, key, msg.Nick, "!"))
	}
	pm.sendMainReplyText(msg, response)
}
