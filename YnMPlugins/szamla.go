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

package ynm

// !szamla számla-nyilvántartás (izolált felhasználói tárak + ACL, privát válasz).
// Példák:
//   !viz 500
//   !villany 123,45 2027-01-15
//   !gaz 250 2027-01-20 Engie
//   !szamla lista | !szamla havi [2026-12]
//   !szamla add internet 80 2027-01-10 Digi
//   !szamla fizetve <id> | !szamla torol <id>
//   !kesz viz  (kategória nyitott számlái fizetve, maradék 0)
//   !kesz next (mindkét NextGen: next + next2 egyszerre fizetve)
// Határidő előtt 2 nappal egyszer emlékeztető megy #Csalad szobába.
// Szolgáltatók: E.ON=gáz, Hidroelectrica=villany, NextGen=next,
// NextGen Erzsike (erzsike@ynm.hu)=next2. Parancs: !kesz next | !kesz next2
// E-mailből érkező javaslatok status='proposed' állapotban kerülhetnek be
// az admin API-n át; elfogadni: !szamla elfogad <id>.

import (
	"database/sql"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	_ "github.com/mattn/go-sqlite3"

	owner "git.ynm.hu/markus/YnM-Go/YnMAdmin"
	"git.ynm.hu/markus/YnM-Go/YnMIrC"
)

const szamlaDBPath = "data/szamla.db"

const szamlaSchema = `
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

type bill struct {
	ID           int64
	Category     string
	AmountCents  int64
	Currency     string
	DueDate      sql.NullString
	Note         string
	Provider     string
	Source       string
	Status       string
	OwnerAccount string
	CreatedBy    string
	CreatedAt    time.Time
}

type SzamlaPlugin struct {
	bot      *YnMIrC.Client
	admin    *owner.YnmAdminPlugin
	db       *sql.DB
	mu       sync.Mutex
	stopChan chan struct{}
	stopOnce sync.Once
}

func NewSzamlaPlugin(bot *YnMIrC.Client, admin *owner.YnmAdminPlugin) *SzamlaPlugin {
	return newSzamlaPlugin(bot, admin, szamlaDBPath)
}

func newSzamlaPlugin(bot *YnMIrC.Client, admin *owner.YnmAdminPlugin, path string) *SzamlaPlugin {
	p := &SzamlaPlugin{bot: bot, admin: admin, stopChan: make(chan struct{})}
	if dir := filepath.Dir(path); dir != "." && dir != "" {
		_ = os.MkdirAll(dir, 0700)
	}
	db, err := sql.Open("sqlite3", path+"?_journal_mode=WAL&_sync=NORMAL&_timeout=5000")
	if err != nil {
		log.Printf("❌ Szamla plugin DB hiba: %v", err)
		return p
	}
	if _, err := db.Exec(szamlaSchema); err != nil {
		log.Printf("❌ Szamla plugin tábla hiba: %v", err)
		_ = db.Close()
		return p
	}
	// Régi DB migrációk: emlékeztető + izolált tulajdonos oszlop.
	_, _ = db.Exec("ALTER TABLE bills ADD COLUMN reminded_at DATETIME")
	_, _ = db.Exec("ALTER TABLE bills ADD COLUMN owner_account TEXT NOT NULL DEFAULT 'Markus'")
	_, _ = db.Exec(`UPDATE bills SET owner_account=created_by
		WHERE (owner_account='' OR owner_account='Markus')
		  AND created_by<>'' AND created_by<>'YnM' AND created_by<>'system'`)
	_, _ = db.Exec("CREATE INDEX IF NOT EXISTS idx_bills_owner ON bills(owner_account)")
	_ = os.Chmod(path, 0600)
	p.db = db
	return p
}

func (p *SzamlaPlugin) Name() string             { return "Szamla" }
func (p *SzamlaPlugin) OnTick() []YnMIrC.Message { return nil }

func (p *SzamlaPlugin) Start() {
	if p.db == nil || p.bot == nil {
		return
	}
	go func() {
		// Indulás után kis késéssel, utána félóránként ellenőrzünk.
		// Küldés csak 08:00-20:00 között, számlánként egyszer.
		timer := time.NewTimer(2 * time.Minute)
		defer timer.Stop()
		for {
			select {
			case <-p.stopChan:
				return
			case <-timer.C:
				p.sendDueReminders(time.Now().In(bucharestLoc))
				timer.Reset(30 * time.Minute)
			}
		}
	}()
}

func (p *SzamlaPlugin) Stop() {
	p.stopOnce.Do(func() { close(p.stopChan) })
}

// sendDueReminders: határidő előtt pontosan 2 nappal, egyszer,
// #Csalad szobába. Fizetett számlára nem küld.
func (p *SzamlaPlugin) sendDueReminders(now time.Time) int {
	if p.db == nil || p.bot == nil || now.Hour() < 8 || now.Hour() >= 20 {
		return 0
	}
	target := now.AddDate(0, 0, 2).Format("2006-01-02")
	p.mu.Lock()
	defer p.mu.Unlock()
	rows, err := p.db.Query(`SELECT id, category, amount_cents, currency, due_date, note, provider, source, status, owner_account, created_by, created_at
		FROM bills
		WHERE due_date=? AND status IN ('unpaid','proposed') AND reminded_at IS NULL
		ORDER BY id`, target)
	if err != nil {
		log.Printf("Szamla emlékeztető lekérdezési hiba: %v", err)
		return 0
	}
	var bills []bill
	for rows.Next() {
		var b bill
		if err := rows.Scan(&b.ID, &b.Category, &b.AmountCents, &b.Currency, &b.DueDate,
			&b.Note, &b.Provider, &b.Source, &b.Status, &b.OwnerAccount, &b.CreatedBy, &b.CreatedAt); err == nil {
			bills = append(bills, b)
		}
	}
	rows.Close()
	sent := 0
	for _, b := range bills {
		provider := ""
		if b.Provider != "" {
			provider = " (" + b.Provider + ")"
		}
		// Izoláció: Márkus családi emlékeztetője #Csaladba megy,
		// más felhasználó számlája csak neki privátban.
		dest := "#Csalad"
		if !strings.EqualFold(b.OwnerAccount, "Markus") {
			dest = b.OwnerAccount
		}
		p.bot.SendMessageDirect(dest, fmt.Sprintf(
			ynmPick(b.OwnerAccount, "🧾 Emlékeztető: %s%s számla határideje 2 nap múlva (%s), összeg: %s. Fizetés után: !kesz %s", "🧾 Memento: factura %s%s are scadența peste 2 zile (%s), sumă: %s. După plată: !kesz %s", "🧾 Reminder: the %s%s bill is due in 2 days (%s), amount: %s. After paying: !kesz %s", "🧾 Напоминание: срок счёта %s%s через 2 дня (%s), сумма: %s. После оплаты: !kesz %s", "🧾 Erinnerung: Die %s%s-Rechnung ist in 2 Tagen fällig (%s), Betrag: %s. Nach dem Bezahlen: !kesz %s"),
			billCategoryLabel(b.Category, ynmLang(b.OwnerAccount)), provider, target,
			formatBillAmount(b.AmountCents, b.Currency), b.Category))
		if _, err := p.db.Exec("UPDATE bills SET reminded_at=? WHERE id=?", now, b.ID); err == nil {
			sent++
		}
	}
	return sent
}

var billCategoryAliases = map[string]string{
	"viz": "viz", "apa": "viz", "water": "viz",
	"villany": "villany", "aram": "villany", "electricitate": "villany", "curent": "villany",
	"gaz": "gaz", "gas": "gaz",
	"internet": "internet", "telefon": "telefon", "mobil": "telefon",
	"futes": "futes", "szemet": "szemet", "biztositas": "biztositas",
	"hitel": "hitel", "lakber": "lakber", "kozos": "kozos", "egyeb": "egyeb",
	"eon": "gaz", "e_on": "gaz", "hidroelectrica": "villany",
	"next": "next", "nextgen": "next", "next2": "next2",
	"next-erzsike": "next2", "next_erzsike": "next2", "erzsike": "next2",
}

func normalizeBillCategory(raw string) string {
	c := foldHU(raw)
	if alias, ok := billCategoryAliases[c]; ok {
		return alias
	}
	c = strings.ReplaceAll(c, "-", "_")
	c = strings.ReplaceAll(c, " ", "_")
	if alias, ok := billCategoryAliases[c]; ok {
		return alias
	}
	if matched, _ := regexp.MatchString(`^[a-z0-9_]{2,30}$`, c); matched {
		return c
	}
	return ""
}

func billCategoryLabel(category, lang string) string {
	switch category {
	case "viz":
		return ynmPickLang(lang, "💧 Víz", "💧 Apă", "💧 Water", "💧 Вода", "💧 Wasser")
	case "villany":
		return ynmPickLang(lang, "💡 Villany", "💡 Electricitate", "💡 Electricity", "💡 Электричество", "💡 Strom")
	case "gaz":
		return ynmPickLang(lang, "🔥 Gáz", "🔥 Gaz", "🔥 Gas", "🔥 Газ", "🔥 Gas")
	case "internet":
		return "🌐 Internet"
	case "telefon":
		return ynmPickLang(lang, "📱 Telefon", "📱 Telefon", "📱 Phone", "📱 Телефон", "📱 Telefon")
	case "futes":
		return ynmPickLang(lang, "♨️ Fűtés", "♨️ Încălzire", "♨️ Heating", "♨️ Отопление", "♨️ Heizung")
	case "szemet":
		return ynmPickLang(lang, "🗑️ Szemét", "🗑️ Gunoi", "🗑️ Garbage", "🗑️ Мусор", "🗑️ Müll")
	case "biztositas":
		return ynmPickLang(lang, "🛡️ Biztosítás", "🛡️ Asigurare", "🛡️ Insurance", "🛡️ Страхование", "🛡️ Versicherung")
	case "hitel":
		return ynmPickLang(lang, "🏦 Hitel", "🏦 Credit", "🏦 Loan", "🏦 Кредит", "🏦 Kredit")
	case "lakber":
		return ynmPickLang(lang, "🏠 Lakbér", "🏠 Chirie", "🏠 Rent", "🏠 Аренда", "🏠 Miete")
	case "kozos":
		return ynmPickLang(lang, "🏢 Közös költség", "🏢 Cheltuieli comune", "🏢 Common costs", "🏢 Общие расходы", "🏢 Nebenkosten")
	case "egyeb":
		return ynmPickLang(lang, "🧾 Egyéb", "🧾 Altele", "🧾 Other", "🧾 Прочее", "🧾 Sonstiges")
	case "next":
		return "🌐 NextGen"
	case "next2":
		return "🌐 NextGen Erzsike"
	}
	return "🧾 " + category
}

// parseBillAmount accepts 500, 500.25, 500,25 and an optional RON/lei suffix.
func parseBillAmount(raw, lang string) (int64, error) {
	s := strings.ToLower(strings.TrimSpace(raw))
	s = strings.TrimSuffix(s, "ron")
	s = strings.TrimSuffix(s, "lei")
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, fmt.Errorf("%s", ynmPickLang(lang, "hiányzik az összeg", "lipsește suma", "the amount is missing", "отсутствует сумма", "der Betrag fehlt"))
	}
	// Romanian thousand separator + decimal comma: 1.234,56
	if strings.Contains(s, ".") && strings.Contains(s, ",") {
		s = strings.ReplaceAll(s, ".", "")
	}
	s = strings.ReplaceAll(s, ",", ".")
	parts := strings.Split(s, ".")
	if len(parts) > 2 || parts[0] == "" {
		return 0, fmt.Errorf(ynmPickLang(lang, "hibás összeg: %s", "sumă invalidă: %s", "invalid amount: %s", "неверная сумма: %s", "ungültiger Betrag: %s"), raw)
	}
	whole, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil || whole < 0 || whole > 100000000 {
		return 0, fmt.Errorf(ynmPickLang(lang, "hibás összeg: %s", "sumă invalidă: %s", "invalid amount: %s", "неверная сумма: %s", "ungültiger Betrag: %s"), raw)
	}
	cents := whole * 100
	if len(parts) == 2 {
		frac := parts[1]
		if len(frac) == 1 {
			frac += "0"
		}
		if len(frac) != 2 {
			return 0, fmt.Errorf(ynmPickLang(lang, "hibás összeg: %s", "sumă invalidă: %s", "invalid amount: %s", "неверная сумма: %s", "ungültiger Betrag: %s"), raw)
		}
		f, err := strconv.ParseInt(frac, 10, 64)
		if err != nil {
			return 0, fmt.Errorf(ynmPickLang(lang, "hibás összeg: %s", "sumă invalidă: %s", "invalid amount: %s", "неверная сумма: %s", "ungültiger Betrag: %s"), raw)
		}
		cents += f
	}
	if cents <= 0 {
		return 0, fmt.Errorf("%s", ynmPickLang(lang, "az összeg legyen nagyobb nullánál", "suma trebuie să fie mai mare decât zero", "the amount must be greater than zero", "сумма должна быть больше нуля", "der Betrag muss größer als null sein"))
	}
	return cents, nil
}

func formatBillAmount(cents int64, currency string) string {
	if currency == "" {
		currency = "RON"
	}
	return fmt.Sprintf("%d,%02d %s", cents/100, cents%100, currency)
}

func parseBillTail(fields []string, lang string) (dueDate, note string, err error) {
	rest := fields
	if len(rest) > 0 {
		if _, e := time.Parse("2006-01-02", rest[0]); e == nil {
			dueDate = rest[0]
			rest = rest[1:]
		} else if regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`).MatchString(rest[0]) {
			return "", "", fmt.Errorf("%s", ynmPickLang(lang, "hibás határidő, formátum: ÉÉÉÉ-HH-NN", "scadență invalidă, format: AAAA-LL-ZZ", "invalid due date, format: YYYY-MM-DD", "неверный срок, формат: ГГГГ-ММ-ДД", "ungültiges Fälligkeitsdatum, Format: YYYY-MM-DD"))
		}
	}
	note = strings.TrimSpace(strings.Join(rest, " "))
	if len([]rune(note)) > 160 {
		return "", "", fmt.Errorf("%s", ynmPickLang(lang, "a megjegyzés túl hosszú", "nota este prea lungă", "the note is too long", "примечание слишком длинное", "die Notiz ist zu lang"))
	}
	return dueDate, note, nil
}

func (p *SzamlaPlugin) addBill(ownerAccount, category string, amountCents int64, dueDate, note, by string) (int64, error) {
	var due interface{}
	if dueDate != "" {
		due = dueDate
	}
	res, err := p.db.Exec(`INSERT INTO bills
		(category, amount_cents, currency, due_date, note, source, status, owner_account, created_by, created_at)
		VALUES (?, ?, 'RON', ?, ?, 'manual', 'unpaid', ?, ?, ?)`,
		category, amountCents, due, note, ownerAccount, by, time.Now().In(bucharestLoc))
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (p *SzamlaPlugin) listBills(ownerAccount, month, category string, onlyProposed bool, limit int) ([]bill, error) {
	query := `SELECT id, category, amount_cents, currency, due_date, note, provider, source, status, owner_account, created_by, created_at
		FROM bills WHERE owner_account=? COLLATE NOCASE`
	args := []interface{}{ownerAccount}
	if month != "" {
		query += ` AND substr(COALESCE(due_date, created_at),1,7)=?`
		args = append(args, month)
	}
	if category != "" {
		query += ` AND category=?`
		args = append(args, category)
	}
	if onlyProposed {
		query += ` AND status='proposed'`
	}
	query += ` ORDER BY COALESCE(due_date, created_at) DESC, id DESC LIMIT ?`
	args = append(args, limit)
	rows, err := p.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []bill
	for rows.Next() {
		var b bill
		if err := rows.Scan(&b.ID, &b.Category, &b.AmountCents, &b.Currency, &b.DueDate,
			&b.Note, &b.Provider, &b.Source, &b.Status, &b.OwnerAccount, &b.CreatedBy, &b.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

func billStatusLabel(status, lang string) string {
	switch status {
	case "paid":
		return ynmPickLang(lang, "✅ fizetve", "✅ plătit", "✅ paid", "✅ оплачено", "✅ bezahlt")
	case "proposed":
		return ynmPickLang(lang, "📧 javaslat", "📧 propunere", "📧 proposal", "📧 предложение", "📧 Vorschlag")
	default:
		return ynmPickLang(lang, "⏳ fizetendő", "⏳ de plătit", "⏳ to pay", "⏳ к оплате", "⏳ zu zahlen")
	}
}

func formatBillLine(b bill, lang string) string {
	due := ynmPickLang(lang, "határidő nélkül", "fără scadență", "no due date", "без срока", "kein Fälligkeitsdatum")
	if b.DueDate.Valid && b.DueDate.String != "" {
		due = ynmPickLang(lang, "határidő: ", "scadență: ", "due: ", "срок: ", "fällig: ") + b.DueDate.String
	}
	extra := ""
	if b.Provider != "" {
		extra += " | " + b.Provider
	}
	if b.Note != "" {
		extra += " | " + b.Note
	}
	return fmt.Sprintf("#%d %s: %s | %s | %s%s", b.ID, billCategoryLabel(b.Category, lang),
		formatBillAmount(b.AmountCents, b.Currency), due, billStatusLabel(b.Status, lang), extra)
}

func validBillMonth(s string) bool {
	_, err := time.Parse("2006-01", s)
	return err == nil
}

func (p *SzamlaPlugin) monthlySummary(ownerAccount, month, lang string) (string, error) {
	rows, err := p.db.Query(`SELECT category, status, COUNT(*), COALESCE(SUM(amount_cents),0)
		FROM bills
		WHERE owner_account=? COLLATE NOCASE AND substr(COALESCE(due_date, created_at),1,7)=?
		GROUP BY category, status ORDER BY category, status`, ownerAccount, month)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	type total struct {
		count int
		cents int64
	}
	byCategory := map[string]map[string]total{}
	var order []string
	var unpaid, paid, proposed int64
	var proposedCount int
	for rows.Next() {
		var category, status string
		var count int
		var cents int64
		if err := rows.Scan(&category, &status, &count, &cents); err != nil {
			return "", err
		}
		if _, ok := byCategory[category]; !ok {
			byCategory[category] = map[string]total{}
			order = append(order, category)
		}
		byCategory[category][status] = total{count: count, cents: cents}
		switch status {
		case "paid":
			paid += cents
		case "proposed":
			proposed += cents
			proposedCount += count
		default:
			unpaid += cents
		}
	}
	if err := rows.Err(); err != nil {
		return "", err
	}
	if len(order) == 0 {
		return fmt.Sprintf(ynmPickLang(lang, "🧾 %s: nincs rögzített számla.", "🧾 %s: nu există factură înregistrată.", "🧾 %s: no bill recorded.", "🧾 %s: счетов не записано.", "🧾 %s: keine Rechnung erfasst."), month), nil
	}
	lines := []string{fmt.Sprintf(ynmPickLang(lang, "🧾 Számlák %s:", "🧾 Facturi %s:", "🧾 Bills %s:", "🧾 Счета %s:", "🧾 Rechnungen %s:"), month)}
	for _, category := range order {
		parts := []string{}
		if t, ok := byCategory[category]["unpaid"]; ok {
			parts = append(parts, "⏳ "+formatBillAmount(t.cents, "RON"))
		}
		if t, ok := byCategory[category]["paid"]; ok {
			parts = append(parts, "✅ "+formatBillAmount(t.cents, "RON"))
		}
		if t, ok := byCategory[category]["proposed"]; ok {
			parts = append(parts, ynmPickLang(lang, "📧 javaslat ", "📧 propunere ", "📧 proposal ", "📧 предложение ", "📧 Vorschlag ")+formatBillAmount(t.cents, "RON"))
		}
		lines = append(lines, fmt.Sprintf("%s: %s", billCategoryLabel(category, lang), strings.Join(parts, " | ")))
	}
	lines = append(lines, fmt.Sprintf(ynmPickLang(lang, "Összesen fizetendő: %s | fizetve: %s", "Total de plătit: %s | plătit: %s", "Total to pay: %s | paid: %s", "Итого к оплате: %s | оплачено: %s", "Gesamt zu zahlen: %s | bezahlt: %s"),
		formatBillAmount(unpaid, "RON"), formatBillAmount(paid, "RON")))
	if proposedCount > 0 {
		lines = append(lines, fmt.Sprintf(ynmPickLang(lang, "📧 %d e-mail javaslat vár elfogadásra (%s): !szamla javaslatok | !kesz viz", "📧 %d propuneri e-mail așteaptă acceptarea (%s): !szamla javaslatok | !kesz viz", "📧 %d e-mail proposal(s) awaiting acceptance (%s): !szamla javaslatok | !kesz viz", "📧 Предложений по e-mail ожидает принятия: %d (%s): !szamla javaslatok | !kesz viz", "📧 %d E-Mail-Vorschlag/-Vorschläge warten auf Annahme (%s): !szamla javaslatok | !kesz viz"),
			proposedCount, formatBillAmount(proposed, "RON")))
	}
	return strings.Join(lines, "\n"), nil
}

func szamlaHelpText(lang string) string {
	return ynmPickLang(lang,
		"🧾 Számlák (privát, saját tár): !számlák | !viz 500 | !villany 123,45 2027-01-15 | !gaz 250 | !szamla add internet 80 | !szamla lista | !szamla havi [2026-12] | !szamla modosit <id> <összeg> [határidő] | !szamla fizetve <id> | !szamla torol <id> | !kesz viz | ACL: !szamla acl add <nick> view,pay | megosztott: !számlák @tulajdonos",
		"🧾 Facturi (privat, spațiu propriu): !számlák | !viz 500 | !villany 123,45 2027-01-15 | !gaz 250 | !szamla add internet 80 | !szamla lista | !szamla havi [2026-12] | !szamla modosit <id> <sumă> [scadență] | !szamla fizetve <id> | !szamla torol <id> | !kesz viz | ACL: !szamla acl add <nick> view,pay | partajat: !számlák @proprietar",
		"🧾 Bills (private, own store): !számlák | !viz 500 | !villany 123,45 2027-01-15 | !gaz 250 | !szamla add internet 80 | !szamla lista | !szamla havi [2026-12] | !szamla modosit <id> <amount> [due date] | !szamla fizetve <id> | !szamla torol <id> | !kesz viz | ACL: !szamla acl add <nick> view,pay | shared: !számlák @owner",
		"🧾 Счета (приватно, собственное хранилище): !számlák | !viz 500 | !villany 123,45 2027-01-15 | !gaz 250 | !szamla add internet 80 | !szamla lista | !szamla havi [2026-12] | !szamla modosit <id> <сумма> [срок] | !szamla fizetve <id> | !szamla torol <id> | !kesz viz | ACL: !szamla acl add <nick> view,pay | общее: !számlák @владелец", "🧾 Rechnungen (privat, eigener Speicher): !számlák | !viz 500 | !villany 123,45 2027-01-15 | !gaz 250 | !szamla add internet 80 | !szamla lista | !szamla havi [2026-12] | !szamla modosit <id> <Betrag> [Fälligkeitsdatum] | !szamla fizetve <id> | !szamla torol <id> | !kesz viz | ACL: !szamla acl add <nick> view,pay | geteilt: !számlák @owner")
}

// szamlakList a !számlák / !szamlak parancs listája: nyitott
// (fizetendő + e-mail javaslat) számlák elöl határidő szerint,
// utána a legutóbbi fizetettek, összesítővel.
func (p *SzamlaPlugin) szamlakList(ownerAccount, lang string) (string, error) {
	query := func(where, order string, limit int) ([]bill, error) {
		rows, err := p.db.Query(`SELECT id, category, amount_cents, currency, due_date, note, provider, source, status, owner_account, created_by, created_at
			FROM bills WHERE owner_account=? COLLATE NOCASE AND (`+where+`) ORDER BY `+order+` LIMIT ?`, ownerAccount, limit)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		var out []bill
		for rows.Next() {
			var b bill
			if err := rows.Scan(&b.ID, &b.Category, &b.AmountCents, &b.Currency, &b.DueDate,
				&b.Note, &b.Provider, &b.Source, &b.Status, &b.OwnerAccount, &b.CreatedBy, &b.CreatedAt); err != nil {
				return nil, err
			}
			out = append(out, b)
		}
		return out, rows.Err()
	}
	open, err := query("status IN ('unpaid','proposed')",
		"due_date IS NULL, due_date ASC, id ASC", 20)
	if err != nil {
		return "", err
	}
	paid, err := query("status='paid'",
		"COALESCE(paid_at, created_at) DESC, id DESC", 10)
	if err != nil {
		return "", err
	}
	if len(open) == 0 && len(paid) == 0 {
		return ynmPickLang(lang, "🧾 Nincs rögzített számla. Mentés: !viz 500", "🧾 Nu există factură înregistrată. Salvare: !viz 500", "🧾 No bill recorded. Save: !viz 500", "🧾 Счетов не записано. Сохранение: !viz 500", "🧾 Keine Rechnung erfasst. Speichern: !viz 500"), nil
	}
	var openTotal, paidTotal int64
	for _, b := range open {
		openTotal += b.AmountCents
	}
	for _, b := range paid {
		paidTotal += b.AmountCents
	}
	lines := []string{ynmPickLang(lang, "🧾 Számlák:", "🧾 Facturi:", "🧾 Bills:", "🧾 Счета:", "🧾 Rechnungen:")}
	if len(open) == 0 {
		lines = append(lines, ynmPickLang(lang, "✅ Nincs nyitott számla, maradék 0,00 RON.", "✅ Nu există facturi deschise, rest 0,00 RON.", "✅ No open bills, remaining 0,00 RON.", "✅ Открытых счетов нет, остаток 0,00 RON.", "✅ Keine offenen Rechnungen, Restbetrag 0,00 RON."))
	} else {
		lines = append(lines, fmt.Sprintf(ynmPickLang(lang, "⏳ Nyitott számlák (%d, összesen %s):", "⏳ Facturi deschise (%d, total %s):", "⏳ Open bills (%d, total %s):", "⏳ Открытые счета (%d, итого %s):", "⏳ Offene Rechnungen (%d, gesamt %s):"),
			len(open), formatBillAmount(openTotal, "RON")))
		for _, b := range open {
			lines = append(lines, formatBillLine(b, lang))
		}
	}
	if len(paid) > 0 {
		lines = append(lines, fmt.Sprintf(ynmPickLang(lang, "✅ Fizetve (utolsó %d, összesen %s):", "✅ Plătite (ultimele %d, total %s):", "✅ Paid (last %d, total %s):", "✅ Оплачено (последние %d, итого %s):", "✅ Bezahlt (letzte %d, gesamt %s):"),
			len(paid), formatBillAmount(paidTotal, "RON")))
		for _, b := range paid {
			lines = append(lines, formatBillLine(b, lang))
		}
	}
	return strings.Join(lines, "\n"), nil
}

func (p *SzamlaPlugin) HandleMessage(msg YnMIrC.Message) string {
	cmd, args, ok := parseBotCommand(msg.Text, ynmCmdPrefix(p.admin, msg))
	if !ok {
		return ""
	}
	categoryCommands := map[string]string{
		"viz": "viz", "villany": "villany", "aram": "villany", "gaz": "gaz",
	}
	category, isCategory := categoryCommands[cmd]
	if cmd != "szamla" && cmd != "szamlak" && cmd != "kesz" && !isCategory {
		return ""
	}
	lang := ynmLang(ynmMsgNick(msg))
	if p.db == nil {
		return ynmPickLang(lang, "🧾 Számla nyilvántartás nem elérhető (DB hiba).", "🧾 Evidența facturilor nu este disponibilă (eroare DB).", "🧾 Bill registry unavailable (DB error).", "🧾 Реестр счетов недоступен (ошибка БД).", "🧾 Rechnungsregister nicht verfügbar (DB-Fehler).")
	}
	actor, actorLevel := p.billActor(msg)
	if actor == "" {
		return ynmPickLang(lang, "⛔ Számlákhoz regisztrált YnM fiók kell (login vagy összekötött WhatsApp szám).", "⛔ Pentru facturi este nevoie de un cont YnM înregistrat (login sau număr WhatsApp legat).", "⛔ Bills require a registered YnM account (login or linked WhatsApp number).", "⛔ Для счетов нужен зарегистрированный аккаунт YnM (вход или связанный номер WhatsApp).", "⛔ Rechnungen erfordern ein registriertes YnM-Konto (Login oder verknüpfte WhatsApp-Nummer).")
	}
	lang = ynmLang(actor)
	p.mu.Lock()
	defer p.mu.Unlock()
	fields := strings.Fields(args)

	// ACL kezelés: !szamla acl ...
	if cmd == "szamla" && len(fields) > 0 && foldHU(fields[0]) == "acl" {
		return p.handleBillACL(actor, actorLevel, fields[1:], lang)
	}

	// Opcionális @tulajdonos jelölés a megosztott tárhoz.
	workspace := actor
	if len(fields) > 0 && strings.HasPrefix(fields[0], "@") {
		owner, _, err := p.billCanonicalUser(fields[0], lang)
		if err != nil {
			return "🧾 " + err.Error()
		}
		workspace = owner
		fields = fields[1:]
	}
	perms := p.billPermissionsFor(actor, actorLevel, workspace)
	deny := func(what string) string {
		return fmt.Sprintf(ynmPickLang(lang, "⛔ Nincs %s jogod @%s számláihoz. A tulajdonos adhat: !szamla acl add %s %s", "⛔ Nu ai dreptul %s la facturile lui @%s. Proprietarul poate da: !szamla acl add %s %s", "⛔ You do not have %s permission for @%s's bills. The owner can grant: !szamla acl add %s %s", "⛔ У вас нет права %s на счета @%s. Владелец может дать: !szamla acl add %s %s", "⛔ Du hast keine %s-Berechtigung für die Rechnungen von @%s. Der Eigentümer kann sie vergeben: !szamla acl add %s %s"), what, workspace, actor, what)
	}

	add := func(cat string, rest []string) string {
		if !perms.Add {
			return deny("add")
		}
		if len(rest) == 0 {
			return szamlaHelpText(lang)
		}
		amount, err := parseBillAmount(rest[0], lang)
		if err != nil {
			return "🧾 " + err.Error() + ynmPickLang(lang, ". Példa: !viz 500", ". Exemplu: !viz 500", ". Example: !viz 500", ". Пример: !viz 500", ". Beispiel: !viz 500")
		}
		due, note, err := parseBillTail(rest[1:], lang)
		if err != nil {
			return "🧾 " + err.Error()
		}
		id, err := p.addBill(workspace, cat, amount, due, note, actor)
		if err != nil {
			return ynmPickLang(lang, "🧾 Mentési hiba: ", "🧾 Eroare de salvare: ", "🧾 Save error: ", "🧾 Ошибка сохранения: ", "🧾 Speicherfehler: ") + err.Error()
		}
		dueText := ""
		if due != "" {
			dueText = ynmPickLang(lang, ", határidő: ", ", scadență: ", ", due: ", ", срок: ", ", fällig: ") + due
		}
		return fmt.Sprintf(ynmPickLang(lang, "🧾 Mentve #%d (@%s): %s %s%s. Lista: !számlák @%s", "🧾 Salvat #%d (@%s): %s %s%s. Listă: !számlák @%s", "🧾 Saved #%d (@%s): %s %s%s. List: !számlák @%s", "🧾 Сохранено #%d (@%s): %s %s%s. Список: !számlák @%s", "🧾 Gespeichert #%d (@%s): %s %s%s. Liste: !számlák @%s"),
			id, workspace, billCategoryLabel(cat, lang), formatBillAmount(amount, "RON"), dueText, workspace)
	}

	if cmd == "kesz" {
		if !perms.Pay {
			return deny("pay")
		}
		if len(fields) == 0 {
			return ynmPickLang(lang, "🧾 Használat: !kesz [@tulajdonos] <kategória>, például !kesz viz", "🧾 Utilizare: !kesz [@proprietar] <categorie>, de exemplu !kesz viz", "🧾 Usage: !kesz [@owner] <category>, e.g. !kesz viz", "🧾 Использование: !kesz [@владелец] <категория>, например !kesz viz", "🧾 Verwendung: !kesz [@owner] <Kategorie>, z. B. !kesz viz")
		}
		cat := normalizeBillCategory(fields[0])
		if cat == "" {
			return ynmPickLang(lang, "🧾 Hibás kategória. Példa: !kesz viz | !kesz villany | !kesz gaz", "🧾 Categorie invalidă. Exemplu: !kesz viz | !kesz villany | !kesz gaz", "🧾 Invalid category. Example: !kesz viz | !kesz villany | !kesz gaz", "🧾 Неверная категория. Пример: !kesz viz | !kesz villany | !kesz gaz", "🧾 Ungültige Kategorie. Beispiel: !kesz viz | !kesz villany | !kesz gaz")
		}
		// !kesz next mindkét NextGen számlát fizeti egyszerre
		// (next + next2/Erzsike), mert Márkus egyszerre fizeti őket.
		cats := []string{cat}
		label := billCategoryLabel(cat, lang)
		if cat == "next" {
			cats = []string{"next", "next2"}
			label = "🌐 NextGen + NextGen Erzsike"
		}
		placeholders := strings.TrimSuffix(strings.Repeat("?,", len(cats)), ",")
		queryArgs := []interface{}{workspace}
		for _, c := range cats {
			queryArgs = append(queryArgs, c)
		}
		var total sql.NullInt64
		var count int
		_ = p.db.QueryRow(`SELECT COUNT(*), SUM(amount_cents) FROM bills
			WHERE owner_account=? COLLATE NOCASE AND category IN (`+placeholders+`) AND status IN ('unpaid','proposed')`, queryArgs...).Scan(&count, &total)
		if count == 0 {
			return fmt.Sprintf(ynmPickLang(lang, "✅ %s (@%s): nincs nyitott számla, maradék 0,00 RON.", "✅ %s (@%s): nu există facturi deschise, rest 0,00 RON.", "✅ %s (@%s): no open bills, remaining 0,00 RON.", "✅ %s (@%s): открытых счетов нет, остаток 0,00 RON.", "✅ %s (@%s): keine offenen Rechnungen, Restbetrag 0,00 RON."), label, workspace)
		}
		updateArgs := append([]interface{}{time.Now().In(bucharestLoc), workspace}, queryArgs[1:]...)
		if _, err := p.db.Exec(`UPDATE bills SET status='paid', paid_at=?
			WHERE owner_account=? COLLATE NOCASE AND category IN (`+placeholders+`) AND status IN ('unpaid','proposed')`,
			updateArgs...); err != nil {
			return ynmPickLang(lang, "🧾 Műveleti hiba: ", "🧾 Eroare de operațiune: ", "🧾 Operation error: ", "🧾 Ошибка операции: ", "🧾 Vorgangsfehler: ") + err.Error()
		}
		return fmt.Sprintf(ynmPickLang(lang, "✅ %s fizetve (@%s, %d számla, %s), maradék 0,00 RON.", "✅ %s plătit (@%s, %d facturi, %s), rest 0,00 RON.", "✅ %s paid (@%s, %d bill(s), %s), remaining 0,00 RON.", "✅ %s оплачено (@%s, счетов: %d, %s), остаток 0,00 RON.", "✅ %s bezahlt (@%s, %d Rechnung(en), %s), Restbetrag 0,00 RON."),
			label, workspace, count, formatBillAmount(total.Int64, "RON"))
	}

	if isCategory {
		if len(fields) == 0 {
			if !perms.View {
				return deny("view")
			}
			month := time.Now().In(bucharestLoc).Format("2006-01")
			bills, err := p.listBills(workspace, month, category, false, 10)
			if err != nil {
				return ynmPickLang(lang, "🧾 Lekérdezési hiba: ", "🧾 Eroare de interogare: ", "🧾 Query error: ", "🧾 Ошибка запроса: ", "🧾 Abfragefehler: ") + err.Error()
			}
			if len(bills) == 0 {
				return fmt.Sprintf(ynmPickLang(lang, "%s (@%s): ebben a hónapban nincs számla. Mentés: !%s 500", "%s (@%s): în această lună nu există factură. Salvare: !%s 500", "%s (@%s): no bill this month. Save: !%s 500", "%s (@%s): в этом месяце счетов нет. Сохранение: !%s 500", "%s (@%s): keine Rechnung in diesem Monat. Speichern: !%s 500"), billCategoryLabel(category, lang), workspace, cmd)
			}
			lines := []string{fmt.Sprintf(ynmPickLang(lang, "%s számlák (@%s, %s):", "Facturi %s (@%s, %s):", "%s bills (@%s, %s):", "Счета %s (@%s, %s):", "%s Rechnungen (@%s, %s):"), billCategoryLabel(category, lang), workspace, month)}
			for _, b := range bills {
				lines = append(lines, formatBillLine(b, lang))
			}
			return strings.Join(lines, "\n")
		}
		return add(category, fields)
	}

	if cmd == "szamlak" {
		if !perms.View {
			return deny("view")
		}
		list, err := p.szamlakList(workspace, lang)
		if err != nil {
			return ynmPickLang(lang, "🧾 Lekérdezési hiba: ", "🧾 Eroare de interogare: ", "🧾 Query error: ", "🧾 Ошибка запроса: ", "🧾 Abfragefehler: ") + err.Error()
		}
		return fmt.Sprintf(ynmPickLang(lang, "🧾 @%s számlái:\n%s", "🧾 Facturile lui @%s:\n%s", "🧾 @%s's bills:\n%s", "🧾 Счета @%s:\n%s", "🧾 Rechnungen von @%s:\n%s"), workspace, list)
	}

	if len(fields) == 0 {
		fields = []string{"lista"}
	}
	sub := foldHU(fields[0])
	switch sub {
	case "segitseg", "help":
		return szamlaHelpText(lang) + "\n" + billACLHelpText(lang)
	case "add", "uj", "hozzaad":
		if len(fields) < 3 {
			return ynmPickLang(lang, "🧾 Használat: !szamla [@tulajdonos] add <kategória> <összeg> [határidő] [megjegyzés]", "🧾 Utilizare: !szamla [@proprietar] add <categorie> <sumă> [scadență] [notă]", "🧾 Usage: !szamla [@owner] add <category> <amount> [due date] [note]", "🧾 Использование: !szamla [@владелец] add <категория> <сумма> [срок] [примечание]", "🧾 Verwendung: !szamla [@owner] add <Kategorie> <Betrag> [Fälligkeitsdatum] [Notiz]")
		}
		cat := normalizeBillCategory(fields[1])
		if cat == "" {
			return ynmPickLang(lang, "🧾 Hibás kategória. Példa: viz, villany, gaz, internet, telefon", "🧾 Categorie invalidă. Exemplu: viz, villany, gaz, internet, telefon", "🧾 Invalid category. Example: viz, villany, gaz, internet, telefon", "🧾 Неверная категория. Пример: viz, villany, gaz, internet, telefon", "🧾 Ungültige Kategorie. Beispiel: viz, villany, gaz, internet, telefon")
		}
		return add(cat, fields[2:])
	case "lista", "list":
		if !perms.View {
			return deny("view")
		}
		month := ""
		if len(fields) > 1 && foldHU(fields[1]) != "mind" {
			month = fields[1]
			if !validBillMonth(month) {
				return ynmPickLang(lang, "🧾 Hibás hónap, formátum: !szamla lista 2026-12", "🧾 Lună invalidă, format: !szamla lista 2026-12", "🧾 Invalid month, format: !szamla lista 2026-12", "🧾 Неверный месяц, формат: !szamla lista 2026-12", "🧾 Ungültiger Monat, Format: !szamla lista 2026-12")
			}
		}
		bills, err := p.listBills(workspace, month, "", false, 20)
		if err != nil {
			return ynmPickLang(lang, "🧾 Lekérdezési hiba: ", "🧾 Eroare de interogare: ", "🧾 Query error: ", "🧾 Ошибка запроса: ", "🧾 Abfragefehler: ") + err.Error()
		}
		if len(bills) == 0 {
			return fmt.Sprintf(ynmPickLang(lang, "🧾 @%s: nincs rögzített számla. Mentés: !viz 500", "🧾 @%s: nu există factură înregistrată. Salvare: !viz 500", "🧾 @%s: no bill recorded. Save: !viz 500", "🧾 @%s: счетов не записано. Сохранение: !viz 500", "🧾 @%s: keine Rechnung erfasst. Speichern: !viz 500"), workspace)
		}
		title := fmt.Sprintf(ynmPickLang(lang, "🧾 @%s legutóbbi számlái:", "🧾 Ultimele facturi ale lui @%s:", "🧾 @%s's latest bills:", "🧾 Последние счета @%s:", "🧾 Neueste Rechnungen von @%s:"), workspace)
		if month != "" {
			title = fmt.Sprintf(ynmPickLang(lang, "🧾 @%s számlái %s:", "🧾 Facturile lui @%s %s:", "🧾 @%s's bills %s:", "🧾 Счета @%s %s:", "🧾 Rechnungen von @%s %s:"), workspace, month)
		}
		lines := []string{title}
		for _, b := range bills {
			lines = append(lines, formatBillLine(b, lang))
		}
		return strings.Join(lines, "\n")
	case "havi", "osszesito", "osszes":
		if !perms.View {
			return deny("view")
		}
		month := time.Now().In(bucharestLoc).Format("2006-01")
		if len(fields) > 1 {
			month = fields[1]
			if !validBillMonth(month) {
				return ynmPickLang(lang, "🧾 Hibás hónap, formátum: !szamla havi 2026-12", "🧾 Lună invalidă, format: !szamla havi 2026-12", "🧾 Invalid month, format: !szamla havi 2026-12", "🧾 Неверный месяц, формат: !szamla havi 2026-12", "🧾 Ungültiger Monat, Format: !szamla havi 2026-12")
			}
		}
		summary, err := p.monthlySummary(workspace, month, lang)
		if err != nil {
			return ynmPickLang(lang, "🧾 Lekérdezési hiba: ", "🧾 Eroare de interogare: ", "🧾 Query error: ", "🧾 Ошибка запроса: ", "🧾 Abfragefehler: ") + err.Error()
		}
		return fmt.Sprintf("🧾 @%s\n%s", workspace, summary)
	case "javaslatok", "javaslat":
		if !perms.View {
			return deny("view")
		}
		bills, err := p.listBills(workspace, "", "", true, 20)
		if err != nil {
			return ynmPickLang(lang, "🧾 Lekérdezési hiba: ", "🧾 Eroare de interogare: ", "🧾 Query error: ", "🧾 Ошибка запроса: ", "🧾 Abfragefehler: ") + err.Error()
		}
		if len(bills) == 0 {
			return fmt.Sprintf(ynmPickLang(lang, "📧 @%s: nincs elfogadásra váró e-mail számlajavaslat.", "📧 @%s: nu există propuneri de facturi e-mail în așteptarea acceptării.", "📧 @%s: no e-mail bill proposals awaiting acceptance.", "📧 @%s: нет предложений счетов по e-mail, ожидающих принятия.", "📧 @%s: keine E-Mail-Rechnungsvorschläge warten auf Annahme."), workspace)
		}
		lines := []string{fmt.Sprintf(ynmPickLang(lang, "📧 @%s e-mail számlajavaslatok (elfogadás: !szamla @%s elfogad <id>):", "📧 Propuneri de facturi e-mail ale lui @%s (acceptare: !szamla @%s elfogad <id>):", "📧 @%s's e-mail bill proposals (accept: !szamla @%s elfogad <id>):", "📧 Предложения счетов по e-mail @%s (принять: !szamla @%s elfogad <id>):", "📧 E-Mail-Rechnungsvorschläge von @%s (annehmen: !szamla @%s elfogad <id>):"), workspace, workspace)}
		for _, b := range bills {
			lines = append(lines, formatBillLine(b, lang))
		}
		return strings.Join(lines, "\n")
	case "modosit", "edit", "szerkeszt":
		if !perms.Edit {
			return deny("edit")
		}
		if len(fields) < 3 {
			return ynmPickLang(lang, "🧾 Használat: !szamla [@tulajdonos] modosit <id> <összeg> [határidő|-] [megjegyzés]", "🧾 Utilizare: !szamla [@proprietar] modosit <id> <sumă> [scadență|-] [notă]", "🧾 Usage: !szamla [@owner] modosit <id> <amount> [due date|-] [note]", "🧾 Использование: !szamla [@владелец] modosit <id> <сумма> [срок|-] [примечание]", "🧾 Verwendung: !szamla [@owner] modosit <id> <Betrag> [Fälligkeitsdatum|-] [Notiz]")
		}
		id, err := strconv.ParseInt(fields[1], 10, 64)
		if err != nil || id <= 0 {
			return ynmPickLang(lang, "🧾 Hibás számla azonosító.", "🧾 ID de factură invalid.", "🧾 Invalid bill ID.", "🧾 Неверный ID счёта.", "🧾 Ungültige Rechnungs-ID.")
		}
		amount, err := parseBillAmount(fields[2], lang)
		if err != nil {
			return "🧾 " + err.Error()
		}
		var due sql.NullString
		var note string
		err = p.db.QueryRow(`SELECT due_date, note FROM bills
			WHERE id=? AND owner_account=? COLLATE NOCASE`, id, workspace).Scan(&due, &note)
		if err != nil {
			return fmt.Sprintf(ynmPickLang(lang, "🧾 #%d számla nem található @%s tárában.", "🧾 Factura #%d nu a fost găsită în spațiul lui @%s.", "🧾 Bill #%d was not found in @%s's store.", "🧾 Счёт #%d не найден в хранилище @%s.", "🧾 Rechnung #%d wurde im Speicher von @%s nicht gefunden."), id, workspace)
		}
		rest := fields[3:]
		if len(rest) > 0 {
			if rest[0] == "-" {
				due = sql.NullString{}
				rest = rest[1:]
				note = strings.Join(rest, " ")
			} else if _, e := time.Parse("2006-01-02", rest[0]); e == nil {
				due = sql.NullString{String: rest[0], Valid: true}
				note = strings.Join(rest[1:], " ")
			} else {
				note = strings.Join(rest, " ")
			}
			if len([]rune(note)) > 160 {
				return ynmPickLang(lang, "🧾 A megjegyzés túl hosszú.", "🧾 Nota este prea lungă.", "🧾 The note is too long.", "🧾 Примечание слишком длинное.", "🧾 Die Notiz ist zu lang.")
			}
		}
		var dueArg interface{}
		if due.Valid && due.String != "" {
			dueArg = due.String
		}
		if _, err := p.db.Exec(`UPDATE bills SET amount_cents=?, due_date=?, note=?
			WHERE id=? AND owner_account=? COLLATE NOCASE`, amount, dueArg, note, id, workspace); err != nil {
			return ynmPickLang(lang, "🧾 Műveleti hiba: ", "🧾 Eroare de operațiune: ", "🧾 Operation error: ", "🧾 Ошибка операции: ", "🧾 Vorgangsfehler: ") + err.Error()
		}
		return fmt.Sprintf(ynmPickLang(lang, "✏️ #%d számla módosítva (@%s): %s.", "✏️ Factura #%d modificată (@%s): %s.", "✏️ Bill #%d modified (@%s): %s.", "✏️ Счёт #%d изменён (@%s): %s.", "✏️ Rechnung #%d geändert (@%s): %s."), id, workspace, formatBillAmount(amount, "RON"))
	case "elfogad", "fizetve", "kifizetve", "kesz", "torol", "delete":
		required := "edit"
		allowed := perms.Edit
		if sub == "fizetve" || sub == "kifizetve" || sub == "kesz" {
			required, allowed = "pay", perms.Pay
		}
		if sub == "torol" || sub == "delete" {
			required, allowed = "delete", perms.Delete
		}
		if !allowed {
			return deny(required)
		}
		if len(fields) < 2 {
			return ynmPickLang(lang, "🧾 Használat: !szamla [@tulajdonos] ", "🧾 Utilizare: !szamla [@proprietar] ", "🧾 Usage: !szamla [@owner] ", "🧾 Использование: !szamla [@владелец] ", "🧾 Verwendung: !szamla [@owner] ") + sub + " <id>"
		}
		id, err := strconv.ParseInt(fields[1], 10, 64)
		if err != nil || id <= 0 {
			if sub == "kesz" {
				// !szamla [@tulaj] kesz viz forma
				msg.Text = "!kesz @" + workspace + " " + fields[1]
				p.mu.Unlock()
				defer p.mu.Lock()
				return p.HandleMessage(msg)
			}
			return ynmPickLang(lang, "🧾 Hibás számla azonosító.", "🧾 ID de factură invalid.", "🧾 Invalid bill ID.", "🧾 Неверный ID счёта.", "🧾 Ungültige Rechnungs-ID.")
		}
		var res sql.Result
		switch sub {
		case "elfogad":
			res, err = p.db.Exec("UPDATE bills SET status='unpaid' WHERE id=? AND owner_account=? COLLATE NOCASE AND status='proposed'", id, workspace)
		case "fizetve", "kifizetve", "kesz":
			res, err = p.db.Exec("UPDATE bills SET status='paid', paid_at=? WHERE id=? AND owner_account=? COLLATE NOCASE AND status IN ('unpaid','proposed')",
				time.Now().In(bucharestLoc), id, workspace)
		default:
			res, err = p.db.Exec("DELETE FROM bills WHERE id=? AND owner_account=? COLLATE NOCASE", id, workspace)
		}
		if err != nil {
			return ynmPickLang(lang, "🧾 Műveleti hiba: ", "🧾 Eroare de operațiune: ", "🧾 Operation error: ", "🧾 Ошибка операции: ", "🧾 Vorgangsfehler: ") + err.Error()
		}
		n, _ := res.RowsAffected()
		if n == 0 {
			return fmt.Sprintf(ynmPickLang(lang, "🧾 #%d számla nem található @%s tárában vagy már nem módosítható így.", "🧾 Factura #%d nu a fost găsită în spațiul lui @%s sau nu mai poate fi modificată astfel.", "🧾 Bill #%d was not found in @%s's store or can no longer be changed this way.", "🧾 Счёт #%d не найден в хранилище @%s или уже нельзя изменить таким образом.", "🧾 Rechnung #%d wurde im Speicher von @%s nicht gefunden oder kann so nicht mehr geändert werden."), id, workspace)
		}
		switch sub {
		case "elfogad":
			return fmt.Sprintf(ynmPickLang(lang, "✅ #%d számlajavaslat elfogadva (@%s), fizetendőként mentve.", "✅ Propunerea de factură #%d acceptată (@%s), salvată ca de plătit.", "✅ Bill proposal #%d accepted (@%s), saved as to pay.", "✅ Предложение счёта #%d принято (@%s), сохранено к оплате.", "✅ Rechnungsvorschlag #%d angenommen (@%s), als zu zahlen gespeichert."), id, workspace)
		case "fizetve", "kifizetve", "kesz":
			return fmt.Sprintf(ynmPickLang(lang, "✅ #%d számla fizetve jelölve (@%s), maradék 0,00 RON.", "✅ Factura #%d marcată ca plătită (@%s), rest 0,00 RON.", "✅ Bill #%d marked as paid (@%s), remaining 0,00 RON.", "✅ Счёт #%d отмечен как оплаченный (@%s), остаток 0,00 RON.", "✅ Rechnung #%d als bezahlt markiert (@%s), Restbetrag 0,00 RON."), id, workspace)
		default:
			return fmt.Sprintf(ynmPickLang(lang, "🗑️ #%d számla törölve (@%s).", "🗑️ Factura #%d ștearsă (@%s).", "🗑️ Bill #%d deleted (@%s).", "🗑️ Счёт #%d удалён (@%s).", "🗑️ Rechnung #%d gelöscht (@%s)."), id, workspace)
		}
	default:
		// !szamla viz 500 short form
		if cat := normalizeBillCategory(fields[0]); cat != "" && len(fields) > 1 {
			return add(cat, fields[1:])
		}
		return szamlaHelpText(lang)
	}
}
