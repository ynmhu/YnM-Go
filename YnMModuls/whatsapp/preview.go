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

package whatsapp

import (
	"bytes"
	"context"
	"fmt"
	"html"
	"image"
	"image/color"
	"image/draw"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// Link preview support: when an IRC message contains a URL, the bridge
// fetches the page's Open Graph metadata and sends a proper WhatsApp link
// preview (title, description, thumbnail), like the phone app does.
//
// Safety: only http/https, hosts resolving to private/loopback/link-local
// addresses are refused (SSRF protection, also on redirects and at dial
// time), response sizes and time are limited, results are cached.

type linkPreview struct {
	URL         string
	Title       string
	Description string
	Thumbnail   []byte // JPEG, max ~300px
	ThumbWidth  int
	ThumbHeight int
}

type previewCacheEntry struct {
	preview   *linkPreview // nil = fetch failed / no metadata
	expiresAt time.Time
}

const (
	previewTimeout     = 4 * time.Second
	previewMaxHTML     = 2 << 20
	previewMaxImage    = 2 << 20
	previewCacheTTL    = time.Hour
	previewFailTTL     = 5 * time.Minute
	previewThumbMaxDim = 300
	previewUserAgent   = "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0 Safari/537.36"
)

// fetchPreview returns preview metadata for rawURL, using the cache.
// It returns nil (no error) when no preview could be produced; the caller
// then sends the message without a preview.
func (p *Plugin) fetchPreview(rawURL string) *linkPreview {
	p.previewMutex.Lock()
	if e, ok := p.previewCache[rawURL]; ok && time.Now().Before(e.expiresAt) {
		cached := e.preview
		p.previewMutex.Unlock()
		return cached
	}
	p.previewMutex.Unlock()

	preview, err := fetchLinkPreview(rawURL)
	ttl := previewCacheTTL
	if err != nil || preview == nil {
		ttl = previewFailTTL
		if err != nil && p.cfg.DebugBridge {
			log.Printf("link preview failed for %s: %v", rawURL, err)
		}
	}
	p.previewMutex.Lock()
	p.previewCache[rawURL] = &previewCacheEntry{preview: preview, expiresAt: time.Now().Add(ttl)}
	p.previewMutex.Unlock()
	return preview
}

func fetchLinkPreview(rawURL string) (*linkPreview, error) {
	u, err := parsePublicURL(rawURL)
	if err != nil {
		return nil, err
	}
	client := safeHTTPClient()
	ctx, cancel := context.WithTimeout(context.Background(), previewTimeout)
	defer cancel()

	body, finalURL, err := httpGetLimited(ctx, client, u.String(), previewMaxHTML, "text/html,application/xhtml+xml")
	if err != nil {
		return nil, err
	}
	meta := parseOpenGraph(string(body))
	p := &linkPreview{
		URL:         rawURL,
		Title:       truncateRunes(meta.title, 200),
		Description: truncateRunes(meta.description, 400),
	}
	if meta.image != "" {
		if imgURL, err := resolveURL(finalURL, meta.image); err == nil {
			if thumb, w, h, err := fetchThumbnail(ctx, client, imgURL); err == nil {
				p.Thumbnail, p.ThumbWidth, p.ThumbHeight = thumb, w, h
			}
		}
	}
	if p.Title == "" && p.Description == "" && len(p.Thumbnail) == 0 {
		return nil, nil
	}
	if p.Title == "" {
		p.Title = u.Host
	}
	return p, nil
}

func fetchThumbnail(ctx context.Context, client *http.Client, imgURL string) ([]byte, int, int, error) {
	data, _, err := httpGetLimited(ctx, client, imgURL, previewMaxImage, "image/*")
	if err != nil {
		return nil, 0, 0, err
	}
	return makeJPEGThumbnail(data, previewThumbMaxDim)
}

// makeJPEGThumbnail decodes an image (JPEG/PNG/GIF), scales it down to at
// most maxDim on the longer side and re-encodes it as JPEG on white.
func makeJPEGThumbnail(data []byte, maxDim int) ([]byte, int, int, error) {
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, 0, 0, err
	}
	bounds := img.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	if w <= 0 || h <= 0 {
		return nil, 0, 0, fmt.Errorf("empty image")
	}
	scale := 1.0
	if w > maxDim || h > maxDim {
		if w >= h {
			scale = float64(maxDim) / float64(w)
		} else {
			scale = float64(maxDim) / float64(h)
		}
	}
	nw := max(1, int(float64(w)*scale+0.5))
	nh := max(1, int(float64(h)*scale+0.5))
	dst := image.NewRGBA(image.Rect(0, 0, nw, nh))
	draw.Draw(dst, dst.Bounds(), &image.Uniform{color.White}, image.Point{}, draw.Src)
	// Nearest-neighbour scale (thumbnails do not need more).
	for y := 0; y < nh; y++ {
		sy := bounds.Min.Y + y*h/nh
		for x := 0; x < nw; x++ {
			sx := bounds.Min.X + x*w/nw
			dst.Set(x, y, img.At(sx, sy))
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: 80}); err != nil {
		return nil, 0, 0, err
	}
	return buf.Bytes(), nw, nh, nil
}

// --- Open Graph parsing ---

type ogMeta struct {
	title       string
	description string
	image       string
}

var (
	metaTagRe  = regexp.MustCompile(`(?is)<meta\s+[^>]*>`)
	attrRe     = regexp.MustCompile(`(?is)([a-zA-Z:_-]+)\s*=\s*(?:"([^"]*)"|'([^']*)')`)
	titleTagRe = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)
	tagStripRe = regexp.MustCompile(`(?s)<[^>]+>`)
)

func parseOpenGraph(htmlText string) ogMeta {
	var m ogMeta
	var metaDesc string
	for _, tag := range metaTagRe.FindAllString(htmlText, -1) {
		attrs := map[string]string{}
		for _, a := range attrRe.FindAllStringSubmatch(tag, -1) {
			val := a[2]
			if val == "" {
				val = a[3]
			}
			attrs[strings.ToLower(a[1])] = html.UnescapeString(strings.TrimSpace(val))
		}
		key := attrs["property"]
		if key == "" {
			key = attrs["name"]
		}
		content := attrs["content"]
		if content == "" {
			continue
		}
		switch strings.ToLower(key) {
		case "og:title", "twitter:title":
			if m.title == "" {
				m.title = content
			}
		case "og:description", "twitter:description":
			if m.description == "" {
				m.description = content
			}
		case "description":
			metaDesc = content
		case "og:image", "og:image:url", "og:image:secure_url", "twitter:image":
			if m.image == "" {
				m.image = content
			}
		}
	}
	if m.description == "" {
		m.description = metaDesc
	}
	if m.title == "" {
		if t := titleTagRe.FindStringSubmatch(htmlText); t != nil {
			m.title = strings.TrimSpace(html.UnescapeString(tagStripRe.ReplaceAllString(t[1], "")))
		}
	}
	m.title = collapseSpaces(m.title)
	m.description = collapseSpaces(m.description)
	return m
}

func collapseSpaces(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func resolveURL(base, ref string) (string, error) {
	b, err := url.Parse(base)
	if err != nil {
		return "", err
	}
	r, err := url.Parse(ref)
	if err != nil {
		return "", err
	}
	resolved := b.ResolveReference(r)
	if _, err := parsePublicURL(resolved.String()); err != nil {
		return "", err
	}
	return resolved.String(), nil
}

// --- SSRF-safe HTTP ---

func parsePublicURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, err
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, fmt.Errorf("unsupported scheme %q", u.Scheme)
	}
	if u.User != nil {
		return nil, fmt.Errorf("URLs with credentials are not fetched")
	}
	host := u.Hostname()
	if host == "" || strings.EqualFold(host, "localhost") || strings.HasSuffix(strings.ToLower(host), ".local") {
		return nil, fmt.Errorf("host not allowed")
	}
	if ip := net.ParseIP(host); ip != nil && isBlockedIP(ip) {
		return nil, fmt.Errorf("host IP not allowed")
	}
	return u, nil
}

func isBlockedIP(ip net.IP) bool {
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() {
		return true
	}
	// CGNAT 100.64.0.0/10 (Tailscale etc.) is not covered by IsPrivate.
	if ip4 := ip.To4(); ip4 != nil && ip4[0] == 100 && ip4[1] >= 64 && ip4[1] <= 127 {
		return true
	}
	return false
}

// safeDialContext resolves the host, refuses blocked addresses and dials a
// validated IP directly, so DNS rebinding cannot swap in a private address
// between check and connect. TLS still uses the original hostname (the
// transport derives ServerName from the address passed here).
func safeDialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	ips, err := net.DefaultResolver.LookupIP(ctx, "ip", host)
	if err != nil {
		return nil, err
	}
	if len(ips) == 0 {
		return nil, fmt.Errorf("no addresses for %s", host)
	}
	for _, ip := range ips {
		if isBlockedIP(ip) {
			return nil, fmt.Errorf("host %s resolves to a blocked address", host)
		}
	}
	dialer := &net.Dialer{Timeout: previewTimeout}
	var lastErr error
	for _, ip := range ips {
		conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		if err == nil {
			return conn, nil
		}
		lastErr = err
	}
	return nil, lastErr
}

func safeHTTPClient() *http.Client {
	transport := &http.Transport{
		DialContext:           safeDialContext,
		TLSHandshakeTimeout:   previewTimeout,
		ResponseHeaderTimeout: previewTimeout,
		MaxIdleConns:          4,
		IdleConnTimeout:       30 * time.Second,
	}
	return &http.Client{
		Transport: transport,
		Timeout:   previewTimeout + time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 3 {
				return fmt.Errorf("too many redirects")
			}
			if _, err := parsePublicURL(req.URL.String()); err != nil {
				return err
			}
			return nil
		},
	}
}

func httpGetLimited(ctx context.Context, client *http.Client, rawURL string, limit int64, accept string) ([]byte, string, error) {
	if _, err := parsePublicURL(rawURL); err != nil {
		return nil, "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("User-Agent", previewUserAgent)
	req.Header.Set("Accept", accept)
	resp, err := client.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, "", err
	}
	if int64(len(body)) > limit {
		body = body[:limit]
	}
	return body, resp.Request.URL.String(), nil
}
