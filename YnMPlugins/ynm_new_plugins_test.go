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

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
	"time"

	_ "github.com/mattn/go-sqlite3"
)

func TestWeeklyDue(t *testing.T) {
	loc := bucharestLoc
	// 2026-12-27 vasárnap, 2026-12-28 hétfő.
	sunday := time.Date(2026, 12, 27, 19, 30, 0, 0, loc)
	monday := time.Date(2026, 12, 28, 10, 0, 0, 0, loc)
	nextSunday := time.Date(2027, 1, 3, 19, 1, 0, 0, loc)
	if !weeklyDue(sunday, time.Time{}) {
		t.Fatal("első jelentés esedékes kell legyen")
	}
	if weeklyDue(monday, sunday) {
		t.Fatal("hétfőn, vasárnapi küldés után nem esedékes")
	}
	if !weeklyDue(monday, time.Date(2026, 12, 20, 19, 0, 0, 0, loc)) {
		t.Fatal("kihagyott vasárnap után pótolni kell")
	}
	if !weeklyDue(nextSunday, sunday) {
		t.Fatal("következő vasárnap újra esedékes")
	}
	if weeklyDue(time.Date(2027, 1, 3, 18, 0, 0, 0, loc), sunday) {
		t.Fatal("vasárnap 19:00 előtt még nem esedékes")
	}
}

func TestCertDaysLeft(t *testing.T) {
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	if d := certDaysLeft(now.AddDate(0, 0, 30), now); d != 30 {
		t.Fatalf("30 nap várt, kaptam %d", d)
	}
	if d := certDaysLeft(now.AddDate(0, 0, -2), now); d != -2 {
		t.Fatalf("-2 nap várt, kaptam %d", d)
	}
}

func TestFormatUpdatesAndBackups(t *testing.T) {
	col := &collectorData{
		Updates: []collectorUpdate{
			{ID: float64(101), Name: "media", Total: 73, Security: 48},
			{ID: "host", Name: "Proxmox host", Total: 0},
		},
		Backups: []collectorBackup{
			{VMID: 100, Last: "2026-12-28T21:00:03"},
			{VMID: 103, Last: ""},
			{VMID: 104, Last: "2026-12-01T10:00:00"},
		},
	}
	line := formatUpdates(col)
	if !strings.Contains(line, "CT101 73") || !strings.Contains(line, "biztonsági 48") {
		t.Fatalf("frissítés sor hibás: %s", line)
	}
	now := time.Date(2026, 12, 28, 22, 0, 0, 0, bucharestLoc)
	line = formatBackups(col, now)
	if !strings.Contains(line, "103: nincs") || !strings.Contains(line, "104: 27 napos") {
		t.Fatalf("backup sor hibás: %s", line)
	}
}

func TestListaOps(t *testing.T) {
	db, err := sql.Open("sqlite3", filepath.Join(t.TempDir(), "lista.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	p := &ListaPlugin{db: db}
	if _, err := db.Exec(`CREATE TABLE lista_items (
		id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT NOT NULL,
		folded TEXT NOT NULL UNIQUE, added_by TEXT NOT NULL, added_at DATETIME NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	ok, err := p.listaAdd("Tej", "Markus")
	if err != nil || !ok {
		t.Fatalf("add tej: ok=%v err=%v", ok, err)
	}
	ok, _ = p.listaAdd("tej", "Judit")
	if ok {
		t.Fatal("duplikált tétel nem adható hozzá")
	}
	if _, err := p.listaAdd("Kenyér", "Judit"); err != nil {
		t.Fatal(err)
	}
	removed, err := p.listaDone("kenyer", "hu")
	if err != nil || removed != "Kenyér" {
		t.Fatalf("kesz kenyer: %q err=%v", removed, err)
	}
	items, _ := p.listaItems()
	if len(items) != 1 || items[0].Name != "Tej" {
		t.Fatalf("maradt tételek hibásak: %+v", items)
	}
}

func TestParseReminderTime(t *testing.T) {
	now := time.Date(2026, 12, 28, 20, 0, 0, 0, bucharestLoc) // hétfő este
	cases := []struct {
		args string
		want string
		text string
	}{
		{"30 perc mulva kapcsold ki a sütőt", "2026-12-28 20:30", "kapcsold ki a sütőt"},
		{"2 ora mulva vacsora", "2026-12-28 22:00", "vacsora"},
		{"holnap 8:00 orvos", "2026-12-29 08:00", "orvos"},
		{"ma 21:30 film", "2026-12-28 21:30", "film"},
		{"2026-12-30 8:00 orvos", "2026-12-30 08:00", "orvos"},
		{"8:00 kelés", "2026-12-29 08:00", "kelés"},
		{"holnap bevásárlás", "2026-12-29 08:00", "bevásárlás"},
	}
	for _, c := range cases {
		when, text, err := parseReminderTime(c.args, now, "hu")
		if err != nil {
			t.Fatalf("%q hiba: %v", c.args, err)
		}
		if got := when.Format("2006-01-02 15:04"); got != c.want {
			t.Fatalf("%q idő %s, várt %s", c.args, got, c.want)
		}
		if text != c.text {
			t.Fatalf("%q szöveg %q, várt %q", c.args, text, c.text)
		}
	}
	if _, _, err := parseReminderTime("ma 10:00 elmúlt", now, "hu"); err == nil {
		t.Fatal("múlt időpontra hibát vártam")
	}
}

func TestPollResults(t *testing.T) {
	pl := &poll{
		Question: "Pizza vagy leves?", Options: []string{"Pizza", "Leves"},
		Votes:   map[string]int{"markus": 0, "judit": 0, "zsolt": 1},
		EndsAt:  time.Now().Add(time.Hour),
		Channel: "#Magyar",
	}
	counts := pollResults(pl)
	if counts[0] != 2 || counts[1] != 1 {
		t.Fatalf("szavazatszám hibás: %v", counts)
	}
	lines := formatPoll(pl, true, "hu")
	if !strings.Contains(lines[1], "Pizza") || !strings.Contains(lines[1], "67%") {
		t.Fatalf("eredmény sor hibás: %v", lines)
	}
}

func TestParseForditArgs(t *testing.T) {
	src, dst, text := parseForditArgs("ro->hu bună ziua")
	if src != "ro" || dst != "hu" || text != "bună ziua" {
		t.Fatalf("ro->hu: %s %s %q", src, dst, text)
	}
	src, dst, _ = parseForditArgs("hu->en köszönöm szépen")
	if src != "hu" || dst != "en" {
		t.Fatalf("hu->en: %s %s", src, dst)
	}
	if got := detectLang("bună ziua, mulțumesc"); got != "ro" {
		t.Fatalf("detect ro: %s", got)
	}
	if got := detectLang("köszönöm szépen"); got != "hu" {
		t.Fatalf("detect hu: %s", got)
	}
	if got := detectLang("thank you very much"); got != "en" {
		t.Fatalf("detect en: %s", got)
	}
}

func TestSummarizeHAStates(t *testing.T) {
	temp := 21.5
	target := 22.0
	states := []haState{
		{EntityID: "climate.nappali", State: "heat"},
		{EntityID: "light.konyha", State: "on"},
		{EntityID: "light.furdo", State: "off"},
		{EntityID: "cover.kapu", State: "closed"},
		{EntityID: "sensor.kinti_homerseklet", State: "2.5"},
	}
	states[0].Attributes.FriendlyName = "Nappali"
	states[0].Attributes.CurrentTemperature = &temp
	states[0].Attributes.Temperature = &target
	states[0].Attributes.HvacAction = "heating"
	states[1].Attributes.FriendlyName = "Konyha"
	states[3].Attributes.FriendlyName = "Kapu"
	states[4].Attributes.DeviceClass = "temperature"
	joined := strings.Join(summarizeHAStates(states, "hu"), "\n")
	for _, want := range []string{"Nappali", "21.5°C", "Lámpák bekapcsolva: 1", "Kapu: closed"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("hiányzik %q ebből:\n%s", want, joined)
		}
	}
}

func TestEvaluateWeather(t *testing.T) {
	var f weatherForecast
	// Relative times: fixed dates fall out of the next-24h window.
	now := time.Now()
	f.Hourly.Time = []string{now.Add(time.Hour).Format("2006-01-02T15:04"), now.Add(2 * time.Hour).Format("2006-01-02T15:04")}
	f.Hourly.Temperature = []float64{-15, -10}
	f.Hourly.WindGusts = []float64{70, 20}
	f.Hourly.Snowfall = []float64{3, 3}
	f.Hourly.Precipitation = []float64{1, 1}
	f.Hourly.WeatherCode = []int{71, 71}
	alerts := evaluateWeather(f, -12, 60, 5, 20)
	kinds := map[string]bool{}
	for _, a := range alerts {
		kinds[a.Kind] = true
	}
	for _, want := range []string{"fagy", "szel", "ho"} {
		if !kinds[want] {
			t.Fatalf("hiányzó riasztás: %s (%v)", want, alerts)
		}
	}
	if kinds["eso"] || kinds["zivatar"] {
		t.Fatalf("nem várt riasztás: %v", alerts)
	}
	// Enyhe idő: nincs riasztás.
	var mild weatherForecast
	mild.Hourly.Time = []string{now.Add(time.Hour).Format("2006-01-02T15:04")}
	mild.Hourly.Temperature = []float64{5}
	mild.Hourly.WindGusts = []float64{20}
	mild.Hourly.Snowfall = []float64{0}
	mild.Hourly.Precipitation = []float64{0}
	mild.Hourly.WeatherCode = []int{1}
	if alerts := evaluateWeather(mild, -12, 60, 5, 20); len(alerts) != 0 {
		t.Fatalf("enyhe időre riasztás jött: %v", alerts)
	}
}

func TestNotaSearch(t *testing.T) {
	sitemap := []byte(`<?xml version="1.0"?><urlset>
	<url><loc>https://legszebbnotak.hu/</loc></url>
	<url><loc>https://legszebbnotak.hu/dal/akacos-ut.html</loc></url>
	<url><loc>https://legszebbnotak.hu/dal/boros-ocsi-a-harmonikas.html</loc></url>
	<url><loc>https://legszebbnotak.hu/dal/akacos-ut-2.html</loc></url>
	</urlset>`)
	songs, err := parseNotaSitemap(sitemap)
	if err != nil || len(songs) != 3 {
		t.Fatalf("sitemap parse: %d dal, err=%v", len(songs), err)
	}
	results := searchNota(songs, "akácos út", 5)
	if len(results) != 2 || results[0].URL != "https://legszebbnotak.hu/dal/akacos-ut.html" {
		t.Fatalf("nota keresés hibás: %+v", results)
	}
	if got := searchNota(songs, "nincsilyen", 5); len(got) != 0 {
		t.Fatalf("üres találatot vártam: %+v", got)
	}
}
