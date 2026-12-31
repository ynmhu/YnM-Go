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

package ynmapi

// Web Help buborék API (Márkus, 2026-12-31).
// - POST /web-help/message és GET /web-help/messages: CSAK
//   localhostról (a weboldal PHP-ja hívja, rate limit + honeypot
//   ott van), látogató üzenet -> IRC cél szoba + WhatsApp privát.
// - GET /web-help/status: buborék be van-e kapcsolva (PHP render).
// - GET/POST /web-help/config: panel Bot Control, owner/admin.

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"git.ynm.hu/markus/YnM-Go/internal/webhelp"
)

// SetWebHelpNotifyCallback registers the IRC+WhatsApp delivery
// (PluginManager.NotifyWebHelp).
func (p *YnMApiPlugin) SetWebHelpNotifyCallback(cb func(text string)) {
	p.webHelpNotifyCallback = cb
}

func webHelpLocalOnly(w http.ResponseWriter, r *http.Request) bool {
	host := r.RemoteAddr
	if i := strings.LastIndex(host, ":"); i > 0 {
		host = host[:i]
	}
	host = strings.Trim(host, "[]")
	if host != "127.0.0.1" && host != "::1" {
		http.Error(w, `{"success":false,"error":"local only"}`, http.StatusForbidden)
		return false
	}
	return true
}

func (p *YnMApiPlugin) handleWebHelpStatus(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if !webHelpLocalOnly(w, r) {
		return
	}
	cfg := webhelp.LoadConfig()
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"success": true, "enabled": cfg.Enabled,
	})
}

func (p *YnMApiPlugin) handleWebHelpMessage(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPost {
		http.Error(w, `{"success":false,"error":"method"}`, http.StatusMethodNotAllowed)
		return
	}
	if !webHelpLocalOnly(w, r) {
		return
	}
	cfg := webhelp.LoadConfig()
	if !cfg.Enabled {
		http.Error(w, `{"success":false,"error":"disabled"}`, http.StatusForbidden)
		return
	}
	var in struct {
		Token   string `json:"token"`
		Name    string `json:"name"`
		Lang    string `json:"lang"`
		Message string `json:"message"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&in); err != nil {
		http.Error(w, `{"success":false,"error":"bad request"}`, http.StatusBadRequest)
		return
	}
	now := time.Now()
	sess, plainToken, first, promoted, active, err := webhelp.AddVisitorMessage(in.Token, in.Name, in.Lang, in.Message, now)
	if p.webHelpNotifyCallback != nil && promoted != nil {
		// Aktív lejárt, következő lépett elő: értesítés Márkusnak.
		_, waiting, _ := webhelp.QueueSnapshot(now)
		p.webHelpNotifyCallback(webhelp.PromotedNotifyText(promoted, len(waiting)))
	}
	if err != nil {
		if errors.Is(err, webhelp.ErrRateLimit) {
			http.Error(w, `{"success":false,"error":"rate_limit"}`, http.StatusTooManyRequests)
			return
		}
		http.Error(w, `{"success":false,"error":"empty"}`, http.StatusBadRequest)
		return
	}
	if p.webHelpNotifyCallback != nil {
		switch {
		case sess.State == webhelp.StateActive:
			p.webHelpNotifyCallback(webhelp.NotifyText(sess, webhelp.SanitizeText(in.Message)))
		case first:
			// Sorba kerüléskor egy értesítés; további üzenetei
			// nem floodolják Márkust, aktívvá váláskor mennek át.
			p.webHelpNotifyCallback(webhelp.QueueNotifyText(sess, active))
		}
	}
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"success": true, "code": sess.Code, "token": plainToken,
		"state": sess.State, "queue_pos": sess.QueuePos,
		"messages": sess.Messages,
	})
}

func (p *YnMApiPlugin) handleWebHelpMessages(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if !webHelpLocalOnly(w, r) {
		return
	}
	after, _ := strconv.ParseInt(r.URL.Query().Get("after"), 10, 64)
	code, state, queuePos, msgs, expired, closed, found := webhelp.MessagesAfter(
		r.URL.Query().Get("token"), after, time.Now())
	if msgs == nil {
		msgs = []webhelp.Message{}
	}
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"success": true, "found": found, "expired": expired, "closed": closed,
		"code": code, "state": state, "queue_pos": queuePos, "messages": msgs,
	})
}

func (p *YnMApiPlugin) handleWebHelpConfig(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	username := r.Header.Get("X-Username")
	switch r.Method {
	case http.MethodGet:
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"success": true, "settings": webhelp.LoadConfig(),
		})
	case http.MethodPost:
		var body struct {
			Enabled  *bool   `json:"enabled"`
			Channel  *string `json:"channel"`
			WhatsApp *bool   `json:"whatsapp"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&body); err != nil {
			mainBotError(w, http.StatusBadRequest, "Érvénytelen JSON")
			return
		}
		cfg := webhelp.LoadConfig()
		if body.Enabled != nil {
			cfg.Enabled = *body.Enabled
		}
		if body.Channel != nil {
			cfg.Channel = strings.TrimSpace(*body.Channel)
		}
		if body.WhatsApp != nil {
			cfg.WhatsApp = *body.WhatsApp
		}
		saved, err := webhelp.SaveConfig(cfg)
		if err != nil {
			mainBotError(w, http.StatusBadRequest, err.Error())
			return
		}
		if p.client != nil && saved.Channel != "" && p.client.IsConnected() && !p.client.InChannel(saved.Channel) {
			p.client.Join(saved.Channel)
		}
		p.logAudit(username, "🆘 WEB_HELP", r.RemoteAddr,
			"enabled="+strconv.FormatBool(saved.Enabled)+" szoba="+saved.Channel+
				" whatsapp="+strconv.FormatBool(saved.WhatsApp))
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"success": true, "settings": saved,
			"message": "Mentve, restart nélkül érvényes.",
		})
	default:
		mainBotError(w, http.StatusMethodNotAllowed, "Method not allowed")
	}
}
