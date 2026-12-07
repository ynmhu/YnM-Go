// ==================================================
//  Szerzői jog © 2025 Markus (markus@ynm.hu)
// ==================================================

package ynm

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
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
		return p.getWeatherResponse(location)
	}
	return ""
}

func (p *WeatherPlugin) OnTick() []YnMIrC.Message {
	return []YnMIrC.Message{}
}

func (p *WeatherPlugin) getWeatherResponse(location string) string {
	apiKey := p.config.APIKey
	if apiKey == "" {
		return "⚠️ Nincs megadva Google API kulcs."
	}

	weather, err := getWeather(apiKey, location, p.config.Units, p.config.Language)
	if err != nil {
		return fmt.Sprintf("🌐 Hiba: %v", err)
	}

	if weather == nil {
		return fmt.Sprintf("🌫️ Nem található időjárás: %s", location)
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

	return fmt.Sprintf("🌦️ %s: %s, %.1f%s (érzet: %.1f%s), páratartalom: %d%%, szél: %.1f %s",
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

func (p *WeatherPlugin) replyWeather(channel, location string) {
	response := p.getWeatherResponse(location)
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

type geocodeResponse struct {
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

func geocodeLocation(apiKey, location string) (float64, float64, string, error) {
	endpoint := fmt.Sprintf("https://maps.googleapis.com/maps/api/geocode/json?address=%s&key=%s",
		url.QueryEscape(location), url.QueryEscape(apiKey))

	resp, err := http.Get(endpoint)
	if err != nil {
		return 0, 0, "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return 0, 0, "", fmt.Errorf("geocode HTTP %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return 0, 0, "", err
	}

	var geo geocodeResponse
	if err := json.Unmarshal(body, &geo); err != nil {
		return 0, 0, "", err
	}
	if len(geo.Results) == 0 {
		return 0, 0, "", fmt.Errorf("helyszín nem található: %s", location)
	}

	loc := geo.Results[0].Geometry.Location
	return loc.Lat, loc.Lng, geo.Results[0].FormattedAddress, nil
}

func getWeather(apiKey, location, units, lang string) (*googleWeatherResponse, error) {
	cache := loadCache()

	cacheKey := fmt.Sprintf("%s_%s_%s", strings.ToLower(location), units, lang)
	if entry, ok := cache[cacheKey]; ok && time.Since(entry.Timestamp) < cacheDuration {
		data := entry.Data
		return &data, nil
	}

	lat, lng, resolvedName, err := geocodeLocation(apiKey, location)
	if err != nil {
		return nil, err
	}

	unitSystem := "METRIC"
	if strings.EqualFold(units, "imperial") {
		unitSystem = "IMPERIAL"
	}

	if lang == "" {
		lang = "hu"
	}

	reqURL := fmt.Sprintf(
		"https://weather.googleapis.com/v1/currentConditions:lookup?key=%s&location.latitude=%.6f&location.longitude=%.6f&unitsSystem=%s&languageCode=%s",
		url.QueryEscape(apiKey), lat, lng, unitSystem, url.QueryEscape(lang),
	)

	resp, err := http.Get(reqURL)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("weather HTTP %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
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