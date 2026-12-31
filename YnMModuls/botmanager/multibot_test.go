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

package botmanager

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"
)

func TestLegacyAndObjectChannels(t *testing.T) {
	var cfg SlavesConfig
	data := []byte(`
slaves:
  undernet:
    enabled: true
    auto_start: false
    network: Undernet
    server: eu.undernet.org
    port: 6667
    nickname: YnM-Go
    username: YnM
    realname: YnM-Go
    plugins: {media: false, admin: true}
    channels:
      - "#Magyar"
      - name: "#YnM"
        enabled: true
        plugins: {xp: false}
      - name: "#off"
        enabled: false
`)
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		t.Fatal(err)
	}
	bot := cfg.Slaves["undernet"]
	if got := bot.EnabledChannelNames(); len(got) != 2 || got[0] != "#Magyar" {
		t.Fatalf("enabled channels=%v", got)
	}
	bm := &BotManagerPlugin{config: &cfg, slaves: map[string]*ManagedSlave{}}
	if ok, _ := bm.pluginAllowed("undernet", "#Magyar", "!kell film"); ok {
		t.Fatal("media should be disabled for bot")
	}
	if ok, _ := bm.pluginAllowed("undernet", "#Magyar", "!o"); !ok {
		t.Fatal("admin should be allowed")
	}
	if bm.pluginGroupAllowed("undernet", "#YnM", "xp") {
		t.Fatal("xp should be disabled in #YnM")
	}
	if ok, _ := bm.pluginAllowed("undernet", "#Magyar", "!restart"); ok {
		t.Fatal("master-only command must be denied")
	}
}

func TestStoreCRUDPreservesOtherSectionsAndSecrets(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "slaves.yaml")
	initial := "# keep me\nsocket:\n  path: data/ynm-go.sock\nslaves: {}\n"
	if err := os.WriteFile(path, []byte(initial), 0600); err != nil {
		t.Fatal(err)
	}
	bm := &BotManagerPlugin{
		configPath: path,
		config:     &SlavesConfig{Slaves: map[string]SlaveConfig{}},
		slaves:     map[string]*ManagedSlave{},
	}
	cfg := SlaveConfig{
		Enabled: boolPtr(false), Network: "Undernet", Server: "eu.undernet.org", Port: 6667,
		Nickname: "YnM-Go", Username: "YnM", Realname: "YnM-Go", ConsoleChannel: "#YnM",
		Channels:     []ChannelConfig{{Name: "#Magyar", Plugins: map[string]bool{"admin": true}}},
		UndernetUser: "markus", UndernetPass: "secret-value",
	}
	pub, err := bm.upsertBot("undernet", cfg, true)
	if err != nil {
		t.Fatal(err)
	}
	if !pub.HasUndernetPassword {
		t.Fatal("secret presence not reported")
	}
	raw, _ := os.ReadFile(path)
	if !strings.Contains(string(raw), "# keep me") || !strings.Contains(string(raw), "secret-value") {
		t.Fatalf("yaml not preserved:\n%s", raw)
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0600 {
		t.Fatalf("mode=%o", info.Mode().Perm())
	}
	// Update with blank secret keeps it.
	cfg.UndernetPass = ""
	cfg.Nickname = "YnM-Go2"
	if _, err := bm.upsertBot("undernet", cfg, false); err != nil {
		t.Fatal(err)
	}
	if bm.config.Slaves["undernet"].UndernetPass != "secret-value" {
		t.Fatal("blank secret did not preserve existing")
	}
	if err := bm.deleteBot("undernet"); err != nil {
		t.Fatal(err)
	}
	if len(bm.config.Slaves) != 0 {
		t.Fatal("delete failed")
	}
}

func TestScopedSessionIsPerBot(t *testing.T) {
	bm := &BotManagerPlugin{sessions: map[string]*multiBotSession{}}
	bm.setSession("undernet", "Undernet", "Markus", "csibesz", "csibesz!u@host.example")
	if _, ok := bm.getSession("undernet", "other!x@host.example"); !ok {
		t.Fatal("same host on same bot should have session")
	}
	if _, ok := bm.getSession("libera", "csibesz!u@host.example"); ok {
		t.Fatal("session leaked to another bot/network")
	}
}

func TestDenialNoticeOnceThenSilence(t *testing.T) {
	bm := &BotManagerPlugin{}
	// First denial is announced, repeats are not.
	if !bm.markDenialNotice("undernet", "Neved67", "Neved67!o@cloak.example") {
		t.Fatal("first denial should be announced")
	}
	if bm.markDenialNotice("undernet", "Neved67", "Neved67!o@cloak.example") {
		t.Fatal("repeat denial must stay silent")
	}
	// Nick change on the same host does not evade the silence.
	if !bm.denialSilenced("undernet", "MasikNick", "MasikNick!o@cloak.example", "#Magyar", "v") {
		t.Fatal("same host should be silenced for !v")
	}
	// Sima user !help nem ad listát (Márkus, 2026-12-31):
	// #YnM-Go/#Help szobában segítségkérés, máshol csend.
	if !bm.denialSilenced("undernet", "Neved67", "Neved67!o@cloak.example", "#Magyar", "help") {
		t.Fatal("guest help outside support rooms must stay silent")
	}
	if bm.denialSilenced("undernet", "Neved67", "Neved67!o@cloak.example", "#Magyar", "ping") {
		t.Fatal("guest ping must not be denial-silenced")
	}
	// Another host / another bot is unaffected.
	if bm.denialSilenced("undernet", "Valaki", "Valaki!o@masik.example", "#Magyar", "v") {
		t.Fatal("different host must not be silenced")
	}
	if bm.denialSilenced("libera", "Neved67", "Neved67!o@cloak.example", "#Magyar", "v") {
		t.Fatal("silence must not leak to another bot/network")
	}
	// Login (clear) lifts the silence.
	bm.clearDenialNotice("undernet", "Neved67", "Neved67!o@cloak.example")
	if bm.denialSilenced("undernet", "Neved67", "Neved67!o@cloak.example", "#Magyar", "v") {
		t.Fatal("clear should lift silence")
	}
	// After the TTL the user is told once again.
	bm.markDenialNotice("undernet", "Neved67", "Neved67!o@cloak.example")
	bm.denialMu.Lock()
	bm.denialNotices[denialKey("undernet", "Neved67", "Neved67!o@cloak.example")] = time.Now().Add(-denialNoticeTTL - time.Hour)
	bm.denialMu.Unlock()
	if bm.denialSilenced("undernet", "Neved67", "Neved67!o@cloak.example", "#Magyar", "v") {
		t.Fatal("expired silence should lift")
	}
	if !bm.markDenialNotice("undernet", "Neved67", "Neved67!o@cloak.example") {
		t.Fatal("after expiry the denial should be announced once again")
	}
}

func TestValidateSlaveConfigConsoleMandatory(t *testing.T) {
	cfg := SlaveConfig{Server: "irc.example.org", Port: 6667, Nickname: "YnM-Go", Username: "YnM", Realname: "YnM-Go"}
	if err := validateSlaveConfig("teszt", cfg); err == nil {
		t.Fatal("console csatorna nélkül a slave nem menthető")
	}
	cfg.ConsoleChannel = "#YnM"
	if err := validateSlaveConfig("teszt", cfg); err != nil {
		t.Fatalf("#YnM console mellett hiba: %v", err)
	}
}
