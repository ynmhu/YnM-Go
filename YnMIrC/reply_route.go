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

package YnMIrC

import (
	"strings"
	"time"
)

// Reply modes stored in the user profile (users.reply_mode).
const (
	ReplyModePrivate = "private"
	ReplyModeNotice  = "notice"
	ReplyModeChannel = "channel"

	// DefaultReplyMode preserves the old !help behaviour (the help text
	// went privately) and keeps command answers from flooding channels.
	// Users can switch to notice/channel in the panel profile or with
	// !replymode.
	DefaultReplyMode = ReplyModePrivate
)

// NormalizeReplyMode returns the canonical mode, or "" for invalid input.
// Hungarian aliases are accepted for the bot command.
func NormalizeReplyMode(mode string) string {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case ReplyModePrivate, "privat", "privát", "pm", "msg":
		return ReplyModePrivate
	case ReplyModeNotice, "noticeban":
		return ReplyModeNotice
	case ReplyModeChannel, "csatorna", "channelban", "public", "nyilvanos", "nyilvános":
		return ReplyModeChannel
	default:
		return ""
	}
}

// ReplyModeOrDefault normalizes a stored value, falling back to the default.
func ReplyModeOrDefault(mode string) string {
	if normalized := NormalizeReplyMode(mode); normalized != "" {
		return normalized
	}
	return DefaultReplyMode
}

type replyRoute struct {
	targets map[string]bool
	expires time.Time
	handler func(target, text string, notice bool) bool
}

// ReplyRouteHandle controls one registered reply route.
type ReplyRouteHandle struct {
	client *Client
	route  *replyRoute
}

// RegisterReplyRoute intercepts SendMessage/SendNotice calls to the given
// targets for ttl. The handler returns true when it consumed the reply.
// Newest routes win, so a command currently being dispatched captures its
// own plugin output before any older delayed route.
func (c *Client) RegisterReplyRoute(targets []string, ttl time.Duration, handler func(target, text string, notice bool) bool) *ReplyRouteHandle {
	route := &replyRoute{
		targets: make(map[string]bool, len(targets)),
		expires: time.Now().Add(ttl),
		handler: handler,
	}
	for _, target := range targets {
		target = strings.ToLower(strings.TrimSpace(target))
		if target != "" {
			route.targets[target] = true
		}
	}
	c.replyRoutesMu.Lock()
	c.pruneReplyRoutesLocked(time.Now())
	c.replyRoutes = append(c.replyRoutes, route)
	c.replyRoutesMu.Unlock()
	return &ReplyRouteHandle{client: c, route: route}
}

func (h *ReplyRouteHandle) Cancel() {
	if h == nil || h.client == nil || h.route == nil {
		return
	}
	h.client.replyRoutesMu.Lock()
	defer h.client.replyRoutesMu.Unlock()
	for i, route := range h.client.replyRoutes {
		if route == h.route {
			h.client.replyRoutes = append(h.client.replyRoutes[:i], h.client.replyRoutes[i+1:]...)
			return
		}
	}
}

// Extend keeps the route alive for another ttl from now. Delayed plugin
// output (for example the continuation lines of a long joke) extends its
// own route each time a line is routed.
func (h *ReplyRouteHandle) Extend(ttl time.Duration) {
	if h == nil || h.client == nil || h.route == nil {
		return
	}
	h.client.replyRoutesMu.Lock()
	h.route.expires = time.Now().Add(ttl)
	h.client.replyRoutesMu.Unlock()
}

func (c *Client) pruneReplyRoutesLocked(now time.Time) {
	kept := c.replyRoutes[:0]
	for _, route := range c.replyRoutes {
		if now.Before(route.expires) {
			kept = append(kept, route)
		}
	}
	c.replyRoutes = kept
}

// routeReply offers an outgoing message to the active reply routes. It
// returns true when a route consumed it and the main connection must not
// send it.
func (c *Client) routeReply(target, text string, notice bool) bool {
	if c == nil || target == "" {
		return false
	}
	key := strings.ToLower(strings.TrimSpace(target))
	now := time.Now()

	c.replyRoutesMu.Lock()
	c.pruneReplyRoutesLocked(now)
	var handler func(target, text string, notice bool) bool
	for i := len(c.replyRoutes) - 1; i >= 0; i-- {
		if c.replyRoutes[i].targets[key] {
			handler = c.replyRoutes[i].handler
			break
		}
	}
	c.replyRoutesMu.Unlock()

	if handler == nil {
		return false
	}
	return handler(target, text, notice)
}
