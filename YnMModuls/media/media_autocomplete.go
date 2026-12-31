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
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	_ "github.com/mattn/go-sqlite3"
)

// requestsListURL a film kérések lista oldala, kattintható teljes link.
const requestsListURL = "https://ynm-go.ynm.hu/keresek"

// accentMap: ékezetes betűk ékezet nélküli megfelelője (HU + RO + gyakori).
var accentMap = map[rune]rune{
	'á': 'a', 'à': 'a', 'â': 'a', 'ä': 'a', 'ã': 'a', 'å': 'a', 'ă': 'a',
	'é': 'e', 'è': 'e', 'ê': 'e', 'ë': 'e',
	'í': 'i', 'ì': 'i', 'î': 'i', 'ï': 'i',
	'ó': 'o', 'ò': 'o', 'ô': 'o', 'ö': 'o', 'õ': 'o', 'ø': 'o', 'ő': 'o',
	'ú': 'u', 'ù': 'u', 'û': 'u', 'ü': 'u', 'ũ': 'u', 'ű': 'u',
	'ý': 'y', 'ÿ': 'y',
	'ñ': 'n',
	'ç': 'c',
	'ș': 's', 'ş': 's',
	'ț': 't', 'ţ': 't',
	'ß': 's',
}

var yearTokenRe = regexp.MustCompile(`^(19|20)\d{2}$`)

// normalizeTitle a filmcímet összehasonlítható alakra hozza:
// kisbetű, ékezetek nélkül, írásjelek nélkül, évszám token nélkül.
func normalizeTitle(title string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(title)) {
		if mapped, ok := accentMap[r]; ok {
			r = mapped
		}
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		} else {
			b.WriteRune(' ')
		}
	}
	words := []string{}
	for _, w := range strings.Fields(b.String()) {
		if yearTokenRe.MatchString(w) {
			continue
		}
		words = append(words, w)
	}
	return strings.Join(words, " ")
}

func titleTokens(normalized string) map[string]bool {
	tokens := make(map[string]bool)
	for _, w := range strings.Fields(normalized) {
		tokens[w] = true
	}
	return tokens
}

// levenshtein távolság két szöveg között (rune alapon).
func levenshtein(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	prev := make([]int, len(rb)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		cur := make([]int, len(rb)+1)
		cur[0] = i
		for j := 1; j <= len(rb); j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			cur[j] = min3(cur[j-1]+1, prev[j]+1, prev[j-1]+cost)
		}
		prev = cur
	}
	return prev[len(rb)]
}

func min3(a, b, c int) int {
	m := a
	if b < m {
		m = b
	}
	if c < m {
		m = c
	}
	return m
}

// titleSimilarity 0..1 hasonlóság két normalizált cím között.
// Pontos egyezés = 1. Szóhalmaz-részhalmaz (pl. alcím hiányzik) magas pont.
// Egyébként Jaccard és Levenshtein-arány maximuma.
func titleSimilarity(a, b string) float64 {
	if a == "" || b == "" {
		return 0
	}
	if a == b {
		return 1
	}
	ta, tb := titleTokens(a), titleTokens(b)
	// Egyszavas címnél csak pontos egyezés fogadható el.
	if len(ta) == 1 || len(tb) == 1 {
		return 0
	}
	inter := 0
	for w := range ta {
		if tb[w] {
			inter++
		}
	}
	union := len(ta) + len(tb) - inter
	jaccard := float64(inter) / float64(union)
	// Részhalmaz: az egyik cím minden szava benne van a másikban
	// (pl. "belso tuz" vs "a belso tuz film"), legalább 2 szóval.
	subset := 0.0
	if inter == len(ta) || inter == len(tb) {
		smaller := len(ta)
		if len(tb) < smaller {
			smaller = len(tb)
		}
		if smaller >= 2 {
			subset = 0.92
		}
	}
	maxLen := len([]rune(a))
	if lb := len([]rune(b)); lb > maxLen {
		maxLen = lb
	}
	levRatio := 1 - float64(levenshtein(a, b))/float64(maxLen)
	score := jaccard
	if subset > score {
		score = subset
	}
	if levRatio > score {
		score = levRatio
	}
	return score
}

// yearCompatible: ha mindkét év ismert, legfeljebb 1 év eltérés engedett.
func yearCompatible(requestYear, itemYear int) bool {
	if requestYear <= 0 || itemYear <= 0 {
		return true
	}
	diff := requestYear - itemYear
	if diff < 0 {
		diff = -diff
	}
	return diff <= 1
}

type pendingRequest struct {
	id          int
	title       string
	pin         string
	uploadDate  string
	requestedBy string
	year        int
	score       float64
}

// autoCompleteRequests: ha az új Jellyfin elem címe egyezik függőben lévő
// kéréssel, teljesítettnek jelöli és ugyanazt az üzenetet küldi ki,
// mintha !ok PIN történt volna. Csak Movie/Series típusra fut.
// Több egyezésnél: pontos (normalizált) egyezésből mindegyik teljesül,
// egyébként csak a legjobban egyező, ha egyértelmű a különbség.
func (p *MediaUploadPlugin) autoCompleteRequests(m *MediaItem) {
	if m == nil || (m.MediaType != "Movie" && m.MediaType != "Series") {
		return
	}
	dbPath := p.cfg.MovieDBPath
	if dbPath == "" {
		dbPath = "./data/movies.db"
	}
	db, err := sql.Open("sqlite3", dbPath+"?_journal_mode=WAL&_busy_timeout=5000&_synchronous=NORMAL")
	if err != nil {
		log.Printf("[AutoComplete] DB nyitási hiba: %v", err)
		return
	}
	defer db.Close()

	rows, err := db.Query(`SELECT id, title, pin, upload_date, requested_by, year FROM movies WHERE status != 'Igen'`)
	if err != nil {
		log.Printf("[AutoComplete] Lekérdezési hiba: %v", err)
		return
	}
	defer rows.Close()

	itemNorm := normalizeTitle(m.Title)
	var matches []pendingRequest
	for rows.Next() {
		var r pendingRequest
		if err := rows.Scan(&r.id, &r.title, &r.pin, &r.uploadDate, &r.requestedBy, &r.year); err != nil {
			continue
		}
		if !yearCompatible(r.year, m.ProductionYear) {
			continue
		}
		r.score = titleSimilarity(normalizeTitle(r.title), itemNorm)
		if r.score >= 0.85 {
			matches = append(matches, r)
		}
	}
	if len(matches) == 0 {
		return
	}
	sort.Slice(matches, func(i, j int) bool { return matches[i].score > matches[j].score })

	var toComplete []pendingRequest
	if matches[0].score >= 0.999 {
		// Pontos egyezés: minden pontosan egyező kérés teljesül.
		for _, r := range matches {
			if r.score >= 0.999 {
				toComplete = append(toComplete, r)
			}
		}
	} else if len(matches) == 1 || matches[0].score-matches[1].score >= 0.05 {
		toComplete = []pendingRequest{matches[0]}
	} else {
		log.Printf("[AutoComplete] Bizonytalan egyezés '%s' címre (%d jelölt), nem teljesítek automatikusan", m.Title, len(matches))
		return
	}

	now := time.Now()
	for _, r := range toComplete {
		res, err := db.Exec(`UPDATE movies SET status = 'Igen', completed_date = ? WHERE id = ? AND status != 'Igen'`,
			now.Format("2006-01-02 15:04:05"), r.id)
		if err != nil {
			log.Printf("[AutoComplete] Frissítési hiba (id=%d): %v", r.id, err)
			continue
		}
		if n, _ := res.RowsAffected(); n == 0 {
			continue
		}
		uploadTime := r.uploadDate
		if t, err := time.Parse(time.RFC3339, r.uploadDate); err == nil {
			uploadTime = t.Format("2006-01-02 15:04:05")
		}
		year := r.year
		if year <= 0 {
			year = m.ProductionYear
		}
		msg := fmt.Sprintf("✅ PIN %s teljesítve! Film: '%s' (%s) - Kérő: @%s - Kérés ideje: %s - Teljesítve: %s  🌍  %s",
			r.pin, r.title, strconv.Itoa(year), r.requestedBy, uploadTime,
			now.Format("2006-01-02 15:04:05"), requestsListURL)
		log.Printf("[AutoComplete] '%s' (Jellyfin: '%s', pont: %.2f) automatikusan teljesítve", r.title, m.Title, r.score)
		for _, ch := range p.ircChannels {
			p.bot.SendMessage(ch, msg)
		}
		if p.discord != nil {
			for _, ch := range p.discordChannels {
				if err := p.discord.SendMessage(ch, msg); err != nil {
					log.Printf("[AutoComplete] Discord hiba (%s): %v", ch, err)
				}
			}
		}
	}
}
