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

package facebook

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func testEnv(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("YNM_FACEBOOK_CONFIG", filepath.Join(dir, "facebook.yaml"))
	t.Setenv("YNM_FACEBOOK_STATE", filepath.Join(dir, "state.json"))
	t.Setenv("YNM_FACEBOOK_DRAFT", filepath.Join(dir, "draft.json"))
}

func TestRenderTemplates(t *testing.T) {
	cases := []struct {
		tmpl, title, body, link, image string
		want                           []string
	}{
		{"frissites", "Új panel", "Gyorsabb betöltés; Sötét mód", "", "",
			[]string{"🔄 Frissítés – Új panel", "✅ Gyorsabb betöltés", "✅ Sötét mód",
				"https://ynm-go.ynm.hu", "#YnM #YnMGo", "Márkus építette és irányítja, az AI csak segít"}},
		{"új szolgáltatás", "Kereső", "Teljes leírás egy bekezdésben.", "", "",
			[]string{"✨ Új szolgáltatás – Kereső", "Teljes leírás egy bekezdésben.", "#YnM"}},
		{"karbantartas", "Vasárnap 02:00", "Rövid leállás várható", "", "",
			[]string{"🛠️ Karbantartás – Vasárnap 02:00", "Rövid leállás várható"}},
		{"fórum", "Új téma", "Gyertek beszélgetni", "https://forum.ynm.hu/t/1", "",
			[]string{"💬 Fórum téma – Új téma", "https://forum.ynm.hu/t/1", "#Forum"}},
	}
	for _, c := range cases {
		post, err := Render(c.tmpl, c.title, c.body, c.link, c.image)
		if err != nil {
			t.Fatalf("Render(%s): %v", c.tmpl, err)
		}
		for _, want := range c.want {
			if !strings.Contains(post.Text, want) {
				t.Errorf("Render(%s) missing %q in:\n%s", c.tmpl, want, post.Text)
			}
		}
		if strings.Contains(post.Text, "AI építette") && !strings.Contains(post.Text, "Márkus építette") {
			t.Errorf("Render(%s) wording rule broken:\n%s", c.tmpl, post.Text)
		}
	}
	if _, err := Render("frissites", "", "leírás", "", ""); err == nil {
		t.Error("template without title must fail")
	}
	if _, err := Render("sima", "", "szöveg", "nem-url", ""); err == nil {
		t.Error("invalid link must fail")
	}
}

func TestParseCommandForms(t *testing.T) {
	plain, err := ParseCommand("Szia világ, ez sima poszt!")
	if err != nil || plain.Text != "Szia világ, ez sima poszt!" || plain.Template != TemplatePlain {
		t.Fatalf("plain = %+v, %v", plain, err)
	}
	post, err := ParseCommand("frissítés Új verzió | Első pont; Második pont | link: https://ynm-go.ynm.hu/hirek | kep: https://ynm.hu/kep.png")
	if err != nil {
		t.Fatal(err)
	}
	if post.Template != TemplateUpdate || post.Title != "Új verzió" ||
		post.Link != "https://ynm-go.ynm.hu/hirek" || post.Image != "https://ynm.hu/kep.png" ||
		!strings.Contains(post.Text, "✅ Első pont") {
		t.Fatalf("template parse = %+v\n%s", post, post.Text)
	}
	plainLink, err := ParseCommand("Nézd meg | link: https://ynm.hu")
	if err != nil || plainLink.Text != "Nézd meg" || plainLink.Link != "https://ynm.hu" {
		t.Fatalf("plain link = %+v, %v", plainLink, err)
	}
}

func TestConfigMaskingAndDisconnect(t *testing.T) {
	testEnv(t)
	cfg := Defaults()
	cfg.PageID = "271228006248785"
	cfg.PageName = "YnM"
	cfg.AppSecret = "titok-secret-ertek"
	cfg.PageAccessToken = "titok-token-ertek"
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(ConfigPath())
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("config mode = %v, %v; want 0600", info.Mode().Perm(), err)
	}
	loaded, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	viewJSON, _ := json.Marshal(loaded.View())
	if strings.Contains(string(viewJSON), "titok") {
		t.Fatalf("view leaks secret: %s", viewJSON)
	}
	if !loaded.View().TokenSet || !loaded.View().AppSecretSet {
		t.Fatal("view must report secrets as set")
	}
	// Empty secret fields keep saved values; disconnect clears both.
	if _, err := Apply(Update{}); err != nil {
		t.Fatal(err)
	}
	loaded, _ = Load()
	if loaded.PageAccessToken == "" {
		t.Fatal("empty update must keep token")
	}
	loaded, err = Apply(Update{Disconnect: true})
	if err != nil {
		t.Fatal(err)
	}
	if loaded.PageAccessToken != "" || loaded.AppSecret != "" || loaded.Enabled {
		t.Fatalf("disconnect = %+v", loaded)
	}
}

func mockGraph(t *testing.T, handler http.HandlerFunc) *Config {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	cfg := Defaults()
	cfg.PageID = "271228006248785"
	cfg.PageName = "YnM"
	cfg.Enabled = true
	cfg.DraftMode = true
	cfg.PageAccessToken = "mock-token"
	cfg.GraphBaseURL = srv.URL
	return cfg
}

func TestPublishFeedDraftMock(t *testing.T) {
	testEnv(t)
	var gotPath string
	var gotForm url.Values
	cfg := mockGraph(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		_ = r.ParseForm()
		gotForm = r.Form
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"271228006248785_123"}`))
	})
	post, _ := Render("frissites", "Cím", "Leírás", "", "")
	id, err := Publish(cfg, post)
	if err != nil {
		t.Fatal(err)
	}
	if id != "271228006248785_123" {
		t.Fatalf("id = %q", id)
	}
	if gotPath != "/v21.0/271228006248785/feed" {
		t.Fatalf("path = %q", gotPath)
	}
	if gotForm.Get("published") != "false" {
		t.Fatalf("draft published = %q, want false", gotForm.Get("published"))
	}
	if gotForm.Get("message") != post.Text || gotForm.Get("link") != "https://ynm-go.ynm.hu" {
		t.Fatalf("form = %v", gotForm)
	}
	// Duplicate: same rendered post again is blocked before HTTP.
	if _, err := Publish(cfg, post); err == nil ||
		!strings.Contains(err.Error(), "duplikáció") {
		t.Fatalf("duplicate err = %v", err)
	}
	// State file holds hash only, never the text.
	data, _ := os.ReadFile(StatePath())
	if strings.Contains(string(data), "Leírás") || strings.Contains(string(data), "mock-token") {
		t.Fatalf("state leaks text/token: %s", data)
	}
}

func TestPublishPhotoMock(t *testing.T) {
	testEnv(t)
	var gotPath string
	var gotForm url.Values
	cfg := mockGraph(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		_ = r.ParseForm()
		gotForm = r.Form
		_, _ = w.Write([]byte(`{"id":"photo1","post_id":"page_post1"}`))
	})
	cfg.DraftMode = false
	post, _ := ParseCommand("uj-szolgaltatas Kereső | Leírás | kep: https://ynm.hu/kep.png")
	id, err := Publish(cfg, post)
	if err != nil {
		t.Fatal(err)
	}
	if id != "page_post1" || gotPath != "/v21.0/271228006248785/photos" {
		t.Fatalf("id=%q path=%q", id, gotPath)
	}
	if gotForm.Get("url") != "https://ynm.hu/kep.png" ||
		!strings.Contains(gotForm.Get("caption"), "✨ Új szolgáltatás") ||
		gotForm.Get("published") != "" {
		t.Fatalf("form = %v", gotForm)
	}
}

func TestGateErrors(t *testing.T) {
	testEnv(t)
	post, _ := ParseCommand("szöveg")
	cfg := Defaults()
	cfg.PageID = "123"
	if err := CheckGate(cfg, post); err == nil ||
		err.(*PublishError).Kind != ErrDisabled {
		t.Fatalf("disabled err = %v", err)
	}
	cfg.Enabled = true
	if err := CheckGate(cfg, post); err == nil ||
		err.(*PublishError).Kind != ErrNoToken {
		t.Fatalf("no token err = %v", err)
	}
}

func TestRateLimits(t *testing.T) {
	testEnv(t)
	cfg := mockGraph(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"id":"x"}`))
	})
	cfg.DailyLimit = 5
	cfg.MinIntervalMinutes = 10
	p1, _ := ParseCommand("első poszt")
	if _, err := Publish(cfg, p1); err != nil {
		t.Fatal(err)
	}
	p2, _ := ParseCommand("második poszt")
	if _, err := Publish(cfg, p2); err == nil ||
		err.(*PublishError).Kind != ErrRateInterval {
		t.Fatalf("interval err = %v", err)
	}
	// Daily limit: seed 5 entries today, interval off.
	cfg.MinIntervalMinutes = 0
	st := state{}
	for i := 0; i < 5; i++ {
		st.Entries = append(st.Entries, stateEntry{
			Hash: strings.Repeat("a", i+1), At: Now()})
	}
	if err := saveState(st); err != nil {
		t.Fatal(err)
	}
	if _, err := Publish(cfg, p2); err == nil ||
		err.(*PublishError).Kind != ErrRateDaily {
		t.Fatalf("daily err = %v", err)
	}
}

func TestGraph190(t *testing.T) {
	testEnv(t)
	cfg := mockGraph(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":{"code":190,"message":"expired"}}`))
	})
	post, _ := ParseCommand("szöveg")
	_, err := Publish(cfg, post)
	if err == nil || err.(*PublishError).Kind != ErrTokenExpired {
		t.Fatalf("190 err = %v", err)
	}
	if strings.Contains(err.Error(), "mock-token") {
		t.Fatal("error leaks token")
	}
}

func TestConfirmer(t *testing.T) {
	c := NewConfirmer()
	now := time.Now()
	c.now = func() time.Time { return now }
	post, _ := ParseCommand("szöveg")
	code, err := c.Issue("identity-a", post)
	if err != nil {
		t.Fatal(err)
	}
	if _, res := c.Confirm("identity-b", code); res != ConfirmWrongIdentity {
		t.Fatalf("wrong identity res = %v", res)
	}
	if _, res := c.Confirm("identity-a", "WRONGCOD"); res != ConfirmWrongCode {
		t.Fatalf("wrong code res = %v", res)
	}
	got, res := c.Confirm("identity-a", strings.ToLower(code))
	if res != ConfirmOK || got.Text != "szöveg" {
		t.Fatalf("confirm = %v %+v", res, got)
	}
	if _, res := c.Confirm("identity-a", code); res != ConfirmNoPending {
		t.Fatalf("single use res = %v", res)
	}
	// Expiry.
	code, _ = c.Issue("identity-a", post)
	now = now.Add(CodeTTL + time.Second)
	if _, res := c.Confirm("identity-a", code); res != ConfirmExpired {
		t.Fatalf("expired res = %v", res)
	}
	// Attempt limit burns the code.
	c.now = func() time.Time { return now }
	code, _ = c.Issue("identity-a", post)
	for i := 0; i < MaxAttempts-1; i++ {
		c.Confirm("identity-a", "WRONGCOD")
	}
	if _, res := c.Confirm("identity-a", "WRONGCOD"); res != ConfirmTooManyAttempts {
		t.Fatalf("attempts res = %v", res)
	}
	if _, res := c.Confirm("identity-a", code); res != ConfirmNoPending {
		t.Fatalf("burned res = %v", res)
	}
	// Channel invalidation.
	code, _ = c.Issue("identity-a", post)
	c.Invalidate()
	if _, res := c.Confirm("identity-a", code); res != ConfirmNoPending {
		t.Fatalf("invalidated res = %v", res)
	}
}

func TestDraftRoundTrip(t *testing.T) {
	testEnv(t)
	d, err := SaveDraft("forum", "Téma", "Leírás", "", "")
	if err != nil {
		t.Fatal(err)
	}
	loaded := LoadDraft()
	if loaded == nil || loaded.ID != d.ID ||
		!strings.Contains(loaded.Post.Text, "💬 Fórum téma") {
		t.Fatalf("draft = %+v", loaded)
	}
	// Edit: saving again replaces the draft.
	d2, err := SaveDraft("forum", "Téma 2", "Új leírás", "", "")
	if err != nil || LoadDraft().ID != d2.ID {
		t.Fatalf("edit draft = %v %+v", err, LoadDraft())
	}
	ClearDraft()
	if LoadDraft() != nil {
		t.Fatal("draft must be cleared")
	}
}

func TestOAuthExchangeMock(t *testing.T) {
	testEnv(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/oauth/access_token") &&
			r.URL.Query().Get("grant_type") == "fb_exchange_token":
			_, _ = w.Write([]byte(`{"access_token":"long-user-token"}`))
		case strings.HasSuffix(r.URL.Path, "/oauth/access_token"):
			_, _ = w.Write([]byte(`{"access_token":"short-user-token"}`))
		case strings.HasSuffix(r.URL.Path, "/me/accounts"):
			_, _ = w.Write([]byte(`{"data":[{"id":"999","name":"Más","access_token":"x"},` +
				`{"id":"271228006248785","name":"YnM","access_token":"page-token-ertek"}]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	cfg := Defaults()
	cfg.PageID = "271228006248785"
	cfg.AppID = "123456"
	cfg.AppSecret = "secret-ertek"
	cfg.GraphBaseURL = srv.URL
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}
	authURL, err := OAuthURL(cfg, "state-ertek-123456")
	if err != nil || !strings.Contains(authURL, "dialog/oauth") ||
		!strings.Contains(authURL, url.QueryEscape(RedirectURI)) ||
		strings.Contains(authURL, "secret") {
		t.Fatalf("oauth url = %q, %v", authURL, err)
	}
	connected, err := ExchangeCode("kod-ertek")
	if err != nil {
		t.Fatal(err)
	}
	if connected.PageAccessToken != "page-token-ertek" || connected.PageName != "YnM" {
		t.Fatalf("connected = %+v", connected.View())
	}
}
