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

// Package facebook posts to a Facebook Page through the free Meta
// Graph API (Page feed/photos). No ads, no boosting, no paid service
// is used or configured anywhere in this package.
//
// PRIVACY: the app secret and the Page access token live only in the
// private config file (YnMConfig/facebook.yaml, mode 0600,
// gitignored). They are never committed, never logged and never
// returned by the panel API — the panel only sees whether they are
// set, masked. Only YnMConfig/example-facebook.yaml (placeholders)
// belongs in the repo. Every installer connects their OWN Page in
// the panel (owner only).
package facebook

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"gopkg.in/yaml.v3"
)

// GraphVersion is the pinned Graph API version.
const GraphVersion = "v21.0"

// DefaultGraphBase is the production Graph API host. Tests override
// it through the config (graph_base_url) with a local mock server.
const DefaultGraphBase = "https://graph.facebook.com"

// RedirectURI is the OAuth callback registered in the Meta app
// (Facebook Login -> Valid OAuth Redirect URIs). It is shown on the
// panel so the owner can paste it into developers.facebook.com.
const RedirectURI = "https://ynm-go.ynm.hu/facebook_oauth_callback.php"

// OAuthScopes are the free Page permissions requested at connect
// time. No ads permissions, ever.
const OAuthScopes = "public_profile,pages_show_list,pages_read_engagement,pages_manage_posts"

// Config is the private facebook.yaml content.
type Config struct {
	PageID             string `yaml:"page_id"`
	PageName           string `yaml:"page_name"`
	Enabled            bool   `yaml:"enabled"`
	DraftMode          bool   `yaml:"draft_mode"`
	DailyLimit         int    `yaml:"daily_limit"`
	MinIntervalMinutes int    `yaml:"min_interval_minutes"`
	AppID              string `yaml:"app_id"`
	AppSecret          string `yaml:"app_secret,omitempty"`
	PageAccessToken    string `yaml:"page_access_token,omitempty"`
	// GraphBaseURL overrides the Graph host (mock tests only);
	// empty means DefaultGraphBase.
	GraphBaseURL string `yaml:"graph_base_url,omitempty"`
}

// Defaults returns the safe starting config: posting disabled, draft
// mode on, 5 posts/day, 10 minutes between posts, no secrets.
func Defaults() *Config {
	return &Config{
		DraftMode:          true,
		DailyLimit:         5,
		MinIntervalMinutes: 10,
	}
}

func (c *Config) fillDefaults() {
	if c.DailyLimit <= 0 {
		c.DailyLimit = 5
	}
	if c.MinIntervalMinutes < 0 {
		c.MinIntervalMinutes = 10
	}
	c.PageID = strings.TrimSpace(c.PageID)
	c.PageName = strings.TrimSpace(c.PageName)
	c.AppID = strings.TrimSpace(c.AppID)
}

// GraphBase resolves the effective Graph API base URL.
func (c *Config) GraphBase() string {
	if c != nil && strings.TrimSpace(c.GraphBaseURL) != "" {
		return strings.TrimRight(strings.TrimSpace(c.GraphBaseURL), "/")
	}
	return DefaultGraphBase
}

// ConfigPath resolves the private config location.
func ConfigPath() string {
	if p := os.Getenv("YNM_FACEBOOK_CONFIG"); p != "" {
		return p
	}
	return filepath.Join("YnMConfig", "facebook.yaml")
}

// StatePath resolves the rate-limit/duplicate state file. It holds
// only SHA-256 hashes and timestamps, never post text.
func StatePath() string {
	if p := os.Getenv("YNM_FACEBOOK_STATE"); p != "" {
		return p
	}
	return filepath.Join("data", "facebook-state.json")
}

// DraftPath resolves the panel draft file (owner's unpublished text,
// mode 0600, never committed).
func DraftPath() string {
	if p := os.Getenv("YNM_FACEBOOK_DRAFT"); p != "" {
		return p
	}
	return filepath.Join("data", "facebook-draft.json")
}

var mu sync.Mutex

// Load reads the private config. A missing file is not an error:
// posting is simply unconfigured until the owner connects a Page in
// the panel. A config file readable by group/other is refused
// (secrets inside).
func Load() (*Config, error) {
	cfg := Defaults()
	path := ConfigPath()
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return cfg, nil
		}
		return nil, err
	}
	if info, serr := os.Stat(path); serr == nil && info.Mode().Perm()&0o077 != 0 {
		return nil, fmt.Errorf("facebook config joga túl laza (%o), 0600 kell", info.Mode().Perm())
	}
	// draft_mode defaults to true even when the key is absent.
	cfg.DraftMode = true
	if err := yaml.Unmarshal(data, cfg); err != nil {
		return nil, fmt.Errorf("facebook config parse: %w", err)
	}
	cfg.fillDefaults()
	return cfg, nil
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
	header := "# YnM-Go Facebook oldal — PRIVÁT, app secret + Page token.\n" +
		"# Ne commitold! Panel: YnM-Go panel -> Facebook oldal (csak owner).\n" +
		"# Fájljog: 0600. Csak ingyenes Meta app + Page API, hirdetés/boost nincs.\n"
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

// Masked shows only that a secret exists, never the secret itself.
func Masked(secret string) string {
	if strings.TrimSpace(secret) == "" {
		return ""
	}
	return "••••••••"
}

// View is the panel/API representation: secrets masked, never raw.
type View struct {
	PageID             string `json:"page_id"`
	PageName           string `json:"page_name"`
	Enabled            bool   `json:"enabled"`
	DraftMode          bool   `json:"draft_mode"`
	DailyLimit         int    `json:"daily_limit"`
	MinIntervalMinutes int    `json:"min_interval_minutes"`
	AppID              string `json:"app_id"`
	AppSecretSet       bool   `json:"app_secret_set"`
	AppSecretMasked    string `json:"app_secret_masked"`
	TokenSet           bool   `json:"token_set"`
	TokenMasked        string `json:"token_masked"`
	RedirectURI        string `json:"redirect_uri"`
	GraphVersion       string `json:"graph_version"`
}

// View returns the masked panel representation.
func (c *Config) View() View {
	return View{
		PageID:             c.PageID,
		PageName:           c.PageName,
		Enabled:            c.Enabled,
		DraftMode:          c.DraftMode,
		DailyLimit:         c.DailyLimit,
		MinIntervalMinutes: c.MinIntervalMinutes,
		AppID:              c.AppID,
		AppSecretSet:       strings.TrimSpace(c.AppSecret) != "",
		AppSecretMasked:    Masked(c.AppSecret),
		TokenSet:           strings.TrimSpace(c.PageAccessToken) != "",
		TokenMasked:        Masked(c.PageAccessToken),
		RedirectURI:        RedirectURI,
		GraphVersion:       GraphVersion,
	}
}

// Update is one panel change. Empty AppSecret/PageAccessToken means
// "keep the saved value"; Disconnect clears token + secret.
type Update struct {
	PageID             *string `json:"page_id"`
	PageName           *string `json:"page_name"`
	Enabled            *bool   `json:"enabled"`
	DraftMode          *bool   `json:"draft_mode"`
	DailyLimit         *int    `json:"daily_limit"`
	MinIntervalMinutes *int    `json:"min_interval_minutes"`
	AppID              *string `json:"app_id"`
	AppSecret          string  `json:"app_secret"`
	PageAccessToken    string  `json:"page_access_token"`
	Disconnect         bool    `json:"disconnect"`
}

// Apply validates and applies a panel update, then saves (0600).
func Apply(u Update) (*Config, error) {
	cfg, err := Load()
	if err != nil {
		return nil, err
	}
	if u.PageID != nil {
		id := strings.TrimSpace(*u.PageID)
		if id != "" && !isDigits(id) {
			return nil, fmt.Errorf("érvénytelen page_id (csak számjegy)")
		}
		cfg.PageID = id
	}
	if u.PageName != nil {
		cfg.PageName = strings.TrimSpace(*u.PageName)
	}
	if u.Enabled != nil {
		cfg.Enabled = *u.Enabled
	}
	if u.DraftMode != nil {
		cfg.DraftMode = *u.DraftMode
	}
	if u.DailyLimit != nil {
		if *u.DailyLimit < 1 || *u.DailyLimit > 50 {
			return nil, fmt.Errorf("napi limit 1-50 között lehet")
		}
		cfg.DailyLimit = *u.DailyLimit
	}
	if u.MinIntervalMinutes != nil {
		if *u.MinIntervalMinutes < 0 || *u.MinIntervalMinutes > 1440 {
			return nil, fmt.Errorf("min. intervallum 0-1440 perc lehet")
		}
		cfg.MinIntervalMinutes = *u.MinIntervalMinutes
	}
	if u.AppID != nil {
		id := strings.TrimSpace(*u.AppID)
		if id != "" && !isDigits(id) {
			return nil, fmt.Errorf("érvénytelen app_id (csak számjegy)")
		}
		cfg.AppID = id
	}
	if s := strings.TrimSpace(u.AppSecret); s != "" {
		cfg.AppSecret = s
	}
	if t := strings.TrimSpace(u.PageAccessToken); t != "" {
		cfg.PageAccessToken = t
	}
	if u.Disconnect {
		cfg.PageAccessToken = ""
		cfg.AppSecret = ""
		cfg.Enabled = false
	}
	if err := cfg.Save(); err != nil {
		return nil, err
	}
	return cfg, nil
}

func isDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return s != ""
}

// Post is one rendered Facebook post ready to publish.
type Post struct {
	Template string `json:"template"`
	Title    string `json:"title"`
	Body     string `json:"body"` // full description as typed
	Text     string `json:"text"` // rendered message
	Link     string `json:"link"`
	Image    string `json:"image"`
}

// Hash is the duplicate-detection fingerprint of the rendered post.
// Only the hash is ever persisted, never the text.
func (p Post) Hash() string {
	sum := sha256.Sum256([]byte(p.Text + "\x00" + p.Link + "\x00" + p.Image))
	return hex.EncodeToString(sum[:])
}

// validHTTPURL reports whether raw is an absolute http(s) URL.
func validHTTPURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	return err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Host != ""
}

// Now is injectable for tests.
var Now = time.Now
