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
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	owner "git.ynm.hu/markus/YnM-Go/YnMAdmin"
)

// Slave bot uptime.ynm.hu heartbeat: ugyanaz a nyilvános API, mint a fő
// botnál (POST /api/register -> per-bot kulcs, POST /api/heartbeat Bearer
// kulccsal). Minden slave külön kulcsot kap, 0600 joggal mentve:
// data/.ynm_bot/uptime_api_key_<botnév>.txt
// Így a slave botok is megjelennek az uptime.ynm.hu listájában
// (nick, szerver, online/offline, típus, verzió, futási idő).
const (
	slaveUptimeAPI      = "https://uptime.ynm.hu/api"
	slaveUptimeInterval = 60 * time.Second
	slaveUptimeBotType  = "YnM-Go Slave"
	slaveUptimeOwner    = "Markus"
)

var uptimeKeyNameSanitizer = regexp.MustCompile(`[^A-Za-z0-9_-]+`)

func (sb *SlaveBot) uptimeKeyFile() string {
	if sb.uptimeKeyPath != "" {
		return sb.uptimeKeyPath
	}
	name := uptimeKeyNameSanitizer.ReplaceAllString(sb.config.Name, "_")
	if name == "" {
		name = "slave"
	}
	return filepath.Join("data", ".ynm_bot", "uptime_api_key_"+name+".txt")
}

// uptimePublicServer a nyilvánosan megjeleníthető szervercím.
// Belső IP sosem kerül ki: az YnM IRC belső címe a publikus nevén
// jelenik meg, más privát cím helyett a hálózat neve látszik.
func (sb *SlaveBot) uptimePublicServer() string {
	server := strings.TrimSpace(sb.config.Server)
	if server == "192.168.0.154" {
		return "irc.ynm.hu:6697"
	}
	if ip := net.ParseIP(server); ip != nil && (ip.IsPrivate() || ip.IsLoopback()) {
		if sb.config.Network != "" {
			return sb.config.Network
		}
		return "belső szerver"
	}
	if sb.config.Port > 0 {
		return fmt.Sprintf("%s:%d", server, sb.config.Port)
	}
	return server
}

func (sb *SlaveBot) uptimeRequest(path, apiKey string, payload map[string]interface{}) (map[string]interface{}, int, error) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, 0, err
	}
	base := os.Getenv("YNM_UPTIME_API_URL")
	if base == "" {
		base = slaveUptimeAPI
	}
	req, err := http.NewRequest("POST", strings.TrimSuffix(base, "/")+path, bytes.NewBuffer(raw))
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", fmt.Sprintf("YnMBot-Slave/%s", owner.YnMVersion))
	if apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}
	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	var out map[string]interface{}
	_ = json.Unmarshal(body, &out)
	return out, resp.StatusCode, nil
}

// uptimeLogOnce csak állapotváltozáskor logol, hogy hiba esetén ne
// spammelje a logot percenként ugyanazzal az üzenettel.
func (sb *SlaveBot) uptimeLogOnce(msg string) {
	if sb.uptimeLastErr == msg {
		return
	}
	sb.uptimeLastErr = msg
	log.Printf("[%s] 📊 %s", sb.config.Name, msg)
}

// handleUptimeVerifyResponse pending bizonyítást tárol és PM-et küld
// a verifier nicknek a slave saját IRC kapcsolatáról (relay nélkül).
// Csak API-tól kapott egyszeri kód + verifier nick alapján.
func (sb *SlaveBot) handleUptimeVerifyResponse(resp map[string]interface{}) {
	code, _ := resp["verify_code"].(string)
	verifier, _ := resp["verifier_nick"].(string)
	if code == "" || verifier == "" {
		return
	}
	expires := time.Now().Add(10 * time.Minute)
	if exp, ok := resp["verify_expires"].(float64); ok && exp > 0 {
		expires = time.Unix(int64(exp), 0)
	}
	sb.uptimeVerifyCode = code
	sb.uptimeVerifyNick = verifier
	sb.uptimeVerifyExpires = expires
	sb.uptimeVerifySent = time.Time{}
	log.Printf("[%s] 📊 Uptime nick bizonyítás pending, kód küldése privátban: %s", sb.config.Name, verifier)
	sb.sendUptimeVerifyPM()
}

func (sb *SlaveBot) sendUptimeVerifyPM() {
	if sb.uptimeVerifyCode == "" || sb.uptimeVerifyNick == "" || sb.ircClient == nil {
		return
	}
	if time.Now().After(sb.uptimeVerifyExpires) {
		sb.uptimeVerifyCode, sb.uptimeVerifyNick = "", ""
		return
	}
	if time.Since(sb.uptimeVerifySent) < 20*time.Second {
		return
	}
	sb.uptimeVerifySent = time.Now()
	sb.ircClient.SendMessageDirectNoRelay(sb.uptimeVerifyNick, "YnM-VERIFY "+sb.uptimeVerifyCode)
}

// ensureUptimeKey betölti a mentett API kulcsot, vagy regisztrálja a
// slave botot az uptime oldalra és elmenti a kulcsot (0600).
func (sb *SlaveBot) ensureUptimeKey() string {
	keyFile := sb.uptimeKeyFile()
	if data, err := os.ReadFile(keyFile); err == nil {
		if key := strings.TrimSpace(string(data)); key != "" {
			_ = os.Chmod(keyFile, 0600)
			return key
		}
	}
	resp, code, err := sb.uptimeRequest("/register", "", map[string]interface{}{
		"nick":       sb.config.Nickname,
		"owner":      slaveUptimeOwner,
		"irc_server": sb.uptimePublicServer(),
		"version":    owner.YnMVersion,
		"bot_type":   slaveUptimeBotType,
		"irc_tls":    sb.config.TLS,
	})
	if err != nil || code != http.StatusOK {
		sb.uptimeLogOnce(fmt.Sprintf("Uptime oldal regisztráció hiba (%d): %v", code, err))
		return ""
	}
	key, _ := resp["api_key"].(string)
	if key == "" {
		sb.uptimeLogOnce("Uptime oldal regisztráció: nincs API kulcs a válaszban")
		return ""
	}
	if err := os.MkdirAll(filepath.Dir(keyFile), 0755); err != nil {
		sb.uptimeLogOnce(fmt.Sprintf("Uptime API kulcs mappa hiba: %v", err))
		return key
	}
	if err := os.WriteFile(keyFile, []byte(key), 0600); err != nil {
		sb.uptimeLogOnce(fmt.Sprintf("Uptime API kulcs mentési hiba: %v", err))
	} else {
		_ = os.Chmod(keyFile, 0600)
	}
	sb.handleUptimeVerifyResponse(resp)
	log.Printf("[%s] 📊 Regisztrálva az uptime.ynm.hu oldalra (%s @ %s)",
		sb.config.Name, sb.config.Nickname, sb.uptimePublicServer())
	return key
}

// sendUptimeHeartbeat egy heartbeat küldése. Ha register=false és nincs
// mentett kulcs, nem regisztrál (leálláskor nem hoz létre új botot).
func (sb *SlaveBot) sendUptimeHeartbeat(connected, register bool) {
	var key string
	if register {
		key = sb.ensureUptimeKey()
	} else if data, err := os.ReadFile(sb.uptimeKeyFile()); err == nil {
		key = strings.TrimSpace(string(data))
	}
	if key == "" {
		return
	}
	// Valódi IRC nick pontos írásmóddal (001 alapján), nem config név.
	nick := sb.config.Nickname
	if sb.ircClient != nil && sb.ircClient.GetNick() != "" {
		nick = sb.ircClient.GetNick()
	}
	sb.sendUptimeVerifyPM()
	resp, code, err := sb.uptimeRequest("/heartbeat", key, map[string]interface{}{
		"nick":           nick,
		"uptime_seconds": int64(time.Since(sb.startTime).Seconds()),
		"version":        owner.YnMVersion,
		"irc_server":     sb.uptimePublicServer(),
		"owner":          slaveUptimeOwner,
		"connected":      connected,
		"bot_type":       slaveUptimeBotType,
		"irc_tls":        sb.config.TLS,
	})
	if code == http.StatusUnauthorized {
		// A kulcs már nem érvényes (pl. törölték az oldalon):
		// dobjuk el, a következő ciklusban újraregisztrálunk.
		_ = os.Remove(sb.uptimeKeyFile())
		sb.uptimeLogOnce("Uptime API kulcs érvénytelen, újraregisztráció a következő ciklusban")
		return
	}
	if err != nil || code != http.StatusOK {
		if code != http.StatusForbidden { // 403 = bizonyítás pending
			sb.uptimeLogOnce(fmt.Sprintf("Uptime oldal heartbeat hiba (%d): %v", code, err))
		}
		return
	}
	sb.handleUptimeVerifyResponse(resp)
	if _, pending := resp["pending_nick_change"]; !pending {
		sb.uptimeVerifyCode, sb.uptimeVerifyNick = "", ""
	}
	sb.uptimeLastErr = ""
	if !sb.uptimeLoggedOK {
		sb.uptimeLoggedOK = true
		log.Printf("[%s] 📊 Uptime heartbeat megy: %s @ %s (uptime.ynm.hu)",
			sb.config.Name, sb.config.Nickname, sb.uptimePublicServer())
	}
}

// uptimeHeartbeatLoop percenként jelenti a slave állapotát az
// uptime.ynm.hu oldalra, amíg a bot fut.
func (sb *SlaveBot) uptimeHeartbeatLoop() {
	// Rövid kezdeti késleltetés, hogy az IRC kapcsolat felálljon.
	for i := 0; i < 5 && sb.running; i++ {
		time.Sleep(time.Second)
	}
	for sb.running {
		connected := sb.ircClient != nil && sb.ircClient.IsRegistered()
		sb.sendUptimeHeartbeat(connected, true)
		for i := 0; i < int(slaveUptimeInterval/time.Second) && sb.running; i++ {
			time.Sleep(time.Second)
		}
	}
}
