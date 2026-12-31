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

package facebook

// Graph API client + publish gate (enabled/token/rate-limit/
// duplicate). Only the free Page feed/photos endpoints are used;
// there is no ads/boost code path at all.

import (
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
)

// Error kinds returned by Publish, so callers can localize them.
const (
	ErrDisabled     = "disabled"
	ErrNoToken      = "no_token"
	ErrNoPage       = "no_page"
	ErrRateDaily    = "rate_daily"
	ErrRateInterval = "rate_interval"
	ErrDuplicate    = "duplicate"
	ErrTokenExpired = "token_expired" // Graph error 190
	ErrGraph        = "graph"
)

// PublishError is a typed publish failure. Message never contains
// the token or the post text.
type PublishError struct {
	Kind    string
	Code    int // Graph error code, 0 when not a Graph error
	Message string
}

func (e *PublishError) Error() string { return e.Message }

var httpClient = &http.Client{Timeout: 30 * time.Second}

// graphPost POSTs a form to {base}/{version}/{path} and decodes the
// JSON reply. The access token travels in the form body (Graph
// style), never in the URL, so it cannot land in proxy logs.
func graphPost(cfg *Config, path string, form url.Values) (map[string]interface{}, error) {
	endpoint := cfg.GraphBase() + "/" + GraphVersion + "/" + path
	req, err := http.NewRequest(http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, &PublishError{Kind: ErrGraph, Message: "Graph API nem érhető el"}
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var out map[string]interface{}
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, &PublishError{Kind: ErrGraph, Message: fmt.Sprintf("Graph API érvénytelen válasz (%d)", resp.StatusCode)}
	}
	if rawErr, ok := out["error"].(map[string]interface{}); ok {
		code := 0
		if c, ok := rawErr["code"].(float64); ok {
			code = int(c)
		}
		msg, _ := rawErr["message"].(string)
		if len(msg) > 200 {
			msg = msg[:200]
		}
		kind := ErrGraph
		if code == 190 {
			kind = ErrTokenExpired
		}
		return nil, &PublishError{Kind: kind, Code: code,
			Message: fmt.Sprintf("Graph API hiba (%d): %s", code, msg)}
	}
	if resp.StatusCode != http.StatusOK {
		return nil, &PublishError{Kind: ErrGraph,
			Message: fmt.Sprintf("Graph API hiba (%d)", resp.StatusCode)}
	}
	return out, nil
}

// graphGet GETs {base}/{version}/{path}?params (OAuth token exchange
// and /me/accounts). Tokens in query params are Graph's own design
// for these endpoints; they are never logged here.
func graphGet(cfg *Config, path string, params url.Values) (map[string]interface{}, error) {
	endpoint := cfg.GraphBase() + "/" + GraphVersion + "/" + path + "?" + params.Encode()
	resp, err := httpClient.Get(endpoint)
	if err != nil {
		return nil, &PublishError{Kind: ErrGraph, Message: "Graph API nem érhető el"}
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var out map[string]interface{}
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, &PublishError{Kind: ErrGraph, Message: fmt.Sprintf("Graph API érvénytelen válasz (%d)", resp.StatusCode)}
	}
	if rawErr, ok := out["error"].(map[string]interface{}); ok {
		code := 0
		if c, ok := rawErr["code"].(float64); ok {
			code = int(c)
		}
		msg, _ := rawErr["message"].(string)
		if len(msg) > 200 {
			msg = msg[:200]
		}
		kind := ErrGraph
		if code == 190 {
			kind = ErrTokenExpired
		}
		return nil, &PublishError{Kind: kind, Code: code,
			Message: fmt.Sprintf("Graph API hiba (%d): %s", code, msg)}
	}
	return out, nil
}

// --- rate-limit / duplicate state (hashes + times only) ---

type stateEntry struct {
	Hash   string    `json:"hash"`
	At     time.Time `json:"at"`
	PostID string    `json:"post_id,omitempty"`
}

type state struct {
	Entries []stateEntry `json:"entries"`
}

var stateMu sync.Mutex

func loadState() state {
	var st state
	data, err := os.ReadFile(StatePath())
	if err != nil {
		return st
	}
	_ = json.Unmarshal(data, &st)
	return st
}

func saveState(st state) error {
	// Keep 30 days / max 200 entries: enough for the duplicate
	// window and the daily counter.
	cutoff := Now().AddDate(0, 0, -30)
	kept := st.Entries[:0]
	for _, e := range st.Entries {
		if e.At.After(cutoff) {
			kept = append(kept, e)
		}
	}
	st.Entries = kept
	if len(st.Entries) > 200 {
		st.Entries = st.Entries[len(st.Entries)-200:]
	}
	data, err := json.Marshal(st)
	if err != nil {
		return err
	}
	path := StatePath()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	if err := os.Chmod(tmp, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// checkGate enforces enabled/token/page, the daily limit, the
// minimum interval and the duplicate rule (same rendered hash
// within 30 days) against the persisted state.
func checkGate(cfg *Config, post Post) error {
	if !cfg.Enabled {
		return &PublishError{Kind: ErrDisabled,
			Message: "Facebook posztolás ki van kapcsolva (panel → Facebook oldal → engedélyezés)"}
	}
	if strings.TrimSpace(cfg.PageID) == "" {
		return &PublishError{Kind: ErrNoPage,
			Message: "Nincs Facebook oldal beállítva (panel → Facebook oldal)"}
	}
	if strings.TrimSpace(cfg.PageAccessToken) == "" {
		return &PublishError{Kind: ErrNoToken,
			Message: "Nincs Page token összekötve (panel → Facebook oldal → összekötés)"}
	}
	now := Now()
	st := loadState()
	hash := post.Hash()
	today := 0
	var last time.Time
	for _, e := range st.Entries {
		if e.Hash == hash {
			return &PublishError{Kind: ErrDuplicate,
				Message: "Ugyanez a poszt már kiment (duplikáció védelem)"}
		}
		if e.At.Year() == now.Year() && e.At.YearDay() == now.YearDay() {
			today++
		}
		if e.At.After(last) {
			last = e.At
		}
	}
	if today >= cfg.DailyLimit {
		return &PublishError{Kind: ErrRateDaily,
			Message: fmt.Sprintf("Napi limit elérve (%d poszt/nap)", cfg.DailyLimit)}
	}
	if cfg.MinIntervalMinutes > 0 && !last.IsZero() &&
		now.Sub(last) < time.Duration(cfg.MinIntervalMinutes)*time.Minute {
		wait := time.Duration(cfg.MinIntervalMinutes)*time.Minute - now.Sub(last)
		return &PublishError{Kind: ErrRateInterval,
			Message: fmt.Sprintf("Túl sűrű posztolás, várj még ~%d percet", int(wait.Minutes())+1)}
	}
	return nil
}

// CheckGate is the exported pre-flight check (preview time), so the
// owner sees a disabled/token/rate problem before confirming.
func CheckGate(cfg *Config, post Post) error {
	stateMu.Lock()
	defer stateMu.Unlock()
	return checkGate(cfg, post)
}

// Publish sends one post to the Page. With an image URL it uses the
// photos endpoint (url + caption), otherwise the feed endpoint
// (message + optional link). Draft mode sends published=false, so
// the post lands as an unpublished Page draft. On success the
// hash+time+post ID are recorded for rate limiting; the text and
// the token are never stored or logged.
func Publish(cfg *Config, post Post) (string, error) {
	stateMu.Lock()
	defer stateMu.Unlock()
	if err := checkGate(cfg, post); err != nil {
		return "", err
	}
	form := url.Values{}
	form.Set("access_token", cfg.PageAccessToken)
	var path string
	if post.Image != "" {
		path = cfg.PageID + "/photos"
		form.Set("url", post.Image)
		form.Set("caption", post.Text)
	} else {
		path = cfg.PageID + "/feed"
		form.Set("message", post.Text)
		if post.Link != "" {
			form.Set("link", post.Link)
		}
	}
	if cfg.DraftMode {
		form.Set("published", "false")
	}
	out, err := graphPost(cfg, path, form)
	if err != nil {
		return "", err
	}
	postID, _ := out["post_id"].(string)
	if postID == "" {
		postID, _ = out["id"].(string)
	}
	st := loadState()
	st.Entries = append(st.Entries, stateEntry{Hash: post.Hash(), At: Now(), PostID: postID})
	if err := saveState(st); err != nil {
		// The post is out; a state-write failure must not report
		// the publish itself as failed.
		return postID, nil
	}
	return postID, nil
}

// --- OAuth connect (free Facebook Login, server-side exchange) ---

// OAuthURL builds the Facebook Login dialog URL for the panel's
// "Összekötés" button. state is a random CSRF value the panel keeps
// in the owner session and checks on the callback.
func OAuthURL(cfg *Config, state string) (string, error) {
	if strings.TrimSpace(cfg.AppID) == "" {
		return "", fmt.Errorf("App ID nincs beállítva (panel → Facebook oldal)")
	}
	q := url.Values{}
	q.Set("client_id", cfg.AppID)
	q.Set("redirect_uri", RedirectURI)
	q.Set("state", state)
	q.Set("scope", OAuthScopes)
	q.Set("response_type", "code")
	return "https://www.facebook.com/" + GraphVersion + "/dialog/oauth?" + q.Encode(), nil
}

// ExchangeCode turns an OAuth code into the Page access token of the
// configured Page and saves it (0600): code -> short user token ->
// long-lived user token -> /me/accounts -> the Page's token. The
// tokens never leave this function except into the private config.
func ExchangeCode(code string) (*Config, error) {
	cfg, err := Load()
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(cfg.AppID) == "" || strings.TrimSpace(cfg.AppSecret) == "" {
		return nil, fmt.Errorf("App ID és App Secret kell az összekötéshez (panel → Facebook oldal)")
	}
	if strings.TrimSpace(cfg.PageID) == "" {
		return nil, fmt.Errorf("Page ID nincs beállítva (panel → Facebook oldal)")
	}
	short, err := graphGet(cfg, "oauth/access_token", url.Values{
		"client_id":     {cfg.AppID},
		"client_secret": {cfg.AppSecret},
		"redirect_uri":  {RedirectURI},
		"code":          {code},
	})
	if err != nil {
		return nil, err
	}
	shortToken, _ := short["access_token"].(string)
	if shortToken == "" {
		return nil, &PublishError{Kind: ErrGraph, Message: "Graph API: üres user token"}
	}
	long, err := graphGet(cfg, "oauth/access_token", url.Values{
		"grant_type":        {"fb_exchange_token"},
		"client_id":         {cfg.AppID},
		"client_secret":     {cfg.AppSecret},
		"fb_exchange_token": {shortToken},
	})
	if err != nil {
		return nil, err
	}
	longToken, _ := long["access_token"].(string)
	if longToken == "" {
		longToken = shortToken
	}
	accounts, err := graphGet(cfg, "me/accounts", url.Values{
		"access_token": {longToken},
		"fields":       {"id,name,access_token"},
		"limit":        {"100"},
	})
	if err != nil {
		return nil, err
	}
	data, _ := accounts["data"].([]interface{})
	for _, item := range data {
		page, _ := item.(map[string]interface{})
		if page == nil {
			continue
		}
		if id, _ := page["id"].(string); id == cfg.PageID {
			token, _ := page["access_token"].(string)
			if token == "" {
				return nil, &PublishError{Kind: ErrGraph,
					Message: "A Facebook oldalhoz nem kaptam Page tokent (jogosultság?)"}
			}
			cfg.PageAccessToken = token
			if name, _ := page["name"].(string); name != "" {
				cfg.PageName = name
			}
			if err := cfg.Save(); err != nil {
				return nil, err
			}
			return cfg, nil
		}
	}
	return nil, &PublishError{Kind: ErrNoPage,
		Message: "A beállított Facebook oldal nem szerepel a fiókod oldalai között"}
}
