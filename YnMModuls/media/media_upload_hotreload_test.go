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

package media

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"git.ynm.hu/markus/YnM-Go/YnMConfig"
)

func TestMediaUploadHotStartStopIdempotent(t *testing.T) {
	dir := t.TempDir()
	cfg := &YnMConfig.Config{}
	cfg.MediaUpload.Enabled = true
	cfg.MediaUpload.IntervalMinutes = 1
	cfg.MediaUpload.SentDatesFile = filepath.Join(dir, "sent.json")
	cfg.MediaUpload.Channels = []string{"#YnM"}
	p := NewMediaUploadPlugin(nil, cfg)
	// watermark fájl a munkakönyvtár data/ alá megy; tesztben csak
	// baseline nélkül indítunk, hogy ne írjunk éles data-t.
	for i := 0; i < 2; i++ {
		if err := p.Start(); err != nil {
			t.Fatal(err)
		}
	}
	if !p.Running() {
		t.Fatal("nem fut start után")
	}
	gen := p.generation
	p.Stop()
	p.Stop()
	if p.Running() {
		t.Fatal("fut stop után")
	}
	if p.isRunning(gen) {
		t.Fatal("régi generation még élőnek látszik")
	}
	// Újraindítható ugyanaz a példány is.
	if err := p.Start(); err != nil {
		t.Fatal(err)
	}
	if !p.Running() {
		t.Fatal("nem fut újra-start után")
	}
	p.Stop()
	_ = os.Remove(filepath.Join(dir, "sent.json"))
	_ = time.Now()
}
