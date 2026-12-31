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
	"fmt"
)


func (db *AdminDB) Exec(query string, args ...interface{}) (sql.Result, error) {
    if db.SQL == nil {
        return nil, fmt.Errorf("database not initialized")
    }
    return db.SQL.Exec(query, args...)
}
func (db *AdminDB) Query(query string, args ...interface{}) (*sql.Rows, error) {
    if db.SQL == nil {
        return nil, fmt.Errorf("database not initialized")
    }
    return db.SQL.Query(query, args...)
}
func (db *AdminDB) QueryRow(query string, args ...interface{}) *sql.Row {
    if db.SQL == nil {
        return nil
    }
    return db.SQL.QueryRow(query, args...)
}
