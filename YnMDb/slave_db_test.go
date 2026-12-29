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
