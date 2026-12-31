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
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// Bot log cleaning for !clean / !clear (Márkus, 2026-12-31): the
// command not only revokes the bot's WhatsApp messages, it also
// cleans the bot's own logs. Scope is deliberately narrow and safe:
// only regular *.log files directly inside the bot's own logs/ and
// data/ directories (relative to the bot working directory). No
// recursion, no symlinks, and config, databases and backups are
// never touched. An audit line is written after cleaning.

var rotatedLogName = regexp.MustCompile(`\.log(\.\d+)?$`)

type logCleanResult struct {
	files  int
	bytes  int64
	failed int
}

func (r logCleanResult) summary() string {
	s := fmt.Sprintf("napló tisztítva: %d fájl (%.1f MB)", r.files, float64(r.bytes)/1048576)
	if r.failed > 0 {
		s += fmt.Sprintf(", %d fájl nem törölhető", r.failed)
	}
	return s
}

// cleanBotLogDirs removes *.log files directly inside each dir.
// Exported only through cleanBotLogs; dirs are fixed by the caller.
func cleanBotLogDirs(dirs []string) logCleanResult {
	var res logCleanResult
	for _, dir := range dirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.IsDir() || !rotatedLogName.MatchString(strings.ToLower(e.Name())) {
				continue
			}
			info, err := e.Info()
			if err != nil || !info.Mode().IsRegular() {
				continue // symlinks and special files stay
			}
			path := filepath.Join(dir, e.Name())
			if err := os.Remove(path); err != nil {
				res.failed++
				continue
			}
			res.files++
			res.bytes += info.Size()
		}
	}
	return res
}

func cleanBotLogs(actor, channel string) logCleanResult {
	res := cleanBotLogDirs([]string{"logs", "data"})
	// Audit: journal line plus a fresh audit log (itself cleaned by
	// the next !clean). Actor is a nick/display name, never a phone.
	line := fmt.Sprintf("%s !clean audit: actor=%s channel=%s files=%d bytes=%d failed=%d\n",
		time.Now().Format("2006-01-02 15:04:05"), actor, channel, res.files, res.bytes, res.failed)
	log.Print(strings.TrimSpace(line))
	if f, err := os.OpenFile(filepath.Join("data", "clean-audit.log"),
		os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600); err == nil {
		_, _ = f.WriteString(line)
		_ = f.Close()
	}
	return res
}
