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
	"net/http"
	"strings"
	"time"
	"unicode"

	_ "github.com/mattn/go-sqlite3"
)

// writeBanJSON egységes JSON választ küld (a panel adapter success/error mezőt vár).
func writeBanJSON(w http.ResponseWriter, status int, payload map[string]interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(payload)
}

func canModifyChannelBans(role string) bool {
	return role == "owner" || role == "admin" || role == "mod"
}

// handleChannelsBans - GET /channels/bans
// Összes csatorna aktív banjai (admin/owner mindent lát, más csak a saját
// csatornáit, ugyanúgy mint a channels/mode végpontnál).
func (p *YnMApiPlugin) handleChannelsBans(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeBanJSON(w, http.StatusMethodNotAllowed, map[string]interface{}{
			"success": false, "error": "Method not allowed",
		})
		return
	}

	db, err := p.getDB()
	if err != nil || db == nil {
		writeBanJSON(w, http.StatusServiceUnavailable, map[string]interface{}{
			"success": false, "error": "Database not available",
		})
		return
	}

	username := strings.TrimSpace(r.Header.Get("X-Username"))
	if username == "" {
		writeBanJSON(w, http.StatusUnauthorized, map[string]interface{}{
			"success": false, "error": "User authentication required",
		})
		return
	}

	globalRole := strings.ToLower(strings.TrimSpace(p.getUserRole(username)))
	canEdit := canModifyChannelBans(globalRole)

	query := `
		SELECT id, channel, mask, set_by, reason, created_at, expires_at, active
		FROM channel_bans
		WHERE active = 1
			AND (expires_at IS NULL OR expires_at > CURRENT_TIMESTAMP)
	`
	args := []interface{}{}

	if globalRole != "admin" && globalRole != "owner" {
		query += `
			AND channel IN (
				SELECT DISTINCT channel
				FROM channel_users
				WHERE nick = ? COLLATE NOCASE
			)
		`
		args = append(args, username)
	}

	query += ` ORDER BY channel COLLATE NOCASE ASC, created_at DESC`

	rows, err := db.Query(query, args...)
	if err != nil {
		writeBanJSON(w, http.StatusInternalServerError, map[string]interface{}{
			"success": false, "error": "Database error: " + err.Error(),
		})
		return
	}
	defer rows.Close()

	bans := []map[string]interface{}{}
	for rows.Next() {
		var id int
		var active bool
		var channel, mask, setBy string
		var reason, createdAt, expiresAt sql.NullString

		if err := rows.Scan(&id, &channel, &mask, &setBy, &reason, &createdAt, &expiresAt, &active); err != nil {
			fmt.Printf("[YnMApI] ERROR scanning channel_bans row: %v\n", err)
			continue
		}

		bans = append(bans, map[string]interface{}{
			"id":         id,
			"channel":    channel,
			"mask":       mask,
			"set_by":     setBy,
			"reason":     reason.String,
			"created_at": createdAt.String,
			"expires_at": expiresAt.String,
			"active":     active,
			"can_edit":   canEdit,
		})
	}
	if err := rows.Err(); err != nil {
		writeBanJSON(w, http.StatusInternalServerError, map[string]interface{}{
			"success": false, "error": "Database error: " + err.Error(),
		})
		return
	}

	writeBanJSON(w, http.StatusOK, map[string]interface{}{
		"success":  true,
		"bans":     bans,
		"can_edit": canEdit,
		"total":    len(bans),
	})
}

// validBanToken ellenőrzi, hogy a channel/mask biztonságosan beilleszthető-e
// egy IRC MODE parancsba (nincs whitespace / vezérlőkarakter).
func validBanToken(s string) bool {
	if s == "" || len(s) > 255 {
		return false
	}
	for _, ch := range s {
		if unicode.IsSpace(ch) || unicode.IsControl(ch) {
			return false
		}
	}
	return true
}

// handleChannelBanRemove - POST /channels/ban-remove {channel, mask}
// DB-ben inaktiválja a bant és IRC-n MODE <channel> -b <mask> parancsot küld.
// Csak mod/admin/owner (a localhost bypass miatt itt is ellenőrizzük).
func (p *YnMApiPlugin) handleChannelBanRemove(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeBanJSON(w, http.StatusMethodNotAllowed, map[string]interface{}{
			"success": false, "error": "Method not allowed",
		})
		return
	}

	db, err := p.getDB()
	if err != nil || db == nil {
		writeBanJSON(w, http.StatusServiceUnavailable, map[string]interface{}{
			"success": false, "error": "Database not available",
		})
		return
	}

	username := strings.TrimSpace(r.Header.Get("X-Username"))
	if username == "" {
		writeBanJSON(w, http.StatusUnauthorized, map[string]interface{}{
			"success": false, "error": "User authentication required",
		})
		return
	}

	globalRole := strings.ToLower(strings.TrimSpace(p.getUserRole(username)))
	if !canModifyChannelBans(globalRole) {
		writeBanJSON(w, http.StatusForbidden, map[string]interface{}{
			"success": false, "error": "Only Mod/Admin/Owner can remove channel bans",
		})
		return
	}

	var req struct {
		Channel string `json:"channel"`
		Mask    string `json:"mask"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeBanJSON(w, http.StatusBadRequest, map[string]interface{}{
			"success": false, "error": "Invalid JSON",
		})
		return
	}
	req.Channel = strings.TrimSpace(req.Channel)
	req.Mask = strings.TrimSpace(req.Mask)

	if !validBanToken(req.Channel) || !(strings.HasPrefix(req.Channel, "#") || strings.HasPrefix(req.Channel, "&")) {
		writeBanJSON(w, http.StatusBadRequest, map[string]interface{}{
			"success": false, "error": "Valid channel name is required",
		})
		return
	}
	if !validBanToken(req.Mask) {
		writeBanJSON(w, http.StatusBadRequest, map[string]interface{}{
			"success": false, "error": "Valid ban mask is required",
		})
		return
	}

	// Ha nem admin/owner, csak olyan csatornáról vehet le bant, ahol tag.
	if globalRole != "admin" && globalRole != "owner" {
		var count int
		err := db.QueryRow(`
			SELECT COUNT(*)
			FROM channel_users
			WHERE nick = ? COLLATE NOCASE
			AND channel = ? COLLATE NOCASE
		`, username, req.Channel).Scan(&count)
		if err != nil || count == 0 {
			writeBanJSON(w, http.StatusForbidden, map[string]interface{}{
				"success": false, "error": "You don't have access to this channel",
			})
			return
		}
	}

	// DB: ban inaktiválása (YnMDb.RemoveChannelBan megfelelője)
	result, err := db.Exec(`
		UPDATE channel_bans SET active = 0
		WHERE channel = ? COLLATE NOCASE AND mask = ? AND active = 1
	`, req.Channel, req.Mask)
	if err != nil {
		writeBanJSON(w, http.StatusInternalServerError, map[string]interface{}{
			"success": false, "error": "Failed to remove ban: " + err.Error(),
		})
		return
	}
	affected, _ := result.RowsAffected()
	if affected == 0 {
		writeBanJSON(w, http.StatusNotFound, map[string]interface{}{
			"success": false, "error": "Active ban not found for this channel and mask",
		})
		return
	}

	// IRC: MODE <channel> -b <mask> (ugyanúgy, mint a mode-update)
	botSuccess := false
	botMessage := "IRC bot not connected, ban removed from database only"
	if p.client != nil && p.client.IsConnected() {
		modeCommand := fmt.Sprintf("MODE %s -b %s", req.Channel, req.Mask)
		if err := p.client.SendRaw(modeCommand); err != nil {
			botMessage = "Failed to send MODE -b to IRC: " + err.Error()
		} else {
			botSuccess = true
			botMessage = fmt.Sprintf("Ban removed in %s: %s", req.Channel, req.Mask)
			time.Sleep(300 * time.Millisecond)
		}
	}

	p.logAudit(username, "🚫 BAN_REMOVED", r.RemoteAddr,
		fmt.Sprintf("Channel: %s, Mask: %s, IRC: %v", req.Channel, req.Mask, botSuccess))

	writeBanJSON(w, http.StatusOK, map[string]interface{}{
		"success":    true,
		"message":    botMessage,
		"channel":    req.Channel,
		"mask":       req.Mask,
		"bot_action": botSuccess,
	})
}
