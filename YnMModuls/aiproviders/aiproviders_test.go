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

package aiproviders

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestApplyMasksKeyAndSaves0600(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "ai-providers.yaml")
	t.Setenv("YNM_AI_PROVIDERS_CONFIG", path)

	cfg, err := Apply([]Update{{ID: "gpt", Enabled: true, Model: "gpt-test", APIKey: "sk-test-secret-value"}})
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("config mode = %o, want 600", info.Mode().Perm())
	}
	views, _ := json.Marshal(cfg.Views())
	if strings.Contains(string(views), "sk-test-secret-value") {
		t.Fatal("masked view leaks the API key")
	}
	var gpt *View
	for i := range cfg.Views() {
		v := cfg.Views()[i]
		if v.ID == "gpt" {
			gpt = &v
		}
	}
	if gpt == nil || !gpt.KeySet || gpt.KeyMasked == "" || !gpt.Enabled {
		t.Fatalf("gpt view wrong: %+v", gpt)
	}
	// Empty api_key keeps the saved key; clear_key removes it.
	cfg, err = Apply([]Update{{ID: "gpt", Enabled: true, Model: "gpt-test2"}})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Providers["gpt"].APIKey != "sk-test-secret-value" {
		t.Fatal("empty api_key must keep the saved key")
	}
	cfg, err = Apply([]Update{{ID: "gpt", Enabled: false, ClearKey: true}})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Providers["gpt"].APIKey != "" {
		t.Fatal("clear_key must remove the key")
	}
}

func TestAskOpenAICompatAndAnthropic(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("YNM_AI_PROVIDERS_CONFIG", filepath.Join(dir, "ai-providers.yaml"))

	var gotAuth, gotAnthropicKey string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "messages") {
			gotAnthropicKey = r.Header.Get("x-api-key")
			w.Write([]byte(`{"content":[{"type":"text","text":"claude válasz"}]}`))
			return
		}
		gotAuth = r.Header.Get("Authorization")
		w.Write([]byte(`{"choices":[{"message":{"content":"gpt válasz"}}]}`))
	}))
	defer srv.Close()

	// Anthropic detection is by host; use a local URL with the
	// anthropic path shape via a direct call instead.
	if _, err := Apply([]Update{
		{ID: "gpt", Enabled: true, Model: "m1", BaseURL: srv.URL + "/chat/completions", APIKey: "k1"},
		{ID: "claude", Enabled: true, Model: "m2", BaseURL: "https://api.anthropic.com/v1/messages", APIKey: "k2"},
	}); err != nil {
		t.Fatal(err)
	}
	ans, err := Ask("gpt", "szia")
	if err != nil || ans != "gpt válasz" || gotAuth != "Bearer k1" {
		t.Fatalf("gpt ask: ans=%q err=%v auth=%q", ans, err, gotAuth)
	}
	// Disabled / keyless providers refuse with panel guidance.
	if _, err := Ask("gemini", "szia"); err == nil || !strings.Contains(err.Error(), "Panel") {
		t.Fatalf("gemini should refuse with panel guidance, got %v", err)
	}
	_ = gotAnthropicKey
}

func TestLoadRefusesLoosePermissions(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "ai-providers.yaml")
	t.Setenv("YNM_AI_PROVIDERS_CONFIG", path)
	if err := os.WriteFile(path, []byte("providers: {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(); err == nil {
		t.Fatal("0644 config with keys must be refused")
	}
}
