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

package command

import (
	"sort"
	"strings"
)

// PluginFor maps a command name to its panel plugin key (enable_* in
// ynm.yaml). Every command plugin/module is represented so the panel
// permission level applies uniformly. Unknown commands return "".
var commandPlugin = map[string]string{
	"help": "enable_help", "lang": "enable_help",
	"replymode": "enable_help", "reply": "enable_help", "valaszmod": "enable_help", "válaszmód": "enable_help",
	"ping": "enable_ping", "nevnap": "enable_nameday", "ma": "enable_onthisday", "onthisday": "enable_onthisday",
	"ora": "enable_ora", "orak": "enable_ora", "delora": "enable_ora",
	"horoszkop": "enable_horoscope", "ido": "enable_weather", "weather": "enable_weather",
	"quote": "enable_quote", "idezet": "enable_quote", "idézet": "enable_quote",
	"seen": "enable_seen", "sms": "enable_sms", "alexa": "enable_alexa",
	"status": "enable_status", "ynmstatus": "enable_status", "diskstatus": "enable_disk_monitor",
	"vicc": "enable_joke", "vicc_refresh": "enable_joke", "vicc_test": "enable_joke",
	"vicc_debug": "enable_joke", "vicc_length": "enable_joke",
	"xp": "enable_xp", "rank": "enable_xp", "topxp": "enable_xp", "xptop": "enable_xp",
	"ranks": "enable_xp", "stats": "enable_xp",
	"mp3scan": "enable_mp3scanner", "mp3info": "enable_mp3scanner", "mp3test": "enable_mp3scanner",
	"mp3debug": "enable_mp3scanner", "testacoustid": "enable_mp3scanner", "jogvedelem": "enable_copyright_watch",
	"monitor": "enable_resource_monitor", "stopmonitor": "enable_resource_monitor", "resourcestatus": "enable_resource_monitor",
	"link": "enable_link", "forum": "enable_forum", "hirek": "enable_hirek",
	"kapu": "enable_kapu", "webhook": "enable_webhook",
	"kell": "enable_movie_request", "keresek": "enable_movie_request",
	"ok": "enable_movie_completion", "del": "enable_movie_deletion",
	"info": "enable_jellyfin_info", "jf": "enable_jellyfin_info", "jfstatus": "enable_jellyfin_info",
	"film": "enable_media_ajanlat", "jfreset": "enable_media_activity",
	"jfsuspend": "enable_media_activity", "jfunsuspend": "enable_media_activity",
	"git": "enable_git", "checkgit": "enable_git", "imdb": "enable_imdb",
	"ssh": "enable_ssh", "nmap": "enable_nmap", "dns": "enable_dns", "nslookup": "enable_dns",
	"muse": "enable_ai_providers", "claude": "enable_ai_providers", "deepseek": "enable_ai_providers",
	"fb":  "enable_facebook",
	"gpt": "enable_ai_providers", "gemini": "enable_ai_providers",
	"ip": "enable_ip", "pinghost": "enable_pinghost", "uptime": "enable_uptime", "alerttest": "enable_uptime",
	"learn": "enable_learn", "yt": "enable_youtube", "youtube": "enable_youtube",
	"service": "enable_service_m", "tconfig": "enable_torrent_rss",
	"heti": "enable_weekly_report", "weeklyreport": "enable_weekly_report",
	"frissites": "enable_weekly_report", "riasztas": "enable_idojaras_riasztas",
	"lista": "enable_lista", "emlekezteto": "enable_emlekezteto", "emlékeztető": "enable_emlekezteto",
	"emlekeztetok": "enable_emlekezteto",
	"szavazas":     "enable_szavazas", "szavazás": "enable_szavazas", "szavaz": "enable_szavazas",
	"fordit": "enable_fordit", "fordít": "enable_fordit", "nota": "enable_nota",
	"otthon": "enable_otthon", "szamla": "enable_szamla", "számla": "enable_szamla",
	"szamlak": "enable_szamla", "számlák": "enable_szamla", "viz": "enable_szamla", "víz": "enable_szamla",
	"villany": "enable_szamla", "aram": "enable_szamla", "áram": "enable_szamla",
	"gaz": "enable_szamla", "gáz": "enable_szamla", "kesz": "enable_szamla", "kész": "enable_szamla",
	"szekelyhon": "enable_szekelyhon",
	"join":       "enable_whatsapp", "add": "enable_whatsapp",
	"telegram": "enable_telegram",
	"restart":  "enable_control", "reboot": "enable_control", "die": "enable_control",
	"apitoken": "enable_control", "api": "enable_control", "owner": "enable_control",
	"reload": "enable_control", "rebuild": "enable_control", "rehash": "enable_control",
	"update": "enable_update", "upgrade": "enable_update", "version": "enable_update",
	"o": "enable_admin", "op": "enable_admin", "h": "enable_admin", "halfop": "enable_admin",
	"v": "enable_admin", "voice": "enable_admin", "t": "enable_admin", "topic": "enable_admin",
	"mode": "enable_admin", "clearmode": "enable_admin", "cycle": "enable_admin", "ynm": "enable_admin",
	"msg": "enable_admin", "meghivo": "enable_admin", "meghívó": "enable_admin", "invite": "enable_admin",
	"register": "enable_admin", "cs": "enable_admin",
	"ban": "enable_moderation", "unban": "enable_moderation",
	"kick": "enable_moderation", "kickban": "enable_moderation",
	"banlist": "enable_moderation", "bansearch": "enable_moderation", "sb": "enable_moderation",
	"gag": "enable_moderation", "ungag": "enable_moderation", "warn": "enable_moderation",
	"exempt": "enable_moderation", "unexempt": "enable_moderation",
	"invexempt": "enable_moderation", "uninvexempt": "enable_moderation",
	"web":  "enable_webhook",
	"tama": "enable_tamagotchi", "etet": "enable_tamagotchi",
	"itat": "enable_tamagotchi", "jatszik": "enable_tamagotchi",
	"altat": "enable_tamagotchi", "simogat": "enable_tamagotchi",
}

// PluginFor returns the panel plugin key for a command, or "".
func PluginFor(cmd string) string {
	return commandPlugin[strings.ToLower(strings.TrimSpace(cmd))]
}

// ProtectedFloor is the lowest level a dangerous command may ever be
// lowered to from the panel. 0 means no floor beyond the default.
var protectedFloor = map[string]int{
	// Owner-only server/system commands (Márkus, 2026-12-30): panel
	// plugin level must never lower these below owner.
	"restart": 4, "reboot": 4, "die": 4, "reload": 4, "rebuild": 4,
	"apitoken": 4, "api": 4, "owner": 4,
	"rehash": 4, "update": 4, "upgrade": 4, "version": 4, "add": 4,
	"muse": 4, "claude": 4, "deepseek": 4, "gpt": 4, "gemini": 4, "fb": 4,
	"diskstatus": 4, "checkgit": 4, "jogvedelem": 4,
	"status": 4, "ynmstatus": 4, "uptime": 4, "ip": 4, "dns": 4, "nslookup": 4,
	"ssh": 4, "nmap": 4, "pinghost": 4, "service": 4, "monitor": 4,
	"stopmonitor": 4, "resourcestatus": 4, "mode": 4, "clearmode": 4,
	"mp3scan": 4, "mp3info": 4, "mp3test": 4, "mp3debug": 4, "testacoustid": 4,
	"tconfig": 4, "jfreset": 4, "jfsuspend": 4, "jfunsuspend": 4,
	"heti": 4, "weeklyreport": 4, "frissites": 4, "learn": 4, "delora": 4,
	"vicc_refresh": 4, "vicc_test": 4, "vicc_debug": 4, "vicc_length": 4,
	"o": 4, "op": 4, "h": 4, "halfop": 4, "v": 4, "voice": 4, "t": 4, "topic": 4,
	"cycle": 4, "sessiondebug": 4, "debugsession": 4, "msg": 4,
	"meghivo": 4, "meghívó": 4, "invite": 4, "register": 4, "cs": 4, "telegram": 4,
	// Web Help sor/lezárás: admin minimum, panel nem viheti lejjebb.
	"queue": 3, "close": 3, "alerttest": 3,
	// VIP minimum services (Márkus, 2026-12-30): panel must not
	// lower these below VIP. Kapu is VIP in its activated channel.
	"kapu": 1, "vicc": 1, "horoszkop": 1, "ido": 1, "weather": 1,
	"emlekezteto": 1, "emlékeztető": 1, "emlekeztetok": 1,
	"kell": 1, "info": 1, "jf": 1, "jfstatus": 1, "film": 1,
	"nevnap": 1, "quote": 1, "idezet": 1, "idézet": 1, "ma": 1, "onthisday": 1,
	"xp": 1, "rank": 1, "topxp": 1, "xptop": 1, "ranks": 1, "stats": 1,
	"sms": 1, "lista": 1, "szavazas": 1, "szavazás": 1, "szavaz": 1,
	"fordit": 1, "fordít": 1, "nota": 1, "seen": 1, "ora": 1, "orak": 1,
	"imdb": 1, "otthon": 1, "szamla": 1, "számla": 1, "szamlak": 1, "számlák": 1,
	"viz": 1, "villany": 1, "gaz": 1, "kesz": 1, "replymode": 1, "reply": 1,
	"valaszmod": 1, "válaszmód": 1, "web": 1, "join": 3, "ok": 3, "del": 3,
	"keresek": 2, "riasztas": 3,
	// Moderation commands: mod minimum, panel cannot lower.
	"ban": 2, "unban": 2, "kick": 2, "kickban": 2, "banlist": 2,
	"bansearch": 2, "sb": 2, "gag": 2, "ungag": 2, "warn": 2,
	"exempt": 2, "unexempt": 2, "invexempt": 2, "uninvexempt": 2,
	// Tamagotchi gondozás VIP minimum (mint a szolgáltatások).
	"tama": 1, "etet": 1, "itat": 1, "jatszik": 1, "altat": 1, "simogat": 1,
}

// FloorFor returns the protected minimum level for a command.
func FloorFor(cmd string) int {
	return protectedFloor[strings.ToLower(strings.TrimSpace(cmd))]
}

// pluginKeyAliases maps commandPlugin keys that differ from the
// config/panel plugin key (enable_* in ynm.yaml).
var pluginKeyAliases = map[string]string{
	"enable_weekly_report": "enable_weeklyreport",
	"enable_youtube":       "enable_yt",
}

// displayOnlyCommands are real commands not (yet) in commandPlugin,
// shown on the panel plugin card only; dispatch is unchanged.
var displayOnlyCommands = map[string]string{}

// CommandsByPlugin inverts commandPlugin: panel plugin key -> sorted
// command names (main commands and aliases together).
func CommandsByPlugin() map[string][]string {
	out := map[string][]string{}
	add := func(cmd, plugin string) {
		if alias, ok := pluginKeyAliases[plugin]; ok {
			plugin = alias
		}
		out[plugin] = append(out[plugin], cmd)
	}
	for cmd, plugin := range commandPlugin {
		add(cmd, plugin)
	}
	for cmd, plugin := range displayOnlyCommands {
		add(cmd, plugin)
	}
	for plugin := range out {
		sort.Strings(out[plugin])
	}
	return out
}
