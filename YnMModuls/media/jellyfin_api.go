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
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// JellyfinClient a Jellyfin HTTP API közös kliense a media modulokhoz.
// Korábban a modulok közvetlenül a Jellyfin SQLite adatbázisát (BaseItems,
// ActivityLogs táblák) olvasták; ez azóta nem működik, hogy a bot és a
// Jellyfin külön konténerben fut. Az API-hoz csak a szerver címe és egy
// API token kell (config: jellyfin_url / jellyfin_token).
//
// Az auth fejléc formátuma ugyanaz, mint amit a media_aktiv.go már használ:
// Authorization: MediaBrowser Token="<token>"
type JellyfinClient struct {
	baseURL string
	token   string
	http    *http.Client
}

// NewJellyfinClient létrehoz egy klienst. Ha az url vagy a token üres,
// a kliens minden hívásra hibát ad vissza (a modulok ezt lekezelik,
// a bot többi része tovább fut).
func NewJellyfinClient(baseURL, token string) *JellyfinClient {
	return &JellyfinClient{
		baseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		token:   strings.TrimSpace(token),
		http:    &http.Client{Timeout: 15 * time.Second},
	}
}

// Configured jelzi, hogy van-e használható cím + token.
func (c *JellyfinClient) Configured() bool {
	return c != nil && c.baseURL != "" && c.token != ""
}

func (c *JellyfinClient) get(path string, query url.Values, out interface{}) error {
	if !c.Configured() {
		return fmt.Errorf("jellyfin_url vagy jellyfin_token nincs beállítva a configban")
	}
	u := c.baseURL + path
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	req, err := http.NewRequest(http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", fmt.Sprintf(`MediaBrowser Token="%s"`, c.token))
	req.Header.Set("Accept", "application/json")

	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("jellyfin API hiba: %s - %s", resp.Status, strings.TrimSpace(string(body)))
	}
	return json.Unmarshal(body, out)
}

// JellyfinItem egy Jellyfin elem (film, sorozat, epizód) az API válaszából.
// Mezőmegfeleltetés a régi BaseItems táblához:
//
//	Name           <- Name
//	SortName       <- CleanName (az API-ban nincs CleanName, a SortName a
//	                  legközelebbi megfelelője)
//	OriginalTitle  <- OriginalTitle
//	Overview       <- Overview
//	Genres         <- Genres (az adatbázisban szöveg volt, az API listát ad)
//	RunTimeTicks   <- RunTimeTicks
//	ProductionYear <- ProductionYear
//	DateCreated    <- DateCreated (API: RFC3339, pl. 2026-12-27T10:00:00Z)
//	Path           <- Path (csak Fields=Path kéréssel jön)
//	Type           <- Type, de API formában: "Movie" / "Series" / "Episode"
//	                  (adatbázisban teljes .NET típusnév volt)
//	SeriesName     <- a SeriesId alapján joinolt sorozat neve; az API
//	                  epizódoknál közvetlenül adja
type JellyfinItem struct {
	ID             string            `json:"Id"`
	Name           string            `json:"Name"`
	SortName       string            `json:"SortName"`
	OriginalTitle  string            `json:"OriginalTitle"`
	Overview       string            `json:"Overview"`
	Genres         []string          `json:"Genres"`
	RunTimeTicks   int64             `json:"RunTimeTicks"`
	ProductionYear int               `json:"ProductionYear"`
	DateCreated    string            `json:"DateCreated"`
	Path           string            `json:"Path"`
	Type           string            `json:"Type"`
	SeriesName     string            `json:"SeriesName"`
	SeriesID       string            `json:"SeriesId"`
	ProviderIds    map[string]string `json:"ProviderIds"`
}

type jellyfinItemsResponse struct {
	Items            []JellyfinItem `json:"Items"`
	TotalRecordCount int            `json:"TotalRecordCount"`
}

// itemFields azok a mezők, amiket minden lekérdezésnél elkérünk, hogy a
// régi SQL SELECT oszlopai meglegyenek.
const itemFields = "Overview,Genres,Path,DateCreated,OriginalTitle,SortName,ProviderIds"

// queryItems a közös /Items lekérdezés.
func (c *JellyfinClient) queryItems(query url.Values) ([]JellyfinItem, error) {
	query.Set("Recursive", "true")
	query.Set("Fields", itemFields)
	var resp jellyfinItemsResponse
	if err := c.get("/Items", query, &resp); err != nil {
		return nil, err
	}
	return resp.Items, nil
}

// RefreshLibrary Jellyfin könyvtárfrissítést kér (Radarr import után).
func (c *JellyfinClient) RefreshLibrary() error {
	if !c.Configured() {
		return fmt.Errorf("jellyfin_url vagy jellyfin_token nincs beállítva a configban")
	}
	req, err := http.NewRequest(http.MethodPost, c.baseURL+"/Library/Refresh", nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", fmt.Sprintf(`MediaBrowser Token="%s"`, c.token))
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("jellyfin refresh hiba: %s - %s", resp.Status, strings.TrimSpace(string(body)))
	}
	return nil
}

// LatestItems a legújabb elemek DateCreated szerint csökkenő sorrendben.
// Régi SQL: SELECT ... FROM BaseItems WHERE Type IN (...) ORDER BY DateCreated DESC LIMIT n
func (c *JellyfinClient) LatestItems(limit int, itemTypes ...string) ([]JellyfinItem, error) {
	q := url.Values{}
	q.Set("SortBy", "DateCreated")
	q.Set("SortOrder", "Descending")
	q.Set("Limit", strconv.Itoa(limit))
	if len(itemTypes) > 0 {
		q.Set("IncludeItemTypes", strings.Join(itemTypes, ","))
	}
	return c.queryItems(q)
}

// SearchItems keresés cím alapján (név és eredeti cím).
// Régi SQL: a teljes BaseItems tábla beolvasása és kézi egyeztetés;
// az API SearchTerm paramétere szűkít, a pontos/részleges egyeztetést
// továbbra is a hívó modul végzi a kapott találatokon.
func (c *JellyfinClient) SearchItems(term string, limit int, itemTypes ...string) ([]JellyfinItem, error) {
	q := url.Values{}
	q.Set("SearchTerm", term)
	q.Set("Limit", strconv.Itoa(limit))
	if len(itemTypes) > 0 {
		q.Set("IncludeItemTypes", strings.Join(itemTypes, ","))
	}
	return c.queryItems(q)
}

// RandomItem egy véletlen elem a megadott típusok közül.
// Régi SQL: az összes film beolvasása és rand.Intn választás;
// az API SortBy=Random rendezése ugyanezt adja egy elemre.
func (c *JellyfinClient) RandomItem(itemTypes ...string) (*JellyfinItem, error) {
	q := url.Values{}
	q.Set("SortBy", "Random")
	q.Set("Limit", "1")
	if len(itemTypes) > 0 {
		q.Set("IncludeItemTypes", strings.Join(itemTypes, ","))
	}
	items, err := c.queryItems(q)
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, nil
	}
	return &items[0], nil
}

// ItemByID egy elem részletei azonosító alapján.
func (c *JellyfinClient) ItemByID(id string) (*JellyfinItem, error) {
	var item JellyfinItem
	if err := c.get("/Items/"+url.PathEscape(id), url.Values{"Fields": {itemFields}}, &item); err != nil {
		return nil, err
	}
	return &item, nil
}

// JellyfinActivityEntry egy bejegyzés a Jellyfin aktivitásnaplójából.
// Mezőmegfeleltetés a régi ActivityLogs táblához:
//
//	ID            <- Id
//	Name          <- Name
//	ShortOverview <- ShortOverview
//	Date          <- DateCreated (az API-ban "Date" a mező neve, RFC3339)
type JellyfinActivityEntry struct {
	ID            int    `json:"Id"`
	Name          string `json:"Name"`
	ShortOverview string `json:"ShortOverview"`
	Date          string `json:"Date"`
	Type          string `json:"Type"`
}

type jellyfinActivityResponse struct {
	Items            []JellyfinActivityEntry `json:"Items"`
	TotalRecordCount int                     `json:"TotalRecordCount"`
}

// LatestActivity a legutóbbi aktivitásnapló-bejegyzés.
// Régi SQL: SELECT Id, Name, ShortOverview, DateCreated FROM ActivityLogs ORDER BY Id DESC LIMIT 1
// Az API a legújabbat adja először.
func (c *JellyfinClient) LatestActivity() (*JellyfinActivityEntry, error) {
	q := url.Values{}
	q.Set("startIndex", "0")
	q.Set("limit", "1")
	var resp jellyfinActivityResponse
	if err := c.get("/System/ActivityLog/Entries", q, &resp); err != nil {
		return nil, err
	}
	if len(resp.Items) == 0 {
		return nil, nil
	}
	return &resp.Items[0], nil
}

// legacyTypeName az API rövid típusnevét ("Movie") a régi adatbázisbeli
// teljes .NET típusnévre képezi, hogy a meglévő összehasonlítások és
// üzenetformátumok változatlanul működjenek.
func legacyTypeName(apiType string) string {
	switch apiType {
	case "Movie":
		return "MediaBrowser.Controller.Entities.Movies.Movie"
	case "Series":
		return "MediaBrowser.Controller.Entities.TV.Series"
	case "Episode":
		return "MediaBrowser.Controller.Entities.TV.Episode"
	default:
		return apiType
	}
}
