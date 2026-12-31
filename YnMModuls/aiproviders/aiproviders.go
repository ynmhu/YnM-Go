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

// Package aiproviders holds the owner-configured AI providers behind
// the !Muse / !Claude / !Deepseek / !Gpt / !Gemini commands.
//
// PRIVACY: API keys live only in the private config file
// (YnMConfig/ai-providers.yaml, mode 0600, gitignored). They are never
// committed, never logged and never returned by the panel API — the
// panel only sees whether a key is set, masked. Only
// YnMConfig/example-ai-providers.yaml (placeholders) is in the repo.
// Every installer sets their OWN keys in the panel (owner only).
package aiproviders

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"gopkg.in/yaml.v3"
)

// Provider is one AI backend the owner can configure in the panel.
type Provider struct {
	Enabled bool   `yaml:"enabled" json:"enabled"`
	APIKey  string `yaml:"api_key,omitempty" json:"-"`
	Model   string `yaml:"model" json:"model"`
	// BaseURL is the full chat endpoint URL (OpenAI-compatible
	// /chat/completions, or Anthropic /v1/messages for Claude).
	BaseURL string `yaml:"base_url" json:"base_url"`
}

// Config is the private ai-providers.yaml content.
type Config struct {
	Providers map[string]*Provider `yaml:"providers"`
}

// Definition describes a known provider command.
type Definition struct {
	ID           string // config key / command name, lower case
	Label        string // display name
	Command      string // e.g. !Claude
	DefaultModel string
	DefaultURL   string
	Note         string
}

// Definitions in panel display order.
var Definitions = []Definition{
	{ID: "muse", Label: "Muse", Command: "!Muse",
		DefaultModel: "",
		DefaultURL:   "https://openrouter.ai/api/v1/chat/completions",
		Note:         "A Muse-nak nincs hivatalos publikus API-kulcsa: saját OpenAI-kompatibilis endpointot és modellt állíts be (pl. OpenRouter)."},
	{ID: "claude", Label: "Claude (Anthropic)", Command: "!Claude",
		DefaultModel: "claude-sonnet-4-5",
		DefaultURL:   "https://api.anthropic.com/v1/messages",
		Note:         "Anthropic API kulcs: console.anthropic.com"},
	{ID: "deepseek", Label: "DeepSeek", Command: "!Deepseek",
		DefaultModel: "deepseek-chat",
		DefaultURL:   "https://api.deepseek.com/chat/completions",
		Note:         "DeepSeek API kulcs: platform.deepseek.com"},
	{ID: "gpt", Label: "GPT (OpenAI)", Command: "!Gpt",
		DefaultModel: "gpt-4o-mini",
		DefaultURL:   "https://api.openai.com/v1/chat/completions",
		Note:         "OpenAI API kulcs: platform.openai.com"},
	{ID: "gemini", Label: "Gemini (Google)", Command: "!Gemini",
		DefaultModel: "gemini-2.0-flash",
		DefaultURL:   "https://generativelanguage.googleapis.com/v1beta/openai/chat/completions",
		Note:         "Google AI Studio kulcs: aistudio.google.com"},
}

// IsCommand reports whether name (lower case, no prefix) is an AI
// provider command.
func IsCommand(name string) bool {
	for _, d := range Definitions {
		if d.ID == name {
			return true
		}
	}
	return false
}

func definition(id string) (Definition, bool) {
	for _, d := range Definitions {
		if d.ID == id {
			return d, true
		}
	}
	return Definition{}, false
}

// ConfigPath resolves the private config location.
func ConfigPath() string {
	if p := os.Getenv("YNM_AI_PROVIDERS_CONFIG"); p != "" {
		return p
	}
	return filepath.Join("YnMConfig", "ai-providers.yaml")
}

var mu sync.Mutex

// Load reads the private config, filling defaults for missing
// providers/fields. A missing file is not an error: every provider
// is simply unconfigured until the owner saves keys in the panel.
// A config file readable by group/other is refused (keys inside).
func Load() (*Config, error) {
	cfg := &Config{Providers: map[string]*Provider{}}
	data, err := os.ReadFile(ConfigPath())
	if err != nil {
		if os.IsNotExist(err) {
			cfg.fillDefaults()
			return cfg, nil
		}
		return nil, err
	}
	if info, serr := os.Stat(ConfigPath()); serr == nil && info.Mode().Perm()&0o077 != 0 {
		return nil, fmt.Errorf("ai-providers config joga túl laza (%o), 0600 kell", info.Mode().Perm())
	}
	if err := yaml.Unmarshal(data, cfg); err != nil {
		return nil, fmt.Errorf("ai-providers config parse: %w", err)
	}
	if cfg.Providers == nil {
		cfg.Providers = map[string]*Provider{}
	}
	cfg.fillDefaults()
	return cfg, nil
}

func (c *Config) fillDefaults() {
	for _, d := range Definitions {
		p := c.Providers[d.ID]
		if p == nil {
			p = &Provider{}
			c.Providers[d.ID] = p
		}
		if p.Model == "" {
			p.Model = d.DefaultModel
		}
		if p.BaseURL == "" {
			p.BaseURL = d.DefaultURL
		}
	}
	// Drop unknown providers so a hand-edited file cannot smuggle
	// extra endpoints into the panel view.
	for id := range c.Providers {
		if _, ok := definition(id); !ok {
			delete(c.Providers, id)
		}
	}
}

// Save writes the config atomically with mode 0600.
func (c *Config) Save() error {
	mu.Lock()
	defer mu.Unlock()
	c.fillDefaults()
	data, err := yaml.Marshal(c)
	if err != nil {
		return err
	}
	header := "# YnM-Go AI providerek — PRIVÁT, saját API kulcsok. Ne commitold!\n" +
		"# Panel: YnM-Go panel -> AI providerek (csak owner). Fájljog: 0600.\n"
	path := ConfigPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append([]byte(header), data...), 0o600); err != nil {
		return err
	}
	if err := os.Chmod(tmp, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// MaskedKey shows only that a key exists, never the key itself.
func MaskedKey(key string) string {
	if strings.TrimSpace(key) == "" {
		return ""
	}
	return "••••••••"
}

// View is the panel/API representation: keys masked, never raw.
type View struct {
	ID        string `json:"id"`
	Label     string `json:"label"`
	Command   string `json:"command"`
	Note      string `json:"note"`
	Enabled   bool   `json:"enabled"`
	Model     string `json:"model"`
	BaseURL   string `json:"base_url"`
	KeySet    bool   `json:"key_set"`
	KeyMasked string `json:"key_masked"`
}

// Views returns every provider in display order, keys masked.
func (c *Config) Views() []View {
	out := make([]View, 0, len(Definitions))
	for _, d := range Definitions {
		p := c.Providers[d.ID]
		out = append(out, View{
			ID: d.ID, Label: d.Label, Command: d.Command, Note: d.Note,
			Enabled: p.Enabled, Model: p.Model, BaseURL: p.BaseURL,
			KeySet: strings.TrimSpace(p.APIKey) != "", KeyMasked: MaskedKey(p.APIKey),
		})
	}
	return out
}

// Update is one provider change from the panel. APIKey empty means
// "keep the saved key"; ClearKey removes it.
type Update struct {
	ID       string `json:"id"`
	Enabled  bool   `json:"enabled"`
	Model    string `json:"model"`
	BaseURL  string `json:"base_url"`
	APIKey   string `json:"api_key"`
	ClearKey bool   `json:"clear_key"`
}

// Apply validates and applies panel updates, then saves (0600).
func Apply(updates []Update) (*Config, error) {
	cfg, err := Load()
	if err != nil {
		return nil, err
	}
	for _, u := range updates {
		d, ok := definition(strings.ToLower(strings.TrimSpace(u.ID)))
		if !ok {
			return nil, fmt.Errorf("ismeretlen provider: %q", u.ID)
		}
		p := cfg.Providers[d.ID]
		p.Enabled = u.Enabled
		if m := strings.TrimSpace(u.Model); m != "" {
			p.Model = m
		}
		if raw := strings.TrimSpace(u.BaseURL); raw != "" {
			parsed, perr := url.Parse(raw)
			if perr != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Host == "" {
				return nil, fmt.Errorf("%s: érvénytelen base_url", d.Label)
			}
			p.BaseURL = raw
		}
		if u.ClearKey {
			p.APIKey = ""
		} else if k := strings.TrimSpace(u.APIKey); k != "" {
			p.APIKey = k
		}
	}
	if err := cfg.Save(); err != nil {
		return nil, err
	}
	return cfg, nil
}

// Ask sends one question to a provider and returns the answer text.
// The config is re-read on every call, so panel changes apply
// immediately without a bot restart.
func Ask(id, prompt string) (string, error) {
	d, ok := definition(strings.ToLower(strings.TrimSpace(id)))
	if !ok {
		return "", fmt.Errorf("ismeretlen AI provider: %s", id)
	}
	cfg, err := Load()
	if err != nil {
		return "", err
	}
	p := cfg.Providers[d.ID]
	if !p.Enabled {
		return "", fmt.Errorf("%s ki van kapcsolva. Panel → AI providerek (owner) → engedélyezd és adj meg saját API kulcsot.", d.Label)
	}
	if strings.TrimSpace(p.APIKey) == "" {
		return "", fmt.Errorf("%s: nincs API kulcs beállítva. Panel → AI providerek (owner) → saját kulcs.", d.Label)
	}
	if strings.TrimSpace(p.Model) == "" {
		return "", fmt.Errorf("%s: nincs modell beállítva. Panel → AI providerek (owner).", d.Label)
	}
	if isAnthropic(p.BaseURL) {
		return askAnthropic(p, prompt)
	}
	return askOpenAICompat(p, prompt)
}

func isAnthropic(rawURL string) bool {
	u, err := url.Parse(rawURL)
	return err == nil && strings.Contains(u.Host, "anthropic.com")
}

var httpClient = &http.Client{Timeout: 90 * time.Second}

func postJSON(rawURL string, headers map[string]string, payload interface{}) ([]byte, int, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, 0, err
	}
	req, err := http.NewRequest(http.MethodPost, rawURL, bytes.NewReader(body))
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	return data, resp.StatusCode, err
}

// upstreamError trims an upstream error body; it never contains our
// key (keys travel in headers, not in the request body).
func upstreamError(status int, body []byte) error {
	msg := strings.TrimSpace(string(body))
	if len(msg) > 300 {
		msg = msg[:300] + "…"
	}
	return fmt.Errorf("AI API hiba (%d): %s", status, msg)
}

func askOpenAICompat(p *Provider, prompt string) (string, error) {
	payload := map[string]interface{}{
		"model": p.Model,
		"messages": []map[string]string{
			{"role": "system", "content": "Te az YnM-Go bot AI asszisztense vagy. Válaszolj röviden, a kérdező nyelvén."},
			{"role": "user", "content": prompt},
		},
	}
	data, status, err := postJSON(p.BaseURL, map[string]string{
		"Authorization": "Bearer " + p.APIKey,
		"HTTP-Referer":  "https://ynm-go.ynm.hu",
		"X-Title":       "YnM-Go IRC Bot",
	}, payload)
	if err != nil {
		return "", fmt.Errorf("AI API hívás hiba: %w", err)
	}
	if status != http.StatusOK {
		return "", upstreamError(status, data)
	}
	var res struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(data, &res); err != nil {
		return "", fmt.Errorf("AI válasz feldolgozás hiba: %w", err)
	}
	if len(res.Choices) == 0 || strings.TrimSpace(res.Choices[0].Message.Content) == "" {
		return "", fmt.Errorf("üres AI válasz")
	}
	return strings.TrimSpace(res.Choices[0].Message.Content), nil
}

func askAnthropic(p *Provider, prompt string) (string, error) {
	payload := map[string]interface{}{
		"model":      p.Model,
		"max_tokens": 1024,
		"system":     "Te az YnM-Go bot AI asszisztense vagy. Válaszolj röviden, a kérdező nyelvén.",
		"messages": []map[string]string{
			{"role": "user", "content": prompt},
		},
	}
	data, status, err := postJSON(p.BaseURL, map[string]string{
		"x-api-key":         p.APIKey,
		"anthropic-version": "2023-06-01",
	}, payload)
	if err != nil {
		return "", fmt.Errorf("AI API hívás hiba: %w", err)
	}
	if status != http.StatusOK {
		return "", upstreamError(status, data)
	}
	var res struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	}
	if err := json.Unmarshal(data, &res); err != nil {
		return "", fmt.Errorf("AI válasz feldolgozás hiba: %w", err)
	}
	var parts []string
	for _, c := range res.Content {
		if c.Type == "text" && strings.TrimSpace(c.Text) != "" {
			parts = append(parts, strings.TrimSpace(c.Text))
		}
	}
	if len(parts) == 0 {
		return "", fmt.Errorf("üres AI válasz")
	}
	return strings.Join(parts, "\n"), nil
}
