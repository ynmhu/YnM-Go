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
	fmt.Println(">> [YnMAdmin] Magyar nyelv betöltve")
	RegisterLanguage("Hu", map[MessageKey]string{
		MsgInfoDisplay:                 "Nick: %s | Hoszt: %s | Felvette: %s | Nyelv: %s | Karakterem: %s | Üdvözlés: %s | Jelszó: %s | Meghívások: %d | Létrehozva: %s",
		MsgPasswordAccepted:            "🔐 Jelszó elfogadva.",
		MsgPasswordUpdated:             "🔁 Jelszó frissítve.",
		MsgPasswordTooShort:            "❌ A jelszónak 4-20 karakter hosszúnak kell lennie.",
		MsgPasswordPrivateOnly:         "❌ Kérlek, a jelszót csak privát üzenetben állítsd be.",
		MsgIncorrectPassword:           "❌ Helytelen jelenlegi jelszó.",
		MsgNoPasswordSet:               "❌ Nincs beállított jelszó. Használd: %s",
		MsgPasswordUsage:               "ℹ️ Használat: %s",
		MsgCharUpdated:                 "Karakter frissítve erre: '%s'",
		MsgCharOneCharOnly:             "Hiba: A 'char' pontosan egy karakternek kell lennie.",
		MsgWelcomeUpdated:              "Üdvözlés frissítve erre: '%s'",
		MsgLangUpdated:                 "Nyelv frissítve erre: '%s'",
		MsgInvalidLanguage:             "Hiba: Megengedett nyelvek: En, Ro, Hu, Ru, De (kis/nagybetű érzékeny).",
		MsgUnknownField:                "Ismeretlen mező. Megengedett: char, welcome, pass, lang.",
		MsgUpdateError:                 "Hiba a(z) %s frissítésénél: %v",
		MsgUsageSet:                    "Használat: %s",
		MsgAlreadyowner:                "Te már a tulajdonosom vagy!",
		MsgownerExists:                 "Már van regisztrált tulajdonos. Csak egy tulajdonos engedélyezett.",
		MsgNewowner:                    "%s most már a tulajdonosom! (Regisztrálva: %s)",
		MsgRegisterError:               "Hiba: Nem sikerült regisztrálni a tulajdonost",
		MsgNoInfo:                      "Nem található információ rólad.",
		MsgErrorFetching:               "Hiba az információ lekérésénél.",
		MsgNotRegistered:               "Nem vagy regisztrálva tulajdonosként.",
		MsgPasswordNotSet:              "Nincs beállítva",
		MsgPasswordSet:                 "✅",
		MsgNoPermission:                "Nincs jogosultságod más felhasználók adatainak megtekintéséhez.",
		MsgInfoDisplayWithAccess:       "Nick: %s | Host: %s | Felvette: %s | Nyelv: %s | Karakterem: %s | Üdvözlés: %s | Jelszó: %s | Meghívások: %s | Hozzáférések: %s | Létrehozva: %s",
		MsgAutomodeChannelOnly:         "❌ Az automode csak csatornákban állítható be.",
		MsgInvalidAutomode:             "❌ Érvénytelen automode. Érvényes opciók: +v, +h, +o, off",
		MsgNoChannelAccess:             "❌ Nincs hozzáférésed ehhez a csatornához.",
		MsgAutomodeInsufficientPerm:    "❌ A jogosultságod (%s) nem elegendő ehhez az automode-hoz.",
		MsgAutomodeUpdateError:         "❌ Hiba az automode frissítésénél: %s",
		MsgAutomodeDisabled:            "✅ Automode kikapcsolva a(z) %s csatornában",
		MsgAutomodeUpdated:             "✅ Automode beállítva %s-ra a(z) %s csatornában",
		MsgAutomodeUsage:               "Használat: %s",
		MsgBotNoPrivs:                  "Nincs operátor jogosultságom a(z) %s csatornában",
		MsgInvalidMode:                 "Érvénytelen mód parancs: %s",
		MsgModeApplied:                 "%s: Alkalmazott módok %s a(z) %s csatornában",
		MsgBotNoOpPrivilege:            "Nincs operátor jogosultságom a(z) %s csatornában",
		MsgNoChannelModesImplemented:   "Csatornamódok követése nincs megvalósítva",
		MsgModeInfoChannelOnly:         "Ez a parancs csak csatornákban használható",
		MsgErrorRetrievingSavedModes:   "Hiba a mentett módok lekérésekor: %v",
		MsgNoSavedModes:                "Nincsenek mentett módok ehhez a csatornához",
		MsgSavedModesInfo:              "Mentett módok: %s (beállította: %s, időpont: %s)",
		MsgNoChannelModesSaved:         "Jelenleg nincs mentett csatornamód",
		MsgErrorRetrievingChannelModes: "Hiba a csatornamódok lekérésekor: %v",
		MsgSavedChannelModes:           "Mentett csatornamódok: %s",
		MsgChannelModeHelp:             "Csatornamódok használata: !ynm set chmod <módok> [paraméterek], pl. +k <kulcs>, +l <limit>, +i (meghívás-csak), +m (moderált), +n (külső üzenet tiltás), +t (téma védelem)",
		MsgAccessNone:                  "Hozzáférés: <nincs>",
		MsgAutomodeNone:                "Automode: Nincs",
		MsgNoUserInfo:                  "Nincs felhasználói információ.",
		MsgownerOnly:                   "Csak owner jogosultsággal rendelkező felhasználók használhatják ezt a parancsot.",
		MsgAddRoomError:                "Nem sikerült hozzáadni a csatornát: %s",
		MsgRoomCreated:                 "Sikeresen létrehoztad a csatornát: %s",
		MsgRoomAdded:                   "Csatorna: %s hozzáadva",
		MsgRemoveRoomError:             "Nem sikerült törölni a csatornát: %s",
		MsgRoomRemoved:                 "Sikeresen törölted a csatornát: %s",
		MsgPassUpdated:                 "Jelszó sikeresen frissítve.",

		MsgXPNone:          "%s, még nincs XP-d. Írj egy kicsit a csatornán! https://ynm-go.ynm.hu/stats",
		MsgXPSelf:          "%s, XP: %d, Szint: %d, Rang: %s, Üzenetek: %d%s, https://ynm-go.ynm.hu/stats",
		MsgXPNextLevel:     " (következő szintig: %d XP)",
		MsgXPOther:         "%s XP-je: %d, Szint: %d, Rang: %s, Üzenetek: %d, https://ynm-go.ynm.hu/stats",
		MsgXPOtherNone:     "%s felhasználónak nincs XP-je ebben a csatornában. https://ynm-go.ynm.hu/stats",
		MsgXPRank:          "%s, Rang: %s, Szint: %d, XP: %d, Üzenetek: %d, Helyezés: #%d, https://ynm-go.ynm.hu/stats",
		MsgXPTopTitle:      "🏆 XP toplista: ",
		MsgXPTopEntry:      "%s %s (%d XP, %d. szint) ",
		MsgXPNoData:        "Még nincs XP adat ebben a csatornában. https://ynm-go.ynm.hu/stats",
		MsgXPStats:         "📊 Csatorna stats (%s): %d felhasználó, %d összes XP, %d üzenet | Átlag: %d XP/fő, %d üzenet/fő https://ynm-go.ynm.hu/stats",
		MsgXPRanksTitle:    "📋 Elérhető rangok: ",
		MsgXPRanksNone:     "Nincsenek definiált rangok ebben a csatornában.",
		MsgXPLevelUp:       "🎉 Gratulálok %s! Elérted a %d. szintet! (%d XP, %s rang) https://ynm-go.ynm.hu/stats",
		MsgLangSet:         "🌐 %s, a nyelved beállítva: magyar (hu). A bot válaszai és a !help ezen a nyelven jönnek. Váltás: !lang hu|ro|en|ru|de",
		MsgLangCurrent:     "🌐 %s, a jelenlegi nyelved: %s. Használat: !lang hu|ro|en|ru|de",
		MsgLangInvalidCmd:  "🌐 %s, ismeretlen nyelv: %s. Használat: !lang hu|ro|en|ru|de",
		MsgHelpHeader:      "📖 YnM-Go súgó — a te szinted: %s | Nyelv: !lang hu|ro|en|ru|de",
		MsgHelpFooter:      "Részletek: %shelp <parancs> (pl. %shelp kell) | Web: https://ynm-go.ynm.hu | Stats: https://ynm-go.ynm.hu/stats",
		MsgHelpSentPrivate: "📖 %s, a súgót privát üzenetben küldtem. Részletek: %shelp <parancs>",
		MsgHelpSentNotice:  "📖 %s, a súgót notice-ban küldtem. Részletek: %shelp <parancs>",
		MsgHelpUnknown:     "Ismeretlen parancs: %s (használd: %shelp)",
		MsgHelpNoPerm:      "A %s parancshoz %s jogosultság kell. A te szinted: %s.",
	})
}
