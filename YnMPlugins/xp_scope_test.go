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

import (
	"testing"

	"git.ynm.hu/markus/YnM-Go/YnMIrC"
)

func TestXPScopeKeySeparatesServers(t *testing.T) {
	a := xpScopeKey("irc.ynm.hu", "#Magyar")
	b := xpScopeKey("ruschat.net", "#Magyar")
	if a == b {
		t.Fatalf("same channel on different servers must differ: %q", a)
	}
	if a != "irc.ynm.hu|#magyar" {
		t.Fatalf("unexpected key %q", a)
	}
	srv, ch := xpParseScopeKey(b)
	if srv != "ruschat.net" || ch != "#magyar" {
		t.Fatalf("parse = %q %q", srv, ch)
	}
}

func TestXPLegacyMigration(t *testing.T) {
	if got := xpLegacyScopeKey("#magyar"); got != "irc.ynm.hu|#magyar" {
		t.Fatalf("legacy magyar = %q", got)
	}
	if got := xpLegacyScopeKey("#ynm-go"); got != "ruschat.net|#ynm-go" {
		t.Fatalf("legacy ynm-go = %q", got)
	}
	if got := xpLegacyScopeKey("ruschat.net|#ynm-go"); got != "ruschat.net|#ynm-go" {
		t.Fatalf("scoped stays = %q", got)
	}
}

func TestXPStatsScopedURL(t *testing.T) {
	msg := YnMIrC.Message{Network: "ruschat.net", Channel: "#YnM-Go"}
	key, url := xpMsgScope(msg, "#YnM-Go")
	if key != "ruschat.net|#ynm-go" {
		t.Fatalf("key %q", key)
	}
	want := "https://ynm-go.ynm.hu/stats?server=ruschat.net&channel=%23YnM-Go"
	if url != want {
		t.Fatalf("url %q want %q", url, want)
	}
	main := YnMIrC.Message{Channel: "#Magyar"}
	_, url = xpMsgScope(main, "#Magyar")
	want = "https://ynm-go.ynm.hu/stats?server=irc.ynm.hu&channel=%23Magyar"
	if url != want {
		t.Fatalf("main url %q want %q", url, want)
	}
}
