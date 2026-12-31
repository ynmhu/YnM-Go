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

package main

import (
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"time"

	"git.ynm.hu/markus/YnM-Go/internal/integrity"
	//	"net/http"
	"git.ynm.hu/markus/YnM-Go/YnM"
	"git.ynm.hu/markus/YnM-Go/YnMAdmin"
	"git.ynm.hu/markus/YnM-Go/YnMConfig"
	_ "git.ynm.hu/markus/YnM-Go/YnMLang"
)

// verifyIntegrity checks the signed manifest before anything else
// starts (Márkus, 2026-12-29). Bot-file mismatch = refuse to start.
// Panel mismatch = warning + status file for the panel dashboard.
// No manifest (dev/fork checkout) = warning only; the live deployment
// enforces presence through the root-owned systemd ExecStartPre check.
func verifyIntegrity() {
	manifestPath := os.Getenv("YNM_INTEGRITY_MANIFEST")
	if manifestPath == "" {
		manifestPath = filepath.Join("data", "integrity-manifest.json")
	}
	pubPath := os.Getenv("YNM_INTEGRITY_PUBKEY")
	if pubPath == "" {
		pubPath = filepath.Join("data", "integrity.pub")
	}
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		log.Printf("⚠️ Integritás: nincs aláírt manifest (%s) — fejlesztői/fork mód, ellenőrzés kihagyva", manifestPath)
		return
	}
	pub, err := integrity.LoadPublicKey(pubPath)
	if err != nil {
		log.Fatalf("⛔ Integritás: publikus kulcs nem olvasható (%s): %v — a bot nem indul", pubPath, err)
	}
	m, err := integrity.ParseAndVerify(data, pub)
	if err != nil {
		log.Fatalf("⛔ Integritás: %v — a bot nem indul. Ha te módosítottál, írd alá újra: doc/INTEGRITY.md", err)
	}
	exe, _ := os.Executable()
	botRoot := "."
	if exe != "" {
		botRoot = filepath.Dir(exe)
	}
	panelRoot := filepath.Join(botRoot, "..", "public_html")
	if _, err := os.Stat(panelRoot); err != nil {
		panelRoot = ""
	}
	roots := map[string]string{"bot": botRoot}
	if panelRoot != "" {
		roots["panel"] = panelRoot
	}
	var panelWarnings []string
	for _, mm := range m.VerifyFiles(roots) {
		if mm.Entry.Kind == "panel" {
			panelWarnings = append(panelWarnings, mm.Entry.Path)
			log.Printf("⚠️ Integritás (panel): %s módosult az aláírás óta (%s)", mm.Entry.Path, mm.Reason)
			continue
		}
		log.Fatalf("⛔ Integritás: %s/%s %s — a bot nem indul. Ha te módosítottál, írd alá újra: doc/INTEGRITY.md",
			mm.Entry.Kind, mm.Entry.Path, mm.Reason)
	}
	status := map[string]interface{}{
		"ok": len(panelWarnings) == 0, "checked_at": time.Now().UTC().Format(time.RFC3339),
		"entries": len(m.Entries), "panel_warnings": panelWarnings,
	}
	if raw, err := json.Marshal(status); err == nil {
		_ = os.MkdirAll("data", 0755)
		_ = os.WriteFile(filepath.Join("data", "integrity-status.json"), raw, 0644)
	}
	log.Printf("✅ Integritás ellenőrizve: %d fájl, aláírás érvényes", len(m.Entries))
}

func main() {
	verifyIntegrity()
	configPath := "YnMConfig/ynm.yaml"

	// Konfiguráció betöltése
	cfg, err := YnMConfig.Load(configPath)
	if err != nil {
		log.Fatalf("Config betöltési hiba: %v", err)
	}

	// ✨ MONITORING PLUGIN INICIALIZÁLÁS ✨
	monitor := owner.NewBotMonitor(configPath)
	monitor.StartBackground()

	//	go func() {
	//    	http.HandleFunc("/tools", YnM.HandleGetTools)
	//   	http.HandleFunc("/tools/get_data", YnM.HandleToolCall)
	//  	log.Println("HTTP Tools server running on :5556")
	//  	log.Fatal(http.ListenAndServe(":5556", nil))
	//	}()

	// Alkalmazás létrehozása
	application := YnM.New(cfg)
	monitor.SetNickProvider(application.CurrentNick)
	monitor.SetPMSender(application.SendPrivate)

	// Graceful shutdown a monitor számára
	defer monitor.Shutdown()

	// Alkalmazás indítása (IRC és többi, beleértve a Discord plugint is)
	if err := application.Run(); err != nil {
		log.Fatalf("Alkalmazás hiba: %v", err)
	}
}
