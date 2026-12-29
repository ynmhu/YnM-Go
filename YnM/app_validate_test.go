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
