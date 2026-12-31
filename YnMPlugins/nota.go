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

// !nota – Legszebb Nóták keresés IRC-ről.
// Adatforrás: https://legszebbnotak.hu/sitemap.xml (csak olvasás,
// Zsolt oldalán semmit nem módosítunk), 6 órás cache-sel.
// A dal címe a slugból képződik, a link a /dal/<slug>.html oldal.
// Keresés ékezetfüggetlen, minden keresőszónak szerepelnie kell.

import (
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	owner "git.ynm.hu/markus/YnM-Go/YnMAdmin"
	"git.ynm.hu/markus/YnM-Go/YnMIrC"
)

type notaSong struct {
	Title string
	URL   string
	Slug  string
}

type NotaPlugin struct {
	bot     *YnMIrC.Client
	admin   *owner.YnmAdminPlugin
	client  *http.Client
	limiter *ynmRateLimiter

	mu       sync.Mutex
	songs    []notaSong
	loadedAt time.Time
}

func NewNotaPlugin(bot *YnMIrC.Client, admin *owner.YnmAdminPlugin) *NotaPlugin {
	return &NotaPlugin{
		bot: bot, admin: admin,
		client:  &http.Client{Timeout: 20 * time.Second},
		limiter: newYnmRateLimiter(3 * time.Second),
	}
}

func (p *NotaPlugin) Name() string             { return "Nota" }
func (p *NotaPlugin) OnTick() []YnMIrC.Message { return nil }
func (p *NotaPlugin) Start()                   {}
func (p *NotaPlugin) Stop()                    {}

// parseNotaSitemap a sitemap.xml dal URL-jeiből dal-listát készít.
func parseNotaSitemap(data []byte) ([]notaSong, error) {
	var sm struct {
		URLs []struct {
			Loc string `xml:"loc"`
		} `xml:"url"`
	}
	if err := xml.Unmarshal(data, &sm); err != nil {
		return nil, err
	}
	var songs []notaSong
	for _, u := range sm.URLs {
		loc := strings.TrimSpace(u.Loc)
		idx := strings.Index(loc, "/dal/")
		if idx < 0 || !strings.HasSuffix(loc, ".html") {
			continue
		}
		slug := strings.TrimSuffix(loc[idx+len("/dal/"):], ".html")
		if slug == "" {
			continue
		}
		title := strings.ReplaceAll(slug, "-", " ")
		if title != "" {
			title = strings.ToUpper(title[:1]) + title[1:]
		}
		songs = append(songs, notaSong{Title: title, URL: loc, Slug: slug})
	}
	return songs, nil
}

// searchNota ékezetfüggetlen keresés: minden keresőszó szerepeljen.
func searchNota(songs []notaSong, query string, limit int) []notaSong {
	words := strings.Fields(foldHU(query))
	if len(words) == 0 {
		return nil
	}
	type scored struct {
		song  notaSong
		score int
	}
	var matches []scored
	for _, song := range songs {
		haystack := foldHU(song.Title + " " + strings.ReplaceAll(song.Slug, "-", " "))
		ok := true
		score := 0
		for _, w := range words {
			if !strings.Contains(haystack, w) {
				ok = false
				break
			}
			if strings.HasPrefix(haystack, w) {
				score += 2
			} else {
				score++
			}
		}
		if ok {
			matches = append(matches, scored{song, score})
		}
	}
	sort.SliceStable(matches, func(i, j int) bool {
		if matches[i].score != matches[j].score {
			return matches[i].score > matches[j].score
		}
		return len(matches[i].song.Title) < len(matches[j].song.Title)
	})
	var out []notaSong
	for _, m := range matches {
		out = append(out, m.song)
		if len(out) >= limit {
			break
		}
	}
	return out
}

type notaIndexNode struct {
	Name    string          `json:"name"`
	Path    string          `json:"path"`
	Files   []notaIndexFile `json:"files"`
	Folders []notaIndexNode `json:"folders"`
}

type notaIndexFile struct {
	Title string `json:"title"`
	Path  string `json:"path"`
}

// parseNotaIndex az /ynm/mp3.json fa szerkezetéből címeket gyűjt,
// és a sitemap slugokhoz párosítva szebb címet ad a daloknak.
func applyNotaTitles(songs []notaSong, indexData []byte) []notaSong {
	var root notaIndexNode
	if err := json.Unmarshal(indexData, &root); err != nil {
		return songs
	}
	type entry struct{ title, folded string }
	var entries []entry
	var walk func(node notaIndexNode, artist string)
	walk = func(node notaIndexNode, artist string) {
		if node.Name != "" && node.Name != "mp3" && node.Name != "Eloadok" && artist == "" {
			// Az Eloadok alatti első mappa az előadó neve, ha a path így néz ki.
			if strings.HasPrefix(node.Path, "Eloadok/") && strings.Count(node.Path, "/") == 1 {
				artist = node.Name
			}
		}
		for _, f := range node.Files {
			title := f.Title
			if artist != "" {
				title = artist + " – " + f.Title
			}
			entries = append(entries, entry{title, foldHU(title)})
		}
		for _, sub := range node.Folders {
			walk(sub, artist)
		}
	}
	walk(root, "")
	byFolded := make(map[string]string, len(entries))
	for _, e := range entries {
		byFolded[e.folded] = e.title
	}
	for i, song := range songs {
		slugWords := foldHU(strings.ReplaceAll(song.Slug, "-", " "))
		if title, ok := byFolded[slugWords]; ok {
			songs[i].Title = title
		}
	}
	return songs
}

func (p *NotaPlugin) loadSongs() ([]notaSong, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.songs) > 0 && time.Since(p.loadedAt) < 6*time.Hour {
		return p.songs, nil
	}
	resp, err := p.client.Get("https://legszebbnotak.hu/sitemap.xml")
	if err != nil {
		if len(p.songs) > 0 {
			return p.songs, nil
		}
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		if len(p.songs) > 0 {
			return p.songs, nil
		}
		return nil, fmt.Errorf("sitemap HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	songs, err := parseNotaSitemap(data)
	if err != nil || len(songs) == 0 {
		if len(p.songs) > 0 {
			return p.songs, nil
		}
		return nil, fmt.Errorf("dalindex nem olvasható")
	}
	// Szebb címek az mp3.json indexből, ha elérhető (hiba esetén marad a slug cím).
	if resp2, err := p.client.Get("https://legszebbnotak.hu/ynm/mp3.json"); err == nil {
		if resp2.StatusCode == http.StatusOK {
			if indexData, err := io.ReadAll(io.LimitReader(resp2.Body, 8<<20)); err == nil {
				songs = applyNotaTitles(songs, indexData)
			}
		}
		resp2.Body.Close()
	}
	p.songs = songs
	p.loadedAt = time.Now()
	return songs, nil
}

func (p *NotaPlugin) HandleMessage(msg YnMIrC.Message) string {
	cmd, args, ok := parseBotCommand(msg.Text, ynmCmdPrefix(p.admin, msg))
	if !ok || cmd != "nota" {
		return ""
	}
	query := strings.TrimSpace(args)
	if query == "" {
		return ynmPick(ynmMsgNick(msg), "🎵 Használat: !nota keresőszó (pl. !nota akácos út)", "🎵 Utilizare: !nota cuvânt de căutare (ex. !nota akácos út)", "🎵 Usage: !nota search term (e.g. !nota akácos út)", "🎵 Использование: !nota поисковое слово (напр. !nota akácos út)", "🎵 Verwendung: !nota Suchbegriff (z. B. !nota akácos út)")
	}
	nick := msg.Nick
	if nick == "" {
		nick = strings.Split(msg.Sender, "!")[0]
	}
	if !p.limiter.allow(strings.ToLower(nick)) {
		return ynmPick(nick, "🎵 Lassabban, pár másodperc múlva próbáld újra.", "🎵 Mai încet, încearcă din nou peste câteva secunde.", "🎵 Slow down, try again in a few seconds.", "🎵 Помедленнее, попробуйте снова через несколько секунд.", "🎵 Langsam, versuche es in ein paar Sekunden erneut.")
	}
	songs, err := p.loadSongs()
	if err != nil {
		return ynmPick(nick, "🎵 Dalindex nem elérhető, próbáld később.", "🎵 Indexul de cântece nu este disponibil, încearcă mai târziu.", "🎵 Song index unavailable, try later.", "🎵 Индекс песен недоступен, попробуйте позже.", "🎵 Song-Index nicht verfügbar, versuche es später.")
	}
	results := searchNota(songs, query, 5)
	if len(results) == 0 {
		return fmt.Sprintf(ynmPick(nick, "🎵 Nincs találat erre: %s (%d dal között kerestem)", "🎵 Niciun rezultat pentru: %s (am căutat printre %d cântece)", "🎵 No match for: %s (searched %d songs)", "🎵 Нет совпадений для: %s (искал среди %d песен)", "🎵 Keine Übereinstimmung für: %s (%d Songs durchsucht)"), query, len(songs))
	}
	lines := []string{fmt.Sprintf(ynmPick(nick, "🎵 Találatok (%d dal között):", "🎵 Rezultate (printre %d cântece):", "🎵 Results (among %d songs):", "🎵 Результаты (среди %d песен):", "🎵 Ergebnisse (unter %d Songs):"), len(songs))}
	for _, song := range results {
		lines = append(lines, fmt.Sprintf("🎶 %s — %s", song.Title, song.URL))
	}
	return replyLines(p.bot, msg, lines)
}
