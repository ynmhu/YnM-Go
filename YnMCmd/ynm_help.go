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

package YnMCmd

import (
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"git.ynm.hu/markus/YnM-Go/YnMAdmin"
	"git.ynm.hu/markus/YnM-Go/YnMIrC"
	"git.ynm.hu/markus/YnM-Go/YnMLang"
	"git.ynm.hu/markus/YnM-Go/YnMModule"
	"git.ynm.hu/markus/YnM-Go/internal/command"
)

// HelpPlugin: jogosultság szerinti súgó.
// Szintskála (YnMModule.HasMinAdminLevelWithDB): 0=user, 1=VIP, 2=mod (OP), 3=admin, 4=owner.
type HelpPlugin struct {
	bot         *YnMIrC.Client
	adminPlugin *owner.YnmAdminPlugin
	mu          sync.Mutex
	lastHelp    map[string]time.Time
}

type CommandInfo struct {
	Desc     string
	MinLevel int // 0=user, 1=VIP, 2=mod/OP, 3=admin, 4=owner
	Aliases  []string
}

type CommandCategory struct {
	Name     string
	MinLevel int
	Commands map[string]CommandInfo
}

var levelNames = map[int]string{
	0: "Felhasználó",
	1: "VIP",
	2: "OP / Moderátor",
	3: "Admin",
	4: "Owner",
}

// A tényleges kód jogosultságai alapján, a 2026-12-27-i plugin-leltár szerint.
// Csak engedélyezett funkciók szerepelnek: kikapcsolt botmanager, huntorrent,
// partyline console és slave-only parancsok nincsenek benne.
var commandList = []CommandCategory{
	{
		Name: "Felhasználó parancsok", MinLevel: 0,
		Commands: map[string]CommandInfo{
			"!help":        {Desc: "Súgó a saját jogosultságod szerint: !help vagy !help <parancs>", MinLevel: 0},
			"!kell":        {Desc: "Filmkérés (VIP): !kell <cím> [év] (pl. !kell Mennydörgés 2012)", MinLevel: 1},
			"!info":        {Desc: "Film/sorozat keresése az YnM Media kínálatában (VIP): !info <cím>", MinLevel: 1},
			"!horoszkop":   {Desc: "Horoszkóp: !horoszkop <jegy> [napi|heti|havi|hétvégi]", MinLevel: 1},
			"!ido":         {Desc: "Időjárás: !ido <hely>", MinLevel: 1},
			"!nevnap":      {Desc: "Névnap: !nevnap [név|dátum]", MinLevel: 1},
			"!quote":       {Desc: "Napi idézet (Muse & YnM, reggel 07:30-kor is megy)", MinLevel: 1, Aliases: []string{"!idezet", "!idézet"}},
			"!ma":          {Desc: "Ezen a napon történt", MinLevel: 1, Aliases: []string{"!onthisday"}},
			"!xp":          {Desc: "XP pontok: !xp [nick], rang/szint: !rank, toplista: !topxp, rangok: !ranks, statisztika: !stats — https://ynm-go.ynm.hu/stats", MinLevel: 1, Aliases: []string{"!ranks"}},
			"!lang":        {Desc: "Nyelv beállítása: !lang hu|ro|en|ru|de (alap: angol/panel nyelve; bot válaszok és !help ezen a nyelven)", MinLevel: 0},
			"!replymode":   {Desc: "Válasz mód: !replymode private|notice|channel (alap: private; panel profilban is állítható)", MinLevel: 1, Aliases: []string{"!reply", "!valaszmod", "!válaszmód"}},
			"!rank":        {Desc: "Saját rang, szint és helyezés: !rank [nick] — https://ynm-go.ynm.hu/stats", MinLevel: 1},
			"!topxp":       {Desc: "XP toplista a csatornán: !topxp (alias: !xptop, !xp top) — https://ynm-go.ynm.hu/stats", MinLevel: 1, Aliases: []string{"!xptop"}},
			"!stats":       {Desc: "Csatorna XP statisztika: !stats [#csatorna] — https://ynm-go.ynm.hu/stats (globális bot statisztika ownertől: !stats global)", MinLevel: 1},
			"!sms":         {Desc: "Offline üzenet: !sms <nick> <üzenet>, lista: !sms list, törlés: !sms clear", MinLevel: 1},
			"!jf":          {Desc: "Jellyfin aktivitás/status (VIP)", MinLevel: 1, Aliases: []string{"!jfstatus"}},
			"!checkgit":    {Desc: "Figyelt git repók ellenőrzése (owner)", MinLevel: 4},
			"!diskstatus":  {Desc: "Lemezek állapota (owner)", MinLevel: 4},
			"!lista":       {Desc: "Bevásárlólista: !lista | !lista tej, kenyér | !lista kesz tej", MinLevel: 1},
			"!emlekezteto": {Desc: "Emlékeztető: !emlekezteto holnap 8:00 orvos | !emlekeztetok", MinLevel: 1, Aliases: []string{"!emlékeztető", "!emlekeztetok"}},
			"!szavazas":    {Desc: "Szavazás: !szavazas Kérdés? | opció1 | opció2, szavazás: !szavaz 1", MinLevel: 1, Aliases: []string{"!szavazás", "!szavaz"}},
			"!fordit":      {Desc: "Fordítás HU/RO/EN/RU/DE: !fordit ro->hu szöveg", MinLevel: 1, Aliases: []string{"!fordít"}},
			"!nota":        {Desc: "Legszebb Nóták keresés: !nota keresőszó", MinLevel: 1},
			"!jogvedelem":  {Desc: "Jogvédettség figyelő állapota (owner)", MinLevel: 4},
			"login":        {Desc: "Bejelentkezés privátban: login <nick> <jelszó>", MinLevel: 0},
			"logout":       {Desc: "Kijelentkezés privátban: logout", MinLevel: 0},
			"auth":         {Desc: "Azonosítás állapota privátban: auth", MinLevel: 0},
			"setpass":      {Desc: "Jelszó beállítása privátban: setpass <jelszó>", MinLevel: 0},
			"chgpass":      {Desc: "Jelszó cseréje privátban: chgpass <régi> <új> → email kód → chgpass <kód>", MinLevel: 0},
			"forgetpass":   {Desc: "Elfelejtett jelszó kezelése privátban: forgetpass", MinLevel: 0},
			"setmail":      {Desc: "E-mail cím beállítása privátban: setmail <email>", MinLevel: 0},
			"addhost":      {Desc: "Hostmask hozzáadása privátban: addhost <hostmask>", MinLevel: 0},
			"delhost":      {Desc: "Hostmask törlése privátban: delhost [hostmask]", MinLevel: 0},
		},
	},
	{
		Name: "VIP parancsok", MinLevel: 1,
		Commands: map[string]CommandInfo{
			"!film":        {Desc: "Véletlen filmajánló az YnM Mediából", MinLevel: 1},
			"!seen":        {Desc: "Mikor és mit írt utoljára: !seen <nick>", MinLevel: 1},
			"!ora":         {Desc: "Emlékeztető: !ora <idő> <üzenet>", MinLevel: 1},
			"!orak":        {Desc: "Emlékeztetők listája", MinLevel: 1},
			"!vicc":        {Desc: "Vicc kiírása", MinLevel: 1},
			"!tama":        {Desc: "Tamagotchi robot YnM & Muse állapota + rendszeradatok, gondozók: !tama top — https://ynm-go.ynm.hu/tamagotchi", MinLevel: 1},
			"!etet":        {Desc: "Tamagotchi etetése névre szólóan (film letöltés is eteti)", MinLevel: 1, Aliases: []string{"!itat", "!jatszik", "!altat", "!simogat"}},
			"!vicc_debug":  {Desc: "Vicc plugin debug információ", MinLevel: 4},
			"!vicc_length": {Desc: "Vicc kiírása hossz alapján", MinLevel: 4},
			"!uptime":      {Desc: "Oldalak állapota (!uptime bot = bot futási idő)", MinLevel: 4},
			"!status":      {Desc: "Bot/rendszer állapot: !status [full|network|disk|system|pid|global|help]", MinLevel: 4},
			"!ynmstatus":   {Desc: "YnM admin plugin állapota", MinLevel: 4},
			"!imdb":        {Desc: "Film információ: !imdb <cím>", MinLevel: 1},
			"!ip":          {Desc: "IP/domain információ: !ip <ip|domain>", MinLevel: 4},
			"!dns":         {Desc: "DNS lekérdezés: !dns <domain> [típus]", MinLevel: 4, Aliases: []string{"!nslookup"}},
			"!web":         {Desc: "Webes belépési jelszó kérése privátban", MinLevel: 1},
			"!kapu":        {Desc: "Kapu kezelés: !kapu nyit|zar|allapot", MinLevel: 1},
			"!otthon":      {Desc: "Home Assistant állapot: fűtés, lámpák, kapu, hőmérséklet", MinLevel: 1},
			"!v":           {Desc: "Voice adása/levétele: !v [nick...]", MinLevel: 4, Aliases: []string{"!voice"}},
			"!t":           {Desc: "Csatorna topic beállítása: !t <topic>", MinLevel: 4},
			"!ynm":         {Desc: "YnM kezelés: !ynm info|channels|set|add|del|+plugin|-plugin|plugins (alparancstól függő joggal)", MinLevel: 1},
			"!who":         {Desc: "Discord információ (csak Discordon)", MinLevel: 1, Aliases: []string{"!discordinfo"}},
		},
	},
	{
		Name: "OP / Moderátor parancsok", MinLevel: 2,
		Commands: map[string]CommandInfo{
			"!o":            {Desc: "OP adása/levétele: !o [nick...]", MinLevel: 4, Aliases: []string{"!op"}},
			"!h":            {Desc: "Halfop adása/levétele: !h [nick...]", MinLevel: 4, Aliases: []string{"!halfop"}},
			"!automode":     {Desc: "Automode jog után automatikus (VIP +v, mod +h, operator +o, admin/owner alap +v, magának +o is): !automode [nick] +o|+h|+v|on|off, lista: !automode list", MinLevel: 1},
			"!keresek":      {Desc: "Függő filmkérések listája", MinLevel: 2},
			"!ban":          {Desc: "Ban: !ban [#csatorna] <nick|mask> [30m/12h/7d/0] [host|ident|full|nick] [sticky] [indok]", MinLevel: 2, Aliases: []string{"!kickban"}},
			"!unban":        {Desc: "Ban levétele: !unban [#csatorna] <mask|#id|nick>", MinLevel: 2},
			"!kick":         {Desc: "Kick: !kick [#csatorna] <nick> [indok]", MinLevel: 2},
			"!banlist":      {Desc: "Banlista/keresés: !banlist [#csatorna] [keresés]", MinLevel: 2, Aliases: []string{"!bansearch", "!sb"}},
			"!gag":          {Desc: "Némítás (+q): !gag [#csatorna] <nick|mask> [idő], levétel: !ungag", MinLevel: 2, Aliases: []string{"!ungag"}},
			"!warn":         {Desc: "Figyelmeztetés (warn→kick→ban lépcső): !warn [#csatorna] <nick> [indok]", MinLevel: 2},
			"!exempt":       {Desc: "Exempt (+e) lista: !exempt [#csatorna] <nick|mask> [idő], levétel: !unexempt; invite kivétel (+I): !invexempt / !uninvexempt", MinLevel: 2, Aliases: []string{"!unexempt", "!invexempt", "!uninvexempt"}},
			"!monitor":      {Desc: "Resource monitor indítása", MinLevel: 4},
			"!stopmonitor":  {Desc: "Resource monitor leállítása", MinLevel: 4},
			"!vicc_refresh": {Desc: "Viccek frissítése", MinLevel: 4},
			"!vicc_test":    {Desc: "Vicc plugin tesztelése", MinLevel: 4},
		},
	},
	{
		Name: "Admin parancsok", MinLevel: 3,
		Commands: map[string]CommandInfo{
			"!ok":             {Desc: "Filmkérés teljesítettnek jelölése: !ok <PIN>", MinLevel: 3},
			"!join":           {Desc: "WhatsApp csatlakozási kérelmek (admin/owner, privát): !join list | !join approve <id> | !join reject <id> | !join status; IRC csatornába belépés (owner): !join #csatorna [kulcs]", MinLevel: 3},
			"!del":            {Desc: "Filmkérés törlése: !del <PIN>", MinLevel: 3},
			"!ping":           {Desc: "Bot ping válasz (IRC, látogatónak rate limittel)", MinLevel: 0},
			"!pinghost":       {Desc: "Host pingelése: !pinghost <host>", MinLevel: 4},
			"!ssh":            {Desc: "TCP port ellenőrzése: !ssh <host> <port>", MinLevel: 4},
			"!service":        {Desc: "Szolgáltatás kezelése: !service <név> start|stop|restart|status|reload", MinLevel: 4},
			"!resourcestatus": {Desc: "Resource állapot részletesen", MinLevel: 4},
			"!mode":           {Desc: "Csatornamód beállítása: !mode [#csatorna] <mode> [param]", MinLevel: 4},
			"!clearmode":      {Desc: "Mentett csatornamódok törlése", MinLevel: 4},
			"!nmap":           {Desc: "Hálózati portszkennelés: !nmap <host> [opciók], segítség: !nmap help", MinLevel: 4},
			"!tconfig":        {Desc: "Torrent RSS config: !tconfig [enable|disable|status|test]", MinLevel: 4, Aliases: []string{"!torrentconfig"}},
			"!mp3scan":        {Desc: "MP3 ellenőrzés indítása", MinLevel: 4},
			"!heti":           {Desc: "Heti jelentés azonnal (vasárnap 19:00-kor automatikus #YnM-be)", MinLevel: 4, Aliases: []string{"!weeklyreport"}},
			"!szamla":         {Desc: "Saját számlák privátban + ACL: !viz 500 | !számlák | !szamla acl add <nick> view,pay | !számlák @tulajdonos | !kesz viz", MinLevel: 1, Aliases: []string{"!számla", "!szamlak", "!számlák", "!viz", "!víz", "!villany", "!aram", "!áram", "!gaz", "!gáz", "!kesz", "!kész"}},
			"!frissites":      {Desc: "Frissítés- és cert-állapot CT-nként", MinLevel: 4},
			"!riasztas":       {Desc: "Időjárás-riasztás ellenőrzés Csíkszeredára", MinLevel: 3},
			"!mp3info":        {Desc: "MP3 információ", MinLevel: 4},
			"!mp3test":        {Desc: "MP3 teszt", MinLevel: 4},
			"!mp3debug":       {Desc: "MP3 debug információ", MinLevel: 4},
			"!testacoustid":   {Desc: "AcoustID teszt", MinLevel: 4},
			"sessiondebug":    {Desc: "Saját session debug privátban: sessiondebug", MinLevel: 4, Aliases: []string{"debugsession"}},
		},
	},
	{
		Name: "Owner parancsok", MinLevel: 4,
		Commands: map[string]CommandInfo{
			"!restart":     {Desc: "Bot újraindítása", MinLevel: 4, Aliases: []string{"!reboot"}},
			"!die":         {Desc: "Bot leállítása", MinLevel: 4},
			"!owner":       {Desc: "Owner megerősítés veszélyes parancsokhoz privátban: !owner <user> <jelszó> (24 óráig érvényes)", MinLevel: 4},
			"!apitoken":    {Desc: "Új API token kérése panelhez (owner): !apitoken → kód privátban → !apitoken <kód> privátban → token privátban, panel: Bot vezérlés → API token beírása", MinLevel: 4},
			"!api":         {Desc: "API kapcsoló (owner): !api status | !api on | !api off", MinLevel: 4},
			"!meghivo":     {Desc: "Meghívó kód generálása (owner, privát válasz): !meghivo | !meghivo <email> | !meghivo <nick> — egyszer használatos, 7 napig érvényes", MinLevel: 4, Aliases: []string{"!invite", "!meghívó"}},
			"!register":    {Desc: "Csatorna regisztrálása ChanServnél a bot fiókjára (csak owner, privát válasz): !register chan | !register chan #csatorna", MinLevel: 4},
			"!telegram":    {Desc: "Telegram adapter állapot (owner): !telegram — beállítás panel Bot Control → Telegram", MinLevel: 4},
			"!queue":       {Desc: "Web Help sor (admin/owner): !queue — aktív beszélgetés + várakozók listája (alias: !web list); válasz simán, kód nem kell", MinLevel: 3},
			"!close":       {Desc: "Web Help lezárása (admin/owner): !close — aktív beszélgetés lezárása, sorban következő lép elő", MinLevel: 3},
			"!alerttest":   {Desc: "WhatsApp riasztás próba (admin/owner): !alerttest — (Teszt) üzenet WhatsApp csoportba + owner privátba", MinLevel: 3},
			"!cs":          {Desc: "ChanServ/X parancs a bot nevében (csak owner, privát válasz): !cs info | !cs set #csatorna entrymsg <szöveg> | !cs access #csatorna list — drop/transfer kóddal", MinLevel: 4},
			"!reload":      {Desc: "Build és újraindítás", MinLevel: 4, Aliases: []string{"!rebuild"}},
			"!rehash":      {Desc: "Config újratöltése", MinLevel: 4},
			"!cycle":       {Desc: "Csatorna újracsatlakozás: !cycle [másodperc] [#csatorna] (pl. !cycle 5 = 5 mp múlva vissza), !cycle auto on/off", MinLevel: 4},
			"!topic":       {Desc: "Konfigurált topicok frissítése: !topic [all|#csatorna|status|db]", MinLevel: 4},
			"!version":     {Desc: "Verzió információ", MinLevel: 4},
			"!update":      {Desc: "Bot frissítése gitről", MinLevel: 4},
			"!upgrade":     {Desc: "Bot frissítése és újraépítése", MinLevel: 4},
			"!learn":       {Desc: "Tanított definíciók kezelése: !learn add|del|rep ...", MinLevel: 4},
			"??":           {Desc: "Tanított definíció keresése: ??<kulcsszó> vagy ??<kategória>", MinLevel: 4},
			"!delora":      {Desc: "Emlékeztető törlése: !delora <ID>", MinLevel: 4},
			"!jfreset":     {Desc: "Jellyfin aktivitás reset: !jfreset <user|all>", MinLevel: 4},
			"!jfsuspend":   {Desc: "Jellyfin user felfüggesztése: !jfsuspend <user>", MinLevel: 4},
			"!jfunsuspend": {Desc: "Jellyfin user visszaengedése: !jfunsuspend <user>", MinLevel: 4},
			"!muse":        {Desc: "AI válasz saját kulccsal (owner): !Muse <kérdés> — kulcs: panel → AI providerek", MinLevel: 4, Aliases: []string{"!Muse"}},
			"!claude":      {Desc: "AI válasz saját kulccsal (owner): !Claude <kérdés> — kulcs: panel → AI providerek", MinLevel: 4, Aliases: []string{"!Claude"}},
			"!deepseek":    {Desc: "AI válasz saját kulccsal (owner): !Deepseek <kérdés> — kulcs: panel → AI providerek", MinLevel: 4, Aliases: []string{"!Deepseek"}},
			"!gpt":         {Desc: "AI válasz saját kulccsal (owner): !Gpt <kérdés> — kulcs: panel → AI providerek", MinLevel: 4, Aliases: []string{"!Gpt"}},
			"!gemini":      {Desc: "AI válasz saját kulccsal (owner): !Gemini <kérdés> — kulcs: panel → AI providerek", MinLevel: 4, Aliases: []string{"!Gemini"}},
			"!add":         {Desc: "Felhasználó/jog (owner): IRC-n !add <vip|mod|operator|admin|user> <nick> <host|hostmask>, WhatsAppon !add <jog> <nick> <telefonszám> | !add del <nick> | !add list", MinLevel: 4},
			"!msg":         {Desc: "Privát IRC üzenet küldése (owner): !msg <nick> <szöveg> — csatornában és privátban is, minden előtaggal", MinLevel: 4},
			"!fb":          {Desc: "Facebook oldal poszt (owner): !fb <szöveg> | !fb frissites <cím> | <teljes leírás> | !fb uj-szolgaltatas <cím> | <leírás> | link: https://... | kep: https://... | !fb karbantartas <cím> | <leírás> | !fb forum <cím> | <leírás> — előnézet+kód privátban, megerősítés: !fb <kód> privátban; beállítás: panel → Facebook oldal", MinLevel: 4},
		},
	},
}

func NewHelpPlugin(bot *YnMIrC.Client, adminPlugin *owner.YnmAdminPlugin) *HelpPlugin {
	return &HelpPlugin{bot: bot, adminPlugin: adminPlugin, lastHelp: make(map[string]time.Time)}
}

// userLevel a HasMinAdminLevelWithDB skáláján: 0=user, 1=VIP, 2=mod, 3=admin, 4=owner.
func (p *HelpPlugin) userLevel(nick, hostmask, channel string) int {
	for lvl := 4; lvl >= 1; lvl-- {
		if YnMModule.HasMinAdminLevelWithDB(p.adminPlugin.Db, nick, hostmask, channel, lvl) {
			return lvl
		}
	}
	return 0
}

func displayCommand(cmd, prefix string) string {
	if strings.HasPrefix(cmd, "!") && prefix != "!" {
		return prefix + strings.TrimPrefix(cmd, "!")
	}
	return cmd
}

// CommandMinLevel returns the minimum permission level of a command
// (0=user, 1=VIP, 2=mod, 3=admin, 4=owner) from the help table.
func CommandMinLevel(name string) (int, bool) {
	_, info, ok := lookupCommand(name)
	return info.MinLevel, ok
}

func lookupCommand(name string) (string, CommandInfo, bool) {
	name = strings.ToLower(strings.TrimSpace(name))
	for _, cat := range commandList {
		for cmd, info := range cat.Commands {
			if strings.ToLower(cmd) == name || strings.TrimPrefix(strings.ToLower(cmd), "!") == name {
				return cmd, info, true
			}
			for _, alias := range info.Aliases {
				if strings.ToLower(alias) == name || strings.TrimPrefix(strings.ToLower(alias), "!") == name {
					return cmd, info, true
				}
			}
		}
	}
	return "", CommandInfo{}, false
}

// Fontos parancsok leírása románul és angolul. A magyar leírás a commandListben van;
// hiányzó fordításnál a magyar szöveg marad.
var commandDescByLang = map[string]map[string]string{
	"en": {
		"!help":      "Help for your permission level: !help or !help <command>",
		"!kell":      "Movie request (VIP): !kell <title> [year] (e.g. !kell Thunder 2012)",
		"!info":      "Search movies/series on YnM Media (VIP): !info <title>",
		"!horoszkop": "Horoscope: !horoszkop <sign> [daily|weekly|monthly|weekend]",
		"!ido":       "Weather: !ido <place>", "!nevnap": "Name day: !nevnap [name|date]",
		"!quote": "Daily quote", "!ma": "On this day in history",
		"!xp":        "XP points: !xp [nick], rank: !rank, leaderboard: !topxp, ranks: !ranks, stats: !stats — https://ynm-go.ynm.hu/stats",
		"!lang":      "Set your language: !lang hu|ro|en|ru|de (default: English/panel language; bot replies and !help use it)",
		"!replymode": "Reply mode: !replymode private|notice|channel (default: private; also in panel profile)",
		"!rank":      "Your rank, level and position: !rank [nick] — https://ynm-go.ynm.hu/stats",
		"!topxp":     "Channel XP leaderboard: !topxp — https://ynm-go.ynm.hu/stats",
		"!stats":     "Channel XP statistics: !stats [#channel] — https://ynm-go.ynm.hu/stats",
		"!sms":       "Offline message: !sms <nick> <message>, list: !sms list, delete: !sms clear",
		"!jf":        "YnM Media activity/status (VIP)", "!checkgit": "Check watched git repositories",
		"!diskstatus": "Disk status", "!jogvedelem": "Copyright-watch status",
		"login": "Log in privately: login <nick> <password>", "logout": "Log out privately: logout",
		"auth": "Authentication status privately: auth", "setpass": "Set password privately: setpass <password>",
		"chgpass": "Change password privately: chgpass <old> <new>", "setmail": "Set e-mail privately: setmail <email>",
		"!film": "Random movie recommendation from YnM Media", "!gpt": "AI answer: !gpt <question>",
		"!seen": "When and what someone last wrote: !seen <nick>", "!ora": "Reminder: !ora <time> <message>",
		"!orak": "List reminders", "!vicc": "Show a joke",
		"!uptime": "Site status (!uptime bot = bot uptime)", "!status": "Bot/system status: !status [full|network|disk|system|pid|global|help]",
		"!imdb": "Movie information: !imdb <title>", "!ip": "IP/domain information: !ip <ip|domain>",
		"!dns": "DNS lookup: !dns <domain> [type]", "!kapu": "Gate control: !kapu nyit|zar|allapot",
		"!v": "Give/remove voice: !v [nick...]", "!t": "Set channel topic: !t <topic>",
		"!o": "Give/remove OP: !o [nick...]", "!h": "Give/remove halfop: !h [nick...]",
		"!keresek": "List pending movie requests", "!ok": "Mark movie request completed: !ok <PIN>",
		"!del": "Delete movie request: !del <PIN>", "!pinghost": "Ping a host: !pinghost <host>",
		"!service": "Manage service: !service <name> start|stop|restart|status|reload",
		"!restart": "Restart the bot", "!die": "Stop the bot", "!apitoken": "New API token for the panel (owner): !apitoken → code privately → !apitoken <code> privately → token privately, panel: Bot vezérlés → API token beírása", "!api": "API switch (owner): !api status | !api on | !api off", "!meghivo": "Generate invitation code (owner, private reply): !meghivo | !meghivo <email> | !meghivo <nick> — single use, valid 7 days", "!register": "Register a channel with ChanServ under the bot account (owner only, private reply): !register chan | !register chan #channel", "!telegram": "Telegram adapter status (owner): !telegram — settings in panel Bot Control → Telegram", "!queue": "Web Help queue (admin/owner): !queue — active conversation + waiting list (alias: !web list); reply plainly, no code needed", "!close": "Close Web Help (admin/owner): !close — close the active conversation, next in queue steps up", "!alerttest": "WhatsApp alert test (admin/owner): !alerttest — (Teszt) message to WhatsApp group + owner DM", "!cs": "ChanServ/X command as the bot (owner only, private reply): !cs info | !cs set #channel entrymsg <text> | !cs access #channel list — drop/transfer with a code", "!owner": "Owner confirmation for dangerous commands privately: !owner <user> <password> (valid 24h)", "!reload": "Build and restart",
		"!rehash": "Reload config", "!version": "Version information", "!update": "Update bot from git", "!msg": "Send a private IRC message (owner): !msg <nick> <text>", "!fb": "Facebook Page post (owner): !fb <text> | !fb frissites <title> | <full description> | !fb uj-szolgaltatas <title> | <description> | link: https://... | kep: https://... | !fb karbantartas <title> | <description> | !fb forum <title> | <description> — preview+code privately, confirm: !fb <code> privately; settings: panel → Facebook oldal",
	},
	"ro": {
		"!help":      "Ajutor pentru nivelul tău: !help sau !help <comandă>",
		"!kell":      "Cerere film (VIP): !kell <titlu> [an] (ex. !kell Thunder 2012)",
		"!info":      "Caută filme/seriale pe YnM Media (VIP): !info <titlu>",
		"!horoszkop": "Horoscop: !horoszkop <zodie> [zilnic|săptămânal|lunar|weekend]",
		"!ido":       "Vremea: !ido <loc>", "!nevnap": "Zi onomastică: !nevnap [nume|dată]",
		"!quote": "Citatul zilei", "!ma": "În această zi în istorie",
		"!xp":        "Puncte XP: !xp [nick], rang: !rank, clasament: !topxp, ranguri: !ranks, statistici: !stats — https://ynm-go.ynm.hu/stats",
		"!lang":      "Setează limba: !lang hu|ro|en|ru|de (implicit: engleză/limba panelului; răspunsurile botului și !help o folosesc)",
		"!replymode": "Mod de răspuns: !replymode private|notice|channel (implicit: private; și în profilul panelului)",
		"!rank":      "Rangul, nivelul și poziția ta: !rank [nick] — https://ynm-go.ynm.hu/stats",
		"!topxp":     "Clasament XP pe canal: !topxp — https://ynm-go.ynm.hu/stats",
		"!stats":     "Statistici XP pe canal: !stats [#canal] — https://ynm-go.ynm.hu/stats",
		"!sms":       "Mesaj offline: !sms <nick> <mesaj>, listă: !sms list, ștergere: !sms clear",
		"!jf":        "Activitate/stare YnM Media (VIP)", "!checkgit": "Verifică depozitele git urmărite",
		"!diskstatus": "Starea discurilor", "!jogvedelem": "Starea monitorizării drepturilor de autor",
		"login": "Autentificare în privat: login <nick> <parolă>", "logout": "Deconectare în privat: logout",
		"auth": "Starea autentificării în privat: auth", "setpass": "Setează parola în privat: setpass <parolă>",
		"chgpass": "Schimbă parola în privat: chgpass <veche> <nouă>", "setmail": "Setează e-mailul în privat: setmail <email>",
		"!film": "Recomandare aleatorie de film din YnM Media", "!gpt": "Răspuns AI: !gpt <întrebare>",
		"!seen": "Când și ce a scris ultima dată: !seen <nick>", "!ora": "Memento: !ora <timp> <mesaj>",
		"!orak": "Lista mementourilor", "!vicc": "Afișează o glumă",
		"!uptime": "Starea site-urilor (!uptime bot = timpul de funcționare al botului)", "!status": "Stare bot/sistem: !status [full|network|disk|system|pid|global|help]",
		"!imdb": "Informații film: !imdb <titlu>", "!ip": "Informații IP/domeniu: !ip <ip|domeniu>",
		"!dns": "Interogare DNS: !dns <domeniu> [tip]", "!kapu": "Control poartă: !kapu nyit|zar|allapot",
		"!v": "Dă/ia voice: !v [nick...]", "!t": "Setează topicul canalului: !t <topic>",
		"!o": "Dă/ia OP: !o [nick...]", "!h": "Dă/ia halfop: !h [nick...]",
		"!keresek": "Lista cererilor de film în așteptare", "!ok": "Marchează cererea ca finalizată: !ok <PIN>",
		"!del": "Șterge cererea de film: !del <PIN>", "!pinghost": "Ping către host: !pinghost <host>",
		"!service": "Gestionează serviciul: !service <nume> start|stop|restart|status|reload",
		"!restart": "Repornește botul", "!die": "Oprește botul", "!apitoken": "Token API nou pentru panou (owner): !apitoken → cod în privat → !apitoken <cod> în privat → token în privat, panou: Bot vezérlés → API token beírása", "!api": "Comutator API (owner): !api status | !api on | !api off", "!meghivo": "Generează cod de invitație (owner, răspuns privat): !meghivo | !meghivo <email> | !meghivo <nick> — o singură folosire, valabil 7 zile", "!register": "Înregistrează un canal la ChanServ pe contul botului (doar owner, răspuns privat): !register chan | !register chan #canal", "!telegram": "Stare adaptor Telegram (owner): !telegram — setări în panou Bot Control → Telegram", "!queue": "Coada Web Help (admin/owner): !queue — conversația activă + lista de așteptare (alias: !web list); răspunde simplu, fără cod", "!close": "Închide Web Help (admin/owner): !close — închide conversația activă, următorul din coadă avansează", "!cs": "Comandă ChanServ/X ca bot (doar owner, răspuns privat): !cs info | !cs set #canal entrymsg <text> | !cs access #canal list — drop/transfer cu cod", "!owner": "Confirmare owner pentru comenzi periculoase în privat: !owner <user> <parolă> (24h)", "!reload": "Compilează și repornește",
		"!rehash": "Reîncarcă configurația", "!version": "Informații versiune", "!update": "Actualizează botul din git", "!msg": "Trimite un mesaj IRC privat (owner): !msg <nick> <text>", "!fb": "Postare pe pagina Facebook (owner): !fb <text> | !fb frissites <titlu> | <descriere completă> | !fb uj-szolgaltatas <titlu> | <descriere> | link: https://... | kep: https://... | !fb karbantartas <titlu> | <descriere> | !fb forum <titlu> | <descriere> — prevualizare+cod în privat, confirmare: !fb <cod> în privat; setări: panel → Facebook oldal",
	},
	"ru": {
		"!help":      "Справка по вашему уровню прав: !help или !help <команда>",
		"!kell":      "Запрос фильма (VIP): !kell <название> [год] (напр. !kell Thunder 2012)",
		"!info":      "Поиск фильмов/сериалов в YnM Media (VIP): !info <название>",
		"!horoszkop": "Гороскоп: !horoszkop <знак> [daily|weekly|monthly|weekend]",
		"!ido":       "Погода: !ido <место>", "!nevnap": "Именины: !nevnap [имя|дата]",
		"!quote": "Цитата дня", "!ma": "В этот день в истории",
		"!xp":        "Очки XP: !xp [ник], ранг: !rank, лидеры: !topxp, ранги: !ranks, статистика: !stats — https://ynm-go.ynm.hu/stats",
		"!lang":      "Установить язык: !lang hu|ro|en|ru|de (по умолчанию: английский/язык панели; ответы бота и !help на этом языке)",
		"!replymode": "Режим ответа: !replymode private|notice|channel (по умолчанию: private; также в профиле панели)",
		"!rank":      "Ваш ранг, уровень и позиция: !rank [ник] — https://ynm-go.ynm.hu/stats",
		"!topxp":     "Таблица лидеров XP канала: !topxp — https://ynm-go.ynm.hu/stats",
		"!stats":     "Статистика XP канала: !stats [#канал] — https://ynm-go.ynm.hu/stats",
		"!sms":       "Офлайн-сообщение: !sms <ник> <сообщение>, список: !sms list, удалить: !sms clear",
		"!jf":        "Активность/статус YnM Media (VIP)", "!checkgit": "Проверить отслеживаемые git-репозитории",
		"!diskstatus": "Состояние дисков", "!jogvedelem": "Статус контроля авторских прав",
		"login": "Войти в личном сообщении: login <ник> <пароль>", "logout": "Выйти в личном сообщении: logout",
		"auth": "Статус аутентификации в личном сообщении: auth", "setpass": "Установить пароль в личном сообщении: setpass <пароль>",
		"chgpass": "Сменить пароль в личном сообщении: chgpass <старый> <новый>", "setmail": "Установить e-mail в личном сообщении: setmail <email>",
		"!film": "Случайная рекомендация фильма из YnM Media", "!gpt": "Ответ ИИ: !gpt <вопрос>",
		"!seen": "Когда и что писал пользователь в последний раз: !seen <ник>", "!ora": "Напоминание: !ora <время> <сообщение>",
		"!orak": "Список напоминаний", "!vicc": "Показать анекдот",
		"!uptime": "Статус сайтов (!uptime bot = время работы бота)", "!status": "Статус бота/системы: !status [full|network|disk|system|pid|global|help]",
		"!imdb": "Информация о фильме: !imdb <название>", "!ip": "Информация IP/домена: !ip <ip|домен>",
		"!dns": "DNS-запрос: !dns <домен> [тип]", "!kapu": "Управление воротами: !kapu nyit|zar|allapot",
		"!v": "Дать/убрать voice: !v [ник...]", "!t": "Установить тему канала: !t <тема>",
		"!o": "Дать/убрать OP: !o [ник...]", "!h": "Дать/убрать halfop: !h [ник...]",
		"!keresek": "Список ожидающих запросов фильмов", "!ok": "Отметить запрос фильма выполненным: !ok <PIN>",
		"!del": "Удалить запрос фильма: !del <PIN>", "!pinghost": "Пинг хоста: !pinghost <хост>",
		"!service": "Управление службой: !service <имя> start|stop|restart|status|reload",
		"!restart": "Перезапустить бота", "!die": "Остановить бота", "!apitoken": "Новый API-токен для панели (owner): !apitoken → код лично → !apitoken <код> лично → токен лично, панель: Bot vezérlés → API token beírása", "!meghivo": "Создать код приглашения (owner, личный ответ): !meghivo | !meghivo <email> | !meghivo <ник> — одноразовый, действует 7 дней", "!register": "Зарегистрировать канал у ChanServ на аккаунт бота (только owner, личный ответ): !register chan | !register chan #канал", "!telegram": "Статус Telegram-адаптера (owner): !telegram — настройки в панели Bot Control → Telegram", "!queue": "Очередь Web Help (admin/owner): !queue — активный разговор + список ожидающих (алиас: !web list); отвечайте просто, код не нужен", "!close": "Закрыть Web Help (admin/owner): !close — закрыть активный разговор, следующий в очереди продвигается", "!cs": "Команда ChanServ/X от бота (только owner, личный ответ): !cs info | !cs set #канал entrymsg <текст> | !cs access #канал list — drop/transfer с кодом", "!api": "Выключатель API (owner): !api status | !api on | !api off", "!owner": "Подтверждение владельца для опасных команд лично: !owner <user> <пароль> (24ч)", "!reload": "Собрать и перезапустить",
		"!rehash": "Перезагрузить конфигурацию", "!version": "Информация о версии", "!update": "Обновить бота из git", "!msg": "Отправить личное IRC-сообщение (owner): !msg <ник> <текст>", "!fb": "Пост на страницу Facebook (owner): !fb <текст> | !fb frissites <заголовок> | <полное описание> | !fb uj-szolgaltatas <заголовок> | <описание> | link: https://... | kep: https://... | !fb karbantartas <заголовок> | <описание> | !fb forum <заголовок> | <описание> — предпросмотр+код лично, подтверждение: !fb <код> лично; настройки: panel → Facebook oldal",
	},
	"de": {
		"!help":       "Hilfe für deine Berechtigungsstufe: !help oder !help <Befehl>",
		"!kell":       "Filmwunsch (VIP): !kell <Titel> [Jahr] (z. B. !kell Thunder 2012)",
		"!info":       "Filme/Serien auf YnM Media suchen (VIP): !info <Titel>",
		"!horoszkop":  "Horoskop: !horoszkop <Sternzeichen> [daily|weekly|monthly|weekend]",
		"!ido":        "Wetter: !ido <Ort>",
		"!nevnap":     "Namenstag: !nevnap [Name|Datum]",
		"!quote":      "Zitat des Tages",
		"!ma":         "An diesem Tag in der Geschichte",
		"!xp":         "XP-Punkte: !xp [nick], Rang: !rank, Rangliste: !topxp, Ränge: !ranks, Statistik: !stats — https://ynm-go.ynm.hu/stats",
		"!lang":       "Deine Sprache einstellen: !lang hu|ro|en|ru|de (Standard: Englisch/Panel-Sprache; Bot-Antworten und !help verwenden sie)",
		"!replymode":  "Antwortmodus: !replymode private|notice|channel (Standard: private; auch im Panel-Profil)",
		"!rank":       "Dein Rang, Level und deine Position: !rank [nick] — https://ynm-go.ynm.hu/stats",
		"!topxp":      "XP-Rangliste des Channels: !topxp — https://ynm-go.ynm.hu/stats",
		"!stats":      "XP-Statistik des Channels: !stats [#channel] — https://ynm-go.ynm.hu/stats",
		"!sms":        "Offline-Nachricht: !sms <nick> <Nachricht>, Liste: !sms list, löschen: !sms clear",
		"!jf":         "YnM Media Aktivität/Status (VIP)",
		"!checkgit":   "Überwachte Git-Repositories prüfen",
		"!diskstatus": "Festplattenstatus",
		"!jogvedelem": "Status der Copyright-Überwachung",
		"login":       "Privat anmelden: login <nick> <Passwort>",
		"logout":      "Privat abmelden: logout",
		"auth":        "Authentifizierungsstatus privat: auth",
		"setpass":     "Passwort privat setzen: setpass <Passwort>",
		"chgpass":     "Passwort privat ändern: chgpass <alt> <neu>",
		"setmail":     "E-Mail privat setzen: setmail <E-Mail>",
		"!film":       "Zufällige Filmempfehlung von YnM Media",
		"!gpt":        "KI-Antwort: !gpt <Frage>",
		"!seen":       "Wann und was jemand zuletzt geschrieben hat: !seen <nick>",
		"!ora":        "Erinnerung: !ora <Zeit> <Nachricht>",
		"!orak":       "Erinnerungen auflisten",
		"!vicc":       "Einen Witz zeigen",
		"!uptime":     "Website-Status (!uptime bot = Bot-Laufzeit)",
		"!status":     "Bot-/Systemstatus: !status [full|network|disk|system|pid|global|help]",
		"!imdb":       "Filminformationen: !imdb <Titel>",
		"!ip":         "IP-/Domain-Informationen: !ip <ip|domain>",
		"!dns":        "DNS-Abfrage: !dns <domain> [type]",
		"!kapu":       "Torsteuerung: !kapu nyit|zar|allapot",
		"!v":          "Voice geben/entfernen: !v [nick...]",
		"!t":          "Channel-Topic setzen: !t <Topic>",
		"!o":          "OP geben/entfernen: !o [nick...]",
		"!h":          "Halfop geben/entfernen: !h [nick...]",
		"!keresek":    "Ausstehende Filmwünsche auflisten",
		"!ok":         "Filmwunsch als erledigt markieren: !ok <PIN>",
		"!del":        "Filmwunsch löschen: !del <PIN>",
		"!pinghost":   "Einen Host anpingen: !pinghost <host>",
		"!service":    "Dienst verwalten: !service <name> start|stop|restart|status|reload",
		"!restart":    "Bot neu starten",
		"!die":        "Bot stoppen",
		"!apitoken":   "Neues API-Token für das Panel (Eigentümer): !apitoken → Code privat → !apitoken <code> privat → Token privat, Panel: Bot-Steuerung → API-Token eingeben",
		"!meghivo":    "Einladungscode erstellen (Eigentümer, private Antwort): !meghivo | !meghivo <E-Mail> | !meghivo <Nick> — einmalig, 7 Tage gültig",
		"!register":   "Channel bei ChanServ auf das Bot-Konto registrieren (nur Eigentümer, private Antwort): !register chan | !register chan #channel",
		"!telegram":   "Telegram-Adapterstatus (Eigentümer): !telegram — Einstellungen im Panel Bot Control → Telegram",
		"!queue":      "Web-Help-Warteschlange (Admin/Owner): !queue — aktives Gespräch + Warteliste (Alias: !web list); einfach antworten, kein Code nötig",
		"!close":      "Web Help schließen (Admin/Owner): !close — aktives Gespräch schließen, der Nächste in der Warteschlange rückt nach",
		"!cs":         "ChanServ/X-Befehl als Bot (nur Eigentümer, private Antwort): !cs info | !cs set #channel entrymsg <Text> | !cs access #channel list — drop/transfer mit Code",
		"!api":        "API-Schalter (Eigentümer): !api status | !api on | !api off",
		"!owner":      "Eigentümer-Bestätigung für gefährliche Befehle privat: !owner <user> <password> (24h gültig)",
		"!reload":     "Erstellen und neu starten",
		"!rehash":     "Konfiguration neu laden",
		"!version":    "Versionsinformationen",
		"!update":     "Bot aus Git aktualisieren",
		"!msg":        "Private IRC-Nachricht senden (Eigentümer): !msg <nick> <text>",
		"!fb":         "Beitrag auf der Facebook-Seite (Eigentümer): !fb <text> | !fb frissites <title> | <vollständige Beschreibung> | !fb uj-szolgaltatas <title> | <Beschreibung> | link: https://... | kep: https://... | !fb karbantartas <title> | <Beschreibung> | !fb forum <title> | <Beschreibung> — Vorschau+Code privat, bestätigen: !fb <code> privat; Einstellungen: Panel → Facebook-Seite",
	},
}

func commandDesc(lang, cmd string, info CommandInfo) string {
	if byCmd, ok := commandDescByLang[lang]; ok {
		if desc, ok := byCmd[cmd]; ok && desc != "" {
			return desc
		}
	}
	// Fallback English, never Hungarian for non-Hungarian users.
	if lang != "hu" {
		if desc, ok := commandDescByLang["en"][cmd]; ok && desc != "" {
			return desc
		}
		return cmd
	}
	return info.Desc
}

var levelNamesByLang = map[string]map[int]string{
	"hu": levelNames,
	"ro": {0: "Utilizator", 1: "VIP", 2: "OP / Moderator", 3: "Admin", 4: "Owner"},
	"en": {0: "User", 1: "VIP", 2: "OP / Moderator", 3: "Admin", 4: "Owner"},
	"ru": {0: "Пользователь", 1: "VIP", 2: "OP / Модератор", 3: "Admin", 4: "Owner"},
	"de": {0: "Benutzer", 1: "VIP", 2: "OP / Moderator", 3: "Admin", 4: "Owner"},
}

var categoryNamesByLang = map[string][]string{
	"hu": {"Felhasználó parancsok", "VIP parancsok", "OP / Moderátor parancsok", "Admin parancsok", "Owner parancsok"},
	"ro": {"Comenzi utilizator", "Comenzi VIP", "Comenzi OP / Moderator", "Comenzi Admin", "Comenzi Owner"},
	"en": {"User commands", "VIP commands", "OP / Moderator commands", "Admin commands", "Owner commands"},
	"ru": {"Команды пользователя", "Команды VIP", "Команды OP / Модератора", "Команды Admin", "Команды Owner"},
	"de": {"Benutzerbefehle", "VIP-Befehle", "OP / Moderator-Befehle", "Admin-Befehle", "Owner-Befehle"},
}

func levelName(lang string, level int) string {
	if names, ok := levelNamesByLang[lang]; ok {
		if name, ok := names[level]; ok {
			return name
		}
	}
	if lang != "hu" {
		if name, ok := levelNamesByLang["en"][level]; ok {
			return name
		}
	}
	return levelNames[level]
}

func buildHelpLines(level int, prefix string) []string {
	return buildHelpLinesLang(level, prefix, "hu")
}

// buildHelpLinesLang: a fejléc, a kategórianevek és a lábléc a felhasználó
// !lang/panel nyelven jönnek; fontos parancsleírások HU/RO/EN/RU/DE fordítással.
// guestHelpMessage: látogatónak nincs parancslista, csak jog +
// meghívós regisztráció üzenet HU/RO/EN/RU/DE.
func guestHelpMessage(lang string) string {
	switch YnMLang.NormalizeLang(lang) {
	case "hu":
		return "⛔ Ehhez jog kell. Regisztráció meghívóval lehetséges: https://auth.ynm.hu/if/flow/ynm-user-regisztracio/ — jogot (VIP) az owner/admin adhat."
	case "ru":
		return "⛔ Для этого нужны права. Регистрация по приглашению: https://auth.ynm.hu/if/flow/ynm-user-regisztracio/ — права (VIP) выдаёт владелец/админ."
	case "de":
		return "⛔ Dafür brauchst du Rechte. Registrierung ist mit Einladung möglich: https://auth.ynm.hu/if/flow/ynm-user-regisztracio/ — Rechte (VIP) vergibt der Owner/Admin."
	case "ro":
		return "⛔ Ai nevoie de drepturi pentru asta. Înregistrarea este posibilă cu invitație: https://auth.ynm.hu/if/flow/ynm-user-regisztracio/ — drepturile (VIP) le acordă ownerul/adminul."
	default:
		return "⛔ You need rights for this. Registration is by invitation: https://auth.ynm.hu/if/flow/ynm-user-regisztracio/ — rights (VIP) are granted by the owner/admin."
	}
}

func buildHelpLinesLang(level int, prefix, lang string) []string {
	return buildHelpLinesFiltered(level, prefix, lang, nil)
}

// buildHelpLinesFiltered: filter (ha nem nil) eldönti, az adott
// csatornában aktivált plugin parancsa szerepelhet-e a listában.
func buildHelpLinesFiltered(level int, prefix, lang string, filter func(cmd string) bool) []string {
	return buildHelpLinesScoped(level, prefix, lang, filter, nil)
}

// buildHelpLinesScoped: effMin (ha nem nil) a parancs tényleges
// minimum joga az adott szerveren/szobában; a help csak az
// elérhető parancsokat mutatja (Márkus, 2026-12-31).
func buildHelpLinesScoped(level int, prefix, lang string, filter func(cmd string) bool, effMin func(cmd string, def int) int) []string {
	lang = YnMLang.NormalizeLang(lang)
	if lang == "" {
		lang = YnMLang.GlobalDefaultLang()
	}
	lines := []string{YnMLang.T(lang, YnMLang.MsgHelpHeader, levelName(lang, level))}
	for i, cat := range commandList {
		if effMin == nil && level < cat.MinLevel {
			continue
		}
		var cmds []string
		for cmd, info := range cat.Commands {
			need := info.MinLevel
			if effMin != nil {
				need = effMin(cmd, need)
			}
			if level >= need && (filter == nil || filter(cmd)) {
				cmds = append(cmds, displayCommand(cmd, prefix))
			}
		}
		if len(cmds) == 0 {
			continue
		}
		sort.Strings(cmds)
		catName := cat.Name
		if names, ok := categoryNamesByLang[lang]; ok && i < len(names) {
			catName = names[i]
		}
		lines = append(lines, fmt.Sprintf("%s: %s", catName, strings.Join(cmds, " ")))
	}
	lines = append(lines, YnMLang.T(lang, YnMLang.MsgHelpFooter, prefix, prefix))
	return lines
}

func (p *HelpPlugin) HandleMessage(msg YnMIrC.Message) string {
	if YnMModule.IsServerMessage(msg.Sender) || YnMModule.IsServerHostmask(msg.Sender) {
		return ""
	}

	var nick, hostmask string
	if msg.Sender != "" {
		nick = strings.Split(msg.Sender, "!")[0]
		hostmask = p.adminPlugin.GetEffectiveHostmask(YnMModule.SimplifyHostmask(msg.Sender))
	} else if msg.Nick != "" {
		userInfo, err := p.adminPlugin.Db.GetUserByDiscordID(msg.Nick)
		if err != nil {
			// Discord vendég is kapjon felhasználó szintű súgót.
			nick = msg.Nick
			hostmask = ""
		} else {
			nick = userInfo.Nick
			hostmask = userInfo.Hostmask
		}
	} else {
		return ""
	}

	prefix := "!"
	if hostmask != "" {
		if userPrefix := p.adminPlugin.GetPrefixForHost(hostmask); userPrefix != "" {
			prefix = userPrefix
		}
	}
	fields := strings.Fields(msg.Text)
	if len(fields) == 0 || !(strings.EqualFold(fields[0], prefix+"help") || strings.EqualFold(fields[0], "!help")) {
		return ""
	}

	// Flood védelem: felhasználónként 10 másodpercenként egy súgó.
	p.mu.Lock()
	if p.lastHelp == nil {
		p.lastHelp = make(map[string]time.Time)
	}
	if last, ok := p.lastHelp[nick]; ok && time.Since(last) < 10*time.Second {
		p.mu.Unlock()
		return ""
	}
	p.lastHelp[nick] = time.Now()
	p.mu.Unlock()

	level := 0
	if hostmask != "" {
		level = p.userLevel(nick, hostmask, msg.Channel)
	}
	if msg.HasEffectiveLevel {
		level = msg.EffectiveLevel
	}
	lang := userLangForMessage(p.adminPlugin, msg)

	// Sima user (látogató és regisztrált VIP nélkül): eszkalálódó
	// rate limit (1, 5, 10, 60 perc, utána 24 óránként; Márkus,
	// 2026-12-30). Látogató csak jog + meghívós regisztráció
	// üzenetet kap, regisztrált user a szintje szerinti listát.
	// VIP+ korlátlan.
	registered := msg.Registered || msg.Account != "" || level > 0
	if !registered && hostmask != "" && p.adminPlugin != nil && p.adminPlugin.Db != nil {
		if info, err := p.adminPlugin.Db.GetUserInfoByHost(hostmask); err == nil && info != nil {
			registered = true
		}
	}
	if level == 0 {
		scope := "main"
		identity := hostmask
		if msg.Source == "whatsapp" && msg.SourceID != "" {
			scope = "whatsapp"
			identity = "*!*@" + msg.SourceID + ".whatsapp"
		} else if msg.OriginBot != "" {
			scope = msg.OriginBot
		} else if identity == "" {
			scope = "discord"
			identity = nick
		}
		if p.adminPlugin != nil && p.adminPlugin.Db != nil && identity != "" {
			if res, err := p.adminPlugin.Db.GuestRateCheck(scope, identity, "help", time.Now()); err == nil && !res.Allowed {
				if res.Notify {
					return guestWaitMessage(lang, res.Wait)
				}
				return ""
			}
		}
		// Sima usernek !help nem ad listát (Márkus, 2026-12-31):
		// #YnM-Go/#Help szobában segítségkérés a dispatchben,
		// máshol csend. VIP csak VIP helpet kap, jog szerint.
		_ = registered
		return ""
	}

	// Tényleges minimum jog + aktiválás az adott szerveren/
	// szobában (szoba > szerver > globális; alap kikapcsolva).
	serverKey := msg.OriginBot
	if serverKey == "" {
		serverKey = "main"
	}
	helpChannel := ""
	if strings.HasPrefix(msg.Channel, "#") || strings.HasPrefix(msg.Channel, "&") {
		helpChannel = msg.Channel
	}
	effMin := func(cmd string, def int) int {
		need := def
		if p.adminPlugin != nil && p.adminPlugin.Db != nil {
			if key := command.PluginFor(strings.TrimPrefix(strings.ToLower(cmd), "!")); key != "" {
				if lvl, ok, err := p.adminPlugin.Db.PluginScopeMinLevel(serverKey, helpChannel, key); err == nil && ok {
					need = lvl
				}
			}
		}
		if floor := command.FloorFor(strings.TrimPrefix(strings.ToLower(cmd), "!")); floor > need {
			need = floor
		}
		return need
	}

	// !help <parancs> részletes leírás, jog szerint.
	if len(fields) > 1 {
		name := strings.ToLower(fields[1])
		name = strings.TrimPrefix(name, prefix)
		cmd, info, found := lookupCommand(name)
		if !found {
			return YnMLang.T(lang, YnMLang.MsgHelpUnknown, fields[1], prefix)
		}
		if need := effMin(cmd, info.MinLevel); level < need {
			return YnMLang.T(lang, YnMLang.MsgHelpNoPerm, displayCommand(cmd, prefix), levelName(lang, need), levelName(lang, level))
		}
		desc := commandDesc(lang, cmd, info)
		if prefix != "!" {
			desc = strings.ReplaceAll(desc, "!", prefix)
		}
		aliasText := ""
		if len(info.Aliases) > 0 {
			var aliases []string
			for _, alias := range info.Aliases {
				aliases = append(aliases, displayCommand(alias, prefix))
			}
			aliasText = fmt.Sprintf(" (alias: %s)", strings.Join(aliases, ", "))
		}
		return fmt.Sprintf("%s%s (%s) - %s", displayCommand(cmd, prefix), aliasText, levelName(lang, effMin(cmd, info.MinLevel)), desc)
	}

	var filter func(cmd string) bool
	if level < 4 && helpChannel != "" &&
		p.adminPlugin != nil && p.adminPlugin.Db != nil {
		db := p.adminPlugin.Db
		filter = func(cmd string) bool {
			key := command.PluginFor(strings.TrimPrefix(strings.ToLower(cmd), "!"))
			if key == "" {
				return true
			}
			active, err := db.PluginScopeActive(serverKey, helpChannel, key)
			return err != nil || active
		}
	}
	lines := buildHelpLinesScoped(level, prefix, lang, filter, effMin)

	// Never send help directly from here: the dispatcher owns the reply
	// route. On a slave network the main bot hands these lines to the
	// slave, and the slave writes them out in the user's reply mode
	// (private by default, notice, or channel).
	return strings.Join(lines, "\n")
}

func (p *HelpPlugin) OnTick() []YnMIrC.Message {
	return nil
}

// guestWaitMessage: a rate limit egyszeri rövid jelzése.
func guestWaitMessage(lang string, wait time.Duration) string {
	mins := int(wait.Round(time.Minute).Minutes())
	if mins < 1 {
		mins = 1
	}
	switch YnMLang.NormalizeLang(lang) {
	case "hu":
		return fmt.Sprintf("⏳ Kérlek várj még kb. %d percet a következő próbálkozásig.", mins)
	case "ru":
		return fmt.Sprintf("⏳ Подождите ещё примерно %d мин. перед следующей попыткой.", mins)
	case "ro":
		return fmt.Sprintf("⏳ Te rog așteaptă încă aprox. %d minute până la următoarea încercare.", mins)
	case "de":
		return fmt.Sprintf("⏳ Bitte warte noch etwa %d Minute(n) vor dem nächsten Versuch.", mins)
	default:
		return fmt.Sprintf("⏳ Please wait about %d more minute(s) before trying again.", mins)
	}
}
