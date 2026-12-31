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

package owner

import (
	"fmt"
	"git.ynm.hu/markus/YnM-Go/YnMIrC"
	"git.ynm.hu/markus/YnM-Go/YnMLang"
	"git.ynm.hu/markus/YnM-Go/YnMModule"
	"log"
	"strings"
	"time"
)

const (
	MAX_MODES_PER_COMMAND = 6
	MODE_DELAY            = 100 * time.Millisecond
	QUEUE_RETRY_DELAY     = 500 * time.Millisecond
)

// Role hierarchy levels
const (
	ROLE_owner = 5
	ROLE_ADMIN = 4
	ROLE_MOD   = 3
	ROLE_VIP   = 2
	ROLE_USER  = 1
	ROLE_NONE  = 0
)

type UserModeConfig struct {
	Op     bool
	Voice  bool
	HalfOp bool
}

type UserModeInfo struct {
	Nick       string
	Hostmask   string
	ModeConfig UserModeConfig
}

func (p *YnmAdminPlugin) getAutoModesFromDB(nick, hostmask, channel string) (bool, bool, bool) {
	simpleHost := YnMModule.SimplifyHostmask(hostmask)

	var autoOp, autoVoice, autoHalfop bool
	query := `SELECT auto_op, auto_voice, auto_halfop 
              FROM channel_users 
              WHERE hostmask = ? AND LOWER(channel) = LOWER(?) 
              LIMIT 1`

	err := p.Db.QueryRow(query, simpleHost, channel).Scan(&autoOp, &autoVoice, &autoHalfop)

	if err != nil {
		return false, false, false
	}

	return autoOp, autoVoice, autoHalfop
}

func (p *YnmAdminPlugin) getCombinedModeConfig(globalRole, localRole string,
	autoOp, autoVoice, autoHalfop bool) UserModeConfig {
	return UserModeConfig{
		Op:     autoOp,
		HalfOp: autoHalfop,
		Voice:  autoVoice,
	}
}

// autoVoiceRoleLevel: distinct automode/grant hierarchy (Markus,
// 2026-12-31): vip 1 < mod 2 < operator 3 < admin 4 < owner 5.
// "user"/unknown = 0 (no rank). Granting follows the same ladder:
// admin -> operator/mod/vip, operator -> mod/vip, mod -> vip,
// vip -> nobody else.
func autoVoiceRoleLevel(role string) int {
	switch strings.ToLower(strings.TrimSpace(role)) {
	case "owner":
		return 5
	case "admin":
		return 4
	case "operator":
		return 3
	case "mod":
		return 2
	case "vip":
		return 1
	default:
		return 0
	}
}

// decideAutoVoice a VIP autovoice tiszta döntési logikája (Márkus, 2026-12-30):
//   - +v jár, ha az effektív szint VIP+ (level >= 1, global/server/channel
//     scope közül a legmagasabb), vagy explicit channel_users auto_voice van;
//   - a csatorna default auto_voice önmagában jog nélkülinek SOHA nem ad +v-t;
//   - -v jár, ha nincs +v jog, de a usernek még van v módja és a bot op.
func decideAutoVoice(level int, explicitAutoVoice, channelDefaultVoice, hasVoice, botOp bool) (grant, revoke bool) {
	_ = channelDefaultVoice // default voice csak VIP+ esetén érvényesülne, azt a level már fedi
	grant = explicitAutoVoice || level >= 1
	revoke = !grant && hasVoice && botOp
	return grant, revoke
}

func automodeRank(mode string) int {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "+v", "v":
		return 1
	case "+h", "h":
		return 2
	case "+o", "o":
		return 3
	default:
		return 0
	}
}

// roleDefaultAutomode: automatic on join, no separate setting needed.
// VIP +v, mod +h, operator +o, admin/owner +v by default (they may
// set anything for themselves, up to +o).
func roleDefaultAutomode(role string) string {
	switch strings.ToLower(strings.TrimSpace(role)) {
	case "vip", "admin", "owner":
		return "+v"
	case "mod":
		return "+h"
	case "operator":
		return "+o"
	default:
		return "off"
	}
}

// roleMaxAutomode: highest mode a rank may ever hold via automode.
func roleMaxAutomode(role string) string {
	switch strings.ToLower(strings.TrimSpace(role)) {
	case "vip":
		return "+v"
	case "mod":
		return "+h"
	case "operator", "admin", "owner":
		return "+o"
	default:
		return "off"
	}
}

// decideAutomode: explicit setting wins (off included), otherwise role
// default applies automatically. Explicit/panel flags never exceed the
// mode belonging to the user's current role.
func decideAutomode(role, explicit string, panelOp, panelHalfop, panelVoice bool) string {
	maxMode := roleMaxAutomode(role)
	if maxMode == "off" {
		return "off"
	}
	if explicit != "" {
		if explicit == "off" || explicit == "on" {
			if explicit == "off" {
				return "off"
			}
			return roleDefaultAutomode(role)
		}
		if automodeRank(explicit) <= automodeRank(maxMode) {
			return explicit
		}
		return maxMode
	}
	// Legacy panel flags may lower the automatic mode, never raise it.
	if panelOp && automodeRank(maxMode) >= 3 {
		return "+o"
	}
	if panelHalfop && automodeRank(maxMode) >= 2 {
		return "+h"
	}
	if panelVoice {
		return "+v"
	}
	return roleDefaultAutomode(role)
}

func canSetAutomode(actorLevel, targetLevel int, self bool, mode string) bool {
	// Owner: hierarchy does not apply (Markus, 2026-12-31) — any
	// target, any mode, on/off.
	if actorLevel >= 5 {
		return mode == "off" || mode == "on" || automodeRank(mode) > 0
	}
	if actorLevel < 1 {
		return false
	}
	if !self && actorLevel <= targetLevel {
		return false // only self or a higher rank may change it
	}
	if mode == "off" || mode == "on" {
		return true
	}
	// Mode cap is the target rank's maximum; the strict hierarchy
	// above already limits who may set whom (admin sets operator +o,
	// operator sets mod +h, mod sets vip +v, vip sets nobody else;
	// admin/owner may set +o for themselves).
	targetMax := map[int]int{1: 1, 2: 2, 3: 3, 4: 3, 5: 3}[targetLevel]
	return automodeRank(mode) > 0 && automodeRank(mode) <= targetMax
}

func (p *YnmAdminPlugin) automodeServer() string {
	if p.Cfg == nil {
		return ""
	}
	if p.Cfg.TLSServerName != "" {
		return strings.ToLower(p.Cfg.TLSServerName)
	}
	return strings.ToLower(p.Cfg.Server)
}

// automodeGrantMissing: automode only grants a missing mode. An
// existing higher mode (@ over +v, % over +v) already covers the
// desired one and is never removed (Markus, 2026-12-31).
func automodeGrantMissing(current, desired string) bool {
	desiredRank := automodeRank(desired)
	if desiredRank == 0 {
		return false
	}
	for _, m := range []string{"o", "h", "v"} {
		if strings.Contains(current, m) && automodeRank("+"+m) >= desiredRank {
			return false
		}
	}
	return true
}

func (p *YnmAdminPlugin) AutoApplyUserModes(nick, hostmask, channel string) {
	if p.Db == nil || p.Bot == nil {
		return
	}
	if YnMIrC.IsPuppetSender(nick+"!"+hostmask) || YnMIrC.IsPuppetSender(hostmask) {
		return
	}
	uOp, uVoice, uHalfop := p.getAutoModesFromDB(nick, hostmask, channel)
	role := YnMModule.GetUserRoleWithFallbackDB(p.Db, nick, hostmask, channel)
	explicit := ""
	ownerSet := false
	if setting, err := p.Db.GetAutomodeSetting(p.automodeServer(), channel, nick); err == nil && setting != nil {
		// Host-bound when stored, so a nick impersonator gets nothing.
		if setting.Hostmask == "" || strings.EqualFold(YnMModule.SimplifyHostmask(setting.Hostmask), YnMModule.SimplifyHostmask(hostmask)) {
			explicit = setting.Mode
			if info, err := p.Db.GetUserInfoByNick(setting.UpdatedBy); err == nil && info != nil && strings.EqualFold(info.Role, "owner") {
				ownerSet = true
			}
		}
	}
	desired := decideAutomode(role, explicit, uOp, uHalfop, uVoice)
	if ownerSet && explicit != "" && explicit != "on" {
		// Owner-set automode is not capped by the target's rank.
		desired = explicit
	}
	current := p.Bot.GetUserModes(channel, nick)
	botModes := p.Bot.GetUserModes(channel, p.Bot.GetNick())
	botOp := strings.ContainsAny(botModes, "oqa")
	if !strings.ContainsAny(botModes, "oqah") {
		return // no op/halfop: MODE would only fail; rescan runs on op gain
	}
	if automodeRank(desired) >= 3 && !botOp {
		return // halfop cannot grant +o; full rescan runs on op gain
	}
	// Automode only ever grants a missing +v/+h/+o (Markus,
	// 2026-12-31): an existing @/%/+ is never removed from anyone,
	// whatever their automode entitlement. If they hold @ with no
	// automode right, it stays.
	if !automodeGrantMissing(current, desired) {
		return
	}
	time.Sleep(MODE_DELAY)
	_ = p.safeSendRaw(fmt.Sprintf("MODE %s %s %s", channel, desired, nick))
	log.Printf("[AUTOMODE] %s %s %s (role=%q explicit=%q)", desired, channel, nick, role, explicit)
}

func automodeText(lang, key string) string {
	texts := map[string]map[string]string{
		"Hu": {"usage": "Használat: !automode [#csatorna] [nick] +o|+h|+v|on|off | !automode list", "list": "Automode lista %s: %s", "empty": "nincs külön beállítás, jog után automatikus", "target": "❌ Nincs ilyen joggal rendelkező felhasználó: %s"},
		"Ro": {"usage": "Utilizare: !automode [#canal] [nick] +o|+h|+v|on|off | !automode list", "list": "Lista automode %s: %s", "empty": "fără setare separată, automat după rang", "target": "❌ Utilizator cu rang inexistent: %s"},
		"Ru": {"usage": "Использование: !automode [#канал] [ник] +o|+h|+v|on|off | !automode list", "list": "Список автомоде %s: %s", "empty": "нет отдельной настройки, автоматически по рангу", "target": "❌ Нет пользователя с таким рангом: %s"},
		"En": {"usage": "Usage: !automode [#channel] [nick] +o|+h|+v|on|off | !automode list", "list": "Automode list %s: %s", "empty": "no separate setting, automatic by rank", "target": "❌ No ranked user found: %s"},
	}
	if m, ok := texts[lang]; ok {
		return m[key]
	}
	return texts["En"][key]
}

// HandleAutomodeCommand: !automode [#channel] [nick] +o|+h|+v|on|off,
// !automode list. Default is automatic by rank; self or higher rank
// can switch it off and back on.
func (p *YnmAdminPlugin) HandleAutomodeCommand(nick, hostmask, channel string, args []string) string {
	lang := p.getUserLanguage(hostmask)
	targetChannel := channel
	rest := []string{}
	for _, a := range args {
		if strings.HasPrefix(a, "#") && targetChannel == "" {
			targetChannel = a
		} else if strings.HasPrefix(a, "#") && !strings.HasPrefix(channel, "#") {
			targetChannel = a
		} else {
			rest = append(rest, a)
		}
	}
	if !strings.HasPrefix(targetChannel, "#") {
		return p.GetMessage(hostmask, YnMLang.MsgAutomodeChannelOnly)
	}
	actorRole := YnMModule.GetUserRoleWithFallbackDB(p.Db, nick, hostmask, targetChannel)
	actorLevel := autoVoiceRoleLevel(actorRole)
	if len(rest) == 1 && strings.EqualFold(rest[0], "list") {
		if actorLevel < 2 {
			return p.GetMessage(hostmask, YnMLang.MsgAutomodeInsufficientPerm, actorRole)
		}
		settings, err := p.Db.ListAutomodeSettings(p.automodeServer(), targetChannel)
		if err != nil {
			return p.GetMessage(hostmask, YnMLang.MsgAutomodeUpdateError, err.Error())
		}
		parts := []string{}
		for _, s := range settings {
			parts = append(parts, s.Nick+"="+s.Mode)
		}
		if len(parts) == 0 {
			parts = append(parts, automodeText(lang, "empty"))
		}
		return fmt.Sprintf(automodeText(lang, "list"), targetChannel, strings.Join(parts, ", "))
	}
	if len(rest) == 0 || len(rest) > 2 {
		return automodeText(lang, "usage")
	}
	mode := strings.ToLower(rest[len(rest)-1])
	targetNick := nick
	if len(rest) == 2 {
		targetNick = rest[0]
	}
	if mode != "off" && mode != "on" && automodeRank(mode) == 0 {
		return p.GetMessage(hostmask, YnMLang.MsgInvalidAutomode)
	}
	self := strings.EqualFold(targetNick, nick)
	targetHost := hostmask
	targetRole := actorRole
	if !self {
		info, err := p.Db.GetUserInfoByNick(targetNick)
		if err != nil || info == nil {
			return fmt.Sprintf(automodeText(lang, "target"), targetNick)
		}
		targetHost = info.Hostmask
		targetRole = YnMModule.GetUserRoleWithFallbackDB(p.Db, targetNick, targetHost, targetChannel)
	}
	targetLevel := autoVoiceRoleLevel(targetRole)
	if (targetLevel < 1 && actorLevel < 5) || !canSetAutomode(actorLevel, targetLevel, self, mode) {
		return p.GetMessage(hostmask, YnMLang.MsgAutomodeInsufficientPerm, actorRole)
	}
	// Cap to the target rank's own mode as well (owner exempt).
	if actorLevel < 5 && automodeRank(mode) > automodeRank(roleMaxAutomode(targetRole)) {
		return p.GetMessage(hostmask, YnMLang.MsgAutomodeInsufficientPerm, actorRole)
	}
	actorAccount := nick
	if info, err := p.Db.GetUserInfoByHost(YnMModule.SimplifyHostmask(hostmask)); err == nil && info != nil {
		actorAccount = info.Nick
	}
	var err error
	if mode == "on" {
		err = p.Db.DeleteAutomodeSetting(p.automodeServer(), targetChannel, targetNick)
	} else {
		err = p.Db.SetAutomodeSetting(p.automodeServer(), targetChannel, targetNick, YnMModule.SimplifyHostmask(targetHost), mode, actorAccount)
	}
	if err != nil {
		return p.GetMessage(hostmask, YnMLang.MsgAutomodeUpdateError, err.Error())
	}
	// Apply immediately if the target is present in the room.
	for _, user := range p.Bot.GetChannelUsers(targetChannel) {
		if strings.EqualFold(user, targetNick) {
			go p.AutoApplyUserModes(targetNick, targetHost, targetChannel)
			break
		}
	}
	if mode == "off" {
		return p.GetMessage(hostmask, YnMLang.MsgAutomodeDisabled, targetChannel+" "+targetNick)
	}
	if mode == "on" {
		mode = roleDefaultAutomode(targetRole)
	}
	return p.GetMessage(hostmask, YnMLang.MsgAutomodeUpdated, mode, targetChannel+" "+targetNick)
}

// AutoApplyUserModesEverywhere minden olyan csatornára lefuttatja az
// autovoice ellenőrzést, ahol a user jelen van. Azonosítás (login) vagy
// jogadás/jogelvétel után hívandó; belépéskor a JOIN/WHO útvonal fut.
func (p *YnmAdminPlugin) AutoApplyUserModesEverywhere(nick, hostmask string) {
	if p.Bot == nil {
		return
	}
	for _, channel := range p.Bot.GetChannels() {
		for _, user := range p.Bot.GetChannelUsers(channel) {
			if strings.EqualFold(user, nick) {
				p.AutoApplyUserModes(nick, hostmask, channel)
				break
			}
		}
	}
}

func (p *YnmAdminPlugin) ApplyModesToChannel(channel string) {
	log.Printf("[INFO] Jogok alkalmazása mindenkire: %s", channel)
	p.Bot.SendRaw(fmt.Sprintf("WHO %s", channel))

}

// getUserModeInfo retrieves mode information for a user based on global and local roles
func (p *YnmAdminPlugin) getUserModeInfo(nick, channel string) *UserModeInfo {
	userInfo, err := p.Db.GetUserInfoByNick(nick)
	if err != nil || userInfo == nil {
		// Fallback: Try direct database lookup
		return p.checkUserByDirectDatabaseLookup(nick, channel)
	}

	hostmask := userInfo.Hostmask
	return p.checkUserByKnownPatternsForModeInfo(nick, hostmask, channel)
}

func (p *YnmAdminPlugin) checkUserByDirectDatabaseLookup(nick, channel string) *UserModeInfo {
	// Common patterns based on nick
	commonPatterns := []string{
		fmt.Sprintf("*!*@%s", strings.ToLower(nick)),
		fmt.Sprintf("*@%s", strings.ToLower(nick)),
	}

	for _, pattern := range commonPatterns {
		// Get global role
		globalRole := ""
		userInfo, err := p.Db.GetUserInfoByHost(pattern)
		if err == nil && userInfo != nil {
			globalRole = userInfo.Role // ← userInfo pointer, .Role string
		}

		// Get local role
		localRole := ""
		channelUserInfo, err := p.Db.GetUserChannelRole(pattern, channel)
		if err == nil && channelUserInfo != nil {
			localRole = channelUserInfo.Role // ← channelUserInfo pointer, .Role string
		}

		// Combine both roles
		modeConfig := p.getCombinedModeConfig(globalRole, localRole, false, false, false)

		if modeConfig.Op || modeConfig.HalfOp || modeConfig.Voice {
			return &UserModeInfo{
				Nick:       nick,
				Hostmask:   pattern,
				ModeConfig: modeConfig,
			}
		}
	}
	return nil
}
func (p *YnmAdminPlugin) getChannelDefaultModesFromDB(channel string) (bool, bool, bool) {
	var autoOp, autoVoice, autoHalfop bool

	err := p.Db.QueryRow(`
        SELECT auto_op, auto_voice, auto_halfop
        FROM channels
        WHERE LOWER(name) = LOWER(?)
        LIMIT 1
    `, channel).Scan(&autoOp, &autoVoice, &autoHalfop)

	if err != nil {
		return false, false, false
	}
	return autoOp, autoVoice, autoHalfop
}

func (p *YnmAdminPlugin) checkUserByKnownPatternsForModeInfo(nick, hostmask, channel string) *UserModeInfo {
	simpleHost := YnMModule.SimplifyHostmask(hostmask)
	if simpleHost == "" {
		return nil
	}

	// Extract domain from hostmask
	domain := extractDomain(hostmask)
	if domain == "" {
		return nil
	}

	// Domain-based patterns
	patterns := []string{
		fmt.Sprintf("*!*@%s", domain),
		fmt.Sprintf("*@%s", domain),
		fmt.Sprintf("~*@%s", domain),
		fmt.Sprintf("*!~*@%s", domain),
		fmt.Sprintf("~o@%s", domain),
		fmt.Sprintf("*!*@%s", strings.ToLower(domain)),
	}

	for _, hostmaskPattern := range patterns {
		// Get global role
		globalUserInfo, err := p.Db.GetUserInfoByHost(hostmaskPattern)
		if err != nil || globalUserInfo == nil {
			continue
		}

		// Get local role (channel-specific)
		localRole := ""
		localChannelInfo, err := p.Db.GetUserChannelRole(hostmaskPattern, channel)
		if err == nil && localChannelInfo != nil {
			localRole = localChannelInfo.Role
		}

		// Combine both roles (global + local)
		// JAVÍTVA: globalUserInfo.Role (nem globalRole)
		modeConfig := p.getCombinedModeConfig(globalUserInfo.Role, localRole, false, false, false)

		if modeConfig.Op || modeConfig.HalfOp || modeConfig.Voice {
			return &UserModeInfo{
				Nick:       nick,
				Hostmask:   hostmaskPattern,
				ModeConfig: modeConfig,
			}
		}
	}

	return nil
}

// extractDomain extracts domain part from hostmask
func extractDomain(hostmask string) string {
	parts := strings.Split(hostmask, "@")
	if len(parts) < 2 {
		return ""
	}
	return parts[len(parts)-1]
}

// applyUserModes applies modes to a user with batch optimization
func (p *YnmAdminPlugin) applyUserModes(nick, channel string, config UserModeConfig) {
	modes, args := p.buildModeArguments(nick, config)

	if modes != "" {
		cmd := fmt.Sprintf("MODE %s +%s %s", channel, modes, strings.Join(args, " "))
		if err := p.safeSendRaw(cmd); err != nil {
			p.applyModesIndividually(nick, channel, config)
		}
	}
}

// buildModeArguments constructs mode strings and arguments
func (p *YnmAdminPlugin) buildModeArguments(nick string, config UserModeConfig) (string, []string) {
	var modes strings.Builder
	var args []string

	if config.Op {
		modes.WriteString("o")
		args = append(args, nick)
	}
	if config.HalfOp {
		modes.WriteString("h")
		args = append(args, nick)
	}
	if config.Voice {
		modes.WriteString("v")
		args = append(args, nick)
	}

	return modes.String(), args
}

// applyModesIndividually applies modes one by one as fallback
func (p *YnmAdminPlugin) applyModesIndividually(nick, channel string, config UserModeConfig) {
	if config.Op {
		p.safeSendRaw(fmt.Sprintf("MODE %s +o %s", channel, nick))
		time.Sleep(MODE_DELAY * 2)
	}
	if config.HalfOp {
		p.safeSendRaw(fmt.Sprintf("MODE %s +h %s", channel, nick))
		time.Sleep(MODE_DELAY * 2)
	}
	if config.Voice {
		p.safeSendRaw(fmt.Sprintf("MODE %s +v %s", channel, nick))
		time.Sleep(MODE_DELAY * 2)
	}
}

// applyBatchModes applies modes to multiple users efficiently
func (p *YnmAdminPlugin) applyBatchModes(channel string, users []UserModeInfo) {
	opUsers, halfOpUsers, voiceUsers := p.groupUsersByMode(users)

	time.Sleep(MODE_DELAY * 2)

	p.sendBatchModes(channel, "o", opUsers)
	p.sendBatchModes(channel, "h", halfOpUsers)
	p.sendBatchModes(channel, "v", voiceUsers)
}

// groupUsersByMode categorizes users by their required modes
func (p *YnmAdminPlugin) groupUsersByMode(users []UserModeInfo) ([]string, []string, []string) {
	var opUsers, halfOpUsers, voiceUsers []string

	for _, user := range users {
		if user.ModeConfig.Op {
			opUsers = append(opUsers, user.Nick)
		}
		if user.ModeConfig.HalfOp {
			halfOpUsers = append(halfOpUsers, user.Nick)
		}
		if user.ModeConfig.Voice {
			voiceUsers = append(voiceUsers, user.Nick)
		}
	}

	return opUsers, halfOpUsers, voiceUsers
}

// sendBatchModes sends mode commands in batches
func (p *YnmAdminPlugin) sendBatchModes(channel, mode string, users []string) {
	if len(users) == 0 {
		return
	}

	for i := 0; i < len(users); i += MAX_MODES_PER_COMMAND {
		end := min(i+MAX_MODES_PER_COMMAND, len(users))
		batch := users[i:end]

		modeChanges := strings.Repeat(mode, len(batch))
		cmd := fmt.Sprintf("MODE %s +%s %s", channel, modeChanges, strings.Join(batch, " "))

		if err := p.safeSendRaw(cmd); err != nil {
			p.applyModesToBatchIndividually(channel, mode, batch)
		}

		if end < len(users) {
			delay := time.Duration(float64(MODE_DELAY) * 1.5 / float64(len(batch)))
			time.Sleep(delay)
		}
	}
}

// applyModesToBatchIndividually applies modes individually as fallback for a batch
func (p *YnmAdminPlugin) applyModesToBatchIndividually(channel, mode string, users []string) {
	for _, nick := range users {
		p.safeSendRaw(fmt.Sprintf("MODE %s +%s %s", channel, mode, nick))
		time.Sleep(MODE_DELAY)
	}
}

// safeSendRaw safely sends raw commands with retry logic
func (p *YnmAdminPlugin) safeSendRaw(cmd string) error {
	for {
		err := p.Bot.SendRaw(cmd)
		if err != nil && strings.Contains(err.Error(), "send queue full") {
			time.Sleep(QUEUE_RETRY_DELAY)
			continue
		}
		return err
	}
}

// min returns the minimum of two integers
func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// AutomodeRescanDelay: op visszakapás után ennyivel scanneljük újra
// a szobát és osztjuk ki a beállított automode jogokat (Márkus,
// 2026-12-31). A késleltetés alatt a ChanServ/NAMES/WHO állapot
// rendeződik; op elvesztésekor a scan elmarad.
// Var (nem const), hogy tesztben rövidíthető legyen.
var AutomodeRescanDelay = 60 * time.Second

// ScheduleAutomodeRescan dedupes per channel: repeated +o within the
// wait does not stack timers.
func (p *YnmAdminPlugin) ScheduleAutomodeRescan(channel string) {
	if p.Bot == nil || channel == "" {
		return
	}
	key := strings.ToLower(channel)
	p.rescanMu.Lock()
	if p.rescanTimers == nil {
		p.rescanTimers = make(map[string]*time.Timer)
	}
	if _, pending := p.rescanTimers[key]; pending {
		p.rescanMu.Unlock()
		return
	}
	p.rescanTimers[key] = time.AfterFunc(AutomodeRescanDelay, func() {
		p.rescanMu.Lock()
		delete(p.rescanTimers, key)
		p.rescanMu.Unlock()
		p.RescanChannelAutomodes(channel)
	})
	p.rescanMu.Unlock()
	log.Printf("[AUTOMODE] op megvan %s: szoba scan %s múlva", channel, AutomodeRescanDelay)
}

// RescanChannelAutomodes: WHO frissítés, majd minden bent lévő
// userre a beállított automode alkalmazása (ha még op a bot).
func (p *YnmAdminPlugin) RescanChannelAutomodes(channel string) {
	if p.Bot == nil || !p.Bot.IsOpInChannel(channel) {
		log.Printf("[AUTOMODE] scan kihagyva %s: nincs op", channel)
		return
	}
	_ = p.Bot.SendRaw("WHO " + channel)
	time.Sleep(3 * time.Second)
	if !p.Bot.IsOpInChannel(channel) {
		return
	}
	n := 0
	for _, user := range p.Bot.GetChannelUsers(channel) {
		if strings.EqualFold(user, p.Bot.GetNick()) {
			continue
		}
		p.AutoApplyUserModes(user, p.Bot.GetChannelUserHostmask(channel, user), channel)
		n++
	}
	log.Printf("[AUTOMODE] scan kész %s: %d user ellenőrizve", channel, n)
}
