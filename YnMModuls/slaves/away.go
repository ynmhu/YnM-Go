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

package main

import (
	"log"
	"time"
)

// Master offline esetén a slave online marad IRC-n, de:
//   - azonnal silence: semmilyen üzenetet/parancsot nem dolgoz fel,
//     standalone választ sem küld;
//   - rövid türelmi idő után AWAY állapotba teszi magát;
//   - a master visszatérésekor az AWAY törlődik és újra dolgozik.
const masterOfflineAwayMessage = "YnM-Go is OFFLINE - Can't get any commands"

// setMasterOnline - master kapcsolat állapotának rögzítése és az
// away/silence állapot kapcsolása.
func (sb *SlaveBot) setMasterOnline(online bool) {
	was := sb.masterOnline.Swap(online)
	if online {
		sb.standalone = false
		if !was {
			log.Printf("[%s] 🟢 Master online - silence off, clearing AWAY", sb.config.Name)
		}
		sb.clearAway()
		// Master offline alatt esedékessé vált automode scanek
		// nem vesznek el: most ütemezzük őket újra.
		sb.drainPendingAutomodeRescans()
		return
	}

	sb.standalone = true
	if was {
		log.Printf("[%s] 🔴 Master OFFLINE - silence on (no commands processed), AWAY in %s if still offline",
			sb.config.Name, sb.awayGrace)
	}
	// Türelmi idő: gyors master restartnál ne villogjon az AWAY.
	// A silence viszont azonnal él, mert a masterOnline már false.
	go func() {
		time.Sleep(sb.awayGrace)
		if sb.running && !sb.masterOnline.Load() {
			sb.setAway()
		}
	}()
}

// masterIsOnline - feldolgozhat-e a slave üzeneteket/parancsokat.
func (sb *SlaveBot) masterIsOnline() bool {
	return sb.masterOnline.Load()
}

func (sb *SlaveBot) sendRawIRC(line string) {
	if sb.sendRawOverride != nil {
		_ = sb.sendRawOverride(line)
		return
	}
	if sb.ircClient != nil {
		_ = sb.ircClient.SendRaw(line)
	}
}

// setAway - IRC AWAY beállítása (csak egyszer, amíg offline a master).
func (sb *SlaveBot) setAway() {
	if sb.masterOnline.Load() {
		return
	}
	if sb.awaySet.Swap(true) {
		return
	}
	sb.sendRawIRC("AWAY :" + masterOfflineAwayMessage)
	log.Printf("[%s] 💤 AWAY set: %s", sb.config.Name, masterOfflineAwayMessage)
}

// clearAway - IRC AWAY törlése a master visszatérésekor.
func (sb *SlaveBot) clearAway() {
	if !sb.awaySet.Swap(false) {
		return
	}
	sb.sendRawIRC("AWAY")
	log.Printf("[%s] ☀️ AWAY cleared - master back online", sb.config.Name)
}

// reapplyAwayAfterIRCReconnect - IRC újracsatlakozás után az AWAY
// állapot visszaállítása, ha a master még mindig offline.
func (sb *SlaveBot) reapplyAwayAfterIRCReconnect() {
	if sb.masterOnline.Load() {
		return
	}
	// Új IRC kapcsolatnál a szerver nem ismeri a régi AWAY-t.
	sb.awaySet.Store(false)
	sb.setAway()
}
