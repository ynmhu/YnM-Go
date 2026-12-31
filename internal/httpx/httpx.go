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

// Package httpx provides the shared outbound HTTP client for YnM-Go.
// Every external call must go through a client with a finite timeout so a
// hung upstream can never block a command or background loop forever.
package httpx

import (
	"io"
	"net/http"
	"time"
)

// DefaultTimeout bounds ordinary API/RSS/weather requests.
const DefaultTimeout = 15 * time.Second

// Client is shared so connections are pooled instead of creating a new
// transport (and new TCP/TLS handshakes) for every request.
var Client = &http.Client{Timeout: DefaultTimeout}

// Get is a drop-in replacement for http.Get with a finite timeout.
func Get(url string) (*http.Response, error) { return Client.Get(url) }

// Post is a drop-in replacement for http.Post with a finite timeout.
func Post(url, contentType string, body io.Reader) (*http.Response, error) {
	return Client.Post(url, contentType, body)
}

// Do is a drop-in replacement for http.DefaultClient.Do with a timeout.
func Do(req *http.Request) (*http.Response, error) { return Client.Do(req) }
