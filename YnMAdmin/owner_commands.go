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
	"sort"
	"strings"
	"time"
	"log"
	_ "github.com/mattn/go-sqlite3"
//	"git.ynm.hu/markus/YnM-Go/YnMConfig"
//	"git.ynm.hu/markus/YnM-Go/YnMIrC"
	"git.ynm.hu/markus/YnM-Go/YnMLang"
//	"git.ynm.hu/markus/YnM-Go/YnMDb"
	"git.ynm.hu/markus/YnM-Go/YnMModule"
	"git.ynm.hu/markus/YnM-Go/YnMDb"
	"git.ynm.hu/markus/YnM-Go/YnMModuls/whatsapp"
)


// whatsappPhoneSuffix returns the " | WhatsApp: +<number>" info
// field for targetNick from the private phone->account identity
// mapping. The number is shown only to the owner (IRC or WhatsApp),
// and only if a mapping exists. For admin/mod/vip/user requesters
// the field is omitted entirely. The info reply itself is private,
// so the number never appears in a channel or WhatsApp group.
func (p *YnmAdminPlugin) whatsappPhoneSuffix(source, requesterRole, targetNick string) string {
	_ = source
	if !strings.EqualFold(strings.TrimSpace(requesterRole), "owner") {
		return ""
	}
	path := ""
	if p.Cfg != nil {
		path = p.Cfg.WhatsAppConfigPath
	}
	phone, ok := whatsapp.LookupPhoneForNick(path, targetNick)
	if !ok || phone == "" {
		return ""
	}
	if !strings.HasPrefix(phone, "+") {
		phone = "+" + phone
	}
	return " | WhatsApp: " + phone
}

// mappedGroupName resolves an IRC channel to its real WhatsApp
// group name (whatsapp.MappedGroupName); a var so tests can stub it.
var mappedGroupName = whatsapp.MappedGroupName

// channelDisplayName is the name shown for a channel in info: on
// WhatsApp requests a mapped channel shows the real WhatsApp group
// name, never the IRC room name (e.g. not #Csalad); if the group
// name lookup fails, a generic label is used instead.
func channelDisplayName(source, channel string) string {
	if strings.EqualFold(source, "whatsapp") {
		if name, mapped := mappedGroupName(channel); mapped {
			if name != "" {
				return name
			}
			return "WhatsApp csoport"
		}
	}
	return channel
}

// formatInfoDisplay builds the !ynm info line with source-dependent
// fields: on WhatsApp requests the IRC host and console channel are
// hidden and mapped channels show the real WhatsApp group name; the
// WhatsApp phone number appears only for owner requests, on either
// source, in the private info reply (see whatsappPhoneSuffix).
func (p *YnmAdminPlugin) formatInfoDisplay(source, requesterRole string, info *YnMDb.UserInfo, passDisplay string, channelsRoles map[string]string) string {
	isWhatsApp := strings.EqualFold(source, "whatsapp")
	channels := make([]string, 0, len(channelsRoles))
	for ch := range channelsRoles {
		channels = append(channels, ch)
	}
	sort.Strings(channels)
	entries := make([]string, 0, len(channels))
	for _, ch := range channels {
		entries = append(entries, fmt.Sprintf("%s: %s", channelDisplayName(source, ch), channelsRoles[ch]))
	}
	channelsStr := strings.Join(entries, " | ")
	if channelsStr == "" {
		channelsStr = "<none>"
	} else {
		channelsStr += " |"
	}
	channelsLabel := "Channels"
	if isWhatsApp {
		channelsLabel = "Groups"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Nick: %s | ", info.Nick)
	if !isWhatsApp {
		fmt.Fprintf(&b, "Host: %s | ", info.Hostmask)
	}
	fmt.Fprintf(&b, "Added by: %s | Lang: %s | MyChar: %s | Welcome: %s | Pass: %s | Role: %s | Email: %s | Created: %s | %s: %s",
		info.AddedBy,
		info.Lang,
		nullToStr(info.MyChar),
		nullToStr(info.Welcome),
		passDisplay,
		info.Role,
		nullToStr(info.Email),
		info.CreatedAt.Format("2006-01-02 15:04:05"),
		channelsLabel,
		channelsStr,
	)
	if !isWhatsApp {
		consoleChannel := ""
		if p.Cfg != nil {
			consoleChannel = p.Cfg.ConsoleChannel
		}
		fmt.Fprintf(&b, " Console Channel: %s", consoleChannel)
	}
	b.WriteString(p.whatsappPhoneSuffix(source, requesterRole, info.Nick))
	return b.String()
}

func (p *YnmAdminPlugin) handleSetCommand(fullHostmask, field, value string) string {
    hostmask := YnMModule.SimplifyHostmask(fullHostmask)
    effectiveUser, _ := p.GetEffectiveUser(fullHostmask)
    _ = effectiveUser 
 
    info, err := p.Db.GetUserInfoByHost(fullHostmask)
    if err != nil || info == nil {
        return p.GetMessage(fullHostmask, YnMLang.MsgNotRegistered)
    }
    
    if !p.HasAccessWithSession(fullHostmask, "adduser") {
        return p.GetMessage(fullHostmask, YnMLang.MsgNoPermission)
    }

	switch field {
	case "char":
		if len(value) != 1 {
			return p.GetMessage(fullHostmask, YnMLang.MsgCharOneCharOnly)
		}

		err := p.Db.UpdateMyCharByHost(hostmask, value)
		if err != nil {
			return p.GetMessage(fullHostmask, YnMLang.MsgUpdateError, "char", err.Error())
		}
		return p.GetMessage(fullHostmask, YnMLang.MsgCharUpdated, value)

	case "welcome":
		err = p.Db.UpdateUserFieldByHost(hostmask, "welcome", value)
		if err != nil {
			return p.GetMessage(fullHostmask, YnMLang.MsgUpdateError, "welcome", err.Error())
		}
		return p.GetMessage(fullHostmask, YnMLang.MsgWelcomeUpdated, value)

	case "pass":
		err = p.Db.UpdateUserFieldByHost(hostmask, "pass", value)
		if err != nil {
			return p.GetMessage(fullHostmask, YnMLang.MsgUpdateError, "pass", err.Error())
		}
		return p.GetMessage(fullHostmask, YnMLang.MsgPassUpdated, value)

	case "lang":
		allowedLangs := map[string]bool{"En": true, "Ro": true, "Hu": true, "Ru": true, "De": true}
		if !allowedLangs[value] {
			return p.GetMessage(fullHostmask, YnMLang.MsgInvalidLanguage)
		}
		err = p.Db.UpdateUserFieldByHost(hostmask, "lang", value)
		if err != nil {
			return p.GetMessage(fullHostmask, YnMLang.MsgUpdateError, "lang", err.Error())
		}
		return p.GetMessage(fullHostmask, YnMLang.MsgLangUpdated, value)

	default:
		return p.GetMessage(fullHostmask, YnMLang.MsgUnknownField)
	}
}

func (p *YnmAdminPlugin) handleInfoCommand(source, fullHostmask string, args ...string) string {
    // Hostmask alapú session kezelés
    effectiveUser, effectiveHost := p.GetEffectiveUser(fullHostmask)
    
    var infoNick string
    if len(args) > 0 {
        infoNick = args[0]
    } else {
        infoNick = effectiveUser // Use effective user for self-info
    }

    // Lekérdező info - TÉNYLEGES hostmask használata
    requesterInfo, err := p.Db.GetUserInfoByHost(effectiveHost)
    if err != nil || requesterInfo == nil {
        return "" // return p.GetMessage(fullHostmask, YnMLang.MsgNoInfo)
    }
	// Ha másik nicket adtak meg
	if len(args) > 0 && args[0] != "" {
		targetInfo, err := p.Db.GetUserInfoByNick(infoNick)
		if err != nil || targetInfo == nil {
			return p.GetMessage(fullHostmask, "Ez a felhasználó nem szerepel az adatbázisban")
		}

		if requesterInfo.Role != "vip" && requesterInfo.Role != "mod" && requesterInfo.Role != "admin" && requesterInfo.Role != "owner" {
			return p.GetMessage(fullHostmask, "Csak VIP vagy magasabb szint kérhet le más felhasználói adatot")
		}

		passDisplay := p.GetMessage(fullHostmask, YnMLang.MsgPasswordNotSet)
		if targetInfo.Pass != nil && *targetInfo.Pass != "" {
			passDisplay = p.GetMessage(fullHostmask, YnMLang.MsgPasswordSet)
		}

		channelsRoles, _ := p.Db.GetUserChannelsRoles(targetInfo.Hostmask)

		email, err := p.Db.GetUserMail(targetInfo.Nick)
		if err == nil && email != "" {
			targetInfo.Email = &email  // & operátorral pointert adunk
		} else {
			targetInfo.Email = nil      // ha nincs e-mail, akkor nil
		}
		return p.formatInfoDisplay(source, requesterInfo.Role, targetInfo, passDisplay, channelsRoles)
	}

	// Saját info (using effective user)
	effectiveInfo, err := p.Db.GetUserInfoByNick(effectiveUser)
	if err != nil || effectiveInfo == nil {
		// Fallback to requester info if effective user not found
		effectiveInfo = requesterInfo
	}

	passDisplay := p.GetMessage(fullHostmask, YnMLang.MsgPasswordNotSet)
	if effectiveInfo.Pass != nil && *effectiveInfo.Pass != "" {
		passDisplay = p.GetMessage(fullHostmask, YnMLang.MsgPasswordSet)
	}

	// Saját csatorna-rangok
	channelsRoles, _ := p.Db.GetUserChannelsRoles(effectiveInfo.Hostmask)

	email, err := p.Db.GetUserMail(effectiveInfo.Nick)
	if err == nil && email != "" {
		effectiveInfo.Email = &email
	} else {
		effectiveInfo.Email = nil
	}


	return p.formatInfoDisplay(source, requesterInfo.Role, effectiveInfo, passDisplay, channelsRoles)
}

func (p *YnmAdminPlugin) handleYnmCommand(fullHostmask string, message string) string {
	trimmedMessage := strings.TrimSpace(message)
	parts := strings.Fields(trimmedMessage)
	if len(parts) != 1 {
		return ""
	}
	if !strings.HasSuffix(parts[0], "ynm") {
		return ""
	}

	nick := strings.Split(fullHostmask, "!")[0]
	hostmask := YnMModule.SimplifyHostmask(fullHostmask)

	// Is user already owner?
	if p.Db.HasRoleByHost(hostmask, "owner") {
		return ""
	}

	// Is there already an owner?
	if p.Db.HasAnyowner() {
		return ""
	}

	// Register as owner (admin_users table)
	if err := p.Db.AddUserWithRole(nick, hostmask, "owner", p.Cfg, "YnM-Go", "YnM-Go"); err != nil {
		return p.GetMessage(nick, YnMLang.MsgRegisterError)
	}

	// Add owner to channels table if empty
	channel := strings.ToLower(p.Cfg.ConsoleChannel)
	if err := p.Db.AssignownerIfMissing(channel, nick, hostmask); err != nil {
		log.Printf("⚠️ Failed to set channel owner for %s: %v", channel, err)
	}
	
	// Feloldjuk a zárolást, mert már van owner
	key := p.Cfg.ConsoleKey
	p.Bot.SendRaw(fmt.Sprintf("MODE %s -k %s", channel, key))
	p.Bot.SendRaw(fmt.Sprintf("MODE %s +o %s", channel, nick))
	p.Bot.SendRaw(fmt.Sprintf("TOPIC %s :Welcome my New owner %s.", channel, nick))

	return p.GetMessage(nick, YnMLang.MsgNewowner, nick, time.Now().Format("2006-01-02 15:04:05"))
}
