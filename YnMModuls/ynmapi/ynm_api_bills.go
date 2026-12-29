package ynmapi

// Számla nyilvántartás admin API.
// GET  /bills?month=2026-12  -> lista + havi összesítő (admin/owner)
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
	created_by TEXT NOT NULL,
	created_at DATETIME NOT NULL,
	paid_at DATETIME,
	reminded_at DATETIME
);
CREATE INDEX IF NOT EXISTS idx_bills_month ON bills(substr(COALESCE(due_date, created_at),1,7));
CREATE INDEX IF NOT EXISTS idx_bills_status ON bills(status);
`

func openBillsDB() (*sql.DB, error) {
	if dir := filepath.Dir(billsDBPath); dir != "." && dir != "" {
		_ = os.MkdirAll(dir, 0700)
	}
	db, err := sql.Open("sqlite3", billsDBPath+"?_journal_mode=WAL&_sync=NORMAL&_timeout=5000")
	if err != nil {
		return nil, err
	}
	if _, err := db.Exec(billsSchema); err != nil {
		_ = db.Close()
		return nil, err
	}
	_, _ = db.Exec("ALTER TABLE bills ADD COLUMN reminded_at DATETIME")
	_ = os.Chmod(billsDBPath, 0600)
	return db, nil
}

type billJSON struct {
	ID          int64  `json:"id"`
	Category    string `json:"category"`
	AmountCents int64  `json:"amount_cents"`
	Currency    string `json:"currency"`
	DueDate     string `json:"due_date,omitempty"`
	Note        string `json:"note,omitempty"`
	Provider    string `json:"provider,omitempty"`
	Source      string `json:"source"`
	Status      string `json:"status"`
	CreatedBy   string `json:"created_by"`
	CreatedAt   string `json:"created_at"`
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
		query := `SELECT id, category, amount_cents, currency, COALESCE(due_date,''),
			note, provider, source, status, created_by, created_at FROM bills`
		var args []interface{}
		if month != "" {
			query += ` WHERE substr(COALESCE(due_date, created_at),1,7)=?`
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
				&b.Note, &b.Provider, &b.Source, &b.Status, &b.CreatedBy, &created); err != nil {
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
			Category    string `json:"category"`
			AmountCents int64  `json:"amount_cents"`
			Currency    string `json:"currency"`
			DueDate     string `json:"due_date"`
			Note        string `json:"note"`
			Provider    string `json:"provider"`
			Source      string `json:"source"`
			ExternalID  string `json:"external_id"`
			Status      string `json:"status"`
			CreatedBy   string `json:"created_by"`
			Recipient   string `json:"recipient"`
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
		if req.CreatedBy == "" {
			req.CreatedBy = "YnM"
		}
		var due, external interface{}
		if req.DueDate != "" {
			due = req.DueDate
		}
		if req.ExternalID != "" {
			external = req.ExternalID
		}
		res, err := db.Exec(`INSERT OR IGNORE INTO bills
			(category, amount_cents, currency, due_date, note, provider, source, external_id, status, created_by, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			req.Category, req.AmountCents, req.Currency, due, req.Note, req.Provider,
			req.Source, external, req.Status, req.CreatedBy, time.Now())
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
		Category    string `json:"category"`
		Provider    string `json:"provider"`
		Recipient   string `json:"recipient"`
		ExternalID  string `json:"external_id"`
		AmountCents int64  `json:"amount_cents"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": "hibás kérés"})
		return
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
		external_id TEXT PRIMARY KEY,
		category TEXT NOT NULL,
		processed_at DATETIME NOT NULL
	)`); err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": "adatbázis hiba"})
		return
	}
	if req.ExternalID != "" {
		res, err := db.Exec("INSERT OR IGNORE INTO bill_confirmations (external_id, category, processed_at) VALUES (?, ?, ?)",
			req.ExternalID, category, time.Now())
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
	args := []interface{}{time.Now()}
	for _, c := range cats {
		args = append(args, c)
	}
	query := `UPDATE bills SET status='paid', paid_at=?
		WHERE category IN (` + placeholders + `) AND status IN ('unpaid','proposed')`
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
