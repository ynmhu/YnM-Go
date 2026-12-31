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
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// Stop többször hívva sem panic-olhat (hot reload / shutdown).
func TestLatestMusicStopIdempotent(t *testing.T) {
	p := &LatestMusicPlugin{stopChan: make(chan struct{})}
	p.Stop()
	p.Stop()
	p.Stop()
}

// saveMusicSeen atomi: tmp nem marad, tartalom visszaolvasható;
// mentési hiba esetén error jön vissza (bejelentés kihagyandó).
func TestSaveMusicSeenAtomicAndError(t *testing.T) {
	old := musicSeenFile
	defer func() { musicSeenFile = old }()
	p := &LatestMusicPlugin{}

	musicSeenFile = filepath.Join(t.TempDir(), "sub", "latest_music_seen.json")
	if err := p.saveMusicSeen(map[string]bool{"Notak/a.mp3": true, "Notak/b.mp3": true}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(musicSeenFile + ".tmp"); !os.IsNotExist(err) {
		t.Fatal("tmp fájl maradt az atomi mentés után")
	}
	data, err := os.ReadFile(musicSeenFile)
	if err != nil {
		t.Fatal(err)
	}
	var list []string
	if err := json.Unmarshal(data, &list); err != nil || len(list) != 2 {
		t.Fatalf("seen tartalom: %v %v", list, err)
	}

	// Cél egy meglévő mappa: rename hibázik, error kell.
	musicSeenFile = t.TempDir()
	if err := p.saveMusicSeen(map[string]bool{"x.mp3": true}); err == nil {
		t.Fatal("mentési hibánál error várható")
	}
}
