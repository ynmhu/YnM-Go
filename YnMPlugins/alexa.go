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

package ynm

import (
    "bytes"
    "encoding/json"
    "fmt"
    	"git.ynm.hu/markus/YnM-Go/internal/httpx"
    "strings"
    
    "git.ynm.hu/markus/YnM-Go/YnMIrC"
)

type AlexaPlugin struct {
    bot        *YnMIrC.Client
    nodeRedURL string
}

func NewAlexaPlugin(bot *YnMIrC.Client, nodeRedURL string) (*AlexaPlugin, error) {
    if nodeRedURL == "" {
        return nil, fmt.Errorf("nodeRedURL nem lehet üres")
    }
    
    return &AlexaPlugin{
        bot:        bot,
        nodeRedURL: nodeRedURL,
    }, nil
}

func (p *AlexaPlugin) HandleMessage(msg YnMIrC.Message) string {
    lowerText := strings.ToLower(msg.Text)
    
    // 1. !kell parancs → "New movie was requested"
    if strings.HasPrefix(lowerText, "!kell") {
        go p.sendToAlexa("New movie was requested")
        return "" // Nem válaszol IRC-en
    }
    
    // 2. Ha valaki említi "Markus"-t → "Markus, you were highlighted"
    if strings.Contains(lowerText, "markus") {
        go p.sendToAlexa("Markus, you were highlighted")
        return "" // Nem válaszol IRC-en
    }
    
    return ""
}

func (p *AlexaPlugin) sendToAlexa(text string) {
    payload := map[string]string{
        "text": text,
    }
    
    jsonData, _ := json.Marshal(payload)
    
    resp, err := httpx.Post(
        p.nodeRedURL,
        "application/json",
        bytes.NewBuffer(jsonData),
    )
    
    if err != nil {
        fmt.Printf("[Alexa] HTTP hiba: %v\n", err)
        return
    }
    defer resp.Body.Close()
    
    fmt.Printf("[Alexa] Üzenet elküldve: %s (HTTP %d)\n", text, resp.StatusCode)
}

func (p *AlexaPlugin) OnTick() []YnMIrC.Message {
    return nil
}
