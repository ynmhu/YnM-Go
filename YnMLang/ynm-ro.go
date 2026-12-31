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
	fmt.Println(">> [YnMAdmin] Limba română încărcată")
	RegisterLanguage("Ro", map[MessageKey]string{
		MsgInfoDisplay:                 "Nick: %s | Gazdă: %s | Adăugat de: %s | Limbă: %s | Caracterul meu: %s | Salut: %s | Parolă: %s | Invitații: %d | Creat: %s",
		MsgPasswordAccepted:            "🔐 Parolă acceptată.",
		MsgPasswordUpdated:             "🔁 Parolă actualizată.",
		MsgPasswordTooShort:            "❌ Parola trebuie să aibă între 4-20 caractere.",
		MsgPasswordPrivateOnly:         "❌ Te rog să setezi parola doar în mesaj privat.",
		MsgIncorrectPassword:           "❌ Parolă curentă incorectă.",
		MsgNoPasswordSet:               "❌ Nu există parolă setată. Folosește: %s",
		MsgPasswordUsage:               "ℹ️ Folosește: %s",
		MsgCharUpdated:                 "Caracter actualizat la '%s'",
		MsgCharOneCharOnly:             "Eroare: 'char' trebuie să fie exact un caracter.",
		MsgWelcomeUpdated:              "Mesaj de bun venit actualizat la '%s'",
		MsgLangUpdated:                 "Limbă actualizată la '%s'",
		MsgInvalidLanguage:             "Eroare: Limbile permise sunt En, Ro, Hu, Ru, De (sensibil la majuscule).",
		MsgUnknownField:                "Câmp necunoscut. Permise: char, welcome, pass, lang.",
		MsgUpdateError:                 "Eroare la actualizarea %s: %v",
		MsgUsageSet:                    "Utilizare: %s",
		MsgAlreadyowner:                "Ești deja proprietarul meu!",
		MsgownerExists:                 "Există deja un proprietar înregistrat. Este permis doar un proprietar.",
		MsgNewowner:                    "%s este acum proprietarul meu! (Înregistrat la %s)",
		MsgRegisterError:               "Eroare: Nu s-a putut înregistra proprietarul",
		MsgNoInfo:                      "Nu am găsit informații despre tine.",
		MsgErrorFetching:               "Eroare la obținerea informațiilor.",
		MsgNotRegistered:               "Nu ești înregistrat ca proprietar.",
		MsgPasswordNotSet:              "Nu este setată",
		MsgPasswordSet:                 "✅",
		MsgNoPermission:                "Nu ai permisiunea să vezi datele altor utilizatori.",
		MsgInfoDisplayWithAccess:       "Nick: %s | Gazdă: %s | Adăugat de: %s | Limbă: %s | Caracterul meu: %s | Salut: %s | Parolă: %s | Invitații: %s | Acces: %s | Creat: %s",
		MsgAutomodeChannelOnly:         "❌ Automode poate fi setat doar în canale.",
		MsgInvalidAutomode:             "❌ Automode invalid. Opțiuni valide: +v, +h, +o, off",
		MsgNoChannelAccess:             "❌ Nu ai acces la acest canal.",
		MsgAutomodeInsufficientPerm:    "❌ Nivelul tău de permisiuni (%s) este insuficient pentru acest automode.",
		MsgAutomodeUpdateError:         "❌ Eroare la actualizarea automode: %s",
		MsgAutomodeDisabled:            "✅ Automode dezactivat pentru %s",
		MsgAutomodeUpdated:             "✅ Automode setat la %s pentru %s",
		MsgAutomodeUsage:               "Utilizare: %s",
		MsgBotNoPrivs:                  "Nu am privilegii de operator în %s",
		MsgInvalidMode:                 "Comandă de mod invalidă: %s",
		MsgModeApplied:                 "%s: Moduri aplicate %s la %s",
		MsgBotNoOpPrivilege:            "Nu am privilegii de operator în %s",
		MsgNoChannelModesImplemented:   "Urmărirea modurilor de canal nu este implementată",
		MsgModeInfoChannelOnly:         "Această comandă poate fi folosită doar în canale",
		MsgErrorRetrievingSavedModes:   "Eroare la obținerea modurilor salvate: %v",
		MsgNoSavedModes:                "Nu există moduri salvate pentru acest canal",
		MsgSavedModesInfo:              "Moduri salvate: %s (setat de: %s, timp: %s)",
		MsgNoChannelModesSaved:         "Nu există moduri de canal salvate în prezent",
		MsgErrorRetrievingChannelModes: "Eroare la obținerea modurilor de canal: %v",
		MsgSavedChannelModes:           "Moduri de canal salvate: %s",
		MsgChannelModeHelp:             "Utilizarea modurilor de canal: !ynm set chmod <moduri> [parametri], ex. +k <cheie>, +l <limită>, +i (doar invitație), +m (moderat), +n (fără mesaje externe), +t (protecția subiectului)",
		MsgAccessNone:                  "Acces: <niciunul>",
		MsgAutomodeNone:                "Automode: Niciunul",
		MsgNoUserInfo:                  "Nu există informații despre utilizator.",
		MsgownerOnly:                   "Doar utilizatorii cu permisiuni de proprietar pot folosi această comandă.",
		MsgAddRoomError:                "Eșec la adăugarea canalului: %s",
		MsgRoomCreated:                 "Canal creat cu succes: %s",
		MsgRoomAdded:                   "Canal: %s adăugat",
		MsgRemoveRoomError:             "Eșec la eliminarea canalului: %s",
		MsgRoomRemoved:                 "Canal eliminat cu succes: %s",
		MsgPassUpdated:                 "Parolă actualizată cu succes.",

		MsgXPNone:          "%s, nu ai încă XP. Scrie puțin pe canal! https://ynm-go.ynm.hu/stats",
		MsgXPSelf:          "%s, XP: %d, Nivel: %d, Rang: %s, Mesaje: %d%s, https://ynm-go.ynm.hu/stats",
		MsgXPNextLevel:     " (până la nivelul următor: %d XP)",
		MsgXPOther:         "XP-ul lui %s: %d, Nivel: %d, Rang: %s, Mesaje: %d, https://ynm-go.ynm.hu/stats",
		MsgXPOtherNone:     "Utilizatorul %s nu are XP pe acest canal. https://ynm-go.ynm.hu/stats",
		MsgXPRank:          "%s, Rang: %s, Nivel: %d, XP: %d, Mesaje: %d, Poziție: #%d, https://ynm-go.ynm.hu/stats",
		MsgXPTopTitle:      "🏆 Top XP: ",
		MsgXPTopEntry:      "%s %s (%d XP, nivel %d) ",
		MsgXPNoData:        "Nu există încă date XP pe acest canal. https://ynm-go.ynm.hu/stats",
		MsgXPStats:         "📊 Statistici canal (%s): %d utilizatori, %d XP total, %d mesaje | Medie: %d XP/persoană, %d mesaje/persoană https://ynm-go.ynm.hu/stats",
		MsgXPRanksTitle:    "📋 Ranguri disponibile: ",
		MsgXPRanksNone:     "Nu sunt ranguri definite pe acest canal.",
		MsgXPLevelUp:       "🎉 Felicitări %s! Ai atins nivelul %d! (%d XP, rang %s) https://ynm-go.ynm.hu/stats",
		MsgLangSet:         "🌐 %s, limba ta a fost setată: română (ro). Răspunsurile botului și !help vor fi în această limbă. Schimbare: !lang hu|ro|en|ru|de",
		MsgLangCurrent:     "🌐 %s, limba ta actuală: %s. Utilizare: !lang hu|ro|en|ru|de",
		MsgLangInvalidCmd:  "🌐 %s, limbă necunoscută: %s. Utilizare: !lang hu|ro|en|ru|de",
		MsgHelpHeader:      "📖 Ajutor YnM-Go — nivelul tău: %s | Limbă: !lang hu|ro|en|ru|de",
		MsgHelpFooter:      "Detalii: %shelp <comandă> (ex. %shelp kell) | Web: https://ynm-go.ynm.hu | Stats: https://ynm-go.ynm.hu/stats",
		MsgHelpSentPrivate: "📖 %s, ți-am trimis ajutorul în mesaj privat. Detalii: %shelp <comandă>",
		MsgHelpSentNotice:  "📖 %s, ți-am trimis ajutorul ca notice. Detalii: %shelp <comandă>",
		MsgHelpUnknown:     "Comandă necunoscută: %s (folosește: %shelp)",
		MsgHelpNoPerm:      "Pentru comanda %s este necesar nivelul %s. Nivelul tău: %s.",
	})
}
