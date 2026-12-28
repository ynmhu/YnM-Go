package ynm

import (
	"os"
	"path/filepath"
	"testing"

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
