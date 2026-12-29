// ==================================================
//  Szerzői jog © 2025 Markus (markus@ynm.hu)
//  https://ynm.hu   – főoldal
//  https://forum.ynm.hu   – hivatalos fórum
//  https://bot.ynm.hu     – bot oldala és dokumentáció
//
//  Minden jog fenntartva. A kód Markus tulajdona, tilos terjeszteni vagy
//  módosítani a szerző írásos engedélye nélkül.
//
//  Ez a fájl a YnM-Go IRC-bot rendszerének része.
// ==================================================
package ynmapi

import (
    "encoding/json"
    "fmt"
    "net/http"
	"database/sql"
    "time"
	"strings"
    "crypto/md5"
    "encoding/hex"

    "git.ynm.hu/markus/YnM-Go/YnMModuls/whatsapp"
)

// whatsappPhoneForNick returns the WhatsApp phone mapped to nick.
// Private data: only call for admin/owner callers, never log it.
func whatsappPhoneForNick(nick string) (string, bool) {
    if plugin := whatsapp.Console(); plugin != nil {
        return plugin.PhoneForNick(nick)
    }
    return whatsapp.LookupPhoneForNick(whatsapp.DefaultConfigPath, nick)
}

// normalizeWhatsAppPhoneInput strips formatting, returns digits only.
func normalizeWhatsAppPhoneInput(s string) (string, bool) {
    var b strings.Builder
    for _, r := range s {
        if r >= '0' && r <= '9' {
            b.WriteRune(r)
        }
    }
    digits := strings.TrimPrefix(b.String(), "00")
    if len(digits) < 7 || len(digits) > 15 {
        return "", false
    }
    return digits, true
}

func (p *YnMApiPlugin) handleStats(w http.ResponseWriter, r *http.Request) {
    w.Header().Set("Content-Type", "application/json")
    
    stats := map[string]interface{}{
        "total_requests": 123,       // lekérhető adatbázisból
        "unique_users":   45,        // lekérhető adatbázisból
        "success_rate":   98,        // számított érték
        "recent_users": []map[string]string{
            {"username": "Markus", "last_seen": "2025-09-07 14:00"},
        },
    }
    
    json.NewEncoder(w).Encode(stats)
}
func (p *YnMApiPlugin) handleAudit(w http.ResponseWriter, r *http.Request) {
    limitStr := r.URL.Query().Get("limit")
    limit := 50
    
    if limitStr != "" {
        fmt.Sscanf(limitStr, "%d", &limit)
    }
    
    logs, err := p.GetAuditLog(limit)
    if err != nil {
        http.Error(w, "Audit log error", http.StatusInternalServerError)
        return
    }
    
    w.Header().Set("Content-Type", "application/json")
    json.NewEncoder(w).Encode(map[string]interface{}{
        "logs":  logs,
        "count": len(logs),
    })
}

// ✅ JAVÍTÁS: handleUsers - SQL query-ben ID mező hozzáadása

func (p *YnMApiPlugin) handleUsers(w http.ResponseWriter, r *http.Request) {
    // Ellenőrizd a HTTP metódust
    switch r.Method {
    case http.MethodGet:
        p.handleUsersList(w, r)  // GET: List users
    case http.MethodPost:
        p.handleUsersAdd(w, r)   // POST: Add user
    default:
        http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
    }
}

// =====================
// HANDLE USERS LIST (GET)
// =====================
func (p *YnMApiPlugin) handleUsersList(w http.ResponseWriter, r *http.Request) {
    type User struct {
        ID        int    `json:"id"`
        Username  string `json:"username"`
        Nick      string `json:"nick"`
        Email     string `json:"email"`
        Role      string `json:"role"`
        Hostmask  string `json:"hostmask"`
        Lang      string `json:"lang"`
        MyChar    string `json:"mychar"`
        Welcome   string `json:"welcome"`
        Website   string `json:"website"`
        DiscordID string `json:"discord_id"`
        TelegramID string `json:"telegram_id"`
        Facebook  string `json:"facebook"`
        AddedBy   string `json:"added_by"`
        CreatedAt string `json:"created_at"`
        LastSeen  string `json:"last_seen"`
        LastLogin string `json:"last_login"`
        Invites   int    `json:"invites"`
        // WhatsAppPhone/Hostmask only filled for admin/owner callers.
        WhatsAppPhone    string `json:"whatsapp_phone,omitempty"`
        WhatsAppHostmask string `json:"whatsapp_hostmask,omitempty"`
        ChannelRoles     string `json:"channel_roles,omitempty"`
    }
    
    username := r.Header.Get("X-Username")
    if username == "" {
        username = "unknown"
    }
    
    effectiveRole := p.GetUserEffectiveRole(username)
    if effectiveRole != "admin" && effectiveRole != "owner" && effectiveRole != "mod" {
        http.Error(w, "Insufficient permissions", http.StatusForbidden)
        return
    }
    
	db, err := p.getDB()
	if err != nil || db == nil {
		http.Error(w, "Database not ready", http.StatusInternalServerError)
		return
	}

    rows, err := db.Query(`
        SELECT 
            id, nick, email, role, hostmask, lang, mychar,
            welcome, website, discord_id, telegram_id, facebook,
            added_by, created_at, last_login, invites
        FROM users 
        ORDER BY last_login DESC 
        LIMIT 100
    `)
    if err != nil {
        fmt.Printf("[YnMApi] ❌ Database query error: %v\n", err)
        http.Error(w, err.Error(), http.StatusInternalServerError)
        return
    }
    defer rows.Close()

    var users []User
    for rows.Next() {
        var u User
        var lastLogin, email, website, discord, telegram, facebook, welcome, addedBy, hostmask, lang, mychar sql.NullString
        var createdAt sql.NullTime
        
        err := rows.Scan(
            &u.ID, &u.Nick, &email, &u.Role, &hostmask, &lang, &mychar,
            &welcome, &website, &discord, &telegram, &facebook,
            &addedBy, &createdAt, &lastLogin, &u.Invites,
        )
        if err != nil {
            fmt.Printf("[YnMApi] ❌ Row scan error: %v\n", err)
            continue
        }
        
        u.Username = u.Nick
        
        if lastLogin.Valid {
            u.LastLogin = lastLogin.String
            u.LastSeen = lastLogin.String
        } else {
            u.LastSeen = "Never"
            u.LastLogin = ""
        }
        
        if email.Valid { u.Email = email.String }
        if website.Valid { u.Website = website.String }
        if discord.Valid { u.DiscordID = discord.String }
        if telegram.Valid { u.TelegramID = telegram.String }
        if facebook.Valid { u.Facebook = facebook.String }
        if welcome.Valid { u.Welcome = welcome.String }
        if addedBy.Valid { u.AddedBy = addedBy.String }
        if hostmask.Valid { u.Hostmask = hostmask.String }
        if lang.Valid { u.Lang = lang.String } else { u.Lang = "en" }
        if mychar.Valid { u.MyChar = mychar.String } else { u.MyChar = "!" }
        if createdAt.Valid { u.CreatedAt = createdAt.Time.Format("2006-01-02 15:04:05") }
        
        users = append(users, u)
    }

    // Channel roles per nick (#magyar: mod | #csalad: vip).
    if chanRows, err := db.Query(`SELECT nick, channel, role FROM channel_users ORDER BY channel`); err == nil {
        rolesByNick := map[string][]string{}
        for chanRows.Next() {
            var cnick, channel, crole string
            if err := chanRows.Scan(&cnick, &channel, &crole); err == nil {
                key := strings.ToLower(cnick)
                rolesByNick[key] = append(rolesByNick[key], channel+": "+crole)
            }
        }
        chanRows.Close()
        for i := range users {
            if parts := rolesByNick[strings.ToLower(users[i].Nick)]; len(parts) > 0 {
                users[i].ChannelRoles = strings.Join(parts, " | ")
            }
        }
    }

    // WhatsApp phone is private: admin/owner callers only.
    if effectiveRole == "admin" || effectiveRole == "owner" {
        for i := range users {
            if phone, ok := whatsappPhoneForNick(users[i].Nick); ok {
                users[i].WhatsAppPhone = "+" + phone
                users[i].WhatsAppHostmask = "*!*@" + phone + ".whatsapp"
            }
        }
    }

    fmt.Printf("[YnMApi] ✅ Loaded %d users\n", len(users))

    w.Header().Set("Content-Type", "application/json")
    json.NewEncoder(w).Encode(map[string]interface{}{
        "success": true,
        "recent_users": users,
        "users": users,
        "count": len(users),
    })
}

// =====================
// HANDLE USERS ADD (POST) - ÚJ FUNKCIÓ!
// =====================
func (p *YnMApiPlugin) handleUsersAdd(w http.ResponseWriter, r *http.Request) {
    // 1. Ellenőrizd a permission-öket
    username := r.Header.Get("X-Username")
    if username == "" {
        sendJSON(w, http.StatusUnauthorized, map[string]interface{}{
            "success": false,
            "error":   "Authentication required",
        })
        return
    }
    
    callerRole := p.GetUserEffectiveRole(username)
    if !strings.Contains("mod,admin,owner", strings.ToLower(callerRole)) {
        sendJSON(w, http.StatusForbidden, map[string]interface{}{
            "success": false,
            "error":   "Insufficient permissions to add users",
        })
        return
    }
    
    // 2. Parse request data
    var reqData map[string]interface{}
    if err := json.NewDecoder(r.Body).Decode(&reqData); err != nil {
        sendJSON(w, http.StatusBadRequest, map[string]interface{}{
            "success": false,
            "error":   "Invalid JSON: " + err.Error(),
        })
        return
    }
    
    // 3. Validáció - kötelező mezők
    nick, nickOk := reqData["nick"].(string)
    hostmask, hostmaskOk := reqData["hostmask"].(string)
    
    if !nickOk || nick == "" {
        sendJSON(w, http.StatusBadRequest, map[string]interface{}{
            "success": false,
            "error":   "Nick is required",
        })
        return
    }
    
    // Optional WhatsApp binding (panel equivalent of !add).
    // Phone numbers are private: only admin/owner may set one.
    whatsappPhone, _ := reqData["whatsapp_phone"].(string)
    whatsappPhone = strings.TrimSpace(whatsappPhone)
    if whatsappPhone != "" {
        if callerRole != "admin" && callerRole != "owner" {
            sendJSON(w, http.StatusForbidden, map[string]interface{}{
                "success": false,
                "error":   "WhatsApp telefonszámot csak admin/owner köthet felhasználóhoz",
            })
            return
        }
        digits, ok := normalizeWhatsAppPhoneInput(whatsappPhone)
        if !ok {
            sendJSON(w, http.StatusBadRequest, map[string]interface{}{
                "success": false,
                "error":   "Érvénytelen WhatsApp telefonszám (országhívóval, pl. +407...)",
            })
            return
        }
        whatsappPhone = digits
        if whatsapp.Console() == nil {
            sendJSON(w, http.StatusServiceUnavailable, map[string]interface{}{
                "success": false,
                "error":   "WhatsApp modul nem fut, a szám most nem köthető",
            })
            return
        }
        // WhatsApp-only user: synthetic hostmask stands in for IRC.
        if !hostmaskOk || hostmask == "" {
            hostmask = "*!*@" + whatsappPhone + ".whatsapp"
            hostmaskOk = true
        }
    }

    if !hostmaskOk || hostmask == "" {
        sendJSON(w, http.StatusBadRequest, map[string]interface{}{
            "success": false,
            "error":   "Hostmask is required (vagy adj meg WhatsApp telefonszámot)",
        })
        return
    }
    
    // 4. Ellenőrizd, hogy létezik-e már a nick
		db, err := p.getDB()
		if err != nil || db == nil {
			sendJSON(w, http.StatusInternalServerError, map[string]interface{}{
				"success": false,
				"error":   "Database unavailable",
			})
			return
		}
	var existingID int
	err = db.QueryRow("SELECT id FROM users WHERE nick = ?", nick).Scan(&existingID)
	if err == nil {
		sendJSON(w, http.StatusConflict, map[string]interface{}{
			"success": false,
			"error":   fmt.Sprintf("User '%s' already exists", nick),
		})
		return
	}
    
    // 5. Alapértékek beállítása
    role := "user"
    if r, ok := reqData["role"].(string); ok && r != "" {
        role = r
    }
    
    // Owner account (incl. its WhatsApp binding) may only be
    // created by the owner; the owner can edit everyone.
    if strings.EqualFold(role, "owner") && callerRole != "owner" {
        sendJSON(w, http.StatusForbidden, map[string]interface{}{
            "success": false,
            "error":   "Owner fiókot csak az owner hozhat létre",
        })
        return
    }

    lang := "en"
    if l, ok := reqData["lang"].(string); ok && l != "" {
        lang = l
    }
    
    mychar := "!"
    if mc, ok := reqData["mychar"].(string); ok && mc != "" {
        mychar = mc
    }
    
    invites := 0
    if inv, ok := reqData["invites"].(float64); ok {
        invites = int(inv)
    }
    
    // 6. Jelszó hash (ha van)
    
    // 7. Insert into database
    query := `
        INSERT INTO users (
            nick, hostmask, role, email, lang, mychar, invites,
            welcome, website, discord_id, telegram_id, facebook,
            added_by, created_at
        ) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, datetime('now'))
    `
    
    result, err := db.Exec(query,
        nick,
        hostmask,
        role,
        reqData["email"],
        lang,
        mychar,
        invites,
        reqData["welcome"],
        reqData["website"],
        reqData["discord_id"],
        reqData["telegram_id"],
        reqData["facebook"],
        username, // added_by
    )
    
    if err != nil {
        fmt.Printf("[YnMApi] ❌ Failed to add user %s: %v\n", nick, err)
        sendJSON(w, http.StatusInternalServerError, map[string]interface{}{
            "success": false,
            "error":   "Database error: " + err.Error(),
        })
        return
    }
    
    // 8. Get new user ID
    userID, _ := result.LastInsertId()

    // 8b. WhatsApp binding, if a phone number was given.
    if whatsappPhone != "" {
        if err := whatsapp.Console().LinkUser(nick, whatsappPhone, role, username); err != nil {
            sendJSON(w, http.StatusInternalServerError, map[string]interface{}{
                "success": false,
                "error":   "Felhasználó létrejött, de a WhatsApp kötés hibázott: " + err.Error(),
                "user_id": userID,
            })
            return
        }
    }
    
    // 9. Audit log
    p.logAudit(username, "USER_ADDED", r.RemoteAddr, 
        fmt.Sprintf("Added user: %s (role: %s)", nick, role))
    
    fmt.Printf("[YnMApi] ✅ User '%s' added successfully with ID %d\n", nick, userID)
    
    // 10. Success response
    sendJSON(w, http.StatusOK, map[string]interface{}{
        "success":   true,
        "message":   fmt.Sprintf("User '%s' added successfully", nick),
        "user_id":   userID,
        "user_nick": nick,
    })
}

func (p *YnMApiPlugin) handleUsersUpdate(w http.ResponseWriter, r *http.Request) {
    if r.Method != http.MethodPut {
        http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
        return
    }
	
	db, err := p.getDB()
	if err != nil || db == nil {
		http.Error(w, "Database not ready", http.StatusInternalServerError)
		return
	}
    // Parse user ID from URL path
    pathParts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
    if len(pathParts) < 2 {
        http.Error(w, "Invalid user ID", http.StatusBadRequest)
        return
    }
    userID := pathParts[len(pathParts)-1]
    
    // Parse request body
    var updateData map[string]interface{}
    if err := json.NewDecoder(r.Body).Decode(&updateData); err != nil {
        http.Error(w, "Invalid JSON", http.StatusBadRequest)
        return
    }

    // Owner edits everyone and every field (incl. themselves:
    // WhatsApp phone/hostmask, IRC hostmask, nick, channel roles).
    // Admin keeps the previous limits and cannot touch the owner.
    caller := r.Header.Get("X-Username")
    callerRole := p.GetUserEffectiveRole(caller)
    isOwnerCaller := callerRole == "owner"
    var targetNick, targetRole, targetHostmask string
    if err := db.QueryRow("SELECT nick, role, hostmask FROM users WHERE id = ?", userID).Scan(&targetNick, &targetRole, &targetHostmask); err != nil {
        http.Error(w, "User not found", http.StatusNotFound)
        return
    }
    if strings.EqualFold(targetRole, "owner") && !isOwnerCaller {
        http.Error(w, "Owner fiókot csak az owner szerkeszthet", http.StatusForbidden)
        return
    }
    if newRole, ok := updateData["role"].(string); ok && strings.EqualFold(newRole, "owner") && !isOwnerCaller {
        http.Error(w, "Owner jogot csak az owner adhat", http.StatusForbidden)
        return
    }
    // Owner-only extra fields.
    ownerOnlyFields := []string{"nick", "added_by", "created_at", "last_login", "channel_roles", "whatsapp_hostmask"}
    if !isOwnerCaller {
        for _, f := range ownerOnlyFields {
            if v, ok := updateData[f].(string); ok && strings.TrimSpace(v) != "" {
                // Unchanged values sent by the edit form are fine;
                // actual changes are owner-only (checked loosely:
                // nick/added_by compared, the rest rejected).
                if f == "nick" && strings.EqualFold(strings.TrimSpace(v), targetNick) {
                    continue
                }
                delete(updateData, f)
            }
        }
    }

    // WhatsApp binding change (panel equivalent of !add / !add del).
    // Present-but-empty whatsapp_phone unlinks. Private data:
    // only admin/owner callers may view or change it.
    whatsappPhoneRaw, whatsappPhonePresent := updateData["whatsapp_phone"].(string)
    if whatsappPhonePresent {
        if callerRole != "admin" && callerRole != "owner" {
            http.Error(w, "WhatsApp telefonszámot csak admin/owner módosíthat", http.StatusForbidden)
            return
        }
        if strings.TrimSpace(whatsappPhoneRaw) != "" {
            if _, ok := normalizeWhatsAppPhoneInput(whatsappPhoneRaw); !ok {
                http.Error(w, "Érvénytelen WhatsApp telefonszám (országhívóval, pl. +407...)", http.StatusBadRequest)
                return
            }
            if whatsapp.Console() == nil {
                http.Error(w, "WhatsApp modul nem fut, a szám most nem köthető", http.StatusServiceUnavailable)
                return
            }
        }
    }
    
    // Build UPDATE query dynamically
    var setClauses []string
    var args []interface{}
    argCount := 1
    
    // Email
    if email, ok := updateData["email"].(string); ok {
        setClauses = append(setClauses, fmt.Sprintf("email = $%d", argCount))
        args = append(args, email)
        argCount++
    }
    
    // Nick (owner only; WhatsApp config + channel_users follow below)
    newNick := targetNick
    if nick, ok := updateData["nick"].(string); ok && strings.TrimSpace(nick) != "" && !strings.EqualFold(strings.TrimSpace(nick), targetNick) {
        newNick = strings.TrimSpace(nick)
        setClauses = append(setClauses, fmt.Sprintf("nick = $%d", argCount))
        args = append(args, newNick)
        argCount++
    }
    // AddedBy / CreatedAt / LastLogin (owner only)
    for _, f := range []string{"added_by", "created_at", "last_login"} {
        if v, ok := updateData[f].(string); ok && strings.TrimSpace(v) != "" {
            setClauses = append(setClauses, fmt.Sprintf("%s = $%d", f, argCount))
            args = append(args, strings.TrimSpace(v))
            argCount++
        }
    }

    // Role
    if role, ok := updateData["role"].(string); ok {
        setClauses = append(setClauses, fmt.Sprintf("role = $%d", argCount))
        args = append(args, role)
        argCount++
    }
    
    // Hostmask
    if hostmask, ok := updateData["hostmask"].(string); ok {
        setClauses = append(setClauses, fmt.Sprintf("hostmask = $%d", argCount))
        args = append(args, hostmask)
        argCount++
    }
    
    // Lang
    if lang, ok := updateData["lang"].(string); ok {
        setClauses = append(setClauses, fmt.Sprintf("lang = $%d", argCount))
        args = append(args, lang)
        argCount++
    }
    
    // MyChar
    if mychar, ok := updateData["mychar"].(string); ok {
        setClauses = append(setClauses, fmt.Sprintf("mychar = $%d", argCount))
        args = append(args, mychar)
        argCount++
    }
    
    // Welcome
    if welcome, ok := updateData["welcome"].(string); ok {
        setClauses = append(setClauses, fmt.Sprintf("welcome = $%d", argCount))
        args = append(args, welcome)
        argCount++
    }
    
    // Website
    if website, ok := updateData["website"].(string); ok {
        setClauses = append(setClauses, fmt.Sprintf("website = $%d", argCount))
        args = append(args, website)
        argCount++
    }
    
    // Discord ID
    if discordID, ok := updateData["discord_id"].(string); ok {
        setClauses = append(setClauses, fmt.Sprintf("discord_id = $%d", argCount))
        args = append(args, discordID)
        argCount++
    }
    
    // Telegram ID
    if telegramID, ok := updateData["telegram_id"].(string); ok {
        setClauses = append(setClauses, fmt.Sprintf("telegram_id = $%d", argCount))
        args = append(args, telegramID)
        argCount++
    }
    
    // Facebook
    if facebook, ok := updateData["facebook"].(string); ok {
        setClauses = append(setClauses, fmt.Sprintf("facebook = $%d", argCount))
        args = append(args, facebook)
        argCount++
    }
    
    // Invites
    if invites, ok := updateData["invites"].(float64); ok {
        setClauses = append(setClauses, fmt.Sprintf("invites = $%d", argCount))
        args = append(args, int(invites))
        argCount++
    }
    
    // Password (hash it); panel sends "pass", API also takes "password"
    password, pwOk := updateData["password"].(string)
    if !pwOk {
        password, pwOk = updateData["pass"].(string)
    }
    if pwOk && password != "" {
        hashedPass := hashPassword(password)
        setClauses = append(setClauses, fmt.Sprintf("pass = $%d", argCount))
        args = append(args, hashedPass)
        argCount++
    }
    
    _, channelRolesPresent := updateData["channel_roles"].(string)
    _, whatsappHostmaskPresent := updateData["whatsapp_hostmask"].(string)
    if len(setClauses) == 0 && !whatsappPhonePresent && !channelRolesPresent && !whatsappHostmaskPresent {
        http.Error(w, "No fields to update", http.StatusBadRequest)
        return
    }

    if len(setClauses) > 0 {
        // Add user ID as last parameter
        args = append(args, userID)

        // Execute UPDATE
        query := fmt.Sprintf("UPDATE users SET %s WHERE id = $%d",
            strings.Join(setClauses, ", "), argCount)

        result, err := db.Exec(query, args...)
        if err != nil {
            fmt.Printf("[YnMApi] ❌ Update error: %v\n", err)
            http.Error(w, err.Error(), http.StatusInternalServerError)
            return
        }

        rowsAffected, _ := result.RowsAffected()
        if rowsAffected == 0 {
            http.Error(w, "User not found", http.StatusNotFound)
            return
        }
    }

    // Nick rename: channel_users + private WhatsApp config follow.
    if newNick != targetNick {
        if _, err := db.Exec("UPDATE channel_users SET nick = ? WHERE nick = ? COLLATE NOCASE", newNick, targetNick); err != nil {
            http.Error(w, "Csatorna jogok átnevezése hibázott: "+err.Error(), http.StatusInternalServerError)
            return
        }
        if plugin := whatsapp.Console(); plugin != nil {
            if err := plugin.RenameNick(targetNick, newNick); err != nil {
                http.Error(w, "WhatsApp config átnevezése hibázott: "+err.Error(), http.StatusInternalServerError)
                return
            }
        }
    }

    // Apply the WhatsApp binding change, if any. Unchanged number
    // is a no-op (the edit form always sends the field). The owner
    // account can be linked/unlinked by the owner caller too.
    if whatsappPhonePresent {
        plugin := whatsapp.Console()
        currentPhone, _ := whatsappPhoneForNick(newNick)
        newDigits, _ := normalizeWhatsAppPhoneInput(whatsappPhoneRaw)
        if newDigits == currentPhone {
            // no change
        } else if strings.TrimSpace(whatsappPhoneRaw) == "" {
            if plugin != nil {
                if _, linked := plugin.PhoneForNick(newNick); linked {
                    if err := plugin.UnlinkUser(newNick); err != nil {
                        http.Error(w, "WhatsApp kötés törlése hibázott: "+err.Error(), http.StatusInternalServerError)
                        return
                    }
                }
            }
        } else {
            role := targetRole
            if newRole, ok := updateData["role"].(string); ok && newRole != "" {
                role = newRole
            }
            if err := plugin.LinkUser(newNick, whatsappPhoneRaw, role, caller); err != nil {
                http.Error(w, "WhatsApp kötés hibázott: "+err.Error(), http.StatusInternalServerError)
                return
            }
        }
    }

    // Manual WhatsApp hostmask override (owner only): ensure the
    // submitted mask is in the account hostmask list.
    if isOwnerCaller && whatsappHostmaskPresent {
        if waHost := strings.TrimSpace(updateData["whatsapp_hostmask"].(string)); waHost != "" {
            var hosts string
            if err := db.QueryRow("SELECT hostmask FROM users WHERE id = ?", userID).Scan(&hosts); err == nil {
                found := false
                for _, h := range strings.Split(hosts, ",") {
                    if strings.EqualFold(strings.TrimSpace(h), waHost) {
                        found = true
                    }
                }
                if !found {
                    if strings.TrimSpace(hosts) != "" {
                        hosts = hosts + "," + waHost
                    } else {
                        hosts = waHost
                    }
                    if _, err := db.Exec("UPDATE users SET hostmask = ? WHERE id = ?", hosts, userID); err != nil {
                        http.Error(w, "WhatsApp hostmask mentése hibázott: "+err.Error(), http.StatusInternalServerError)
                        return
                    }
                }
            }
        }
    }

    // Channel roles (owner only): "#magyar: mod | #csalad: vip".
    // Empty clears all. Unchanged text is a no-op so auto-op etc.
    // survive a plain edit-form save.
    if isOwnerCaller && channelRolesPresent {
        if err := applyChannelRoles(db, newNick, targetHostmask, caller, updateData["channel_roles"].(string)); err != nil {
            http.Error(w, "Csatorna jogok mentése hibázott: "+err.Error(), http.StatusBadRequest)
            return
        }
    }
    
    fmt.Printf("[YnMApi] ✅ User %s updated successfully\n", userID)
    
    w.Header().Set("Content-Type", "application/json")
    json.NewEncoder(w).Encode(map[string]interface{}{
        "success": true,
        "message": "User updated successfully",
    })
}
// ✅ USER DELETE HANDLER - /users/:nick endpoint

func (p *YnMApiPlugin) handleUsersDelete(w http.ResponseWriter, r *http.Request) {
    if r.Method != http.MethodDelete {
        http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
        return
    }
    
	db, err := p.getDB()
	if err != nil || db == nil {
		http.Error(w, "Database not ready", http.StatusServiceUnavailable)
		return
	}
    
    // Parse user nick from URL path
    pathParts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
    if len(pathParts) < 2 {
        http.Error(w, "Invalid user identifier", http.StatusBadRequest)
        return
    }
    userNick := pathParts[len(pathParts)-1]
    
    fmt.Printf("[YnMApi] 🗑️  Attempting to delete user: %s\n", userNick)
    
    // Check if user exists first
	var exists bool
	err = db.QueryRow("SELECT EXISTS(SELECT 1 FROM users WHERE nick = ?)", userNick).Scan(&exists)
	if err != nil {
		fmt.Printf("[YnMApi] ❌ Database error: %v\n", err)
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
		
    if !exists {
        fmt.Printf("[YnMApi] ❌ User not found: %s\n", userNick)
        w.Header().Set("Content-Type", "application/json")
        json.NewEncoder(w).Encode(map[string]interface{}{
            "success": false,
            "error":   "User not found",
        })
        return
    }
    
    // Execute DELETE
    result, err := db.Exec("DELETE FROM users WHERE nick = ?", userNick)
    if err != nil {
        fmt.Printf("[YnMApi] ❌ Delete error: %v\n", err)
        http.Error(w, err.Error(), http.StatusInternalServerError)
        return
    }
    
    rowsAffected, _ := result.RowsAffected()
    if rowsAffected == 0 {
        fmt.Printf("[YnMApi] ❌ No rows deleted for user: %s\n", userNick)
        w.Header().Set("Content-Type", "application/json")
        json.NewEncoder(w).Encode(map[string]interface{}{
            "success": false,
            "error":   "Failed to delete user",
        })
        return
    }
    
    fmt.Printf("[YnMApi] ✅ User deleted successfully: %s\n", userNick)
    
    w.Header().Set("Content-Type", "application/json")
    json.NewEncoder(w).Encode(map[string]interface{}{
        "success": true,
        "message": fmt.Sprintf("User '%s' deleted successfully", userNick),
    })
}
// Helper function to hash passwords (bcrypt)
func hashPassword(password string) string {
    // Simple MD5 hash (use bcrypt in production!)
    hash := md5.Sum([]byte(password))
    return hex.EncodeToString(hash[:])
}
func (p *YnMApiPlugin) handleDatabase(w http.ResponseWriter, r *http.Request) {
	db, err := p.getDB()
	if err != nil || db == nil {
		http.Error(w, "Database not available", http.StatusInternalServerError)
		return
	}
    switch r.Method {
    case http.MethodGet:
        // Get all users from existing database
        rows, err := db.Query(`
            SELECT nick, hostmask, role, added_by, email, invites, created_at
            FROM users ORDER BY created_at DESC
        `)
        if err != nil {
            http.Error(w, "Database error", http.StatusInternalServerError)
            return
        }
        defer rows.Close()
        
        var users []map[string]interface{}
        for rows.Next() {
            var nick, hostmask, role, addedBy string
            var email sql.NullString
            var invites int
            var createdAt time.Time
            
            if err := rows.Scan(&nick, &hostmask, &role, &addedBy, &email, &invites, &createdAt); err != nil {
                continue
            }
            
            emailStr := ""
            if email.Valid {
                emailStr = email.String
            }
            
            users = append(users, map[string]interface{}{
                "nick":       nick,
                "hostmask":   hostmask,
                "role":       role,
                "added_by":   addedBy,
                "email":      emailStr,
                "invites":    invites,
                "created_at": createdAt.Format("2006-01-02 15:04:05"),
            })
        }
        
        w.Header().Set("Content-Type", "application/json")
        json.NewEncoder(w).Encode(map[string]interface{}{
            "users": users,
            "count": len(users),
        })
        
    default:
        http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
    }
}

// applyChannelRoles replaces channel_users rows for nick from the
// panel text form "#magyar: mod | #csalad: vip" (empty = none).
func applyChannelRoles(db *sql.DB, nick, hostmask, caller, text string) error {
    type entry struct{ channel, role string }
    var entries []entry
    validRoles := map[string]bool{"user": true, "vip": true, "mod": true, "operator": true, "admin": true, "owner": true}
    for _, part := range strings.Split(text, "|") {
        part = strings.TrimSpace(part)
        if part == "" {
            continue
        }
        kv := strings.SplitN(part, ":", 2)
        if len(kv) != 2 {
            return fmt.Errorf("érvénytelen csatorna jog: %q (forma: #szoba: jog)", part)
        }
        channel := strings.TrimSpace(kv[0])
        role := strings.ToLower(strings.TrimSpace(kv[1]))
        if !strings.HasPrefix(channel, "#") || !validRoles[role] {
            return fmt.Errorf("érvénytelen csatorna jog: %q (forma: #szoba: user|vip|mod|operator|admin|owner)", part)
        }
        entries = append(entries, entry{channel, role})
    }
    // No-op when unchanged.
    rows, err := db.Query("SELECT channel, role FROM channel_users WHERE nick = ? COLLATE NOCASE ORDER BY channel", nick)
    if err != nil {
        return err
    }
    var current []string
    for rows.Next() {
        var ch, ro string
        if err := rows.Scan(&ch, &ro); err == nil {
            current = append(current, strings.ToLower(ch)+": "+strings.ToLower(ro))
        }
    }
    rows.Close()
    var wanted []string
    for _, e := range entries {
        wanted = append(wanted, strings.ToLower(e.channel)+": "+e.role)
    }
    sortStrings(current)
    sortStrings(wanted)
    if strings.Join(current, "|") == strings.Join(wanted, "|") {
        return nil
    }
    if _, err := db.Exec("DELETE FROM channel_users WHERE nick = ? COLLATE NOCASE", nick); err != nil {
        return err
    }
    host := strings.TrimSpace(strings.Split(hostmask, ",")[0])
    if host == "" {
        host = "*!*@ynm.hu"
    }
    for _, e := range entries {
        if _, err := db.Exec(`INSERT INTO channel_users (nick, hostmask, channel, role, added_by, modified_by)
            VALUES (?, ?, ?, ?, ?, ?)`, nick, host, e.channel, e.role, caller, caller); err != nil {
            return err
        }
    }
    return nil
}

func sortStrings(v []string) {
    for i := 1; i < len(v); i++ {
        for j := i; j > 0 && v[j] < v[j-1]; j-- {
            v[j], v[j-1] = v[j-1], v[j]
        }
    }
}
