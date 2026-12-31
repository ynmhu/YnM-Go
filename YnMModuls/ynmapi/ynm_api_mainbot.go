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

// Fő bot beállítások panel API (CSAK owner, global role, localhost
// bypass nélkül). A fő bot identitás/kapcsolat beállításai
// (név, nick, szerver, port, TLS, realname, console chan stb.)
// webről szerkeszthetők; mentés a privát YnMConfig/ynm.yaml
// fájlba történik atomikusan (0600 megőrizve), a fájl többi
// része (pluginok, szekciók, kommentek) érintetlen marad.
// Titkok (SASL/NickServ/console jelszó) csak írásra szolgálnak:
// a válaszban csak *_set jelzés szerepel, érték sosem, üres
// mező = változatlan. Érvényesítéshez bot RESTART kell: a
// reconnect a memóriában lévő régi configgal csatlakozna vissza,
// ezért nick/szerver/TLS/console váltást nem érvényesít.

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"git.ynm.hu/markus/YnM-Go/YnMConfig"
	"git.ynm.hu/markus/YnM-Go/YnMModule"
	"gopkg.in/yaml.v3"
)

const mainBotConfigPath = "YnMConfig/ynm.yaml"
const mainBotAPIConfigPath = "YnMConfig/ynm-api.yaml"

// mainBotField: egy szerkeszthető top-level ynm.yaml kulcs.
type mainBotField struct {
	Key      string // yaml kulcs
	JSON     string // API/panel mezőnév
	Kind     string // string | bool | secret
	Required bool
}

var mainBotFields = []mainBotField{
	{"NickName", "nick", "string", true},
	{"UserName", "username", "string", true},
	{"RealName", "realname", "string", true},
	{"Server", "server", "string", true},
	{"Port", "port", "string", true},
	{"TLSPort", "tls_port", "string", true},
	{"TLS", "tls", "bool", false},
	{"TLSServerName", "tls_server_name", "string", false},
	{"Console", "console", "string", true},
	{"ConsoleKey", "console_key", "secret", false},
	{"debug_channel", "debug_channel", "string", false},
	{"default_language", "language", "string", false},
	{"WebURL", "web_url", "string", false},
	{"AutoJoinWithoutLogin", "auto_join_without_login", "bool", false},
	{"SASL", "sasl", "bool", false},
	{"SASLUser", "sasl_user", "string", false},
	{"SASLPass", "sasl_pass", "secret", false},
	{"NickServLogin", "nickserv_login", "bool", false},
	{"NickservBotnick", "nickserv_botnick", "string", false},
	{"NickservNick", "nickserv_nick", "string", false},
	{"NickservPass", "nickserv_pass", "secret", false},
}

var (
	mainBotNickRe   = regexp.MustCompile(`^[A-Za-z\[\]\\` + "`" + `_^{|}][A-Za-z0-9\[\]\\` + "`" + `_^{|}-]{0,29}$`)
	mainBotIdentRe  = regexp.MustCompile(`^[A-Za-z0-9._-]{1,32}$`)
	mainBotServerRe = regexp.MustCompile(`^[A-Za-z0-9._-]{1,253}$`)
	mainBotChanRe   = regexp.MustCompile(`^[#&][^\s,\x07]{1,49}$`)
)

// parseTopLevelYAML: top-level (nem behúzott) kulcs: érték párok.
// Értékből idézőjel és trailing komment levágva. Csak az itt
// kezelt egyszerű skalár kulcsokra használjuk.
func parseTopLevelYAML(content string) map[string]string {
	out := map[string]string{}
	for _, line := range strings.Split(content, "\n") {
		if line == "" || line[0] == ' ' || line[0] == '\t' || line[0] == '#' || line[0] == '-' {
			continue
		}
		idx := strings.Index(line, ":")
		if idx <= 0 {
			continue
		}
		key := strings.TrimSpace(line[:idx])
		val := strings.TrimSpace(line[idx+1:])
		out[key] = yamlScalarValue(val)
	}
	return out
}

func yamlScalarValue(val string) string {
	if val == "" {
		return ""
	}
	if val[0] == '"' {
		for i := 1; i < len(val); i++ {
			if val[i] == '"' && val[i-1] != '\\' {
				if unq, err := strconv.Unquote(val[:i+1]); err == nil {
					return unq
				}
				return val[1:i]
			}
		}
		return strings.Trim(val, "\"")
	}
	if val[0] == '\'' {
		end := strings.Index(val[1:], "'")
		if end >= 0 {
			return val[1 : 1+end]
		}
		return strings.Trim(val, "'")
	}
	if i := strings.Index(val, " #"); i >= 0 {
		val = strings.TrimSpace(val[:i])
	}
	return val
}

func mainBotView(values map[string]string) map[string]interface{} {
	view := map[string]interface{}{}
	for _, f := range mainBotFields {
		v := values[f.Key]
		switch f.Kind {
		case "secret":
			view[f.JSON+"_set"] = v != ""
		case "bool":
			view[f.JSON] = strings.EqualFold(v, "true")
		default:
			view[f.JSON] = v
		}
	}
	return view
}

func mainBotFullView() (map[string]interface{}, error) {
	raw, err := os.ReadFile(mainBotConfigPath)
	if err != nil {
		return nil, err
	}
	content := string(raw)
	values := parseTopLevelYAML(content)
	view := mainBotView(values)
	// login mód származtatva: Undernet X > SASL > NickServ > nincs
	under := parseSectionYAML(content, "Undernet")
	switch {
	case strings.EqualFold(under["Enabled"], "true"):
		view["login_mode"] = "undernet"
	case strings.EqualFold(values["SASL"], "true"):
		view["login_mode"] = "sasl"
	case strings.EqualFold(values["NickServLogin"], "true"):
		view["login_mode"] = "nickserv"
	default:
		view["login_mode"] = "none"
	}
	if strings.EqualFold(values["AutoJoinWithoutLogin"], "true") {
		view["autojoin_mode"] = "join_anyway"
	} else {
		view["autojoin_mode"] = "login_first"
	}
	view["undernet_user"] = under["XUser"]
	view["undernet_pass_set"] = under["XPass"] != ""
	view["undernet_modes"] = under["Modes"]
	smtp := parseSectionYAML(content, "smtp")
	view["smtp_host"] = smtp["host"]
	view["smtp_port"] = smtp["port"]
	view["smtp_user"] = smtp["user"]
	view["smtp_pass_set"] = smtp["password"] != ""
	view["smtp_tls"] = smtp["tls"]
	if view["smtp_tls"] == "" {
		view["smtp_tls"] = "tls" // régi viselkedés: implicit TLS
	}
	view["smtp_from"] = smtp["from"]
	plugins := parseSectionYAML(content, "Plugins")
	view["api_enabled"] = strings.EqualFold(plugins["enable_ynmapi"], "true")
	if apiRaw, err := os.ReadFile(mainBotAPIConfigPath); err == nil {
		api := parseSectionYAML(string(apiRaw), "ynm")
		view["api_port"] = api["port"]
		view["api_token_set"] = api["master_token"] != ""
		view["api_website_url"] = api["website_url"]
	}
	return view, nil
}

func validateMainBotSettings(in map[string]interface{}, current map[string]string) (map[string]string, error) {
	updates := map[string]string{}
	get := func(jsonName string) (string, bool) {
		raw, ok := in[jsonName]
		if !ok {
			return "", false
		}
		s, ok := raw.(string)
		if !ok {
			return "", false
		}
		return strings.TrimSpace(s), true
	}
	for _, f := range mainBotFields {
		switch f.Kind {
		case "bool":
			if raw, ok := in[f.JSON]; ok {
				b, ok := raw.(bool)
				if !ok {
					return nil, fmt.Errorf("%s: kapcsoló értéke true/false kell legyen", f.JSON)
				}
				updates[f.Key] = strconv.FormatBool(b)
			}
		case "secret":
			if s, ok := get(f.JSON); ok && s != "" {
				if strings.ContainsAny(s, "\r\n") || len(s) > 256 {
					return nil, fmt.Errorf("%s: érvénytelen jelszó", f.JSON)
				}
				updates[f.Key] = s
			}
		default:
			if s, ok := get(f.JSON); ok {
				updates[f.Key] = s
			}
		}
	}
	// Kötelező mezők: mentés utáni állapotban nem lehetnek üresek.
	merged := map[string]string{}
	for k, v := range current {
		merged[k] = v
	}
	for k, v := range updates {
		merged[k] = v
	}
	for _, f := range mainBotFields {
		if f.Required && strings.TrimSpace(merged[f.Key]) == "" {
			return nil, fmt.Errorf("%s kötelező mező, nem lehet üres", f.JSON)
		}
	}
	if !mainBotNickRe.MatchString(merged["NickName"]) {
		return nil, fmt.Errorf("nick: érvénytelen IRC nick formátum")
	}
	if !mainBotIdentRe.MatchString(merged["UserName"]) {
		return nil, fmt.Errorf("username: csak betű, szám, pont, kötőjel, aláhúzás (max 32)")
	}
	if len(merged["RealName"]) > 128 || strings.ContainsAny(merged["RealName"], "\r\n") {
		return nil, fmt.Errorf("realname: max 128 karakter, sortörés nélkül")
	}
	if !mainBotServerRe.MatchString(merged["Server"]) {
		return nil, fmt.Errorf("server: érvénytelen szerver név/IP")
	}
	for _, pk := range []string{"Port", "TLSPort"} {
		n, err := strconv.Atoi(merged[pk])
		if err != nil || n < 1 || n > 65535 {
			return nil, fmt.Errorf("%s: port 1-65535 között kell legyen", strings.ToLower(pk))
		}
	}
	if !mainBotChanRe.MatchString(merged["Console"]) {
		return nil, fmt.Errorf("console: kötelező csatorna, # jellel kezdődjön (pl. #YnM)")
	}
	if dc := merged["debug_channel"]; dc != "" && !mainBotChanRe.MatchString(dc) {
		return nil, fmt.Errorf("debug_channel: # jellel kezdődő csatorna kell")
	}
	if lang := merged["default_language"]; lang != "" {
		switch strings.ToLower(lang) {
		case "hu", "ro", "en", "ru", "de":
			updates["default_language"] = strings.ToLower(lang)
		default:
			return nil, fmt.Errorf("language: hu, ro, en vagy ru lehet")
		}
	}
	if u := merged["WebURL"]; u != "" && !strings.HasPrefix(u, "https://") && !strings.HasPrefix(u, "http://") {
		return nil, fmt.Errorf("web_url: http:// vagy https:// kezdetű URL kell")
	}
	if strings.ContainsAny(merged["TLSServerName"], " \r\n") {
		return nil, fmt.Errorf("tls_server_name: szóköz nélkül")
	}
	return updates, nil
}

// applyMainBotUpdates: top-level kulcsok sorainak cseréje, a fájl
// többi része változatlan. Hiányzó kulcs a fájl végére kerül.
func applyMainBotUpdates(content string, updates map[string]string) string {
	lines := strings.Split(content, "\n")
	done := map[string]bool{}
	for i, line := range lines {
		if line == "" || line[0] == ' ' || line[0] == '\t' || line[0] == '#' || line[0] == '-' {
			continue
		}
		idx := strings.Index(line, ":")
		if idx <= 0 {
			continue
		}
		key := strings.TrimSpace(line[:idx])
		if val, ok := updates[key]; ok {
			lines[i] = key + ": " + yamlFormatValue(key, val)
			done[key] = true
		}
	}
	out := strings.Join(lines, "\n")
	for _, f := range mainBotFields {
		if val, ok := updates[f.Key]; ok && !done[f.Key] {
			if !strings.HasSuffix(out, "\n") {
				out += "\n"
			}
			out += f.Key + ": " + yamlFormatValue(f.Key, val) + "\n"
		}
	}
	return out
}

func yamlFormatValue(key, val string) string {
	for _, f := range mainBotFields {
		if f.Key == key && f.Kind == "bool" {
			return val
		}
	}
	return strconv.Quote(val)
}

func saveMainBotConfig(path string, updates map[string]string) (map[string]string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	newContent := applyMainBotUpdates(string(raw), updates)
	if err := validateMainBotYAML(newContent); err != nil {
		return nil, err
	}
	if err := writeFileAtomic(path, newContent); err != nil {
		return nil, err
	}
	// visszaolvasás bizonyítéknak
	back, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return parseTopLevelYAML(string(back)), nil
}

func mainBotError(w http.ResponseWriter, status int, msg string) {
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": msg})
}

func (p *YnMApiPlugin) handleMainBotSettings(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	username := r.Header.Get("X-Username")

	switch r.Method {
	case http.MethodGet:
		view, err := mainBotFullView()
		if err != nil {
			mainBotError(w, http.StatusInternalServerError, "Config nem olvasható")
			return
		}
		json.NewEncoder(w).Encode(map[string]interface{}{
			"success": true, "settings": view,
			"restart_required_note": "Mentés után bot restart kell az érvényesítéshez (reconnect a régi configgal csatlakozna vissza).",
		})
	case http.MethodPost:
		var body map[string]interface{}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&body); err != nil {
			mainBotError(w, http.StatusBadRequest, "Érvénytelen JSON")
			return
		}
		action, _ := body["action"].(string)
		switch action {
		case "save":
			oldConsole, oldDebug := "", ""
			if p.cfg != nil {
				oldConsole, oldDebug = p.cfg.ConsoleChannel, p.cfg.DebugChannel
			}
			changes, err := saveMainBotAll(body)
			if err != nil {
				mainBotError(w, http.StatusBadRequest, err.Error())
				return
			}
			// Console/debug szoba változás szinkron a csatornalistával:
			// új szoba bekerül + bot belép, régi kikerül + bot kilép.
			// Console kötelező (validateMainBotSettings nem engedi üresen).
			if view0, verr := mainBotFullView(); verr == nil && p.cfg != nil {
				newConsole, _ := view0["console"].(string)
				newDebug, _ := view0["debug_channel"].(string)
				if newConsole != "" {
					p.cfg.ConsoleChannel = newConsole
				}
				p.cfg.DebugChannel = newDebug
				p.syncProtectedRoomChange(oldConsole, newConsole)
				p.syncProtectedRoomChange(oldDebug, newDebug)
				// Debug szoba nélkül a debug plugin deaktiválódik.
				if strings.TrimSpace(newDebug) == "" && p.cfg.Plugins.EnableDebug {
					_ = setPluginInConfig("enable_debug", false)
					p.cfg.Plugins.EnableDebug = false
					if p.pluginToggleCallback != nil {
						_, _ = p.pluginToggleCallback("enable_debug", false)
					}
					changes = append(changes, "enable_debug kikapcsolva (nincs debug szoba)")
				}
			}
			detail := "nincs változás"
			if len(changes) > 0 {
				detail = strings.Join(changes, "; ") + " (restart kell érvényesítéshez)"
			}
			p.logAudit(username, "🤖 MAINBOT_SETTINGS", r.RemoteAddr, detail)
			view, _ := mainBotFullView()
			json.NewEncoder(w).Encode(map[string]interface{}{
				"success": true, "settings": view, "changes": changes,
				"message":          "Fő bot beállítások elmentve (privát config, 0600). Érvényesítéshez bot RESTART kell — reconnect nem elég, az a régi configgal csatlakozna vissza.",
				"restart_required": true,
			})
		case "restart":
			p.logAudit(username, "🔄 MAINBOT_RESTART", r.RemoteAddr, "Fő bot restart panel beállítások érvényesítéséhez")
			reason := "(Debug) Fő bot beállítások érvényesítése panelről (nick/console/szerver/TLS)"
			_ = os.MkdirAll("data", 0755)
			_ = os.WriteFile("data/shutdown_reason.txt", []byte(reason), 0600)
			_ = os.WriteFile("data/join_reason.txt", []byte(reason), 0600)
			json.NewEncoder(w).Encode(map[string]interface{}{
				"success": true, "message": "Bot újraindul (Debug) jelöléssel, új beállításokkal jön vissza.",
			})
			go func() {
				time.Sleep(1 * time.Second)
				if p.client != nil && p.client.IsConnected() {
					p.client.SendRaw("QUIT :Restarting...")
					p.client.Disconnect(false)
				}
				if p.db != nil {
					p.db.Close()
				}
				time.Sleep(1 * time.Second)
				os.Exit(0)
			}()
		case "smtp_test":
			msg, err := p.smtpTest(username)
			if err != nil {
				p.logAudit(username, "✉️ SMTP_TEST", r.RemoteAddr, "hiba: "+auditSanitize(err.Error()))
				mainBotError(w, http.StatusBadRequest, err.Error())
				return
			}
			p.logAudit(username, "✉️ SMTP_TEST", r.RemoteAddr, msg)
			json.NewEncoder(w).Encode(map[string]interface{}{"success": true, "message": msg})
		default:
			mainBotError(w, http.StatusBadRequest, "Ismeretlen action (save|restart|smtp_test)")
		}
	default:
		mainBotError(w, http.StatusMethodNotAllowed, "Method not allowed")
	}
}

// ── Szekciós config (smtp:, Undernet:, Plugins:, ynm:) ──────────

// sectionRange: a szekció fejlécének és végének (következő top-level
// kulcs) sorszáma; header=-1, ha nincs ilyen szekció. Fejléc
// kommenttel is felismerhető (pl. "smtp: # mail").
func sectionRange(lines []string, section string) (header, end int) {
	header, end = -1, len(lines)
	for i, line := range lines {
		if line == "" || line[0] == ' ' || line[0] == '\t' || line[0] == '#' {
			continue
		}
		key := strings.TrimSpace(strings.SplitN(line, ":", 2)[0])
		if header >= 0 {
			end = i
			break
		}
		if key == section {
			header = i
		}
	}
	return header, end
}

// sectionChildIndent: a szekció első kulcsának behúzása (alap 2).
// Az író ehhez igazodik, így kézzel 4 szóközzel írt szekció sem
// kap vegyes indentet (ami YAML parse hibát okozna).
func sectionChildIndent(lines []string, header, end int) int {
	for i := header + 1; i < end; i++ {
		line := lines[i]
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, "-") {
			continue
		}
		if line[0] == ' ' {
			if idx := strings.Index(trimmed, ":"); idx > 0 {
				return len(line) - len(strings.TrimLeft(line, " "))
			}
		}
	}
	return 2
}

func parseSectionYAML(content, section string) map[string]string {
	out := map[string]string{}
	lines := strings.Split(content, "\n")
	header, end := sectionRange(lines, section)
	if header < 0 {
		return out
	}
	level := sectionChildIndent(lines, header, end)
	for i := header + 1; i < end; i++ {
		line := lines[i]
		if line == "" || (line[0] != ' ' && line[0] != '\t') {
			continue
		}
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, "-") {
			continue
		}
		indent := len(line) - len(strings.TrimLeft(line, " "))
		if indent > level {
			continue // mélyebb szint nem a szekció saját kulcsa
		}
		idx := strings.Index(trimmed, ":")
		if idx <= 0 {
			continue
		}
		out[strings.TrimSpace(trimmed[:idx])] = yamlScalarValue(strings.TrimSpace(trimmed[idx+1:]))
	}
	return out
}

// applySectionUpdates: lapos szekció (smtp/Undernet/Plugins/ynm)
// kulcsainak frissítése. rawKeys értéke idézőjel nélkül íródik
// (szám: smtp/api port; bool: Enabled/enable_*) — idézőjeles port
// ("465") miatt a bot config parse-ja elhasalt és nem indult.
// Meglévő kulcs a szekció saját indentjével íródik újra, duplikált
// előfordulás törlődik; hiányzó kulcs a szekció végére kerül,
// ugyanazzal az indenttel, rendezett sorrendben.
func applySectionUpdates(content, section string, updates map[string]string, rawKeys map[string]bool) string {
	if len(updates) == 0 {
		return content
	}
	format := func(indent int, key, val string) string {
		if rawKeys[key] {
			return strings.Repeat(" ", indent) + key + ": " + val
		}
		return strings.Repeat(" ", indent) + key + ": " + strconv.Quote(val)
	}
	lines := strings.Split(content, "\n")
	header, end := sectionRange(lines, section)
	keys := make([]string, 0, len(updates))
	for k := range updates {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	if header < 0 {
		out := content
		if out != "" && !strings.HasSuffix(out, "\n") {
			out += "\n"
		}
		out += section + ":\n"
		for _, k := range keys {
			out += format(2, k, updates[k]) + "\n"
		}
		return out
	}
	indent := sectionChildIndent(lines, header, end)
	done := map[string]bool{}
	var kept []string
	for i, line := range lines {
		if i > header && i < end && line != "" && (line[0] == ' ' || line[0] == '\t') {
			trimmed := strings.TrimSpace(line)
			if idx := strings.Index(trimmed, ":"); idx > 0 && !strings.HasPrefix(trimmed, "#") {
				key := strings.TrimSpace(trimmed[:idx])
				if val, ok := updates[key]; ok {
					if done[key] {
						continue // duplikált kulcs: törölve
					}
					kept = append(kept, format(indent, key, val))
					done[key] = true
					continue
				}
			}
		}
		kept = append(kept, line)
	}
	lines = kept
	// A törlések miatt a szekcióhatár eltolódhatott: újrakeressük.
	header, end = sectionRange(lines, section)
	var missing []string
	for _, k := range keys {
		if !done[k] {
			missing = append(missing, format(indent, k, updates[k]))
		}
	}
	if len(missing) == 0 {
		return strings.Join(lines, "\n")
	}
	// Beszúrás a szekció végére, de a záró üres/komment sorok elé,
	// hogy a kulcs biztosan a szekción belül maradjon.
	insertAt := end
	for insertAt > header+1 {
		prev := strings.TrimSpace(lines[insertAt-1])
		if prev != "" && !strings.HasPrefix(prev, "#") {
			break
		}
		insertAt--
	}
	out := make([]string, 0, len(lines)+len(missing))
	out = append(out, lines[:insertAt]...)
	out = append(out, missing...)
	out = append(out, lines[insertAt:]...)
	return strings.Join(out, "\n")
}

// validateMainBotYAML: mentés előtti ellenőrzés ugyanazzal a
// struktúrával, amivel a bot induláskor parse-ol. Hibás YAML vagy
// rossz típus (pl. idézőjeles smtp port) esetén nem írunk fájlt.
func validateMainBotYAML(content string) error {
	var generic map[string]interface{}
	if err := yaml.Unmarshal([]byte(content), &generic); err != nil {
		return fmt.Errorf("YAML hiba, mentés megszakítva: %v", err)
	}
	var cfg YnMConfig.Config
	if err := yaml.Unmarshal([]byte(content), &cfg); err != nil {
		return fmt.Errorf("config típus hiba, mentés megszakítva: %v", err)
	}
	return nil
}

func validateAPIYAML(content string) error {
	var generic map[string]interface{}
	if err := yaml.Unmarshal([]byte(content), &generic); err != nil {
		return fmt.Errorf("API YAML hiba, mentés megszakítva: %v", err)
	}
	var cfg YnMConfig.YnMApiConfig
	if err := yaml.Unmarshal([]byte(content), &cfg); err != nil {
		return fmt.Errorf("API config típus hiba, mentés megszakítva: %v", err)
	}
	return nil
}

// writeFileAtomic: backup (<fájl>.bak-<idő>, gitignore alatt, a
// fájl jogaival) + temp fájl fsync-kel + rename. Backup hiba
// esetén nem írunk.
func writeFileAtomic(path, content string) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	backup := path + ".bak-" + time.Now().Format("20060102-150405")
	if err := os.WriteFile(backup, raw, info.Mode().Perm()); err != nil {
		return fmt.Errorf("backup sikertelen: %v", err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.WriteString(content); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(info.Mode().Perm()); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}

// writeFileInPlace: inode/jogok/csoport megőrzése (panel fájlok).
func writeFileInPlace(path, content string) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_TRUNC, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.WriteString(content)
	return err
}

// saveMainBotAll: top-level + szekciós (smtp/Undernet/Plugins) +
// API config mentés validálással. Titok üresen = változatlan.
func saveMainBotAll(body map[string]interface{}) ([]string, error) {
	raw, err := os.ReadFile(mainBotConfigPath)
	if err != nil {
		return nil, fmt.Errorf("config nem olvasható")
	}
	content := string(raw)
	current := parseTopLevelYAML(content)
	oldUnder := parseSectionYAML(content, "Undernet")
	oldSMTP := parseSectionYAML(content, "smtp")
	oldPlugins := parseSectionYAML(content, "Plugins")
	oldAPI := map[string]string{}
	if apiRaw, err := os.ReadFile(mainBotAPIConfigPath); err == nil {
		oldAPI = parseSectionYAML(string(apiRaw), "ynm")
	}
	updates, err := validateMainBotSettings(body, current)
	if err != nil {
		return nil, err
	}
	getStr := func(k string) (string, bool) {
		v, ok := body[k].(string)
		return strings.TrimSpace(v), ok
	}
	getBool := func(k string) (bool, bool) {
		v, ok := body[k].(bool)
		return v, ok
	}

	// Login mód: pontosan egy aktív (vagy egyik sem)
	underUpdates := map[string]string{}
	if mode, ok := getStr("login_mode"); ok && mode != "" {
		switch mode {
		case "undernet", "sasl", "nickserv", "none":
		default:
			return nil, fmt.Errorf("login_mode: undernet, sasl, nickserv vagy none lehet")
		}
		updates["SASL"] = strconv.FormatBool(mode == "sasl")
		updates["NickServLogin"] = strconv.FormatBool(mode == "nickserv")
		underUpdates["Enabled"] = strconv.FormatBool(mode == "undernet")
	}
	// Autojoin mód
	if mode, ok := getStr("autojoin_mode"); ok && mode != "" {
		switch mode {
		case "login_first":
			updates["AutoJoinWithoutLogin"] = "false"
		case "join_anyway":
			updates["AutoJoinWithoutLogin"] = "true"
		default:
			return nil, fmt.Errorf("autojoin_mode: login_first vagy join_anyway lehet")
		}
	}
	// Undernet X adatok
	if v, ok := getStr("undernet_user"); ok {
		underUpdates["XUser"] = v
	}
	if v, ok := getStr("undernet_pass"); ok && v != "" {
		if strings.ContainsAny(v, "\r\n") || len(v) > 256 {
			return nil, fmt.Errorf("undernet_pass: érvénytelen jelszó")
		}
		underUpdates["XPass"] = v
	}
	if v, ok := getStr("undernet_modes"); ok {
		if v != "" && !regexp.MustCompile(`^\+[A-Za-z]+$`).MatchString(v) {
			return nil, fmt.Errorf("undernet_modes: pl. +x formátum kell")
		}
		underUpdates["Modes"] = v
	}
	// SMTP
	smtpUpdates := map[string]string{}
	if v, ok := getStr("smtp_host"); ok {
		if v != "" && !mainBotServerRe.MatchString(v) {
			return nil, fmt.Errorf("smtp_host: érvénytelen host")
		}
		smtpUpdates["host"] = v
	}
	if v, ok := getStr("smtp_port"); ok && v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 65535 {
			return nil, fmt.Errorf("smtp_port: 1-65535 között kell")
		}
		smtpUpdates["port"] = v
	}
	if v, ok := getStr("smtp_user"); ok {
		smtpUpdates["user"] = v
	}
	if v, ok := getStr("smtp_pass"); ok && v != "" {
		if strings.ContainsAny(v, "\r\n") || len(v) > 256 {
			return nil, fmt.Errorf("smtp_pass: érvénytelen jelszó")
		}
		smtpUpdates["password"] = v
	}
	if v, ok := getStr("smtp_tls"); ok && v != "" {
		switch v {
		case "none", "starttls", "tls":
			smtpUpdates["tls"] = v
		default:
			return nil, fmt.Errorf("smtp_tls: none, starttls vagy tls lehet")
		}
	}
	if v, ok := getStr("smtp_from"); ok {
		if v != "" && !strings.Contains(v, "@") {
			return nil, fmt.Errorf("smtp_from: email cím kell")
		}
		smtpUpdates["from"] = v
	}
	// API engedélyezés (Plugins szekció)
	pluginUpdates := map[string]string{}
	if v, ok := getBool("api_enabled"); ok {
		pluginUpdates["enable_ynmapi"] = strconv.FormatBool(v)
	}

	content = applyMainBotUpdates(content, updates)
	if len(underUpdates) > 0 {
		content = applySectionUpdates(content, "Undernet", underUpdates, map[string]bool{"Enabled": true})
	}
	if len(smtpUpdates) > 0 {
		content = applySectionUpdates(content, "smtp", smtpUpdates, map[string]bool{"port": true})
	}
	if len(pluginUpdates) > 0 {
		content = applySectionUpdates(content, "Plugins", pluginUpdates, map[string]bool{"enable_ynmapi": true})
	}
	// API config (ynm-api.yaml): port, token (írás/rotálás), website_url
	apiUpdates := map[string]string{}
	newPort := ""
	if v, ok := getStr("api_port"); ok && v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 65535 {
			return nil, fmt.Errorf("api_port: 1-65535 között kell")
		}
		apiUpdates["port"] = v
		newPort = v
	}
	if v, ok := getStr("api_website_url"); ok {
		apiUpdates["website_url"] = v
	}
	newToken := ""
	if v, ok := getStr("api_token"); ok && v != "" {
		if len(v) < 16 || strings.ContainsAny(v, " \r\n'\"") {
			return nil, fmt.Errorf("api_token: min 16 karakter, szóköz/idézőjel nélkül")
		}
		newToken = v
	}
	if gen, ok := getBool("api_token_generate"); ok && gen {
		buf := make([]byte, 32)
		if _, err := rand.Read(buf); err != nil {
			return nil, fmt.Errorf("token generálás sikertelen")
		}
		newToken = hex.EncodeToString(buf)
	}
	if newToken != "" {
		apiUpdates["master_token"] = newToken
	}
	apiContent := ""
	if len(apiUpdates) > 0 {
		apiRaw, err := os.ReadFile(mainBotAPIConfigPath)
		if err != nil {
			return nil, fmt.Errorf("api config nem olvasható")
		}
		// port számként, idézőjel nélkül (raw kulcs)
		apiContent = applySectionUpdates(string(apiRaw), "ynm", apiUpdates, map[string]bool{"port": true})
	}
	// Írás előtt mindkét config validálása: hibás YAML/típus esetén
	// egyik fájl sem változik, a bot nem ragad indulhatatlan configgal.
	if err := validateMainBotYAML(content); err != nil {
		return nil, err
	}
	if apiContent != "" {
		if err := validateAPIYAML(apiContent); err != nil {
			return nil, err
		}
	}
	if err := writeFileAtomic(mainBotConfigPath, content); err != nil {
		return nil, fmt.Errorf("mentés sikertelen")
	}
	if apiContent != "" {
		if err := writeFileAtomic(mainBotAPIConfigPath, apiContent); err != nil {
			return nil, fmt.Errorf("api config mentés sikertelen")
		}
	}
	// Panel oldal szinkron: token és port, hogy panel ne szakadjon el
	if newToken != "" {
		_ = syncPanelServiceToken(newToken)
	}
	if newPort != "" {
		_ = syncPanelAPIPort(newPort)
	}
	changes := mainBotChanges(current, updates, oldUnder, underUpdates,
		oldSMTP, smtpUpdates, oldPlugins, pluginUpdates, oldAPI, apiUpdates, newToken != "")
	return changes, nil
}

var mainBotLabels = map[string]string{
	"NickName": "nick", "UserName": "név/username", "RealName": "realname",
	"Server": "szerver", "Port": "port", "TLSPort": "TLS port", "TLS": "TLS",
	"TLSServerName": "TLS szerver név", "Console": "console chan",
	"debug_channel": "debug chan", "default_language": "nyelv", "WebURL": "web URL",
	"AutoJoinWithoutLogin": "autojoin login nélkül", "SASL": "SASL login",
	"SASLUser": "SASL user", "NickServLogin": "NickServ login",
	"NickservBotnick": "NickServ bot nick", "NickservNick": "NickServ nick",
}

var mainBotSecretLabels = map[string]string{
	"ConsoleKey": "console jelszó", "SASLPass": "SASL jelszó",
	"NickservPass": "NickServ jelszó",
}

// mainBotChanges: régi→új lista audit/console számára. Titok értéke
// sosem szerepel, csak „jelszó módosítva”.
func mainBotChanges(oldTop, updTop, oldUnder, updUnder, oldSMTP, updSMTP,
	oldPlugins, updPlugins, oldAPI, updAPI map[string]string, tokenChanged bool) []string {
	var changes []string
	diff := func(label, oldV, newV string) {
		if oldV != newV {
			if oldV == "" {
				oldV = "(üres)"
			}
			if newV == "" {
				newV = "(üres)"
			}
			changes = append(changes, fmt.Sprintf("%s %s → %s", label, oldV, newV))
		}
	}
	for _, f := range mainBotFields {
		newV, ok := updTop[f.Key]
		if !ok {
			continue
		}
		if f.Kind == "secret" {
			changes = append(changes, mainBotSecretLabels[f.Key]+" módosítva")
			continue
		}
		label := mainBotLabels[f.Key]
		if label == "" {
			label = f.JSON
		}
		diff(label, oldTop[f.Key], newV)
	}
	if v, ok := updUnder["Enabled"]; ok {
		diff("Undernet X login", oldUnder["Enabled"], v)
	}
	if v, ok := updUnder["XUser"]; ok {
		diff("Undernet X user", oldUnder["XUser"], v)
	}
	if _, ok := updUnder["XPass"]; ok {
		changes = append(changes, "Undernet X jelszó módosítva")
	}
	if v, ok := updUnder["Modes"]; ok {
		diff("Undernet modes", oldUnder["Modes"], v)
	}
	smtpLabels := map[string]string{"host": "SMTP host", "port": "SMTP port",
		"user": "SMTP felhasználó", "tls": "SMTP titkosítás", "from": "SMTP feladó"}
	for _, k := range []string{"host", "port", "user", "tls", "from"} {
		if v, ok := updSMTP[k]; ok {
			diff(smtpLabels[k], oldSMTP[k], v)
		}
	}
	if _, ok := updSMTP["password"]; ok {
		changes = append(changes, "SMTP jelszó módosítva")
	}
	if v, ok := updPlugins["enable_ynmapi"]; ok {
		diff("API engedélyezve", oldPlugins["enable_ynmapi"], v)
	}
	if v, ok := updAPI["port"]; ok {
		diff("API port", oldAPI["port"], v)
	}
	if v, ok := updAPI["website_url"]; ok {
		diff("API website URL", oldAPI["website_url"], v)
	}
	if tokenChanged {
		changes = append(changes, "API token módosítva")
	}
	return changes
}

// smtpTest: tesztlevél a mentett SMTP beállítással owner emailjére
// (bot DB profil, különben SMTP feladó/user). Jelszó nem jelenik meg.
func (p *YnMApiPlugin) smtpTest(username string) (string, error) {
	raw, err := os.ReadFile(mainBotConfigPath)
	if err != nil {
		return "", fmt.Errorf("config nem olvasható")
	}
	smtpCfg := parseSectionYAML(string(raw), "smtp")
	host := strings.TrimSpace(smtpCfg["host"])
	port, _ := strconv.Atoi(strings.TrimSpace(smtpCfg["port"]))
	if host == "" || port < 1 || port > 65535 {
		return "", fmt.Errorf("SMTP host/port nincs beállítva — előbb mentsd a beállításokat")
	}
	to := ""
	if db, err := p.getDB(); err == nil && db != nil {
		var email string
		err = db.QueryRow(`SELECT COALESCE(email,'') FROM users
			WHERE LOWER(nick)=LOWER(?) LIMIT 1`, username).Scan(&email)
		if err == nil {
			to = strings.TrimSpace(email)
		}
	}
	if !strings.Contains(to, "@") {
		to = strings.TrimSpace(smtpCfg["from"])
	}
	if !strings.Contains(to, "@") {
		to = strings.TrimSpace(smtpCfg["user"])
	}
	if !strings.Contains(to, "@") {
		return "", fmt.Errorf("owner email nincs a profilban és SMTP feladó sincs — tesztlevél nem küldhető")
	}
	cfg := &YnMConfig.Config{}
	cfg.SMTP.Host = host
	cfg.SMTP.Port = port
	cfg.SMTP.User = smtpCfg["user"]
	cfg.SMTP.Password = smtpCfg["password"]
	cfg.SMTP.TLS = smtpCfg["tls"]
	cfg.SMTP.From = smtpCfg["from"]
	done := make(chan error, 1)
	go func() {
		done <- YnMModule.SendEmail(cfg, to, "(Teszt) YnM-Go SMTP teszt",
			"Ez egy (Teszt) levél az YnM-Go panel SMTP teszt gombjáról.\r\nHa megkaptad, az SMTP beállítás működik.\r\n")
	}()
	select {
	case err := <-done:
		if err != nil {
			msg := err.Error()
			if cfg.SMTP.Password != "" {
				msg = strings.ReplaceAll(msg, cfg.SMTP.Password, "[jelszó]")
			}
			if r := []rune(msg); len(r) > 200 {
				msg = string(r[:200])
			}
			return "", fmt.Errorf("SMTP teszt sikertelen (%s:%d): %s", host, port, msg)
		}
	case <-time.After(25 * time.Second):
		return "", fmt.Errorf("SMTP teszt időtúllépés (%s:%d, 25 mp)", host, port)
	}
	return fmt.Sprintf("SMTP tesztlevél elküldve (%s:%d → owner email)", host, port), nil
}

func syncPanelServiceToken(token string) error {
	token = strings.Trim(strings.TrimSpace(token), "\"'")
	path := "/home/ynm/panel-secrets.php"
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	re := regexp.MustCompile(`(YNM_PANEL_SERVICE_TOKEN'\s*,\s*')[^']*(')`)
	if !re.Match(raw) {
		return fmt.Errorf("panel token sor nem található")
	}
	return writeFileInPlace(path, re.ReplaceAllString(string(raw), "${1}"+token+"${2}"))
}

// selfHealPanelSync: indításkor a panel configot a bot API configjához
// igazítja (port + service token), hogy deploy/másolás után se csússzon
// vissza rossz portra/tokenre a panel (ÚJRAINDUL/N/A hiba, 2026-12-30).
// Csak létező fájlokat ír (Dockerben nincs ilyen út, ott csendben kihagyja).
func selfHealPanelSync(port int, token string) {
	if port > 0 {
		if _, err := os.Stat("/home/ynm/public_html/config.php"); err == nil {
			if err := syncPanelAPIPort(fmt.Sprintf("%d", port)); err != nil {
				log.Printf("[YnMApI] panel API port szinkron hiba: %v", err)
			}
		}
	}
	if token != "" {
		if _, err := os.Stat("/home/ynm/panel-secrets.php"); err == nil {
			if err := syncPanelServiceToken(token); err != nil {
				log.Printf("[YnMApI] panel token szinkron hiba: %v", err)
			}
		}
		if _, err := os.Stat("/home/ynm/public_html/config.php"); err == nil {
			if err := syncPanelConfigToken(token); err != nil {
				log.Printf("[YnMApI] panel config token szinkron hiba: %v", err)
			}
		}
	}
}

func syncPanelConfigToken(token string) error {
	token = strings.Trim(strings.TrimSpace(token), "\"'")
	path := "/home/ynm/public_html/config.php"
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	re := regexp.MustCompile(`(BOT_API_SERVICE_TOKEN'\s*,\s*')[^']*(')`)
	if !re.Match(raw) {
		return nil // nincs ilyen sor, nem hiba
	}
	return writeFileInPlace(path, re.ReplaceAllString(string(raw), "${1}"+token+"${2}"))
}

func syncPanelAPIPort(port string) error {
	path := "/home/ynm/public_html/config.php"
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	re := regexp.MustCompile(`(BOT_API_URL'\s*,\s*'http://127\.0\.0\.1:)[0-9]+(/api')`)
	if !re.Match(raw) {
		return fmt.Errorf("panel API URL sor nem található")
	}
	return writeFileInPlace(path, re.ReplaceAllString(string(raw), "${1}"+port+"${2}"))
}
