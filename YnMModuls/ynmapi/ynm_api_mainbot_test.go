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

package ynmapi

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const mainBotTestYAML = `Plugins:
  enable_help: true
Server: "192.168.0.154" # IRC szerver
Port: "6667"
TLSPort: "6697"
TLS: true
TLSServerName: "irc.ynm.hu"
NickName: "YnM-Beta"
UserName: "YnM-Beta"
RealName: "https://YnM-Go.YnM.Hu"
Console: "#YnM"
ConsoleKey: "secret-console"
SASL: true
SASLUser: "YnM-Beta"
SASLPass: "secret-sasl"
NickServLogin: true
NickservPass: "secret-ns"
default_language: "hu"
WebURL: "https://ynm-go.ynm.hu"
`

func TestMainBotParseAndViewMasksSecrets(t *testing.T) {
	values := parseTopLevelYAML(mainBotTestYAML)
	if values["NickName"] != "YnM-Beta" || values["Server"] != "192.168.0.154" || values["Console"] != "#YnM" {
		t.Fatalf("parse: %+v", values)
	}
	view := mainBotView(values)
	if view["tls"] != true || view["sasl_pass_set"] != true || view["console_key_set"] != true {
		t.Fatalf("view: %+v", view)
	}
	for k := range view {
		if strings.Contains(k, "pass") && !strings.HasSuffix(k, "_set") {
			t.Fatalf("secret leaked in view key %s", k)
		}
	}
}

func TestMainBotValidateRequiredAndFormats(t *testing.T) {
	current := parseTopLevelYAML(mainBotTestYAML)
	bad := []map[string]interface{}{
		{"nick": ""},
		{"nick": "1rossz nick"},
		{"username": ""},
		{"realname": ""},
		{"server": ""},
		{"server": "rossz szerver"},
		{"port": "0"},
		{"port": "70000"},
		{"tls_port": "abc"},
		{"console": ""},
		{"console": "YnM"},
		{"language": "de"},
		{"web_url": "ynm-go.ynm.hu"},
	}
	for i, in := range bad {
		if _, err := validateMainBotSettings(in, current); err == nil {
			t.Fatalf("case %d should fail: %+v", i, in)
		}
	}
	good := map[string]interface{}{
		"nick": "YnM-Teszt", "username": "YnM", "realname": "YnM Bot",
		"server": "irc.ynm.hu", "port": "6667", "tls_port": "6697",
		"tls": false, "console": "#YnM-Teszt", "language": "EN",
	}
	upd, err := validateMainBotSettings(good, current)
	if err != nil {
		t.Fatal(err)
	}
	if upd["TLS"] != "false" || upd["default_language"] != "en" || upd["Console"] != "#YnM-Teszt" {
		t.Fatalf("updates: %+v", upd)
	}
	// üres secret = változatlan
	upd2, err := validateMainBotSettings(map[string]interface{}{"sasl_pass": ""}, current)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := upd2["SASLPass"]; ok {
		t.Fatal("empty secret must not update")
	}
}

func TestMainBotSavePreservesRestAndMode(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "ynm.yaml")
	if err := os.WriteFile(path, []byte(mainBotTestYAML), 0600); err != nil {
		t.Fatal(err)
	}
	values, err := saveMainBotConfig(path, map[string]string{
		"NickName": "YnM-Teszt", "TLS": "false", "Console": "#YnM-Teszt",
	})
	if err != nil {
		t.Fatal(err)
	}
	if values["NickName"] != "YnM-Teszt" || values["TLS"] != "false" || values["Console"] != "#YnM-Teszt" {
		t.Fatalf("values: %+v", values)
	}
	raw, _ := os.ReadFile(path)
	s := string(raw)
	if !strings.Contains(s, "enable_help: true") || !strings.Contains(s, "secret-sasl") {
		t.Fatal("rest of file / unchanged secret must be preserved")
	}
	info, _ := os.Stat(path)
	if info.Mode().Perm() != 0600 {
		t.Fatalf("mode %o want 600", info.Mode().Perm())
	}
}

func TestMainBotSectionParseApply(t *testing.T) {
	content := "Plugins:\n  enable_ynmapi: true # API\n  enable_help: true\nsmtp:\n  host: \"mail.ynm.hu\"\n  port: 465\nUndernet:\n  Enabled: false\n  XUser: \"\"\nNickName: \"YnM-Beta\"\n"
	smtp := parseSectionYAML(content, "smtp")
	if smtp["host"] != "mail.ynm.hu" || smtp["port"] != "465" {
		t.Fatalf("smtp parse %+v", smtp)
	}
	out := applySectionUpdates(content, "smtp", map[string]string{"tls": "starttls", "from": "bot@ynm.hu"}, nil)
	out = applySectionUpdates(out, "Undernet", map[string]string{"Enabled": "true", "XUser": "Markus"}, map[string]bool{"Enabled": true})
	out = applySectionUpdates(out, "Plugins", map[string]string{"enable_ynmapi": "false"}, map[string]bool{"enable_ynmapi": true})
	if parseSectionYAML(out, "smtp")["tls"] != "starttls" || parseSectionYAML(out, "smtp")["from"] != "bot@ynm.hu" {
		t.Fatal("smtp apply")
	}
	if parseSectionYAML(out, "Undernet")["Enabled"] != "true" || parseSectionYAML(out, "Undernet")["XUser"] != "Markus" {
		t.Fatal("undernet apply")
	}
	if parseSectionYAML(out, "Plugins")["enable_ynmapi"] != "false" || parseSectionYAML(out, "Plugins")["enable_help"] != "true" {
		t.Fatal("plugins apply")
	}
	if parseTopLevelYAML(out)["NickName"] != "YnM-Beta" {
		t.Fatal("top level preserved")
	}
}

func TestSaveMainBotAllRoundTrip(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "YnMConfig"), 0755); err != nil {
		t.Fatal(err)
	}
	yaml := mainBotTestYAML + "smtp:\n  host: \"mail.ynm.hu\"\n  port: 465\n  user: \"bot@ynm.hu\"\n  password: \"smtp-secret\"\nUndernet:\n  Enabled: false\n  XUser: \"\"\n"
	// Plugins a fájl elején szokott lenni, itt is működnie kell
	if err := os.WriteFile(filepath.Join(dir, "YnMConfig", "ynm.yaml"), []byte(yaml), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "YnMConfig", "ynm-api.yaml"),
		[]byte("ynm:\n  port: 4466\n  master_token: \"old-token-value-123456\"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	oldWd, _ := os.Getwd()
	defer os.Chdir(oldWd)
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	changes, err := saveMainBotAll(map[string]interface{}{
		"nick": "YnM-Teszt", "console": "#YnM", "tls": false,
		"login_mode": "undernet", "autojoin_mode": "login_first",
		"undernet_user": "Markus", "smtp_tls": "starttls", "smtp_from": "bot@ynm.hu",
		"api_enabled": true,
	})
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(changes, "; ")
	if !strings.Contains(joined, "nick") || !strings.Contains(joined, "YnM-Teszt") ||
		strings.Contains(joined, "smtp-secret") || strings.Contains(joined, "secret-sasl") {
		t.Fatalf("changes %q", joined)
	}
	view, err := mainBotFullView()
	if err != nil {
		t.Fatal(err)
	}
	if view["nick"] != "YnM-Teszt" || view["tls"] != false || view["login_mode"] != "undernet" ||
		view["autojoin_mode"] != "login_first" || view["smtp_tls"] != "starttls" ||
		view["api_port"] != "4466" || view["api_token_set"] != true || view["smtp_pass_set"] != true {
		t.Fatalf("view %+v", view)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, "YnMConfig", "ynm.yaml"))
	if !strings.Contains(string(raw), "smtp-secret") || !strings.Contains(string(raw), "secret-sasl") {
		t.Fatal("unchanged secrets preserved")
	}
	if _, err := saveMainBotAll(map[string]interface{}{"console": "nincs-racs"}); err == nil {
		t.Fatal("invalid console must fail")
	}
}

func TestMainBotChangesSecretSafe(t *testing.T) {
	changes := mainBotChanges(
		map[string]string{"NickName": "YnM-Beta", "Server": "irc.ynm.hu"},
		map[string]string{"NickName": "YnM-Go", "Server": "irc.ynm.hu", "SASLPass": "titok123"},
		nil, map[string]string{"XPass": "xtitok"},
		map[string]string{"host": "mail.ynm.hu"},
		map[string]string{"host": "smtp.ynm.hu", "password": "smtptitok"},
		nil, nil, nil, nil, true)
	joined := strings.Join(changes, "; ")
	for _, want := range []string{"nick YnM-Beta → YnM-Go", "SASL jelszó módosítva",
		"Undernet X jelszó módosítva", "SMTP host mail.ynm.hu → smtp.ynm.hu",
		"SMTP jelszó módosítva", "API token módosítva"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("missing %q in %q", want, joined)
		}
	}
	for _, bad := range []string{"titok123", "xtitok", "smtptitok", "szerver"} {
		if strings.Contains(joined, bad) {
			t.Fatalf("leak/unchanged %q in %q", bad, joined)
		}
	}
}

func TestAuditConsoleSanitize(t *testing.T) {
	if !auditConsoleWorthy("🤖 MAINBOT_SETTINGS") || auditConsoleWorthy("❌ OAUTH") ||
		auditConsoleWorthy("🚫 BOT_CONTROL_DENIED") {
		t.Fatal("worthy filter")
	}
	text := auditConsoleText("Markus", "✉️ SMTP_TEST",
		"hiba +40712345678 markus@ynm.hu 0123456789abcdef0123456789abcdef")
	for _, bad := range []string{"+40712345678", "markus@ynm.hu", "0123456789abcdef"} {
		if strings.Contains(text, bad) {
			t.Fatalf("leak %q in %q", bad, text)
		}
	}
}

func TestSMTPTestErrorPath(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "YnMConfig"), 0755); err != nil {
		t.Fatal(err)
	}
	yaml := "smtp:\n  host: \"127.0.0.1\"\n  port: 1\n  user: \"bot@ynm.hu\"\n  password: \"smtp-titok-123\"\n  tls: \"none\"\n  from: \"bot@ynm.hu\"\n"
	if err := os.WriteFile(filepath.Join(dir, "YnMConfig", "ynm.yaml"), []byte(yaml), 0600); err != nil {
		t.Fatal(err)
	}
	oldWd, _ := os.Getwd()
	defer os.Chdir(oldWd)
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	p := &YnMApiPlugin{}
	_, err := p.smtpTest("Markus")
	if err == nil || !strings.Contains(err.Error(), "SMTP teszt sikertelen") ||
		strings.Contains(err.Error(), "smtp-titok-123") {
		t.Fatalf("err %v", err)
	}
}

func TestApplySectionUpdatesSMTPPortRawIndent(t *testing.T) {
	// 4 szóközzel írt szekció + idézőjeles port (a 2026-12-30 esti hiba)
	content := "smtp:\n    host: \"mail.ynm.hu\"\n    port: \"465\"\n    user: \"bot@ynm.hu\"\nUndernet:\n  Enabled: false\n"
	out := applySectionUpdates(content, "smtp", map[string]string{
		"host": "smtp.ynm.hu", "port": "587", "password": "uj-jelszo",
		"tls": "starttls", "from": "bot@ynm.hu",
	}, map[string]bool{"port": true})
	if strings.Contains(out, `"587"`) || !strings.Contains(out, "    port: 587\n") {
		t.Fatalf("port must be raw number with section indent:\n%s", out)
	}
	for _, want := range []string{"    password: \"uj-jelszo\"", "    tls: \"starttls\"", "    from: \"bot@ynm.hu\""} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in:\n%s", want, out)
		}
	}
	if err := validateMainBotYAML(out); err != nil {
		t.Fatalf("validate: %v\n%s", err, out)
	}
	got := parseSectionYAML(out, "smtp")
	if got["port"] != "587" || got["tls"] != "starttls" || got["from"] != "bot@ynm.hu" {
		t.Fatalf("parse back %+v", got)
	}
}

func TestApplySectionUpdatesRepairsMixedIndentDuplicate(t *testing.T) {
	content := "smtp: # mail\n  host: \"mail.ynm.hu\"\n    password: \"regi\"\n  password: \"regi2\"\n  port: 465\nNickName: \"YnM-Beta\"\n"
	out := applySectionUpdates(content, "smtp", map[string]string{"password": "uj"}, nil)
	if strings.Count(out, "password:") != 1 || !strings.Contains(out, "  password: \"uj\"") {
		t.Fatalf("duplicate/mixed indent not repaired:\n%s", out)
	}
	if err := validateMainBotYAML(out); err != nil {
		t.Fatalf("validate: %v\n%s", err, out)
	}
	// hiányzó szekció létrehozása
	out2 := applySectionUpdates("NickName: \"YnM-Beta\"\n", "smtp",
		map[string]string{"host": "mail.ynm.hu", "port": "465"}, map[string]bool{"port": true})
	if !strings.Contains(out2, "smtp:\n  host: \"mail.ynm.hu\"\n  port: 465\n") {
		t.Fatalf("new section:\n%s", out2)
	}
	if err := validateMainBotYAML(out2); err != nil {
		t.Fatal(err)
	}
}

func TestValidateYAMLRejectsQuotedPortAndBroken(t *testing.T) {
	if err := validateMainBotYAML("smtp:\n  port: \"465\"\n"); err == nil {
		t.Fatal("quoted smtp port must fail validation")
	}
	if err := validateMainBotYAML("smtp:\n  host: \"a\"\n    port: 465\n"); err == nil {
		t.Fatal("mixed indent must fail validation")
	}
	if err := validateAPIYAML("ynm:\n  port: \"4466\"\n"); err == nil {
		t.Fatal("quoted api port must fail validation")
	}
	if err := validateMainBotYAML("smtp:\n  port: 465\n"); err != nil {
		t.Fatal(err)
	}
}

func TestSaveMainBotAllAllFieldsRoundTripBackup(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "YnMConfig"), 0755); err != nil {
		t.Fatal(err)
	}
	yaml := mainBotTestYAML + "smtp:\n  host: \"mail.ynm.hu\"\n  port: 465\n  user: \"bot@ynm.hu\"\n  password: \"smtp-secret\"\nUndernet:\n  Enabled: false\n  XUser: \"\"\n  XPass: \"\"\n  Modes: \"\"\n"
	cfgPath := filepath.Join(dir, "YnMConfig", "ynm.yaml")
	apiPath := filepath.Join(dir, "YnMConfig", "ynm-api.yaml")
	if err := os.WriteFile(cfgPath, []byte(yaml), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(apiPath, []byte("ynm:\n  port: 4466\n  master_token: \"old-token-value-123456\"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	oldWd, _ := os.Getwd()
	defer os.Chdir(oldWd)
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	_, err := saveMainBotAll(map[string]interface{}{
		"nick": "YnM-Teszt", "username": "YnM", "realname": "YnM Bot",
		"server": "irc.ynm.hu", "port": "6667", "tls_port": "6697",
		"tls": true, "tls_server_name": "irc.ynm.hu", "console": "#YnM",
		"debug_channel": "#YnM-Debug", "language": "hu",
		"web_url":    "https://ynm-go.ynm.hu",
		"login_mode": "undernet", "autojoin_mode": "join_anyway",
		"undernet_user": "Markus", "undernet_pass": "x-jelszo", "undernet_modes": "+x",
		"smtp_host": "smtp.ynm.hu", "smtp_port": "587", "smtp_user": "bot@ynm.hu",
		"smtp_pass": "uj-smtp-jelszo", "smtp_tls": "starttls", "smtp_from": "bot@ynm.hu",
		"api_enabled": true, "api_port": "4467",
		"api_token": "uj-api-token-1234567890",
	})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(cfgPath)
	s := string(raw)
	if !strings.Contains(s, "  port: 587\n") || strings.Contains(s, `"587"`) {
		t.Fatalf("smtp port raw:\n%s", s)
	}
	if err := validateMainBotYAML(s); err != nil {
		t.Fatal(err)
	}
	apiRaw, _ := os.ReadFile(apiPath)
	if !strings.Contains(string(apiRaw), "  port: 4467\n") || strings.Contains(string(apiRaw), `"4467"`) {
		t.Fatalf("api port raw:\n%s", apiRaw)
	}
	if err := validateAPIYAML(string(apiRaw)); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{cfgPath, apiPath} {
		info, _ := os.Stat(p)
		if info.Mode().Perm() != 0600 {
			t.Fatalf("%s mode %o", p, info.Mode().Perm())
		}
		baks, _ := filepath.Glob(p + ".bak-*")
		if len(baks) != 1 {
			t.Fatalf("%s backups %v", p, baks)
		}
		binfo, _ := os.Stat(baks[0])
		if binfo.Mode().Perm() != 0600 {
			t.Fatalf("backup mode %o", binfo.Mode().Perm())
		}
	}
	view, err := mainBotFullView()
	if err != nil {
		t.Fatal(err)
	}
	if view["smtp_port"] != "587" || view["smtp_tls"] != "starttls" ||
		view["api_port"] != "4467" || view["login_mode"] != "undernet" ||
		view["autojoin_mode"] != "join_anyway" || view["nick"] != "YnM-Teszt" {
		t.Fatalf("view %+v", view)
	}
}

func TestSaveMainBotAllInvalidExistingConfigNoWrite(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "YnMConfig"), 0755); err != nil {
		t.Fatal(err)
	}
	// idézőjeles smtp port a meglévő configban, mentés smtp mező nélkül:
	// validálásnak el kell utasítania, fájl változatlan marad
	yaml := mainBotTestYAML + "smtp:\n  host: \"mail.ynm.hu\"\n  port: \"465\"\n"
	cfgPath := filepath.Join(dir, "YnMConfig", "ynm.yaml")
	if err := os.WriteFile(cfgPath, []byte(yaml), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "YnMConfig", "ynm-api.yaml"),
		[]byte("ynm:\n  port: 4466\n"), 0600); err != nil {
		t.Fatal(err)
	}
	oldWd, _ := os.Getwd()
	defer os.Chdir(oldWd)
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := saveMainBotAll(map[string]interface{}{"nick": "YnM-Teszt"}); err == nil {
		t.Fatal("invalid existing config must block save")
	}
	raw, _ := os.ReadFile(cfgPath)
	if string(raw) != yaml {
		t.Fatal("file must be unchanged on validation failure")
	}
	// smtp_port megadásával az író javítja a portot, mentés átmegy
	if _, err := saveMainBotAll(map[string]interface{}{"smtp_port": "465"}); err != nil {
		t.Fatalf("save with smtp_port should repair: %v", err)
	}
	raw, _ = os.ReadFile(cfgPath)
	if !strings.Contains(string(raw), "  port: 465\n") {
		t.Fatalf("port repaired:\n%s", raw)
	}
}
