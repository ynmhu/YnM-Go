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

package owner

import (
	"testing"
	"time"

	"git.ynm.hu/markus/YnM-Go/YnMIrC"
)

func TestAutoVoiceRoleLevel(t *testing.T) {
	cases := map[string]int{
		"owner": 5, "admin": 4, "operator": 3, "mod": 2, "vip": 1,
		"VIP": 1, " vip ": 1, "user": 0, "": 0, "ismeretlen": 0,
	}
	for role, want := range cases {
		if got := autoVoiceRoleLevel(role); got != want {
			t.Errorf("autoVoiceRoleLevel(%q) = %d, want %d", role, got, want)
		}
	}
}

func TestDecideAutoVoice(t *testing.T) {
	cases := []struct {
		name                                string
		level                               int
		explicit, defVoice, hasVoice, botOp bool
		wantGrant, wantRevoke               bool
	}{
		{"vip join", 1, false, false, false, true, true, false},
		{"owner join", 5, false, false, false, false, true, false},
		{"mod mar voice", 2, false, false, true, true, true, false},
		{"jog nelkul nincs voice", 0, false, false, false, true, false, false},
		{"default voice jog nelkul nem ad", 0, false, true, false, true, false, false},
		{"default voice vipnek jar", 1, false, true, false, true, true, false},
		{"explicit auto_voice jog nelkul is marad", 0, true, false, false, true, true, false},
		{"jog elveve, voice megvan, bot op: -v", 0, false, false, true, true, false, true},
		{"jog elveve, bot nem op: nincs -v", 0, false, false, true, false, false, false},
		{"explicit mellett nincs -v", 0, true, false, true, true, true, false},
	}
	for _, c := range cases {
		grant, revoke := decideAutoVoice(c.level, c.explicit, c.defVoice, c.hasVoice, c.botOp)
		if grant != c.wantGrant || revoke != c.wantRevoke {
			t.Errorf("%s: decideAutoVoice = (%v,%v), want (%v,%v)",
				c.name, grant, revoke, c.wantGrant, c.wantRevoke)
		}
	}
}

func TestRoleDefaultAutomode(t *testing.T) {
	cases := map[string]string{"vip": "+v", "mod": "+h", "operator": "+o", "admin": "+v", "owner": "+v", "user": "off", "": "off"}
	for role, want := range cases {
		if got := roleDefaultAutomode(role); got != want {
			t.Errorf("roleDefaultAutomode(%q)=%s want %s", role, got, want)
		}
	}
}

func TestDecideAutomode(t *testing.T) {
	if got := decideAutomode("vip", "", false, false, false); got != "+v" {
		t.Fatal(got)
	}
	if got := decideAutomode("mod", "", false, false, false); got != "+h" {
		t.Fatal(got)
	}
	if got := decideAutomode("operator", "", false, false, false); got != "+o" {
		t.Fatal(got)
	}
	if got := decideAutomode("admin", "off", true, false, false); got != "off" {
		t.Fatal(got)
	}
	if got := decideAutomode("vip", "+o", false, false, false); got != "+v" {
		t.Fatal(got)
	}
	if got := decideAutomode("user", "+o", true, false, false); got != "off" {
		t.Fatal(got)
	}
	if got := decideAutomode("admin", "+v", false, false, false); got != "+v" {
		t.Fatal(got)
	}
	// Admin/owner default +v, but explicit self-set +o/+h stands.
	if got := decideAutomode("admin", "", false, false, false); got != "+v" {
		t.Fatal(got)
	}
	if got := decideAutomode("owner", "", false, false, false); got != "+v" {
		t.Fatal(got)
	}
	if got := decideAutomode("admin", "+o", false, false, false); got != "+o" {
		t.Fatal(got)
	}
	if got := decideAutomode("owner", "+h", false, false, false); got != "+h" {
		t.Fatal(got)
	}
	if got := decideAutomode("mod", "+o", false, false, false); got != "+h" {
		t.Fatal(got)
	}
}

func TestCanSetAutomode(t *testing.T) {
	if !canSetAutomode(1, 1, true, "off") {
		t.Fatal("vip self off")
	}
	if !canSetAutomode(1, 1, true, "on") {
		t.Fatal("vip self on")
	}
	if canSetAutomode(1, 1, true, "+o") {
		t.Fatal("vip must not grant +o")
	}
	if canSetAutomode(2, 2, false, "off") {
		t.Fatal("equal rank other")
	}
	// Grant ladder: admin->operator/mod/vip, operator->mod/vip,
	// mod->vip, vip->nobody else. Levels: vip1 mod2 operator3 admin4 owner5.
	if !canSetAutomode(4, 3, false, "+o") {
		t.Fatal("admin sets operator +o")
	}
	if !canSetAutomode(4, 2, false, "+h") || !canSetAutomode(4, 1, false, "+v") {
		t.Fatal("admin sets mod/vip")
	}
	if canSetAutomode(4, 4, false, "off") {
		t.Fatal("admin must not change admin")
	}
	if !canSetAutomode(3, 2, false, "+h") || !canSetAutomode(3, 1, false, "+v") {
		t.Fatal("operator sets mod/vip")
	}
	if canSetAutomode(3, 3, false, "off") || canSetAutomode(3, 4, false, "off") {
		t.Fatal("operator must not change operator/admin")
	}
	if !canSetAutomode(2, 1, false, "+v") {
		t.Fatal("mod sets vip +v")
	}
	if canSetAutomode(2, 1, false, "+h") {
		t.Fatal("mod must not give vip +h")
	}
	if canSetAutomode(1, 1, false, "off") {
		t.Fatal("vip sets nobody else")
	}
	if canSetAutomode(2, 4, false, "off") {
		t.Fatal("mod must not change admin")
	}
	if !canSetAutomode(5, 4, false, "off") {
		t.Fatal("owner changes admin")
	}
	// Admin/owner self: anything up to +o.
	if !canSetAutomode(4, 4, true, "+o") || !canSetAutomode(5, 5, true, "+o") {
		t.Fatal("admin/owner self +o")
	}
	if !canSetAutomode(3, 3, true, "+o") || canSetAutomode(2, 2, true, "+o") {
		t.Fatal("operator self +o, mod self not +o")
	}
}

func TestCanSetAutomodeOwnerBypass(t *testing.T) {
	// Owner: any target (incl. owner/rankless), any mode.
	for _, tc := range []struct {
		target int
		mode   string
	}{
		{5, "+o"}, {5, "off"}, {4, "+o"}, {1, "+o"}, {0, "+v"}, {0, "off"}, {2, "on"},
	} {
		if !canSetAutomode(5, tc.target, false, tc.mode) {
			t.Errorf("owner canSetAutomode(target=%d, %q)=false", tc.target, tc.mode)
		}
	}
	if canSetAutomode(5, 1, false, "+x") {
		t.Error("owner invalid mode must fail")
	}
	// Non-owner hierarchy unchanged.
	if canSetAutomode(4, 4, false, "+o") || canSetAutomode(4, 5, false, "off") {
		t.Error("admin must not set admin/owner")
	}
}

func TestAutomodeGrantMissingNeverRevokes(t *testing.T) {
	cases := []struct {
		current, desired string
		want             bool
	}{
		{"o", "+v", false},
		{"o", "off", false},
		{"h", "+v", false},
		{"v", "+v", false},
		{"ov", "+h", false},
		{"", "+v", true},
		{"v", "+o", true},
		{"h", "+o", true},
		{"", "off", false},
		{"", "", false},
	}
	for _, c := range cases {
		if got := automodeGrantMissing(c.current, c.desired); got != c.want {
			t.Errorf("automodeGrantMissing(%q,%q)=%v want %v", c.current, c.desired, got, c.want)
		}
	}
}

// ScheduleAutomodeRescan dedup: ismételt +o/join-op nem stackel
// timert; op nélkül a scan kihagyva (nincs panic, timer ürül).
func TestScheduleAutomodeRescanDedupOpLoss(t *testing.T) {
	old := AutomodeRescanDelay
	AutomodeRescanDelay = 10 * time.Millisecond
	defer func() { AutomodeRescanDelay = old }()

	p := &YnmAdminPlugin{Bot: &YnMIrC.Client{}}
	p.ScheduleAutomodeRescan("#Magyar")
	p.ScheduleAutomodeRescan("#magyar")
	p.rescanMu.Lock()
	timers := len(p.rescanTimers)
	p.rescanMu.Unlock()
	if timers != 1 {
		t.Fatalf("dedup: %d timer, want 1", timers)
	}
	time.Sleep(80 * time.Millisecond)
	p.rescanMu.Lock()
	defer p.rescanMu.Unlock()
	if len(p.rescanTimers) != 0 {
		t.Fatalf("timer nem ürült op-loss után: %v", p.rescanTimers)
	}
}
