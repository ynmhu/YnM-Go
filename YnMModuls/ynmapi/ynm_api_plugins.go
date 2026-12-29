// ==================================================
//
//	Szerzői jog © 2025 Markus (markus@ynm.hu)
//	https://ynm.hu   – főoldal
//	https://forum.ynm.hu   – hivatalos fórum
//	https://bot.ynm.hu     – bot oldala és dokumentáció
//
//	Minden jog fenntartva. A kód Markus tulajdona, tilos terjeszteni vagy
//	módosítani a szerző írásos engedélye nélkül.
//
//	Ez a fájl a YnM-Go IRC-bot rendszerének része.
//
// ==================================================
package ynmapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"reflect"
	"regexp"
	"sort"
	"strings"
)

// Plugin ki/be kapcsolás web panelről (admin/owner).
// Állapot forrása a config (YnMConfig/ynm.yaml plugins: enable_*),
// kapcsolás a configba ír; érvénybe bot újraindítás után lép.
var protectedPlugins = map[string]bool{
	"enable_ynmapi":  true, // panel API, kikapcsolva nem lehetne visszakapcsolni webről
	"enable_control": true, // !restart/!die vezérlés
	"enable_help":    true,
}

type pluginState struct {
	Name      string `json:"name"`
	Enabled   bool   `json:"enabled"`
	Protected bool   `json:"protected"`
}

func (p *YnMApiPlugin) pluginStates() []pluginState {
	var out []pluginState
	if p.cfg == nil {
		return out
	}
	v := reflect.ValueOf(p.cfg.Plugins)
	t := v.Type()
	for i := 0; i < t.NumField(); i++ {
		if v.Field(i).Kind() != reflect.Bool {
			continue
		}
		tag := strings.Split(t.Field(i).Tag.Get("yaml"), ",")[0]
		if tag == "" || tag == "-" {
			continue
		}
		out = append(out, pluginState{Name: tag, Enabled: v.Field(i).Bool(), Protected: protectedPlugins[tag]})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func setPluginInConfig(name string, enabled bool) error {
	if !regexp.MustCompile(`^[A-Za-z0-9_]+$`).MatchString(name) {
		return fmt.Errorf("érvénytelen plugin név")
	}
	const cfgPath = "YnMConfig/ynm.yaml"
	data, err := os.ReadFile(cfgPath)
	if err != nil {
		return err
	}
	val := "false"
	if enabled {
		val = "true"
	}
	re := regexp.MustCompile(`(?m)^(\s*` + regexp.QuoteMeta(name) + `:\s*)(true|false)`)
	if !re.Match(data) {
		return fmt.Errorf("plugin nem található a configban: %s", name)
	}
	// backup configról kapcsolás előtt; ha a backup nem sikerül, nem írunk
	if err := os.WriteFile(cfgPath+".bak-plugins", data, 0600); err != nil {
		return fmt.Errorf("backup nem sikerült, config változatlan: %w", err)
	}
	newData := re.ReplaceAll(data, []byte("${1}"+val))
	// Atomikus írás: temp fájl + fsync + rename, félbemaradt írás nem
	// hagyhat sérült configot.
	tmp, err := os.CreateTemp("YnMConfig", ".ynm.yaml.tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(newData); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(0600); err != nil {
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
	return os.Rename(tmpName, cfgPath)
}

func (p *YnMApiPlugin) handlePlugins(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	switch r.Method {
	case http.MethodGet:
		json.NewEncoder(w).Encode(map[string]interface{}{"success": true, "plugins": p.pluginStates()})
	case http.MethodPost:
		var req struct {
			Name    string `json:"name"`
			Enabled bool   `json:"enabled"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": "hibás kérés"})
			return
		}
		if protectedPlugins[req.Name] && !req.Enabled {
			w.WriteHeader(http.StatusForbidden)
			json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": "ez a plugin védett, webről nem kapcsolható ki"})
			return
		}
		known := false
		for _, ps := range p.pluginStates() {
			if ps.Name == req.Name {
				known = true
			}
		}
		if !known {
			w.WriteHeader(http.StatusNotFound)
			json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": "ismeretlen plugin"})
			return
		}
		if err := setPluginInConfig(req.Name, req.Enabled); err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": err.Error()})
			return
		}
		// futó config frissítése, hogy a lista azonnal az új állapotot mutassa
		p.configMutex.Lock()
		v := reflect.ValueOf(&p.cfg.Plugins).Elem()
		t := v.Type()
		for i := 0; i < t.NumField(); i++ {
			if strings.Split(t.Field(i).Tag.Get("yaml"), ",")[0] == req.Name && v.Field(i).CanSet() {
				v.Field(i).SetBool(req.Enabled)
			}
		}
		p.configMutex.Unlock()
		json.NewEncoder(w).Encode(map[string]interface{}{
			"success": true, "name": req.Name, "enabled": req.Enabled,
			"message": "Mentve. Érvénybe bot újraindítás után lép (!restart vagy panel bot vezérlés).",
		})
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}
