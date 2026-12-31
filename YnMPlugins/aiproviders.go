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

// AI provider commands: !Muse !Claude !Deepseek !Gpt !Gemini
// OWNER ONLY. Each installer configures their OWN API keys in the
// panel (AI providerek, owner only); keys live in the private
// YnMConfig/ai-providers.yaml (0600, gitignored), never in the repo.
// Answers are public: same WhatsApp group / IRC channel where the
// command arrived, private chat stays private (YnM/reply_mode.go).

import (
	"fmt"
	"strings"

	"git.ynm.hu/markus/YnM-Go/YnMAdmin"
	"git.ynm.hu/markus/YnM-Go/YnMIrC"
	"git.ynm.hu/markus/YnM-Go/YnMModuls/aiproviders"
)

type AIProvidersPlugin struct {
	bot   *YnMIrC.Client
	admin *owner.YnmAdminPlugin
}

func NewAIProvidersPlugin(bot *YnMIrC.Client, adminPlugin *owner.YnmAdminPlugin) *AIProvidersPlugin {
	return &AIProvidersPlugin{bot: bot, admin: adminPlugin}
}

func (p *AIProvidersPlugin) isOwner(msg YnMIrC.Message) bool {
	if hasLevel(p.admin, msg, 4) {
		return true
	}
	// WhatsApp/slave: transport-resolved account with owner role.
	if p.admin != nil && p.admin.Db != nil && strings.TrimSpace(msg.Account) != "" {
		if info, err := p.admin.Db.GetUserInfoByNick(msg.Account); err == nil && info != nil {
			if role, err := p.admin.Db.GetUserRoleInChannel(info.Nick, info.Hostmask, ""); err == nil &&
				strings.EqualFold(strings.TrimSpace(role), "owner") {
				return true
			}
		}
	}
	return false
}

func (p *AIProvidersPlugin) HandleMessage(msg YnMIrC.Message) string {
	text := strings.TrimSpace(msg.Text)
	fields := strings.Fields(text)
	if len(fields) == 0 {
		return ""
	}
	cmd := strings.ToLower(strings.TrimLeft(fields[0], "!.-"))
	if !aiproviders.IsCommand(cmd) {
		return ""
	}
	// Only react to a real command prefix, not plain chat words.
	if !strings.HasPrefix(fields[0], "!") && !strings.HasPrefix(fields[0], ".") && !strings.HasPrefix(fields[0], "-") {
		return ""
	}
	if !p.isOwner(msg) {
		return "⛔ Az AI parancsok (!Muse !Claude !Deepseek !Gpt !Gemini) csak owner joggal használhatók."
	}
	if len(fields) < 2 {
		return fmt.Sprintf("Használat: !%s <kérdés> — saját API kulcs: panel → AI providerek (owner).",
			strings.ToUpper(cmd[:1])+cmd[1:])
	}
	prompt := strings.TrimSpace(strings.TrimPrefix(text, fields[0]))
	answer, err := aiproviders.Ask(cmd, prompt)
	if err != nil {
		return fmt.Sprintf("🔴 %v", err)
	}
	label := cmd
	for _, d := range aiproviders.Definitions {
		if d.ID == cmd {
			label = d.Label
		}
	}
	return fmt.Sprintf("🤖 %s: %s", label, truncateRunes(answer, 1000))
}

func (p *AIProvidersPlugin) OnTick() []YnMIrC.Message { return nil }
