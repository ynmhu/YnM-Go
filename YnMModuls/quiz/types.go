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

// YnMModuls/quiz/types.go
package quiz

import (
    "sync"
    "time"
)

type Question struct {
    ID       int      `json:"id"`
    Text     string   `json:"text"`
    Options  []string `json:"options"`
    Correct  int      `json:"correct"`
    Category string   `json:"category"`
}

type PlayerAnswer struct {
    Nick      string
    Answer    int
    IsCorrect bool
    Time      time.Time
}

type Game struct {
    Channel    string
    Questions  []Question
    CurrentQ   int
    Active     bool
    Answers    map[string]PlayerAnswer
    Timer      *time.Timer
    Mu         sync.Mutex
    StartTime  time.Time
    Scores     map[string]int
}

type QuizService struct {
    Games      map[string]*Game
    Questions  []Question
    Mu         sync.RWMutex
    Bot        interface{} // YnM bot példány
}
