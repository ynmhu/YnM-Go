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

// Számla nyilvántartás API izolált felhasználói tárakkal + ACL-lel.
// GET  /bills?month=2026-12[&owner=Joska] -> saját + ACL-lel megosztott lista
// A bot owner mindent lát; admin más tárát csak ACL-lel.
// POST /bills                -> számla vagy e-mail javaslat rögzítése
// E-mail javaslat: {"category":"villany","amount_cents":12345,
//   "due_date":"2027-01-15","provider":"Hidroelectrica","source":"email",
//   "external_id":"gmail-message-id","status":"proposed"}
// Az external_id egyedi, ugyanaz a levél nem kerül be kétszer.
// Jelszó/cookie itt sincs: a leveleket Muse olvassa a csatlakoztatott
// Gmail/Mailcow fiókokból, és csak a kinyert adatot küldi ide jóváhagyással.

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	_ "github.com/mattn/go-sqlite3"
)

const billsDBPath = "data/szamla.db"

const billsSchema = `
CREATE TABLE IF NOT EXISTS bills (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	category TEXT NOT NULL,
	amount_cents INTEGER NOT NULL CHECK(amount_cents > 0),
	currency TEXT NOT NULL DEFAULT 'RON',
	due_date TEXT,
	note TEXT NOT NULL DEFAULT '',
	provider TEXT NOT NULL DEFAULT '',
	source TEXT NOT NULL DEFAULT 'manual',
	external_id TEXT UNIQUE,
	status TEXT NOT NULL DEFAULT 'unpaid' CHECK(status IN ('proposed','unpaid','paid')),
	owner_account TEXT NOT NULL DEFAULT 'Markus',
	created_by TEXT NOT NULL,
	created_at DATETIME NOT NULL,
	paid_at DATETIME,
	reminded_at DATETIME
);
CREATE INDEX IF NOT EXISTS idx_bills_month ON bills(substr(COALESCE(due_date, created_at),1,7));
CREATE INDEX IF NOT EXISTS idx_bills_status ON bills(status);
CREATE TABLE IF NOT EXISTS bill_acl (
	owner_account TEXT NOT NULL COLLATE NOCASE,
	user_account TEXT NOT NULL COLLATE NOCASE,
	can_view INTEGER NOT NULL DEFAULT 0,
	can_edit INTEGER NOT NULL DEFAULT 0,
	can_add INTEGER NOT NULL DEFAULT 0,
	can_delete INTEGER NOT NULL DEFAULT 0,
	can_pay INTEGER NOT NULL DEFAULT 0,
	granted_by TEXT NOT NULL,
	updated_at DATETIME NOT NULL,
	PRIMARY KEY(owner_account, user_account)
);
CREATE INDEX IF NOT EXISTS idx_bill_acl_user ON bill_acl(user_account);
`

func openBillsDB() (*sql.DB, error) { return openBillsDBAt(billsDBPath) }

func openBillsDBAt(path string) (*sql.DB, error) {
	if dir := filepath.Dir(path); dir != "." && dir != "" {
		_ = os.MkdirAll(dir, 0700)
	}
	db, err := sql.Open("sqlite3", path+"?_journal_mode=WAL&_sync=NORMAL&_timeout=5000")
	if err != nil {
		return nil, err
	}
	if _, err := db.Exec(billsSchema); err != nil {
		_ = db.Close()
		return nil, err
	}
	_, _ = db.Exec("ALTER TABLE bills ADD COLUMN reminded_at DATETIME")
	_, _ = db.Exec("ALTER TABLE bills ADD COLUMN owner_account TEXT NOT NULL DEFAULT 'Markus'")
	_, _ = db.Exec(`UPDATE bills SET owner_account=created_by
		WHERE (owner_account='' OR owner_account='Markus')
		  AND created_by<>'' AND created_by<>'YnM' AND created_by<>'system'`)
	_, _ = db.Exec("CREATE INDEX IF NOT EXISTS idx_bills_owner ON bills(owner_account)")
	_ = os.Chmod(path, 0600)
	return db, nil
}

type billJSON struct {
	ID           int64  `json:"id"`
	Category     string `json:"category"`
	AmountCents  int64  `json:"amount_cents"`
	Currency     string `json:"currency"`
	DueDate      string `json:"due_date,omitempty"`
	Note         string `json:"note,omitempty"`
	Provider     string `json:"provider,omitempty"`
	Source       string `json:"source"`
	Status       string `json:"status"`
	OwnerAccount string `json:"owner_account"`
	CreatedBy    string `json:"created_by"`
	CreatedAt    string `json:"created_at"`
}

func billAPIRoleLevel(role string) int {
	switch strings.ToLower(strings.TrimSpace(role)) {
	case "owner":
		return 4
	case "admin":
		return 3
	case "mod", "operator", "op":
		return 2
	case "vip":
		return 1
	default:
		return 0
	}
}

// billAPIActor: bejelentkezett felhasználó; üres/system csak localhost
// automatizálás (panel service / e-mail import), Markus tárára korlátozva.
func (p *YnMApiPlugin) billAPIActor(r *http.Request) (string, int) {
	username := strings.TrimSpace(r.Header.Get("X-Username"))
	if username == "" || strings.EqualFold(username, "system") {
		return "", 0
	}
	level := billAPIRoleLevel(p.GetUserEffectiveRole(username))
	if level == 0 {
		level = billAPIRoleLevel(p.getUserRole(username))
	}
	return username, level
}

func billAPIHasACL(db *sql.DB, workspace, actor, column string) bool {
	var n int
	err := db.QueryRow(`SELECT COUNT(*) FROM bill_acl
		WHERE owner_account=? COLLATE NOCASE AND user_account=? COLLATE NOCASE AND `+column+`=1`,
		workspace, actor).Scan(&n)
	return err == nil && n > 0
}

// billAPICan: action = can_view/can_add/can_pay. Owner mindent,
// tulajdonos (VIP+) a sajátját, más csak ACL-lel.
func billAPICan(db *sql.DB, actor string, actorLevel int, workspace, column string) bool {
	if actor == "" {
		return strings.EqualFold(workspace, "Markus")
	}
	if actorLevel >= 4 {
		return true
	}
	if strings.EqualFold(actor, workspace) && actorLevel >= 1 {
		return true
	}
	return billAPIHasACL(db, workspace, actor, column)
}

func billAPIVisibleOwners(db *sql.DB, actor string, actorLevel int) []string {
	if actor == "" {
		return []string{"Markus"}
	}
	seen := map[string]bool{}
	var owners []string
	if actorLevel >= 1 {
		owners = append(owners, actor)
		seen[strings.ToLower(actor)] = true
	}
	rows, err := db.Query(`SELECT owner_account FROM bill_acl
		WHERE user_account=? COLLATE NOCASE AND can_view=1 ORDER BY owner_account`, actor)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var owner string
			if rows.Scan(&owner) == nil && !seen[strings.ToLower(owner)] {
				seen[strings.ToLower(owner)] = true
				owners = append(owners, owner)
			}
		}
	}
	return owners
}

func (p *YnMApiPlugin) handleBills(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	db, err := openBillsDB()
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": "számla adatbázis hiba"})
		return
	}
	defer db.Close()

	switch r.Method {
	case http.MethodGet:
		month := strings.TrimSpace(r.URL.Query().Get("month"))
		if month != "" {
			if _, err := time.Parse("2006-01", month); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": "hibás month, formátum ÉÉÉÉ-HH"})
				return
			}
		}
		actor, actorLevel := p.billAPIActor(r)
		ownerFilter := strings.TrimSpace(r.URL.Query().Get("owner"))
		query := `SELECT id, category, amount_cents, currency, COALESCE(due_date,''),
			note, provider, source, status, owner_account, created_by, created_at FROM bills WHERE 1=1`
		var args []interface{}
		if actorLevel < 4 {
			owners := billAPIVisibleOwners(db, actor, actorLevel)
			if ownerFilter != "" {
				allowed := false
				for _, o := range owners {
					if strings.EqualFold(o, ownerFilter) {
						allowed = true
					}
				}
				if !allowed {
					w.WriteHeader(http.StatusForbidden)
					json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": "nincs view jog ehhez a számlatárhoz"})
					return
				}
				owners = []string{ownerFilter}
			}
			if len(owners) == 0 {
				json.NewEncoder(w).Encode(map[string]interface{}{
					"success": true, "month": month, "bills": []billJSON{},
					"totals_cents": map[string]int64{"unpaid": 0, "paid": 0, "proposed": 0},
				})
				return
			}
			placeholders := strings.TrimSuffix(strings.Repeat("?,", len(owners)), ",")
			query += ` AND owner_account COLLATE NOCASE IN (` + placeholders + `)`
			for _, o := range owners {
				args = append(args, o)
			}
		} else if ownerFilter != "" {
			query += ` AND owner_account=? COLLATE NOCASE`
			args = append(args, ownerFilter)
		}
		if month != "" {
			query += ` AND substr(COALESCE(due_date, created_at),1,7)=?`
			args = append(args, month)
		}
		query += ` ORDER BY COALESCE(due_date, created_at) DESC, id DESC LIMIT 200`
		rows, err := db.Query(query, args...)
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": "lekérdezési hiba"})
			return
		}
		defer rows.Close()
		bills := []billJSON{}
		totals := map[string]int64{"unpaid": 0, "paid": 0, "proposed": 0}
		for rows.Next() {
			var b billJSON
			var created time.Time
			if err := rows.Scan(&b.ID, &b.Category, &b.AmountCents, &b.Currency, &b.DueDate,
				&b.Note, &b.Provider, &b.Source, &b.Status, &b.OwnerAccount, &b.CreatedBy, &created); err != nil {
				continue
			}
			b.CreatedAt = created.Format("2006-01-02 15:04")
			bills = append(bills, b)
			totals[b.Status] += b.AmountCents
		}
		json.NewEncoder(w).Encode(map[string]interface{}{
			"success": true, "month": month, "bills": bills, "totals_cents": totals,
		})
	case http.MethodPost:
		var req struct {
			Category     string `json:"category"`
			AmountCents  int64  `json:"amount_cents"`
			Currency     string `json:"currency"`
			DueDate      string `json:"due_date"`
			Note         string `json:"note"`
			Provider     string `json:"provider"`
			Source       string `json:"source"`
			ExternalID   string `json:"external_id"`
			Status       string `json:"status"`
			CreatedBy    string `json:"created_by"`
			Recipient    string `json:"recipient"`
			OwnerAccount string `json:"owner_account"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": "hibás kérés"})
			return
		}
		req.Category = strings.ToLower(strings.TrimSpace(req.Category))
		switch req.Category {
		case "nextgen":
			req.Category = "next"
		case "next-erzsike", "next_erzsike", "erzsike":
			req.Category = "next2"
		case "eon", "e.on":
			req.Category = "gaz"
		case "hidroelectrica":
			req.Category = "villany"
		}
		// Szolgáltató alapján kategória, ha nincs megadva:
		// E.ON=gáz, Hidroelectrica=villany, NextGen=internet.
		if req.Category == "" {
			provider := strings.ToLower(req.Provider)
			switch {
			case strings.Contains(provider, "e.on") || strings.Contains(provider, "eon"):
				req.Category = "gaz"
			case strings.Contains(provider, "hidroelectrica"):
				req.Category = "villany"
			case strings.Contains(provider, "nextgen"):
				// Két NextGen számla: Márkusé next, Erzsikéé
				// (erzsike@ynm.hu címre érkezik) next2.
				if strings.Contains(strings.ToLower(req.Recipient), "erzsike@ynm.hu") ||
					strings.Contains(strings.ToLower(req.Note), "erzsike") {
					req.Category = "next2"
				} else {
					req.Category = "next"
				}
			}
		}
		if !regexp.MustCompile(`^[a-z0-9_]{2,30}$`).MatchString(req.Category) || req.AmountCents <= 0 || req.AmountCents > 10000000000 {
			w.WriteHeader(http.StatusBadRequest)
			json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": "hibás kategória vagy összeg"})
			return
		}
		if req.Currency == "" {
			req.Currency = "RON"
		}
		if req.Source == "" {
			req.Source = "api"
		}
		if req.Status == "" {
			req.Status = "unpaid"
		}
		if req.Status != "proposed" && req.Status != "unpaid" && req.Status != "paid" {
			w.WriteHeader(http.StatusBadRequest)
			json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": "hibás status"})
			return
		}
		if req.DueDate != "" {
			if _, err := time.Parse("2006-01-02", req.DueDate); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": "hibás due_date"})
				return
			}
		}
		if len([]rune(req.Note)) > 160 || len([]rune(req.Provider)) > 80 || len(req.ExternalID) > 200 {
			w.WriteHeader(http.StatusBadRequest)
			json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": "túl hosszú mező"})
			return
		}
		if req.OwnerAccount == "" {
			req.OwnerAccount = "Markus"
		}
		actor, actorLevel := p.billAPIActor(r)
		if !billAPICan(db, actor, actorLevel, req.OwnerAccount, "can_add") {
			w.WriteHeader(http.StatusForbidden)
			json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": "nincs add jog ehhez a számlatárhoz"})
			return
		}
		if req.CreatedBy == "" {
			if actor != "" {
				req.CreatedBy = actor
			} else {
				req.CreatedBy = "YnM"
			}
		}
		var due, external interface{}
		if req.DueDate != "" {
			due = req.DueDate
		}
		if req.ExternalID != "" {
			external = req.ExternalID
		}
		res, err := db.Exec(`INSERT OR IGNORE INTO bills
			(category, amount_cents, currency, due_date, note, provider, source, external_id, status, owner_account, created_by, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			req.Category, req.AmountCents, req.Currency, due, req.Note, req.Provider,
			req.Source, external, req.Status, req.OwnerAccount, req.CreatedBy, time.Now())
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": "mentési hiba"})
			return
		}
		n, _ := res.RowsAffected()
		id, _ := res.LastInsertId()
		json.NewEncoder(w).Encode(map[string]interface{}{
			"success": true, "id": id, "created": n > 0,
			"duplicate": n == 0,
		})
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

// handleBillsConfirm: fizetési visszaigazoló e-mail alapján automatikus
// fizetett jelölés. Muse olvassa a csatlakoztatott Gmail/Mailcow levelet,
// és csak ezt küldi ide (jelszó/cookie nélkül):
// POST /bills/confirm {"provider":"NextGen","recipient":"erzsike@ynm.hu",
//
//	"external_id":"<levél azonosító>","amount_cents":12345}
//
// NextGen esetén mindkét számla (next + next2) fizetve lesz, mert
// Márkus egyszerre fizeti őket. Ugyanaz a visszaigazoló levél
// external_id alapján csak egyszer dolgozódik fel.
func (p *YnMApiPlugin) handleBillsConfirm(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		Category     string `json:"category"`
		Provider     string `json:"provider"`
		Recipient    string `json:"recipient"`
		ExternalID   string `json:"external_id"`
		AmountCents  int64  `json:"amount_cents"`
		OwnerAccount string `json:"owner_account"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": "hibás kérés"})
		return
	}
	if req.OwnerAccount == "" {
		req.OwnerAccount = "Markus"
	}
	category := strings.ToLower(strings.TrimSpace(req.Category))
	provider := strings.ToLower(req.Provider)
	switch {
	case category == "next" || category == "next2" || category == "nextgen" || strings.Contains(provider, "nextgen"):
		category = "next" // mindkét NextGen
	case category == "gaz" || category == "eon" || strings.Contains(provider, "e.on") || strings.Contains(provider, "eon"):
		category = "gaz"
	case category == "villany" || strings.Contains(provider, "hidroelectrica"):
		category = "villany"
	case category == "viz":
		category = "viz"
	}
	if !regexp.MustCompile(`^[a-z0-9_]{2,30}$`).MatchString(category) {
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": "ismeretlen kategória/szolgáltató"})
		return
	}
	db, err := openBillsDB()
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": "számla adatbázis hiba"})
		return
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS bill_confirmations (
		external_id TEXT NOT NULL,
		owner_account TEXT NOT NULL DEFAULT 'Markus',
		category TEXT NOT NULL,
		processed_at DATETIME NOT NULL,
		PRIMARY KEY(external_id, owner_account)
	)`); err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": "adatbázis hiba"})
		return
	}
	actor, actorLevel := p.billAPIActor(r)
	if !billAPICan(db, actor, actorLevel, req.OwnerAccount, "can_pay") {
		w.WriteHeader(http.StatusForbidden)
		json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": "nincs pay jog ehhez a számlatárhoz"})
		return
	}
	_, _ = db.Exec("ALTER TABLE bill_confirmations ADD COLUMN owner_account TEXT NOT NULL DEFAULT 'Markus'")
	if req.ExternalID != "" {
		res, err := db.Exec("INSERT OR IGNORE INTO bill_confirmations (external_id, owner_account, category, processed_at) VALUES (?, ?, ?, ?)",
			req.ExternalID, req.OwnerAccount, category, time.Now())
		if err == nil {
			if n, _ := res.RowsAffected(); n == 0 {
				json.NewEncoder(w).Encode(map[string]interface{}{"success": true, "duplicate": true, "paid_count": 0})
				return
			}
		}
	}
	cats := []string{category}
	if category == "next" {
		cats = []string{"next", "next2"}
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(cats)), ",")
	args := []interface{}{time.Now(), req.OwnerAccount}
	for _, c := range cats {
		args = append(args, c)
	}
	query := `UPDATE bills SET status='paid', paid_at=?
		WHERE owner_account=? COLLATE NOCASE AND category IN (` + placeholders + `) AND status IN ('unpaid','proposed')`
	// Összeg csak akkor szűr, ha nem NextGen (ott két különböző összeg van).
	if req.AmountCents > 0 && category != "next" {
		query += ` AND amount_cents=?`
		args = append(args, req.AmountCents)
	}
	res, err := db.Exec(query, args...)
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": "mentési hiba"})
		return
	}
	n, _ := res.RowsAffected()
	json.NewEncoder(w).Encode(map[string]interface{}{
		"success": true, "category": category, "paid_count": n, "duplicate": false,
	})
}
