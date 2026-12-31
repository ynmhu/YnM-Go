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
	"net"
	"regexp"
	"strings"
	"time"
)

// Hibajelzés #YnM-Debug felé (Márkus kérése): fő bot és minden slave
// hibái a fő szerver #YnM-Debug szobájába mennek
// [Szerver][Nick][Error/Warn/info]: üzenet formátumban.
// Slave a fő botnak adja át, fő bot írja ki. Deduplikáció itt,
// floodvédelem a fő bot oldalán, redaktálás kötelező.

var (
	rePhone  = regexp.MustCompile(`\+?[0-9][0-9 .()-]{7,}[0-9]`)
	reSecret = regexp.MustCompile(`(?i)(password|passwd|pass|token|secret|api[_-]?key|auth)\s*[:=]?\s*\S+`)
	reLogin  = regexp.MustCompile(`(?i)\b(login|owner|setpass|chgpass|forgetpass)\s+.*`)
)

// RedactSecrets: jelszó/token/telefonszám sosem kerülhet debugba.
func RedactSecrets(s string) string {
	s = reLogin.ReplaceAllString(s, "$1 ***")
	s = reSecret.ReplaceAllString(s, "$1=***")
	s = rePhone.ReplaceAllString(s, "***")
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	if len(s) > 350 {
		s = s[:350]
	}
	return strings.TrimSpace(s)
}

// IsOwnServer: saját YnM IRC szerver-e (ynm.hu host vagy LAN IP).
// Saját szerveren a debug üzenetek flood védelem nélkül, azonnal
// mennek #YnM-Debugba (Márkus kérése); külső szerveren marad a védelem.
func (c *Client) IsOwnServer() bool {
	if c.config == nil {
		return false
	}
	return IsOwnServerHost(c.config.Server) || IsOwnServerHost(c.config.TLSServerName)
}

// IsOwnServerHost: ynm.hu domain vagy privát/localhost cím.
func IsOwnServerHost(host string) bool {
	host = strings.ToLower(strings.TrimSpace(host))
	if host == "" {
		return false
	}
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	if host == "ynm.hu" || strings.HasSuffix(host, ".ynm.hu") || host == "localhost" {
		return true
	}
	if ip := net.ParseIP(host); ip != nil {
		return ip.IsPrivate() || ip.IsLoopback()
	}
	return false
}

// ReportError: szint Error/Warn/info. Külső szerveren azonos üzenet
// 60 mp-en belül csak egyszer megy ki (deduplikáció); saját szerveren
// nincs visszafogás, minden hiba azonnal megy.
func (c *Client) ReportError(level, msg string) {
	if c.OnError == nil {
		return
	}
	msg = RedactSecrets(msg)
	if msg == "" {
		return
	}
	if c.IsOwnServer() {
		c.OnError(level, msg)
		return
	}
	key := level + "|" + msg
	c.mu.Lock()
	if c.debugSeen == nil {
		c.debugSeen = make(map[string]time.Time)
	}
	if t, ok := c.debugSeen[key]; ok && time.Since(t) < time.Minute {
		c.mu.Unlock()
		return
	}
	c.debugSeen[key] = time.Now()
	for k, t := range c.debugSeen {
		if time.Since(t) > 10*time.Minute {
			delete(c.debugSeen, k)
		}
	}
	cb := c.OnError
	c.mu.Unlock()
	cb(level, msg)
}
