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
	"testing"

	"git.ynm.hu/markus/YnM-Go/YnMConfig"
)

func TestValidateConfigConsoleMandatory(t *testing.T) {
	a := &App{config: &YnMConfig.Config{}}
	if err := a.validateConfig(); err == nil {
		t.Fatal("üres console csatornával a bot nem indulhat, hiba várt")
	}
	a.config.ConsoleChannel = "#YnM"
	if err := a.validateConfig(); err != nil {
		t.Fatalf("#YnM console mellett nem lehet hiba: %v", err)
	}
	a.config.ConsoleChannel = "YnM"
	if err := a.validateConfig(); err == nil {
		t.Fatal("# nélküli console csatorna hibás kell legyen")
	}
}
