package YnMIrC

import (
	"testing"

	"git.ynm.hu/markus/YnM-Go/YnMConfig"
)

func gateClient() *Client {
	return &Client{
		config: &YnMConfig.Config{
			NickName:       "docker",
			ConsoleChannel: "#YnM",
			NickServLogin:  true,
		},
		channels: make(map[string]*Channel),
		nick:     "docker",
	}
}

func TestLoginGate(t *testing.T) {
	c := gateClient()
	// Login előtt: csak console engedélyezett, az is csak 001 után.
	if c.joinAllowedLocked("#YnM") {
		t.Fatal("001 előtt console sem mehet")
	}
	c.registered = true
	if !c.joinAllowedLocked("#YnM") {
		t.Fatal("001 után console mehet login előtt is")
	}
	if c.joinAllowedLocked("#Magyar") {
		t.Fatal("login előtt #Magyar nem mehet")
	}
	// Sorba állítás login előtt.
	c.queueOrSendJoin("JOIN #Magyar", "#Magyar")
	c.queueOrSendJoin("JOIN #Magyar", "#Magyar")
	if len(c.pendingJoins) != 1 {
		t.Fatalf("pending dedup: %d", len(c.pendingJoins))
	}
	// Login kész után engedélyezett.
	c.authComplete = true
	if !c.joinAllowedLocked("#Magyar") {
		t.Fatal("login után #Magyar mehet")
	}
}

func TestLoginGateNoAuthAndAutoJoin(t *testing.T) {
	c := gateClient()
	c.config.NickServLogin = false
	c.registered = true
	if !c.joinAllowedLocked("#Magyar") {
		t.Fatal("azonosítás nélkül 001 után mehet")
	}
	c.config.NickServLogin = true
	c.config.AutoJoinWithoutLogin = true
	if !c.joinAllowedLocked("#Magyar") {
		t.Fatal("kifejezett AutoJoinWithoutLogin enged")
	}
}

func TestMarkRegisteredExactNick(t *testing.T) {
	c := gateClient()
	c.markRegistered("Docker")
	if c.GetNick() != "Docker" {
		t.Fatalf("valódi nick: %q", c.GetNick())
	}
	if !c.registered || c.authComplete {
		t.Fatal("001 után registered igen, auth még nem")
	}
}
