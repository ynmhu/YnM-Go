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
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestWebhookAuthReasonAndAdultFilter(t *testing.T) {
	dir := t.TempDir()
	oldWd, _ := os.Getwd()
	defer os.Chdir(oldWd)
	if err := os.MkdirAll(filepath.Join(dir, "data", ".ynm_bot"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "data", ".ynm_bot", "webhook_token.txt"), []byte("test-token\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Setenv("YNM_WEBHOOK_TOKEN", "")

	r := httptest.NewRequest("POST", "/webhook", nil)
	r.RemoteAddr = "192.168.2.10:1234"
	if got := webhookAuthReason(r); got != "token-missing" {
		t.Fatalf("missing reason=%q", got)
	}
	r.Header.Set("X-YnM-Token", "wrong")
	if got := webhookAuthReason(r); got != "token-mismatch" {
		t.Fatalf("mismatch reason=%q", got)
	}
	r.Header.Set("X-YnM-Token", "test-token")
	if got := webhookAuthReason(r); got != "" {
		t.Fatalf("ok reason=%q", got)
	}
	if !isAdultWebhookEvent(map[string]interface{}{"Provider_theporndb": "scenes/x"}) {
		t.Fatal("adult provider not detected")
	}
	if isAdultWebhookEvent(map[string]interface{}{"Name": "Normal film", "Genre": "Drama"}) {
		t.Fatal("normal film marked adult")
	}
}

func TestClaudeWebhookIdentityAndSanitize(t *testing.T) {
	if claudeWebhookChannel != "#Magyar" {
		t.Fatalf("claudeWebhookChannel=%q, want #Magyar", claudeWebhookChannel)
	}
	dir := t.TempDir()
	oldWd, _ := os.Getwd()
	defer os.Chdir(oldWd)
	if err := os.MkdirAll(filepath.Join(dir, "data", ".ynm_bot"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "data", ".ynm_bot", "webhook_token.txt"), []byte("main-token\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "data", ".ynm_bot", "claude_webhook_token.txt"), []byte("claude-token\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Setenv("YNM_WEBHOOK_TOKEN", "")
	t.Setenv("YNM_CLAUDE_WEBHOOK_TOKEN", "")

	mk := func(token string) (string, string) {
		r := httptest.NewRequest("POST", "/webhook", nil)
		r.RemoteAddr = "127.0.0.1:1234"
		if token != "" {
			r.Header.Set("X-YnM-Token", token)
		}
		return webhookAuthIdentity(r)
	}
	if id, reason := mk("main-token"); id != "main" || reason != "" {
		t.Fatalf("main id=%q reason=%q", id, reason)
	}
	if id, reason := mk("claude-token"); id != "claude" || reason != "" {
		t.Fatalf("claude id=%q reason=%q", id, reason)
	}
	if id, reason := mk("wrong"); id != "" || reason != "token-mismatch" {
		t.Fatalf("wrong id=%q reason=%q", id, reason)
	}
	if id, reason := mk(""); id != "" || reason != "token-missing" {
		t.Fatalf("missing id=%q reason=%q", id, reason)
	}
	// Muse token must NOT authorize /ai-chat (webhookAuthReason).
	r := httptest.NewRequest("POST", "/ai-chat", nil)
	r.RemoteAddr = "127.0.0.1:1234"
	r.Header.Set("X-YnM-Token", "claude-token")
	if got := webhookAuthReason(r); got != "token-mismatch" {
		t.Fatalf("claude token on ai-chat reason=%q", got)
	}
	if got := sanitizeClaudeWebhookMessage("  helló\nvilág\t🫂  "); got != "helló világ 🫂" {
		t.Fatalf("sanitize=%q", got)
	}
	if got := sanitizeClaudeWebhookMessage("   "); got != "" {
		t.Fatalf("sanitize empty=%q", got)
	}
}
