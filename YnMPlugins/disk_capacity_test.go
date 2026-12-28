package ynm

import "testing"

func TestDiskCapacityLevel(t *testing.T) {
	cases := []struct {
		pct, free float64
		want      string
	}{
		{79, 183, "ok"},
		{97, 129, "warn"},
		{90, 15, "warn"},
		{98, 100, "crit"},
		{90, 5, "crit"},
	}
	for _, c := range cases {
		if got := diskCapacityLevel(c.pct, c.free, 95, 98, 20, 10); got != c.want {
			t.Errorf("pct=%v free=%v got %s want %s", c.pct, c.free, got, c.want)
		}
	}
}

func TestEveningWindow(t *testing.T) {
	if !inEveningWindow(18, 18, 20) || !inEveningWindow(19, 18, 20) || inEveningWindow(20, 18, 20) || inEveningWindow(17, 18, 20) {
		t.Fatal("evening window hibás")
	}
}

func TestDownloadDirOnMount(t *testing.T) {
	if !downloadDirOnMount("/media/F8/f", "/media/F8") || downloadDirOnMount("/media/F80/f", "/media/F8") {
		t.Fatal("downloadDir mount egyezés hibás")
	}
}
