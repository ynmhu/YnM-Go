// ==================================================
//  Szerzői jog © 2025 Markus (markus@ynm.hu)
//  https://ynm.hu   – főoldal
//  https://forum.ynm.hu   – hivatalos fórum
//  https://bot.ynm.hu     – bot oldala és dokumentáció
//
//  Minden jog fenntartva. A kód Markus tulajdona, tilos terjeszteni vagy
//  módosítani a szerző írásos engedélye nélkül.
//
//  Ez a fájl a YnM-Go IRC-bot rendszerének része.
// ==================================================

package ynm

import (
	"bytes"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"

	"git.ynm.hu/markus/YnM-Go/YnMIrC"
	"git.ynm.hu/markus/YnM-Go/YnMModuls/discord"
	"gopkg.in/yaml.v2"
)

type MediaConfig struct {
	YnMMedia map[string][]string `yaml:"YnM_WebHook"` // lista minden eseményhez
}

type WebhookPlugin struct {
	bot           *YnMIrC.Client
	discordPlugin *discord.DiscordPlugin
	config        MediaConfig
	defaultChan   string
	aiChat        func(message string, history []map[string]string, songContext string) (string, error)
	aiChatStream  func(message string, history []map[string]string, songContext string, onChunk func(string) error) error
}

func (p *WebhookPlugin) SetAIChat(f func(message string, history []map[string]string, songContext string) (string, error)) {
	p.aiChat = f
}

func (p *WebhookPlugin) SetAIChatStream(f func(message string, history []map[string]string, songContext string, onChunk func(string) error) error) {
	p.aiChatStream = f
}

// webhookToken: közös titok a webhook/ai-chat hívókhoz. Forrás, sorrendben:
// YNM_WEBHOOK_TOKEN env, data/.ynm_bot/webhook_token.txt (0600).
// Üres = fail-closed: minden POST elutasítva.
func webhookToken() string {
	if t := strings.TrimSpace(os.Getenv("YNM_WEBHOOK_TOKEN")); t != "" {
		return t
	}
	if data, err := os.ReadFile("data/.ynm_bot/webhook_token.txt"); err == nil {
		return strings.TrimSpace(string(data))
	}
	return ""
}

// webhookAuthorized: X-YnM-Token fejléc, constant-time. A hívók belső
// hálózaton vannak (CT100, host, CT101), de a port minden interfészen
// figyel, ezért token nélkül senki nem posztolhat IRC-re / AI-ra.
func webhookAuthorized(r *http.Request) bool {
	expected := webhookToken()
	got := strings.TrimSpace(r.Header.Get("X-YnM-Token"))
	if expected == "" || got == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(got), []byte(expected)) == 1
}

// webhookSourceAllowed: csak belső hálózat + loopback forrás.
// (A token az elsődleges védelem; ez második réteg.)
func webhookSourceAllowed(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	if ip == nil {
		return false
	}
	return ip.IsLoopback() || ip.IsPrivate()
}

func (p *WebhookPlugin) handleAIChat(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		json.NewEncoder(w).Encode(map[string]string{"error": "POST kell"})
		return
	}
	if !webhookSourceAllowed(r) || !webhookAuthorized(r) {
		w.WriteHeader(http.StatusUnauthorized)
		json.NewEncoder(w).Encode(map[string]string{"error": "Unauthorized"})
		return
	}
	if p.aiChat == nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		json.NewEncoder(w).Encode(map[string]string{"error": "AI nem elerheto"})
		return
	}
	var req struct {
		Message string              `json:"message"`
		History []map[string]string `json:"history"`
		Stream  bool                `json:"stream"`
		Context string              `json:"context"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384)).Decode(&req); err != nil || strings.TrimSpace(req.Message) == "" {
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(map[string]string{"error": "Ures uzenet"})
		return
	}
	if len([]rune(req.Message)) > 1000 {
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(map[string]string{"error": "Tul hosszu uzenet (max 1000 karakter)"})
		return
	}
	if len(req.History) > 10 {
		req.History = req.History[len(req.History)-10:]
	}
	if req.Stream && p.aiChatStream != nil {
		flusher, ok := w.(http.Flusher)
		if !ok {
			w.WriteHeader(http.StatusInternalServerError)
			json.NewEncoder(w).Encode(map[string]string{"error": "streaming nem tamogatott"})
			return
		}
		w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("X-Accel-Buffering", "no")
		w.WriteHeader(http.StatusOK)
		flusher.Flush()
		sendEvent := func(v map[string]string) error {
			b, _ := json.Marshal(v)
			if _, err := fmt.Fprintf(w, "data: %s\n\n", b); err != nil {
				return err
			}
			flusher.Flush()
			return nil
		}
		err := p.aiChatStream(strings.TrimSpace(req.Message), req.History, req.Context, func(chunk string) error {
			return sendEvent(map[string]string{"delta": chunk})
		})
		if err != nil {
			log.Printf("[AIChat] stream hiba: %v", err)
			_ = sendEvent(map[string]string{"error": "Az AI most nem valaszol, probald ujra kesobb."})
			return
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
		flusher.Flush()
		return
	}
	answer, err := p.aiChat(strings.TrimSpace(req.Message), req.History, req.Context)
	if err != nil {
		log.Printf("[AIChat] hiba: %v", err)
		w.WriteHeader(http.StatusBadGateway)
		json.NewEncoder(w).Encode(map[string]string{"error": "Az AI most nem valaszol, probald ujra kesobb."})
		return
	}
	json.NewEncoder(w).Encode(map[string]string{"answer": answer})
}

func NewWebhookPlugin(bot *YnMIrC.Client, discordPlugin *discord.DiscordPlugin) *WebhookPlugin {
	config := loadMediaConfig("YnMConfig/ynm.yaml")
	defChan := "#YnM"
	if chans, ok := config.YnMMedia["default"]; ok && len(chans) > 0 {
		defChan = chans[0]
	}
	return &WebhookPlugin{
		bot:           bot,
		discordPlugin: discordPlugin,
		config:        config,
		defaultChan:   defChan,
	}
}

func loadMediaConfig(path string) MediaConfig {
	var cfg MediaConfig
	data, err := os.ReadFile(path)
	if err != nil {
		log.Printf("[WebhookPlugin] ⚠️ Nem sikerült betölteni a config fájlt (%s): %v", path, err)
		return cfg
	}
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		log.Printf("[WebhookPlugin] ⚠️ Hibás YAML fájl (%s): %v", path, err)
	}
	return cfg
}

func (p *WebhookPlugin) StartHTTP(port string) {
	mux := http.NewServeMux()
	mux.HandleFunc("/webhook", p.handleWebhook)
	mux.HandleFunc("/ai-chat", p.handleAIChat)
	srv := &http.Server{
		Addr:              ":" + port,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		IdleTimeout:       60 * time.Second,
		// WriteTimeout szándékosan nincs: ai-chat SSE stream.
	}
	log.Printf("[WebhookPlugin] Webhook szerver elindult a :%s porton", port)
	go func() {
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			// Never kill the whole bot for a webhook listener failure.
			log.Printf("[WebhookPlugin] HTTP szerver hiba: %v", err)
		}
	}()
}

func (p *WebhookPlugin) handleWebhook(w http.ResponseWriter, r *http.Request) {
	// 🔐 VERIFY TOKEN ELLENŐRZÉS - EZT ADD HOZZÁ!
	if r.Method == http.MethodGet {
		mode := r.URL.Query().Get("hub.mode")
		token := r.URL.Query().Get("hub.verify_token")
		challenge := r.URL.Query().Get("hub.challenge")

		expectedToken := os.Getenv("YNM_WEBHOOK_VERIFY_TOKEN")
		if expectedToken == "" {
			if data, err := os.ReadFile("data/.ynm_bot/webhook_verify_token.txt"); err == nil {
				expectedToken = strings.TrimSpace(string(data))
			}
		}

		if expectedToken != "" && mode == "subscribe" && subtle.ConstantTimeCompare([]byte(token), []byte(expectedToken)) == 1 {
			log.Printf("[WebhookPlugin] ✅ Webhook verified successfully!")
			w.WriteHeader(http.StatusOK)
			w.Write([]byte(challenge))
			return
		}
		log.Printf("[WebhookPlugin] ❌ Verification failed!")
		w.WriteHeader(http.StatusForbidden)
		return
	}

	// --- POST: token + belső forrás kötelező (fail-closed) ---
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !webhookSourceAllowed(r) || !webhookAuthorized(r) {
		log.Printf("[WebhookPlugin] ⛔ Jogosulatlan webhook POST elutasítva (%s)", r.RemoteAddr)
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}
	defer r.Body.Close()

	// 1. Body kiolvasása méretkorláttal (nyers body nem naplózódik)
	bodyBytes, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 256<<10))
	if err != nil {
		log.Printf("[WebhookPlugin] ❌ Hiba a body olvasásánál: %v", err)
		http.Error(w, "Hiba a body olvasásánál", http.StatusBadRequest)
		return
	}

	// 2. Body visszaállítása a JSON dekódoláshoz
	r.Body = io.NopCloser(bytes.NewBuffer(bodyBytes))

	// 3. JSON dekódolás
	var data map[string]interface{}
	if err := json.NewDecoder(r.Body).Decode(&data); err != nil {
		log.Printf("[WebhookPlugin] ❌ Hibás JSON (%d bájt): %v", len(bodyBytes), err)
		http.Error(w, "Hibás JSON", http.StatusBadRequest)
		return
	}

	// =================================================================
	// 📱 WhatsApp Webhook (Meta) kezelése
	// =================================================================
	if object, ok := data["object"].(string); ok && object == "whatsapp_business_account" {
		log.Printf("[WebhookPlugin] 📱 WhatsApp üzenet érkezett a Meta-tól")

		// Bejárjuk az entry-ket
		if entries, ok := data["entry"].([]interface{}); ok {
			for _, entry := range entries {
				if entryMap, ok := entry.(map[string]interface{}); ok {
					if changes, ok := entryMap["changes"].([]interface{}); ok {
						for _, change := range changes {
							if changeMap, ok := change.(map[string]interface{}); ok {
								if value, ok := changeMap["value"].(map[string]interface{}); ok {

									// ⭐ ITT A LÉNYEG: contacts és messages kezelése

									// 1. Feladó nevének kiolvasása a contacts tömbből
									senderName := "Ismeretlen"
									senderNumber := "Ismeretlen szám"

									if contacts, ok := value["contacts"].([]interface{}); ok && len(contacts) > 0 {
										if contact, ok := contacts[0].(map[string]interface{}); ok {
											if profile, ok := contact["profile"].(map[string]interface{}); ok {
												if name, ok := profile["name"].(string); ok {
													senderName = name
												}
											}
											if waID, ok := contact["wa_id"].(string); ok {
												senderNumber = waID
											}
										}
									}

									// 2. Üzenetek kiolvasása a messages tömbből
									if messages, ok := value["messages"].([]interface{}); ok && len(messages) > 0 {
										for _, msg := range messages {
											if msgMap, ok := msg.(map[string]interface{}); ok {
												messageText := ""

												// Üzenet típusának ellenőrzése
												if msgType, ok := msgMap["type"].(string); ok {
													switch msgType {
													case "text":
														if text, ok := msgMap["text"].(map[string]interface{}); ok {
															if body, ok := text["body"].(string); ok {
																messageText = body
															}
														}
													case "image":
														messageText = "📷 Kép"
													case "audio":
														messageText = "🎵 Hangüzenet"
													case "video":
														messageText = "🎥 Videó"
													case "document":
														messageText = "📄 Dokumentum"
													case "location":
														messageText = "📍 Helyzetmegosztás"
													case "contact":
														messageText = "📇 Névjegy"
													case "reaction":
														messageText = "😊 Reakció"
													case "interactive":
														messageText = "🔘 Interaktív üzenet"
													default:
														messageText = fmt.Sprintf("[%s típusú üzenet]", msgType)
													}
												}

												// Timestamp kiolvasása (opcionális)
												timestamp := ""
												if ts, ok := msgMap["timestamp"].(string); ok {
													timestamp = ts
												}

												if messageText != "" {
													ircMessage := fmt.Sprintf("[WhatsApp] 📱 %s (%s) [%s]: %s", senderName, senderNumber, timestamp, messageText)
													// Itt használjuk a meglévő sendToAll funkciót
													channels := p.config.YnMMedia["Notify"]
													if len(channels) == 0 {
														channels = []string{p.defaultChan}
													}
													for _, ch := range channels {
														if strings.HasPrefix(ch, "#") {
															p.bot.SendMessage(ch, ircMessage)
														} else if len(ch) >= 17 && len(ch) <= 20 && p.discordPlugin != nil && p.discordPlugin.Adapter != nil {
															p.discordPlugin.Adapter.SendMessage(ch, ircMessage)
														}
													}
													log.Printf("[WebhookPlugin] ✅ WhatsApp üzenet továbbítva: %s (%s) -> %s", senderName, senderNumber, messageText)
												} else {
													log.Printf("[WebhookPlugin] ⚠️ WhatsApp üzenet érkezett, de nem sikerült kiolvasni a szöveget")
												}
											}
										}
									} else {
										log.Printf("[WebhookPlugin] ⚠️ Nincs 'messages' tömb az értékben")
									}
								}
							}
						}
					}
				}
			}
		} else {
			log.Printf("[WebhookPlugin] ⚠️ WhatsApp webhook, de nem található 'entry' mező")
		}

		// Sikeres válasz a Meta felé
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("WhatsApp webhook feldolgozva"))
		return
	}

	// ======================================================

	// 4. Bejövő adatok naplózása
	//log.Printf("")
	//log.Printf("═══════════════════════════════════════════════════════════")
	//log.Printf("[WebhookPlugin] 📥 ÚJ WEBBOOK ÉRKEZETT")
	//log.Printf("[WebhookPlugin] 📄 RAW JSON body:")
	//log.Printf("%s", bodyString)
	//log.Printf("[WebhookPlugin] 📊 Dekódolt JSON mezők:")
	//for key, value := range data {
	//log.Printf("[WebhookPlugin]   %s: %v (típus: %T)", key, value, value)
	//}

	getString := func(key string) string {
		if val, ok := data[key]; ok {
			if s, ok := val.(string); ok {
				return s
			}
		}
		return ""
	}

	notificationType := getString("NotificationType")
	if notificationType == "" {
		// Automatikus detektálás: ha van msg mező és nincs NotificationType, de van heartbeat vagy monitor
		if _, hasMsg := data["msg"]; hasMsg {
			if heartbeat, ok := data["heartbeat"].(map[string]interface{}); ok && heartbeat != nil {
				if monitor, ok := data["monitor"].(map[string]interface{}); ok && monitor != nil {
					notificationType = "Kuma"
					//log.Printf("[WebhookPlugin] 🐻 Uptime Kuma üzenet automatikusan detektálva")
				}
			}
		}

		if notificationType == "" {
			notificationType = "Notify"
		}
	}

	username := getString("NotificationUsername")
	device := getString("DeviceName")
	client := getString("Client")
	ip := getString("RemoteEndPoint")
	name := getString("Name")
	playbackPos := getString("PlaybackPosition")

	ircMessage := ""
	channels := p.config.YnMMedia[notificationType]
	if len(channels) == 0 {
		channels = []string{p.defaultChan}
	}

	sendToAll := func(msg string) {
		for _, ch := range channels {
			if strings.HasPrefix(ch, "#") {
				// IRC csatorna
				p.bot.SendMessage(ch, msg)
				//log.Printf("[IRC] ✅ Üzenet elküldve: %s", ch)
			} else if len(ch) >= 17 && len(ch) <= 20 {
				// Discord channel ID (általában 18-19 számjegy)
				if p.discordPlugin != nil && p.discordPlugin.Adapter != nil {
					err := p.discordPlugin.Adapter.SendMessage(ch, msg)
					if err != nil {
						log.Printf("[Discord] ❌ Hiba üzenetküldéskor (%s): %v", ch, err)
					} else {
						log.Printf("[Discord] ✅ Üzenet elküldve: %s", ch)
					}
				} else {
					log.Printf("[Discord] ⚠️ Discord plugin nincs inicializálva!")
				}
			} else {
				log.Printf("[sendToAll] ⚠️ Ismeretlen csatorna formátum: '%s'", ch)
			}
		}
	}

	switch notificationType {
	case "Notify":
		msg := getString("Message")

		// Ha nincs Message mező, de van msg (kisbetűs) mező, akkor azt használjuk
		if msg == "" {
			if rawMsg, ok := data["msg"].(string); ok && rawMsg != "" {
				msg = rawMsg
			}
		}

		if msg == "" {
			msg = "Üzenet érkezett, de üres volt."
		}

		ircMessage = fmt.Sprintf("[🤖] 🔔 %s", msg)
		sendToAll(ircMessage)

	case "Guestbook":
		msg := getString("Message")
		if msg == "" {
			msg = "Új vendégkönyv üzenet érkezett."
		}
		ircMessage = fmt.Sprintf("[🤖] %s", msg)
		sendToAll(ircMessage)

	case "Kuma":
		//log.Printf("[WebhookPlugin] 🐻 Uptime Kuma webhook érkezett")

		var msg string
		monitorName := "Ismeretlen"
		statusText := "❓ Ismeretlen"

		if monitorData, ok := data["monitor"].(map[string]interface{}); ok && monitorData != nil {
			if name, ok := monitorData["name"].(string); ok {
				monitorName = name
			}
		}

		if heartbeatData, ok := data["heartbeat"].(map[string]interface{}); ok && heartbeatData != nil {
			if status, ok := heartbeatData["status"].(float64); ok {
				switch status {
				case 1:
					statusText = "✅ UP"
				case 0:
					statusText = "🔴 DOWN"
				case 2:
					statusText = "⚠️ PENDING"
				}
			}

			if hbMsg, ok := heartbeatData["msg"].(string); ok {
				msg = fmt.Sprintf("[YnM Status] %s - %s: %s", monitorName, statusText, hbMsg)
			} else {
				msg = fmt.Sprintf("[YnM Status] %s - %s", monitorName, statusText)
			}
		}

		if msg == "" {
			// Ha csak sima msg mező van
			if rawMsg, ok := data["msg"].(string); ok {
				msg = fmt.Sprintf("[YnM Status] %s", rawMsg)
			} else {
				msg = "[YnM Status] Állapotváltozás"
			}
		}

		//log.Printf("[WebhookPlugin] 🐻 Kuma üzenet: %s", msg)
		ircMessage = fmt.Sprintf("[🤖] 📊 %s - https://up.ynm.hu", msg)
		sendToAll(ircMessage)

	case "AuthenticationSuccess":
		lastLoginRaw := getString("LastLoginDate")
		lastActivityRaw := getString("LastActivityDate")
		lastLoginTime, err := time.Parse(time.RFC3339Nano, lastLoginRaw)
		if err != nil {
			lastLoginTime = time.Now()
		}
		lastActivityTime, err := time.Parse(time.RFC3339Nano, lastActivityRaw)
		if err != nil {
			lastActivityTime = time.Now()
		}
		lastLoginLocal := lastLoginTime.Local().Format("2006-01-02 15:04:05")
		lastActivityLocal := lastActivityTime.Local().Format("2006-01-02 15:04:05")
		ircMessage = fmt.Sprintf(
			"[YnM Media] 🔐 %s | 🖥️ %s | 💻 %s | 🌐 %s | ⏰ Bejelentkezés: %s | 🕓 Aktivitás: %s",
			username, device, client, ip, lastLoginLocal, lastActivityLocal)
		sendToAll(ircMessage)

	case "UserCreated":
		ircMessage = fmt.Sprintf("[YnM Media] 👤 Új felhasználó lett hozzáadva: %s", username)
		sendToAll(ircMessage)

	case "UserDeleted":
		ircMessage = fmt.Sprintf("[YnM Media] ❌ Felhasználó törölve: %s", username)
		sendToAll(ircMessage)

	case "UserPasswordChanged":
		ircMessage = fmt.Sprintf("[YnM Media] 🔑 %s jelszava megváltozott!", username)
		sendToAll(ircMessage)

	case "PlaybackStart":
		itemType, _ := data["ItemType"].(string)
		if strings.ToLower(itemType) == "audio" {
			//log.Printf("[WebhookPlugin] 🔊 Audio lejátszás, ignorálva")
			return
		}
		year := getString("Year")
		clientName := getString("ClientName")
		ircMessage = fmt.Sprintf("[YnM Media] ▶ Lejátszás indult: %s (%s) | Felhasználó: %s | Eszköz: %s | IP: %s | Kliens: %s",
			name, year, username, device, ip, clientName)
		sendToAll(ircMessage)

	case "PlaybackStop":
		itemType, _ := data["ItemType"].(string)
		if strings.ToLower(itemType) == "audio" {
			//log.Printf("[WebhookPlugin] 🔊 Audio lejátszás leállt, ignorálva")
			return
		}
		ircMessage = fmt.Sprintf("[YnM Media] ⏹️ Lejátszás leállt: %s | Felhasználó: %s | Eszköz: %s | IP: %s | Pozíció: %s",
			name, username, device, ip, playbackPos)
		sendToAll(ircMessage)

	case "ItemAdded":
		title := cleanTitle(getString("Name"))
		if title == "" {
			title = "Ismeretlen cím"
		}
		genre := getString("Genre")
		if genre == "" {
			genre = "Ismeretlen"
		}
		timestamp := getString("Timestamp")
		if timestamp == "" {
			timestamp = time.Now().Format(time.RFC3339)
		}
		category := getString("Category")
		if category == "" {
			category = "✅ Film"
		}
		runtime := getString("RunTime")
		if runtime == "" {
			runtime = "n.a."
		}
		year := getString("Year")
		if year == "" {
			year = "Ismeretlen év"
		}
		overview := getString("Overview")
		if len(overview) > 300 {
			overview = overview[:297] + "..."
		}

		sendToAll(fmt.Sprintf("「 ✦ %s ✦ 」 | 🎭: %s", title, genre))
		sendToAll(fmt.Sprintf("👆: %s | 📂: %s", timestamp, category))
		sendToAll(fmt.Sprintf("⏰: %s | 📅: %s 🎥", runtime, year))
		if overview != "" {
			sendToAll("📝: " + overview)
		}

	default:
		ircMessage = fmt.Sprintf("[YnM Media] ❓ Ismeretlen esemény: %s | Felhasználó: %s | Cím: %s | Eszköz: %s | Kliense: %s | IP: %s | Pozíció: %s",
			notificationType, username, name, device, client, ip, playbackPos)
		sendToAll(ircMessage)
	}

	//log.Printf("[WebhookPlugin] ✅ Webhook feldolgozva: %s", notificationType)
	//log.Printf("═══════════════════════════════════════════════════════════")
	//log.Printf("")

	w.WriteHeader(http.StatusOK)
	w.Write([]byte("Webhook feldolgozva"))
}

func (p *WebhookPlugin) HandleMessage(msg YnMIrC.Message) string {
	return ""
}

func (p *WebhookPlugin) OnTick() []YnMIrC.Message {
	return nil
}

func cleanTitle(rawTitle string) string {
	unwanted := []string{
		"xxx", "dvdrip", "xvid", "x264", "h264", "hdrip", "webrip", "bluray", "brrip", "hunsub", "hundub", "vhsrip",
		"pornoloverblog", "1080p", "720p", "576p", "480p", "hdtv", "-", "_",
	}
	lower := strings.ToLower(rawTitle)
	for _, word := range unwanted {
		lower = strings.ReplaceAll(lower, word, "")
	}
	clean := regexp.MustCompile(`[^a-zA-Z0-9áéíóöőúüűÁÉÍÓÖŐÚÜŰ\s]`).ReplaceAllString(lower, " ")
	clean = strings.Join(strings.Fields(clean), " ")
	return strings.Title(clean)
}
