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

// Plugin-válaszok nyelve a kérő !lang beállítása szerint
// (YnMLang.LangForNick, alap: angol). Sorrend mindenhol: HU, RO, EN, RU.

import (
	"strings"

	"git.ynm.hu/markus/YnM-Go/YnMIrC"
	"git.ynm.hu/markus/YnM-Go/YnMLang"
)

// ynmLang a kérő nyelve nick alapján (fallback: en).
func ynmLang(nick string) string {
	return YnMLang.LangForNick(nick)
}

// ynmPick a kérő nyelvének megfelelő szöveget adja vissza.
func ynmPick(nick, hu, ro, en, ru string, de ...string) string {
	return YnMLang.Pick(YnMLang.LangForNick(nick), hu, ro, en, ru, de...)
}

// ynmPickLang már ismert nyelvhez (pl. formázó függvények lang paramétere).
func ynmPickLang(lang, hu, ro, en, ru string, de ...string) string {
	return YnMLang.Pick(lang, hu, ro, en, ru, de...)
}

// ynmMsgNick a kérő nickje: msg.Nick, hiányában a Sender nick része.
func ynmMsgNick(msg YnMIrC.Message) string {
	if msg.Nick != "" {
		return msg.Nick
	}
	return strings.Split(msg.Sender, "!")[0]
}

// ynmTr régi HU/RO/EN helper (RU-ra az angolt adja); új kód ynmPick-et használjon.
func ynmTr(nick, hu, ro, en string) string {
	return ynmPick(nick, hu, ro, en, en)
}
