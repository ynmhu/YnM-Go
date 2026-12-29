// ==================================================
//
//	Szerzői jog © 2025 Markus (markus@ynm.hu)
//	https://ynm.hu   – főoldal
//	https://forum.ynm.hu   – hivatalos fórum
//	https://ynm-go.ynm.hu – bot oldala és dokumentáció
//
//	Minden jog fenntartva. A kód Markus tulajdona, tilos terjeszteni vagy
//	módosítani a szerző írásos engedélye nélkül.
//
//	Ez a fájl a YnM-Go IRC-bot rendszerének része.
//
// ==================================================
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
			"!horoszkop":   {Desc: "Horoszkóp: !horoszkop <jegy> [napi|heti|havi|hétvégi]", MinLevel: 0},
			"!ido":         {Desc: "Időjárás: !ido <hely>", MinLevel: 0},
			"!nevnap":      {Desc: "Névnap: !nevnap [név|dátum]", MinLevel: 0},
			"!quote":       {Desc: "Napi idézet (Muse & YnM, reggel 07:30-kor is megy)", MinLevel: 0, Aliases: []string{"!idezet", "!idézet"}},
			"!ma":          {Desc: "Ezen a napon történt", MinLevel: 0, Aliases: []string{"!onthisday"}},
			"!xp":          {Desc: "XP pontok: !xp [nick], rang/szint: !rank, toplista: !topxp, rangok: !ranks, statisztika: !stats — https://ynm-go.ynm.hu/stats", MinLevel: 0, Aliases: []string{"!ranks"}},
			"!lang":        {Desc: "Nyelv beállítása: !lang hu|ro|en (alap: angol/panel nyelve; bot válaszok és !help ezen a nyelven)", MinLevel: 0},
			"!replymode":   {Desc: "Válasz mód: !replymode private|notice|channel (alap: private; panel profilban is állítható)", MinLevel: 0, Aliases: []string{"!reply", "!valaszmod", "!válaszmód"}},
			"!rank":        {Desc: "Saját rang, szint és helyezés: !rank [nick] — https://ynm-go.ynm.hu/stats", MinLevel: 0},
			"!topxp":       {Desc: "XP toplista a csatornán: !topxp (alias: !xptop, !xp top) — https://ynm-go.ynm.hu/stats", MinLevel: 0, Aliases: []string{"!xptop"}},
			"!stats":       {Desc: "Csatorna XP statisztika: !stats [#csatorna] — https://ynm-go.ynm.hu/stats (globális bot statisztika VIP-től: !stats global)", MinLevel: 0},
			"!sms":         {Desc: "Offline üzenet: !sms <nick> <üzenet>, lista: !sms list, törlés: !sms clear", MinLevel: 0},
			"!jf":          {Desc: "Jellyfin aktivitás/status (VIP)", MinLevel: 1, Aliases: []string{"!jfstatus"}},
			"!checkgit":    {Desc: "Figyelt git repók ellenőrzése", MinLevel: 0},
			"!diskstatus":  {Desc: "Lemezek állapota", MinLevel: 0},
			"!lista":       {Desc: "Bevásárlólista: !lista | !lista tej, kenyér | !lista kesz tej", MinLevel: 0},
			"!emlekezteto": {Desc: "Emlékeztető: !emlekezteto holnap 8:00 orvos | !emlekeztetok", MinLevel: 0, Aliases: []string{"!emlékeztető", "!emlekeztetok"}},
			"!szavazas":    {Desc: "Szavazás: !szavazas Kérdés? | opció1 | opció2, szavazás: !szavaz 1", MinLevel: 0, Aliases: []string{"!szavazás", "!szavaz"}},
			"!fordit":      {Desc: "Fordítás HU/RO/EN: !fordit ro->hu szöveg", MinLevel: 0, Aliases: []string{"!fordít"}},
			"!nota":        {Desc: "Legszebb Nóták keresés: !nota keresőszó", MinLevel: 0},
			"!jogvedelem":  {Desc: "Jogvédettség figyelő állapota", MinLevel: 0},
			"login":        {Desc: "Bejelentkezés privátban: login <nick> <jelszó>", MinLevel: 0},
			"logout":       {Desc: "Kijelentkezés privátban: logout", MinLevel: 0},
			"auth":         {Desc: "Azonosítás állapota privátban: auth", MinLevel: 0},
			"setpass":      {Desc: "Jelszó beállítása privátban: setpass <jelszó>", MinLevel: 0},
			"chgpass":      {Desc: "Jelszó cseréje privátban: chgpass <régi> <új>", MinLevel: 0},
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
			"!gpt":         {Desc: "AI válasz: !gpt <kérdés>", MinLevel: 1},
			"!seen":        {Desc: "Mikor és mit írt utoljára: !seen <nick>", MinLevel: 1},
			"!ora":         {Desc: "Emlékeztető: !ora <idő> <üzenet>", MinLevel: 1},
			"!orak":        {Desc: "Emlékeztetők listája", MinLevel: 1},
			"!vicc":        {Desc: "Vicc kiírása", MinLevel: 1},
			"!vicc_debug":  {Desc: "Vicc plugin debug információ", MinLevel: 1},
			"!vicc_length": {Desc: "Vicc kiírása hossz alapján", MinLevel: 1},
			"!uptime":      {Desc: "Oldalak állapota (!uptime bot = bot futási idő)", MinLevel: 1},
			"!status":      {Desc: "Bot/rendszer állapot: !status [full|network|disk|system|pid|global|help]", MinLevel: 1},
			"!ynmstatus":   {Desc: "YnM admin plugin állapota", MinLevel: 1},
			"!imdb":        {Desc: "Film információ: !imdb <cím>", MinLevel: 1},
			"!ip":          {Desc: "IP/domain információ: !ip <ip|domain>", MinLevel: 1},
			"!dns":         {Desc: "DNS lekérdezés: !dns <domain> [típus]", MinLevel: 1, Aliases: []string{"!nslookup"}},
			"!web":         {Desc: "Webes belépési jelszó kérése privátban", MinLevel: 1},
			"!kapu":        {Desc: "Kapu kezelés: !kapu nyit|zar|allapot", MinLevel: 1},
			"!otthon":      {Desc: "Home Assistant állapot: fűtés, lámpák, kapu, hőmérséklet", MinLevel: 1},
			"!v":           {Desc: "Voice adása/levétele: !v [nick...]", MinLevel: 1, Aliases: []string{"!voice"}},
			"!t":           {Desc: "Csatorna topic beállítása: !t <topic>", MinLevel: 1},
			"!ynm":         {Desc: "YnM kezelés: !ynm info|channels|set|add|del|+plugin|-plugin|plugins (alparancstól függő joggal)", MinLevel: 1},
			"!who":         {Desc: "Discord információ (csak Discordon)", MinLevel: 1, Aliases: []string{"!discordinfo"}},
		},
	},
	{
		Name: "OP / Moderátor parancsok", MinLevel: 2,
		Commands: map[string]CommandInfo{
			"!o":            {Desc: "OP adása/levétele: !o [nick...]", MinLevel: 2, Aliases: []string{"!op"}},
			"!h":            {Desc: "Halfop adása/levétele: !h [nick...]", MinLevel: 2, Aliases: []string{"!halfop"}},
			"!keresek":      {Desc: "Függő filmkérések listája", MinLevel: 2},
			"!monitor":      {Desc: "Resource monitor indítása", MinLevel: 2},
			"!stopmonitor":  {Desc: "Resource monitor leállítása", MinLevel: 2},
			"!vicc_refresh": {Desc: "Viccek frissítése", MinLevel: 2},
			"!vicc_test":    {Desc: "Vicc plugin tesztelése", MinLevel: 2},
		},
	},
	{
		Name: "Admin parancsok", MinLevel: 3,
		Commands: map[string]CommandInfo{
			"!ok":             {Desc: "Filmkérés teljesítettnek jelölése: !ok <PIN>", MinLevel: 3},
			"!join":           {Desc: "WhatsApp csatlakozási kérelmek (admin/owner, privát): !join list | !join approve <id> | !join reject <id> | !join status", MinLevel: 3},
			"!del":            {Desc: "Filmkérés törlése: !del <PIN>", MinLevel: 3},
			"!ping":           {Desc: "Bot ping válasz", MinLevel: 3},
			"!pinghost":       {Desc: "Host pingelése: !pinghost <host>", MinLevel: 3},
			"!ssh":            {Desc: "TCP port ellenőrzése: !ssh <host> <port>", MinLevel: 3},
			"!service":        {Desc: "Szolgáltatás kezelése: !service <név> start|stop|restart|status|reload", MinLevel: 3},
			"!resourcestatus": {Desc: "Resource állapot részletesen", MinLevel: 3},
			"!mode":           {Desc: "Csatornamód beállítása: !mode [#csatorna] <mode> [param]", MinLevel: 3},
			"!clearmode":      {Desc: "Mentett csatornamódok törlése", MinLevel: 3},
			"!nmap":           {Desc: "Hálózati portszkennelés: !nmap <host> [opciók], segítség: !nmap help", MinLevel: 3},
			"!tconfig":        {Desc: "Torrent RSS config: !tconfig [enable|disable|status|test]", MinLevel: 3, Aliases: []string{"!torrentconfig"}},
			"!mp3scan":        {Desc: "MP3 ellenőrzés indítása", MinLevel: 3},
			"!heti":           {Desc: "Heti jelentés azonnal (vasárnap 19:00-kor automatikus #YnM-be)", MinLevel: 3, Aliases: []string{"!weeklyreport"}},
			"!szamla":         {Desc: "Saját számlák privátban + ACL: !viz 500 | !számlák | !szamla acl add <nick> view,pay | !számlák @tulajdonos | !kesz viz", MinLevel: 1, Aliases: []string{"!számla", "!szamlak", "!számlák", "!viz", "!víz", "!villany", "!aram", "!áram", "!gaz", "!gáz", "!kesz", "!kész"}},
			"!frissites":      {Desc: "Frissítés- és cert-állapot CT-nként", MinLevel: 3},
			"!riasztas":       {Desc: "Időjárás-riasztás ellenőrzés Csíkszeredára", MinLevel: 3},
			"!mp3info":        {Desc: "MP3 információ", MinLevel: 3},
			"!mp3test":        {Desc: "MP3 teszt", MinLevel: 3},
			"!mp3debug":       {Desc: "MP3 debug információ", MinLevel: 3},
			"!testacoustid":   {Desc: "AcoustID teszt", MinLevel: 3},
			"sessiondebug":    {Desc: "Saját session debug privátban: sessiondebug", MinLevel: 3, Aliases: []string{"debugsession"}},
		},
	},
	{
		Name: "Owner parancsok", MinLevel: 4,
		Commands: map[string]CommandInfo{
			"!restart":     {Desc: "Bot újraindítása", MinLevel: 4, Aliases: []string{"!reboot"}},
			"!die":         {Desc: "Bot leállítása", MinLevel: 4},
			"!reload":      {Desc: "Build és újraindítás", MinLevel: 4, Aliases: []string{"!rebuild"}},
			"!rehash":      {Desc: "Config újratöltése", MinLevel: 4},
			"!cycle":       {Desc: "Csatorna újracsatlakozás: !cycle [#csatorna|auto on|auto off]", MinLevel: 4},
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
			"!add":         {Desc: "WhatsApp felhasználó/jog (owner): !add <vip|mod|operator|admin|user> <nick> <telefonszám> | !add del <nick> | !add list", MinLevel: 4},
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
		"!lang":      "Set your language: !lang hu|ro|en (default: English/panel language; bot replies and !help use it)",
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
		"!restart": "Restart the bot", "!die": "Stop the bot", "!reload": "Build and restart",
		"!rehash": "Reload config", "!version": "Version information", "!update": "Update bot from git",
	},
	"ro": {
		"!help":      "Ajutor pentru nivelul tău: !help sau !help <comandă>",
		"!kell":      "Cerere film (VIP): !kell <titlu> [an] (ex. !kell Thunder 2012)",
		"!info":      "Caută filme/seriale pe YnM Media (VIP): !info <titlu>",
		"!horoszkop": "Horoscop: !horoszkop <zodie> [zilnic|săptămânal|lunar|weekend]",
		"!ido":       "Vremea: !ido <loc>", "!nevnap": "Zi onomastică: !nevnap [nume|dată]",
		"!quote": "Citatul zilei", "!ma": "În această zi în istorie",
		"!xp":        "Puncte XP: !xp [nick], rang: !rank, clasament: !topxp, ranguri: !ranks, statistici: !stats — https://ynm-go.ynm.hu/stats",
		"!lang":      "Setează limba: !lang hu|ro|en (implicit: engleză/limba panelului; răspunsurile botului și !help o folosesc)",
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
		"!restart": "Repornește botul", "!die": "Oprește botul", "!reload": "Compilează și repornește",
		"!rehash": "Reîncarcă configurația", "!version": "Informații versiune", "!update": "Actualizează botul din git",
	},
}

func commandDesc(lang, cmd string, info CommandInfo) string {
	if byCmd, ok := commandDescByLang[lang]; ok {
		if desc, ok := byCmd[cmd]; ok && desc != "" {
			return desc
		}
	}
	return info.Desc
}

var levelNamesByLang = map[string]map[int]string{
	"hu": levelNames,
	"ro": {0: "Utilizator", 1: "VIP", 2: "OP / Moderator", 3: "Admin", 4: "Owner"},
	"en": {0: "User", 1: "VIP", 2: "OP / Moderator", 3: "Admin", 4: "Owner"},
}

var categoryNamesByLang = map[string][]string{
	"hu": {"Felhasználó parancsok", "VIP parancsok", "OP / Moderátor parancsok", "Admin parancsok", "Owner parancsok"},
	"ro": {"Comenzi utilizator", "Comenzi VIP", "Comenzi OP / Moderator", "Comenzi Admin", "Comenzi Owner"},
	"en": {"User commands", "VIP commands", "OP / Moderator commands", "Admin commands", "Owner commands"},
}

func levelName(lang string, level int) string {
	if names, ok := levelNamesByLang[lang]; ok {
		if name, ok := names[level]; ok {
			return name
		}
	}
	return levelNames[level]
}

func buildHelpLines(level int, prefix string) []string {
	return buildHelpLinesLang(level, prefix, "hu")
}

// buildHelpLinesLang: a fejléc, a kategórianevek és a lábléc a felhasználó
// !lang/panel nyelven jönnek; fontos parancsleírások HU/RO/EN fordítással.
func buildHelpLinesLang(level int, prefix, lang string) []string {
	lang = YnMLang.NormalizeLang(lang)
	if lang == "" {
		lang = YnMLang.GlobalDefaultLang()
	}
	lines := []string{YnMLang.T(lang, YnMLang.MsgHelpHeader, levelName(lang, level))}
	for i, cat := range commandList {
		if level < cat.MinLevel {
			continue
		}
		var cmds []string
		for cmd, info := range cat.Commands {
			if level >= info.MinLevel {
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
	lang := userLangForMessage(p.adminPlugin, msg)

	// !help <parancs> részletes leírás, jog szerint.
	if len(fields) > 1 {
		name := strings.ToLower(fields[1])
		name = strings.TrimPrefix(name, prefix)
		cmd, info, found := lookupCommand(name)
		if !found {
			return YnMLang.T(lang, YnMLang.MsgHelpUnknown, fields[1], prefix)
		}
		if level < info.MinLevel {
			return YnMLang.T(lang, YnMLang.MsgHelpNoPerm, displayCommand(cmd, prefix), levelName(lang, info.MinLevel), levelName(lang, level))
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
		return fmt.Sprintf("%s%s (%s) - %s", displayCommand(cmd, prefix), aliasText, levelName(lang, info.MinLevel), desc)
	}

	lines := buildHelpLinesLang(level, prefix, lang)

	// Never send help directly from here: the dispatcher owns the reply
	// route. On a slave network the main bot hands these lines to the
	// slave, and the slave writes them out in the user's reply mode
	// (private by default, notice, or channel).
	return strings.Join(lines, "\n")
}

func (p *HelpPlugin) OnTick() []YnMIrC.Message {
	return nil
}
