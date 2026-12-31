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

package ynm

import "testing"

func TestGuestbookDedupeKey(t *testing.T) {
	if k := guestbookDedupeKey(map[string]interface{}{"EventID": "guestbook:151"}, "x"); k != "event:guestbook:151" {
		t.Fatalf("EventID kulcs: %s", k)
	}
	if k := guestbookDedupeKey(map[string]interface{}{"MessageID": float64(151)}, "x"); k != "guestbook:151" {
		t.Fatalf("MessageID kulcs: %s", k)
	}
	a := guestbookDedupeKey(map[string]interface{}{}, "ugyanaz")
	b := guestbookDedupeKey(map[string]interface{}{}, "ugyanaz")
	if a != b {
		t.Fatalf("hash kulcs nem stabil: %s vs %s", a, b)
	}
}

func TestGuestbookSuppressedTestMessage(t *testing.T) {
	msg := "@Zsolt 📖 YnM-teszt írt a vendégkönyvbe: „Biztonsagi teszt: guestbook webhook token OK” https://legszebbnotak.hu/v/"
	key := guestbookDedupeKey(map[string]interface{}{}, msg)
	if claimGuestbookNotification(key) {
		t.Fatalf("régi tesztüzenet nem lehet újra értesítés: %s", key)
	}
}
