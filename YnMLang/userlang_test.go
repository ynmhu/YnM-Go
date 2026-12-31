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

package YnMLang

import "testing"

func TestRussianLang(t *testing.T) {
	if NormalizeLang("RU") != "ru" || DBLangValue("ru") != "Ru" {
		t.Fatal("ru normalize/db value")
	}
	if got := T("ru", MsgLangSet, "Markus"); got == "" || got == string(MsgLangSet) {
		t.Fatalf("ru lang_set missing: %q", got)
	}
	if got := Pick("en", "magyar", "romana", "english", "русский"); got != "english" {
		t.Fatalf("pick en = %q", got)
	}
	if got := Pick("ru", "magyar", "romana", "english", ""); got != "english" {
		t.Fatalf("pick ru fallback must be english, got %q", got)
	}
	if got := Pick("de", "magyar", "romana", "english", "русский", "deutsch"); got != "deutsch" {
		t.Fatalf("pick de = %q", got)
	}
	if got := Pick("de", "magyar", "romana", "english", "русский"); got != "english" {
		t.Fatalf("pick de fallback must be english, got %q", got)
	}
	if NormalizeLang("DE") != "de" || DBLangValue("de") != "De" {
		t.Fatal("de normalize/db value")
	}
	for key := range Messages["En"] {
		if Messages["De"][key] == "" {
			t.Errorf("missing DE translation for %s", key)
		}
	}
	// Every English core key must have a Russian translation.
	for key := range Messages["En"] {
		if Messages["Ru"][key] == "" {
			t.Errorf("missing RU translation for %s", key)
		}
	}
}
