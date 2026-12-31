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
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"git.ynm.hu/markus/YnM-Go/YnMAdmin"
	"git.ynm.hu/markus/YnM-Go/YnMDb"
	"git.ynm.hu/markus/YnM-Go/YnMIrC"
)

var apiCodeRe = regexp.MustCompile(`!apitoken ([A-Z2-9]{8})`)

func apiTestPlugin(rotated *int) *ControlPlugin {
	p := &ControlPlugin{apiToken: newDieConfirmer()}
	p.apiRotate = func() (string, bool, error) {
		*rotated++
		return "test-token-value-0123456789abcdef", true, nil
	}
	p.apiReload = func() error { return nil }
	return p
}

func TestAPITokenPrivateConfirmFlow(t *testing.T) {
	rotated := 0
	p := apiTestPlugin(&rotated)
	chanMsg := YnMIrC.Message{Nick: "ML", Channel: "#YnM", Text: "!apitoken", Account: "Markus"}
	reply := p.handleAPIToken(chanMsg, "Markus", "*!*@markus.ynm.hu", "")
	m := apiCodeRe.FindStringSubmatch(reply)
	if m == nil {
		t.Fatalf("no code in reply: %q", reply)
	}
	if strings.Contains(reply, "test-token-value") {
		t.Fatal("token must not be issued on !apitoken alone")
	}
	code := m[1]
	// Wrong code privately: no rotation.
	priv := YnMIrC.Message{Nick: "ML", Channel: "YnM-Beta", Account: "Markus"}
	p.handleAPIToken(priv, "Markus", "*!*@markus.ynm.hu", "WRONGCOD")
	if rotated != 0 {
		t.Fatal("wrong code must not rotate")
	}
	// Correct code privately: token issued once.
	reply = p.handleAPIToken(priv, "Markus", "*!*@markus.ynm.hu", code)
	if !strings.Contains(reply, "test-token-value") || rotated != 1 {
		t.Fatalf("expected token once, rotated=%d reply=%q", rotated, reply)
	}
	reply = p.handleAPIToken(priv, "Markus", "*!*@markus.ynm.hu", code)
	if strings.Contains(reply, "test-token-value") || rotated != 1 {
		t.Fatal("code must be single-use")
	}
}

func TestAPITokenCodeInChannelBurns(t *testing.T) {
	rotated := 0
	p := apiTestPlugin(&rotated)
	reply := p.handleAPIToken(YnMIrC.Message{Nick: "ML", Channel: "#YnM", Account: "Markus"}, "Markus", "*!*@markus.ynm.hu", "")
	code := apiCodeRe.FindStringSubmatch(reply)[1]
	chanReply := p.handleAPIToken(YnMIrC.Message{Nick: "ML", Channel: "#YnM", Account: "Markus"}, "Markus", "*!*@markus.ynm.hu", code)
	if strings.Contains(chanReply, "test-token-value") {
		t.Fatal("token must never go to a channel")
	}
	privReply := p.handleAPIToken(YnMIrC.Message{Nick: "ML", Channel: "YnM-Beta", Account: "Markus"}, "Markus", "*!*@markus.ynm.hu", code)
	if strings.Contains(privReply, "test-token-value") || rotated != 0 {
		t.Fatal("channel-typed code must be burned")
	}
}

func TestAPITokenNonOwnerRejected(t *testing.T) {
	// Temp cwd so NewAdminDB creates a throwaway data/ynm.db.
	orig, _ := os.Getwd()
	if err := os.Chdir(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(orig)
	db, err := YnMDb.NewAdminDB()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	p := &ControlPlugin{
		bot:         &YnMIrC.Client{},
		adminPlugin: &owner.YnmAdminPlugin{Db: db},
		apiToken:    newDieConfirmer(),
	}
	for _, text := range []string{"!apitoken", "!api status", "!api on"} {
		reply := p.HandleMessage(YnMIrC.Message{Nick: "Valaki", Sender: "Valaki!u@host", Channel: "#YnM", Text: text})
		if !strings.Contains(reply, "owner") {
			t.Fatalf("%s: expected owner rejection, got %q", text, reply)
		}
	}
}

func TestAPICommandOnOffWithTempConfig(t *testing.T) {
	dir := t.TempDir()
	mainCfg := filepath.Join(dir, "ynm.yaml")
	apiCfg := filepath.Join(dir, "ynm-api.yaml")
	if err := os.WriteFile(mainCfg, []byte("Plugins:\n    enable_ynmapi: false\n    enable_control: true\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(apiCfg, []byte("ynm:\n    port: 4466\n    master_token: oldtoken\n"), 0600); err != nil {
		t.Fatal(err)
	}
	oldMain, oldAPI := apiMainConfigPath, apiTokenConfigPath
	apiMainConfigPath, apiTokenConfigPath = mainCfg, apiCfg
	defer func() { apiMainConfigPath, apiTokenConfigPath = oldMain, oldAPI }()

	started, stopped := 0, 0
	running := false
	p := &ControlPlugin{}
	p.SetAPICallbacks(
		func() error { return nil },
		func() error { started++; running = true; return nil },
		func() error { stopped++; running = false; return nil },
		func() bool { return running },
	)
	msg := YnMIrC.Message{Nick: "ML", Channel: "YnM-Beta", Account: "Markus"}
	if reply := p.handleAPICommand(msg, "Markus", "status"); !strings.Contains(reply, "off") {
		t.Fatalf("status off expected: %q", reply)
	}
	if reply := p.handleAPICommand(msg, "Markus", "on"); !strings.Contains(reply, "without restart") || started != 1 {
		t.Fatalf("api on should start without restart: %q started=%d", reply, started)
	}
	if enabled, _ := apiEnabledInConfig(); !enabled {
		t.Fatal("config must show api enabled")
	}
	if reply := p.handleAPICommand(msg, "Markus", "off"); stopped != 1 {
		t.Fatalf("api off should stop server: %q stopped=%d", reply, stopped)
	}
	if enabled, _ := apiEnabledInConfig(); enabled {
		t.Fatal("config must show api disabled")
	}
}

func TestRotateAPITokenTempFiles(t *testing.T) {
	dir := t.TempDir()
	apiCfg := filepath.Join(dir, "ynm-api.yaml")
	secrets := filepath.Join(dir, "panel-secrets.php")
	if err := os.WriteFile(apiCfg, []byte("ynm:\n    port: 4466\n    master_token: oldtokenvalue\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(secrets, []byte("<?php\ndefine('YNM_PANEL_SERVICE_TOKEN', 'oldtokenvalue');\n"), 0640); err != nil {
		t.Fatal(err)
	}
	oldAPI, oldSecrets := apiTokenConfigPath, apiPanelSecretsPath
	apiTokenConfigPath, apiPanelSecretsPath = apiCfg, secrets
	defer func() { apiTokenConfigPath, apiPanelSecretsPath = oldAPI, oldSecrets }()

	token, synced, err := rotateAPIToken()
	if err != nil || !synced || len(token) != 64 {
		t.Fatalf("rotate: token len=%d synced=%v err=%v", len(token), synced, err)
	}
	raw, _ := os.ReadFile(apiCfg)
	if !strings.Contains(string(raw), "master_token: "+token) {
		t.Fatal("new token not in api config")
	}
	raw, _ = os.ReadFile(secrets)
	if !strings.Contains(string(raw), "'"+token+"'") {
		t.Fatal("new token not synced to panel secrets")
	}
	if info, _ := os.Stat(apiCfg); info.Mode().Perm() != 0600 {
		t.Fatalf("api config mode changed: %v", info.Mode().Perm())
	}
}
