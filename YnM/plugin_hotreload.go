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

package YnM

import (
	"fmt"
	"log"
	"strings"
)

// Hot plugin reload (Márkus, 2026-12-30): panel plugin kapcsoló
// bot-újraindítás nélkül lép életbe. Minden kapcsolható plugin
// factory-val regisztrálódik: bekapcsoláskor friss példány készül és
// indul, kikapcsoláskor Stop + regisztráció-törlés történik, így nem
// marad duplikált goroutine/ütemező. Az infrastruktúra jellegű
// pluginok (Discord/WhatsApp/BotManager/Debug/AutoTopic) őszintén
// restart-required jelzést adnak.

type hotInstance struct {
	plugins []Plugin
	start   func() error
	stop    func()
}

type hotFactory func() (*hotInstance, error)

type hotPlugin struct {
	key      string
	aliases  []string
	factory  hotFactory
	instance *hotInstance
	running  bool
	// effective: a factory által kívánt állapot a futó config alapján
	// (alias/subflag esetén nem egyenlő egyetlen kapcsolóval).
	effective func() bool
	// recreateOn: ezek a kulcsok változásakor a példány újraépül
	// (pl. enable_telegram -> latest_music adapter).
	recreateOn []string
}

// restartRequiredPlugins: ezek kikapcsolása/bekapcsolása futás közben
// nem biztonságos (kapcsolat/session/HTTP listener életciklus).
var restartRequiredPlugins = map[string]bool{
	"enable_discord":    true,
	"enable_whatsapp":   true,
	"enable_botmanager": true,
	"enable_debug":      true,
	"enable_autotopic":  true,
	"enable_autovoice":  true, // nincs külön implementáció
	"enable_mail":       true, // nincs külön implementáció
	"enable_xes0":       true, // nincs külön implementáció
}

// normalizePluginKey: parancs->plugin leképezés aliasai a config
// kulcsokra.
func normalizePluginKey(key string) string {
	switch strings.ToLower(strings.TrimSpace(key)) {
	case "enable_onthisday":
		return "enableonthisday"
	case "enable_youtube":
		return "enable_yt"
	case "enable_weekly_report":
		return "enable_weeklyreport"
	case "enable_joke":
		return "enable_vicc"
	case "enable_torrent_rss":
		return "enable_huntorrent"
	case "enable_extrigger":
		return "enable_extrigger"
	default:
		return strings.ToLower(strings.TrimSpace(key))
	}
}

func (pm *PluginManager) registerHot(key string, enabled bool, factory hotFactory) {
	pm.registerHotOpts(key, enabled, factory, nil, nil, nil)
}

func (pm *PluginManager) registerHotOpts(key string, enabled bool, factory hotFactory, aliases, recreateOn []string, effective func() bool) {
	pm.hotMu.Lock()
	defer pm.hotMu.Unlock()
	if pm.hot == nil {
		pm.hot = map[string]*hotPlugin{}
		pm.hotAliases = map[string]string{}
	}
	hp := &hotPlugin{key: key, factory: factory, aliases: aliases, recreateOn: recreateOn, effective: effective}
	pm.hot[key] = hp
	for _, a := range aliases {
		pm.hotAliases[a] = key
	}
	for _, r := range recreateOn {
		pm.hotAliases[r] = key
	}
	if enabled {
		if err := pm.startHotLocked(hp); err != nil {
			log.Printf("⚠️ Plugin hot-start hiba (%s): %v (kikapcsolva marad)", key, err)
		}
	}
}

func (pm *PluginManager) startHotLocked(hp *hotPlugin) error {
	if hp.running {
		return nil
	}
	inst, err := hp.factory()
	if err != nil {
		return err
	}
	if inst == nil {
		return fmt.Errorf("üres plugin példány")
	}
	for _, p := range inst.plugins {
		if p != nil {
			pm.manager.RegisterKeyed(hp.key, p)
		}
	}
	if inst.start != nil {
		if err := func() (err error) {
			defer func() {
				if r := recover(); r != nil {
					err = fmt.Errorf("start panic: %v", r)
				}
			}()
			return inst.start()
		}(); err != nil {
			for _, p := range inst.plugins {
				pm.manager.Unregister(p)
			}
			if inst.stop != nil {
				func() {
					defer func() { _ = recover() }()
					inst.stop()
				}()
			}
			return err
		}
	}
	hp.instance = inst
	hp.running = true
	return nil
}

func (pm *PluginManager) stopHotLocked(hp *hotPlugin) {
	if !hp.running || hp.instance == nil {
		hp.running = false
		hp.instance = nil
		return
	}
	inst := hp.instance
	hp.instance = nil
	hp.running = false
	// Előbb kivesszük a dispatchből, utána állítjuk le a háttérmunkát:
	// kikapcsolás után új üzenet már nem jut el a pluginhoz.
	for _, p := range inst.plugins {
		pm.manager.Unregister(p)
	}
	if inst.stop != nil {
		func() {
			defer func() {
				if r := recover(); r != nil {
					log.Printf("⚠️ Plugin hot-stop hiba (%s): %v", hp.key, r)
				}
			}()
			inst.stop()
		}()
	}
}

// ApplyPluginToggle a panel API callbackje: a config és a futó cfg már
// frissült, itt a tényleges plugin-életciklus vált. applied=false =
// mentve, de bot-újraindítás kell hozzá.
func (pm *PluginManager) ApplyPluginToggle(name string, enabled bool) (bool, error) {
	pm.hotMu.Lock()
	defer pm.hotMu.Unlock()
	if pm.hot == nil {
		pm.hot = map[string]*hotPlugin{}
		pm.hotAliases = map[string]string{}
	}
	hp, ok := pm.hot[name]
	if !ok {
		if target, isAlias := pm.hotAliases[name]; isAlias {
			hp, ok = pm.hot[target]
			if ok {
				// Subflag/alias változás: ha fut, újraépítjük az új
				// configgal; ha nem fut, a következő bekapcsolás már
				// az új értéket használja.
				want := enabled
				if hp.effective != nil {
					want = hp.effective()
				}
				if hp.running && want {
					pm.stopHotLocked(hp)
					if err := pm.startHotLocked(hp); err != nil {
						return false, err
					}
				} else if hp.running && !want {
					pm.stopHotLocked(hp)
				} else if !hp.running && want {
					if err := pm.startHotLocked(hp); err != nil {
						return false, err
					}
				}
				log.Printf("🔌 Plugin hot reload: %s -> %s (running=%v)", name, hp.key, hp.running)
				return true, nil
			}
		}
	}
	if !ok {
		if restartRequiredPlugins[name] {
			return false, nil
		}
		// Ismeretlen/nem regisztrált kulcs: ne állítsuk késznek.
		return false, nil
	}
	want := enabled
	if hp.effective != nil {
		want = hp.effective()
	}
	if want && !hp.running {
		if err := pm.startHotLocked(hp); err != nil {
			return false, err
		}
	} else if !want && hp.running {
		pm.stopHotLocked(hp)
	}
	log.Printf("🔌 Plugin hot reload: %s enabled=%v running=%v (restart nélkül)", name, enabled, hp.running)
	return true, nil
}

// PluginHotStatus: panel/API állapot-visszaolvasáshoz.
func (pm *PluginManager) PluginHotStatus(name string) (hot bool, running bool) {
	pm.hotMu.Lock()
	defer pm.hotMu.Unlock()
	if hp, ok := pm.hot[name]; ok {
		return true, hp.running
	}
	if target, ok := pm.hotAliases[name]; ok {
		if hp, ok := pm.hot[target]; ok {
			return true, hp.running
		}
	}
	return false, false
}

func (pm *PluginManager) stopAllHot() {
	pm.hotMu.Lock()
	defer pm.hotMu.Unlock()
	for _, hp := range pm.hot {
		pm.stopHotLocked(hp)
	}
}
