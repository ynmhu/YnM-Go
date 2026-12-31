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

// WhatsApp group <-> IRC channel mapping managed from the panel
// (Márkus, 2026-12-30). Group JIDs live only in the private config
// and the owner panel; they are never logged.

import (
	"fmt"
	"sort"
	"strings"
)

// GroupInfo is one joined WhatsApp group for the owner panel.
type GroupInfo struct {
	JID            string `json:"jid"`
	Name           string `json:"name"`
	Channel        string `json:"channel"`
	Mapped         bool   `json:"mapped"`
	PuppetEnabled  bool   `json:"puppet_enabled"`
	RelayDirection string `json:"relay_direction"`
}

// ListGroups returns every group the bot is in, with its current
// IRC mapping (empty = unmapped, relay off until mapped).
func (p *Plugin) ListGroups() ([]GroupInfo, error) {
	out := []GroupInfo{}
	seen := map[string]bool{}
	if p.waClient != nil && p.waClient.IsConnected() {
		groups, err := p.waClient.GetJoinedGroups(p.ctx)
		if err != nil {
			return nil, err
		}
		for _, g := range groups {
			jid := g.JID.String()
			seen[jid] = true
			channel := p.cfg.GroupChannels[jid]
			out = append(out, GroupInfo{
				JID: jid, Name: g.Name, Channel: channel,
				Mapped: channel != "", PuppetEnabled: p.cfg.Puppets.Channels[strings.ToLower(channel)],
				RelayDirection: p.cfg.relayDirectionForGroup(jid),
			})
		}
	}
	// Mapped groups the client does not list right now still show.
	for jid, channel := range p.cfg.GroupChannels {
		if !seen[jid] {
			out = append(out, GroupInfo{
				JID: jid, Name: channel, Channel: channel,
				Mapped: true, PuppetEnabled: p.cfg.Puppets.Channels[strings.ToLower(channel)],
				RelayDirection: p.cfg.relayDirectionForGroup(jid),
			})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// SetGroupChannel maps (or with empty channel, unmaps) a WhatsApp
// group to an IRC channel and persists it to the private config.
// Takes effect immediately for relay and commands.
func (p *Plugin) SetGroupChannel(jid, channel string) error {
	jid = strings.TrimSpace(jid)
	channel = strings.TrimSpace(channel)
	if !strings.HasSuffix(jid, "@g.us") {
		return fmt.Errorf("érvénytelen csoport")
	}
	if channel != "" && !strings.HasPrefix(channel, "#") && !strings.HasPrefix(channel, "&") {
		return fmt.Errorf("a csatorna # jellel kezdődjön")
	}
	p.cfgMutex.Lock()
	defer p.cfgMutex.Unlock()
	if p.cfg.GroupChannels == nil {
		p.cfg.GroupChannels = map[string]string{}
	}
	old := p.cfg.GroupChannels[jid]
	if p.cfg.GroupRelayDirections == nil {
		p.cfg.GroupRelayDirections = map[string]string{}
	}
	oldDirection, hadDirection := p.cfg.GroupRelayDirections[jid]
	if channel == "" {
		delete(p.cfg.GroupChannels, jid)
		delete(p.cfg.GroupRelayDirections, jid)
	} else {
		p.cfg.GroupChannels[jid] = channel
	}
	if err := p.saveConfigLocked(); err != nil {
		if old == "" {
			delete(p.cfg.GroupChannels, jid)
		} else {
			p.cfg.GroupChannels[jid] = old
		}
		if hadDirection {
			p.cfg.GroupRelayDirections[jid] = oldDirection
		} else {
			delete(p.cfg.GroupRelayDirections, jid)
		}
		return err
	}
	p.cfgMutex.Unlock()
	p.purgeQueuedRelay()
	go p.reconcilePuppets()
	p.cfgMutex.Lock()
	return nil
}

// SetPuppetChannel turns puppets on/off for one IRC channel
// (panel toggle). The global allowlist still applies.
func (p *Plugin) SetPuppetChannel(channel string, enabled bool) error {
	channel = strings.ToLower(strings.TrimSpace(channel))
	if !strings.HasPrefix(channel, "#") && !strings.HasPrefix(channel, "&") {
		return fmt.Errorf("érvénytelen csatorna")
	}
	p.cfgMutex.Lock()
	defer p.cfgMutex.Unlock()
	if p.cfg.Puppets.Channels == nil {
		p.cfg.Puppets.Channels = map[string]bool{}
	}
	old := p.cfg.Puppets.Channels[channel]
	p.cfg.Puppets.Channels[channel] = enabled
	if err := p.saveConfigLocked(); err != nil {
		p.cfg.Puppets.Channels[channel] = old
		return err
	}
	p.cfgMutex.Unlock()
	if !enabled {
		// Remove this room from every puppet right away.
		for _, st := range p.puppetStates() {
			if strings.EqualFold(st.Channel, channel) {
				p.puppetStop(st.Nick, channel)
			}
		}
	}
	go p.reconcilePuppets()
	p.cfgMutex.Lock()
	return nil
}

// PuppetAutoEnabled reports the auto-connect+persistent switch.
func (p *Plugin) PuppetAutoEnabled() bool {
	return p.cfg.Puppets.autoConnect() && p.cfg.Puppets.persistent()
}

// SetPuppetAuto switches auto-connect+persistent puppets on/off
// (panel toggle, owner only). On: every known VIP+ puppet connects
// now and stays. Off: auto puppets stop; message-triggered puppets
// with idle timeout remain available per room.
func (p *Plugin) SetPuppetAuto(enabled bool) error {
	p.cfgMutex.Lock()
	oldAuto, oldPersistent := p.cfg.Puppets.AutoConnect, p.cfg.Puppets.Persistent
	p.cfg.Puppets.AutoConnect = &enabled
	p.cfg.Puppets.Persistent = &enabled
	if err := p.saveConfigLocked(); err != nil {
		p.cfg.Puppets.AutoConnect, p.cfg.Puppets.Persistent = oldAuto, oldPersistent
		p.cfgMutex.Unlock()
		return err
	}
	p.cfgMutex.Unlock()
	go p.reconcilePuppets()
	return nil
}

// PuppetStates exposes puppet status for the owner panel.
func (p *Plugin) PuppetStates() []PuppetState { return p.puppetStates() }

// SetGroupRelayDirection sets the relay direction for one mapped
// WhatsApp group <-> IRC room pair (panel selector, owner only).
// both | whatsapp_to_irc | irc_to_whatsapp | none. Takes effect
// immediately: queued relay items against the new direction are
// dropped and puppets reconcile (WhatsApp->IRC off parts them).
func (p *Plugin) SetGroupRelayDirection(jid, direction string) error {
	jid = strings.TrimSpace(jid)
	if !strings.HasSuffix(jid, "@g.us") {
		return fmt.Errorf("érvénytelen csoport")
	}
	normalized, ok := normalizeRelayDirection(direction)
	if !ok || strings.TrimSpace(direction) == "" {
		return fmt.Errorf("érvénytelen relay irány")
	}
	p.cfgMutex.Lock()
	if _, mapped := p.cfg.GroupChannels[jid]; !mapped {
		p.cfgMutex.Unlock()
		return fmt.Errorf("a csoport nincs IRC szobára leképezve")
	}
	if p.cfg.GroupRelayDirections == nil {
		p.cfg.GroupRelayDirections = map[string]string{}
	}
	old, hadOld := p.cfg.GroupRelayDirections[jid]
	p.cfg.GroupRelayDirections[jid] = normalized
	if err := p.saveConfigLocked(); err != nil {
		if hadOld {
			p.cfg.GroupRelayDirections[jid] = old
		} else {
			delete(p.cfg.GroupRelayDirections, jid)
		}
		p.cfgMutex.Unlock()
		return err
	}
	p.cfgMutex.Unlock()
	p.purgeQueuedRelay()
	go p.reconcilePuppets()
	return nil
}
