package media

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

type ArrAutoConfig struct {
	Enabled      bool
	SeerrURL     string
	SeerrAPIKey  string
	RadarrURL    string
	RadarrAPIKey string
	ProfileID    int
}

func (p *MoviePlugin) SetArrAutoConfig(c ArrAutoConfig) { p.arr = c }

type radarrMovie struct {
	ID               int      `json:"id"`
	Title            string   `json:"title"`
	OriginalTitle    string   `json:"originalTitle"`
	Year             int      `json:"year"`
	TmdbID           int      `json:"tmdbId"`
	Genres           []string `json:"genres"`
	OriginalLanguage struct {
		Name string `json:"name"`
	} `json:"originalLanguage"`
	RootFolderPath string                 `json:"rootFolderPath"`
	Path           string                 `json:"path"`
	HasFile        bool                   `json:"hasFile"`
	Monitored      bool                   `json:"monitored"`
	Raw            map[string]interface{} `json:"-"`
	HuTitle        string                 `json:"-"`
}

func normalizeKellTitle(s string) string {
	r := strings.NewReplacer("á", "a", "é", "e", "í", "i", "ó", "o", "ö", "o", "ő", "o", "ú", "u", "ü", "u", "ű", "u", "Á", "a", "É", "e", "Í", "i", "Ó", "o", "Ö", "o", "Ő", "o", "Ú", "u", "Ü", "u", "Ű", "u", "ă", "a", "â", "a", "î", "i", "ș", "s", "ş", "s", "ț", "t", "ţ", "t")
	s = strings.ToLower(r.Replace(s))
	s = regexp.MustCompile(`[^a-z0-9]+`).ReplaceAllString(s, " ")
	return strings.TrimSpace(s)
}

func (p *MoviePlugin) arrReq(method, base, path, key string, body interface{}, out interface{}) (int, error) {
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, strings.TrimRight(base, "/")+path, rd)
	if err != nil {
		return 0, err
	}
	req.Header.Set("X-Api-Key", key)
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	if out != nil && len(data) > 0 {
		_ = json.Unmarshal(data, out)
	}
	if resp.StatusCode >= 300 {
		return resp.StatusCode, fmt.Errorf("%s %s: %d %s", method, path, resp.StatusCode, strings.TrimSpace(string(data)))
	}
	return resp.StatusCode, nil
}

func categoryFor(m radarrMovie) (string, string) {
	for _, g := range m.Genres {
		if strings.EqualFold(g, "Animation") {
			return "n", "rajzfilm"
		}
	}
	for _, g := range m.Genres {
		if strings.EqualFold(g, "Documentary") {
			return "d", "dokumentumfilm"
		}
	}
	if strings.EqualFold(m.OriginalLanguage.Name, "Hungarian") {
		return "m", "magyar film"
	}
	if strings.EqualFold(m.OriginalLanguage.Name, "Romanian") {
		return "o", "román film"
	}
	if m.Year >= 2023 {
		return "f", "2023 utáni film"
	}
	return "r", "2023 előtti film"
}

func (p *MoviePlugin) chooseRoot(cat string) string {
	type root struct {
		Path       string `json:"path"`
		Accessible bool   `json:"accessible"`
		FreeSpace  int64  `json:"freeSpace"`
	}
	var roots []root
	if _, err := p.arrReq("GET", p.arr.RadarrURL, "/api/v3/rootfolder", p.arr.RadarrAPIKey, nil, &roots); err != nil {
		return ""
	}
	pick := func(c string) string {
		var cand []root
		for _, r := range roots {
			if r.Accessible && regexp.MustCompile(`^/media/F[1-8]/`+c+`$`).MatchString(r.Path) {
				cand = append(cand, r)
			}
		}
		sort.Slice(cand, func(i, j int) bool { return cand[i].FreeSpace > cand[j].FreeSpace })
		if len(cand) > 0 {
			return cand[0].Path
		}
		return ""
	}
	if v := pick(cat); v != "" {
		return v
	}
	return pick("k")
}

func displayKellTitle(m radarrMovie) string {
	if m.HuTitle != "" && normalizeKellTitle(m.HuTitle) != normalizeKellTitle(m.Title) {
		return m.HuTitle + " / " + m.Title
	}
	return m.Title
}

type kellCandidate struct {
	movie radarrMovie
	score int
}

func scoreKellCandidate(want string, year, movieYear int, titles ...string) int {
	best := 0
	wantTokens := strings.Fields(want)
	for _, t := range titles {
		nt := normalizeKellTitle(t)
		if nt == "" {
			continue
		}
		score := 0
		switch {
		case nt == want:
			score = 100
		case strings.HasPrefix(nt, want+" ") || strings.HasPrefix(want, nt+" "):
			score = 60
		default:
			have := map[string]bool{}
			for _, tok := range strings.Fields(nt) {
				have[tok] = true
			}
			hit := 0
			for _, tok := range wantTokens {
				if have[tok] {
					hit++
				}
			}
			if len(wantTokens) > 0 {
				score = hit * 45 / len(wantTokens)
			}
		}
		if score > best {
			best = score
		}
	}
	if year > 0 && movieYear > 0 {
		d := year - movieYear
		if d < 0 {
			d = -d
		}
		switch {
		case d == 0:
			best += 30
		case d == 1:
			best += 18 // fesztiválbemutató vs megjelenés éve eltérhet
		case d == 2:
			best += 5
		default:
			best -= 40
		}
	}
	return best
}

func (p *MoviePlugin) searchKellCandidates(title string, year int) []kellCandidate {
	byID := map[int]*kellCandidate{}
	get := func(id int) *kellCandidate {
		if id <= 0 {
			return nil
		}
		if c, ok := byID[id]; ok {
			return c
		}
		c := &kellCandidate{movie: radarrMovie{TmdbID: id}}
		byID[id] = c
		return c
	}
	// Seerr magyar nyelvű keresés: magyar cím -> TMDB azonosító + eredeti cím.
	type seerrResult struct {
		ID            int    `json:"id"`
		Title         string `json:"title"`
		OriginalTitle string `json:"originalTitle"`
		ReleaseDate   string `json:"releaseDate"`
		MediaType     string `json:"mediaType"`
	}
	var seerrResp struct {
		Results []seerrResult `json:"results"`
	}
	path := "/api/v1/search?query=" + strings.ReplaceAll(url.QueryEscape(title), "+", "%20") + "&page=1&language=hu"
	if _, err := p.arrReq("GET", p.arr.SeerrURL, path, p.arr.SeerrAPIKey, nil, &seerrResp); err != nil {
		log.Printf("[kell-auto] Seerr search hiba: %v", err)
	} else {
		for _, r := range seerrResp.Results {
			if r.MediaType != "movie" {
				continue
			}
			c := get(r.ID)
			if c == nil {
				continue
			}
			c.movie.HuTitle = r.Title
			if c.movie.OriginalTitle == "" {
				c.movie.OriginalTitle = r.OriginalTitle
			}
			if len(r.ReleaseDate) >= 4 {
				c.movie.Year, _ = strconv.Atoi(r.ReleaseDate[:4])
			}
		}
	}
	// Radarr lookup eredeti/angol címre, évvel és év nélkül is.
	terms := []string{title}
	if year > 0 {
		terms = append(terms, fmt.Sprintf("%s %d", title, year))
	}
	for _, term := range terms {
		var raw []map[string]interface{}
		if _, err := p.arrReq("GET", p.arr.RadarrURL, "/api/v3/movie/lookup?term="+url.QueryEscape(term), p.arr.RadarrAPIKey, nil, &raw); err != nil {
			log.Printf("[kell-auto] lookup hiba: %v", err)
			continue
		}
		for _, item := range raw {
			b, _ := json.Marshal(item)
			var m radarrMovie
			_ = json.Unmarshal(b, &m)
			m.Raw = item
			c := get(m.TmdbID)
			if c == nil {
				continue
			}
			hu := c.movie.HuTitle
			c.movie = m
			c.movie.HuTitle = hu
		}
	}
	// Seerr-only találathoz Radarr részletek TMDB id alapján.
	for _, c := range byID {
		if c.movie.Raw == nil {
			var raw []map[string]interface{}
			term := fmt.Sprintf("tmdb:%d", c.movie.TmdbID)
			if _, err := p.arrReq("GET", p.arr.RadarrURL, "/api/v3/movie/lookup?term="+url.QueryEscape(term), p.arr.RadarrAPIKey, nil, &raw); err == nil && len(raw) > 0 {
				b, _ := json.Marshal(raw[0])
				var m radarrMovie
				_ = json.Unmarshal(b, &m)
				m.Raw = raw[0]
				hu := c.movie.HuTitle
				c.movie = m
				c.movie.HuTitle = hu
			}
		}
		c.score = scoreKellCandidate(normalizeKellTitle(title), year, c.movie.Year, c.movie.HuTitle, c.movie.Title, c.movie.OriginalTitle)
	}
	var out []kellCandidate
	for _, c := range byID {
		if c.score >= 45 {
			out = append(out, *c)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].score != out[j].score {
			return out[i].score > out[j].score
		}
		return out[i].movie.Year > out[j].movie.Year
	})
	if len(out) > 5 {
		out = out[:5]
	}
	return out
}

func isUniqueKellCandidate(candidates []kellCandidate) bool {
	if len(candidates) == 0 {
		return false
	}
	top := candidates[0]
	return top.score >= 90 && (len(candidates) == 1 || top.score-candidates[1].score >= 20 || candidates[1].score < 70)
}

func (p *MoviePlugin) tryAutoMovieRequest(channel, requester, title string, year int) (bool, string) {
	if !p.arr.Enabled {
		return false, ""
	}
	candidates := p.searchKellCandidates(title, year)
	if len(candidates) == 0 {
		return false, fmt.Sprintf("⚠️ @%s Nem találtam filmet erre: '%s'. PIN-os kérésként rögzítem jóváhagyásra.", requester, title)
	}
	top := candidates[0]
	unique := isUniqueKellCandidate(candidates)
	if !unique {
		var lines []string
		for i, c := range candidates {
			if i >= 3 {
				break
			}
			lines = append(lines, fmt.Sprintf("%d. %s (%d)", i+1, displayKellTitle(c.movie), c.movie.Year))
		}
		return false, fmt.Sprintf("⚠️ @%s Több lehetséges találat: %s — írd újra dátummal, pl. !kell %s %d formában, addig PIN-os kérésként rögzítem.", requester, strings.Join(lines, " | "), title, candidates[0].movie.Year)
	}
	matches := []radarrMovie{top.movie}
	m := matches[0]
	cat, label := categoryFor(m)
	root := p.chooseRoot(cat)
	if root == "" {
		return false, ""
	}
	// Nyilvántartás kérővel/csatornával/TMDB-vel: Jellyfin megjelenéskor
	// a figyelő jelez a kérőnek és teljesítettre állítja a listában.
	pin, _ := p.registerKellRequest(channel, requester, title, m.Year, m.TmdbID, m.Title)
	// Már Radarrban van?
	var existing []radarrMovie
	_, _ = p.arrReq("GET", p.arr.RadarrURL, fmt.Sprintf("/api/v3/movie?tmdbId=%d", m.TmdbID), p.arr.RadarrAPIKey, nil, &existing)
	if len(existing) > 0 {
		e := existing[0]
		if e.HasFile {
			return true, fmt.Sprintf("🎬 @%s '%s' (%d) már megvan a könyvtárban: %s PIN: %s", requester, displayKellTitle(m), m.Year, e.Path, pin)
		}
		return true, fmt.Sprintf("🎬 @%s '%s' (%d) már Radarrban van, keresés/letöltés folyamatban. Mappa: %s PIN: %s, Jellyfinben megjelenéskor jelzek.", requester, displayKellTitle(m), m.Year, e.RootFolderPath, pin)
	}
	profile := p.arr.ProfileID
	if profile == 0 {
		profile = 7
	}
	// Seerr kérés jóváhagyva, év/kategória mappa + magyar profil
	seerrBody := map[string]interface{}{"mediaType": "movie", "mediaId": m.TmdbID, "serverId": 0, "profileId": profile, "rootFolder": root}
	if _, err := p.arrReq("POST", p.arr.SeerrURL, "/api/v1/request", p.arr.SeerrAPIKey, seerrBody, nil); err != nil {
		log.Printf("[kell-auto] Seerr kérés hiba, közvetlen Radarr: %v", err)
		add := m.Raw
		add["qualityProfileId"] = profile
		add["rootFolderPath"] = root
		add["monitored"] = true
		add["minimumAvailability"] = "released"
		add["addOptions"] = map[string]interface{}{"searchForMovie": true}
		delete(add, "id")
		if _, err2 := p.arrReq("POST", p.arr.RadarrURL, "/api/v3/movie", p.arr.RadarrAPIKey, add, nil); err2 != nil {
			log.Printf("[kell-auto] Radarr add hiba: %v", err2)
			return false, ""
		}
	}
	// Ellenőrzés: Radarrba került-e, jó mappával; ha nem, javítás + keresés
	var movieID int
	for i := 0; i < 10; i++ {
		time.Sleep(2 * time.Second)
		var got []map[string]interface{}
		_, _ = p.arrReq("GET", p.arr.RadarrURL, fmt.Sprintf("/api/v3/movie?tmdbId=%d", m.TmdbID), p.arr.RadarrAPIKey, nil, &got)
		if len(got) > 0 {
			movieID = int(got[0]["id"].(float64))
			if got[0]["rootFolderPath"] != root {
				got[0]["rootFolderPath"] = root
				_, err := p.arrReq("PUT", p.arr.RadarrURL, fmt.Sprintf("/api/v3/movie/%d?moveFiles=false", movieID), p.arr.RadarrAPIKey, got[0], nil)
				if err != nil {
					log.Printf("[kell-auto] mappa javítás hiba: %v", err)
				}
			}
			break
		}
	}
	if movieID > 0 {
		_, _ = p.arrReq("POST", p.arr.RadarrURL, "/api/v3/command", p.arr.RadarrAPIKey, map[string]interface{}{"name": "MoviesSearch", "movieIds": []int{movieID}}, nil)
		go p.reportReleaseCheck(channel, requester, m, movieID, root)
	}
	return true, fmt.Sprintf("🎬 @%s Találat: '%s' (%d) — Film hozzáadva letöltéshez, Radarr/Prowlarr keres magyar, max 1080p, max 3GB változatot. Kategória: %s, mappa: %s PIN: %s, Jellyfinben megjelenéskor jelzek.", requester, displayKellTitle(m), m.Year, label, root, pin)
}

func (p *MoviePlugin) reportReleaseCheck(channel, requester string, m radarrMovie, movieID int, root string) {
	time.Sleep(60 * time.Second)
	type rel struct {
		Size              int64 `json:"size"`
		CustomFormatScore int   `json:"customFormatScore"`
		Approved          bool  `json:"approved"`
	}
	var rels []rel
	if _, err := p.arrReq("GET", p.arr.RadarrURL, fmt.Sprintf("/api/v3/release?movieId=%d", movieID), p.arr.RadarrAPIKey, nil, &rels); err != nil {
		return
	}
	good := 0
	for _, r := range rels {
		if r.CustomFormatScore >= 1000 && r.Size <= 3*1024*1024*1024 {
			good++
		}
	}
	var queue struct {
		Records []interface{} `json:"records"`
	}
	_, _ = p.arrReq("GET", p.arr.RadarrURL, "/api/v3/queue", p.arr.RadarrAPIKey, nil, &queue)
	if len(queue.Records) > 0 {
		p.bot.SendMessage(channel, fmt.Sprintf("⬇️ @%s '%s' (%d) letöltés elindult Transmissionben, cél: %s", requester, displayKellTitle(m), m.Year, root))
	} else if good > 0 {
		p.bot.SendMessage(channel, fmt.Sprintf("🎬 @%s '%s' (%d): %d magyar, max 3GB találat van, Radarr letölti a legjobbat. Mappa: %s", requester, displayKellTitle(m), m.Year, good, root))
	} else {
		p.bot.SendMessage(channel, fmt.Sprintf("⚠️ @%s '%s' (%d): egyelőre nincs magyar, max 3GB találat a 4 oldalon. Monitorozva marad, ha megjelenik, automatikusan letölti. Mappa: %s", requester, displayKellTitle(m), m.Year, root))
	}
}
