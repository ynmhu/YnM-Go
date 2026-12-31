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

package YnMDebug

import (
    "fmt"
    "strings"
    "sync"
    "time"
)

var Channel = "#YnM"
var SendRawFunc func(msg string) error

// Belső flag a végtelen ciklus elkerülésére
var internalLogging = false

// Flood védelem: percenként max 10 sor megy IRC-re, a többi összevonva jelződik.
var (
    rateMu      sync.Mutex
    rateWindow  time.Time
    rateCount   int
    rateDropped int
)

func sendToChannel(text string) {
    if SendRawFunc == nil || internalLogging {
        return
    }
    rateMu.Lock()
    now := time.Now()
    if now.Sub(rateWindow) > time.Minute {
        dropped := rateDropped
        rateWindow, rateCount, rateDropped = now, 0, 0
        rateMu.Unlock()
        if dropped > 0 {
            _ = SendRawFunc(fmt.Sprintf("PRIVMSG %s :[debug] %d további sor elnyomva (flood védelem)", Channel, dropped))
        }
        rateMu.Lock()
    }
    if rateCount >= 10 {
        rateDropped++
        rateMu.Unlock()
        return
    }
    rateCount++
    rateMu.Unlock()
    line := strings.TrimSpace(strings.ReplaceAll(text, "\n", " "))
    if len(line) > 400 {
        line = line[:400] + "..."
    }
    _ = SendRawFunc(fmt.Sprintf("PRIVMSG %s :%s", Channel, line))
}

func Log(a ...any) {
    text := fmt.Sprintln(a...)
    fmt.Print(text) // konzolra mindig
    
    sendToChannel(text)
}

func Logf(format string, a ...any) {
    text := fmt.Sprintf(format, a...)
    fmt.Println(text) // konzolra mindig
    
    sendToChannel(text)
}

func LogInternal(a ...any) {
    internalLogging = true
    defer func() { internalLogging = false }()
    
    text := fmt.Sprintln(a...)
    fmt.Print(text) 
}

func LogfInternal(format string, a ...any) {
    internalLogging = true
    defer func() { internalLogging = false }()
    
    text := fmt.Sprintf(format, a...)
    fmt.Println(text) 
}
