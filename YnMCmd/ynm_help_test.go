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
	if !found || cmd != "!dns" || info.MinLevel != 1 {
		t.Fatalf("alias lookup failed: %s %+v %v", cmd, info, found)
	}
	if _, _, found := lookupCommand("torrent"); found {
		t.Fatalf("disabled huntorrent command must not be in help")
	}
	if _, _, found := lookupCommand("bot"); found {
		t.Fatalf("disabled botmanager command must not be in help")
	}
}
