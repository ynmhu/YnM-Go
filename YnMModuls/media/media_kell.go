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

package media

import (
	"database/sql"
	"fmt"
	"log"
	"math/rand"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"git.ynm.hu/markus/YnM-Go/YnMAdmin"
	"git.ynm.hu/markus/YnM-Go/YnMIrC"
	"git.ynm.hu/markus/YnM-Go/YnMModule"
	_ "github.com/mattn/go-sqlite3"
)

type MoviePlugin struct {
	bot             *YnMIrC.Client
	adminPlugin     *owner.YnmAdminPlugin
	db              *sql.DB
	jellyfin        *JellyfinClient
	lastHeckTime    map[string]time.Time
	movieRequests   []string
	usedPins        map[string]bool
	mutex           sync.RWMutex
	requestsChannel string
	movieDBPath     string
	postTime        string
	postChan        []string
	postNick        string
	arr             ArrAutoConfig
}

type JellyfinMovie struct {
	Name          string
	CleanName     string
	OriginalTitle string
	RunTimeTicks  *int64
	DateCreated   string
	Overview      string
	Type          string
}

func NewMoviePlugin(
	bot *YnMIrC.Client,
	adminPlugin *owner.YnmAdminPlugin,
	jellyfin *JellyfinClient,
	movieDBPath string,
	requestsChannel string,
	postTime string,
	postChan []string,
	postNick string,
) *MoviePlugin {

	p := &MoviePlugin{
		bot:             bot,
		adminPlugin:     adminPlugin,
		lastHeckTime:    make(map[string]time.Time),
		movieRequests:   make([]string, 0),
		usedPins:        make(map[string]bool),
		requestsChannel: requestsChannel,
		jellyfin:        jellyfin,
		movieDBPath:     movieDBPath,
		postTime:        postTime,
		postChan:        postChan,
		postNick:        postNick,
	}

	if err := p.initializeDatabases(); err != nil {
		log.Fatalf("Failed to initialize movie plugin databases: %v", err)
	}

	p.loadExistingPINs()
	go p.startRequestPosting()
	go p.startKellJellyfinWatcher()
	return p
}

func (p *MoviePlugin) Name() string { return "MoviePlugin" }

func (p *MoviePlugin) Commands() []string { return []string{"!kell"} }

func (p *MoviePlugin) Help() string {
	return "!kell <film címe> [évjárat] - Film kérés hozzáadása"
}

func (p *MoviePlugin) HandleMessage(msg YnMIrC.Message) string {
	var nick, hostmask string

	if msg.Sender != "" {
		fullHostmask := msg.Sender
		effectiveUser, effectiveHost := p.adminPlugin.GetEffectiveUser(fullHostmask)
		nick = effectiveUser
		hostmask = effectiveHost
		if msg.Account != "" {
			// WhatsApp: telefonszám alapján azonosított YnM fiók.
			nick = msg.Account
		} else if (nick == "" || nick == "*") && msg.Nick != "" && msg.Nick != "*" {
			nick = msg.Nick
		}
	} else if msg.Nick != "" {
		userInfo, err := p.adminPlugin.Db.GetUserByDiscordID(msg.Nick)
		if err != nil {
			return "❌ You need to link your Discord account first. Use !register"
		}
		nick = userInfo.Nick
		hostmask = userInfo.Hostmask

		effectiveUser, effectiveHost := p.adminPlugin.GetEffectiveUser(userInfo.Hostmask)
		if effectiveUser != userInfo.Nick {
			nick = effectiveUser
			hostmask = effectiveHost
		}
	} else {
		return ""
	}

	prefix := p.adminPlugin.GetPrefixForHost(hostmask)
	minLevel := 1 // VIP minimum filmkeresés

	if !YnMModule.HasMinAdminLevelWithDB(p.adminPlugin.Db, nick, hostmask, msg.Channel, minLevel) {
		if strings.HasPrefix(strings.ToLower(strings.TrimSpace(msg.Text)), strings.ToLower(prefix+"kell")) {
			return "⛔ Ehhez a parancshoz VIP jog kell."
		}
		return ""
	}

	text := strings.TrimSpace(msg.Text)
	if !strings.HasPrefix(strings.ToLower(text), strings.ToLower(prefix+"kell")) {
		return ""
	}

	if strings.HasPrefix(msg.Channel, "#") {
		go p.handleMovieRequest(msg)
		return ""
	} else {
		return p.handleMovieRequestForDiscord(msg)
	}
}

// kellRequesterName picks the identified YnM account over transport
// placeholders. WhatsApp senders arrive with a synthetic hostmask whose
// nick part can be "*", while Account/Nick carry the phone-identified user.
func kellRequesterName(account, nick, sender string) string {
	for _, candidate := range []string{account, nick, strings.Split(sender, "!")[0]} {
		candidate = strings.TrimSpace(candidate)
		if candidate != "" && candidate != "*" && !strings.EqualFold(candidate, "WhatsApp") {
			return candidate
		}
	}
	return "WhatsApp"
}

func (p *MoviePlugin) kellRequester(msg YnMIrC.Message) string {
	if name := kellRequesterName(msg.Account, msg.Nick, msg.Sender); name != "WhatsApp" {
		return name
	}
	// Fall back to the bot user DB by WhatsApp/IRC hostmask.
	for _, host := range []string{msg.Hostmask, msg.Sender} {
		if host == "" || p.adminPlugin == nil || p.adminPlugin.Db == nil {
			continue
		}
		if info, err := p.adminPlugin.Db.GetUserInfoByHost(host); err == nil && info != nil && info.Nick != "" && info.Nick != "*" {
			return info.Nick
		}
	}
	return kellRequesterName(msg.Account, msg.Nick, msg.Sender)
}

func (p *MoviePlugin) handleMovieRequestForDiscord(msg YnMIrC.Message) string {
	p.mutex.Lock()
	defer p.mutex.Unlock()

	text := strings.TrimSpace(msg.Text)
	parts := strings.Fields(text)

	if len(parts) < 2 {
		return "❌ **Használat:** `.kell <Film címe> [évjárat]`\n\n**Példák:**\n• `.kell Harry Potter 2001`\n• `.kell Avatar 2009`\n• `.kell Anna Bella` (évjárat elhagyható bizonyos feltételek mellett)"
	}

	requester := msg.Nick
	details := strings.TrimSpace(strings.TrimPrefix(text, ".kell "))
	parts = strings.Fields(details)

	var year int
	var title string

	lastPart := parts[len(parts)-1]
	yearNum, err := strconv.Atoi(lastPart)

	if err == nil && len(lastPart) == 4 {
		year = yearNum
		title = strings.Join(parts[:len(parts)-1], " ")

		if title == "" {
			return "❌ **Használat:** `.kell <Film címe> [évjárat]`\n\n**Példák:**\n• `.kell Harry Potter 2001`\n• `.kell Avatar 2009`"
		}
	} else {
		year = 0
		title = strings.Join(parts, " ")

		wordCount := len(parts)
		titleLength := len(strings.ReplaceAll(title, " ", ""))

		if wordCount < 2 {
			return "❌ **Évjárat megadása kötelező!**\n\nA film címének legalább **2 szóból** kell állnia, ha nincs évjárat megadva.\n\n**Használat:** `.kell <Film címe> <évjárat>`\n**Példa:** `.kell Avatar 2009`"
		}

		for _, word := range parts {
			if len(word) < 2 {
				return "❌ **Évjárat megadása kötelező!**\n\nMinden szónak legalább **2 karakterből** kell állnia, ha nincs évjárat megadva.\n\n**Használat:** `.kell <Film címe> <évjárat>`\n**Példa:** `.kell Avatar 2009`"
			}
		}

		if titleLength < 4 {
			return "❌ **Évjárat megadása kötelező!**\n\nA film címének összesen legalább **4 karakterből** kell állnia, ha nincs évjárat megadva.\n\n**Használat:** `.kell <Film címe> <évjárat>`\n**Példa:** `.kell Avatar 2009`"
		}
	}

	if exists, info := p.checkJellyfinMovie(title); exists {
		return fmt.Sprintf("❌ '*%s*' már fent van az *YnM Media*-n.\n*Cím*: %s\n*Feltöltés dátuma*: %s\n*Lejátszási idő*: %s\n*Áttekintés*: %s",
			title, info.Name, p.parseDate(info.DateCreated), p.formatRuntime(info.RunTimeTicks), info.Overview)
	}

	if requested, existingRequester, date := p.isMovieRequestedWithDetails(title); requested {
		return fmt.Sprintf("❌ '%s' filmet már kérte <@%s> %s-án/én.", title, existingRequester, date)
	}

	pin := p.generatePIN()

	if err := p.addMovieToDatabase(title, pin, requester, year); err != nil {
		return fmt.Sprintf("❌ Adatbázis hiba: %v", err)
	}

	var request string
	if year == 0 {
		request = fmt.Sprintf("🎬 <@%s> új filmet kért: *%s* (📅 évjárat nincs megadva) – PIN: 🔑 %s", requester, title, pin)
	} else {
		request = fmt.Sprintf("🎬 <@%s> új filmet kért: *%s* (📅 %d) – PIN: 🔑 %s", requester, title, year, pin)
	}
	p.movieRequests = append(p.movieRequests, request)

	var yearDisplay string
	if year == 0 {
		yearDisplay = "nincs megadva (0000)"
	} else {
		yearDisplay = fmt.Sprintf("%d", year)
	}

	return fmt.Sprintf("✅ **Film kérés sikeresen rögzítve!**\n\n**📝 Részletek:**\n• **Cím:** %s\n• **Évjárat:** %s\n• **PIN kód:** %s\n• **Felkérte:** <@%s>\n\nKérések listája: https://ynm-go.ynm.hu/keresek",
		title, yearDisplay, pin, requester)
}

func (p *MoviePlugin) handleMovieRequest(msg YnMIrC.Message) string {
	p.mutex.Lock()
	defer p.mutex.Unlock()

	hostmask := YnMModule.SimplifyHostmask(msg.Sender)
	prefix := p.adminPlugin.GetPrefixForHost(hostmask)
	text := strings.TrimSpace(msg.Text)

	//log.Printf("🔍 DEBUG IRC - Text: '%s' | Prefix: '%s'", text, prefix)

	if strings.ToLower(text) == strings.ToLower(prefix+"kell") {
		p.bot.SendMessage(msg.Channel, fmt.Sprintf("Használat: %skell <Film címe> [évjárat] | Példa: %skell Harry Potter 2001 vagy %skell Anna Bella", prefix, prefix, prefix))
		return ""
	}

	movieRequestRegex := regexp.MustCompile(`(?i)^` + regexp.QuoteMeta(prefix) + `kell\s+(.+)$`)
	matches := movieRequestRegex.FindStringSubmatch(text)

	//log.Printf("🔍 REGEX - matches: %v", matches)

	if len(matches) < 2 {
		p.bot.SendMessage(msg.Channel, fmt.Sprintf("Használat: %skell <Film címe> [évjárat] | Példa: %skell Harry Potter 2001", prefix, prefix))
		return ""
	}

	requester := p.kellRequester(msg)
	details := strings.TrimSpace(matches[1])
	parts := strings.Fields(details)

	//log.Printf("🔍 PARTS - details: '%s' | parts: %v | len: %d", details, parts, len(parts))

	if len(parts) == 0 {
		p.bot.SendMessage(msg.Channel, fmt.Sprintf("Használat: %skell <Film címe> [évjárat]", prefix))
		return ""
	}

	var year int
	var title string
	lastPart := parts[len(parts)-1]
	yearNum, err := strconv.Atoi(lastPart)

	if err == nil && len(lastPart) == 4 {
		year = yearNum
		title = strings.Join(parts[:len(parts)-1], " ")

		if title == "" {
			p.bot.SendMessage(msg.Channel, fmt.Sprintf("Használat: %skell <Film címe> [évjárat]", prefix))
			return ""
		}
	} else {
		year = 0
		title = strings.Join(parts, " ")
		wordCount := len(parts)
		titleLength := len(strings.ReplaceAll(title, " ", ""))

		//log.Printf("🔍 VALIDATION - wordCount: %d | titleLength: %d | title: '%s'", wordCount, titleLength, title)

		if wordCount < 2 {
			p.bot.SendMessage(msg.Channel, fmt.Sprintf("Évjárat megadása kötelező! A film címének legalább 2 szóból kell állnia. Használat: %skell <Film címe> <évjárat>", prefix))
			return ""
		}

		for _, word := range parts {
			if len(word) < 2 {
				p.bot.SendMessage(msg.Channel, fmt.Sprintf("Évjárat megadása kötelező! Minden szónak legalább 2 karakterből kell állnia. Használat: %skell <Film címe> <évjárat>", prefix))
				return ""
			}
		}

		if titleLength < 4 {
			p.bot.SendMessage(msg.Channel, fmt.Sprintf("Évjárat megadása kötelező! A film címének összesen legalább 4 karakterből kell állnia. Használat: %skell <Film címe> <évjárat>", prefix))
			return ""
		}
	}

	if exists, info := p.checkJellyfinMovie(title); exists {
		p.bot.SendMessage(msg.Channel, fmt.Sprintf("'*%s*' már fent van az *YnM Media*-n.", title))
		time.Sleep(time.Second)
		p.bot.SendMessage(msg.Channel, fmt.Sprintf("*Cím*: %s", info.Name))
		time.Sleep(time.Second)
		p.bot.SendMessage(msg.Channel, fmt.Sprintf("*Feltöltés dátuma*: %s *Lejátszási idő*: %s", p.parseDate(info.DateCreated), p.formatRuntime(info.RunTimeTicks)))
		time.Sleep(time.Second)
		p.bot.SendMessage(msg.Channel, fmt.Sprintf("*Áttekintés*: %s", info.Overview))
		return ""
	}

	if p.arr.Enabled {
		if year > 0 {
			p.bot.SendMessage(msg.Channel, fmt.Sprintf("🔎 @%s Keresem: '%s' (%d) Seerr/Radarr, magyar max 1080p max 3GB...", requester, title, year))
		} else {
			p.bot.SendMessage(msg.Channel, fmt.Sprintf("🔎 @%s Keresem: '%s' Seerr/Radarr magyar címmel, magyar max 1080p max 3GB...", requester, title))
		}
		handled, message := p.tryAutoMovieRequest(msg.Channel, requester, title, year)
		if message != "" {
			p.bot.SendMessage(msg.Channel, message)
		}
		if handled {
			return ""
		}
		if message == "" {
			p.bot.SendMessage(msg.Channel, fmt.Sprintf("⚠️ @%s Nincs egyértelmű találat, PIN-os kérésként rögzítem jóváhagyásra.", requester))
		}
	}

	if requested, requester, date := p.isMovieRequestedWithDetails(title); requested {
		p.bot.SendMessage(msg.Channel, fmt.Sprintf("'%s' filmet már kérte @%s %s-án/én.", title, requester, date))
		return ""
	}

	pin, err := p.registerKellRequest(msg.Channel, requester, title, year, 0, "")
	if err != nil {
		p.bot.SendMessage(msg.Channel, fmt.Sprintf("Adatbázis hiba: %v", err))
		return ""
	}

	var request string
	if year == 0 {
		request = fmt.Sprintf("🎬 @%s új filmet kért: *%s* (📅 évjárat nincs megadva) – PIN: 🔑 %s", requester, title, pin)
		p.bot.SendMessage(msg.Channel, fmt.Sprintf("@%s Cím: '%s' (Évjárat: nincs megadva) hozzáadva, PIN: %s.", requester, title, pin))
	} else {
		request = fmt.Sprintf("🎬 @%s új filmet kért: *%s* (📅 %d) – PIN: 🔑 %s", requester, title, year, pin)
		p.bot.SendMessage(msg.Channel, fmt.Sprintf("@%s Cím: '%s' (Évjárat: %d) hozzáadva, PIN: %s.", requester, title, year, pin))
	}

	p.movieRequests = append(p.movieRequests, request)
	time.Sleep(time.Second)
	p.bot.SendMessage(msg.Channel, "Kérések listája: https://ynm-go.ynm.hu/keresek")
	return ""
}

func (p *MoviePlugin) initializeDatabases() error {
	var err error
	p.db, err = sql.Open("sqlite3", p.movieDBPath+"?_journal_mode=WAL&_busy_timeout=5000&_synchronous=NORMAL")
	if err != nil {
		return fmt.Errorf("failed to open movie database: %v", err)
	}
	createTable := `CREATE TABLE IF NOT EXISTS movies (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		title TEXT NOT NULL,
		pin TEXT NOT NULL UNIQUE,
		upload_date DATETIME DEFAULT (strftime('%Y-%m-%d %H:%M:%S', 'now', 'localtime')),
		requested_by TEXT NOT NULL,
		year INTEGER NOT NULL,
		status TEXT DEFAULT 'Nem'
	);`
	if _, err := p.db.Exec(createTable); err != nil {
		return fmt.Errorf("failed to create movies table: %v", err)
	}
	if err := ensureMovieRequestColumns(p.db); err != nil {
		return fmt.Errorf("failed to migrate movies table: %v", err)
	}
	// A Jellyfin elérhetőségét már nem adatbázis-fájl, hanem az API
	// kliens adja (lásd checkJellyfinMovie); itt csak a saját movies
	// adatbázist inicializáljuk.
	return nil
}

func (p *MoviePlugin) loadExistingPINs() {
	rows, err := p.db.Query("SELECT pin FROM movies")
	if err != nil {
		//log.Printf("Error loading existing PINs: %v", err)
		return
	}
	defer rows.Close()
	for rows.Next() {
		var pin string
		if err := rows.Scan(&pin); err == nil {
			p.usedPins[pin] = true
		}
	}
}

func (p *MoviePlugin) generatePIN() string {
	for {
		pin := fmt.Sprintf("%05d", rand.Intn(90000)+10000)
		if !p.usedPins[pin] {
			p.usedPins[pin] = true
			return pin
		}
	}
}

// checkJellyfinMovie ellenőrzi, hogy a film/sorozat fent van-e már a
// Jellyfinben. Korábban SQL-lel kérdezte a BaseItems táblát pontos
// név-egyezéssel (Name/CleanName/OriginalTitle, COLLATE NOCASE);
// most a Jellyfin API keresését használja, és a találatokon végez
// kis/nagybetű-független pontos egyeztetést. CleanName az API-ban
// nincs, a SortName a legközelebbi megfelelő.
func (p *MoviePlugin) checkJellyfinMovie(title string) (bool, JellyfinMovie) {
	if p.jellyfin == nil {
		return false, JellyfinMovie{}
	}
	items, err := p.jellyfin.SearchItems(title, 20, "Movie", "Series")
	if err != nil {
		log.Printf("Warning: Jellyfin API keresési hiba: %v", err)
		return false, JellyfinMovie{}
	}
	for _, item := range items {
		if strings.EqualFold(item.Name, title) ||
			strings.EqualFold(item.SortName, title) ||
			strings.EqualFold(item.OriginalTitle, title) {
			var ticks *int64
			if item.RunTimeTicks != 0 {
				t := item.RunTimeTicks
				ticks = &t
			}
			return true, JellyfinMovie{
				Name:          item.Name,
				CleanName:     item.SortName,
				OriginalTitle: item.OriginalTitle,
				RunTimeTicks:  ticks,
				DateCreated:   item.DateCreated,
				Overview:      item.Overview,
				Type:          legacyTypeName(item.Type),
			}
		}
	}
	return false, JellyfinMovie{}
}

func (p *MoviePlugin) isMovieRequestedWithDetails(title string) (bool, string, string) {
	var requester, uploadDate string
	err := p.db.QueryRow("SELECT requested_by, upload_date FROM movies WHERE title = ? LIMIT 1", title).Scan(&requester, &uploadDate)
	if err == sql.ErrNoRows {
		return false, "", ""
	} else if err != nil {
		//log.Printf("Error checking if movie requested: %v", err)
		return false, "", ""
	}
	return true, requester, p.parseDate(uploadDate)
}

func (p *MoviePlugin) addMovieToDatabase(title, pin, requester string, year int) error {
	uploadTime := time.Now().Format("2006-01-02 15:04:05")
	_, err := p.db.Exec("INSERT INTO movies (title, pin, upload_date, requested_by, year, status) VALUES (?, ?, ?, ?, ?, 'Nem')", title, pin, uploadTime, requester, year)
	return err
}

func (p *MoviePlugin) parseDate(dateString string) string {
	if dateString == "" {
		return "Ismeretlen dátum"
	}
	dateString = strings.ReplaceAll(dateString, "Z", "+00:00")
	formats := []string{"2006-01-02T15:04:05+00:00", "2006-01-02T15:04:05.000+00:00", "2006-01-02T15:04:05", "2006-01-02 15:04:05"}
	for _, f := range formats {
		if t, err := time.Parse(f, dateString); err == nil {
			return t.Format("2006-01-02")
		}
	}
	return "Ismeretlen dátum"
}

func (p *MoviePlugin) formatRuntime(ticks *int64) string {
	if ticks == nil || *ticks == 0 {
		return "N/A"
	}
	seconds := *ticks / 10_000_000
	return fmt.Sprintf("%02d:%02d:%02d", seconds/3600, (seconds%3600)/60, seconds%60)
}

func (p *MoviePlugin) startRequestPosting() {
	for {
		now := time.Now()
		scheduledTime, err := time.Parse("15:04", p.postTime)
		if err != nil {
			//log.Printf("❌ Hibás post_time formátum: %v", err)
			return
		}
		next := time.Date(now.Year(), now.Month(), now.Day(), scheduledTime.Hour(), scheduledTime.Minute(), 0, 0, now.Location())
		if now.After(next) {
			next = next.Add(24 * time.Hour)
		}
		time.Sleep(time.Until(next))

		p.mutex.Lock()
		p.postMovieRequests()
		p.mutex.Unlock()
	}
}

func (p *MoviePlugin) postMovieRequests() {
	if len(p.movieRequests) == 0 {
		return
	}
	for _, chanName := range p.postChan {
		for _, request := range p.movieRequests {
			message := fmt.Sprintf("🚨 @%s 🚨: %s", p.postNick, request)
			p.bot.SendMessage(chanName, message)
		}
	}
	p.movieRequests = make([]string, 0)
}

func (p *MoviePlugin) Close() error {
	if p.db != nil {
		p.db.Close()
	}
	return nil
}

func (p *MoviePlugin) OnTick() []YnMIrC.Message { return nil }
