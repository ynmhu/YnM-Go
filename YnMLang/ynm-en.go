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

package YnMLang

import (
	"fmt"
)

func init() {
	fmt.Println(">> [YnMAdmin] English language loaded")
	RegisterLanguage("En", map[MessageKey]string{
		MsgInfoDisplay:           "Nick: %s | Host: %s | Added by: %s | Lang: %s | MyChar: %s | Welcome: %s | Pass: %s | Role: %s | Email: %s | Created: %s | Channels: %s Console Channel: %s ",
		MsgPasswordAccepted:      "🔐 Password accepted.",
		MsgPasswordUpdated:       "🔁 Password updated.",
		MsgPasswordTooShort:      "❌ Password must be 4-20 characters long.",
		MsgPasswordPrivateOnly:   "❌ Please set your password in private message only.",
		MsgIncorrectPassword:     "❌ Incorrect current password.",
		MsgNoPasswordSet:         "❌ No password is currently set. Use: %s",
		MsgPasswordUsage:         "ℹ️ Use: %s",
		MsgCharUpdated:           "Character updated to '%s'",
		MsgCharOneCharOnly:       "Error: 'char' must be exactly one character.",
		MsgWelcomeUpdated:        "Welcome message updated to '%s'",
		MsgLangUpdated:           "Language updated to '%s'",
		MsgInvalidLanguage:       "Error: Allowed languages are En, Ro, Hu, Ru, De (case sensitive).",
		MsgUnknownField:          "Unknown field. Allowed: char, welcome, pass, lang.",
		MsgUpdateError:           "Error updating %s: %v",
		MsgUsageSet:              "Usage: %s",
		MsgAlreadyowner:          "You are already my owner!",
		MsgownerExists:           "There is already an owner registered. Only one owner is allowed.",
		MsgNewowner:              "%s is now my owner! (Registered at %s)",
		MsgRegisterError:         "Error: Couldn't register owner",
		MsgNoInfo:                "No info found for you.",
		MsgErrorFetching:         "Error fetching info.",
		MsgNotRegistered:         "You are not registered as an owner.",
		MsgPasswordNotSet:        "Not Set",
		MsgPasswordSet:           "✅",
		MsgNoPermission:          "You don't have permission to view other users' data.",
		MsgInfoDisplayWithAccess: "Nick: %s | Host: %s | Added by: %s | Language: %s | My character: %s | Greeting: %s | Password: %s | Invites: %s | Access: %s | Created: %s",

		MsgAutomodeChannelOnly:         "❌ Automode can only be set in channels.",
		MsgInvalidAutomode:             "❌ Invalid automode. Valid options: +v, +h, +o, off",
		MsgNoChannelAccess:             "❌ You don't have access to this channel.",
		MsgAutomodeInsufficientPerm:    "❌ Your permission level (%s) is insufficient for this automode.",
		MsgAutomodeUpdateError:         "❌ Error updating automode: %s",
		MsgAutomodeDisabled:            "✅ Automode disabled for %s",
		MsgAutomodeUpdated:             "✅ Automode set to %s for %s",
		MsgAutomodeUsage:               "Usage: %s",
		MsgBotNoPrivs:                  "I don't have operator privileges in %s",
		MsgInvalidMode:                 "Invalid mode command: %s",
		MsgModeApplied:                 "%s: Applied modes %s to %s",
		MsgBotNoOpPrivilege:            "I don't have operator privileges in %s",
		MsgNoChannelModesImplemented:   "Channel mode tracking is not implemented",
		MsgModeInfoChannelOnly:         "This command can only be used in channels",
		MsgErrorRetrievingSavedModes:   "Error retrieving saved modes: %v",
		MsgNoSavedModes:                "No saved modes for this channel",
		MsgSavedModesInfo:              "Saved modes: %s (set by: %s, time: %s)",
		MsgNoChannelModesSaved:         "No channel modes currently saved",
		MsgErrorRetrievingChannelModes: "Error retrieving channel modes: %v",
		MsgSavedChannelModes:           "Saved channel modes: %s",
		MsgChannelModeHelp:             "Channel modes usage: !ynm set chmod <modes> [parameters], e.g. +k <key>, +l <limit>, +i (invite-only), +m (moderated), +n (no external messages), +t (topic protection)",
		MsgAccessNone:                  "Access: <none>",
		MsgAutomodeNone:                "Automode: None",
		MsgNoUserInfo:                  "No user information.",
		MsgownerOnly:                   "Only users with owner permission can use this command.",
		MsgRoomAdded:                   "Channel: %s added",
		MsgAddRoomError:                "Failed to add channel: %s",
		MsgRoomCreated:                 "Channel created successfully: %s",
		MsgRemoveRoomError:             "Failed to remove channel: %s",
		MsgRoomRemoved:                 "Channel removed successfully: %s",
		MsgPassUpdated:                 "Password updated successfully.",

		MsgHostAdded:    "✅ Host %s successfully added.",
		MsgHostDeleted:  "✅ Host %s successfully deleted.",
		MsgHostAddError: "❌ Error adding host: %s",
		MsgHostDelError: "❌ Error deleting host: %s",

		MsgXPNone:          "%s, you have no XP yet. Chat a little on the channel! https://ynm-go.ynm.hu/stats",
		MsgXPSelf:          "%s, XP: %d, Level: %d, Rank: %s, Messages: %d%s, https://ynm-go.ynm.hu/stats",
		MsgXPNextLevel:     " (until next level: %d XP)",
		MsgXPOther:         "%s's XP: %d, Level: %d, Rank: %s, Messages: %d, https://ynm-go.ynm.hu/stats",
		MsgXPOtherNone:     "User %s has no XP on this channel. https://ynm-go.ynm.hu/stats",
		MsgXPRank:          "%s, Rank: %s, Level: %d, XP: %d, Messages: %d, Position: #%d, https://ynm-go.ynm.hu/stats",
		MsgXPTopTitle:      "🏆 XP leaderboard: ",
		MsgXPTopEntry:      "%s %s (%d XP, level %d) ",
		MsgXPNoData:        "No XP data on this channel yet. https://ynm-go.ynm.hu/stats",
		MsgXPStats:         "📊 Channel stats (%s): %d users, %d total XP, %d messages | Average: %d XP/user, %d messages/user https://ynm-go.ynm.hu/stats",
		MsgXPRanksTitle:    "📋 Available ranks: ",
		MsgXPRanksNone:     "No ranks defined on this channel.",
		MsgXPLevelUp:       "🎉 Congratulations %s! You reached level %d! (%d XP, %s rank) https://ynm-go.ynm.hu/stats",
		MsgLangSet:         "🌐 %s, your language is set to: English (en). Bot replies and !help will use this language. Change: !lang hu|ro|en|ru|de",
		MsgLangCurrent:     "🌐 %s, your current language: %s. Usage: !lang hu|ro|en|ru|de",
		MsgLangInvalidCmd:  "🌐 %s, unknown language: %s. Usage: !lang hu|ro|en|ru|de",
		MsgHelpHeader:      "📖 YnM-Go help — your level: %s | Language: !lang hu|ro|en|ru|de",
		MsgHelpFooter:      "Details: %shelp <command> (e.g. %shelp kell) | Web: https://ynm-go.ynm.hu | Stats: https://ynm-go.ynm.hu/stats",
		MsgHelpSentPrivate: "📖 %s, I sent the help in a private message. Details: %shelp <command>",
		MsgHelpSentNotice:  "📖 %s, I sent the help as a notice. Details: %shelp <command>",
		MsgHelpUnknown:     "Unknown command: %s (use: %shelp)",
		MsgHelpNoPerm:      "The %s command requires %s permission. Your level: %s.",
	})
}
