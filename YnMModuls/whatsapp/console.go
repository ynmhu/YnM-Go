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

package whatsapp

// Owner console support: session state and on-demand QR pairing for
// the WhatsApp integration. The QR code is generated only when the
// owner clicks in the panel, is returned only through the owner-only
// API, and is never logged or stored.

import (
	"encoding/base64"
	"fmt"
	"log"
	"sort"
	"sync"
	"time"

	"github.com/skip2/go-qrcode"
)

// ConsoleStatus is the owner-visible WhatsApp session state.
// It deliberately contains no phone number and no group JID.
type ConsoleStatus struct {
	Enabled            bool              `json:"enabled"`
	Connected          bool              `json:"connected"`
	LoggedIn           bool              `json:"logged_in"`
	Pairing            bool              `json:"pairing"`
	ManualDisconnected bool              `json:"manual_disconnected"`
	GroupsMapped       int               `json:"groups_mapped"`
	Channels           []string          `json:"channels"`
	QRPngBase64        string            `json:"qr_png_base64,omitempty"`
	QRExpiresInSec     int               `json:"qr_expires_in_sec,omitempty"`
	Message            string            `json:"message,omitempty"`
	YnMAccount         *YnMAccountStatus `json:"ynm_account,omitempty"`
}

var (
	consoleMu     sync.RWMutex
	consolePlugin *Plugin
)

// RegisterConsole publishes the running plugin for the owner API.
func RegisterConsole(p *Plugin) {
	consoleMu.Lock()
	defer consoleMu.Unlock()
	consolePlugin = p
}

// Console returns the running WhatsApp plugin, if any.
func Console() *Plugin {
	consoleMu.RLock()
	defer consoleMu.RUnlock()
	return consolePlugin
}

// Status reports the current session state for the owner console.
func (p *Plugin) Status() ConsoleStatus {
	channels := make([]string, 0, len(p.cfg.GroupChannels))
	for _, ch := range p.cfg.GroupChannels {
		channels = append(channels, ch)
	}
	sort.Strings(channels)
	st := ConsoleStatus{
		Enabled:      true,
		GroupsMapped: len(p.cfg.GroupChannels),
		Channels:     channels,
	}
	if p.waClient != nil {
		st.Connected = p.waClient.IsConnected()
		st.LoggedIn = p.waClient.Store.ID != nil
	}
	p.pairingMutex.Lock()
	st.Pairing = p.pairing
	st.ManualDisconnected = p.manualDisconnected
	if p.pairing && p.qrCode != "" && time.Now().Before(p.qrExpiry) {
		if png, err := qrcode.Encode(p.qrCode, qrcode.Medium, 320); err == nil {
			st.QRPngBase64 = base64.StdEncoding.EncodeToString(png)
			st.QRExpiresInSec = int(time.Until(p.qrExpiry).Seconds())
		}
	}
	p.pairingMutex.Unlock()
	ynmSt := p.YnMAccountStatus()
	st.YnMAccount = &ynmSt
	return st
}

// StartPairing begins QR pairing on owner request. It returns as soon
// as the first QR code is available (or pairing is unnecessary).
// The code rotates until scanned, success, or a 3-minute timeout.
func (p *Plugin) StartPairing() (ConsoleStatus, error) {
	if p.waClient == nil {
		return p.Status(), fmt.Errorf("whatsapp modul nem fut")
	}
	if p.waClient.Store.ID != nil {
		st := p.Status()
		st.Message = "Már párosítva van, QR nem kell."
		return st, nil
	}
	p.pairingMutex.Lock()
	if p.pairing {
		p.pairingMutex.Unlock()
		return p.Status(), nil
	}
	p.pairing = true
	p.manualDisconnected = false
	p.qrCode = ""
	p.pairingMutex.Unlock()

	qrChan, err := p.waClient.GetQRChannel(p.ctx)
	if err != nil {
		p.endPairing()
		return p.Status(), fmt.Errorf("QR csatorna hiba: %w", err)
	}
	if err := p.waClient.Connect(); err != nil {
		p.endPairing()
		return p.Status(), fmt.Errorf("WhatsApp csatlakozás hiba: %w", err)
	}
	log.Println("WhatsApp QR párosítás indítva owner console-ból (kód nem logolódik)")

	firstCode := make(chan struct{}, 1)
	go func() {
		timeout := time.After(3 * time.Minute)
		for {
			select {
			case <-timeout:
				log.Println("WhatsApp QR párosítás lejárt (3 perc)")
				p.waClient.Disconnect()
				p.endPairing()
				return
			case evt, ok := <-qrChan:
				if !ok {
					p.endPairing()
					return
				}
				switch evt.Event {
				case "code":
					p.pairingMutex.Lock()
					p.qrCode = evt.Code
					// WhatsApp QR codes rotate roughly every 20-60s.
					p.qrExpiry = time.Now().Add(60 * time.Second)
					p.pairingMutex.Unlock()
					select {
					case firstCode <- struct{}{}:
					default:
					}
				case "success":
					log.Println("✅ WhatsApp QR párosítás sikeres")
					p.endPairing()
					return
				default:
					if len(evt.Event) > 4 && evt.Event[:4] == "err-" {
						log.Printf("WhatsApp QR párosítás hiba: %s", evt.Event)
						p.endPairing()
						return
					}
				}
			}
		}
	}()

	select {
	case <-firstCode:
	case <-time.After(25 * time.Second):
		return p.Status(), fmt.Errorf("QR kód nem érkezett időben, próbáld újra")
	}
	return p.Status(), nil
}

func (p *Plugin) endPairing() {
	p.pairingMutex.Lock()
	p.pairing = false
	p.qrCode = ""
	p.pairingMutex.Unlock()
}

// Connect manually (re)connects with the stored session.
func (p *Plugin) Connect() (ConsoleStatus, error) {
	if p.waClient == nil {
		return p.Status(), fmt.Errorf("whatsapp modul nem fut")
	}
	p.pairingMutex.Lock()
	p.manualDisconnected = false
	p.pairingMutex.Unlock()
	if p.waClient.Store.ID == nil {
		return p.Status(), fmt.Errorf("nincs tárolt session, QR párosítás kell")
	}
	if !p.waClient.IsConnected() {
		if err := p.waClient.Connect(); err != nil {
			return p.Status(), err
		}
	}
	st := p.Status()
	st.Message = "Csatlakozás indítva."
	return st, nil
}

// Disconnect manually disconnects; auto-reconnect stays off until
// the owner connects again or restarts the bot.
func (p *Plugin) Disconnect() ConsoleStatus {
	p.pairingMutex.Lock()
	p.manualDisconnected = true
	p.pairingMutex.Unlock()
	if p.waClient != nil {
		p.waClient.Disconnect()
	}
	st := p.Status()
	st.Message = "WhatsApp leválasztva (kézi). Újracsatlakozás owner console-ból."
	return st
}
