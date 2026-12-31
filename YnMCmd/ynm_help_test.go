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

package YnMCmd

import (
	"strings"
	"testing"
)

func TestHelpLevels(t *testing.T) {
	user := strings.Join(buildHelpLines(0, "!"), "\n")
	if strings.Contains(user, "!restart") || strings.Contains(user, "!nmap") || strings.Contains(user, "!film") {
		t.Fatalf("user help leaks higher commands: %s", user)
	}
	if strings.Contains(user, "!kell") || !strings.Contains(user, "!help") || !strings.Contains(user, "login") {
		t.Fatalf("user help missing basic commands: %s", user)
	}
	owner := strings.Join(buildHelpLines(4, "!"), "\n")
	for _, cmd := range []string{"!restart", "!nmap", "!film", "!keresek", "!jogvedelem", "!kell"} {
		if !strings.Contains(owner, cmd) {
			t.Fatalf("owner help missing %s: %s", cmd, owner)
		}
	}
}

func TestHelpDescTranslations(t *testing.T) {
	_, info, found := lookupCommand("kell")
	if !found {
		t.Fatal("kell missing")
	}
	if got := commandDesc("en", "!kell", info); got == info.Desc || got == "" {
		t.Fatalf("en desc not translated: %s", got)
	}
	if got := commandDesc("ro", "!kell", info); got == info.Desc || got == "" {
		t.Fatalf("ro desc not translated: %s", got)
	}
	if got := commandDesc("hu", "!kell", info); got != info.Desc {
		t.Fatalf("hu desc changed: %s", got)
	}
	en := buildHelpLinesLang(0, "!", "en")
	if len(en) == 0 || en[0] == "" {
		t.Fatal("en help empty")
	}
}

func TestHelpLookupAlias(t *testing.T) {
	cmd, info, found := lookupCommand("nslookup")
	if !found || cmd != "!dns" || info.MinLevel != 4 {
		t.Fatalf("alias lookup failed: %s %+v %v", cmd, info, found)
	}
	if _, _, found := lookupCommand("torrent"); found {
		t.Fatalf("disabled huntorrent command must not be in help")
	}
	if _, _, found := lookupCommand("bot"); found {
		t.Fatalf("disabled botmanager command must not be in help")
	}
}

func TestHelpMsgOwnerOnly(t *testing.T) {
	if lvl, known := CommandMinLevel("msg"); !known || lvl != 4 {
		t.Fatalf("msg level = %d known=%v, want owner 4", lvl, known)
	}
	owner := strings.Join(buildHelpLines(4, "!"), "\n")
	if !strings.Contains(owner, "!msg") {
		t.Fatal("owner help missing !msg")
	}
	admin := strings.Join(buildHelpLines(3, "!"), "\n")
	if strings.Contains(admin, "!msg") {
		t.Fatal("admin help must not list owner-only !msg")
	}
}

func TestHelpWebHelpQueueClose(t *testing.T) {
	// Web Help !queue/!close: admin/owner jog (3), owner helpben benne.
	for _, name := range []string{"queue", "close"} {
		if lvl, known := CommandMinLevel(name); !known || lvl != 3 {
			t.Fatalf("%s level = %d known=%v, want admin 3", name, lvl, known)
		}
	}
	owner := strings.Join(buildHelpLines(4, "!"), "\n")
	if !strings.Contains(owner, "!queue") || !strings.Contains(owner, "!close") {
		t.Fatalf("owner help missing !queue/!close: %s", owner)
	}
	// Élő (scoped) help: admin látja, VIP és sima user nem.
	effMin := func(cmd string, def int) int { return def }
	admin := strings.Join(buildHelpLinesScoped(3, "!", "hu", nil, effMin), "\n")
	if !strings.Contains(admin, "!queue") || !strings.Contains(admin, "!close") {
		t.Fatalf("admin help missing !queue/!close: %s", admin)
	}
	for _, lvl := range []int{0, 1} {
		lines := strings.Join(buildHelpLinesScoped(lvl, "!", "hu", nil, effMin), "\n")
		if strings.Contains(lines, "!queue") || strings.Contains(lines, "!close") {
			t.Fatalf("level %d help leaks !queue/!close: %s", lvl, lines)
		}
	}
	// Részletes súgó fordításai HU/RO/EN/RU/DE.
	for _, name := range []string{"queue", "close"} {
		cmd, info, found := lookupCommand(name)
		if !found {
			t.Fatalf("%s missing", name)
		}
		for _, lang := range []string{"en", "ro", "ru", "de"} {
			if got := commandDesc(lang, cmd, info); got == info.Desc || got == "" || got == cmd {
				t.Fatalf("%s %s desc not translated: %s", name, lang, got)
			}
		}
	}
	if _, info, _ := lookupCommand("queue"); !strings.Contains(info.Desc, "!web list") {
		t.Fatalf("queue desc must mention !web list alias: %s", info.Desc)
	}
}
