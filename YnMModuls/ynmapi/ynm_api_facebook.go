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

// Facebook Page panel API (free Meta Page API only, no ads/boost).
//
// GET  /facebook -> masked config view + templates + panel draft
// POST /facebook {"action":"save", ...}          settings/secrets
// POST /facebook {"action":"disconnect"}         clear token+secret
// POST /facebook {"action":"oauth-url","state"}  Facebook Login URL
// POST /facebook {"action":"oauth-exchange","code"}
// POST /facebook {"action":"preview", template,title,body,link,image}
// POST /facebook {"action":"draft-save", ...}    editable draft
// POST /facebook {"action":"draft-publish","draft_id"}
// POST /facebook {"action":"draft-clear"}
//
// OWNER ONLY (global role, session token, no localhost/service
// bypass): the app secret and Page token are the installer's own
// secrets in the private YnMConfig/facebook.yaml (0600,
// gitignored). Responses are no-store, secrets are masked, and
// post text/tokens are never logged.

import (
	"encoding/json"
	"log"
	"net/http"
	"strings"
	"time"

	"git.ynm.hu/markus/YnM-Go/YnMModuls/facebook"
)

type facebookRequest struct {
	Action   string `json:"action"`
	State    string `json:"state"`
	Code     string `json:"code"`
	DraftID  string `json:"draft_id"`
	Template string `json:"template"`
	Title    string `json:"title"`
	Body     string `json:"body"`
	Link     string `json:"link"`
	Image    string `json:"image"`
	facebook.Update
}

func facebookReply(w http.ResponseWriter, cfg *facebook.Config, extra map[string]interface{}) {
	out := map[string]interface{}{
		"success":   true,
		"facebook":  cfg.View(),
		"templates": facebook.Templates,
	}
	if d := facebook.LoadDraft(); d != nil {
		out["draft"] = d
	}
	for k, v := range extra {
		out[k] = v
	}
	json.NewEncoder(w).Encode(out)
}

func facebookError(w http.ResponseWriter, status int, err error) {
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]interface{}{
		"success": false, "error": err.Error(),
	})
}

func (p *YnMApiPlugin) handleFacebook(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")

	switch r.Method {
	case http.MethodGet:
		cfg, err := facebook.Load()
		if err != nil {
			facebookError(w, http.StatusInternalServerError, err)
			return
		}
		facebookReply(w, cfg, nil)
	case http.MethodPost:
		var body facebookRequest
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10)).Decode(&body); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			json.NewEncoder(w).Encode(map[string]interface{}{
				"success": false, "error": "Érvénytelen JSON"})
			return
		}
		username := r.Header.Get("X-Username")
		switch body.Action {
		case "save", "disconnect":
			upd := body.Update
			if body.Action == "disconnect" {
				upd.Disconnect = true
			}
			cfg, err := facebook.Apply(upd)
			if err != nil {
				facebookError(w, http.StatusBadRequest, err)
				return
			}
			msg := "Facebook beállítások elmentve (privát config, 0600)."
			if body.Action == "disconnect" {
				msg = "Facebook leválasztva: Page token és App Secret törölve."
			}
			p.logAudit(username, "📘 FACEBOOK", r.RemoteAddr, body.Action)
			facebookReply(w, cfg, map[string]interface{}{"message": msg})
		case "oauth-url":
			cfg, err := facebook.Load()
			if err != nil {
				facebookError(w, http.StatusInternalServerError, err)
				return
			}
			state := strings.TrimSpace(body.State)
			if len(state) < 16 {
				w.WriteHeader(http.StatusBadRequest)
				json.NewEncoder(w).Encode(map[string]interface{}{
					"success": false, "error": "Érvénytelen OAuth state"})
				return
			}
			authURL, err := facebook.OAuthURL(cfg, state)
			if err != nil {
				facebookError(w, http.StatusBadRequest, err)
				return
			}
			facebookReply(w, cfg, map[string]interface{}{"oauth_url": authURL})
		case "oauth-exchange":
			cfg, err := facebook.ExchangeCode(strings.TrimSpace(body.Code))
			if err != nil {
				facebookError(w, http.StatusBadRequest, err)
				return
			}
			p.logAudit(username, "📘 FACEBOOK", r.RemoteAddr, "oauth-connect")
			facebookReply(w, cfg, map[string]interface{}{
				"message": "Facebook oldal összekötve, Page token elmentve (0600). Kapcsold be a posztolást, ha mehet."})
		case "preview":
			cfg, err := facebook.Load()
			if err != nil {
				facebookError(w, http.StatusInternalServerError, err)
				return
			}
			post, err := facebook.Render(body.Template, body.Title, body.Body, body.Link, body.Image)
			if err != nil {
				facebookError(w, http.StatusBadRequest, err)
				return
			}
			extra := map[string]interface{}{"preview": post}
			if err := facebook.CheckGate(cfg, post); err != nil {
				extra["gate_error"] = err.Error()
			}
			facebookReply(w, cfg, extra)
		case "draft-save":
			draft, err := facebook.SaveDraft(body.Template, body.Title, body.Body, body.Link, body.Image)
			if err != nil {
				facebookError(w, http.StatusBadRequest, err)
				return
			}
			cfg, err := facebook.Load()
			if err != nil {
				facebookError(w, http.StatusInternalServerError, err)
				return
			}
			extra := map[string]interface{}{
				"message": "Tervezet elmentve, szerkeszthető poszt előtt.",
				"draft":   draft,
			}
			if err := facebook.CheckGate(cfg, draft.Post); err != nil {
				extra["gate_error"] = err.Error()
			}
			facebookReply(w, cfg, extra)
		case "draft-publish":
			draft := facebook.LoadDraft()
			if draft == nil || draft.ID != strings.TrimSpace(body.DraftID) {
				w.WriteHeader(http.StatusBadRequest)
				json.NewEncoder(w).Encode(map[string]interface{}{
					"success": false, "error": "Nincs ilyen tervezet (mentsd újra)"})
				return
			}
			cfg, err := facebook.Load()
			if err != nil {
				facebookError(w, http.StatusInternalServerError, err)
				return
			}
			postID, err := facebook.Publish(cfg, draft.Post)
			if err != nil {
				kind := facebook.ErrGraph
				if pe, ok := err.(*facebook.PublishError); ok {
					kind = pe.Kind
				}
				log.Printf("facebook: %s owner=%s publish failed kind=%s (panel)",
					time.Now().Format("2006-01-02 15:04:05"), username, kind)
				facebookError(w, http.StatusBadRequest, err)
				return
			}
			facebook.ClearDraft()
			log.Printf("facebook: %s owner=%s published post_id=%s draft=%v (panel)",
				time.Now().Format("2006-01-02 15:04:05"), username, postID, cfg.DraftMode)
			p.logAudit(username, "📘 FACEBOOK", r.RemoteAddr, "publish "+postID)
			msg := "Facebook poszt kiment. Poszt ID: " + postID
			if cfg.DraftMode {
				msg = "Facebook draft létrehozva az oldalon. Poszt ID: " + postID
			}
			facebookReply(w, cfg, map[string]interface{}{
				"message": msg, "post_id": postID, "draft": nil})
		case "draft-clear":
			facebook.ClearDraft()
			cfg, err := facebook.Load()
			if err != nil {
				facebookError(w, http.StatusInternalServerError, err)
				return
			}
			facebookReply(w, cfg, map[string]interface{}{
				"message": "Tervezet törölve.", "draft": nil})
		default:
			w.WriteHeader(http.StatusBadRequest)
			json.NewEncoder(w).Encode(map[string]interface{}{
				"success": false, "error": "Ismeretlen művelet"})
		}
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"success": false, "error": "Method not allowed"})
	}
}
