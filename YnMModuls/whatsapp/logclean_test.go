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
package whatsapp

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCleanBotLogDirsOnlyLogs(t *testing.T) {
	dir := t.TempDir()
	logs := filepath.Join(dir, "logs")
	data := filepath.Join(dir, "data")
	for _, d := range []string{logs, data, filepath.Join(logs, "sub")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write := func(p, s string) {
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(logs, "#Magyar_2026-12-31.log"), "12345")
	write(filepath.Join(logs, "old.log.1"), "123")
	write(filepath.Join(data, "kapu.log"), "12")
	// Must survive: database, config, backup, nested log, symlink.
	write(filepath.Join(data, "seen.db"), "db")
	write(filepath.Join(data, "config.yaml"), "cfg")
	write(filepath.Join(logs, "backup.tar.gz"), "bak")
	write(filepath.Join(logs, "sub", "nested.log"), "nested")
	target := filepath.Join(dir, "target.log")
	write(target, "target")
	_ = os.Symlink(target, filepath.Join(logs, "link.log"))

	res := cleanBotLogDirs([]string{logs, data})
	if res.files != 3 || res.bytes != 10 || res.failed != 0 {
		t.Fatalf("result = %+v, want 3 files/10 bytes/0 failed", res)
	}
	for _, p := range []string{
		filepath.Join(data, "seen.db"),
		filepath.Join(data, "config.yaml"),
		filepath.Join(logs, "backup.tar.gz"),
		filepath.Join(logs, "sub", "nested.log"),
		target,
	} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("must survive: %s (%v)", p, err)
		}
	}
	for _, p := range []string{
		filepath.Join(logs, "#Magyar_2026-12-31.log"),
		filepath.Join(logs, "old.log.1"),
		filepath.Join(data, "kapu.log"),
	} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Errorf("must be removed: %s", p)
		}
	}
}

func TestParseCleanAlias(t *testing.T) {
	for _, in := range []string{"!clean", "!clean 5", "!CLEAN @Markus"} {
		if got := parseClearCommand(in); !got.isCommand || !got.valid {
			t.Errorf("parseClearCommand(%q) = %+v", in, got)
		}
	}
}
