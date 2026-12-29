package YnM

import (
	"strings"
	"time"

	"git.ynm.hu/markus/YnM-Go/YnMIrC"
	"git.ynm.hu/markus/YnM-Go/YnMLang"
	"git.ynm.hu/markus/YnM-Go/YnMModule"
)

// Sensitive commands answer privately on WhatsApp, whatever the
// profile reply mode says. On IRC the commands in this map also stay
// private; !ynm info is the exception handled by resolveReplyMode.
var alwaysPrivateCommands = map[string]bool{
	"login": true, "logout": true, "setpass": true, "chgpass": true,
	"forgetpass": true, "setmail": true, "addhost": true, "delhost": true,
	"sessiondebug": true, "debugsession": true, "web": true,
	"szamla": true, "számla": true, "szamlak": true, "számlák": true, "viz": true, "víz": true,
	"villany": true, "aram": true, "áram": true, "gaz": true, "gáz": true, "kesz": true, "kész": true, "add": true, "join": true,
}

var bareCommands = map[string]bool{
	"login": true, "logout": true, "whoami": true, "auth": true,
	"session": true, "setpass": true, "chgpass": true, "forgetpass": true,
	"setmail": true, "addhost": true, "delhost": true,
	"sessiondebug": true, "debugsession": true,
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
	if strings.HasPrefix(first, ".") && len(first) > 1 {
		return true
	}
	return bareCommands[strings.ToLower(first)]
}

// prepareMainMessage resolves account + reply mode for a main-network
// message and installs the delayed-reply route used by async plugins.
func (pm *PluginManager) prepareMainMessage(msg YnMIrC.Message) YnMIrC.Message {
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
