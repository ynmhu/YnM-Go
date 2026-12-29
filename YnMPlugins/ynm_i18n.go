package ynm

// Új parancsok válaszainak nyelve a felhasználó !lang beállítása szerint
// (alap: angol, ahogy a bot közös alapértelmezése).

import "git.ynm.hu/markus/YnM-Go/YnMLang"

func ynmTr(nick, hu, ro, en string) string {
	switch YnMLang.ResolveUserLang(nick, "") {
	case "hu":
		return hu
	case "ro":
		return ro
	default:
		return en
	}
}
