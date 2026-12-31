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

package invite

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"git.ynm.hu/markus/YnM-Go/YnMConfig"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func setupMock(t *testing.T) *[]string {
	t.Helper()
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "authentik.yaml")
	if err := os.WriteFile(cfgPath, []byte("api_url: https://auth.example.test\napi_token: test-token\nflow_pk: flow-123\nregister_url: https://auth.example.test/if/flow/ynm-user-regisztracio/\nexpiry_days: 7\n"), 0600); err != nil {
		t.Fatal(err)
	}
	oldPath, oldClient, oldNow := ConfigPath, HTTPClient, Now
	ConfigPath = cfgPath
	Now = func() time.Time { return time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC) }
	rateMu.Lock()
	rateTimes = nil
	rateMu.Unlock()
	var calls []string
	HTTPClient = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls = append(calls, r.Method+" "+r.URL.Path)
		if r.Header.Get("Authorization") != "Bearer test-token" {
			t.Errorf("missing bearer auth")
		}
		if r.Method == http.MethodPost {
			var body map[string]any
			raw, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(raw, &body)
			if body["single_use"] != true || body["flow"] != "flow-123" {
				t.Errorf("bad create body: %v", body)
			}
			if body["expires"] != "2027-01-07T12:00:00Z" {
				t.Errorf("expires = %v, want +7d", body["expires"])
			}
			return &http.Response{StatusCode: 201, Body: io.NopCloser(strings.NewReader(`{"pk":"TESTCODE123"}`)), Header: make(http.Header)}, nil
		}
		return &http.Response{StatusCode: 204, Body: io.NopCloser(strings.NewReader("")), Header: make(http.Header)}, nil
	})}
	t.Cleanup(func() { ConfigPath, HTTPClient, Now = oldPath, oldClient, oldNow })
	return &calls
}

func TestCreateAndDeleteMockAPI(t *testing.T) {
	calls := setupMock(t)
	res, err := Create()
	if err != nil {
		t.Fatal(err)
	}
	if res.Code != "TESTCODE123" || !strings.Contains(res.Link, "?itoken=TESTCODE123") {
		t.Fatalf("bad result link/code")
	}
	if err := Delete(res.Code); err != nil {
		t.Fatal(err)
	}
	if len(*calls) != 2 {
		t.Fatalf("calls = %v", *calls)
	}
}

func TestRateLimit(t *testing.T) {
	setupMock(t)
	for i := 0; i < rateMax; i++ {
		if _, err := Create(); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := Create(); err != ErrRateLimited {
		t.Fatalf("err = %v, want rate limit", err)
	}
}

func TestValidEmailAndMailText(t *testing.T) {
	if !ValidEmail("akarmi@gmail.com") || ValidEmail("nick") || ValidEmail("a b@c.hu") || ValidEmail("<a@c.hu>") {
		t.Fatal("email validation wrong")
	}
	res := &Result{Code: "TESTCODE123", Link: "https://auth.example.test/?itoken=TESTCODE123", Expires: time.Date(2027, 1, 7, 12, 0, 0, 0, time.UTC)}
	old := SendMail
	defer func() { SendMail = old }()
	var gotTo, gotSubject, gotBody string
	SendMail = func(cfg *YnMConfig.Config, to, subject, body string) error {
		gotTo, gotSubject, gotBody = to, subject, body
		return nil
	}
	if err := SendInviteEmail(&YnMConfig.Config{}, "akarmi@gmail.com", res); err != nil {
		t.Fatal(err)
	}
	if gotTo != "akarmi@gmail.com" || !strings.Contains(gotSubject, "meghívó") ||
		!strings.Contains(gotBody, res.Link) || !strings.Contains(gotBody, "egyszer használatos") ||
		!strings.Contains(gotBody, "used once") {
		t.Fatal("mail text incomplete")
	}
}
