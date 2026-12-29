package ynmapi

import (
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
	p := &YnMApiPlugin{}
	for _, body := range []string{`not-json`, `{"username":""}`, `{}`} {
		req := httptest.NewRequest(http.MethodPost, "/api/auth/oauth", strings.NewReader(body))
		req.RemoteAddr = "127.0.0.1:1234"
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
