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
	"fmt"
	"regexp"
	"strings"
	"time"

	_ "github.com/mattn/go-sqlite3"
)

func (p *YnMApiPlugin) logAudit(username, action, ipAddress, details string) {
	db, err := p.getDB()
	if err != nil || db == nil {
		fmt.Printf("[YnMApI] Audit log skipped: database not ready (user: %s, action: %s, err: %v)\n",
			username, action, err)
		return
	}

	_, err = db.Exec(`
        INSERT INTO web_logs (username, action, ip_address, timestamp, details)
        VALUES (?, ?, ?, ?, ?)
    `, username, action, ipAddress, time.Now(), details)

	if err != nil {
		fmt.Printf("[YnMApI] Audit log error: %v\n", err)
	}
	// Owner/admin panel-módosítások console szobába is (egy mentés =
	// egy üzenet, jelszó/token/telefon nélkül). Login/auth/denied nem megy.
	if auditConsoleWorthy(action) {
		p.consoleMsg(auditConsoleText(username, action, details))
	}
}

var (
	auditPhoneRe = regexp.MustCompile(`\+\d[\d\s-]{6,}\d`)
	auditJIDRe   = regexp.MustCompile(`\d{7,}@(s\.whatsapp\.net|lid)`)
	auditEmailRe = regexp.MustCompile(`[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}`)
	auditHexRe   = regexp.MustCompile(`\b[0-9a-fA-F]{32,}\b`)
)

// auditSanitize: titok/telefon/JID/email nem kerülhet console-ba.
func auditSanitize(s string) string {
	s = auditJIDRe.ReplaceAllString(s, "[JID]")
	s = auditPhoneRe.ReplaceAllString(s, "[telefonszám]")
	s = auditEmailRe.ReplaceAllString(s, "[email]")
	s = auditHexRe.ReplaceAllString(s, "[token]")
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	return strings.TrimSpace(s)
}

func auditConsoleWorthy(action string) bool {
	a := strings.ToUpper(action)
	for _, bad := range []string{"DENIED", "FAILED", "OAUTH", "INVALID", "🚫", "❌", "✅", "🔑"} {
		if strings.Contains(a, bad) {
			return false
		}
	}
	for _, ok := range []string{"UPDATED", "ADDED", "DELETED", "SETTINGS", "RESTART",
		"RELOAD", "RECONNECT", "TOGGLE", "MAP", "FACEBOOK", "WHATSAPP_",
		"MAINBOT", "PLUGIN", "MODE_", "TOPIC_", "BAN_", "PROFILE", "AVATAR",
		"SMTP", "CHANNEL_", "USER_", "IRC_JOIN", "IRC_PART", "IRC_SEND"} {
		if strings.Contains(a, ok) {
			return true
		}
	}
	return false
}

func auditConsoleText(username, action, details string) string {
	if username == "" {
		username = "owner"
	}
	text := fmt.Sprintf("⚙️ %s panel: %s — %s", username,
		auditSanitize(action), auditSanitize(details))
	if r := []rune(text); len(r) > 420 {
		text = string(r[:420]) + "…"
	}
	return text
}

func (p *YnMApiPlugin) GetAuditLog(limit int) ([]map[string]interface{}, error) {
	db, err := p.getDB()
	if err != nil || db == nil {
		return nil, fmt.Errorf("database not available: %w", err)
	}

	rows, err := db.Query(`
        SELECT username, action, ip_address, timestamp, details
        FROM web_logs
        ORDER BY timestamp DESC
        LIMIT ?
    `, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var logs []map[string]interface{}
	for rows.Next() {
		var username, action, ipAddress, details string
		var timestamp time.Time

		if err := rows.Scan(&username, &action, &ipAddress, &timestamp, &details); err != nil {
			continue
		}

		logs = append(logs, map[string]interface{}{
			"username":   username,
			"action":     action,
			"ip_address": ipAddress,
			"timestamp":  timestamp.Format("2006-01-02 15:04:05"),
			"details":    details,
		})
	}

	return logs, nil
}
