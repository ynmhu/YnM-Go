package YnMIrC

import (
	"testing"
	"time"
)

func TestRejoinHold(t *testing.T) {
	c := &Client{}
	if c.rejoinHeld("#YnM-Go") {
		t.Fatal("no hold initially")
	}
	c.HoldRejoin("#YnM-Go", time.Minute)
	if !c.rejoinHeld("#ynm-go") {
		t.Fatal("hold must apply case-insensitively during cycle wait")
	}
	c.HoldRejoin("#YnM-Go", -time.Second)
	if c.rejoinHeld("#YnM-Go") {
		t.Fatal("expired hold must not block console rejoin")
	}
}
