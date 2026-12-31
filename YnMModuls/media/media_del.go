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

package media

import (
	"database/sql"
	"fmt"
//	"log"
	"strings"
	"sync"
	_ "github.com/mattn/go-sqlite3"
	"git.ynm.hu/markus/YnM-Go/YnMIrC"
	"git.ynm.hu/markus/YnM-Go/YnMAdmin"
	"git.ynm.hu/markus/YnM-Go/YnMModule"

)

type MovieDeletionPlugin struct {
	bot         *YnMIrC.Client
	adminPlugin *owner.YnmAdminPlugin
	db          *sql.DB
	mutex       sync.RWMutex
	movieDBPath string
}

func NewMovieDeletionPlugin(bot *YnMIrC.Client, adminPlugin *owner.YnmAdminPlugin, movieDBPath string) *MovieDeletionPlugin {
	plugin := &MovieDeletionPlugin{
		bot:         bot,
		adminPlugin: adminPlugin,
		movieDBPath: movieDBPath,
	}

	// Initialize database
	if err := plugin.initializeDatabase(); err != nil {
		//log.Printf("Failed to initialize movie deletion plugin database: %v", err)
		return nil
	}

	//log.Printf("MovieDeletionPlugin initialized successfully")
	return plugin
}

func (p *MovieDeletionPlugin) Name() string {
	return "MovieDeletionPlugin"
}

func (p *MovieDeletionPlugin) Commands() []string {
	return []string{"!del"}
}

func (p *MovieDeletionPlugin) Help() string {
	return "!del <PIN> - Film törlése PIN alapján"
}

func (p *MovieDeletionPlugin) HandleMessage(msg YnMIrC.Message) string {
    // Session támogatással
    var nick, hostmask string
    
    if msg.Sender != "" {
        // IRC user - session támogatással
        fullHostmask := msg.Sender
        effectiveUser, effectiveHost := p.adminPlugin.GetEffectiveUser(fullHostmask)
        nick = effectiveUser
        hostmask = effectiveHost
    } else if msg.Nick != "" {
        // Discord user - session támogatással
        userInfo, err := p.adminPlugin.Db.GetUserByDiscordID(msg.Nick)
        if err != nil {
            return "❌ You need to link your Discord account first. Use !register"
        }
        nick = userInfo.Nick
        hostmask = userInfo.Hostmask
        
        // Discord esetén is session ellenőrzés
        effectiveUser, effectiveHost := p.adminPlugin.GetEffectiveUser(userInfo.Hostmask)
        if effectiveUser != userInfo.Nick {
            nick = effectiveUser
            hostmask = effectiveHost
        }
    } else {
        return ""
    }

    prefix := p.adminPlugin.GetPrefixForHost(hostmask)
    minLevel := 3

    // Csak a parancsokra reagáljunk, először ellenőrizzük a prefixet
    text := strings.TrimSpace(msg.Text)
    if !(strings.ToLower(text) == strings.ToLower(prefix+"del") || strings.HasPrefix(strings.ToLower(text), strings.ToLower(prefix+"del "))) {
        return ""
    }

    // Ellenőrizzük az admin szintet
    if !YnMModule.HasMinAdminLevelWithDB(p.adminPlugin.Db, nick, hostmask, msg.Channel, minLevel) {
        return ""
    }

    // Parancs feldolgozása
    parts := strings.Fields(text)

    if len(parts) == 1 { // Csak !del
        return "Használat: !del <PIN>"
    }

    if len(parts) == 2 { // !del <PIN>
        pin := parts[1]
        if !isValidPIN(pin) {
            return "Helytelen PIN formátum. 4-6 számjegy szükséges."
        }
        return p.handleMovieDeletion(pin)
    }

    return "Túl sok paraméter. Használat: !del <PIN>"
}

func (p *MovieDeletionPlugin) handleMovieDeletion(pin string) string {
	p.mutex.Lock()
	defer p.mutex.Unlock()

	//log.Printf("[MovieDeletionPlugin] Processing deletion for PIN: %s", pin)

	// Delete movie by PIN
	deleted, err := p.deleteMovieByPIN(pin)
	if err != nil {
		//log.Printf("[MovieDeletionPlugin] Database error: %v", err)
		return fmt.Sprintf("Adatbázis hiba: %v", err)
	}

	if deleted {
		//log.Printf("[MovieDeletionPlugin] Successfully deleted movie with PIN: %s", pin)
		return fmt.Sprintf("%s sikeresen törölve.", pin)
	} else {
		//log.Printf("[MovieDeletionPlugin] Movie not found for PIN: %s", pin)
		return fmt.Sprintf("Nem tudom törölni %s. Lehetséges nem létezik.", pin)
	}
}

func (p *MovieDeletionPlugin) initializeDatabase() error {
	var err error
	
	//log.Printf("[MovieDeletionPlugin] Opening database: %s", p.movieDBPath)
	
	p.db, err = sql.Open("sqlite3", p.movieDBPath+"?_journal_mode=WAL&_busy_timeout=5000&_synchronous=NORMAL")
	if err != nil {
		return fmt.Errorf("failed to open database: %v", err)
	}

	// Test database connection
	if err := p.db.Ping(); err != nil {
		return fmt.Errorf("failed to ping database: %v", err)
	}

	// Check if movies table exists
	var count int
	err = p.db.QueryRow("SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='movies'").Scan(&count)
	if err != nil {
		return fmt.Errorf("failed to check for movies table: %v", err)
	}
	
	if count == 0 {
		return fmt.Errorf("movies table does not exist")
	}

	//log.Printf("[MovieDeletionPlugin] Database initialized successfully")
	return nil
}

func (p *MovieDeletionPlugin) deleteMovieByPIN(pin string) (bool, error) {
	query := `DELETE FROM movies WHERE pin = ?`
	
	//log.Printf("[MovieDeletionPlugin] Deleting movie with PIN: %s", pin)
	
	result, err := p.db.Exec(query, pin)
	if err != nil {
		return false, fmt.Errorf("failed to delete movie: %v", err)
	}

	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("failed to get rows affected: %v", err)
	}

	//log.Printf("[MovieDeletionPlugin] Deleted %d row(s)", rowsAffected)
	return rowsAffected > 0, nil
}

func (p *MovieDeletionPlugin) Close() error {
	//log.Printf("[MovieDeletionPlugin] Closing database connection")
	if p.db != nil {
		return p.db.Close()
	}
	return nil
}

func (p *MovieDeletionPlugin) OnTick() []YnMIrC.Message {
	return nil
}
