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
	"strconv"
	"strings"
	"time"
)

// A !kell kérések nyilvántartása és Jellyfin-figyelője.
//
// Minden kérés (automatikus Seerr/Radarr és PIN-os is) bekerül a movies
// táblába kérővel, csatornával és – ha ismert – TMDB azonosítóval.
// A figyelő percenként ellenőrzi a függő kéréseket: ha a film megjelent
// a Jellyfinben, a kérést teljesítettre állítja (így a kérések listájában
// is kész lesz), és egyszer jelez a kérőnek az eredeti csatornán.

type kellRequestRecord struct {
	id            int
	title         string
	pin           string
	requestedBy   string
	year          int
	channel       string
	tmdbID        int
	originalTitle string
	identifyAt    string
	refreshAt     string
}

// ensureMovieRequestColumns a movies tábla új oszlopait hozza létre,
// ha még nincsenek (régi adatbázisokon is biztonságos).
func ensureMovieRequestColumns(db *sql.DB) error {
	rows, err := db.Query(`PRAGMA table_info(movies)`)
	if err != nil {
		return err
	}
	cols := map[string]bool{}
	for rows.Next() {
		var cid int
		var name, typ string
		var notnull, pk int
		var dflt interface{}
		if err := rows.Scan(&cid, &name, &typ, &notnull, &dflt, &pk); err == nil {
			cols[name] = true
		}
	}
	rows.Close()
	want := map[string]string{
		"completed_date":      "DATETIME",
		"channel":             "TEXT DEFAULT ''",
		"tmdb_id":             "INTEGER DEFAULT 0",
		"original_title":      "TEXT DEFAULT ''",
		"jellyfin_item_id":    "TEXT DEFAULT ''",
		"notified_at":         "DATETIME",
		"identify_attempt_at": "DATETIME",
		"jellyfin_refresh_at": "DATETIME",
	}
	for col, def := range want {
		if !cols[col] {
			if _, err := db.Exec(`ALTER TABLE movies ADD COLUMN ` + col + ` ` + def); err != nil {
				return err
			}
		}
	}
	return nil
}

// registerKellRequest rögzíti a kérést a nyilvántartásban. Ha ugyanarra a
// filmre (TMDB vagy kérő+cím alapján) már van függő kérés, azt frissíti
// (csatorna/TMDB/eredeti cím), és a meglévő PIN-t adja vissza.
func (p *MoviePlugin) registerKellRequest(channel, requester, title string, year, tmdbID int, originalTitle string) (string, error) {
	if err := ensureMovieRequestColumns(p.db); err != nil {
		return "", err
	}
	rows, err := p.db.Query(`SELECT id, title, pin, requested_by, COALESCE(tmdb_id,0) FROM movies WHERE status != 'Igen'`)
	if err != nil {
		return "", err
	}
	wantNorm := normalizeTitle(title)
	var matchID int
	var matchPIN string
	for rows.Next() {
		var id, existingTmdb int
		var exTitle, pin, exRequester string
		if err := rows.Scan(&id, &exTitle, &pin, &exRequester, &existingTmdb); err != nil {
			continue
		}
		sameFilm := tmdbID > 0 && existingTmdb == tmdbID
		sameRequest := strings.EqualFold(exRequester, requester) && normalizeTitle(exTitle) == wantNorm
		if sameFilm || sameRequest {
			matchID, matchPIN = id, pin
			break
		}
	}
	rows.Close()
	if matchID > 0 {
		if _, err := p.db.Exec(`UPDATE movies SET
			requested_by = CASE WHEN requested_by IN ('', '*') OR LOWER(requested_by) = LOWER(?) THEN ? ELSE requested_by END,
			channel = CASE WHEN ? != '' THEN ? ELSE channel END,
			tmdb_id = CASE WHEN ? > 0 THEN ? ELSE tmdb_id END,
			original_title = CASE WHEN ? != '' THEN ? ELSE original_title END,
			year = CASE WHEN ? > 0 THEN ? ELSE year END
			WHERE id = ?`,
			requester, requester, channel, channel, tmdbID, tmdbID, originalTitle, originalTitle, year, year, matchID); err != nil {
			return "", err
		}
		return matchPIN, nil
	}
	pin := p.generatePIN()
	_, err = p.db.Exec(`INSERT INTO movies (title, pin, upload_date, requested_by, year, status, channel, tmdb_id, original_title)
		VALUES (?, ?, ?, ?, ?, 'Nem', ?, ?, ?)`,
		title, pin, time.Now().Format("2006-01-02 15:04:05"), requester, year, channel, tmdbID, originalTitle)
	if err != nil {
		return "", err
	}
	return pin, nil
}

// startKellJellyfinWatcher percenként ellenőrzi a függő kéréseket.
func (p *MoviePlugin) startKellJellyfinWatcher() {
	time.Sleep(20 * time.Second)
	for {
		p.checkPendingKellRequests()
		time.Sleep(time.Minute)
	}
}

func parseKellTime(s string) time.Time {
	for _, layout := range []string{"2006-01-02 15:04:05", time.RFC3339} {
		if t, err := time.ParseInLocation(layout, s, time.Local); err == nil {
			return t
		}
	}
	return time.Time{}
}

func (p *MoviePlugin) checkPendingKellRequests() {
	dbPath := p.movieDBPath
	if dbPath == "" {
		dbPath = "./data/movies.db"
	}
	db, err := sql.Open("sqlite3", dbPath+"?_busy_timeout=5000")
	if err != nil {
		log.Printf("[kell-notify] DB nyitási hiba: %v", err)
		return
	}
	defer db.Close()
	if err := ensureMovieRequestColumns(db); err != nil {
		log.Printf("[kell-notify] séma hiba: %v", err)
		return
	}
	rows, err := db.Query(`SELECT id, title, pin, requested_by, year,
		COALESCE(channel,''), COALESCE(tmdb_id,0), COALESCE(original_title,''),
		COALESCE(identify_attempt_at,''), COALESCE(jellyfin_refresh_at,'')
		FROM movies WHERE status != 'Igen' AND notified_at IS NULL ORDER BY upload_date ASC`)
	if err != nil {
		log.Printf("[kell-notify] lekérdezési hiba: %v", err)
		return
	}
	var pending []kellRequestRecord
	for rows.Next() {
		var r kellRequestRecord
		if err := rows.Scan(&r.id, &r.title, &r.pin, &r.requestedBy, &r.year,
			&r.channel, &r.tmdbID, &r.originalTitle, &r.identifyAt, &r.refreshAt); err == nil {
			pending = append(pending, r)
		}
	}
	rows.Close()

	for _, r := range pending {
		// Régi PIN-os kérés TMDB nélkül: azonosítás magyar cím alapján,
		// legfeljebb 6 óránként, csak egyértelmű találatnál.
		if p.arr.Enabled && time.Since(parseKellTime(r.identifyAt)) > 6*time.Hour && (r.tmdbID == 0 || !p.radarrMovieExists(r.tmdbID)) {
			now := time.Now().Format("2006-01-02 15:04:05")
			_, _ = db.Exec(`UPDATE movies SET identify_attempt_at = ? WHERE id = ?`, now, r.id)
			candidates := p.searchKellCandidates(r.title, r.year)
			var selected *kellCandidate
			if isUniqueKellCandidate(candidates) {
				selected = &candidates[0]
			} else if r.tmdbID > 0 {
				for i := range candidates {
					if candidates[i].movie.TmdbID == r.tmdbID {
						selected = &candidates[i]
						break
					}
				}
			}
			if selected != nil {
				m := selected.movie
				r.tmdbID = m.TmdbID
				r.originalTitle = m.Title
				if m.Year > 0 {
					r.year = m.Year
				}
				_, _ = db.Exec(`UPDATE movies SET tmdb_id = ?, original_title = ?, year = ? WHERE id = ?`,
					r.tmdbID, r.originalTitle, r.year, r.id)
				log.Printf("[kell-notify] PIN %s azonosítva: '%s' TMDB %d", r.pin, r.title, r.tmdbID)
				// Automatikus jóváhagyás: Seerr/Radarr magyar profil,
				// max 1080p, max 3GB; nem marad PIN-os függőben.
				channel := r.channel
				if !strings.HasPrefix(channel, "#") {
					channel = p.requestsChannel
				}
				if !strings.HasPrefix(channel, "#") {
					channel = "#Magyar"
				}
				if handled, message := p.tryAutoMovieRequest(channel, r.requestedBy, r.title, r.year); handled && message != "" && p.bot != nil {
					p.bot.SendMessage(channel, message)
				}
			}
		}

		item := p.findJellyfinForRequest(r)
		if item == nil {
			// Radarr már importálta, de Jellyfin még nem látja:
			// könyvtárfrissítés kérése, legfeljebb 10 percenként.
			if r.tmdbID > 0 && p.arr.Enabled && time.Since(parseKellTime(r.refreshAt)) > 10*time.Minute && p.radarrHasFile(r.tmdbID) {
				now := time.Now().Format("2006-01-02 15:04:05")
				_, _ = db.Exec(`UPDATE movies SET jellyfin_refresh_at = ? WHERE id = ?`, now, r.id)
				if p.jellyfin != nil {
					if err := p.jellyfin.RefreshLibrary(); err != nil {
						log.Printf("[kell-notify] Jellyfin refresh hiba: %v", err)
					} else {
						log.Printf("[kell-notify] PIN %s Radarrban kész, Jellyfin refresh kérve", r.pin)
					}
				}
			}
			continue
		}

		now := time.Now().Format("2006-01-02 15:04:05")
		res, err := db.Exec(`UPDATE movies SET status = 'Igen', completed_date = ?, notified_at = ?, jellyfin_item_id = ?
			WHERE id = ? AND status != 'Igen' AND notified_at IS NULL`, now, now, item.ID, r.id)
		if err != nil {
			log.Printf("[kell-notify] teljesítési hiba (id=%d): %v", r.id, err)
			continue
		}
		if n, _ := res.RowsAffected(); n == 0 {
			continue // már jeleztünk, egyszer szólunk
		}
		channel := r.channel
		if !strings.HasPrefix(channel, "#") {
			channel = p.requestsChannel
		}
		if !strings.HasPrefix(channel, "#") {
			channel = "#Magyar"
		}
		msg := kellJellyfinMessage(r, item)
		log.Printf("[kell-notify] PIN %s teljesítve, értesítés %s csatornára @%s", r.pin, channel, r.requestedBy)
		p.bot.SendMessage(channel, msg)
	}
}

// findJellyfinForRequest a kéréshez tartozó Jellyfin elemet keresi
// TMDB azonosító, illetve pontos cím+év alapján.
func (p *MoviePlugin) findJellyfinForRequest(r kellRequestRecord) *JellyfinItem {
	if p.jellyfin == nil || !p.jellyfin.Configured() {
		return nil
	}
	terms := []string{}
	seen := map[string]bool{}
	for _, t := range []string{r.originalTitle, r.title} {
		t = strings.TrimSpace(t)
		if t != "" && !seen[strings.ToLower(t)] {
			seen[strings.ToLower(t)] = true
			terms = append(terms, t)
		}
	}
	for _, term := range terms {
		items, err := p.jellyfin.SearchItems(term, 20, "Movie", "Series")
		if err != nil {
			log.Printf("[kell-notify] Jellyfin keresési hiba: %v", err)
			continue
		}
		for i := range items {
			if kellItemMatches(r, &items[i]) {
				return &items[i]
			}
		}
	}
	return nil
}

func kellItemMatches(r kellRequestRecord, item *JellyfinItem) bool {
	if item == nil {
		return false
	}
	if r.tmdbID > 0 {
		for _, key := range []string{"Tmdb", "TMDB", "tmdb"} {
			if v, ok := item.ProviderIds[key]; ok {
				if id, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && id == r.tmdbID {
					return true
				}
			}
		}
	}
	if !yearCompatible(r.year, item.ProductionYear) {
		return false
	}
	for _, want := range []string{r.title, r.originalTitle} {
		if strings.TrimSpace(want) == "" {
			continue
		}
		wn := normalizeTitle(want)
		for _, have := range []string{item.Name, item.OriginalTitle, item.SortName} {
			if wn != "" && wn == normalizeTitle(have) {
				return true
			}
		}
	}
	return false
}

func (p *MoviePlugin) radarrHasFile(tmdbID int) bool {
	var existing []radarrMovie
	if _, err := p.arrReq("GET", p.arr.RadarrURL, fmt.Sprintf("/api/v3/movie?tmdbId=%d", tmdbID), p.arr.RadarrAPIKey, nil, &existing); err != nil {
		return false
	}
	return len(existing) > 0 && existing[0].HasFile
}

func kellJellyfinMessage(r kellRequestRecord, item *JellyfinItem) string {
	title := r.title
	if item != nil && item.Name != "" {
		title = item.Name
		if r.originalTitle != "" && normalizeTitle(r.originalTitle) != normalizeTitle(item.Name) {
			title = item.Name + " / " + r.originalTitle
		}
	} else if r.originalTitle != "" && normalizeTitle(r.originalTitle) != normalizeTitle(r.title) {
		title = r.title + " / " + r.originalTitle
	}
	year := r.year
	if item != nil && item.ProductionYear > 0 {
		year = item.ProductionYear
	}
	return fmt.Sprintf("∿∿🤖∿∿ ✅ @%s a kért filmed fent van YnM Medián: '%s' (%d) PIN: %s Kérések: %s",
		r.requestedBy, title, year, r.pin, requestsListURL)
}
