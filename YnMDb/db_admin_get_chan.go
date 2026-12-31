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

package YnMDb

import (
	"database/sql"
)
func (a *AdminDB) GetChannel(channel string, currentUser ...string) (*ChannelInfo, error) {
    var ci ChannelInfo
    var owner, ownerHostmask, currentTopic, topicSetBy, currentModes, modesSetBy sql.NullString
    var topicSetAt, modesSetAt sql.NullTime
    
    // Alap lekérdezés
    err := a.db.QueryRow(`
        SELECT 
            id, name, auto_op, auto_voice, auto_halfop, 
            owner, owner_hostmask,
            current_topic, topic_set_by, topic_set_at,
            current_modes, modes_set_by, modes_set_at,
            created_at
        FROM channels 
        WHERE name = ?
    `, channel).Scan(
        &ci.ID, &ci.Name, &ci.AutoOp, &ci.AutoVoice, &ci.AutoHalfOp,
        &owner, &ownerHostmask,
        &currentTopic, &topicSetBy, &topicSetAt,
        &currentModes, &modesSetBy, &modesSetAt,
        &ci.CreatedAt,
    )
    
    if err != nil {
        return nil, err
    }
    
    // NULL kezelések
    if owner.Valid {
        ci.Owner = &owner.String
    }
    if ownerHostmask.Valid {
        ci.OwnerHostmask = &ownerHostmask.String
    }
	if currentTopic.Valid {
		ci.CurrentTopic = &currentTopic.String
	}
	if topicSetBy.Valid {
		ci.TopicSetBy = &topicSetBy.String
	}
	if topicSetAt.Valid {
		ci.TopicSetAt = &topicSetAt.Time
	}
	if currentModes.Valid {
		ci.CurrentModes = &currentModes.String
	}
	if modesSetBy.Valid {
		ci.ModesSetBy = &modesSetBy.String
	}
	if modesSetAt.Valid {
		ci.ModesSetAt = &modesSetAt.Time
	}
	
    if len(currentUser) > 0 && currentUser[0] != "" {
        user := currentUser[0]
        
        // Alapértelmezett jog
        ci.MyPermission = "none"
        
        // Tulajdonos ellenőrzés
        if ci.Owner != nil && *ci.Owner == user {
            ci.MyPermission = "owner"
        } else {
            // Admin ellenőrzés (ha van ilyen tábla)
            var isAdmin bool
            a.db.QueryRow(`
                SELECT EXISTS(
                    SELECT 1 FROM channel_admins 
                    WHERE channel_id = ? AND nickname = ?
                )`, ci.ID, user).Scan(&isAdmin)
            
            if isAdmin {
                ci.MyPermission = "admin"
            } else {
                // Op ellenőrzés (ha van ilyen tábla)
                var isOp bool
                a.db.QueryRow(`
                    SELECT EXISTS(
                        SELECT 1 FROM channel_ops 
                        WHERE channel_id = ? AND nickname = ?
                    )`, ci.ID, user).Scan(&isOp)
                
                if isOp {
                    ci.MyPermission = "op"
                }
            }
        }
    }
    
    return &ci, nil
}
