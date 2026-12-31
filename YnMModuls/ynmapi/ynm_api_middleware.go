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
	"crypto/subtle"
	"fmt"
	"net/http"
	"strings"

	_ "github.com/mattn/go-sqlite3"
)

// Identity headers are set ONLY by this middleware after authentication.
// Any client-supplied X-Username / X-User-Role is discarded first, so a
// spoofed header can never become an identity (audit 2026-12-30).
const (
	headerServiceToken = "X-YnM-Service-Token"
	headerAuthMethod   = "X-YnM-Auth-Method" // internal: "session" | "service"
)

// roleLevelOf: egységes szint minden szerephez (operator = mod szint).
func roleLevelOf(role string) int {
	switch strings.ToLower(strings.TrimSpace(role)) {
	case "owner":
		return 5
	case "admin":
		return 4
	case "mod", "operator", "op":
		return 3
	case "vip":
		return 2
	case "user":
		return 1
	default:
		return 0
	}
}

func validRoleName(role string) bool {
	return roleLevelOf(role) > 0
}

// grantRoleLevel: distinct grant ladder (Markus, 2026-12-31):
// owner 5 > admin 4 > operator 3 > mod 2 > vip 1 > user 0.
func grantRoleLevel(role string) int {
	switch strings.ToLower(strings.TrimSpace(role)) {
	case "owner":
		return 5
	case "admin":
		return 4
	case "operator", "op":
		return 3
	case "mod":
		return 2
	case "vip":
		return 1
	default:
		return 0
	}
}

// canGrantRole: admin -> operator/mod/vip, operator -> mod/vip,
// mod -> vip, vip/user -> nobody; owner anything. Demotion to
// "user" follows the same ladder; unchanged role is a no-op.
func canGrantRole(callerRole, currentRole, newRole string) bool {
	caller := grantRoleLevel(callerRole)
	current := grantRoleLevel(currentRole)
	next := grantRoleLevel(newRole)
	if caller == 5 {
		return true
	}
	if caller <= 1 {
		return next == current
	}
	if next >= caller {
		return next == current
	}
	return current < caller || next == current
}

// serviceToken: a panel<->bot közös titok (ynm-api.yaml master_token).
// Üres config = fail-closed: service hívás sosem fogadható el.
func (p *YnMApiPlugin) serviceToken() string {
	if p == nil || p.config == nil {
		return ""
	}
	return strings.TrimSpace(p.config.YnM.MasterToken)
}

func (p *YnMApiPlugin) validServiceToken(r *http.Request) bool {
	expected := p.serviceToken()
	got := strings.TrimSpace(r.Header.Get(headerServiceToken))
	if expected == "" || got == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(got), []byte(expected)) == 1
}

// authenticate resolves the caller identity. Accepted, in order:
//  1. Valid session Bearer token (identity from the token). A present but
//     invalid Bearer is always 401 - never falls back to service identity.
//  2. Loopback + valid X-YnM-Service-Token (identity = panel X-Username,
//     which the panel fills from its own authenticated PHP session).
//
// Everything else is 401. On success X-Username carries the verified
// identity and X-YnM-Auth-Method records how it was proven.
func (p *YnMApiPlugin) authenticate(w http.ResponseWriter, r *http.Request) (string, bool) {
	claimedUser := strings.TrimSpace(r.Header.Get("X-Username"))
	r.Header.Del("X-Username")
	r.Header.Del("X-User-Role")
	r.Header.Del(headerAuthMethod)

	if auth := strings.TrimSpace(r.Header.Get("Authorization")); auth != "" {
		if !strings.HasPrefix(auth, "Bearer ") {
			http.Error(w, "Invalid authorization", http.StatusUnauthorized)
			return "", false
		}
		username := p.validateSessionToken(strings.TrimSpace(strings.TrimPrefix(auth, "Bearer ")))
		if username == "" {
			http.Error(w, "Invalid token", http.StatusUnauthorized)
			return "", false
		}
		r.Header.Set("X-Username", username)
		r.Header.Set(headerAuthMethod, "session")
		r.Header.Del(headerServiceToken)
		return username, true
	}

	if isLoopbackRemoteAddr(r.RemoteAddr) && p.validServiceToken(r) {
		if claimedUser == "" || len(claimedUser) > 64 {
			http.Error(w, "Missing identity", http.StatusUnauthorized)
			return "", false
		}
		r.Header.Set("X-Username", claimedUser)
		r.Header.Set(headerAuthMethod, "service")
		r.Header.Del(headerServiceToken)
		return claimedUser, true
	}

	http.Error(w, "Missing authorization", http.StatusUnauthorized)
	return "", false
}

// isServiceIdentity: panel automatizálás ("system") csak loopback +
// service token úton létezhet; session tokennel sosem.
func isServiceIdentity(r *http.Request) bool {
	return r.Header.Get(headerAuthMethod) == "service" &&
		strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Username")), "system")
}

func (p *YnMApiPlugin) requireAuth(handler http.HandlerFunc) http.HandlerFunc {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, ok := p.authenticate(w, r); !ok {
			return
		}
		handler(w, r)
	})
}

// roleAllowed: a hívó effective (globális + csatorna) szerepe eléri-e
// valamelyik engedélyezett szerep szintjét. A "system" service identitás
// átmegy a route kapun, de a handler szintű jogellenőrzések rá is
// vonatkoznak, mert nincs DB szerepe.
func (p *YnMApiPlugin) roleAllowed(r *http.Request, username string, allowedRoles []string, globalOnly bool) bool {
	if isServiceIdentity(r) {
		return true
	}
	var userRole string
	if globalOnly {
		userRole = p.getUserRole(username)
	} else {
		userRole = p.GetUserEffectiveRole(username)
	}
	userLevel := roleLevelOf(userRole)
	if userLevel == 0 {
		return false
	}
	for _, role := range allowedRoles {
		if roleLevelOf(role) > 0 && userLevel >= roleLevelOf(role) {
			return true
		}
	}
	return false
}

func (p *YnMApiPlugin) requireRole(handler http.HandlerFunc, allowedRoles ...string) http.HandlerFunc {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		username, ok := p.authenticate(w, r)
		if !ok {
			return
		}
		if !p.roleAllowed(r, username, allowedRoles, false) {
			p.logAudit(username, "🚫", r.RemoteAddr,
				fmt.Sprintf("Required: %v, path: %s", allowedRoles, r.URL.Path))
			http.Error(w, "Insufficient permissions", http.StatusForbidden)
			return
		}
		handler(w, r)
	})
}

func (p *YnMApiPlugin) requireGlobalRole(handler http.HandlerFunc, allowedRoles ...string) http.HandlerFunc {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		username, ok := p.authenticate(w, r)
		if !ok {
			return
		}
		// Owner-only felületek (WhatsApp console, AI providerek): csak
		// valódi session token, service identitás sosem.
		if r.Header.Get(headerAuthMethod) != "session" || !p.roleAllowed(r, username, allowedRoles, true) {
			p.logAudit(username, "🚫", r.RemoteAddr,
				fmt.Sprintf("Required global: %v, path: %s", allowedRoles, r.URL.Path))
			http.Error(w, "Insufficient permissions", http.StatusForbidden)
			return
		}
		handler(w, r)
	})
}

func (p *YnMApiPlugin) requireVIP(handler http.HandlerFunc) http.HandlerFunc {
	return p.requireRole(handler, "vip")
}

// requireRoleOrLocalhost: a név történeti (panel hívók), de localhost
// bypass már NINCS: loopbackról is service token vagy session token kell.
func (p *YnMApiPlugin) requireRoleOrLocalhost(handler http.HandlerFunc, allowedRoles ...string) http.HandlerFunc {
	if len(allowedRoles) == 0 {
		allowedRoles = []string{"user"}
	}
	return p.requireRole(handler, allowedRoles...)
}

// canManagePasswordFor: jelszót generálni/hozzáadni/törölni másnak csak
// admin/owner szabad; saját magának mindenki.
func (p *YnMApiPlugin) canManagePasswordFor(r *http.Request, target string) bool {
	caller := strings.TrimSpace(r.Header.Get("X-Username"))
	if caller == "" || strings.TrimSpace(target) == "" {
		return false
	}
	if strings.EqualFold(caller, target) {
		return true
	}
	return roleLevelOf(p.GetUserEffectiveRole(caller)) >= roleLevelOf("admin")
}
