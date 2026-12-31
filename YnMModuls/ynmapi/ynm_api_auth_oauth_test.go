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

package ynmapi

import (
	"git.ynm.hu/markus/YnM-Go/YnMConfig"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestIsLoopbackRemoteAddr(t *testing.T) {
	for _, tc := range []struct {
		addr string
		want bool
	}{
		{"127.0.0.1:1234", true},
		{"127.0.0.53:1234", true},
		{"[::1]:1234", true},
		{"192.168.0.155:1234", false},
		{"10.0.0.1:1234", false},
		{"8.8.8.8:1234", false},
		{"", false},
		{"localhost:1234", false},
	} {
		if got := isLoopbackRemoteAddr(tc.addr); got != tc.want {
			t.Errorf("isLoopbackRemoteAddr(%q)=%v want %v", tc.addr, got, tc.want)
		}
	}
}

func TestHandleAuthOAuthRejectsNonLoopback(t *testing.T) {
	p := &YnMApiPlugin{}
	req := httptest.NewRequest(http.MethodPost, "/api/auth/oauth", strings.NewReader(`{"username":"Markus"}`))
	req.RemoteAddr = "192.168.0.99:1234"
	// Hamis X-Forwarded-For nem segíthet.
	req.Header.Set("X-Forwarded-For", "127.0.0.1")
	rec := httptest.NewRecorder()
	p.handleAuthOAuth(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("non-loopback: got %d want 403", rec.Code)
	}
}

func TestHandleAuthOAuthLoopbackValidation(t *testing.T) {
	cfg := &YnMConfig.YnMApiConfig{}
	cfg.YnM.MasterToken = "test-service-token"
	p := &YnMApiPlugin{config: cfg}
	// Loopback service token nélkül: 403 (jelszó nélküli session tiltva).
	req0 := httptest.NewRequest(http.MethodPost, "/api/auth/oauth", strings.NewReader(`{"username":"Markus"}`))
	req0.RemoteAddr = "127.0.0.1:1234"
	rec0 := httptest.NewRecorder()
	p.handleAuthOAuth(rec0, req0)
	if rec0.Code != http.StatusForbidden {
		t.Fatalf("loopback no service token: got %d want 403", rec0.Code)
	}
	for _, body := range []string{`not-json`, `{"username":""}`, `{}`} {
		req := httptest.NewRequest(http.MethodPost, "/api/auth/oauth", strings.NewReader(body))
		req.RemoteAddr = "127.0.0.1:1234"
		req.Header.Set("X-YnM-Service-Token", "test-service-token")
		rec := httptest.NewRecorder()
		p.handleAuthOAuth(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("body %q: got %d want 400", body, rec.Code)
		}
	}
	req := httptest.NewRequest(http.MethodGet, "/api/auth/oauth", nil)
	req.RemoteAddr = "127.0.0.1:1234"
	rec := httptest.NewRecorder()
	p.handleAuthOAuth(rec, req)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET: got %d want 405", rec.Code)
	}
}
