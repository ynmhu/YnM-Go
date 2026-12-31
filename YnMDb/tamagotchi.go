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

// Tamagotchi (Márkus, 2026-12-31): szobánkénti robot kisállat
// "YnM & Muse". Állapot DB-ben, gondozási naplóval és napi
// anti-spam számlálókkal. Regisztrált gondozó névvel szerepel,
// vendégek összevontan ("vendégek").

import (
	"database/sql"
	"fmt"
	"math"
	"strings"
	"sync"
	"time"
)

var tamagotchiEnsured sync.Map

type TamagotchiPet struct {
	Channel    string
	Name       string
	Species    string
	XP         float64
	Satiety    float64 // jóllakottság 0-100 (magas = tele)
	Thirst     float64 // szomjúság-oltottság 0-100 (magas = ivott)
	Energy     float64
	Happiness  float64
	Health     float64
	Clean      float64 // tisztaság 0-100
	CareCount  int64
	Creator    string
	Generation int
	Deleted    bool
	BornAt     time.Time
	UpdatedAt  time.Time
}

type TamagotchiCareRank struct {
	Who   string // regisztrált nick vagy "vendégek"
	Count int64
}

func (a *AdminDB) ensureTamagotchi() error {
	if a == nil || a.db == nil {
		return fmt.Errorf("database unavailable")
	}
	if _, ok := tamagotchiEnsured.Load(a.db); ok {
		return nil
	}
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS tamagotchi_pets (
			channel TEXT PRIMARY KEY COLLATE NOCASE,
			name TEXT NOT NULL DEFAULT 'YnM & Muse',
			species TEXT NOT NULL DEFAULT 'robot',
			xp REAL NOT NULL DEFAULT 0,
			satiety REAL NOT NULL DEFAULT 70,
			thirst REAL NOT NULL DEFAULT 70,
			energy REAL NOT NULL DEFAULT 80,
			happiness REAL NOT NULL DEFAULT 70,
			health REAL NOT NULL DEFAULT 90,
			clean REAL NOT NULL DEFAULT 85,
			care_count INTEGER NOT NULL DEFAULT 0,
			born_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE IF NOT EXISTS tamagotchi_care_log (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			channel TEXT NOT NULL COLLATE NOCASE,
			who TEXT NOT NULL,
			action TEXT NOT NULL,
			created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE INDEX IF NOT EXISTS idx_tama_log_chan ON tamagotchi_care_log(channel, action)`,
		`CREATE TABLE IF NOT EXISTS tamagotchi_daily (
			channel TEXT NOT NULL COLLATE NOCASE,
			who_key TEXT NOT NULL,
			day TEXT NOT NULL,
			action TEXT NOT NULL,
			count INTEGER NOT NULL DEFAULT 0,
			PRIMARY KEY (channel, who_key, day, action)
		)`,
		`CREATE TABLE IF NOT EXISTS tamagotchi_announce (
			channel TEXT NOT NULL COLLATE NOCASE,
			day TEXT NOT NULL,
			count INTEGER NOT NULL DEFAULT 0,
			PRIMARY KEY (channel, day)
		)`,
	}
	for _, s := range stmts {
		if _, err := a.db.Exec(s); err != nil {
			return err
		}
	}
	// Migráció meglévő táblára: tisztaság oszlop.
	for col, ddl := range map[string]string{"clean": "REAL NOT NULL DEFAULT 85", "creator": "TEXT NOT NULL DEFAULT ''", "generation": "INTEGER NOT NULL DEFAULT 1", "deleted": "INTEGER NOT NULL DEFAULT 0"} {
		var has int
		_ = a.db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('tamagotchi_pets') WHERE name=?`, col).Scan(&has)
		if has == 0 {
			_, _ = a.db.Exec(`ALTER TABLE tamagotchi_pets ADD COLUMN ` + col + ` ` + ddl)
		}
	}
	tamagotchiEnsured.Store(a.db, true)
	return nil
}

func tamaChan(channel string) string {
	return strings.ToLower(strings.TrimSpace(channel))
}

// TamagotchiGet returns the pet for a channel, creating the robot
// "YnM & Muse" on first use.
func (a *AdminDB) TamagotchiGet(channel string) (*TamagotchiPet, error) {
	if err := a.ensureTamagotchi(); err != nil {
		return nil, err
	}
	ch := tamaChan(channel)
	if _, err := a.db.Exec(`INSERT OR IGNORE INTO tamagotchi_pets (channel) VALUES (?)`, ch); err != nil {
		return nil, err
	}
	var p TamagotchiPet
	var born, updated string
	var deleted int
	err := a.db.QueryRow(`SELECT channel, name, species, xp, satiety, thirst,
		energy, happiness, health, clean, care_count, creator, generation, deleted, born_at, updated_at
		FROM tamagotchi_pets WHERE channel=?`, ch).Scan(
		&p.Channel, &p.Name, &p.Species, &p.XP, &p.Satiety, &p.Thirst,
		&p.Energy, &p.Happiness, &p.Health, &p.Clean, &p.CareCount, &p.Creator, &p.Generation, &deleted, &born, &updated)
	if err != nil {
		return nil, err
	}
	p.Deleted = deleted != 0
	p.BornAt = parseTamaTime(born)
	p.UpdatedAt = parseTamaTime(updated)
	return &p, nil
}

func parseTamaTime(s string) time.Time {
	for _, layout := range []string{"2006-01-02 15:04:05", time.RFC3339} {
		if t, err := time.ParseInLocation(layout, s, time.UTC); err == nil {
			return t
		}
	}
	return time.Now().UTC()
}

var TamaSpecies = map[string]bool{"robot": true, "cat": true, "dragon": true, "imp": true}

func (a *AdminDB) TamagotchiSetConfig(channel, name, species string, creator ...string) error {
	if err := a.ensureTamagotchi(); err != nil {
		return err
	}
	species = strings.ToLower(strings.TrimSpace(species))
	name = strings.TrimSpace(name)
	if !TamaSpecies[species] {
		return fmt.Errorf("invalid species")
	}
	if name == "" || len([]rune(name)) > 40 {
		return fmt.Errorf("invalid name")
	}
	ch := tamaChan(channel)
	if _, err := a.db.Exec(`INSERT OR IGNORE INTO tamagotchi_pets(channel) VALUES(?)`, ch); err != nil {
		return err
	}
	cr := ""
	if len(creator) > 0 {
		cr = strings.TrimSpace(creator[0])
	}
	_, err := a.db.Exec(`UPDATE tamagotchi_pets SET name=?,species=?,deleted=0,creator=CASE WHEN creator='' OR deleted=1 THEN ? ELSE creator END,updated_at=CURRENT_TIMESTAMP WHERE channel=?`, name, species, cr, ch)
	return err
}

// Életciklus: 1 valós év után admin/owner újat kezdhet; előtte
// törölni/újrakezdeni csak létrehozó admin vagy owner. Időt
// (born_at) semmilyen config nem állíthat előre.
func TamaCanLifecycle(pet *TamagotchiPet, actor string, isOwner bool, now time.Time) bool {
	if isOwner {
		return true
	}
	if TamaAgeDays(pet, now) >= 365 {
		return true
	}
	return pet.Creator != "" && strings.EqualFold(pet.Creator, actor)
}
func (a *AdminDB) TamagotchiLifecycle(channel, actor string, isOwner bool, remove bool) error {
	pet, err := a.TamagotchiGet(channel)
	if err != nil {
		return err
	}
	if !TamaCanLifecycle(pet, actor, isOwner, time.Now()) {
		return fmt.Errorf("only creator admin or owner")
	}
	ch := tamaChan(channel)
	if remove {
		_, err = a.db.Exec(`UPDATE tamagotchi_pets SET deleted=1,updated_at=CURRENT_TIMESTAMP WHERE channel=?`, ch)
		return err
	}
	_, err = a.db.Exec(`UPDATE tamagotchi_pets SET xp=0,satiety=70,thirst=70,energy=80,happiness=70,health=90,clean=85,care_count=0,creator=?,generation=generation+1,deleted=0,born_at=CURRENT_TIMESTAMP,updated_at=CURRENT_TIMESTAMP WHERE channel=?`, actor, ch)
	if err == nil {
		_, _ = a.db.Exec(`DELETE FROM tamagotchi_care_log WHERE channel=?`, ch)
		_, _ = a.db.Exec(`DELETE FROM tamagotchi_daily WHERE channel=?`, ch)
		_, _ = a.db.Exec(`DELETE FROM tamagotchi_announce WHERE channel=?`, ch)
	}
	return err
}

// TamagotchiSave stores the (decayed/cared) state.
func (a *AdminDB) TamagotchiSave(p *TamagotchiPet) error {
	if err := a.ensureTamagotchi(); err != nil {
		return err
	}
	_, err := a.db.Exec(`UPDATE tamagotchi_pets SET xp=?, satiety=?, thirst=?,
		energy=?, happiness=?, health=?, clean=?, care_count=?, updated_at=CURRENT_TIMESTAMP
		WHERE channel=?`,
		p.XP, p.Satiety, p.Thirst, p.Energy, p.Happiness, p.Health, p.Clean,
		p.CareCount, tamaChan(p.Channel))
	return err
}

// TamagotchiDailyCount returns today's count for who/action and
// increments it when under limit. ok=false means limit reached.
// TamagotchiDailySum: mai gondozások összege egy kulcsra (a "total" sor nélkül).
func (a *AdminDB) TamagotchiDailySum(channel, whoKey string) (int, error) {
	if err := a.ensureTamagotchi(); err != nil {
		return 0, err
	}
	var n int
	err := a.db.QueryRow(`SELECT COALESCE(SUM(count),0) FROM tamagotchi_daily
		WHERE channel=? AND who_key=? AND day=? AND action<>'total'`,
		tamaChan(channel), whoKey, time.Now().Format("2006-01-02")).Scan(&n)
	return n, err
}

func (a *AdminDB) TamagotchiDailyInc(channel, whoKey, action string, limit int) (bool, error) {
	if err := a.ensureTamagotchi(); err != nil {
		return false, err
	}
	day := time.Now().Format("2006-01-02")
	ch := tamaChan(channel)
	var n int
	err := a.db.QueryRow(`SELECT count FROM tamagotchi_daily
		WHERE channel=? AND who_key=? AND day=? AND action=?`,
		ch, whoKey, day, action).Scan(&n)
	if err != nil && err != sql.ErrNoRows {
		return false, err
	}
	if n >= limit {
		return false, nil
	}
	_, err = a.db.Exec(`INSERT INTO tamagotchi_daily (channel, who_key, day, action, count)
		VALUES (?, ?, ?, ?, 1)
		ON CONFLICT(channel, who_key, day, action) DO UPDATE SET count=count+1`,
		ch, whoKey, day, action)
	return err == nil, err
}

func (a *AdminDB) TamagotchiLogCare(channel, who, action string) error {
	if err := a.ensureTamagotchi(); err != nil {
		return err
	}
	_, err := a.db.Exec(`INSERT INTO tamagotchi_care_log (channel, who, action)
		VALUES (?, ?, ?)`, tamaChan(channel), who, action)
	return err
}

// TamagotchiRanking: top carers for an action group. Registered
// nicks by name, guests already stored aggregated as "vendégek".
func (a *AdminDB) TamagotchiRanking(channel string, actions []string, limit int) ([]TamagotchiCareRank, error) {
	if err := a.ensureTamagotchi(); err != nil {
		return nil, err
	}
	if len(actions) == 0 {
		return nil, nil
	}
	ph := strings.TrimSuffix(strings.Repeat("?,", len(actions)), ",")
	args := []interface{}{tamaChan(channel)}
	for _, act := range actions {
		args = append(args, act)
	}
	args = append(args, limit)
	rows, err := a.db.Query(`SELECT who, COUNT(*) AS c FROM tamagotchi_care_log
		WHERE channel=? AND action IN (`+ph+`)
		GROUP BY who ORDER BY c DESC, who ASC LIMIT ?`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []TamagotchiCareRank
	for rows.Next() {
		var r TamagotchiCareRank
		if err := rows.Scan(&r.Who, &r.Count); err == nil {
			out = append(out, r)
		}
	}
	return out, rows.Err()
}

// TamagotchiAllPets for the public page ranking (live data).
func (a *AdminDB) TamagotchiAllPets() ([]TamagotchiPet, error) {
	if err := a.ensureTamagotchi(); err != nil {
		return nil, err
	}
	rows, err := a.db.Query(`SELECT channel, name, species, xp, satiety, thirst,
		energy, happiness, health, clean, care_count, creator, generation, deleted, born_at, updated_at
		FROM tamagotchi_pets ORDER BY xp DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []TamagotchiPet
	for rows.Next() {
		var p TamagotchiPet
		var born, updated string
		var deleted int
		if err := rows.Scan(&p.Channel, &p.Name, &p.Species, &p.XP, &p.Satiety,
			&p.Thirst, &p.Energy, &p.Happiness, &p.Health, &p.Clean, &p.CareCount, &p.Creator, &p.Generation, &deleted,
			&born, &updated); err != nil {
			continue
		}
		p.Deleted = deleted != 0
		p.Deleted = deleted != 0
		p.BornAt = parseTamaTime(born)
		p.UpdatedAt = parseTamaTime(updated)
		out = append(out, p)
	}
	return out, rows.Err()
}

// TamagotchiAnnounceInc caps status announcements at max per day
// per channel (Márkus: napi max 3, 08/13/19). ok=false when cap reached.
func (a *AdminDB) TamagotchiAnnounceInc(channel string, max int) (bool, error) {
	if err := a.ensureTamagotchi(); err != nil {
		return false, err
	}
	day := time.Now().Format("2006-01-02")
	ch := tamaChan(channel)
	var n int
	err := a.db.QueryRow(`SELECT count FROM tamagotchi_announce
		WHERE channel=? AND day=?`, ch, day).Scan(&n)
	if err != nil && err != sql.ErrNoRows {
		return false, err
	}
	if n >= max {
		return false, nil
	}
	_, err = a.db.Exec(`INSERT INTO tamagotchi_announce (channel, day, count)
		VALUES (?, ?, 1)
		ON CONFLICT(channel, day) DO UPDATE SET count=count+1`, ch, day)
	return err == nil, err
}

// ---------- növekedés / állapot ----------

func TamaLevel(xp float64) int { return int(math.Sqrt(xp/50)) + 1 }

// Valós élet (Márkus): 1 valós év = 10 tama év, kikelés 1 hét.
func TamaAgeYears(pet *TamagotchiPet, now time.Time) float64 {
	d := now.Sub(pet.BornAt).Hours() / 24
	if d < 0 {
		d = 0
	}
	return d / 365 * 10
}
func TamaHatchDaysLeft(pet *TamagotchiPet, now time.Time) int {
	left := 7 - TamaAgeDays(pet, now)
	if left < 0 {
		left = 0
	}
	return left
}
func TamaStageForPet(pet *TamagotchiPet, now time.Time) string {
	if TamaAgeDays(pet, now) < 7 {
		return "egg"
	}
	y := TamaAgeYears(pet, now)
	switch {
	case y < 1:
		return "baby"
	case y < 5:
		return "kid"
	case y < 10:
		return "adult"
	default:
		return "legend"
	}
}
func TamaStage(xp float64) string { // legacy XP stage, élő petnél TamaStageForPet
	switch {
	case xp < 20:
		return "egg"
	case xp < 100:
		return "baby"
	case xp < 300:
		return "kid"
	case xp < 800:
		return "adult"
	default:
		return "legend"
	}
}

func TamaClamp(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 100 {
		return 100
	}
	return v
}

func TamaNight(t time.Time) bool { h := t.Hour(); return h >= 23 || h < 7 }

// TamaDecay: időalapú változás. Éjszaka alszik/töltődik (energia
// vissza, lassabb éhség/szomj). Elhanyagolva beteg lesz, de nem
// hal meg végleg (egészség padló 10).
func TamaDecay(pet *TamagotchiPet, now time.Time) {
	hours := now.Sub(pet.UpdatedAt).Hours()
	if hours <= 0 {
		return
	}
	if hours > 24*14 {
		hours = 24 * 14
	}
	steps := int(hours)
	frac := hours - float64(steps)
	for i := 0; i <= steps; i++ {
		h := 1.0
		if i == steps {
			h = frac
		}
		if h <= 0 {
			continue
		}
		at := pet.UpdatedAt.Add(time.Duration(float64(i) * float64(time.Hour)))
		if TamaNight(at) {
			pet.Energy = TamaClamp(pet.Energy + 7*h)
			pet.Satiety = TamaClamp(pet.Satiety - 1.2*h)
			pet.Thirst = TamaClamp(pet.Thirst - 1.5*h)
			pet.Happiness = TamaClamp(pet.Happiness - 0.5*h)
		} else {
			pet.Energy = TamaClamp(pet.Energy - 2*h)
			pet.Satiety = TamaClamp(pet.Satiety - 3*h)
			pet.Thirst = TamaClamp(pet.Thirst - 4*h)
			pet.Happiness = TamaClamp(pet.Happiness - 1.5*h)
		}
		pet.Clean = TamaClamp(pet.Clean - 1*h)
		if pet.Satiety < 20 || pet.Thirst < 20 || pet.Clean < 20 {
			pet.Health = TamaClamp(pet.Health - 1.2*h)
			if pet.Health < 10 {
				pet.Health = 10
			}
		} else if pet.Health < 100 {
			pet.Health = TamaClamp(pet.Health + 0.6*h)
		}
	}
	pet.UpdatedAt = now
}

func TamaAgeDays(pet *TamagotchiPet, now time.Time) int {
	d := int(now.Sub(pet.BornAt).Hours() / 24)
	if d < 0 {
		return 0
	}
	return d
}

// TamagotchiActionCount: összes gondozás egy akcióból (pl. feed =
// letöltött filmek a robot gyomrában).
func (a *AdminDB) TamagotchiActionCount(channel, action string) int64 {
	if err := a.ensureTamagotchi(); err != nil {
		return 0
	}
	var n int64
	_ = a.db.QueryRow(`SELECT COUNT(*) FROM tamagotchi_care_log
		WHERE channel=? AND action=?`, tamaChan(channel), action).Scan(&n)
	return n
}
