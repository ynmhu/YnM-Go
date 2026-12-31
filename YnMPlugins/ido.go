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

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"git.ynm.hu/markus/YnM-Go/internal/httpx"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"git.ynm.hu/markus/YnM-Go/YnMConfig"
	"git.ynm.hu/markus/YnM-Go/YnMIrC"
)

const cacheDuration = time.Hour

var cacheFile = filepath.Join("data", "weather_cache.json")

type WeatherPlugin struct {
	bot    *YnMIrC.Client
	config YnMConfig.WeatherConfig
}

func NewWeatherPlugin(bot *YnMIrC.Client, cfg YnMConfig.WeatherConfig) *WeatherPlugin {
	return &WeatherPlugin{
		bot:    bot,
		config: cfg,
	}
}

func (p *WeatherPlugin) HandleMessage(msg YnMIrC.Message) string {
	if strings.HasPrefix(msg.Text, "!ido ") {
		location := strings.TrimSpace(strings.TrimPrefix(msg.Text, "!ido "))
		if location == "" {
			location = p.config.DefaultLocation
		}
		return p.getWeatherResponse(location, ynmLang(ynmMsgNick(msg)))
	}
	return ""
}

func (p *WeatherPlugin) OnTick() []YnMIrC.Message {
	return []YnMIrC.Message{}
}

func (p *WeatherPlugin) getWeatherResponse(location, lang string) string {
	apiKey := strings.TrimSpace(p.config.APIKey)
	if apiKey == "" {
		return ynmPickLang(lang, "⚠️ Nincs megadva Google API kulcs.", "⚠️ Nu este setată cheia API Google.", "⚠️ No Google API key is set.", "⚠️ Ключ Google API не задан.", "⚠️ Kein Google-API-Schlüssel gesetzt.")
	}

	weatherLang := lang
	if weatherLang == "" {
		weatherLang = p.config.Language
	}
	weather, err := getWeather(apiKey, location, p.config.Units, weatherLang)
	if err != nil {
		return fmt.Sprintf(ynmPickLang(lang, "🌐 Hiba: %v", "🌐 Eroare: %v", "🌐 Error: %v", "🌐 Ошибка: %v", "🌐 Fehler: %v"), err)
	}

	if weather == nil {
		return fmt.Sprintf(ynmPickLang(lang, "🌫️ Nem található időjárás: %s", "🌫️ Nu s-a găsit vremea pentru: %s", "🌫️ Weather not found for: %s", "🌫️ Погода не найдена для: %s", "🌫️ Wetter nicht gefunden für: %s"), location)
	}

	tempUnit := "°C"
	windUnit := "km/h"
	if strings.EqualFold(p.config.Units, "imperial") {
		tempUnit = "°F"
		windUnit = "mph"
	}

	desc := weather.WeatherCondition.Description.Text
	if desc == "" {
		desc = weather.WeatherCondition.Type
	}

	return fmt.Sprintf(ynmPickLang(lang, "🌦️ %s: %s, %.1f%s (érzet: %.1f%s), páratartalom: %d%%, szél: %.1f %s", "🌦️ %s: %s, %.1f%s (resimțit: %.1f%s), umiditate: %d%%, vânt: %.1f %s", "🌦️ %s: %s, %.1f%s (feels like: %.1f%s), humidity: %d%%, wind: %.1f %s", "🌦️ %s: %s, %.1f%s (ощущается как: %.1f%s), влажность: %d%%, ветер: %.1f %s", "🌦️ %s: %s, %.1f%s (gefühlt: %.1f%s), Luftfeuchtigkeit: %d%%, Wind: %.1f %s"),
		weather.ResolvedName,
		desc,
		weather.Temperature.Degrees,
		tempUnit,
		weather.FeelsLikeTemperature.Degrees,
		tempUnit,
		weather.RelativeHumidity,
		weather.Wind.Speed.Value,
		windUnit,
	)
}

func (p *WeatherPlugin) replyWeather(channel, location, lang string) {
	response := p.getWeatherResponse(location, lang)
	if response != "" {
		p.bot.SendMessage(channel, response)
	}
}

type googleWeatherResponse struct {
	ResolvedName     string `json:"-"`
	WeatherCondition struct {
		Type        string `json:"type"`
		Description struct {
			Text string `json:"text"`
		} `json:"description"`
	} `json:"weatherCondition"`
	Temperature struct {
		Degrees float64 `json:"degrees"`
	} `json:"temperature"`
	FeelsLikeTemperature struct {
		Degrees float64 `json:"degrees"`
	} `json:"feelsLikeTemperature"`
	RelativeHumidity int `json:"relativeHumidity"`
	Wind             struct {
		Speed struct {
			Value float64 `json:"value"`
		} `json:"speed"`
	} `json:"wind"`
}

type googleGeocodeResponse struct {
	Status  string `json:"status"`
	Results []struct {
		FormattedAddress string `json:"formatted_address"`
		Geometry         struct {
			Location struct {
				Lat float64 `json:"lat"`
				Lng float64 `json:"lng"`
			} `json:"location"`
		} `json:"geometry"`
	} `json:"results"`
}

type openMeteoGeoResponse struct {
	Results []struct {
		Name      string  `json:"name"`
		Country   string  `json:"country"`
		Latitude  float64 `json:"latitude"`
		Longitude float64 `json:"longitude"`
	} `json:"results"`
}

func geocodeWithGoogle(apiKey, query, lang string) (float64, float64, string, error) {
	endpoint := fmt.Sprintf(
		"https://maps.googleapis.com/maps/api/geocode/json?address=%s&language=%s&key=%s",
		url.QueryEscape(query), url.QueryEscape(lang), url.QueryEscape(apiKey),
	)

	resp, err := httpx.Get(endpoint)
	if err != nil {
		return 0, 0, "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return 0, 0, "", fmt.Errorf("google geocode HTTP %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return 0, 0, "", err
	}

	var geo googleGeocodeResponse
	if err := json.Unmarshal(body, &geo); err != nil {
		return 0, 0, "", err
	}

	if geo.Status != "OK" || len(geo.Results) == 0 {
		return 0, 0, "", fmt.Errorf("google geocode status: %s", geo.Status)
	}

	loc := geo.Results[0].Geometry.Location
	return loc.Lat, loc.Lng, geo.Results[0].FormattedAddress, nil
}

func geocodeWithOpenMeteo(query, lang string) (float64, float64, string, error) {
	endpoint := fmt.Sprintf(
		"https://geocoding-api.open-meteo.com/v1/search?name=%s&count=1&language=%s&format=json",
		url.QueryEscape(query), url.QueryEscape(lang),
	)

	resp, err := httpx.Get(endpoint)
	if err != nil {
		return 0, 0, "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return 0, 0, "", fmt.Errorf("open-meteo geocode HTTP %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return 0, 0, "", err
	}

	var geo openMeteoGeoResponse
	if err := json.Unmarshal(body, &geo); err != nil {
		return 0, 0, "", err
	}

	if len(geo.Results) == 0 {
		return 0, 0, "", fmt.Errorf(ynmPickLang(lang, "helyszín nem található: %s", "locația nu a fost găsită: %s", "location not found: %s", "местоположение не найдено: %s", "Ort nicht gefunden: %s"), query)
	}

	r := geo.Results[0]
	label := r.Name
	if r.Country != "" {
		label = fmt.Sprintf("%s, %s", r.Name, r.Country)
	}
	return r.Latitude, r.Longitude, label, nil
}

func resolveCoordinates(apiKey, location, lang string) (float64, float64, string, error) {
	if lang == "" {
		lang = "hu"
	}

	// Első próbálkozás: Google Geocoding API
	lat, lng, name, err := geocodeWithGoogle(apiKey, location, lang)
	if err == nil {
		return lat, lng, name, nil
	}

	// Kötőjel nélküli próbálkozás Google Geocoding API-val
	cleaned := strings.TrimSpace(strings.ReplaceAll(location, "-", " "))
	if cleaned != "" && cleaned != location {
		if lat, lng, name, err := geocodeWithGoogle(apiKey, cleaned, lang); err == nil {
			return lat, lng, name, nil
		}
	}

	// Dinamikus fallback bármilyen helyszínre Google Geocoding hiba/üres válasz esetén
	if lat, lng, name, err := geocodeWithOpenMeteo(cleaned, lang); err == nil {
		return lat, lng, name, nil
	}

	return 0, 0, "", fmt.Errorf(ynmPickLang(lang, "helyszín nem található: %s", "locația nu a fost găsită: %s", "location not found: %s", "местоположение не найдено: %s", "Ort nicht gefunden: %s"), location)
}

type googleAPIError struct {
	Error struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
		Status  string `json:"status"`
	} `json:"error"`
}

func getWeather(apiKey, location, units, lang string) (*googleWeatherResponse, error) {
	cache := loadCache()

	cleanLang := strings.TrimSpace(lang)
	if cleanLang == "" {
		cleanLang = "hu"
	}

	unitSystem := "METRIC"
	if strings.EqualFold(strings.TrimSpace(units), "imperial") {
		unitSystem = "IMPERIAL"
	}

	cacheKey := fmt.Sprintf("%s_%s_%s", strings.ToLower(strings.TrimSpace(location)), unitSystem, strings.ToLower(cleanLang))
	if entry, ok := cache[cacheKey]; ok && time.Since(entry.Timestamp) < cacheDuration {
		data := entry.Data
		return &data, nil
	}

	lat, lng, resolvedName, err := resolveCoordinates(apiKey, location, cleanLang)
	if err != nil {
		return nil, err
	}

	reqURL := fmt.Sprintf(
		"https://weather.googleapis.com/v1/currentConditions:lookup?key=%s&location.latitude=%.6f&location.longitude=%.6f&unitsSystem=%s&languageCode=%s",
		url.QueryEscape(apiKey), lat, lng, unitSystem, url.QueryEscape(cleanLang),
	)

	resp, err := httpx.Get(reqURL)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	if resp.StatusCode != http.StatusOK {
		var apiErr googleAPIError
		if json.Unmarshal(body, &apiErr) == nil && apiErr.Error.Message != "" {
			return nil, fmt.Errorf("weather HTTP %d: %s", resp.StatusCode, apiErr.Error.Message)
		}
		return nil, fmt.Errorf("weather HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	var data googleWeatherResponse
	if err := json.Unmarshal(body, &data); err != nil {
		return nil, err
	}
	data.ResolvedName = resolvedName

	cache[cacheKey] = cacheEntry{Data: data, Timestamp: time.Now()}
	saveCache(cache)

	return &data, nil
}

type cacheEntry struct {
	Data      googleWeatherResponse `json:"data"`
	Timestamp time.Time             `json:"timestamp"`
}

func loadCache() map[string]cacheEntry {
	data := make(map[string]cacheEntry)
	file, err := os.ReadFile(cacheFile)
	if err == nil {
		_ = json.Unmarshal(file, &data)
	}
	return data
}

func saveCache(cache map[string]cacheEntry) {
	data, _ := json.MarshalIndent(cache, "", "  ")
	_ = os.MkdirAll(filepath.Dir(cacheFile), 0755)
	_ = os.WriteFile(cacheFile, data, 0644)
}
