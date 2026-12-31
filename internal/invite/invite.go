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

// Package invite creates single-use Authentik registration
// invitations for the owner-only !meghivo command (Márkus,
// 2026-12-31). The API token lives only in the private
// YnMConfig/authentik.yaml (0600, gitignored); invite codes are
// returned to the caller for private delivery and are never
// logged here.
package invite

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/mail"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"git.ynm.hu/markus/YnM-Go/YnMConfig"
	"git.ynm.hu/markus/YnM-Go/YnMModule"
	"gopkg.in/yaml.v3"
)

// ConfigPath is a variable so tests can point it at a temp file.
var ConfigPath = "YnMConfig/authentik.yaml"

// HTTPClient is injectable for mock-API tests.
var HTTPClient = &http.Client{Timeout: 20 * time.Second}

// Now is injectable for expiry/rate-limit tests.
var Now = time.Now

// SendMail is injectable so tests mock SMTP (no live mail).
var SendMail = func(cfg *YnMConfig.Config, to, subject, body string) error {
	return YnMModule.SendEmail(cfg, to, subject, body)
}

type config struct {
	APIURL      string `yaml:"api_url"`
	APIToken    string `yaml:"api_token"`
	FlowPK      string `yaml:"flow_pk"`
	RegisterURL string `yaml:"register_url"`
	ExpiryDays  int    `yaml:"expiry_days"`
}

func loadConfig() (*config, error) {
	raw, err := os.ReadFile(ConfigPath)
	if err != nil {
		return nil, err
	}
	var cfg config
	if err := yaml.Unmarshal(raw, &cfg); err != nil {
		return nil, err
	}
	cfg.APIURL = strings.TrimRight(strings.TrimSpace(cfg.APIURL), "/")
	if cfg.APIURL == "" {
		cfg.APIURL = "https://auth.ynm.hu"
	}
	if cfg.RegisterURL == "" {
		cfg.RegisterURL = "https://auth.ynm.hu/if/flow/ynm-user-regisztracio/"
	}
	if cfg.ExpiryDays <= 0 || cfg.ExpiryDays > 30 {
		cfg.ExpiryDays = 7
	}
	if cfg.APIToken == "" || cfg.FlowPK == "" {
		return nil, fmt.Errorf("authentik config incomplete")
	}
	return &cfg, nil
}

// Result is one created invitation. Code/Link are secrets: deliver
// privately only, never log.
type Result struct {
	Code    string
	Link    string
	Expires time.Time
}

// Rate limit: owner-only command, still cap creation so a stuck
// script cannot mint invitations endlessly.
var (
	rateMu    sync.Mutex
	rateTimes []time.Time
)

const (
	rateMax    = 10
	rateWindow = time.Hour
)

func rateAllow(now time.Time) bool {
	rateMu.Lock()
	defer rateMu.Unlock()
	cutoff := now.Add(-rateWindow)
	kept := rateTimes[:0]
	for _, t := range rateTimes {
		if t.After(cutoff) {
			kept = append(kept, t)
		}
	}
	rateTimes = kept
	if len(rateTimes) >= rateMax {
		return false
	}
	rateTimes = append(rateTimes, now)
	return true
}

// ErrRateLimited is returned when the hourly cap is hit.
var ErrRateLimited = fmt.Errorf("invite rate limit")

func (c *config) request(method, path string, body any) (int, []byte, error) {
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return 0, nil, err
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, c.APIURL+path, reader)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.APIToken)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := HTTPClient.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	return resp.StatusCode, raw, err
}

// Create mints one single-use invitation bound to the YnM
// registration flow, expiring after the configured days (7).
func Create() (*Result, error) {
	if !rateAllow(Now()) {
		return nil, ErrRateLimited
	}
	cfg, err := loadConfig()
	if err != nil {
		return nil, err
	}
	suffix := make([]byte, 3)
	_, _ = rand.Read(suffix)
	expires := Now().Add(time.Duration(cfg.ExpiryDays) * 24 * time.Hour).UTC()
	status, raw, err := cfg.request(http.MethodPost, "/api/v3/stages/invitation/invitations/", map[string]any{
		"name":       "ynm-go-" + Now().Format("20060102-150405") + "-" + hex.EncodeToString(suffix),
		"expires":    expires.Format(time.RFC3339),
		"single_use": true,
		"flow":       cfg.FlowPK,
		"fixed_data": map[string]any{},
	})
	if err != nil {
		return nil, err
	}
	if status < 200 || status > 299 {
		return nil, fmt.Errorf("authentik invitation create: HTTP %d", status)
	}
	var created struct {
		PK string `json:"pk"`
	}
	if err := json.Unmarshal(raw, &created); err != nil || created.PK == "" {
		return nil, fmt.Errorf("authentik invitation create: bad response")
	}
	link := cfg.RegisterURL + "?itoken=" + url.QueryEscape(created.PK)
	return &Result{Code: created.PK, Link: link, Expires: expires}, nil
}

// Delete invalidates an invitation (used when delivery fails and
// by the live test). The code is never logged.
func Delete(code string) error {
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	status, _, err := cfg.request(http.MethodDelete,
		"/api/v3/stages/invitation/invitations/"+url.PathEscape(code)+"/", nil)
	if err != nil {
		return err
	}
	if status < 200 || status > 299 {
		return fmt.Errorf("authentik invitation delete: HTTP %d", status)
	}
	return nil
}

// ValidEmail reports a plain addr-spec e-mail address.
func ValidEmail(s string) bool {
	if len(s) > 254 || strings.ContainsAny(s, " \t\r\n<>") {
		return false
	}
	addr, err := mail.ParseAddress(s)
	return err == nil && addr.Address == s && strings.Contains(s, "@")
}

// EmailText builds the invitation mail (HU + EN, recipient
// language unknown). Contains the secret link: mail only.
func EmailText(res *Result) (subject, body string) {
	exp := res.Expires.Format("2006-01-02 15:04 UTC")
	subject = "YnM meghívó / YnM invitation"
	body = fmt.Sprintf(`Szia!

Meghívót kaptál az YnM rendszerbe. A regisztrációhoz kattints a linkre:

%s

Meghívókód: %s
A meghívó egyszer használatos, lejár: %s.
Ha nem te kérted, hagyd figyelmen kívül ezt a levelet.

---
Hello!

You have been invited to YnM. To register, open this link:

%s

Invitation code: %s
The invitation can be used once and expires: %s.
If you did not request this, please ignore this email.

YnM – https://ynm.hu
Az YnM rendszert Márkus építette és irányítja, AI-asszisztens segítségével.
The YnM system was built and is directed by Márkus, with AI assistance.
`, res.Link, res.Code, exp, res.Link, res.Code, exp)
	return subject, body
}

// SendInviteEmail mails the invitation via the bot SMTP config.
func SendInviteEmail(cfg *YnMConfig.Config, to string, res *Result) error {
	if cfg == nil {
		return fmt.Errorf("smtp config missing")
	}
	subject, body := EmailText(res)
	return SendMail(cfg, to, subject, body)
}
