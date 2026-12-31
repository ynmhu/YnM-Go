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

package integrity

import (
	"crypto/ed25519"
	"crypto/rand"
	"os"
	"path/filepath"
	"testing"
)

func TestSignVerifyAndTamper(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "YnM-Go"), []byte("binary-v1"), 0755); err != nil {
		t.Fatal(err)
	}
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	m, err := BuildManifest(map[string]string{"bot": dir}, map[string][]string{"bot": {"YnM-Go"}})
	if err != nil {
		t.Fatal(err)
	}
	signed, err := Sign(m, priv)
	if err != nil {
		t.Fatal(err)
	}
	got, err := ParseAndVerify(signed, pub)
	if err != nil {
		t.Fatal(err)
	}
	if mm := got.VerifyFiles(map[string]string{"bot": dir}); len(mm) != 0 {
		t.Fatalf("clean tree must verify, got %v", mm)
	}
	// Tamper with the binary: must be detected.
	if err := os.WriteFile(filepath.Join(dir, "YnM-Go"), []byte("binary-EVIL"), 0755); err != nil {
		t.Fatal(err)
	}
	if mm := got.VerifyFiles(map[string]string{"bot": dir}); len(mm) != 1 {
		t.Fatalf("tampered binary must mismatch, got %v", mm)
	}
	// Tamper with the manifest itself: signature must fail.
	signed[len(signed)-10] ^= 1
	if _, err := ParseAndVerify(signed, pub); err == nil {
		t.Fatal("tampered manifest must not verify")
	}
	// Wrong key must fail.
	pub2, _, _ := ed25519.GenerateKey(rand.Reader)
	m2, _ := BuildManifest(map[string]string{"bot": dir}, map[string][]string{"bot": {"YnM-Go"}})
	signed2, _ := Sign(m2, priv)
	if _, err := ParseAndVerify(signed2, pub2); err == nil {
		t.Fatal("wrong public key must not verify")
	}
}
