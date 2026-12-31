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
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"git.ynm.hu/markus/YnM-Go/YnMConfig"
)

func TestTransmissionFetchJSON(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "torrents.json")
	err := os.WriteFile(file, []byte(`[
		{"hash":"ABC123","name":"Harry Potter teszt","size":2147483648,"done":false},
		{"hash":"def456","name":"Kesz film","size":1024,"done":true}
	]`), 0644)
	if err != nil {
		t.Fatal(err)
	}
	cfg := &YnMConfig.Config{}
	cfg.Transmission.JSONFile = file
	p := NewTransmissionPlugin(nil, cfg)
	list, err := p.fetchJSON()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || list[0].Hash != "abc123" || list[0].Done || !list[1].Done {
		t.Fatalf("váratlan lista: %+v", list)
	}
	if got := transmissionSizeSuffix(list[0].Size); got != " (2.00 GB)" {
		t.Fatalf("méret formátum: %q", got)
	}
}

func TestBencodeParse(t *testing.T) {
	v, _, err := bencodeParse([]byte("d4:name9:Tesztfilm6:lengthi12345ee"), 0)
	if err != nil {
		t.Fatal(err)
	}
	m := v.(map[string]interface{})
	if m["name"] != "Tesztfilm" || m["length"] != int64(12345) {
		t.Fatalf("váratlan bencode: %+v", m)
	}
}

func TestTransmissionDedupeAcrossDisappearAndRecheck(t *testing.T) {
	cfg := &YnMConfig.Config{}
	cfg.Transmission.StateFile = filepath.Join(t.TempDir(), "seen.json")
	p := NewTransmissionPlugin(nil, cfg)
	now := time.Unix(1000, 0)
	torrent := transmissionTorrent{Hash: "ABC", Name: "Sense.and.Sensibility.2026.1080p.HDLight.x264.HuN-MaTeK", Size: 2787682115}
	if msgs := p.processTorrents([]transmissionTorrent{torrent}, false, true, now); len(msgs) != 1 {
		t.Fatalf("indulás üzenet: %v", msgs)
	}
	p.saveState()
	// Restart: új plugin ugyanabból az állapotfájlból.
	p2 := NewTransmissionPlugin(nil, cfg)
	if !p2.loadState() {
		t.Fatal("állapot nem töltődött be")
	}
	if msgs := p2.processTorrents([]transmissionTorrent{torrent}, true, true, now); len(msgs) != 0 {
		t.Fatalf("restart után ismétlés: %v", msgs)
	}
	// Eltűnik, majd visszatér: továbbra sincs ismétlés.
	_ = p2.processTorrents(nil, false, true, now)
	if msgs := p2.processTorrents([]transmissionTorrent{torrent}, false, true, now); len(msgs) != 0 {
		t.Fatalf("visszatérés után ismétlés: %v", msgs)
	}
	torrent.Done = true
	if msgs := p2.processTorrents([]transmissionTorrent{torrent}, false, true, now); len(msgs) != 1 {
		t.Fatalf("kész üzenet: %v", msgs)
	}
	// Új ellenőrzéskor átmenetileg nem kész, majd újra kész.
	torrent.Done = false
	_ = p2.processTorrents([]transmissionTorrent{torrent}, false, true, now)
	torrent.Done = true
	if msgs := p2.processTorrents([]transmissionTorrent{torrent}, false, true, now); len(msgs) != 0 {
		t.Fatalf("recheck után kész ismétlés: %v", msgs)
	}
}

func TestTransmissionUpgradeClassification(t *testing.T) {
	cfg := &YnMConfig.Config{}
	p := NewTransmissionPlugin(nil, cfg)
	now := time.Unix(2000, 0)
	old := transmissionTorrent{Hash: "old", Name: "Sense.and.Sensibility.2026.MA.WEBRip.x264.HUN-FULCRUM", Size: 3064313749, Done: true}
	if msgs := p.processTorrents([]transmissionTorrent{old}, true, false, now); len(msgs) != 0 {
		t.Fatalf("alapállapot üzenet: %v", msgs)
	}
	upgrade := transmissionTorrent{Hash: "new", Name: "Sense.and.Sensibility.2026.1080p.HDLight.x264.HuN-MaTeK", Size: 2787682115}
	msgs := p.processTorrents([]transmissionTorrent{old, upgrade}, false, true, now)
	if len(msgs) != 1 || !strings.Contains(msgs[0], "Minőségcsere letöltése elindult") {
		t.Fatalf("upgrade indulás: %v", msgs)
	}
	upgrade.Done = true
	msgs = p.processTorrents([]transmissionTorrent{upgrade}, false, true, now)
	if len(msgs) != 1 || !strings.Contains(msgs[0], "Minőségcsere kész") {
		t.Fatalf("upgrade kész: %v", msgs)
	}
	if got := transmissionMovieKey(old.Name); got != "sense and sensibility 2026" {
		t.Fatalf("movie key: %q", got)
	}
}

func TestTransmissionLegacyStateMigration(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "seen.json")
	legacy := `{"torrents":{"FDA81A0FACC2F97CFF3BF51600D5864CBE66A8F2":{"name":"Sense.and.Sensibility.2026.1080p.HDLight.x264.HuN-MaTeK","size":2787682115,"done":true}}}`
	if err := os.WriteFile(file, []byte(legacy), 0600); err != nil {
		t.Fatal(err)
	}
	cfg := &YnMConfig.Config{}
	cfg.Transmission.StateFile = file
	p := NewTransmissionPlugin(nil, cfg)
	if !p.loadState() {
		t.Fatal("legacy állapot nem töltődött be")
	}
	torrent := transmissionTorrent{Hash: "fda81a0facc2f97cff3bf51600d5864cbe66a8f2", Name: "Sense.and.Sensibility.2026.1080p.HDLight.x264.HuN-MaTeK", Size: 2787682115, Done: true}
	if msgs := p.processTorrents([]transmissionTorrent{torrent}, true, true, time.Unix(3000, 0)); len(msgs) != 0 {
		t.Fatalf("legacy Sense ismétlés: %v", msgs)
	}
}
