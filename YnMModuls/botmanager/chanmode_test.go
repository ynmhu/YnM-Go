package botmanager

import "testing"

func TestParseChanMode(t *testing.T) {
	cases := []struct {
		msg, cur, target, modes, params string
		ok                              bool
	}{
		{"!mode +nt", "#YnM", "#YnM", "+nt", "", true},
		{"!mode -i", "#YnM", "#YnM", "-i", "", true},
		{"!mode #teszt +k kulcs", "#YnM", "#teszt", "+k", "kulcs", true},
		{"!mode +l 50", "#YnM", "#YnM", "+l", "50", true},
		{"!mode +b *!*@rossz.host", "#YnM", "#YnM", "+b", "*!*@rossz.host", true},
		{"!mode", "#YnM", "", "", "", false},
		{"!mode nt", "#YnM", "", "", "", false},
		{"!mode +nt", "", "", "", "", false},
	}
	for _, c := range cases {
		target, modes, params, ok := parseChanMode(c.msg, c.cur)
		if ok != c.ok || target != c.target || modes != c.modes || params != c.params {
			t.Errorf("%q: got %q %q %q %v", c.msg, target, modes, params, ok)
		}
	}
	if commandMinLevel["mode"] != 3 {
		t.Fatal("mode min level admin (3) kell legyen")
	}
}
