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

package supporthelp

import (
	"strings"
	"testing"
	"time"
)

func TestSupportRoomAndFlood(t *testing.T) {
	for _, ch := range []string{"#YnM-Go", "#ynm-go", "#Help", "#HELP"} {
		if !IsSupportRoom(ch) {
			t.Fatalf("%s must be a support room", ch)
		}
	}
	for _, ch := range []string{"#Magyar", "#YnM", "#HelpMe", ""} {
		if IsSupportRoom(ch) {
			t.Fatalf("%s must not be a support room", ch)
		}
	}
	loc, _ := time.LoadLocation("Europe/Bucharest")
	if !strings.Contains(WaitTextAt("Jozsi", time.Date(2026, 12, 31, 18, 0, 0, 0, loc)), "1-5") {
		t.Fatal("wait text must say 1-5 minutes")
	}
	now := time.Now()
	if !Allow("srv|#help|a", "srv|#help", now) {
		t.Fatal("first request must alert")
	}
	if Allow("srv|#help|a", "srv|#help", now.Add(time.Minute)) {
		t.Fatal("same user repeat within cooldown must not alert")
	}
	if !Allow("srv|#help|b", "srv|#help", now.Add(time.Minute)) {
		t.Fatal("another user must alert")
	}
	if !Allow("srv|#help|a", "srv|#help", now.Add(6*time.Minute)) {
		t.Fatal("after cooldown the same user may alert again")
	}
}

func TestWaitTextEnglishWindow(t *testing.T) {
	loc, _ := time.LoadLocation("Europe/Bucharest")
	evening := WaitTextAt("Jozsi", time.Date(2026, 12, 31, 18, 0, 0, 0, loc))
	want := "Jozsi: Owner was called, please wait 1-5 minutes. If he doesn't appear or you don't have time, leave a message: !sms owner your@email.com I want to talk with you"
	if evening != want {
		t.Fatalf("evening text:\n%s\nwant:\n%s", evening, want)
	}
	night := WaitTextAt("Jozsi", time.Date(2026, 12, 31, 23, 0, 0, 0, loc))
	if !strings.Contains(night, "resting") || !strings.Contains(night, "!sms owner") {
		t.Fatalf("night text wrong: %s", night)
	}
}

func TestParseOwnerSMSAndFlood(t *testing.T) {
	email, msg, ok, valid := ParseOwnerSMS("!sms owner akarki@mail.com I want to talk with you")
	if !ok || !valid || email != "akarki@mail.com" || msg != "I want to talk with you" {
		t.Fatalf("parse: %q %q %v %v", email, msg, ok, valid)
	}
	if _, _, ok, _ := ParseOwnerSMS("!sms Lajos szia"); ok {
		t.Fatal("ordinary sms must not be owner sms")
	}
	if _, _, ok, valid := ParseOwnerSMS("!sms owner notanemail hello there"); !ok || valid {
		t.Fatal("bad email must be invalid")
	}
	now := time.Now()
	if !AllowSMS("s|#help|a", "s|#help", now) || AllowSMS("s|#help|a", "s|#help", now.Add(time.Minute)) {
		t.Fatal("sms flood guard broken")
	}
}
