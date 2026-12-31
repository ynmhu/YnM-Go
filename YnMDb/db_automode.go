// ╔══════════════════════════════════════════════════════════
// ║ YnM-Go IRC Bot
// ║ Modern, többhálózatos IRC-bot Go nyelven
// ╠══════════════════════════════════════════════════════════
// ║ Szerzői jog © 2025–2026 Márkus (markus@ynm.hu)
// ║
// ║ 🌐 https://ynm.hu – YnM főoldal
// ║ 🤖 https://ynm-go.ynm.hu – Bot oldala és dokumentáció
// ║ 🐳 https://bot.ynm.hu – Docker verzió panelje
// ║ 🧪 https://demo.ynm.hu – Online demo
// ║ 📊 https://uptime.ynm.hu – Bot uptime rangsor
// ║ 💬 https://forum.ynm.hu – Hivatalos fórum
// ║ 🗂️ https://git.ynm.hu/markus/YnM-Go – Forráskód
// ║
// ║ Az YnM-Go rendszert Márkus építette és irányítja,
// ║ AI-asszisztens segítségével. Ember áll a rendszer mögött.
// ║
// ║ Minden jog fenntartva. A kód Márkus tulajdona;
// ║ terjesztése vagy módosítása csak a szerző írásos
// ║ engedélyével engedélyezett.
// ╚══════════════════════════════════════════════════════════

package YnMDb

import (
	"database/sql"
	"strings"
)

type AutomodeSetting struct {
	Server    string
	Channel   string
	Nick      string
	Hostmask  string
	Mode      string
	UpdatedBy string
}

func (a *AdminDB) ensureAutomodeTable() error {
	_, err := a.db.Exec(`CREATE TABLE IF NOT EXISTS automode_settings (
		server TEXT NOT NULL COLLATE NOCASE,
		channel TEXT NOT NULL COLLATE NOCASE,
		nick TEXT NOT NULL COLLATE NOCASE,
		hostmask TEXT NOT NULL DEFAULT '',
		mode TEXT NOT NULL,
		updated_by TEXT NOT NULL DEFAULT '',
		updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
		PRIMARY KEY(server, channel, nick)
	)`)
	return err
}

func (a *AdminDB) SetAutomodeSetting(server, channel, nick, hostmask, mode, updatedBy string) error {
	if err := a.ensureAutomodeTable(); err != nil {
		return err
	}
	_, err := a.db.Exec(`INSERT INTO automode_settings(server,channel,nick,hostmask,mode,updated_by,updated_at)
		VALUES(?,?,?,?,?,?,CURRENT_TIMESTAMP)
		ON CONFLICT(server,channel,nick) DO UPDATE SET hostmask=excluded.hostmask,mode=excluded.mode,updated_by=excluded.updated_by,updated_at=CURRENT_TIMESTAMP`,
		strings.ToLower(server), strings.ToLower(channel), nick, hostmask, strings.ToLower(mode), updatedBy)
	return err
}

func (a *AdminDB) DeleteAutomodeSetting(server, channel, nick string) error {
	if err := a.ensureAutomodeTable(); err != nil {
		return err
	}
	_, err := a.db.Exec(`DELETE FROM automode_settings WHERE server=? COLLATE NOCASE AND channel=? COLLATE NOCASE AND nick=? COLLATE NOCASE`, server, channel, nick)
	return err
}

func (a *AdminDB) GetAutomodeSetting(server, channel, nick string) (*AutomodeSetting, error) {
	if err := a.ensureAutomodeTable(); err != nil {
		return nil, err
	}
	var s AutomodeSetting
	err := a.db.QueryRow(`SELECT server,channel,nick,hostmask,mode,updated_by FROM automode_settings
		WHERE server=? COLLATE NOCASE AND channel=? COLLATE NOCASE AND nick=? COLLATE NOCASE`, server, channel, nick).
		Scan(&s.Server, &s.Channel, &s.Nick, &s.Hostmask, &s.Mode, &s.UpdatedBy)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &s, nil
}

func (a *AdminDB) ListAutomodeSettings(server, channel string) ([]AutomodeSetting, error) {
	if err := a.ensureAutomodeTable(); err != nil {
		return nil, err
	}
	rows, err := a.db.Query(`SELECT server,channel,nick,hostmask,mode,updated_by FROM automode_settings
		WHERE server=? COLLATE NOCASE AND channel=? COLLATE NOCASE ORDER BY nick COLLATE NOCASE`, server, channel)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AutomodeSetting
	for rows.Next() {
		var s AutomodeSetting
		if err := rows.Scan(&s.Server, &s.Channel, &s.Nick, &s.Hostmask, &s.Mode, &s.UpdatedBy); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}
