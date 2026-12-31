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

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// UserLangFile tárolja a !lang paranccsal beállított felhasználói nyelveket
// (nick kisbetűvel -> "hu"|"ro"|"en"|"ru"|"de"). A !lang a DB users.lang mezőjét is
// frissíti, ha a felhasználónak van DB sora, de ez a fájl az elsődleges:
// a DB lang alapértéke 'en'/'En', ezért abból nem derül ki, hogy a
// felhasználó tényleg angolt választott-e.
// A panelen admin/owner által választott közös alapnyelv a
// data/default_lang.txt fájlban van; ha nincs érvényes érték, angol az alap.
const UserLangFile = "data/user_lang.json"
const DefaultLangFile = "data/default_lang.txt"

// DefaultLang az alapértelmezett felhasználói nyelv panelbeállítás nélkül.
const DefaultLang = "en"

// GlobalDefaultLang a panel/API által beállított közös bot-alapnyelv.
// Érvénytelen vagy hiányzó fájl esetén angol.
func GlobalDefaultLang() string {
	data, err := os.ReadFile(DefaultLangFile)
	if err == nil {
		if lang := NormalizeLang(string(data)); lang != "" {
			return lang
		}
	}
	return DefaultLang
}

// SetGlobalDefaultLang atomikusan menti a közös bot-alapnyelvet.
func SetGlobalDefaultLang(lang string) error {
	normalized := NormalizeLang(lang)
	if normalized == "" {
		return fmt.Errorf("invalid language: %s", lang)
	}
	userLangMu.Lock()
	defer userLangMu.Unlock()
	if dir := filepath.Dir(DefaultLangFile); dir != "." && dir != "" {
		if err := os.MkdirAll(dir, 0755); err != nil {
			return err
		}
	}
	tmpFile := DefaultLangFile + ".tmp"
	if err := os.WriteFile(tmpFile, []byte(normalized+"\n"), 0644); err != nil {
		return err
	}
	return os.Rename(tmpFile, DefaultLangFile)
}

var userLangMu sync.Mutex

// NormalizeLang egységesíti a nyelv kódot: "Hu"/"HU"/"hu" -> "hu".
// Ismeretlen értékre üres stringet ad.
func NormalizeLang(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "hu":
		return "hu"
	case "ro":
		return "ro"
	case "en":
		return "en"
	case "ru", "russian", "русский":
		return "ru"
	case "de", "german", "deutsch", "német":
		return "de"
	}
	return ""
}

// DBLangValue a DB users.lang mezőjében használt alak: "Hu"|"Ro"|"En"|"Ru"|"De".
func DBLangValue(lang string) string {
	switch NormalizeLang(lang) {
	case "hu":
		return "Hu"
	case "ro":
		return "Ro"
	case "en":
		return "En"
	case "ru":
		return "Ru"
	case "de":
		return "De"
	}
	return ""
}

func loadUserLangs() map[string]string {
	langs := make(map[string]string)
	data, err := os.ReadFile(UserLangFile)
	if err != nil {
		return langs
	}
	_ = json.Unmarshal(data, &langs)
	return langs
}

// StoredUserLang visszaadja a !lang-gal mentett nyelvet, ha van ilyen.
func StoredUserLang(nick string) (string, bool) {
	userLangMu.Lock()
	defer userLangMu.Unlock()
	lang, ok := loadUserLangs()[strings.ToLower(strings.TrimSpace(nick))]
	if !ok {
		return "", false
	}
	if normalized := NormalizeLang(lang); normalized != "" {
		return normalized, true
	}
	return "", false
}

// ResolveUserLang eldönti a felhasználó nyelvét:
//  1. a !lang-gal mentett érték (data/user_lang.json),
//  2. a DB users.lang mezője, ha az Hu/Ro (az En/en a DB alapértéke,
//     nem tekintjük tudatos választásnak),
//  3. a panelen beállított közös alapnyelv, ennek hiányában angol.
func ResolveUserLang(nick, dbLang string) string {
	if lang, ok := StoredUserLang(nick); ok {
		return lang
	}
	if normalized := NormalizeLang(dbLang); normalized == "hu" || normalized == "ro" || normalized == "ru" || normalized == "de" {
		return normalized
	}
	return GlobalDefaultLang()
}

// SetUserLang elmenti a felhasználó nyelvét a data/user_lang.json fájlba
// (atomikus írás: tmp fájl + rename).
func SetUserLang(nick, lang string) error {
	normalized := NormalizeLang(lang)
	if normalized == "" {
		return fmt.Errorf("invalid language: %s", lang)
	}
	key := strings.ToLower(strings.TrimSpace(nick))
	if key == "" {
		return fmt.Errorf("empty nick")
	}

	userLangMu.Lock()
	defer userLangMu.Unlock()

	langs := loadUserLangs()
	langs[key] = normalized

	data, err := json.MarshalIndent(langs, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')

	if dir := filepath.Dir(UserLangFile); dir != "." && dir != "" {
		if err := os.MkdirAll(dir, 0755); err != nil {
			return err
		}
	}
	tmpFile := UserLangFile + ".tmp"
	if err := os.WriteFile(tmpFile, data, 0644); err != nil {
		return err
	}
	return os.Rename(tmpFile, UserLangFile)
}

// T lefordít egy üzenetet a megadott nyelvre. Fallback sorrend:
// kért nyelv -> angol -> magyar -> maga a kulcs.
func T(lang string, key MessageKey, args ...interface{}) string {
	code := DBLangValue(lang)
	if code == "" {
		code = "En"
	}
	template, ok := Messages[code][key]
	if !ok || template == "" {
		template, ok = Messages["En"][key]
	}
	if !ok || template == "" {
		if code == "Hu" {
			template, ok = Messages["Hu"][key]
		}
	}
	if !ok || template == "" {
		return string(key)
	}
	if len(args) > 0 {
		return fmt.Sprintf(template, args...)
	}
	return template
}

// LangForNick returns the requester's language (stored !lang choice,
// otherwise the panel/global default, English fallback).
func LangForNick(nick string) string {
	return ResolveUserLang(nick, "")
}

// Pick returns the text in the requester's language.
// Fallback is English, never Hungarian for non-Hungarian users.
func Pick(lang, hu, ro, en, ru string, de ...string) string {
	switch NormalizeLang(lang) {
	case "hu":
		if hu != "" {
			return hu
		}
	case "ro":
		if ro != "" {
			return ro
		}
	case "ru":
		if ru != "" {
			return ru
		}
	case "de":
		if len(de) > 0 && de[0] != "" {
			return de[0]
		}
	}
	if en != "" {
		return en
	}
	return hu
}

// PickForNick is Pick with the language resolved from the nick.
func PickForNick(nick, hu, ro, en, ru string, de ...string) string {
	return Pick(LangForNick(nick), hu, ro, en, ru, de...)
}
