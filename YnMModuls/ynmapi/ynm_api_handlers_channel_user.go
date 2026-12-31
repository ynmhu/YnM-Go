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

	_ "github.com/mattn/go-sqlite3"
)

func (p *YnMApiPlugin) handleChannelUsers(w http.ResponseWriter, r *http.Request) {
	db, err := p.getDB()
	if err != nil || db == nil {
		http.Error(w, "Database not available", http.StatusServiceUnavailable)
		return
	}

	username := r.Header.Get("X-Username")

	switch r.Method {
	case http.MethodGet:
		// Channel Users lista
		rows, err := db.Query(`
            SELECT 
                id,
                nick,
                hostmask,
                channel,
                role,
                auto_op,
                auto_voice,
                auto_halfop,
                created_at,
                added_by
            FROM channel_users
            WHERE (? >= 2 OR nick = ? COLLATE NOCASE)
            ORDER BY created_at DESC
        `, roleLevelOf(p.GetUserEffectiveRole(username)), username)
		if err != nil {
			http.Error(w, "Database error", http.StatusInternalServerError)
			return
		}
		defer rows.Close()

		var users []map[string]interface{}
		for rows.Next() {
			var id int
			var nick, hostmask, channel, role string
			var autoOp, autoVoice, autoHalfop bool
			var createdAt time.Time
			var addedBy sql.NullString

			if err := rows.Scan(&id, &nick, &hostmask, &channel, &role,
				&autoOp, &autoVoice, &autoHalfop, &createdAt, &addedBy); err != nil {
				continue
			}

			addedByStr := ""
			if addedBy.Valid {
				addedByStr = addedBy.String
			}

			users = append(users, map[string]interface{}{
				"id":          id,
				"nick":        nick,
				"hostmask":    hostmask,
				"channel":     channel,
				"role":        role,
				"auto_op":     autoOp,
				"auto_voice":  autoVoice,
				"auto_halfop": autoHalfop,
				"created_at":  createdAt.Format("2006-01-02 15:04:05"),
				"added_by":    addedByStr,
			})
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{
			"success":       true,
			"channel_users": users,
			"stats": map[string]interface{}{
				"total": len(users),
			},
		})

	case http.MethodPost:
		// Ugyanaz a jogellenőrzés, mint /channel-users/add (korábban
		// ez az út ellenőrzés nélkül szúrt be sort).
		p.handleChannelUsersAdd(w, r)

	case http.MethodDelete:
		// Ugyanaz a jogellenőrzés, mint /channel-users/delete.
		p.handleChannelUsersDelete(w, r)

	default:
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}

func (p *YnMApiPlugin) handleChannelUsersUpdate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	db, err := p.getDB()
	if err != nil || db == nil {
		http.Error(w, "Database not available", http.StatusServiceUnavailable)
		return
	}

	var req struct {
		ID          int         `json:"id"`
		Nick        string      `json:"nick"`
		Channel     string      `json:"channel"`
		Field       string      `json:"field"`
		Value       interface{} `json:"value"`
		CurrentUser string      `json:"current_user"`
		CurrentRole string      `json:"current_role"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid JSON", http.StatusBadRequest)
		return
	}

	if req.ID == 0 || req.Field == "" {
		http.Error(w, "ID and Field are required", http.StatusBadRequest)
		return
	}
	// ========== ✅ ÚJ: PERMISSION CHECK (a te CheckChannelUserPermission függvényeddel) ==========
	// Hívó kizárólag a middleware által ellenőrzött identitásból;
	// a body current_user/current_role mezői nem számítanak (spoof).
	currentNick := strings.TrimSpace(r.Header.Get("X-Username"))
	if currentNick == "" {
		http.Error(w, "User authentication required", http.StatusUnauthorized)
		return
	}
	currentRole := p.getUserRole(currentNick)

	// Use YOUR CheckChannelUserPermission function
	canEdit, reason := p.CheckChannelUserPermission(currentNick, currentRole, req.ID, "edit")
	if !canEdit {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusForbidden)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"success": false,
			"error":   "Permission denied",
			"message": reason,
			"details": map[string]interface{}{
				"user":      currentNick,
				"user_role": currentRole,
				"target_id": req.ID,
				"action":    "edit",
			},
		})
		return
	}
	// ========== PERMISSION CHECK VÉGE ==========
	// Szerep/auto-mode eszkaláció ellen: a beállított szerep szintje
	// nem haladhatja meg a hívó szintjét az adott csatornában, és
	// saját soron mod alatt auto_op/voice/halfop sem kapcsolható.
	{
		var tNick, tChannel string
		if err := db.QueryRow("SELECT nick, channel FROM channel_users WHERE id = ?", req.ID).Scan(&tNick, &tChannel); err == nil {
			callerChanLevel := roleLevelOf(p.GetEffectiveRole(currentNick, tChannel))
			if req.Field == "role" {
				newRole := strings.ToLower(strings.TrimSpace(fmt.Sprintf("%v", req.Value)))
				callerRole := strings.ToLower(p.GetEffectiveRole(currentNick, tChannel))
				var curRole string
				_ = db.QueryRow("SELECT role FROM channel_users WHERE id = ?", req.ID).Scan(&curRole)
				if curRole == "" {
					curRole = p.GetEffectiveRole(tNick, tChannel)
				}
				if !validRoleName(newRole) || !canGrantRole(callerRole, curRole, newRole) {
					http.Error(w, "Ilyen szerepet nem adhatsz ebben a csatornában", http.StatusForbidden)
					return
				}
			}
			if req.Field == "auto_op" || req.Field == "auto_voice" || req.Field == "auto_halfop" {
				// Automode ladder: admin sets operator/mod/vip,
				// operator sets mod/vip, mod sets vip, vip nobody
				// else; self always (admin/owner self up to +o).
				// Mode cap is the target rank maximum.
				callerRole := strings.ToLower(p.GetEffectiveRole(currentNick, tChannel))
				fieldRank := map[string]int{"auto_voice": 1, "auto_halfop": 2, "auto_op": 3}[req.Field]
				var targetRole string
				_ = db.QueryRow("SELECT role FROM channel_users WHERE id = ?", req.ID).Scan(&targetRole)
				if targetRole == "" {
					targetRole = p.GetEffectiveRole(tNick, tChannel)
				}
				targetMax := map[string]int{"vip": 1, "mod": 2, "operator": 3, "admin": 3, "owner": 3}[strings.ToLower(targetRole)]
				if grantRoleLevel(callerRole) == 0 || fieldRank > targetMax ||
					(!strings.EqualFold(tNick, currentNick) && grantRoleLevel(callerRole) <= grantRoleLevel(targetRole)) {
					http.Error(w, "Automode: csak magadnak vagy kisebb rangúnak, saját módodig", http.StatusForbidden)
					return
				}
			}
			if strings.EqualFold(tNick, currentNick) && callerChanLevel < roleLevelOf("mod") && req.Field == "role" {
				http.Error(w, "Saját jogaidat nem emelheted", http.StatusForbidden)
				return
			}
		}
	}
	// Engedélyezett mezők
	allowedFields := []string{"nick", "hostmask", "channel", "role", "auto_op", "auto_voice", "auto_halfop"}
	fieldAllowed := false
	for _, f := range allowedFields {
		if req.Field == f {
			fieldAllowed = true
			break
		}
	}

	if !fieldAllowed {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"success": false,
			"error":   fmt.Sprintf("Invalid field: %s", req.Field),
		})
		return
	}

	// Boolean mezők kezelése
	var value interface{}
	var boolValue bool = false

	if req.Field == "auto_op" || req.Field == "auto_voice" || req.Field == "auto_halfop" {
		// Próbáljuk bool-ként értelmezni
		switch v := req.Value.(type) {
		case bool:
			boolValue = v
			value = v
		case string:
			boolValue = strings.ToLower(v) == "true" || v == "1"
			value = boolValue
		case float64:
			boolValue = v == 1
			value = boolValue
		default:
			boolValue = false
			value = false
		}
	} else {
		// Szöveges mezők
		value = fmt.Sprintf("%v", req.Value)
	}

	// UPDATE végrehajtása
	query := fmt.Sprintf("UPDATE channel_users SET `%s` = ? WHERE id = ?", req.Field)
	result, err := db.Exec(query, value, req.ID)
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"success": false,
			"error":   fmt.Sprintf("Database error: %v", err),
		})
		return
	}

	rowsAffected, _ := result.RowsAffected()
	if rowsAffected == 0 {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"success": false,
			"error":   "Channel user not found",
		})
		return
	}

	// Panel automode sync: highest enabled flag wins, all off = off
	// (role default would otherwise switch it back on at join).
	if req.Field == "auto_op" || req.Field == "auto_voice" || req.Field == "auto_halfop" {
		var n, h, ch string
		var ao, av, ah bool
		if err := db.QueryRow("SELECT nick,hostmask,channel,auto_op,auto_voice,auto_halfop FROM channel_users WHERE id=?", req.ID).Scan(&n, &h, &ch, &ao, &av, &ah); err == nil {
			mode := "off"
			if av {
				mode = "+v"
			}
			if ah {
				mode = "+h"
			}
			if ao {
				mode = "+o"
			}
			server := ""
			if p.cfg != nil {
				server = p.cfg.TLSServerName
				if server == "" {
					server = p.cfg.Server
				}
			}
			_, _ = db.Exec(`CREATE TABLE IF NOT EXISTS automode_settings (server TEXT NOT NULL COLLATE NOCASE, channel TEXT NOT NULL COLLATE NOCASE, nick TEXT NOT NULL COLLATE NOCASE, hostmask TEXT NOT NULL DEFAULT '', mode TEXT NOT NULL, updated_by TEXT NOT NULL DEFAULT '', updated_at DATETIME DEFAULT CURRENT_TIMESTAMP, PRIMARY KEY(server,channel,nick))`)
			_, _ = db.Exec(`INSERT INTO automode_settings(server,channel,nick,hostmask,mode,updated_by,updated_at) VALUES(?,?,?,?,?,?,CURRENT_TIMESTAMP) ON CONFLICT(server,channel,nick) DO UPDATE SET hostmask=excluded.hostmask,mode=excluded.mode,updated_by=excluded.updated_by,updated_at=CURRENT_TIMESTAMP`,
				strings.ToLower(server), strings.ToLower(ch), n, h, mode, currentNick)
		}
	}

	// ========== IRC MODE PARANCS KÜLDÉSE ==========
	// ✅ FIX: Lekérjük a nick-et és channel-t az adatbázisból
	var dbNick, dbChannel string
	err = db.QueryRow("SELECT nick, channel FROM channel_users WHERE id = ?", req.ID).
		Scan(&dbNick, &dbChannel)

	if err == nil && p.client != nil && p.client.IsConnected() {
		// Auto mode mezők kezelése
		if req.Field == "auto_voice" {
			if boolValue {
				// Auto voice bekapcsolva -> +v küldése
				p.client.SendRaw(fmt.Sprintf("MODE %s +v %s", dbChannel, dbNick))
				fmt.Printf("[YnMApi] ✅ Auto voice enabled, sent: MODE %s +v %s\n",
					dbChannel, dbNick)
			} else {
				// Auto voice kikapcsolva -> -v küldése
				p.client.SendRaw(fmt.Sprintf("MODE %s -v %s", dbChannel, dbNick))
				fmt.Printf("[YnMApi] ❌ Auto voice disabled, sent: MODE %s -v %s\n",
					dbChannel, dbNick)
			}
		} else if req.Field == "auto_op" {
			if boolValue {
				// Auto op bekapcsolva -> +o küldése
				p.client.SendRaw(fmt.Sprintf("MODE %s +o %s", dbChannel, dbNick))
				fmt.Printf("[YnMApi] ✅ Auto op enabled, sent: MODE %s +o %s\n",
					dbChannel, dbNick)
			} else {
				// Auto op kikapcsolva -> -o küldése
				p.client.SendRaw(fmt.Sprintf("MODE %s -o %s", dbChannel, dbNick))
				fmt.Printf("[YnMApi] ❌ Auto op disabled, sent: MODE %s -o %s\n",
					dbChannel, dbNick)
			}
		} else if req.Field == "auto_halfop" {
			if boolValue {
				// Auto halfop bekapcsolva -> +h küldése
				p.client.SendRaw(fmt.Sprintf("MODE %s +h %s", dbChannel, dbNick))
				fmt.Printf("[YnMApi] ✅ Auto halfop enabled, sent: MODE %s +h %s\n",
					dbChannel, dbNick)
			} else {
				// Auto halfop kikapcsolva -> -h küldése
				p.client.SendRaw(fmt.Sprintf("MODE %s -h %s", dbChannel, dbNick))
				fmt.Printf("[YnMApi] ❌ Auto halfop disabled, sent: MODE %s -h %s\n",
					dbChannel, dbNick)
			}
		}
	} else if err != nil {
		fmt.Printf("[YnMApi] ⚠️ Could not fetch nick/channel for ID %d: %v\n", req.ID, err)
	} else if p.client == nil || !p.client.IsConnected() {
		fmt.Printf("[YnMApi] ⚠️ IRC client not connected, skipping MODE command\n")
	}
	// ========== IRC MODE PARANCS VÉGE ==========

	username := r.Header.Get("X-Username")
	if username == "" {
		username = "system"
	}

	p.logAudit(username, "🔄 CHANNEL_USER_UPDATED", r.RemoteAddr,
		fmt.Sprintf("ID: %d, Field: %s = %v", req.ID, req.Field, value))

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"success": true,
		"message": "Channel user updated successfully",
		"data": map[string]interface{}{
			"id":            req.ID,
			"field":         req.Field,
			"value":         value,
			"affected_rows": rowsAffected,
		},
		"bot_action": map[string]interface{}{
			"action":        "channel_user_updated",
			"message":       fmt.Sprintf("Updated %s for %s in %s", req.Field, dbNick, dbChannel),
			"irc_mode_sent": p.client != nil,
		},
	})
}

func getBotActionMessage(success bool, action string) string {
	if success {
		switch action {
		case "join":
			return "Bot successfully joined the channel"
		case "part":
			return "Bot successfully left the channel"
		default:
			return "Bot action completed"
		}
	}
	return "Bot action failed - IRC not connected"
}

// handleChannelUsersAdd - Channel user hozzáadása
func (p *YnMApiPlugin) handleChannelUsersAdd(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	db, err := p.getDB()
	if err != nil || db == nil {
		http.Error(w, "Database not ready", http.StatusServiceUnavailable)
		return
	}

	var req ChannelUserRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	if req.Nick == "" || req.Channel == "" {
		http.Error(w, "Missing required fields: nick and channel", http.StatusBadRequest)
		return
	}

	// létezik-e már?
	var existingID int
	err = db.QueryRow(
		"SELECT id FROM channel_users WHERE nick = ? AND channel = ?",
		req.Nick, req.Channel,
	).Scan(&existingID)
	if err == nil {
		http.Error(w, "User already exists in this channel", http.StatusConflict)
		return
	}

	if req.Role == "" {
		req.Role = "vip"
	}

	autoOp := false
	if req.AutoOp != nil {
		autoOp = *req.AutoOp
	}
	autoVoice := false
	if req.AutoVoice != nil {
		autoVoice = *req.AutoVoice
	}
	autoHalfop := false
	if req.AutoHalfop != nil {
		autoHalfop = *req.AutoHalfop
	}

	// Hozzáadó kizárólag az ellenőrzött identitás; body added_by nem számít.
	addedBy := strings.TrimSpace(r.Header.Get("X-Username"))
	if strings.TrimSpace(addedBy) == "" {
		http.Error(w, "User authentication required", http.StatusUnauthorized)
		return
	}
	// ===== PERMISSION: ki milyen local role-t adhat =====
	requestedRole := strings.ToLower(strings.TrimSpace(req.Role))
	if !validRoleName(requestedRole) {
		http.Error(w, "Invalid role", http.StatusBadRequest)
		return
	}
	req.Role = requestedRole
	// globális role (rendszer jog)
	globalRole := strings.ToLower(strings.TrimSpace(p.getUserRole(addedBy)))

	// local role (az adott csatornában milyen)
	channelName := strings.TrimSpace(req.Channel)
	currentChannelRole := strings.ToLower(strings.TrimSpace(p.GetUserChannelRole(addedBy, channelName)))
	// Grant ladder on the stronger of global/local role:
	// admin -> operator/mod/vip, operator -> mod/vip, mod -> vip,
	// vip/user -> nobody; only owner assigns admin/owner.
	callerRole := globalRole
	if grantRoleLevel(currentChannelRole) > grantRoleLevel(callerRole) {
		callerRole = currentChannelRole
	}
	if !canGrantRole(callerRole, "", requestedRole) {
		http.Error(w, "Ilyen szerepet nem adhatsz (jogadás: admin>operator>mod>vip)", http.StatusForbidden)
		return
	}
	// ===== PERMISSION END =====
	stmt, err := db.Prepare(`
        INSERT INTO channel_users
        (nick, hostmask, channel, role, auto_op, auto_voice, auto_halfop, created_at, added_by)
        VALUES (?, ?, ?, ?, ?, ?, ?, datetime('now'), ?)
    `)
	if err != nil {
		http.Error(w, "Database error", http.StatusInternalServerError)
		return
	}
	defer stmt.Close()

	result, err := stmt.Exec(
		req.Nick,
		req.Hostmask,
		req.Channel,
		req.Role,
		autoOp,
		autoVoice,
		autoHalfop,
		addedBy,
	)
	if err != nil {
		http.Error(w, "Failed to add user to channel", http.StatusInternalServerError)
		return
	}

	id, _ := result.LastInsertId()

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"success": true,
		"message": "User added to channel successfully",
		"id":      id,
		"data": map[string]interface{}{
			"nick":        req.Nick,
			"channel":     req.Channel,
			"role":        req.Role,
			"auto_op":     autoOp,
			"auto_voice":  autoVoice,
			"auto_halfop": autoHalfop,
			"added_by":    addedBy,
		},
	})
}

// handleChannelUsersDelete - Channel user törlése
func (p *YnMApiPlugin) handleChannelUsersDelete(w http.ResponseWriter, r *http.Request) {
	if !p.isDatabaseReady() {
		http.Error(w, "Database not ready", http.StatusServiceUnavailable)
		return
	}

	if r.Method != http.MethodPost && r.Method != http.MethodDelete {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var req ChannelUserDeleteRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	if req.ID == 0 {
		http.Error(w, "Missing ID", http.StatusBadRequest)
		return
	}

	// Hívó kizárólag a middleware által ellenőrzött identitásból;
	// body current_user/role mezők nem számítanak (spoof).
	currentNick := strings.TrimSpace(r.Header.Get("X-Username"))
	if currentNick == "" {
		http.Error(w, "User authentication required", http.StatusUnauthorized)
		return
	}
	currentRole := p.getUserRole(currentNick)

	// Permission check (a te CheckChannelUserPermission függvényeddel)
	canDelete, reason := p.CheckChannelUserPermission(currentNick, currentRole, req.ID, "delete")
	if !canDelete {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusForbidden)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"success": false,
			"error":   "Permission denied",
			"message": reason,
		})
		return
	}

	// ========== PERMISSION CHECK VÉGE ==========

	// Ellenőrizzük, hogy létezik-e
	var nick, channel, addedBy string
	db, derr := p.getDB()
	if derr != nil || db == nil {
		http.Error(w, "Database not ready", http.StatusServiceUnavailable)
		return
	}
	err := db.QueryRow("SELECT nick, channel, added_by FROM channel_users WHERE id = ?", req.ID).
		Scan(&nick, &channel, &addedBy)
	if err != nil {
		if err == sql.ErrNoRows {
			http.Error(w, "Channel user not found", http.StatusNotFound)
		} else {
			http.Error(w, "Database error", http.StatusInternalServerError)
		}
		return
	}

	// ✅ TÉNYLEGES DELETE az adatbázisból
	stmt, err := db.Prepare("DELETE FROM channel_users WHERE id = ?")
	if err != nil {
		http.Error(w, "Database error", http.StatusInternalServerError)
		return
	}
	defer stmt.Close()

	result, err := stmt.Exec(req.ID)
	if err != nil {
		http.Error(w, "Failed to delete user from channel", http.StatusInternalServerError)
		return
	}

	rowsAffected, _ := result.RowsAffected()
	if rowsAffected == 0 {
		http.Error(w, "No user deleted", http.StatusNotFound)
		return
	}

	// Audit log
	p.logAudit(currentNick, "🗑️", "",
		fmt.Sprintf("Deleted %s from %s (ID: %d, Added by: %s)",
			nick, channel, req.ID, addedBy))

	// Sikeres válasz
	response := map[string]interface{}{
		"success": true,
		"message": "User removed from channel successfully",
		"deleted": map[string]interface{}{
			"id":         req.ID,
			"nick":       nick,
			"channel":    channel,
			"added_by":   addedBy,
			"deleted_by": currentNick,
		},
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(response)
}
