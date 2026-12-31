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

package command

import "testing"

func known(cmd string) bool {
	switch cmd {
	case "status", "help", "kell", "lista", "muse":
		return true
	}
	return false
}

func TestNormalize(t *testing.T) {
	names := []string{"YnM-Beta", "YnM-Go"}
	cases := []struct {
		in, want string
		ok       bool
	}{
		{"!status", "!status", true},
		{".status", "!status", true},
		{"-status full", "!status full", true},
		{".kell Teresa 2023", "!kell Teresa 2023", true},
		{"YnM-Go status", "!status", true},
		{"YnM-Go: status", "!status", true},
		{"ynm-beta, .lista tej", "!lista tej", true},
		{"@YnM-Go -help kell", "!help kell", true},
		{"YnM-Go hello there", "YnM-Go hello there", false},
		{".hello there", ".hello there", false},
		{"- just chatting", "- just chatting", false},
		{"normal chat", "normal chat", false},
		{"login Markus secret", "login Markus secret", false},
	}
	for _, tc := range cases {
		got, ok := Normalize(tc.in, names, known)
		if got != tc.want || ok != tc.ok {
			t.Errorf("Normalize(%q) = %q,%v want %q,%v", tc.in, got, ok, tc.want, tc.ok)
		}
	}
}

// Panel plugin levels must not lower the system-info commands below
// VIP, nor the shared-plugin admin siblings below admin.
func TestSystemInfoFloors(t *testing.T) {
	want := map[string]int{
		"checkgit": 4, "diskstatus": 4, "jogvedelem": 4,
		"status": 4, "ynmstatus": 4, "kapu": 1, "vicc": 1, "horoszkop": 1, "ido": 1, "emlekezteto": 1,
		"mp3scan": 4, "mp3info": 4, "mp3test": 4, "mp3debug": 4, "testacoustid": 4,
	}
	for cmd, lvl := range want {
		if got := FloorFor(cmd); got != lvl {
			t.Errorf("FloorFor(%q) = %d want %d", cmd, got, lvl)
		}
	}
}
