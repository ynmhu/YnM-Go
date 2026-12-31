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

// Slave botonkénti külön adatbázis: data/slaves/<botnév>.db (0600).
// Igazságforrás: a kapcsolat-konfig továbbra is slaves.yaml (panel
// Multi-bot), az állapot (szoba módok/topic/jogok snapshot/aktivitás)
// ebben a DB-ben él. Bot törlésekor a fájl törlődik, nyoma nem marad.
// WAL + busy_timeout, mert a master és a slave folyamat is írhatja.

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	_ "github.com/mattn/go-sqlite3"
)

var slaveDBNameSanitizer = regexp.MustCompile(`[^A-Za-z0-9_-]+`)

// SlaveDBPath a slave saját DB fájlja.
func SlaveDBPath(dataDir, botName string) string {
	name := slaveDBNameSanitizer.ReplaceAllString(strings.TrimSpace(botName), "_")
	if name == "" {
		name = "slave"
	}
	return filepath.Join(dataDir, "slaves", name+".db")
}

type SlaveDB struct {
	db      *sql.DB
	Path    string
	BotName string
}

func OpenSlaveDB(dataDir, botName string) (*SlaveDB, error) {
	path := SlaveDBPath(dataDir, botName)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite3", path+"?_journal_mode=WAL&_busy_timeout=5000&_synchronous=NORMAL")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	s := &SlaveDB{db: db, Path: path, BotName: botName}
	if err := s.ensureSchema(); err != nil {
		db.Close()
		return nil, err
	}
	_ = os.Chmod(path, 0600)
	return s, nil
}

func (s *SlaveDB) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

func (s *SlaveDB) ensureSchema() error {
	_, err := s.db.Exec(`
CREATE TABLE IF NOT EXISTS bot_info (key TEXT PRIMARY KEY, value TEXT NOT NULL DEFAULT '');
CREATE TABLE IF NOT EXISTS channel_settings (
  channel TEXT PRIMARY KEY COLLATE NOCASE,
  display_channel TEXT NOT NULL DEFAULT '',
  modes TEXT NOT NULL DEFAULT '',
  mode_params TEXT NOT NULL DEFAULT '',
  topic TEXT NOT NULL DEFAULT '',
  welcome TEXT NOT NULL DEFAULT '',
  autovoice TEXT NOT NULL DEFAULT '',
  autoop TEXT NOT NULL DEFAULT '',
  bans TEXT NOT NULL DEFAULT '',
  flood TEXT NOT NULL DEFAULT '',
  updated_at INTEGER NOT NULL DEFAULT 0,
  updated_by TEXT NOT NULL DEFAULT ''
);
CREATE TABLE IF NOT EXISTS rights (
  scope TEXT NOT NULL,
  channel TEXT NOT NULL DEFAULT '' COLLATE NOCASE,
  username TEXT NOT NULL COLLATE NOCASE,
  nick TEXT NOT NULL DEFAULT '',
  hostmask TEXT NOT NULL DEFAULT '',
  role TEXT NOT NULL DEFAULT '',
  level INTEGER NOT NULL DEFAULT 0,
  updated_at INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (scope, channel, username, hostmask)
);
CREATE TABLE IF NOT EXISTS activity (
  channel TEXT NOT NULL COLLATE NOCASE,
  nick TEXT NOT NULL COLLATE NOCASE,
  display_nick TEXT NOT NULL DEFAULT '',
  msg_count INTEGER NOT NULL DEFAULT 0,
  xp INTEGER NOT NULL DEFAULT 0,
  last_seen INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (channel, nick)
);
CREATE TABLE IF NOT EXISTS stats (key TEXT PRIMARY KEY, value TEXT NOT NULL DEFAULT '');
`)
	return err
}

func (s *SlaveDB) SetInfo(key, value string) error {
	_, err := s.db.Exec(`INSERT INTO bot_info(key,value) VALUES(?,?)
		ON CONFLICT(key) DO UPDATE SET value=excluded.value`, key, value)
	return err
}

func (s *SlaveDB) TouchActivity(channel, nick string) error {
	now := time.Now().Unix()
	_, err := s.db.Exec(`INSERT INTO activity(channel,nick,display_nick,msg_count,last_seen)
		VALUES(?,?,?,1,?) ON CONFLICT(channel,nick) DO UPDATE SET
		display_nick=excluded.display_nick, msg_count=msg_count+1, last_seen=excluded.last_seen`,
		strings.ToLower(channel), strings.ToLower(nick), nick, now)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`INSERT INTO stats(key,value) VALUES('last_activity',?)
		ON CONFLICT(key) DO UPDATE SET value=excluded.value`, fmt.Sprint(now))
	return err
}

// SaveChannelModes a kívánt szoba módok mentése (pl. +nt, paraméterrel).
func (s *SlaveDB) SaveChannelModes(channel, modes, params, by string) error {
	_, err := s.db.Exec(`INSERT INTO channel_settings(channel,display_channel,modes,mode_params,updated_at,updated_by)
		VALUES(?,?,?,?,?,?) ON CONFLICT(channel) DO UPDATE SET
		display_channel=excluded.display_channel, modes=excluded.modes,
		mode_params=excluded.mode_params, updated_at=excluded.updated_at,
		updated_by=excluded.updated_by`,
		strings.ToLower(channel), channel, modes, params, time.Now().Unix(), by)
	return err
}

func (s *SlaveDB) SaveChannelTopic(channel, topic, by string) error {
	_, err := s.db.Exec(`INSERT INTO channel_settings(channel,display_channel,topic,updated_at,updated_by)
		VALUES(?,?,?,?,?) ON CONFLICT(channel) DO UPDATE SET
		display_channel=excluded.display_channel, topic=excluded.topic,
		updated_at=excluded.updated_at, updated_by=excluded.updated_by`,
		strings.ToLower(channel), channel, topic, time.Now().Unix(), by)
	return err
}

type SlaveChannelSettings struct {
	Channel    string `json:"channel"`
	Modes      string `json:"modes"`
	ModeParams string `json:"mode_params,omitempty"`
	Topic      string `json:"topic,omitempty"`
	UpdatedAt  int64  `json:"updated_at"`
	UpdatedBy  string `json:"updated_by,omitempty"`
}

func (s *SlaveDB) ChannelSettings(channel string) (*SlaveChannelSettings, error) {
	var out SlaveChannelSettings
	err := s.db.QueryRow(`SELECT display_channel,modes,mode_params,topic,updated_at,updated_by
		FROM channel_settings WHERE channel=? COLLATE NOCASE`, channel).
		Scan(&out.Channel, &out.Modes, &out.ModeParams, &out.Topic, &out.UpdatedAt, &out.UpdatedBy)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return &out, err
}

func (s *SlaveDB) AllChannelSettings() ([]SlaveChannelSettings, error) {
	rows, err := s.db.Query(`SELECT display_channel,modes,mode_params,topic,updated_at,updated_by
		FROM channel_settings ORDER BY channel`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SlaveChannelSettings
	for rows.Next() {
		var c SlaveChannelSettings
		if err := rows.Scan(&c.Channel, &c.Modes, &c.ModeParams, &c.Topic, &c.UpdatedAt, &c.UpdatedBy); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// ReplaceRights a jogok snapshot frissítése (forrás: multibot_roles).
func (s *SlaveDB) ReplaceRights(rights []MultiBotRole, levelOf func(string) int) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM rights`); err != nil {
		return err
	}
	now := time.Now().Unix()
	for _, r := range rights {
		scope := r.Scope
		if scope == "" {
			if r.Channel != "" {
				scope = "channel"
			} else {
				scope = "server"
			}
		}
		level := 0
		if levelOf != nil {
			level = levelOf(r.Role)
		}
		if _, err := tx.Exec(`INSERT OR REPLACE INTO rights(scope,channel,username,nick,hostmask,role,level,updated_at)
			VALUES(?,?,?,?,?,?,?,?)`, scope, r.Channel, r.Username, r.Username, r.Hostmask, r.Role, level, now); err != nil {
			return err
		}
	}
	return tx.Commit()
}

type SlaveDBInfo struct {
	Path     string                 `json:"db_path"`
	Size     int64                  `json:"db_size"`
	Channels []SlaveChannelSettings `json:"db_channels,omitempty"`
	Rights   int                    `json:"db_rights"`
}

// Info panel megjelenítéshez (titkok nélkül).
func SlaveDBInfoFor(dataDir, botName string) SlaveDBInfo {
	path := SlaveDBPath(dataDir, botName)
	info := SlaveDBInfo{Path: path}
	if st, err := os.Stat(path); err == nil {
		info.Size = st.Size()
	}
	s, err := OpenSlaveDB(dataDir, botName)
	if err != nil {
		return info
	}
	defer s.Close()
	info.Channels, _ = s.AllChannelSettings()
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM rights`).Scan(&info.Rights)
	if st, err := os.Stat(path); err == nil {
		info.Size = st.Size()
	}
	return info
}

// DeleteSlaveDB bot törlésekor: DB + WAL/SHM fájlok törlése.
func DeleteSlaveDB(dataDir, botName string) error {
	path := SlaveDBPath(dataDir, botName)
	var firstErr error
	for _, p := range []string{path, path + "-wal", path + "-shm"} {
		if err := os.Remove(p); err != nil && !os.IsNotExist(err) && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}
