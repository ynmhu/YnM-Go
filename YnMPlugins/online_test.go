package ynm

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"git.ynm.hu/markus/YnM-Go/YnMConfig"
)

func TestJoinMessageDetailedVsOnlineOnly(t *testing.T) {
	dir := t.TempDir()
	oldWd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(oldWd)
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(joinReasonFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(joinReasonFile, []byte("teszt javítás"), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg := &YnMConfig.Config{
		JoinMessageChannels:           []string{"#Magyar", "#YnM"},
		JoinMessageDetailedChannels:   []string{"#YnM", "#Admin"},
		JoinMessageOnlineOnlyChannels: []string{"#Magyar"},
	}
	p := &JoinMessagePlugin{cfg: cfg}

	if got := p.messageForChannel("#ynm"); got != joinDecoration+" Javítás volt: teszt javítás" {
		t.Errorf("#YnM részletes üzenet = %q", got)
	}
	if got := p.messageForChannel("#Admin"); !strings.Contains(got, "teszt javítás") {
		t.Errorf("#Admin részletes üzenet = %q", got)
	}
	magyar := p.messageForChannel("#Magyar")
	if !strings.HasPrefix(magyar, joinDecoration+" Online ") || strings.Contains(magyar, "teszt") {
		t.Errorf("#Magyar csak Online+idő kell legyen, kaptam: %q", magyar)
	}
	if got := p.messageForChannel("123456"); strings.Contains(got, "teszt") {
		t.Errorf("nem detailed csatorna részletes indokot kapott: %q", got)
	}

	recipients := cfg.JoinMessageRecipients()
	if len(recipients) != 3 {
		t.Errorf("címzettek = %v, 3 kell (#Magyar #YnM #Admin)", recipients)
	}
}

func TestJoinMessageLegacyNoLists(t *testing.T) {
	cfg := &YnMConfig.Config{JoinMessageChannels: []string{"#Magyar"}}
	if !cfg.IsJoinMessageDetailed("#Magyar") {
		t.Error("listák nélkül a régi viselkedés kell: mindenki részletes")
	}
	cfg.JoinMessageOnlineOnlyChannels = []string{"#Magyar"}
	cfg.JoinMessageDetailedChannels = []string{"#Magyar"}
	if cfg.IsJoinMessageDetailed("#Magyar") {
		t.Error("csak-Online listának erősebbnek kell lennie a detailednél")
	}
}
