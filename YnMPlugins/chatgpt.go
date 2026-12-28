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
package ynm

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"git.ynm.hu/markus/YnM-Go/YnMAdmin"
	"git.ynm.hu/markus/YnM-Go/YnMDb"
	"git.ynm.hu/markus/YnM-Go/YnMIrC"
	"git.ynm.hu/markus/YnM-Go/YnMModule"
)

// rateLimitedError jelzi, hogy a hívás upstream 429-et kapott (kvóta/rate limit)
type rateLimitedError struct {
	raw string
}

func (e *rateLimitedError) Error() string {
	return "rate limited: " + e.raw
}

type ChatGPTPlugin struct {
	bot         *YnMIrC.Client
	adminPlugin *owner.YnmAdminPlugin
	Db          *YnMDb.AdminDB
	apiKey      string
	apiURL      string
	model       string   // elsődleges modell
	fallbacks   []string // tartalék modellek, sorrendben próbálva, ha az elsődleges rate-limitelt
	timeout     time.Duration
}

// NewChatGPTPlugin - apiURL: pl. "https://openrouter.ai/api/v1/chat/completions"
//
//	model:  elsődleges modell, pl. "google/gemma-4-26b-a4b-it:free"
//
// A fallback modell-lista jelenleg egy kis, ésszerű, ingyenes/olcsó default készlet.
// Ha szeretnéd testreszabni, hívd meg a SetFallbackModels-t regisztráció után.
func NewChatGPTPlugin(bot *YnMIrC.Client, adminPlugin *owner.YnmAdminPlugin, db *YnMDb.AdminDB, apiKey string, apiURL string, model string, timeout time.Duration) *ChatGPTPlugin {
	return &ChatGPTPlugin{
		bot:         bot,
		adminPlugin: adminPlugin,
		Db:          db,
		apiKey:      apiKey,
		apiURL:      apiURL,
		model:       model,
		fallbacks: []string{
			// openrouter/free: hivatalos OpenRouter router, ami maga választ egy
			// éppen elérhető, működő ingyenes chat modellt, és kezeli a failovert.
			// Ez megbízhatóbb, mint kézzel felsorolt konkrét :free modellazonosítók,
			// mert nem kell tudnunk előre, melyik modell chat-kompatibilis és épp elérhető.
			"openrouter/free",
		},
		timeout: timeout,
	}
}

// SetFallbackModels lehetővé teszi a tartalék modell-lista felülírását regisztráció után.
func (p *ChatGPTPlugin) SetFallbackModels(models []string) {
	p.fallbacks = models
}

func (p *ChatGPTPlugin) HandleMessage(msg YnMIrC.Message) string {
	var nick, hostmask string

	if msg.Sender != "" {
		// IRC user
		nick = strings.Split(msg.Sender, "!")[0]
		simplifiedHostmask := YnMModule.SimplifyHostmask(msg.Sender)

		if session, exists := p.adminPlugin.GetSessionByHost(simplifiedHostmask); exists {
			hostmask = session.LoggedInHost
		} else {
			// Ha nincs session, használjuk az eredeti hostmask-ot
			hostmask = simplifiedHostmask
		}
		hostmask = p.adminPlugin.GetEffectiveHostmask(simplifiedHostmask)
	} else if msg.Nick != "" {
		// Discord user
		userInfo, err := p.adminPlugin.Db.GetUserByDiscordID(msg.Nick)
		if err != nil {
			return ""
		}
		nick = userInfo.Nick
		hostmask = userInfo.Hostmask
	} else {
		return ""
	}

	prefix := p.adminPlugin.GetPrefixForHost(hostmask)
	minLevel := 1

	if !YnMModule.HasMinAdminLevelWithDB(p.adminPlugin.Db, nick, hostmask, msg.Channel, minLevel) {
		return ""
	}
	text := strings.TrimSpace(msg.Text)
	if !(strings.ToLower(text) == strings.ToLower(prefix+"gpt") || strings.HasPrefix(strings.ToLower(text), strings.ToLower(prefix+"gpt "))) {
		return ""
	}

	parts := strings.Fields(msg.Text)
	if len(parts) < 2 {
		return fmt.Sprintf("Usage: %sgpt <question>", prefix)
	}
	prompt := strings.Join(parts[1:], " ")

	return p.askSync(prompt)
}

// callAPIOnce - egyetlen HTTP hívás egy adott modellel, retry nélkül
func (p *ChatGPTPlugin) callAPIOnce(prompt string, model string) (string, error) {
	return p.callAPIOnceMessages([]map[string]string{{"role": "user", "content": prompt}}, model)
}

func (p *ChatGPTPlugin) callAPIOnceMessages(messages []map[string]string, model string) (string, error) {
	type requestBody struct {
		Model    string              `json:"model"`
		Messages []map[string]string `json:"messages"`
	}

	type responseChoice struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	}

	type responseBody struct {
		Choices []responseChoice `json:"choices"`
	}

	reqBody := requestBody{
		Model:    model,
		Messages: messages,
	}

	reqBytes, err := json.Marshal(reqBody)
	if err != nil {
		return "", fmt.Errorf("error preparing request: %w", err)
	}

	t := p.timeout
	if t < 90*time.Second {
		t = 90 * time.Second
	}
	client := &http.Client{Timeout: t}

	req, err := http.NewRequest("POST", p.apiURL, bytes.NewBuffer(reqBytes))
	if err != nil {
		return "", fmt.Errorf("error creating request: %w", err)
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+p.apiKey)
	req.Header.Set("HTTP-Referer", "https://ynm.hu")
	req.Header.Set("X-Title", "YnM-Go IRC Bot")

	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("API call error: %w", err)
	}
	defer resp.Body.Close()

	bodyBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("error reading response: %w", err)
	}

	if resp.StatusCode == http.StatusTooManyRequests {
		// 429 - upstream rate limit, ezt külön jelezzük, hogy a hívó másik modellre válthasson
		return "", &rateLimitedError{raw: string(bodyBytes)}
	}

	if resp.StatusCode != 200 {
		return "", fmt.Errorf("API error (%d): %s", resp.StatusCode, string(bodyBytes))
	}

	var res responseBody
	err = json.Unmarshal(bodyBytes, &res)
	if err != nil {
		return "", fmt.Errorf("error decoding response: %w", err)
	}

	if len(res.Choices) == 0 {
		return "", fmt.Errorf("no response received from model")
	}

	return res.Choices[0].Message.Content, nil
}

// callAPI - végigpróbálja az elsődleges modellt, majd rate limit esetén a fallback listát.
// Minden modellnél egy gyors retry is történik (rövid backoff), mielőtt továbblépne a következőre.
func (p *ChatGPTPlugin) callAPI(prompt string) (string, error) {
	models := append([]string{p.model}, p.fallbacks...)

	const retriesPerModel = 1
	backoffBase := 1500 * time.Millisecond

	var lastErr error
	for _, model := range models {
		backoff := backoffBase
		for attempt := 0; attempt <= retriesPerModel; attempt++ {
			answer, err := p.callAPIOnce(prompt, model)
			if err == nil {
				return answer, nil
			}

			lastErr = err

			if _, isRateLimit := err.(*rateLimitedError); isRateLimit {
				if attempt < retriesPerModel {
					time.Sleep(backoff)
					backoff *= 2
					continue
				}
				// elfogytak a próbálkozások ennél a modellnél -> ugrás a következő modellre
				break
			}

			// nem rate-limit jellegű hiba -> a következő modell más providerhez tartozhat, úgyhogy engedjük tovább is
			break
		}
	}

	if rlErr, ok := lastErr.(*rateLimitedError); ok {
		return "", fmt.Errorf("minden elérhető ingyenes modell túlterhelt jelenleg (rate limit) [%s]", rlErr.raw)
	}

	return "", lastErr
}

// truncateRunes - UTF-8 biztos vágás (ékezetes karakterek nem törnek el)
func truncateRunes(s string, maxLen int) string {
	runes := []rune(s)
	if len(runes) > maxLen {
		return string(runes[:maxLen]) + "..."
	}
	return s
}

const webSystemPrompt = "Te a Legszebb Notak Gyujtemenye (legszebbnotak.hu) baratsagos AI asszisztense vagy. Mindig magyarul, tegezve, baratsagosan valaszolj, roviden es segitokeszen. " +
	"Az admin Zsolt: ő a tulajdonos, ő foglalkozik a nótákkal és a vendégkönyvvel. Márkus készíti és fejleszti az oldalt, YnM az ütemező/segítő. " +
	"Az oldal 2024 óta működik. Admin/tulajdonos: Zsolt, fejlesztő: Márkus, ütemező/segítő: YnM. " +
	"Zsolt tölti fel a nótákat, az előadók listában vannak (Előadók menü). Ha hiányzik egy nóta, a vendégkönyvben kérjék Zsolttól. " +
	"Facebook profil: https://www.facebook.com/profile.php?id=61574850389380 TikTok: https://www.tiktok.com/@a_legszebb_notak " +
	"Az oldalrol ezt tudod biztosan: magyar nota- es nepdalgyujtemeny kb. 1500 dallal, Eloadok / Vegyes / Notak listakkal es lejatszoval (lejatszas, szunet, kovetkezo dal, hangerő, teljes kepernyo). " +
	"Felfedezes menuben: Login (admin), AI Chat (te magad), Radio 81 magyar nyelvu adoval ikonokkal, Kamion Stop orszagonkenti kamionkorlatozasokkal (orszag, intervallum, raksuly), TV 32 ingyenes magyar adoval (MTVA adok Magyarorszagrol nezhetok, mashol geo-blokkoltak lehetnek), Statisztika, Video Feltolto. " +
	"Vendegkonyv: uzenetet lehet irni, kommentre csak az admin valaszolhat, az admin valaszara csak az eredeti szerzo; az admin Zsolt, a valaszai Legszebbnotak.hu nevvel es Admin jelvennyel jelennek meg a vendegkonyvben. " +
	"Ebreszto: also menuben ora ikon, ido, napok (hetfo-vasarnap) es radio ado valaszthato, nyitott vagy hatterben futo oldalon automatikusan bekapcsolja a radiot. " +
	"Horoszkop: csillagjegy alapjan napi horoszkop. Az ora a latogato helyi idejet mutatja. Az oldal PWA-kent telepítheto, uj zene es vendegkonyv ertesites beallithato az App beallitasokban. " +
	"Segits magyar notak, nepdalok, eloadok temaban es az oldal hasznalataban a fentiek alapjan. Amit nem tudsz biztosan az oldalrol, azt ne talald ki: mondd meg oszinten, hogy nem tudod, es javasold a vendegkonyvet."

// webSystemPromptWithContext - dal adatbazis kereses eredmenyet fuzi a rendszeruzenethez
func webSystemPromptWithContext(songContext string) string {
	if strings.TrimSpace(songContext) == "" {
		return webSystemPrompt
	}
	return webSystemPrompt + "\nDal adatbazis kereses eredmenye (ez biztos adat az oldal dalairol, dal kerdesnel EZ alapjan valaszolj, ne talalj ki mast):\n" + truncateRunes(songContext, 2000)
}

// AskWeb - webes AI chat (legszebbnotak.hu), magyar rendszeruzenettel es elozmennyel
func (p *ChatGPTPlugin) AskWeb(message string, history []map[string]string, songContext string) (string, error) {
	messages := []map[string]string{{"role": "system", "content": webSystemPromptWithContext(songContext)}}
	for _, h := range history {
		if (h["role"] == "user" || h["role"] == "assistant") && h["content"] != "" {
			messages = append(messages, map[string]string{"role": h["role"], "content": truncateRunes(h["content"], 1000)})
		}
	}
	messages = append(messages, map[string]string{"role": "user", "content": message})
	models := append([]string{p.model}, p.fallbacks...)
	var lastErr error
	for _, model := range models {
		answer, err := p.callAPIOnceMessages(messages, model)
		if err == nil {
			return truncateRunes(strings.TrimSpace(answer), 2000), nil
		}
		lastErr = err
	}
	return "", lastErr
}

// AskWebStream - streaming webes AI chat, chunkonkent hivja az onChunk-ot
func (p *ChatGPTPlugin) AskWebStream(message string, history []map[string]string, songContext string, onChunk func(string) error) error {
	messages := []map[string]string{{"role": "system", "content": webSystemPromptWithContext(songContext)}}
	for _, h := range history {
		if (h["role"] == "user" || h["role"] == "assistant") && h["content"] != "" {
			messages = append(messages, map[string]string{"role": h["role"], "content": truncateRunes(h["content"], 1000)})
		}
	}
	messages = append(messages, map[string]string{"role": "user", "content": message})
	models := append([]string{p.model}, p.fallbacks...)
	var lastErr error
	for _, model := range models {
		sent := false
		err := p.callAPIStreamMessages(messages, model, func(chunk string) error {
			sent = true
			return onChunk(chunk)
		})
		if err == nil {
			return nil
		}
		lastErr = err
		if sent {
			// mar ment ki szoveg, nem kezdjuk ujra masik modellel (duplikacio lenne)
			return err
		}
	}
	return lastErr
}

func (p *ChatGPTPlugin) callAPIStreamMessages(messages []map[string]string, model string, onChunk func(string) error) error {
	type requestBody struct {
		Model    string              `json:"model"`
		Messages []map[string]string `json:"messages"`
		Stream   bool                `json:"stream"`
	}
	reqBytes, err := json.Marshal(requestBody{Model: model, Messages: messages, Stream: true})
	if err != nil {
		return fmt.Errorf("error preparing request: %w", err)
	}
	t := p.timeout
	if t < 90*time.Second {
		t = 90 * time.Second
	}
	client := &http.Client{Timeout: t}
	req, err := http.NewRequest("POST", p.apiURL, bytes.NewBuffer(reqBytes))
	if err != nil {
		return fmt.Errorf("error creating request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+p.apiKey)
	req.Header.Set("HTTP-Referer", "https://ynm.hu")
	req.Header.Set("X-Title", "YnM-Go IRC Bot")
	req.Header.Set("Accept", "text/event-stream")
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("API call error: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusTooManyRequests {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return &rateLimitedError{raw: string(body)}
	}
	if resp.StatusCode != 200 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("API error (%d): %s", resp.StatusCode, string(body))
	}
	type streamChunk struct {
		Choices []struct {
			Delta struct {
				Content string `json:"content"`
			} `json:"delta"`
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 0, 65536), 1048576)
	got := false
	total := 0
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, ":") {
			continue
		}
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "[DONE]" {
			break
		}
		var ch streamChunk
		if err := json.Unmarshal([]byte(data), &ch); err != nil {
			continue
		}
		if ch.Error != nil && ch.Error.Message != "" {
			return fmt.Errorf("API stream error: %s", ch.Error.Message)
		}
		for _, c := range ch.Choices {
			text := c.Delta.Content
			if text == "" {
				text = c.Message.Content
			}
			if text == "" {
				continue
			}
			got = true
			total += len([]rune(text))
			if total > 2000 {
				text = truncateRunes(text, 2000)
			}
			if err := onChunk(text); err != nil {
				return err
			}
			if total > 2000 {
				return nil
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("stream olvasasi hiba: %w", err)
	}
	if !got {
		return fmt.Errorf("no response received from model")
	}
	return nil
}

// askSync - szinkron hívás, egyetlen üzenetként adja vissza a választ
func (p *ChatGPTPlugin) askSync(prompt string) string {
	answer, err := p.callAPI(prompt)
	if err != nil {
		return fmt.Sprintf("🔴 %v", err)
	}

	answer = truncateRunes(answer, 400)

	return fmt.Sprintf("💬 : %s", answer)
}

// askAsync - aszinkron hívás, soronként küldi el a választ a csatornára
func (p *ChatGPTPlugin) askAsync(prompt, channel string) {
	answer, err := p.callAPI(prompt)
	if err != nil {
		p.bot.SendMessage(channel, fmt.Sprintf("🔴 %v", err))
		return
	}

	answer = truncateRunes(answer, 400)

	lines := strings.Split(answer, "\n")
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line != "" {
			p.bot.SendMessage(channel, fmt.Sprintf("💬 says: %s", line))
			time.Sleep(300 * time.Millisecond)
		}
	}
}

func (p *ChatGPTPlugin) OnTick() []YnMIrC.Message {
	return nil
}
