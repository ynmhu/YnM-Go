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
	fmt.Println(">> [YnMAdmin] Deutsche Sprache geladen")
	RegisterLanguage("De", map[MessageKey]string{
		MsgInfoDisplay: "Nick: %s | Host: %s | Hinzugefügt von: %s | Sprache: %s | MeinZeichen: %s | Begrüßung: %s | Passwort: %s | Rolle: %s | E-Mail: %s | Erstellt: %s | Channels: %s Console-Channel: %s ",
		MsgPasswordAccepted: "🔐 Passwort akzeptiert.",
		MsgPasswordUpdated: "🔁 Passwort aktualisiert.",
		MsgPasswordTooShort: "❌ Das Passwort muss 4-20 Zeichen lang sein.",
		MsgPasswordPrivateOnly: "❌ Bitte setze dein Passwort nur per Privatnachricht.",
		MsgIncorrectPassword: "❌ Falsches aktuelles Passwort.",
		MsgNoPasswordSet: "❌ Derzeit ist kein Passwort gesetzt. Verwende: %s",
		MsgPasswordUsage: "ℹ️ Verwende: %s",
		MsgCharUpdated: "Zeichen auf '%s' aktualisiert",
		MsgCharOneCharOnly: "Fehler: 'char' muss genau ein Zeichen sein.",
		MsgWelcomeUpdated: "Begrüßungsnachricht auf '%s' aktualisiert",
		MsgLangUpdated: "Sprache auf '%s' aktualisiert",
		MsgInvalidLanguage: "Fehler: Erlaubte Sprachen sind En, Ro, Hu, Ru, De, De (Groß-/Kleinschreibung beachten).",
		MsgUnknownField: "Unbekanntes Feld. Erlaubt: char, welcome, pass, lang.",
		MsgUpdateError: "Fehler beim Aktualisieren von %s: %v",
		MsgUsageSet: "Verwendung: %s",
		MsgAlreadyowner: "Du bist bereits mein Eigentümer!",
		MsgownerExists: "Es ist bereits ein Eigentümer registriert. Nur ein Eigentümer ist erlaubt.",
		MsgNewowner: "%s ist jetzt mein Eigentümer! (Registriert am %s)",
		MsgRegisterError: "Fehler: Eigentümer konnte nicht registriert werden",
		MsgNoInfo: "Keine Informationen für dich gefunden.",
		MsgErrorFetching: "Fehler beim Abrufen der Informationen.",
		MsgNotRegistered: "Du bist nicht als Eigentümer registriert.",
		MsgPasswordNotSet: "Nicht gesetzt",
		MsgPasswordSet: "✅",
		MsgNoPermission: "Du hast keine Berechtigung, die Daten anderer Benutzer anzusehen.",
		MsgInfoDisplayWithAccess: "Nick: %s | Host: %s | Hinzugefügt von: %s | Sprache: %s | Mein Zeichen: %s | Begrüßung: %s | Passwort: %s | Einladungen: %s | Zugriff: %s | Erstellt: %s",

		MsgAutomodeChannelOnly: "❌ Automode kann nur in Channels gesetzt werden.",
		MsgInvalidAutomode: "❌ Ungültiger Automode. Gültige Optionen: +v, +h, +o, off",
		MsgNoChannelAccess: "❌ Du hast keinen Zugriff auf diesen Channel.",
		MsgAutomodeInsufficientPerm: "❌ Deine Berechtigungsstufe (%s) reicht für diesen Automode nicht aus.",
		MsgAutomodeUpdateError: "❌ Fehler beim Aktualisieren des Automode: %s",
		MsgAutomodeDisabled: "✅ Automode für %s deaktiviert",
		MsgAutomodeUpdated: "✅ Automode auf %s für %s gesetzt",
		MsgAutomodeUsage: "Verwendung: %s",
		MsgBotNoPrivs: "Ich habe keine Operator-Rechte in %s",
		MsgInvalidMode: "Ungültiger Mode-Befehl: %s",
		MsgModeApplied: "%s: Modes %s auf %s angewendet",
		MsgBotNoOpPrivilege: "Ich habe keine Operator-Rechte in %s",
		MsgNoChannelModesImplemented: "Channel-Mode-Verfolgung ist nicht implementiert",
		MsgModeInfoChannelOnly: "Dieser Befehl kann nur in Channels verwendet werden",
		MsgErrorRetrievingSavedModes: "Fehler beim Abrufen gespeicherter Modes: %v",
		MsgNoSavedModes: "Keine gespeicherten Modes für diesen Channel",
		MsgSavedModesInfo: "Gespeicherte Modes: %s (gesetzt von: %s, Zeit: %s)",
		MsgNoChannelModesSaved: "Derzeit keine Channel-Modes gespeichert",
		MsgErrorRetrievingChannelModes: "Fehler beim Abrufen der Channel-Modes: %v",
		MsgSavedChannelModes: "Gespeicherte Channel-Modes: %s",
		MsgChannelModeHelp: "Verwendung der Channel-Modes: !ynm set chmod <modes> [Parameter], z. B. +k <key>, +l <limit>, +i (nur mit Einladung), +m (moderiert), +n (keine externen Nachrichten), +t (Topic-Schutz)",
		MsgAccessNone: "Zugriff: <none>",
		MsgAutomodeNone: "Automode: Keine",
		MsgNoUserInfo: "Keine Benutzerinformationen.",
		MsgownerOnly: "Nur Benutzer mit Eigentümer-Berechtigung können diesen Befehl verwenden.",
		MsgRoomAdded: "Channel: %s hinzugefügt",
		MsgAddRoomError: "Channel konnte nicht hinzugefügt werden: %s",
		MsgRoomCreated: "Channel erfolgreich erstellt: %s",
		MsgRemoveRoomError: "Channel konnte nicht entfernt werden: %s",
		MsgRoomRemoved: "Channel erfolgreich entfernt: %s",
		MsgPassUpdated: "Passwort erfolgreich aktualisiert.",

		MsgHostAdded: "✅ Host %s erfolgreich hinzugefügt.",
		MsgHostDeleted: "✅ Host %s erfolgreich gelöscht.",
		MsgHostAddError: "❌ Fehler beim Hinzufügen des Hosts: %s",
		MsgHostDelError: "❌ Fehler beim Löschen des Hosts: %s",

		MsgXPNone: "%s, du hast noch keine XP. Chatte ein wenig im Channel! https://ynm-go.ynm.hu/stats",
		MsgXPSelf: "%s, XP: %d, Level: %d, Rang: %s, Nachrichten: %d%s, https://ynm-go.ynm.hu/stats",
		MsgXPNextLevel: " (bis zum nächsten Level: %d XP)",
		MsgXPOther: "XP von %s: %d, Level: %d, Rang: %s, Nachrichten: %d, https://ynm-go.ynm.hu/stats",
		MsgXPOtherNone: "Benutzer %s hat keine XP in diesem Channel. https://ynm-go.ynm.hu/stats",
		MsgXPRank: "%s, Rang: %s, Level: %d, XP: %d, Nachrichten: %d, Position: #%d, https://ynm-go.ynm.hu/stats",
		MsgXPTopTitle: "🏆 XP-Rangliste: ",
		MsgXPTopEntry: "%s %s (%d XP, Level %d) ",
		MsgXPNoData: "Noch keine XP-Daten in diesem Channel. https://ynm-go.ynm.hu/stats",
		MsgXPStats: "📊 Channel-Statistik (%s): %d Benutzer, %d XP gesamt, %d Nachrichten | Durchschnitt: %d XP/Benutzer, %d Nachrichten/Benutzer https://ynm-go.ynm.hu/stats",
		MsgXPRanksTitle: "📋 Verfügbare Ränge: ",
		MsgXPRanksNone: "Keine Ränge in diesem Channel definiert.",
		MsgXPLevelUp: "🎉 Glückwunsch %s! Du hast Level %d erreicht! (%d XP, Rang %s) https://ynm-go.ynm.hu/stats",
		MsgLangSet: "🌐 %s, deine Sprache ist eingestellt auf: Deutsch (de). Bot-Antworten und !help verwenden diese Sprache. Ändern: !lang hu|ro|en|ru|de",
		MsgLangCurrent: "🌐 %s, deine aktuelle Sprache: %s. Verwendung: !lang hu|ro|en|ru|de",
		MsgLangInvalidCmd: "🌐 %s, unbekannte Sprache: %s. Verwendung: !lang hu|ro|en|ru|de",
		MsgHelpHeader: "📖 YnM-Go Hilfe — deine Stufe: %s | Sprache: !lang hu|ro|en|ru|de",
		MsgHelpFooter: "Details: %shelp <Befehl> (z. B. %shelp kell) | Web: https://ynm-go.ynm.hu | Statistik: https://ynm-go.ynm.hu/stats",
		MsgHelpSentPrivate: "📖 %s, ich habe die Hilfe als Privatnachricht gesendet. Details: %shelp <Befehl>",
		MsgHelpSentNotice: "📖 %s, ich habe die Hilfe als Notice gesendet. Details: %shelp <Befehl>",
		MsgHelpUnknown: "Unbekannter Befehl: %s (verwende: %shelp)",
		MsgHelpNoPerm: "Der Befehl %s erfordert die Berechtigung %s. Deine Stufe: %s.",
	})
}
