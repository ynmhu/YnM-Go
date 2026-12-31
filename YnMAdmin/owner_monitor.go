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

package owner

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	//	"reflect"
	"git.ynm.hu/markus/YnM-Go/YnMConfig"
	"git.ynm.hu/markus/YnM-Go/YnMDb"
	_ "git.ynm.hu/markus/YnM-Go/YnMLang"
	"strings"
	"sync"
	"time"
)

const (
	API_BASE_URL = "https://ynm-go.ynm.hu/ynm/api"
	// Ha a bot ugyanazon a gépen fut, mint a weboldal, a publikus cím
	// belülről nem érhető el (nincs 443-as listener) — ilyenkor helyi cím.
	API_LOCAL_URL      = "http://127.0.0.1/ynm/api"
	HEARTBEAT_INTERVAL = 60 * time.Second
	REQUEST_TIMEOUT    = 15 * time.Second
	MAX_RETRIES        = 3
	RETRY_DELAY        = 15 * time.Second
)

var YnMVersion string = "YnM-Go v1.0.40.98"

type BotData struct {
	BotUUID   string `json:"bot_uuid"`
	Nick      string `json:"nick"`
	Uptime    int64  `json:"uptime"`
	Version   string `json:"version,omitempty"`
	IRCServer string `json:"irc_server,omitempty"`
	Runner    string `json:"runner,omitempty"`
	Country   string `json:"country,omitempty"`
}

// API Response struktúra
type APIResponse struct {
	Message string `json:"message,omitempty"`
	Status  string `json:"status,omitempty"`
	Error   string `json:"error,omitempty"`
}

// Bot monitoring manager
type BotMonitor struct {
	apiBaseURL string
	uuid       string
	startTime  time.Time
	version    string
	client     *http.Client
	configPath string
	apiSecret  string
	mu         sync.RWMutex
	ctx        context.Context
	cancel     context.CancelFunc
	logger     *log.Logger
	// nickProvider a valódi IRC nick pontos írásmódját adja (001 alapján).
	nickProvider   func() string
	pmSender       func(nick, text string)
	verifyCode     string
	verifyNick     string
	verifyExpires  time.Time
	verifyLastSent time.Time
}

// SetNickProvider beállítja a valódi IRC nick forrását a heartbeathez.
func (bm *BotMonitor) SetNickProvider(fn func() string) {
	bm.mu.Lock()
	defer bm.mu.Unlock()
	bm.nickProvider = fn
}

// SetPMSender beállítja a privát IRC üzenetküldőt uptime bizonyításhoz.
func (bm *BotMonitor) SetPMSender(fn func(nick, text string)) {
	bm.mu.Lock()
	defer bm.mu.Unlock()
	bm.pmSender = fn
}

// handleVerifyResponse pending bizonyítást tárol és azonnal PM-et küld
// a verifier nicknek a bot saját IRC kapcsolatáról. Csak az API-tól
// kapott egyszeri kód + verifier nick alapján; idegen privátra a bot
// nem reagál, kód logba/relayre nem kerül.
func (bm *BotMonitor) handleVerifyResponse(resp map[string]interface{}) {
	code, _ := resp["verify_code"].(string)
	verifier, _ := resp["verifier_nick"].(string)
	if code == "" || verifier == "" {
		return
	}
	expires := time.Now().Add(10 * time.Minute)
	if exp, ok := resp["verify_expires"].(float64); ok && exp > 0 {
		expires = time.Unix(int64(exp), 0)
	}
	bm.mu.Lock()
	bm.verifyCode = code
	bm.verifyNick = verifier
	bm.verifyExpires = expires
	bm.verifyLastSent = time.Time{}
	bm.mu.Unlock()
	bm.logger.Printf("📊 Uptime nick bizonyítás pending, kód küldése privátban: %s", verifier)
	bm.sendVerifyPM()
}

// sendVerifyPM elküldi a kódot, ha pending bizonyítás él. Verifier
// esetleg még nem csatlakozott: heartbeat ciklusban újrapróbáljuk.
func (bm *BotMonitor) sendVerifyPM() {
	bm.mu.Lock()
	code, verifier, expires, last := bm.verifyCode, bm.verifyNick, bm.verifyExpires, bm.verifyLastSent
	sender := bm.pmSender
	if code == "" || verifier == "" || sender == nil || time.Now().After(expires) {
		if code != "" && time.Now().After(expires) {
			bm.verifyCode, bm.verifyNick = "", ""
		}
		bm.mu.Unlock()
		return
	}
	if time.Since(last) < 20*time.Second {
		bm.mu.Unlock()
		return
	}
	bm.verifyLastSent = time.Now()
	bm.mu.Unlock()
	sender(verifier, "YnM-VERIFY "+code)
}

func (bm *BotMonitor) clearVerify() {
	bm.mu.Lock()
	bm.verifyCode, bm.verifyNick = "", ""
	bm.mu.Unlock()
}
func (bm *BotMonitor) generateBotIdentifier() string {
	nick, ircServer, runner, _ := bm.getCurrentConfigData()
	absConfigPath, _ := filepath.Abs(bm.configPath)
	identifier := fmt.Sprintf("%s_%s_%s_%s",
		nick,
		strings.ReplaceAll(ircServer, ":", "_"),
		runner,
		strings.ReplaceAll(absConfigPath, string(filepath.Separator), "_"))
	identifier = strings.ReplaceAll(identifier, ".", "_")
	identifier = strings.ReplaceAll(identifier, "/", "_")
	identifier = strings.ReplaceAll(identifier, "\\", "_")
	identifier = strings.ReplaceAll(identifier, " ", "_")

	// Hossz korlátozása
	if len(identifier) > 50 {
		identifier = identifier[:50]
	}

	return identifier
}

func (bm *BotMonitor) loadAPISecret() string {
	// 1. Környezeti változó (globális)
	if secret := os.Getenv("YNM_API_SECRET"); secret != "" {
		bm.logger.Println("API secret betöltve környezeti változóból")
		return secret
	}

	// 2. Bot-specifikus környezeti változó (UUID alapján, ha már van)
	if bm.uuid != "" {
		envVar := fmt.Sprintf("YNM_API_SECRET_%s", strings.ReplaceAll(bm.uuid, "-", "_"))
		if secret := os.Getenv(envVar); secret != "" {
			bm.logger.Printf("API secret betöltve bot-specifikus környezeti változóból: %s", envVar)
			return secret
		}
	}

	// 3. Config fájlból (.ynm_bot/api_secret.txt)
	homeDir, _ := os.UserHomeDir()
	if homeDir == "" {
		homeDir = "."
	}
	secretFile := filepath.Join("data", ".ynm_bot", "api_secret.txt")
	if data, err := os.ReadFile(secretFile); err == nil {
		secret := strings.TrimSpace(string(data))
		if secret != "" {
			bm.logger.Println("API secret betöltve config fájlból")
			return secret
		}
	}

	// 4. Bot-specifikus config fájl
	if bm.uuid != "" {
		botSecretFile := filepath.Join("data", ".ynm_bot", fmt.Sprintf("api_secret_%s.txt", bm.uuid))
		if data, err := os.ReadFile(botSecretFile); err == nil {
			secret := strings.TrimSpace(string(data))
			if secret != "" {
				bm.logger.Printf("API secret betöltve bot-specifikus fájlból: %s", botSecretFile)
				return secret
			}
		}
	}

	return ""
}

// Új monitor létrehozása
func NewBotMonitor(configPath string) *BotMonitor {
	ctx, cancel := context.WithCancel(context.Background())

	// Biztonságos HTTP kliens TLS konfigurációval
	client := &http.Client{
		Timeout: REQUEST_TIMEOUT,
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{
				InsecureSkipVerify: false, // Biztonság kedvéért
			},
		},
	}

	apiBase := os.Getenv("YNM_MONITOR_API_URL")
	if apiBase == "" {
		apiBase = API_BASE_URL
	}

	monitor := &BotMonitor{
		apiBaseURL: strings.TrimSuffix(apiBase, "/"),
		configPath: configPath,
		startTime:  time.Now(),
		version:    YnMVersion,
		client:     client,
		ctx:        ctx,
		cancel:     cancel,
		logger:     log.New(os.Stdout, "[Monitor] ", log.LstdFlags),
	}

	// UUID betöltése vagy generálása (API secret előtt!)
	if err := monitor.loadOrGenerateUUID(); err != nil {
		monitor.logger.Printf("UUID hiba: %v", err)
	}

	// API secret betöltése több forrásból
	monitor.apiSecret = monitor.loadAPISecret()
	if monitor.apiSecret == "" {
		monitor.logger.Println("⚠️ API secret nincs beállítva (env: YNM_API_SECRET vagy data/.ynm_bot/api_secret.txt) – monitor heartbeat auth nélkül megy")
	}

	return monitor
}

// Graceful shutdown
func (bm *BotMonitor) Shutdown() {
	bm.cancel()
	bm.logger.Println("Monitoring leállítva")
}

func (bm *BotMonitor) getCurrentConfigData() (nick, ircServer, runner, country string) {
	// Alapértelmezett értékek
	nick = "YnM-Go"
	ircServer = "ynm.hu:6667"
	runner = "YnM"
	country = "HU"

	// Config újratöltése
	cfg, err := YnMConfig.Load(bm.configPath)
	if err != nil {
		bm.logger.Printf("Config betöltési hiba: %v", err)
		return
	}

	if cfg != nil {
		if cfg.NickName != "" {
			nick = cfg.NickName
		}

		if cfg.Server != "" {
			server := cfg.Server
			var port string
			if cfg.UseTLS {
				port = cfg.TLSPort
				if port == "" {
					port = "6697"
				}
			} else {
				port = cfg.Port
				if port == "" {
					port = "6667"
				}
			}
			ircServer = server + ":" + port
		}

		// 🔹 Runner felülírás az adatbázisból
		if dbConn, err := YnMDb.NewAdminDB(); err == nil {
			defer dbConn.Close()

			if ownerNick, err := dbConn.GetAnyownerNick(); err == nil && ownerNick != "" {
				runner = ownerNick
			} else if cfg.UserName != "" {
				runner = cfg.UserName
			}
		} else {
			bm.logger.Printf("DB kapcsolat hiba Runner lekéréshez: %v", err)
			if cfg.UserName != "" {
				runner = cfg.UserName
			}
		}

		if envCountry := os.Getenv("YNM_COUNTRY"); envCountry != "" {
			country = envCountry
		}
	}

	//bm.logger.Printf("Friss config adatok: nick=%s, server=%s, runner=%s, country=%s",
	//    nick, ircServer, runner, country)

	return
}

func (bm *BotMonitor) loadOrGenerateUUID() error {
	configDir := filepath.Join("data", ".ynm_bot")

	// Bot-specifikus UUID fájl név generálása a config alapján
	botIdentifier := bm.generateBotIdentifier()
	uuidFile := filepath.Join(configDir, fmt.Sprintf("bot_uuid_%s.txt", botIdentifier))

	// Könyvtár létrehozása
	if err := os.MkdirAll(configDir, 0755); err != nil {
		return fmt.Errorf("config könyvtár létrehozási hiba: %v", err)
	}

	//bm.logger.Printf("UUID fájl: %s", uuidFile)
	//bm.logger.Printf("Bot azonosító: %s", botIdentifier)

	// UUID betöltése
	if data, err := os.ReadFile(uuidFile); err == nil {
		uuid := strings.TrimSpace(string(data))
		if len(uuid) > 0 {
			bm.mu.Lock()
			bm.uuid = uuid
			bm.mu.Unlock()
			//bm.logger.Printf("UUID betöltve: %s", uuid)
			return nil
		}
	}

	// Új UUID generálása
	newUUID := generateUUID()

	if err := os.WriteFile(uuidFile, []byte(newUUID), 0644); err != nil {
		return fmt.Errorf("UUID mentési hiba: %v", err)
	}

	bm.mu.Lock()
	bm.uuid = newUUID
	bm.mu.Unlock()

	bm.logger.Printf("Új UUID generálva és mentve: %s", newUUID)
	return nil
}

// UUID generátor - javított
func generateUUID() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		// Fallback timestamp alapú UUID ha a random nem működik
		now := time.Now().UnixNano()
		return fmt.Sprintf("fallback-%x", now)
	}
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

// HTTP kérés küldése - retry mechanizmussal
func (bm *BotMonitor) sendRequest(endpoint string, data BotData) error {
	jsonData, err := json.Marshal(data)
	if err != nil {
		return fmt.Errorf("JSON marshaling hiba: %v", err)
	}

	bm.mu.RLock()
	baseURL := bm.apiBaseURL
	bm.mu.RUnlock()
	url := baseURL + endpoint

	// Retry mechanizmus
	for attempt := 1; attempt <= MAX_RETRIES; attempt++ {
		select {
		case <-bm.ctx.Done():
			return fmt.Errorf("kérés megszakítva")
		default:
		}

		req, err := http.NewRequestWithContext(bm.ctx, "POST", url, bytes.NewBuffer(jsonData))
		if err != nil {
			return fmt.Errorf("HTTP request hiba: %v", err)
		}

		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+bm.apiSecret)
		req.Header.Set("User-Agent", fmt.Sprintf("YnMBot-Monitor/%s", bm.version))

		resp, err := bm.client.Do(req)
		if err != nil {
			// Publikus cím nem elérhető belülről: próbáljuk a helyi címet,
			// és ha működik, maradjon is az (nincs percenkénti spam).
			if baseURL != API_LOCAL_URL && os.Getenv("YNM_MONITOR_API_URL") == "" {
				bm.mu.Lock()
				bm.apiBaseURL = API_LOCAL_URL
				bm.mu.Unlock()
				bm.logger.Printf("Monitor API nem elérhető (%s), átváltás helyi címre: %s", baseURL, API_LOCAL_URL)
				return bm.sendRequest(endpoint, data)
			}
			if attempt < MAX_RETRIES {
				time.Sleep(RETRY_DELAY * time.Duration(attempt))
				continue
			}
			return fmt.Errorf("HTTP kérés hiba %d kísérlet után: %v", MAX_RETRIES, err)
		}

		body, err := io.ReadAll(resp.Body)
		resp.Body.Close()

		if err != nil {
			bm.logger.Printf("Válasz olvasási hiba (kísérlet %d/%d): %v", attempt, MAX_RETRIES, err)
			if attempt < MAX_RETRIES {
				time.Sleep(RETRY_DELAY * time.Duration(attempt))
				continue
			}
			return fmt.Errorf("válasz olvasási hiba: %v", err)
		}

		if resp.StatusCode >= 400 {
			var apiResp APIResponse
			if json.Unmarshal(body, &apiResp) == nil && apiResp.Error != "" {
				bm.logger.Printf("API hiba (%d) - kísérlet %d/%d: %s", resp.StatusCode, attempt, MAX_RETRIES, apiResp.Error)
			} else {
				bm.logger.Printf("API hiba (%d) - kísérlet %d/%d: %s", resp.StatusCode, attempt, MAX_RETRIES, string(body))
			}

			// 4xx hibáknál ne próbáljuk újra (kliens hiba)
			if resp.StatusCode >= 400 && resp.StatusCode < 500 {
				return fmt.Errorf("API kliens hiba (%d): %s", resp.StatusCode, string(body))
			}

			// 5xx hibáknál próbáljuk újra
			if attempt < MAX_RETRIES {
				time.Sleep(RETRY_DELAY * time.Duration(attempt))
				continue
			}
			return fmt.Errorf("API szerver hiba (%d): %s", resp.StatusCode, string(body))
		}

		// Sikeres válasz
		var apiResp APIResponse
		if json.Unmarshal(body, &apiResp) == nil {
			//bm.logger.Printf("API válasz (%s): %s", endpoint, apiResp.Message)
		} else {
			//bm.logger.Printf("API válasz (%s): %s", endpoint, string(body))
		}
		return nil
	}

	return fmt.Errorf("minden kísérlet sikertelen volt")
}

// Bot regisztrációja (friss config adatokkal)
// legacyDisabled: YNM_MONITOR_API_URL=/disabled jellegű érték esetén a
// régi monitor regisztráció/heartbeat kimarad (nincs percenkénti hiba
// a logban), az uptime.ynm.hu heartbeat viszont tovább megy.
func (bm *BotMonitor) legacyDisabled() bool {
	return strings.Contains(bm.apiBaseURL, "/disabled")
}

func (bm *BotMonitor) Register() error {
	if bm.legacyDisabled() {
		return nil
	}
	bm.mu.RLock()
	uuid := bm.uuid
	bm.mu.RUnlock()

	if uuid == "" {
		return fmt.Errorf("UUID nem található")
	}

	// Friss config adatok lekérése
	nick, ircServer, runner, country := bm.getCurrentConfigData()

	data := BotData{
		BotUUID:   uuid,
		Nick:      nick,
		Uptime:    0,
		Version:   bm.version,
		IRCServer: ircServer,
		Runner:    runner,
		Country:   country,
	}

	//bm.logger.Printf("Regisztráció: %s (%s) - %s", nick, uuid, ircServer)
	return bm.sendRequest("/register.php", data)
}

// Heartbeat küldése (friss config adatokkal)
func (bm *BotMonitor) SendHeartbeat() error {
	bm.mu.RLock()
	uuid := bm.uuid
	startTime := bm.startTime
	bm.mu.RUnlock()

	if uuid == "" {
		return fmt.Errorf("UUID nem található")
	}

	uptime := int64(time.Since(startTime).Seconds())

	// Friss config adatok lekérése minden heartbeat-nél
	nick, ircServer, runner, country := bm.getCurrentConfigData()

	data := BotData{
		BotUUID:   uuid,
		Nick:      nick,
		Uptime:    uptime,
		Version:   bm.version,
		IRCServer: ircServer,
		Runner:    runner,
		Country:   country,
	}

	// Uptime oldal (uptime.ynm.hu) heartbeat ugyanazzal a nyilvános API-val
	bm.sendUptimePageHeartbeat(nick, ircServer, runner, uptime)
	if bm.legacyDisabled() {
		return nil
	}
	return bm.sendRequest("/heartbeat.php", data)
}

// Monitoring indítása háttérben - javított hibakezelés
func (bm *BotMonitor) StartBackground() {
	go func() {
		defer func() {
			if r := recover(); r != nil {
				bm.logger.Printf("PÁNIK a monitoring goroutine-ban: %v", r)
			}
		}()

		// Kezdeti delay a bot inicializációja miatt
		select {
		case <-bm.ctx.Done():
			return
		case <-time.After(10 * time.Second):
		}

		// Regisztráció retry-val
		for attempt := 1; attempt <= MAX_RETRIES; attempt++ {
			select {
			case <-bm.ctx.Done():
				return
			default:
			}

			if err := bm.Register(); err != nil {
				bm.logger.Printf("Regisztráció hiba (kísérlet %d/%d): %v", attempt, MAX_RETRIES, err)
				if attempt < MAX_RETRIES {
					time.Sleep(RETRY_DELAY * time.Duration(attempt))
					continue
				}
				bm.logger.Printf("Regisztráció véglegesen sikertelen")
			} else {
				break
			}
		}

		// Heartbeat timer
		ticker := time.NewTicker(HEARTBEAT_INTERVAL)
		defer ticker.Stop()

		//bm.logger.Printf("Elindítva, heartbeat: %v", HEARTBEAT_INTERVAL)

		// Első heartbeat
		if err := bm.SendHeartbeat(); err != nil {
			bm.logger.Printf("Első heartbeat hiba: %v", err)
		}

		// Periodikus heartbeat-ek
		for {
			select {
			case <-bm.ctx.Done():
				bm.logger.Println("Monitoring leállítás...")
				return
			case <-ticker.C:
				if err := bm.SendHeartbeat(); err != nil {
					bm.logger.Printf("Heartbeat hiba: %v", err)
				}
			}
		}
	}()
}

// ===== uptime.ynm.hu nyilvános bot regisztráció + heartbeat =====
// Ugyanazt az API-t használja, mint bármelyik másik bot:
// POST /api/register -> per-bot API kulcs (data/.ynm_bot/uptime_api_key.txt, 600)
// POST /api/heartbeat Authorization: Bearer <kulcs>
const UPTIME_PAGE_API = "https://uptime.ynm.hu/api"

func (bm *BotMonitor) uptimeKeyFile() string {
	return filepath.Join("data", ".ynm_bot", "uptime_api_key.txt")
}

func (bm *BotMonitor) uptimePageRequest(path, apiKey string, payload map[string]interface{}) (map[string]interface{}, int, error) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, 0, err
	}
	base := os.Getenv("YNM_UPTIME_API_URL")
	if base == "" {
		base = UPTIME_PAGE_API
	}
	req, err := http.NewRequestWithContext(bm.ctx, "POST", strings.TrimSuffix(base, "/")+path, bytes.NewBuffer(raw))
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", fmt.Sprintf("YnMBot-Monitor/%s", bm.version))
	if apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}
	resp, err := bm.client.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	var out map[string]interface{}
	_ = json.Unmarshal(body, &out)
	return out, resp.StatusCode, nil
}

// ensureUptimePageKey betölti a mentett API kulcsot, vagy regisztrál az uptime oldalra.
func (bm *BotMonitor) ensureUptimePageKey(nick, ircServer, runner string) string {
	if data, err := os.ReadFile(bm.uptimeKeyFile()); err == nil {
		if key := strings.TrimSpace(string(data)); key != "" {
			return key
		}
	}
	resp, code, err := bm.uptimePageRequest("/register", "", map[string]interface{}{
		"nick": nick, "owner": runner, "irc_server": ircServer, "version": bm.version,
		"irc_tls": strings.HasSuffix(ircServer, ":6697"),
	})
	if err != nil || code != http.StatusOK {
		bm.logger.Printf("Uptime oldal regisztráció hiba (%d): %v %v", code, err, resp)
		return ""
	}
	key, _ := resp["api_key"].(string)
	if key == "" {
		bm.logger.Printf("Uptime oldal regisztráció: nincs API kulcs a válaszban")
		return ""
	}
	if err := os.MkdirAll(filepath.Dir(bm.uptimeKeyFile()), 0755); err == nil {
		if err := os.WriteFile(bm.uptimeKeyFile(), []byte(key), 0600); err != nil {
			bm.logger.Printf("Uptime API kulcs mentési hiba: %v", err)
		}
	}
	bm.handleVerifyResponse(resp)
	bm.logger.Printf("✅ Regisztrálva az uptime.ynm.hu oldalra (%s)", nick)
	return key
}

// sendUptimePageHeartbeat best-effort heartbeat az uptime.ynm.hu oldalra.
func (bm *BotMonitor) sendUptimePageHeartbeat(nick, ircServer, runner string, uptime int64) {
	key := bm.ensureUptimePageKey(nick, ircServer, runner)
	if key == "" {
		return
	}
	// Valódi IRC nick pontos írásmóddal; config nick csak tartalék.
	bm.mu.RLock()
	provider := bm.nickProvider
	bm.mu.RUnlock()
	if provider != nil {
		if actual := strings.TrimSpace(provider()); actual != "" {
			nick = actual
		}
	}
	bm.sendVerifyPM()
	resp, code, err := bm.uptimePageRequest("/heartbeat", key, map[string]interface{}{
		"nick":           nick,
		"uptime_seconds": uptime, "version": bm.version,
		"irc_server": ircServer, "owner": runner, "connected": true, "bot_type": "YnM-Go",
		"irc_tls": strings.HasSuffix(ircServer, ":6697"),
	})
	if code == http.StatusUnauthorized {
		// Kulcs érvénytelen (törölték/rotálták): újraregisztráció bizonyítással.
		_ = os.Remove(bm.uptimeKeyFile())
		bm.logger.Printf("Uptime API kulcs érvénytelen, újraregisztráció a következő ciklusban")
		return
	}
	if err != nil || code != http.StatusOK {
		if code != http.StatusForbidden { // 403 = bizonyítás pending, nem hiba
			bm.logger.Printf("Uptime oldal heartbeat hiba (%d): %v", code, err)
		}
		return
	}
	bm.handleVerifyResponse(resp)
	if _, pending := resp["pending_nick_change"]; !pending {
		bm.clearVerify()
	}
}
