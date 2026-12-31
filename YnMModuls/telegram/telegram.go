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

package telegram

import (
	"bytes"
	"encoding/json"
	"fmt"
	"git.ynm.hu/markus/YnM-Go/internal/httpx"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

type TelegramAdapter struct {
	enabled      bool
	lastPostTime time.Time
	minInterval  time.Duration
	botToken     string
	chatID       string // Privát chat (admin notification)
	channelID    string // Publikus csatorna (auto-post)
	postCount    int
	lastPostName string
	// Dedup: már posztolt zenék fingerprintjei, fájlban is
	// perzisztálva, hogy restart után se menjen ki újra ugyanaz.
	mu         sync.Mutex
	seenFile   string
	seen       map[string]bool
	seenLoaded bool
	apiBase    string // tesztben felülírható
}

// defaultMusicSeenFile: PostMusic dedup állapot (fingerprint lista
// + utolsó poszt ideje), atomi írással (tmp+rename).
const defaultMusicSeenFile = "data/telegram_music_seen.json"

type musicSeenState struct {
	Seen         []string  `json:"seen"`
	LastPostTime time.Time `json:"last_post_time,omitempty"`
}

// musicFingerprint: normalizált név|kategória. Kisbetű, .mp3
// levágva, whitespace összevonva, hogy ugyanaz a dal eltérő
// írásmóddal se posztolódjon kétszer.
func musicFingerprint(name, category string) string {
	n := strings.TrimSpace(strings.ToLower(name))
	n = strings.TrimSuffix(n, ".mp3")
	n = strings.Join(strings.Fields(n), " ")
	c := strings.TrimSpace(strings.ToLower(category))
	c = strings.ReplaceAll(c, "\\", "/")
	c = strings.Join(strings.Fields(c), " ")
	return n + "|" + c
}

func (ta *TelegramAdapter) musicSeenPath() string {
	if ta.seenFile != "" {
		return ta.seenFile
	}
	return defaultMusicSeenFile
}

// loadMusicSeenLocked: dedup állapot betöltése egyszer. A hívó
// tartja a mu lockot (vagy konstruktor, még megosztás előtt).
func (ta *TelegramAdapter) loadMusicSeenLocked() {
	if ta.seenLoaded {
		return
	}
	ta.seenLoaded = true
	if ta.seen == nil {
		ta.seen = make(map[string]bool)
	}
	data, err := os.ReadFile(ta.musicSeenPath())
	if err != nil {
		if !os.IsNotExist(err) {
			log.Printf("⚠️ Telegram dedup állapot nem olvasható (%s): %v", ta.musicSeenPath(), err)
		}
		return
	}
	var st musicSeenState
	if err := json.Unmarshal(data, &st); err != nil {
		log.Printf("⚠️ Telegram dedup állapot sérült (%s): %v", ta.musicSeenPath(), err)
		return
	}
	for _, fp := range st.Seen {
		ta.seen[fp] = true
	}
	if st.LastPostTime.After(ta.lastPostTime) {
		ta.lastPostTime = st.LastPostTime
	}
}

// saveMusicSeenLocked: atomi mentés (tmp fájl + rename), hogy
// félbeszakadt írás ne hagyjon sérült dedup állapotot.
func (ta *TelegramAdapter) saveMusicSeenLocked() error {
	path := ta.musicSeenPath()
	list := make([]string, 0, len(ta.seen))
	for fp := range ta.seen {
		list = append(list, fp)
	}
	sort.Strings(list)
	data, err := json.Marshal(musicSeenState{Seen: list, LastPostTime: ta.lastPostTime})
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0600); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// NewTelegramAdapter létrehoz egy új Telegram adaptert
func NewTelegramAdapter(enabled bool, minIntervalStr string, botToken string, chatID string, channelID string) *TelegramAdapter {
	if !enabled {
		log.Printf("ℹ️ Telegram modul kikapcsolva")
		return nil
	}

	if botToken == "" {
		log.Printf("⚠️ Telegram bot token hiányzik!")
		return nil
	}

	if chatID == "" && channelID == "" {
		log.Printf("⚠️ Telegram chat ID vagy channel ID hiányzik!")
		return nil
	}

	minInterval, err := time.ParseDuration(minIntervalStr)
	if err != nil {
		log.Printf("⚠️ Érvénytelen Telegram interval (%s), alapértelmezett 30m használata", minIntervalStr)
		minInterval = 30 * time.Minute
	}

	//log.Printf("✅ Telegram adapter inicializálva")
	if chatID != "" {
		//		log.Printf("   💬 Privát chat (admin): %s", chatID)
	}
	if channelID != "" {
		//		log.Printf("   📢 Publikus csatorna: %s", channelID)
	}
	//	log.Printf("   ⏰ Min. interval: %v", minInterval)

	ta := &TelegramAdapter{
		enabled:     true,
		minInterval: minInterval,
		botToken:    botToken,
		chatID:      chatID,
		channelID:   channelID,
		postCount:   0,
		seenFile:    defaultMusicSeenFile,
	}
	ta.loadMusicSeenLocked()
	return ta
}

// PostMusic posztol új zenéről a Telegram csatornára
func (ta *TelegramAdapter) PostMusic(name, category, addedDate string) error {
	if !ta.enabled {
		return fmt.Errorf("Telegram adapter kikapcsolva")
	}
	// Sorosítás: párhuzamos hívások ne posztoljanak duplán.
	ta.mu.Lock()
	defer ta.mu.Unlock()
	ta.loadMusicSeenLocked()
	fp := musicFingerprint(name, category)
	if ta.seen[fp] {
		log.Printf("⏭️ Telegram: már posztolva, kihagyva: %s (%s)", name, category)
		return nil
	}

	// Rate limiting
	now := time.Now()
	if now.Sub(ta.lastPostTime) < ta.minInterval {
		remaining := ta.minInterval - now.Sub(ta.lastPostTime)
		log.Printf("⏳ Telegram: túl korai posztolás, várakozás: %v", remaining)
		return nil
	}

	log.Printf("📤 Telegram üzenet készítése...")
	log.Printf("   🎵 Zene: %s", name)
	log.Printf("   📂 Kategória: %s", category)

	// Szép formázás - .mp3 eltávolítása
	cleanName := strings.TrimSuffix(name, ".mp3")

	// Kategória emoji
	categoryEmoji := map[string]string{
		"Mulatos": "🎺",
		"Notak":   "🎤",
		"Vegyes":  "🎵",
	}
	emoji := categoryEmoji[category]
	if emoji == "" {
		emoji = "🎵"
	}

	// PUBLIKUS POSZT (csatornára)
	publicPost := fmt.Sprintf(`%s *Új zene érkezett\!*

🎼 *%s*
📂 %s
📅 %s

🎧 Hallgasd meg: https://legszebbnotak\.hu

\#LegszebNóták \#ÚjZene \#%s`,
		emoji,
		escapeMarkdown(cleanName),
		escapeMarkdown(category),
		escapeMarkdown(addedDate),
		category)

	// PRIVÁT NOTIFICATION (admin-nak)
	privateNotification := fmt.Sprintf(`🔔 *Új zene posztolva a csatornára\!*

📀 %s
📂 %s

📢 Csatorna: https://t\.me/ynm\_go`,
		escapeMarkdown(cleanName),
		escapeMarkdown(category))

	// Küldés a CSATORNÁRA (publikus)
	if ta.channelID != "" {
		err := ta.sendMessage(ta.channelID, publicPost, true)
		if err != nil {
			log.Printf("❌ Telegram csatorna (@ynm_go) küldési hiba: %v", err)
			return err
		}
		log.Printf("✅ Telegram CSATORNA poszt sikeres!")
		ta.postCount++
		ta.lastPostName = cleanName
	}

	// Küldés PRIVÁTBA (admin notification)
	if ta.chatID != "" {
		err := ta.sendMessage(ta.chatID, privateNotification, true)
		if err != nil {
			log.Printf("⚠️ Admin notification hiba: %v", err)
		} else {
			log.Printf("✅ Telegram ADMIN notification sikeres!")
		}
	}

	// Csak sikeres küldés után jelöljük posztoltnak és mentjük
	// perzisztensen (fingerprint + utolsó poszt ideje).
	ta.seen[fp] = true
	ta.lastPostTime = now
	if err := ta.saveMusicSeenLocked(); err != nil {
		log.Printf("⚠️ Telegram dedup állapot mentési hiba (poszt kiment): %v", err)
		return fmt.Errorf("Telegram dedup mentés: %w", err)
	}
	return nil
}

// sendMessage küld egy üzenetet Telegram-ra
func (ta *TelegramAdapter) sendMessage(chatID string, message string, useMarkdown bool) error {
	base := ta.apiBase
	if base == "" {
		base = "https://api.telegram.org"
	}
	url := fmt.Sprintf("%s/bot%s/sendMessage", strings.TrimRight(base, "/"), ta.botToken)

	payload := map[string]interface{}{
		"chat_id": chatID,
		"text":    message,
	}

	if useMarkdown {
		payload["parse_mode"] = "MarkdownV2"
	}

	jsonData, _ := json.Marshal(payload)

	resp, err := httpx.Post(url, "application/json", bytes.NewBuffer(jsonData))
	if err != nil {
		return fmt.Errorf("HTTP hiba: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		var result map[string]interface{}
		json.NewDecoder(resp.Body).Decode(&result)
		return fmt.Errorf("Telegram API hiba (%d): %v", resp.StatusCode, result)
	}

	return nil
}

// escapeMarkdown escape-eli a MarkdownV2 speciális karaktereket
func escapeMarkdown(text string) string {
	replacer := strings.NewReplacer(
		"_", "\\_",
		"*", "\\*",
		"[", "\\[",
		"]", "\\]",
		"(", "\\(",
		")", "\\)",
		"~", "\\~",
		"`", "\\`",
		">", "\\>",
		"#", "\\#",
		"+", "\\+",
		"-", "\\-",
		"=", "\\=",
		"|", "\\|",
		"{", "\\{",
		"}", "\\}",
		".", "\\.",
		"!", "\\!",
	)
	return replacer.Replace(text)
}

// IsEnabled visszaadja, hogy engedélyezve van-e az adapter
func (ta *TelegramAdapter) IsEnabled() bool {
	return ta != nil && ta.enabled
}

// GetStats visszaadja a statisztikákat
func (ta *TelegramAdapter) GetStats() string {
	if ta == nil || !ta.enabled {
		return "Telegram: kikapcsolva"
	}
	ta.mu.Lock()
	defer ta.mu.Unlock()
	return fmt.Sprintf("📊 Telegram posztok: %d db | Utolsó: %s", ta.postCount, ta.lastPostName)
}

// Name visszaadja a modul nevét
func (ta *TelegramAdapter) Name() string {
	return "Telegram Adapter"
}
