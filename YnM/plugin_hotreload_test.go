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

package YnM

import (
	"sync/atomic"
	"testing"

	"git.ynm.hu/markus/YnM-Go/YnMConfig"
	"git.ynm.hu/markus/YnM-Go/YnMIrC"
)

type hotTestPlugin struct{ hits *int32 }

func (p *hotTestPlugin) HandleMessage(msg YnMIrC.Message) string {
	atomic.AddInt32(p.hits, 1)
	return "ok"
}
func (p *hotTestPlugin) OnTick() []YnMIrC.Message { return nil }

func TestPluginHotReloadToggleNoDuplicate(t *testing.T) {
	pm := NewPluginManager(nil)
	pm.cfg = &YnMConfig.Config{}
	var starts, stops, hits int32
	pm.registerHot("enable_testhot", false, func() (*hotInstance, error) {
		pl := &hotTestPlugin{hits: &hits}
		return &hotInstance{
			plugins: []Plugin{pl},
			start:   func() error { atomic.AddInt32(&starts, 1); return nil },
			stop:    func() { atomic.AddInt32(&stops, 1) },
		}, nil
	})
	if got := pm.manager.HandleMessage(YnMIrC.Message{Text: "x"}); got != "" {
		t.Fatalf("kikapcsolt plugin válaszolt: %q", got)
	}
	for i := 0; i < 2; i++ {
		applied, err := pm.ApplyPluginToggle("enable_testhot", true)
		if err != nil || !applied {
			t.Fatalf("bekapcsolás: applied=%v err=%v", applied, err)
		}
	}
	if starts != 1 {
		t.Fatalf("duplikált start: %d", starts)
	}
	if got := pm.manager.HandleMessage(YnMIrC.Message{Text: "x"}); got != "ok" || hits != 1 {
		t.Fatalf("bekapcsolt plugin nem válaszol egyszer: %q hits=%d", got, hits)
	}
	for i := 0; i < 2; i++ {
		applied, err := pm.ApplyPluginToggle("enable_testhot", false)
		if err != nil || !applied {
			t.Fatalf("kikapcsolás: applied=%v err=%v", applied, err)
		}
	}
	if stops != 1 {
		t.Fatalf("duplikált stop: %d", stops)
	}
	if got := pm.manager.HandleMessage(YnMIrC.Message{Text: "x"}); got != "" {
		t.Fatalf("kikapcsolás után válaszolt: %q", got)
	}
	// Újra be: friss példány, összesen 2 start / 1 stop.
	if _, err := pm.ApplyPluginToggle("enable_testhot", true); err != nil {
		t.Fatal(err)
	}
	if starts != 2 {
		t.Fatalf("újra-bekapcsolás start=%d", starts)
	}
	hot, running := pm.PluginHotStatus("enable_testhot")
	if !hot || !running {
		t.Fatalf("status hot=%v running=%v", hot, running)
	}
	pm.stopAllHot()
	if stops != 2 {
		t.Fatalf("shutdown stop=%d", stops)
	}
}

func TestPluginHotReloadRestartRequiredHonest(t *testing.T) {
	pm := NewPluginManager(nil)
	applied, err := pm.ApplyPluginToggle("enable_whatsapp", false)
	if err != nil || applied {
		t.Fatalf("whatsapp applied=%v err=%v, restart-required kell", applied, err)
	}
}

func TestGlobalPluginEnabledAliasesAndOwnerGateData(t *testing.T) {
	pm := NewPluginManager(nil)
	pm.cfg = &YnMConfig.Config{}
	pm.cfg.Plugins.EnableVicc = true
	pm.cfg.Plugins.EnableJoke = false
	if pm.globalPluginEnabled("enable_vicc") {
		t.Fatal("vicc joke=false mellett nem futhat")
	}
	pm.cfg.Plugins.EnableJoke = true
	if !pm.globalPluginEnabled("enable_joke") {
		t.Fatal("vicc+joke bekapcsolva futnia kell")
	}
	pm.cfg.Plugins.EnableYouTube = false
	if pm.globalPluginEnabled("enable_youtube") {
		t.Fatal("youtube alias gate hibás")
	}
	pm.cfg.Plugins.EnableOnthisDay = false
	if pm.globalPluginEnabled("enable_onthisday") {
		t.Fatal("onthisday alias gate hibás")
	}
}
