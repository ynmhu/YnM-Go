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
	"database/sql"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"

	"git.ynm.hu/markus/YnM-Go/YnMDb"
	"git.ynm.hu/markus/YnM-Go/YnMDebug"
	"git.ynm.hu/markus/YnM-Go/internal/privatwatch"
)

// notifyWebLogin: panel/weboldal belépés jelzése a private watch
// szobába (Márkus, 2026-12-31). Csak a panel saját hívására megy
// (érvényes service token), külső API/APK auth nem riaszt.
// Jelszó/token/session soha nem kerül az üzenetbe.
func (p *YnMApiPlugin) notifyWebLogin(r *http.Request, username, role, method string, success bool, clientIP string) {
	// OAuth úton a service token fejléc már törölve van a híváskor,
	// ott a handler maga ellenőrizte (loopback + token) belépés előtt.
	if p.client == nil || (method != "oauth" && !p.validServiceToken(r)) {
		return
	}
	privatwatch.NotifyWebLogin(privatwatch.WebLoginEvent{
		Username: username, Role: role, Method: method,
		Success: success, IP: clientIP,
	}, p.client.SendMessageDirectNoRelay, func(ch string) bool {
		if p.client.InChannel(ch) {
			return true
		}
		p.client.Join(ch)
		return false
	})
}

func (p *YnMApiPlugin) handleAuth(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Only POST requests", http.StatusMethodNotAllowed)
		return
	}

	var req AuthRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid JSON", http.StatusBadRequest)
		return
	}

	clientIP := r.RemoteAddr
	if forwarded := r.Header.Get("X-Forwarded-For"); forwarded != "" {
		clientIP = forwarded
	}

	success := p.validatePassword(req.Username, req.Password)
	YnMDebug.AuthAttempt("Web", req.Username, len(req.Password), clientIP, success)
	response := AuthResponse{Success: success}

	if success {
		role := p.getUserRole(req.Username)
		userID := p.getUserID(req.Username) // ✅ ÚJ - user ID lekérése
		token := p.generateSessionToken(req.Username)

		response.Message = "Login successful"
		response.Token = token
		response.ExpiresIn = sessionLifetimeSeconds(p)
		response.Role = role
		response.Username = req.Username
		response.UserID = userID // ✅ ÚJ

		p.updateLastLogin(req.Username)
		p.logAudit(req.Username, "✅", clientIP, fmt.Sprintf("Role: %s", role))
		p.notifyWebLogin(r, req.Username, role, "panel", true, clientIP)
	} else {
		response.Message = "Invalid username or password"
		p.logAudit(req.Username, "❌", clientIP, "Invalid credentials")
		p.notifyWebLogin(r, req.Username, "", "panel", false, clientIP)
	}

	w.Header().Set("Content-Type", "application/json")
	if !success {
		w.WriteHeader(http.StatusUnauthorized)
	}
	json.NewEncoder(w).Encode(response)
}

// isLoopbackRemoteAddr: csak valódi loopback forrás (RemoteAddr alapján,
// X-Forwarded-For szándékosan nem számít).
func isLoopbackRemoteAddr(remoteAddr string) bool {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		host = remoteAddr
	}
	host = strings.Trim(host, "[]")
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// handleAuthOAuth: Authentik OAuth belépés a panel PHP felől.
// CSAK loopbackról hívható (a panel szerveroldalon, Authentik userinfo
// ellenőrzése után hívja); jelszót nem kér, meglévő bot usert követel.
func (p *YnMApiPlugin) handleAuthOAuth(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		json.NewEncoder(w).Encode(AuthResponse{Success: false, Message: "Only POST requests"})
		return
	}
	// Loopback önmagában nem elég: a panel service tokenje is kell,
	// különben bármely helyi folyamat jelszó nélkül sessiont kapna.
	if !isLoopbackRemoteAddr(r.RemoteAddr) || !p.validServiceToken(r) {
		p.logAudit("", "🚫 OAUTH_DENIED", r.RemoteAddr, "OAuth auth requires loopback + service token")
		w.WriteHeader(http.StatusForbidden)
		json.NewEncoder(w).Encode(AuthResponse{Success: false, Message: "OAuth auth is only available from the panel"})
		return
	}
	r.Header.Del(headerServiceToken)
	r.Header.Del("X-Username")
	r.Header.Del("X-User-Role")
	var req struct {
		Username string `json:"username"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(AuthResponse{Success: false, Message: "Invalid JSON"})
		return
	}
	username := strings.TrimSpace(req.Username)
	if username == "" || len(username) > 64 {
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(AuthResponse{Success: false, Message: "Username required"})
		return
	}
	db, err := p.getDB()
	if err != nil || db == nil {
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(AuthResponse{Success: false, Message: "Database not available"})
		return
	}
	var userID int
	var canonicalNick, role string
	err = db.QueryRow(`
        SELECT id, nick, role FROM users WHERE nick = ? COLLATE NOCASE
    `, username).Scan(&userID, &canonicalNick, &role)
	if err != nil {
		p.logAudit(username, "❌ OAUTH", r.RemoteAddr, "OAuth login rejected: no such bot user")
		p.notifyWebLogin(r, username, "", "oauth", false, r.RemoteAddr)
		w.WriteHeader(http.StatusUnauthorized)
		json.NewEncoder(w).Encode(AuthResponse{Success: false, Message: "No bot user for this YnM Auth account"})
		return
	}
	token := p.generateSessionToken(canonicalNick)
	if token == "" {
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(AuthResponse{Success: false, Message: "Session creation failed"})
		return
	}
	p.updateLastLogin(canonicalNick)
	p.logAudit(canonicalNick, "✅ OAUTH", r.RemoteAddr, fmt.Sprintf("OAuth login via YnM Auth, Role: %s", role))
	p.notifyWebLogin(r, canonicalNick, role, "oauth", true, r.RemoteAddr)
	json.NewEncoder(w).Encode(AuthResponse{
		Success:   true,
		Message:   "OAuth login successful",
		Token:     token,
		ExpiresIn: sessionLifetimeSeconds(p),
		Role:      role,
		Username:  canonicalNick,
		UserID:    userID,
	})
}

// ✅ ÚJ függvény - user ID lekérése
func (p *YnMApiPlugin) getUserID(username string) int {
	db, err := p.getDB()
	if err != nil || db == nil {
		return 0
	}

	var id int
	err = db.QueryRow(`
        SELECT id FROM users WHERE nick = ? COLLATE NOCASE
    `, username).Scan(&id)
	if err != nil {
		return 0
	}
	return id
}

func sessionLifetimeSeconds(p *YnMApiPlugin) int64 {
	cfg := p.GetConfig()
	if cfg.YnM.Session.Lifetime > 0 {
		return int64(cfg.YnM.Session.Lifetime)
	}
	return 86400
}

func (p *YnMApiPlugin) generateSessionToken(username string) string {
	db, err := p.getDB()
	if err != nil || db == nil {
		fmt.Printf("[YnMApI] Cannot generate session token: database not ready (%v)\n", err)
		return ""
	}

	cfg := p.GetConfig()
	token := generateSecretKey()
	expiresAt := time.Now().Add(time.Duration(cfg.YnM.Session.Lifetime) * time.Second)

	_, err = db.Exec(`
        INSERT OR REPLACE INTO web_sessions (token, username, created_at, expires_at)
        VALUES (?, ?, ?, ?)
    `, token, username, time.Now(), expiresAt)
	if err != nil {
		fmt.Printf("[YnMApI] Session storage error: %v\n", err)
		return ""
	}

	return token
}

func (p *YnMApiPlugin) validateSessionToken(token string) string {
	db, err := p.getDB()
	if err != nil || db == nil {
		return ""
	}

	var username string
	err = db.QueryRow(`
        SELECT username FROM web_sessions
        WHERE token = ? AND expires_at > ?
    `, token, time.Now()).Scan(&username)
	if err != nil {
		return ""
	}

	return username
}

func (p *YnMApiPlugin) updateLastLogin(username string) {
	db, err := p.getDB()
	if err != nil || db == nil {
		return
	}

	_, err = db.Exec(`
        UPDATE users SET last_login = ? WHERE nick = ? COLLATE NOCASE
    `, time.Now(), username)
	if err != nil {
		fmt.Printf("[YnMApI] Failed to update last login: %v\n", err)
	}
}

func (p *YnMApiPlugin) getUserRole(username string) string {
	db, err := p.getDB()
	if err != nil || db == nil {
		return "user"
	}

	var role string
	err = db.QueryRow(`
        SELECT role FROM users WHERE nick = ? COLLATE NOCASE
    `, username).Scan(&role)
	if err != nil {
		return "user"
	}
	return role
}

func (p *YnMApiPlugin) getUserProfile(username string) (*UserProfile, error) {
	db, err := p.getDB()
	if err != nil || db == nil {
		return nil, fmt.Errorf("database not available: %w", err)
	}

	var profile UserProfile
	var email, lang sql.NullString
	var lastLogin sql.NullTime

	err = db.QueryRow(`
        SELECT nick, COALESCE(email, ''), role, COALESCE(lang, 'en'), last_login
        FROM users WHERE nick = ? COLLATE NOCASE
    `, username).Scan(&profile.Username, &email, &profile.Role, &lang, &lastLogin)
	if err != nil {
		return nil, fmt.Errorf("user not found")
	}

	if email.Valid {
		profile.Email = email.String
	}
	if lang.Valid {
		profile.Language = lang.String
	} else {
		profile.Language = "en"
	}
	if lastLogin.Valid {
		profile.LastLogin = lastLogin.Time
	}

	return &profile, nil
}

func (p *YnMApiPlugin) updateUserProfile(username string, update UserProfileUpdate) error {
	db, err := p.getDB()
	if err != nil || db == nil {
		return fmt.Errorf("database not available: %w", err)
	}

	setParts := []string{}
	args := []interface{}{}

	if update.Email != nil {
		setParts = append(setParts, "email = ?")
		args = append(args, *update.Email)
	}
	if update.Lang != nil {
		setParts = append(setParts, "lang = ?")
		args = append(args, *update.Lang)
	}
	if update.MyChar != nil {
		setParts = append(setParts, "mychar = ?")
		args = append(args, *update.MyChar)
	}
	if update.ReplyMode != nil {
		normalized := YnMDb.NormalizeReplyMode(*update.ReplyMode)
		if normalized == "" {
			return fmt.Errorf("invalid reply_mode: %s", *update.ReplyMode)
		}
		setParts = append(setParts, "reply_mode = ?")
		args = append(args, normalized)
	}
	if update.Welcome != nil {
		setParts = append(setParts, "welcome = ?")
		args = append(args, *update.Welcome)
	}
	if update.Website != nil {
		setParts = append(setParts, "website = ?")
		args = append(args, *update.Website)
	}
	if update.DiscordID != nil {
		setParts = append(setParts, "discord_id = ?")
		args = append(args, *update.DiscordID)
	}
	if update.TelegramID != nil {
		setParts = append(setParts, "telegram_id = ?")
		args = append(args, *update.TelegramID)
	}
	if update.Facebook != nil {
		setParts = append(setParts, "facebook = ?")
		args = append(args, *update.Facebook)
	}

	if len(setParts) == 0 {
		fmt.Printf("[YnMApI] ⚠️ No fields to update\n")
		return nil
	}

	args = append(args, username)
	query := fmt.Sprintf("UPDATE users SET %s WHERE nick = ?", strings.Join(setParts, ", "))

	fmt.Printf("[YnMApI] 🔧 Executing: %s\n", query)
	fmt.Printf("[YnMApI] 📊 Args: %+v\n", args)

	result, err := db.Exec(query, args...)
	if err != nil {
		fmt.Printf("[YnMApI] ❌ Update error: %v\n", err)
		return err
	}

	rowsAffected, _ := result.RowsAffected()
	fmt.Printf("[YnMApI] ✅ Rows affected: %d\n", rowsAffected)

	return nil
}
