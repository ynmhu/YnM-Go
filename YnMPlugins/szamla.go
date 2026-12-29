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
		target := "#Csalad"
		if !strings.EqualFold(b.OwnerAccount, "Markus") {
			target = b.OwnerAccount
		}
		p.bot.SendMessageDirect(target, fmt.Sprintf(
			"🧾 Emlékeztető: %s%s számla határideje 2 nap múlva (%s), összeg: %s. Fizetés után: !kesz %s",
			billCategoryLabel(b.Category), provider, target,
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

var billCategoryLabels = map[string]string{
	"viz": "💧 Víz", "villany": "💡 Villany", "gaz": "🔥 Gáz",
	"internet": "🌐 Internet", "telefon": "📱 Telefon", "futes": "♨️ Fűtés",
	"szemet": "🗑️ Szemét", "biztositas": "🛡️ Biztosítás", "hitel": "🏦 Hitel",
	"lakber": "🏠 Lakbér", "kozos": "🏢 Közös költség", "egyeb": "🧾 Egyéb",
	"next": "🌐 NextGen", "next2": "🌐 NextGen Erzsike",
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

func billCategoryLabel(category string) string {
	if label, ok := billCategoryLabels[category]; ok {
		return label
	}
	return "🧾 " + category
}

// parseBillAmount accepts 500, 500.25, 500,25 and an optional RON/lei suffix.
func parseBillAmount(raw string) (int64, error) {
	s := strings.ToLower(strings.TrimSpace(raw))
	s = strings.TrimSuffix(s, "ron")
	s = strings.TrimSuffix(s, "lei")
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, fmt.Errorf("hiányzik az összeg")
	}
	// Romanian thousand separator + decimal comma: 1.234,56
	if strings.Contains(s, ".") && strings.Contains(s, ",") {
		s = strings.ReplaceAll(s, ".", "")
	}
	s = strings.ReplaceAll(s, ",", ".")
	parts := strings.Split(s, ".")
	if len(parts) > 2 || parts[0] == "" {
		return 0, fmt.Errorf("hibás összeg: %s", raw)
	}
	whole, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil || whole < 0 || whole > 100000000 {
		return 0, fmt.Errorf("hibás összeg: %s", raw)
	}
	cents := whole * 100
	if len(parts) == 2 {
		frac := parts[1]
		if len(frac) == 1 {
			frac += "0"
		}
		if len(frac) != 2 {
			return 0, fmt.Errorf("hibás összeg: %s", raw)
		}
		f, err := strconv.ParseInt(frac, 10, 64)
		if err != nil {
			return 0, fmt.Errorf("hibás összeg: %s", raw)
		}
		cents += f
	}
	if cents <= 0 {
		return 0, fmt.Errorf("az összeg legyen nagyobb nullánál")
	}
	return cents, nil
}

func formatBillAmount(cents int64, currency string) string {
	if currency == "" {
		currency = "RON"
	}
	return fmt.Sprintf("%d,%02d %s", cents/100, cents%100, currency)
}

func parseBillTail(fields []string) (dueDate, note string, err error) {
	rest := fields
	if len(rest) > 0 {
		if _, e := time.Parse("2006-01-02", rest[0]); e == nil {
			dueDate = rest[0]
			rest = rest[1:]
		} else if regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`).MatchString(rest[0]) {
			return "", "", fmt.Errorf("hibás határidő, formátum: ÉÉÉÉ-HH-NN")
		}
	}
	note = strings.TrimSpace(strings.Join(rest, " "))
	if len([]rune(note)) > 160 {
		return "", "", fmt.Errorf("a megjegyzés túl hosszú")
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

func billStatusLabel(status string) string {
	switch status {
	case "paid":
		return "✅ fizetve"
	case "proposed":
		return "📧 javaslat"
	default:
		return "⏳ fizetendő"
	}
}

func formatBillLine(b bill) string {
	due := "határidő nélkül"
	if b.DueDate.Valid && b.DueDate.String != "" {
		due = "határidő: " + b.DueDate.String
	}
	extra := ""
	if b.Provider != "" {
		extra += " | " + b.Provider
	}
	if b.Note != "" {
		extra += " | " + b.Note
	}
	return fmt.Sprintf("#%d %s: %s | %s | %s%s", b.ID, billCategoryLabel(b.Category),
		formatBillAmount(b.AmountCents, b.Currency), due, billStatusLabel(b.Status), extra)
}

func validBillMonth(s string) bool {
	_, err := time.Parse("2006-01", s)
	return err == nil
}

func (p *SzamlaPlugin) monthlySummary(ownerAccount, month string) (string, error) {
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
		return fmt.Sprintf("🧾 %s: nincs rögzített számla.", month), nil
	}
	lines := []string{fmt.Sprintf("🧾 Számlák %s:", month)}
	for _, category := range order {
		parts := []string{}
		if t, ok := byCategory[category]["unpaid"]; ok {
			parts = append(parts, "⏳ "+formatBillAmount(t.cents, "RON"))
		}
		if t, ok := byCategory[category]["paid"]; ok {
			parts = append(parts, "✅ "+formatBillAmount(t.cents, "RON"))
		}
		if t, ok := byCategory[category]["proposed"]; ok {
			parts = append(parts, "📧 javaslat "+formatBillAmount(t.cents, "RON"))
		}
		lines = append(lines, fmt.Sprintf("%s: %s", billCategoryLabel(category), strings.Join(parts, " | ")))
	}
	lines = append(lines, fmt.Sprintf("Összesen fizetendő: %s | fizetve: %s",
		formatBillAmount(unpaid, "RON"), formatBillAmount(paid, "RON")))
	if proposedCount > 0 {
		lines = append(lines, fmt.Sprintf("📧 %d e-mail javaslat vár elfogadásra (%s): !szamla javaslatok | !kesz viz",
			proposedCount, formatBillAmount(proposed, "RON")))
	}
	return strings.Join(lines, "\n"), nil
}

const szamlaHelp = "🧾 Számlák (privát, saját tár): !számlák | !viz 500 | !villany 123,45 2027-01-15 | !gaz 250 | !szamla add internet 80 | !szamla lista | !szamla havi [2026-12] | !szamla modosit <id> <összeg> [határidő] | !szamla fizetve <id> | !szamla torol <id> | !kesz viz | ACL: !szamla acl add <nick> view,pay | megosztott: !számlák @tulajdonos"

// szamlakList a !számlák / !szamlak parancs listája: nyitott
// (fizetendő + e-mail javaslat) számlák elöl határidő szerint,
// utána a legutóbbi fizetettek, összesítővel.
func (p *SzamlaPlugin) szamlakList(ownerAccount string) (string, error) {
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
		return "🧾 Nincs rögzített számla. Mentés: !viz 500", nil
	}
	var openTotal, paidTotal int64
	for _, b := range open {
		openTotal += b.AmountCents
	}
	for _, b := range paid {
		paidTotal += b.AmountCents
	}
	lines := []string{"🧾 Számlák:"}
	if len(open) == 0 {
		lines = append(lines, "✅ Nincs nyitott számla, maradék 0,00 RON.")
	} else {
		lines = append(lines, fmt.Sprintf("⏳ Nyitott számlák (%d, összesen %s):",
			len(open), formatBillAmount(openTotal, "RON")))
		for _, b := range open {
			lines = append(lines, formatBillLine(b))
		}
	}
	if len(paid) > 0 {
		lines = append(lines, fmt.Sprintf("✅ Fizetve (utolsó %d, összesen %s):",
			len(paid), formatBillAmount(paidTotal, "RON")))
		for _, b := range paid {
			lines = append(lines, formatBillLine(b))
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
	if p.db == nil {
		return "🧾 Számla nyilvántartás nem elérhető (DB hiba)."
	}
	actor, actorLevel := p.billActor(msg)
	if actor == "" {
		return "⛔ Számlákhoz regisztrált YnM fiók kell (login vagy összekötött WhatsApp szám)."
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	fields := strings.Fields(args)

	// ACL kezelés: !szamla acl ...
	if cmd == "szamla" && len(fields) > 0 && foldHU(fields[0]) == "acl" {
		return p.handleBillACL(actor, actorLevel, fields[1:])
	}

	// Opcionális @tulajdonos jelölés a megosztott tárhoz.
	workspace := actor
	if len(fields) > 0 && strings.HasPrefix(fields[0], "@") {
		owner, _, err := p.billCanonicalUser(fields[0])
		if err != nil {
			return "🧾 " + err.Error()
		}
		workspace = owner
		fields = fields[1:]
	}
	perms := p.billPermissionsFor(actor, actorLevel, workspace)
	deny := func(what string) string {
		return fmt.Sprintf("⛔ Nincs %s jogod @%s számláihoz. A tulajdonos adhat: !szamla acl add %s %s", what, workspace, actor, what)
	}

	add := func(cat string, rest []string) string {
		if !perms.Add {
			return deny("add")
		}
		if len(rest) == 0 {
			return szamlaHelp
		}
		amount, err := parseBillAmount(rest[0])
		if err != nil {
			return "🧾 " + err.Error() + ". Példa: !viz 500"
		}
		due, note, err := parseBillTail(rest[1:])
		if err != nil {
			return "🧾 " + err.Error()
		}
		id, err := p.addBill(workspace, cat, amount, due, note, actor)
		if err != nil {
			return "🧾 Mentési hiba: " + err.Error()
		}
		dueText := ""
		if due != "" {
			dueText = ", határidő: " + due
		}
		return fmt.Sprintf("🧾 Mentve #%d (@%s): %s %s%s. Lista: !számlák @%s",
			id, workspace, billCategoryLabel(cat), formatBillAmount(amount, "RON"), dueText, workspace)
	}

	if cmd == "kesz" {
		if !perms.Pay {
			return deny("pay")
		}
		if len(fields) == 0 {
			return "🧾 Használat: !kesz [@tulajdonos] <kategória>, például !kesz viz"
		}
		cat := normalizeBillCategory(fields[0])
		if cat == "" {
			return "🧾 Hibás kategória. Példa: !kesz viz | !kesz villany | !kesz gaz"
		}
		// !kesz next mindkét NextGen számlát fizeti egyszerre
		// (next + next2/Erzsike), mert Márkus egyszerre fizeti őket.
		cats := []string{cat}
		label := billCategoryLabel(cat)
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
			return fmt.Sprintf("✅ %s (@%s): nincs nyitott számla, maradék 0,00 RON.", label, workspace)
		}
		updateArgs := append([]interface{}{time.Now().In(bucharestLoc), workspace}, queryArgs[1:]...)
		if _, err := p.db.Exec(`UPDATE bills SET status='paid', paid_at=?
			WHERE owner_account=? COLLATE NOCASE AND category IN (`+placeholders+`) AND status IN ('unpaid','proposed')`,
			updateArgs...); err != nil {
			return "🧾 Műveleti hiba: " + err.Error()
		}
		return fmt.Sprintf("✅ %s fizetve (@%s, %d számla, %s), maradék 0,00 RON.",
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
				return "🧾 Lekérdezési hiba: " + err.Error()
			}
			if len(bills) == 0 {
				return fmt.Sprintf("%s (@%s): ebben a hónapban nincs számla. Mentés: !%s 500", billCategoryLabel(category), workspace, cmd)
			}
			lines := []string{fmt.Sprintf("%s számlák (@%s, %s):", billCategoryLabel(category), workspace, month)}
			for _, b := range bills {
				lines = append(lines, formatBillLine(b))
			}
			return strings.Join(lines, "\n")
		}
		return add(category, fields)
	}

	if cmd == "szamlak" {
		if !perms.View {
			return deny("view")
		}
		list, err := p.szamlakList(workspace)
		if err != nil {
			return "🧾 Lekérdezési hiba: " + err.Error()
		}
		return fmt.Sprintf("🧾 @%s számlái:\n%s", workspace, list)
	}

	if len(fields) == 0 {
		fields = []string{"lista"}
	}
	sub := foldHU(fields[0])
	switch sub {
	case "segitseg", "help":
		return szamlaHelp + "\n" + billACLHelp
	case "add", "uj", "hozzaad":
		if len(fields) < 3 {
			return "🧾 Használat: !szamla [@tulajdonos] add <kategória> <összeg> [határidő] [megjegyzés]"
		}
		cat := normalizeBillCategory(fields[1])
		if cat == "" {
			return "🧾 Hibás kategória. Példa: viz, villany, gaz, internet, telefon"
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
				return "🧾 Hibás hónap, formátum: !szamla lista 2026-12"
			}
		}
		bills, err := p.listBills(workspace, month, "", false, 20)
		if err != nil {
			return "🧾 Lekérdezési hiba: " + err.Error()
		}
		if len(bills) == 0 {
			return fmt.Sprintf("🧾 @%s: nincs rögzített számla. Mentés: !viz 500", workspace)
		}
		title := fmt.Sprintf("🧾 @%s legutóbbi számlái:", workspace)
		if month != "" {
			title = fmt.Sprintf("🧾 @%s számlái %s:", workspace, month)
		}
		lines := []string{title}
		for _, b := range bills {
			lines = append(lines, formatBillLine(b))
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
				return "🧾 Hibás hónap, formátum: !szamla havi 2026-12"
			}
		}
		summary, err := p.monthlySummary(workspace, month)
		if err != nil {
			return "🧾 Lekérdezési hiba: " + err.Error()
		}
		return fmt.Sprintf("🧾 @%s\n%s", workspace, summary)
	case "javaslatok", "javaslat":
		if !perms.View {
			return deny("view")
		}
		bills, err := p.listBills(workspace, "", "", true, 20)
		if err != nil {
			return "🧾 Lekérdezési hiba: " + err.Error()
		}
		if len(bills) == 0 {
			return fmt.Sprintf("📧 @%s: nincs elfogadásra váró e-mail számlajavaslat.", workspace)
		}
		lines := []string{fmt.Sprintf("📧 @%s e-mail számlajavaslatok (elfogadás: !szamla @%s elfogad <id>):", workspace, workspace)}
		for _, b := range bills {
			lines = append(lines, formatBillLine(b))
		}
		return strings.Join(lines, "\n")
	case "modosit", "edit", "szerkeszt":
		if !perms.Edit {
			return deny("edit")
		}
		if len(fields) < 3 {
			return "🧾 Használat: !szamla [@tulajdonos] modosit <id> <összeg> [határidő|-] [megjegyzés]"
		}
		id, err := strconv.ParseInt(fields[1], 10, 64)
		if err != nil || id <= 0 {
			return "🧾 Hibás számla azonosító."
		}
		amount, err := parseBillAmount(fields[2])
		if err != nil {
			return "🧾 " + err.Error()
		}
		var due sql.NullString
		var note string
		err = p.db.QueryRow(`SELECT due_date, note FROM bills
			WHERE id=? AND owner_account=? COLLATE NOCASE`, id, workspace).Scan(&due, &note)
		if err != nil {
			return fmt.Sprintf("🧾 #%d számla nem található @%s tárában.", id, workspace)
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
				return "🧾 A megjegyzés túl hosszú."
			}
		}
		var dueArg interface{}
		if due.Valid && due.String != "" {
			dueArg = due.String
		}
		if _, err := p.db.Exec(`UPDATE bills SET amount_cents=?, due_date=?, note=?
			WHERE id=? AND owner_account=? COLLATE NOCASE`, amount, dueArg, note, id, workspace); err != nil {
			return "🧾 Műveleti hiba: " + err.Error()
		}
		return fmt.Sprintf("✏️ #%d számla módosítva (@%s): %s.", id, workspace, formatBillAmount(amount, "RON"))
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
			return "🧾 Használat: !szamla [@tulajdonos] " + sub + " <id>"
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
			return "🧾 Hibás számla azonosító."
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
			return "🧾 Műveleti hiba: " + err.Error()
		}
		n, _ := res.RowsAffected()
		if n == 0 {
			return fmt.Sprintf("🧾 #%d számla nem található @%s tárában vagy már nem módosítható így.", id, workspace)
		}
		switch sub {
		case "elfogad":
			return fmt.Sprintf("✅ #%d számlajavaslat elfogadva (@%s), fizetendőként mentve.", id, workspace)
		case "fizetve", "kifizetve", "kesz":
			return fmt.Sprintf("✅ #%d számla fizetve jelölve (@%s), maradék 0,00 RON.", id, workspace)
		default:
			return fmt.Sprintf("🗑️ #%d számla törölve (@%s).", id, workspace)
		}
	default:
		// !szamla viz 500 short form
		if cat := normalizeBillCategory(fields[0]); cat != "" && len(fields) > 1 {
			return add(cat, fields[1:])
		}
		return szamlaHelp
	}
}
