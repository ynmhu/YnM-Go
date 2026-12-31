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

package webhelp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Tesztek ideiglenes könyvtárban futnak, hogy a StorePath/ConfigPath
// relatív útvonala ne az éles data/ mappát írja.
func chdirTemp(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "data"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "YnMConfig"), 0755); err != nil {
		t.Fatal(err)
	}
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = os.Chdir(old)
		mu.Lock()
		loaded = false
		st = store{}
		mu.Unlock()
		cfgMu.Lock()
		cfgLoaded = false
		cfgMu.Unlock()
	})
	mu.Lock()
	loaded = false
	st = store{}
	mu.Unlock()
	cfgMu.Lock()
	cfgLoaded = false
	cfgMu.Unlock()
}

func TestVisitorOwnerFlowAndCodes(t *testing.T) {
	chdirTemp(t)
	now := time.Date(2026, 12, 31, 18, 0, 0, 0, time.UTC)
	s1, tok1, first, _, _, err := AddVisitorMessage("", "Józsi", "hu", "Szia, segítség kell", now)
	if err != nil || !first || tok1 == "" {
		t.Fatalf("first: sess=%+v tok=%q first=%v err=%v", s1, tok1, first, err)
	}
	if len(s1.Code) != 2 || len(s1.Messages) != 2 || s1.Messages[1].From != "bot" {
		t.Fatalf("session: %+v", s1)
	}
	if s1.State != StateActive {
		t.Fatalf("first visitor must be active: %+v", s1)
	}
	s2, tok2, _, _, _, err := AddVisitorMessage("", "Betti", "en", "Hello", now)
	if err != nil || tok2 == "" || s2.Code == s1.Code {
		t.Fatalf("second visitor must get different code: %+v err=%v", s2, err)
	}
	if s2.State != StateWaiting || s2.QueuePos != 1 {
		t.Fatalf("second visitor must wait pos1: %+v", s2)
	}
	// Várakozó automatikus üzenete: sorszám + e-mail.
	queueMsg := s2.Messages[len(s2.Messages)-1].Text
	if !strings.Contains(queueMsg, "position 1") || !strings.Contains(queueMsg, OwnerEmail) {
		t.Fatalf("queue auto msg: %q", queueMsg)
	}
	// Ugyanaz a token = ugyanaz a beszélgetés.
	s1b, tok, first, _, _, err := AddVisitorMessage(tok1, "Józsi", "hu", "Még egy kérdés", now.Add(time.Minute))
	if err != nil || first || tok != "" || s1b.Code != s1.Code {
		t.Fatalf("resume: %+v tok=%q first=%v err=%v", s1b, tok, first, err)
	}
	// Várakozó kódjára válasz tilos, előbb !close kell.
	if _, _, err := AddOwnerReply(s2.Code, "Szia Betti!", now.Add(2*time.Minute)); err != ErrWaiting {
		t.Fatalf("waiting reply err=%v want ErrWaiting", err)
	}
	// Sima válasz kód nélkül az aktívnak megy.
	if sess, _, err := ReplyToActive("Szia Józsi!", now.Add(2*time.Minute)); err != nil || sess.Code != s1.Code {
		t.Fatalf("plain reply: %+v err=%v", sess, err)
	}
	_, _, _, msgs1, expired, _, found := MessagesAfter(tok1, 0, now.Add(3*time.Minute))
	if !found || expired {
		t.Fatalf("msgs1 found=%v expired=%v", found, expired)
	}
	for _, m := range msgs1 {
		if strings.Contains(m.Text, "Betti") {
			t.Fatalf("owner reply leaked to other visitor: %+v", msgs1)
		}
	}
	// !close: Józsi lezárva e-mail üzenettel, Betti előrelép.
	closed, promoted, waiting, err := CloseActive(now.Add(4 * time.Minute))
	if err != nil || closed.Code != s1.Code || promoted == nil || promoted.Code != s2.Code || waiting != 0 {
		t.Fatalf("close: closed=%+v promoted=%+v waiting=%d err=%v", closed, promoted, waiting, err)
	}
	_, _, _, msgs1, _, isClosed, _ := MessagesAfter(tok1, 0, now.Add(5*time.Minute))
	if !isClosed {
		t.Fatalf("closed flag missing")
	}
	foundMail := false
	for _, m := range msgs1 {
		if m.From == "bot" && strings.Contains(m.Text, OwnerEmail) {
			foundMail = true
		}
	}
	if !foundMail {
		t.Fatalf("closed e-mail msg missing: %+v", msgs1)
	}
	_, state2, _, msgs2, _, _, _ := MessagesAfter(tok2, 0, now.Add(5*time.Minute))
	if state2 != StateActive {
		t.Fatalf("promoted state=%q", state2)
	}
	foundNext := false
	for _, m := range msgs2 {
		if m.From == "bot" && strings.Contains(m.Text, "You are next") {
			foundNext = true
		}
	}
	if !foundNext {
		t.Fatalf("promoted msg missing: %+v", msgs2)
	}
	if got := len(ActiveSessions(now.Add(5 * time.Minute))); got != 1 {
		t.Fatalf("open=%d want 1", got)
	}
}

func TestExpiryAndRateLimit(t *testing.T) {
	chdirTemp(t)
	now := time.Date(2026, 12, 31, 18, 0, 0, 0, time.UTC)
	s, tok, _, _, _, err := AddVisitorMessage("", "A", "hu", "egy", now)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 4; i++ {
		if _, _, _, _, _, err := AddVisitorMessage(tok, "A", "hu", "még", now.Add(time.Duration(i+1)*time.Second)); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, _, _, _, err := AddVisitorMessage(tok, "A", "hu", "sok", now.Add(10*time.Second)); err != ErrRateLimit {
		t.Fatalf("rate limit err=%v", err)
	}
	later := now.Add(ActiveTTL + time.Minute)
	if _, _, err := AddOwnerReply(s.Code, "késői válasz", later); err != ErrExpired {
		t.Fatalf("expired err=%v", err)
	}
	if _, _, err := AddOwnerReply("Q7", "nincs ilyen", now); err != ErrNotFound {
		t.Fatalf("notfound err=%v", err)
	}
	_, _, _, _, expired, _, found := MessagesAfter(tok, 0, later)
	if !found || !expired {
		t.Fatalf("poll expired: found=%v expired=%v", found, expired)
	}
}

func TestParseOwnerReply(t *testing.T) {
	cases := []struct {
		text, quoted, code, body string
		has                      bool
	}{
		{"#A1 Szia, segítek", "", "A1", "Szia, segítek", true},
		{"#b2: hello", "", "B2", "hello", true},
		{"!web C3 válasz", "", "C3", "válasz", true},
		{"!web #D4 válasz", "", "D4", "válasz", true},
		{"Sima válasz", "🆘 Web Help #E5 Józsi: kérdés\nVálaszolj simán, lezárás: !close", "E5", "Sima válasz", true},
		{"Sima szöveg kód nélkül", "", "", "Sima szöveg kód nélkül", false},
		{"#YnM-Go szoba", "", "", "#YnM-Go szoba", false},
	}
	for _, c := range cases {
		code, body, has := ParseOwnerReply(c.text, c.quoted)
		if code != c.code || body != c.body || has != c.has {
			t.Errorf("ParseOwnerReply(%q,%q)=%q,%q,%v want %q,%q,%v",
				c.text, c.quoted, code, body, has, c.code, c.body, c.has)
		}
	}
}

func TestConfigRoundTrip(t *testing.T) {
	chdirTemp(t)
	if cfg := LoadConfig(); !cfg.Enabled || cfg.Channel != "#YnM-Go-Privat" || !cfg.WhatsApp {
		t.Fatalf("defaults: %+v", cfg)
	}
	saved, err := SaveConfig(Config{Enabled: false, Channel: "#Help", WhatsApp: false})
	if err != nil {
		t.Fatal(err)
	}
	if saved.Enabled || saved.Channel != "#Help" || saved.WhatsApp {
		t.Fatalf("saved: %+v", saved)
	}
	if cfg := LoadConfig(); cfg.Enabled || cfg.Channel != "#Help" {
		t.Fatalf("reload: %+v", cfg)
	}
	if _, err := SaveConfig(Config{Enabled: true, Channel: "nemcsatorna"}); err == nil {
		t.Fatal("bad channel accepted")
	}
	st, err := os.Stat(ConfigPath)
	if err != nil {
		t.Fatal(err)
	}
	if st.Mode().Perm() != 0600 {
		t.Fatalf("config perm %o want 600", st.Mode().Perm())
	}
}

func TestSanitize(t *testing.T) {
	if got := SanitizeText("  szia\n\nvilág\t!  "); got != "szia világ !" {
		t.Fatalf("sanitize %q", got)
	}
	if got := SanitizeName(""); got != "Vendég" {
		t.Fatalf("name %q", got)
	}
	long := SanitizeText(strings.Repeat("á", 600))
	if len([]rune(long)) != 500 {
		t.Fatalf("long len %d", len([]rune(long)))
	}
}

func TestQueueCloseStepping123(t *testing.T) {
	chdirTemp(t)
	now := time.Date(2026, 12, 31, 18, 0, 0, 0, time.UTC)
	names := []string{"Egy", "Kettő", "Három"}
	var toks []string
	for i, name := range names {
		sess, tok, _, _, _, err := AddVisitorMessage("", name, "hu", "(Teszt) kérdés "+name, now.Add(time.Duration(i)*time.Second))
		if err != nil {
			t.Fatal(err)
		}
		toks = append(toks, tok)
		if i == 0 && sess.State != StateActive {
			t.Fatalf("1st state=%q", sess.State)
		}
		if i > 0 && (sess.State != StateWaiting || sess.QueuePos != i) {
			t.Fatalf("%d. state=%q pos=%d", i+1, sess.State, sess.QueuePos)
		}
	}
	// !queue lista, sima válasz az aktívnak, várakozó kód elutasítva.
	reply, _, handled := HandleOwnerText("!queue", "", now)
	if !handled || !strings.Contains(reply, "Aktív:") || !strings.Contains(reply, "Sorban 2.:") {
		t.Fatalf("queue list: %q", reply)
	}
	active, waiting, _ := QueueSnapshot(now)
	reply, _, _ = HandleOwnerText("#"+waiting[0].Code+" korai válasz", "", now)
	if !strings.Contains(reply, "még sorban van") || !strings.Contains(reply, "!close") {
		t.Fatalf("waiting code reply: %q", reply)
	}
	reply, _, _ = HandleOwnerText("Sima válasz kód nélkül", "", now)
	if !strings.Contains(reply, "#"+active.Code) {
		t.Fatalf("plain reply: %q", reply)
	}
	// !close léptetés 1 -> 2 -> 3, notify az előrelépettel.
	for step := 0; step < 3; step++ {
		reply, notify, handled := HandleOwnerText("!close", "", now.Add(time.Duration(step+1)*time.Minute))
		if !handled || !strings.Contains(reply, "lezárva") {
			t.Fatalf("close %d: %q", step, reply)
		}
		if step < 2 {
			if !strings.Contains(notify, names[step+1]) || !strings.Contains(notify, "Válaszolj simán, lezárás: !close") {
				t.Fatalf("promoted notify %d: %q", step, notify)
			}
			if strings.Contains(notify, "Válasz: #") {
				t.Fatalf("notify must not instruct code reply: %q", notify)
			}
		} else if !strings.Contains(reply, "Nincs több várakozó") {
			t.Fatalf("last close: %q", reply)
		}
		_, _, _, msgs, _, isClosed, _ := MessagesAfter(toks[step], 0, now.Add(10*time.Minute))
		if !isClosed {
			t.Fatalf("step %d closed flag", step)
		}
		mail := false
		for _, m := range msgs {
			if strings.Contains(m.Text, OwnerEmail) {
				mail = true
			}
		}
		if !mail {
			t.Fatalf("step %d closed e-mail msg missing", step)
		}
	}
	// Nincs aktív: !close szól, sima szöveg nem Web Help.
	reply, _, handled = HandleOwnerText("!close", "", now.Add(11*time.Minute))
	if !handled || !strings.Contains(reply, "Nincs aktív") {
		t.Fatalf("close empty: %q handled=%v", reply, handled)
	}
	if _, _, handled := HandleOwnerText("sima szöveg", "", now.Add(11*time.Minute)); handled {
		t.Fatal("plain text without active must not be handled")
	}
	// Notify forma: nincs kód-utasítás.
	if txt := NotifyText(&Session{Code: "A1", Name: "Józsi"}, "szia"); strings.Contains(txt, "Válasz: #") ||
		!strings.Contains(txt, "Válaszolj simán, lezárás: !close") {
		t.Fatalf("notify text: %q", txt)
	}
}

func TestActiveExpiryPromotesNext(t *testing.T) {
	chdirTemp(t)
	now := time.Date(2026, 12, 31, 18, 0, 0, 0, time.UTC)
	_, _, _, _, _, err := AddVisitorMessage("", "Egy", "hu", "kérdés", now)
	if err != nil {
		t.Fatal(err)
	}
	s2, _, _, _, _, err := AddVisitorMessage("", "Kettő", "hu", "kérdés", now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	// Kettő frissíti magát, Egy lejár -> sweep előrelépteti Kettőt.
	later := now.Add(ActiveTTL + time.Minute)
	if _, _, _, _, _, err := AddVisitorMessage("", "Három", "hu", "kérdés", later); err != nil {
		t.Fatal(err)
	}
	active, waiting, _ := QueueSnapshot(later)
	// Egy lejárt, Kettő lépett elő (pont 2 óra még nem lejárat),
	// Három sorban vár.
	if active == nil || active.Name != "Kettő" || len(waiting) != 1 || waiting[0].Name != "Három" {
		t.Fatalf("expiry promotion: active=%+v waiting=%v (s2=%s)", active, waiting, s2.Code)
	}
}
