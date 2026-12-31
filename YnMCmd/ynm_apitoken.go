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

// Owner API token recovery (Márkus, 2026-12-30): if the panel loses
// the bot (service-token mismatch or API switched off), the owner can
// ask the bot itself for a fresh API token and type it into the
// panel (Bot vezérlés → API token beírása), which verifies it
// against the bot API and saves it as the panel service token.
//
// Safety: two-step confirmation like !die/!fb. !apitoken alone only
// issues a one-time code privately; the token is generated (rotated)
// and shown only after !apitoken <code> comes back in a private
// message / WhatsApp DM. A code typed in a channel/group burns the
// pending code and no token is issued. The token and the code are
// never logged; rotation also syncs the panel secret file when
// possible, so the panel usually sees the bot again immediately.
//
// !api status|on|off manages the enable_ynmapi switch in ynm.yaml.
// Turning it on also starts/reloads the API server without a bot
// restart when the plugin manager wired a start/reload callback;
// otherwise the reply says a restart (!restart) applies it.

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"git.ynm.hu/markus/YnM-Go/YnMIrC"
	"git.ynm.hu/markus/YnM-Go/YnMLang"
)

// Paths are variables so tests can point them at temp files; the
// live token/config is never touched by a test.
var (
	apiTokenConfigPath  = "YnMConfig/ynm-api.yaml"
	apiMainConfigPath   = "YnMConfig/ynm.yaml"
	apiPanelSecretsPath = "/home/ynm/panel-secrets.php"
)

// apiPick localizes a reply for the requesting owner nick.
func apiPick(nick, hu, ro, en, ru string, de ...string) string {
	return YnMLang.PickForNick(nick, hu, ro, en, ru, de...)
}

// --- small YAML helpers (section scalars only, comments preserved) ---

// yamlSectionValue returns key's scalar value inside a top-level
// section (two-space indented "key: value"), or "".
func yamlSectionValue(content, section, key string) string {
	inSection := false
	for _, line := range strings.Split(content, "\n") {
		if line == "" || line[0] == '#' {
			continue
		}
		if line[0] != ' ' && line[0] != '\t' {
			name := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(line), ":"))
			inSection = strings.EqualFold(name, section)
			continue
		}
		if !inSection {
			continue
		}
		trimmed := strings.TrimSpace(line)
		idx := strings.Index(trimmed, ":")
		if idx <= 0 || !strings.EqualFold(strings.TrimSpace(trimmed[:idx]), key) {
			continue
		}
		val := strings.TrimSpace(trimmed[idx+1:])
		val = strings.Trim(val, "\"'")
		if i := strings.Index(val, " #"); i >= 0 {
			val = strings.TrimSpace(val[:i])
		}
		return val
	}
	return ""
}

// yamlSetSectionValue replaces key's value inside section, or inserts
// it right after the section header. Other lines stay untouched.
func yamlSetSectionValue(content, section, key, value string) (string, error) {
	lines := strings.Split(content, "\n")
	inSection := false
	sectionLine := -1
	for i, line := range lines {
		if line == "" || line[0] == '#' {
			continue
		}
		if line[0] != ' ' && line[0] != '\t' {
			name := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(line), ":"))
			if inSection {
				break
			}
			if strings.EqualFold(name, section) {
				inSection = true
				sectionLine = i
			}
			continue
		}
		if !inSection {
			continue
		}
		trimmed := strings.TrimSpace(line)
		idx := strings.Index(trimmed, ":")
		if idx > 0 && strings.EqualFold(strings.TrimSpace(trimmed[:idx]), key) {
			indent := line[:len(line)-len(strings.TrimLeft(line, " \t"))]
			lines[i] = indent + key + ": " + value
			return strings.Join(lines, "\n"), nil
		}
	}
	if sectionLine < 0 {
		return "", fmt.Errorf("section %s not found", section)
	}
	insert := "    " + key + ": " + value
	lines = append(lines[:sectionLine+1], append([]string{insert}, lines[sectionLine+1:]...)...)
	return strings.Join(lines, "\n"), nil
}

// writeConfigAtomic writes content preserving the file mode.
func writeConfigAtomic(path, content string) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".ynm-tmp-*")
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
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}

// apiEnabledInConfig reads the enable_ynmapi switch from ynm.yaml.
func apiEnabledInConfig() (bool, error) {
	raw, err := os.ReadFile(apiMainConfigPath)
	if err != nil {
		return false, err
	}
	return strings.EqualFold(yamlSectionValue(string(raw), "Plugins", "enable_ynmapi"), "true"), nil
}

// apiPortInConfig reads the API port from ynm-api.yaml (0 if unset).
func apiPortInConfig() int {
	raw, err := os.ReadFile(apiTokenConfigPath)
	if err != nil {
		return 0
	}
	port, _ := strconv.Atoi(yamlSectionValue(string(raw), "ynm", "port"))
	return port
}

// setAPIEnabledInConfig flips enable_ynmapi in ynm.yaml.
func setAPIEnabledInConfig(enabled bool) error {
	raw, err := os.ReadFile(apiMainConfigPath)
	if err != nil {
		return err
	}
	content, err := yamlSetSectionValue(string(raw), "Plugins", "enable_ynmapi", strconv.FormatBool(enabled))
	if err != nil {
		return err
	}
	return writeConfigAtomic(apiMainConfigPath, content)
}

// rotateAPIToken generates a fresh master token, saves it to
// ynm-api.yaml (0600 preserved) and syncs the panel secret file.
// Returns the new token and whether the panel sync succeeded. The
// token is returned to the caller only; never log it.
func rotateAPIToken() (string, bool, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", false, err
	}
	token := hex.EncodeToString(buf)
	raw, err := os.ReadFile(apiTokenConfigPath)
	if err != nil {
		return "", false, err
	}
	content, err := yamlSetSectionValue(string(raw), "ynm", "master_token", token)
	if err != nil {
		return "", false, err
	}
	if err := writeConfigAtomic(apiTokenConfigPath, content); err != nil {
		return "", false, err
	}
	return token, syncPanelSecretToken(token) == nil, nil
}

var panelSecretTokenRe = regexp.MustCompile(`(YNM_PANEL_SERVICE_TOKEN'\s*,\s*')[^']*(')`)

// syncPanelSecretToken writes the token into panel-secrets.php in
// place (inode/permissions preserved).
func syncPanelSecretToken(token string) error {
	raw, err := os.ReadFile(apiPanelSecretsPath)
	if err != nil {
		return err
	}
	if !panelSecretTokenRe.Match(raw) {
		return fmt.Errorf("panel token line not found")
	}
	updated := panelSecretTokenRe.ReplaceAllString(string(raw), "${1}"+token+"${2}")
	f, err := os.OpenFile(apiPanelSecretsPath, os.O_WRONLY|os.O_TRUNC, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.WriteString(updated)
	return err
}

// handleAPIToken runs the two-step !apitoken flow. The caller has
// already verified owner role; the reply is always delivered
// privately by the dispatch (alwaysPrivateCommands + WhatsApp DM).
func (p *ControlPlugin) handleAPIToken(msg YnMIrC.Message, nick, hostmask, codeArg string) string {
	if p.apiToken == nil {
		p.apiToken = newDieConfirmer()
	}
	identity := dieIdentity(msg, nick, hostmask)
	private := isPrivateDieContext(msg, "")

	if codeArg == "" {
		code, err := p.apiToken.issue(identity)
		if err != nil {
			return apiPick(nick,
				"🔴 Nem sikerült megerősítő kódot készíteni, token nem készült.",
				"🔴 Nu s-a putut genera codul de confirmare, nu s-a creat token.",
				"🔴 Could not generate a confirmation code, no token was created.",
				"🔴 Не удалось создать код подтверждения, токен не создан.", "🔴 Bestätigungscode konnte nicht erzeugt werden, es wurde kein Token erstellt.")
		}
		return apiPick(nick,
			fmt.Sprintf("🔑 Új API tokent kérsz a panelhez. A régi token érvénytelen lesz. Megerősítéshez írd vissza PRIVÁTBA %d percen belül: !apitoken %s", int(dieCodeTTL.Minutes()), code),
			fmt.Sprintf("🔑 Cerere token API nou pentru panou. Tokenul vechi devine invalid. Pentru confirmare scrie ÎN PRIVAT în %d minute: !apitoken %s", int(dieCodeTTL.Minutes()), code),
			fmt.Sprintf("🔑 You requested a new API token for the panel. The old token will stop working. To confirm, send PRIVATELY within %d minutes: !apitoken %s", int(dieCodeTTL.Minutes()), code),
			fmt.Sprintf("🔑 Запрошен новый API-токен для панели. Старый перестанет работать. Для подтверждения отправь ЛИЧНО в течение %d минут: !apitoken %s", int(dieCodeTTL.Minutes()), code), fmt.Sprintf("🔑 Du hast ein neues API-Token für das Panel angefordert. Das alte Token wird nicht mehr funktionieren. Zum Bestätigen sende PRIVAT innerhalb von %d Minuten: !apitoken %s", int(dieCodeTTL.Minutes()), code))
	}

	// A code typed in a channel/group is exposed: burn it.
	if !private {
		p.apiToken.invalidate()
		return apiPick(nick,
			"⛔ A megerősítő kódot csak privátban fogadom el. A kód érvénytelenítve, token nem készült. Kérj újat: !apitoken",
			"⛔ Codul de confirmare este acceptat doar în privat. Codul a fost invalidat, nu s-a creat token. Cere unul nou: !apitoken",
			"⛔ The confirmation code is only accepted privately. The code was invalidated, no token was created. Request a new one: !apitoken",
			"⛔ Код подтверждения принимается только лично. Код аннулирован, токен не создан. Запроси новый: !apitoken", "⛔ Der Bestätigungscode wird nur privat akzeptiert. Der Code wurde ungültig gemacht, es wurde kein Token erstellt. Fordere einen neuen an: !apitoken")
	}

	switch p.apiToken.confirm(identity, codeArg) {
	case dieConfirmed:
		rotate := p.apiRotate
		if rotate == nil {
			rotate = rotateAPIToken
		}
		token, panelSynced, err := rotate()
		if err != nil {
			return apiPick(nick,
				"🔴 Token mentése sikertelen, a régi token maradt érvényben.",
				"🔴 Salvarea tokenului a eșuat, tokenul vechi rămâne valabil.",
				"🔴 Saving the token failed, the old token is still valid.",
				"🔴 Не удалось сохранить токен, старый остаётся действительным.", "🔴 Das Speichern des Tokens ist fehlgeschlagen, das alte Token ist noch gültig.")
		}
		// Running API server must pick up the new token without restart.
		reloaded := false
		if p.apiReload != nil && p.apiReload() == nil {
			reloaded = true
		}
		syncNote := apiPick(nick,
			"Panel secret szinkronizálva, a panelnek látnia kell a botot.",
			"Secretul panoului sincronizat, panoul ar trebui să vadă botul.",
			"Panel secret synced, the panel should see the bot again.",
			"Секрет панели синхронизирован, панель должна снова видеть бота.", "Panel-Geheimnis synchronisiert, das Panel sollte den Bot wieder sehen.")
		if !panelSynced {
			syncNote = apiPick(nick,
				"Panel secret szinkron nem sikerült: írd be a tokent panelen (Bot vezérlés → API token beírása).",
				"Sincronizarea secretului panoului a eșuat: introdu tokenul în panou (Bot vezérlés → API token beírása).",
				"Panel secret sync failed: enter the token in the panel (Bot vezérlés → API token beírása).",
				"Синхронизация секрета панели не удалась: введи токен в панели (Bot vezérlés → API token beírása).", "Synchronisierung des Panel-Geheimnisses fehlgeschlagen: Gib das Token im Panel ein (Bot vezérlés → API token beírása).")
		}
		reloadNote := ""
		if !reloaded {
			reloadNote = apiPick(nick,
				" Ha a panel még nem látja, indítsd újra a botot: !restart (vagy !api on, ha ki volt kapcsolva).",
				" Dacă panoul încă nu-l vede, repornește botul: !restart (sau !api on, dacă era oprit).",
				" If the panel still cannot see it, restart the bot: !restart (or !api on if it was off).",
				" Если панель всё ещё не видит, перезапусти бота: !restart (или !api on, если был выключен).", " Wenn das Panel ihn immer noch nicht sehen kann, starte den Bot neu: !restart (oder !api on, falls er aus war).")
		}
		return apiPick(nick,
			fmt.Sprintf("🔑 Új API token (csak neked, privátban):\n%s\n%s%s", token, syncNote, reloadNote),
			fmt.Sprintf("🔑 Token API nou (doar pentru tine, în privat):\n%s\n%s%s", token, syncNote, reloadNote),
			fmt.Sprintf("🔑 New API token (only for you, privately):\n%s\n%s%s", token, syncNote, reloadNote),
			fmt.Sprintf("🔑 Новый API-токен (только тебе, лично):\n%s\n%s%s", token, syncNote, reloadNote), fmt.Sprintf("🔑 Neues API-Token (nur für dich, privat):\n%s\n%s%s", token, syncNote, reloadNote))
	case dieExpired:
		return apiPick(nick,
			"⏰ A megerősítő kód lejárt, token nem készült. Kérj újat: !apitoken",
			"⏰ Codul de confirmare a expirat, nu s-a creat token. Cere unul nou: !apitoken",
			"⏰ The confirmation code expired, no token was created. Request a new one: !apitoken",
			"⏰ Код подтверждения истёк, токен не создан. Запроси новый: !apitoken", "⏰ Der Bestätigungscode ist abgelaufen, es wurde kein Token erstellt. Fordere einen neuen an: !apitoken")
	case dieTooManyAttempts:
		return apiPick(nick,
			"⛔ Túl sok hibás kód, a kód érvénytelenítve. Token nem készült. Kérj újat: !apitoken",
			"⛔ Prea multe coduri greșite, codul a fost invalidat. Nu s-a creat token. Cere unul nou: !apitoken",
			"⛔ Too many wrong codes, the code was invalidated. No token was created. Request a new one: !apitoken",
			"⛔ Слишком много неверных кодов, код аннулирован. Токен не создан. Запроси новый: !apitoken", "⛔ Zu viele falsche Codes, der Code wurde ungültig gemacht. Es wurde kein Token erstellt. Fordere einen neuen an: !apitoken")
	case dieWrongCode:
		return apiPick(nick,
			"⛔ Hibás kód, token nem készült.",
			"⛔ Cod greșit, nu s-a creat token.",
			"⛔ Wrong code, no token was created.",
			"⛔ Неверный код, токен не создан.", "⛔ Falscher Code, es wurde kein Token erstellt.")
	default:
		return apiPick(nick,
			"⛔ Nincs érvényes megerősítő kód. Előbb küldd: !apitoken",
			"⛔ Nu există cod de confirmare valid. Trimite mai întâi: !apitoken",
			"⛔ No valid confirmation code. Send !apitoken first.",
			"⛔ Нет действительного кода подтверждения. Сначала отправь: !apitoken", "⛔ Kein gültiger Bestätigungscode. Sende zuerst !apitoken.")
	}
}

// handleAPICommand runs !api status|on|off. Owner verified by caller.
func (p *ControlPlugin) handleAPICommand(msg YnMIrC.Message, nick, arg string) string {
	enabled, err := apiEnabledInConfig()
	if err != nil {
		return apiPick(nick,
			"🔴 API config nem olvasható.",
			"🔴 Configul API nu poate fi citit.",
			"🔴 API config cannot be read.",
			"🔴 Не удалось прочитать конфиг API.", "🔴 API-Konfiguration kann nicht gelesen werden.")
	}
	running := p.apiRunning != nil && p.apiRunning()
	port := apiPortInConfig()

	switch strings.ToLower(strings.TrimSpace(arg)) {
	case "", "status":
		state := apiPick(nick, "kikapcsolva", "oprit", "off", "выключен", "aus")
		if enabled {
			state = apiPick(nick, "bekapcsolva", "pornit", "on", "включён", "an")
		}
		runState := apiPick(nick, "nem fut", "nu rulează", "not running", "не запущен", "läuft nicht")
		if running {
			runState = apiPick(nick, "fut", "rulează", "running", "запущен", "läuft")
		}
		return apiPick(nick,
			fmt.Sprintf("🔌 API: configban %s, szerver %s (port %d). Használat: !api on | !api off | !api status | !apitoken", state, runState, port),
			fmt.Sprintf("🔌 API: în config %s, server %s (port %d). Utilizare: !api on | !api off | !api status | !apitoken", state, runState, port),
			fmt.Sprintf("🔌 API: %s in config, server %s (port %d). Usage: !api on | !api off | !api status | !apitoken", state, runState, port),
			fmt.Sprintf("🔌 API: в конфиге %s, сервер %s (порт %d). Использование: !api on | !api off | !api status | !apitoken", state, runState, port), fmt.Sprintf("🔌 API: %s in der Konfiguration, Server %s (Port %d). Verwendung: !api on | !api off | !api status | !apitoken", state, runState, port))
	case "on", "be", "bekapcsol":
		if err := setAPIEnabledInConfig(true); err != nil {
			return apiPick(nick,
				"🔴 API bekapcsolás mentése sikertelen.",
				"🔴 Salvarea pornirii API a eșuat.",
				"🔴 Saving API enable failed.",
				"🔴 Не удалось сохранить включение API.", "🔴 Speichern der API-Aktivierung fehlgeschlagen.")
		}
		if running {
			if p.apiReload != nil {
				_ = p.apiReload()
			}
			return apiPick(nick,
				fmt.Sprintf("✅ API bekapcsolva configban, szerver fut (port %d). Panelnek látnia kell a botot.", port),
				fmt.Sprintf("✅ API pornit în config, serverul rulează (port %d). Panoul ar trebui să vadă botul.", port),
				fmt.Sprintf("✅ API enabled in config, server running (port %d). The panel should see the bot.", port),
				fmt.Sprintf("✅ API включён в конфиге, сервер запущен (порт %d). Панель должна видеть бота.", port), fmt.Sprintf("✅ API in der Konfiguration aktiviert, Server läuft (Port %d). Das Panel sollte den Bot sehen.", port))
		}
		if p.apiStart != nil {
			if err := p.apiStart(); err == nil {
				return apiPick(nick,
					fmt.Sprintf("✅ API bekapcsolva és elindítva restart nélkül (port %d). Panelnek látnia kell a botot.", port),
					fmt.Sprintf("✅ API pornit și început fără restart (port %d). Panoul ar trebui să vadă botul.", port),
					fmt.Sprintf("✅ API enabled and started without restart (port %d). The panel should see the bot.", port),
					fmt.Sprintf("✅ API включён и запущен без перезапуска (порт %d). Панель должна видеть бота.", port), fmt.Sprintf("✅ API aktiviert und ohne Neustart gestartet (Port %d). Das Panel sollte den Bot sehen.", port))
			}
		}
		return apiPick(nick,
			"✅ API bekapcsolva configban, de szerver most nem fut. Érvényesítés: !restart",
			"✅ API pornit în config, dar serverul nu rulează acum. Aplicare: !restart",
			"✅ API enabled in config, but the server is not running now. Apply with: !restart",
			"✅ API включён в конфиге, но сервер сейчас не запущен. Применить: !restart", "✅ API in der Konfiguration aktiviert, aber der Server läuft jetzt nicht. Anwenden mit: !restart")
	case "off", "ki", "kikapcsol":
		if err := setAPIEnabledInConfig(false); err != nil {
			return apiPick(nick,
				"🔴 API kikapcsolás mentése sikertelen.",
				"🔴 Salvarea opririi API a eșuat.",
				"🔴 Saving API disable failed.",
				"🔴 Не удалось сохранить выключение API.", "🔴 Speichern der API-Deaktivierung fehlgeschlagen.")
		}
		if running && p.apiStop != nil && p.apiStop() == nil {
			return apiPick(nick,
				"🛑 API kikapcsolva és szerver leállítva. Vissza: !api on",
				"🛑 API oprit și server oprit. Înapoi: !api on",
				"🛑 API disabled and server stopped. Back with: !api on",
				"🛑 API выключен и сервер остановлен. Вернуть: !api on", "🛑 API deaktiviert und Server gestoppt. Zurück mit: !api on")
		}
		return apiPick(nick,
			"🛑 API kikapcsolva configban. Érvényesítés: !restart (vissza: !api on)",
			"🛑 API oprit în config. Aplicare: !restart (înapoi: !api on)",
			"🛑 API disabled in config. Apply with: !restart (back with: !api on)",
			"🛑 API выключен в конфиге. Применить: !restart (вернуть: !api on)", "🛑 API in der Konfiguration deaktiviert. Anwenden mit: !restart (zurück mit: !api on)")
	default:
		return apiPick(nick,
			"Használat: !api on | !api off | !api status",
			"Utilizare: !api on | !api off | !api status",
			"Usage: !api on | !api off | !api status",
			"Использование: !api on | !api off | !api status", "Verwendung: !api on | !api off | !api status")
	}
}
