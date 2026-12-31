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

package YnMDb

import (
	"os"
	"testing"
)

func TestSlaveDBCRUDAndDelete(t *testing.T) {
	dir := t.TempDir()
	db, err := OpenSlaveDB(dir, "teszt-bot")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.SaveChannelModes("#YnM-Teszt", "+nt", "", "Markus"); err != nil {
		t.Fatal(err)
	}
	if err := db.TouchActivity("#YnM-Teszt", "Márkus"); err != nil {
		t.Fatal(err)
	}
	if err := db.ReplaceRights([]MultiBotRole{
		{Username: "Markus", BotName: "teszt-bot", Channel: "#YnM-Teszt", Scope: "channel", Role: "owner"},
	}, func(string) int { return 4 }); err != nil {
		t.Fatal(err)
	}
	db.Close()

	info := SlaveDBInfoFor(dir, "teszt-bot")
	if info.Size == 0 || len(info.Channels) != 1 || info.Channels[0].Modes != "+nt" || info.Rights != 1 {
		t.Fatalf("info: %+v", info)
	}
	if err := DeleteSlaveDB(dir, "teszt-bot"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(SlaveDBPath(dir, "teszt-bot")); !os.IsNotExist(err) {
		t.Fatalf("DB fájl megmaradt törlés után: %v", err)
	}
}
