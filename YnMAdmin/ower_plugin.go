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
	"strings"
//	"time"
//	"log"
	_ "github.com/mattn/go-sqlite3"
//	"git.ynm.hu/markus/YnM-Go/YnMConfig"
//	"git.ynm.hu/markus/YnM-Go/YnMIrC"
	"git.ynm.hu/markus/YnM-Go/YnMLang"
//	"git.ynm.hu/markus/YnM-Go/YnMDb"
	"git.ynm.hu/markus/YnM-Go/YnMModule"
)


// handlePluginCommand handles plugin activation/deactivation commands
func (p *YnmAdminPlugin) handlePluginCommand(sender string, parts []string, issuingChannel string) string {
    if len(parts) < 2 {
        return "Usage: !ynm +pluginname [#channel] OR !ynm -pluginname [#channel] OR !ynm plugins [#channel]"
    }

    command := parts[1]
    
    // Handle plugin listing
    if command == "plugins" {
        targetChannel := issuingChannel
        if len(parts) > 2 && strings.HasPrefix(parts[2], "#") {
            targetChannel = parts[2]
        }
        return p.handleListPluginsCommand(sender, targetChannel)
    }
    
    // Handle plugin activation/deactivation
    var operation string
    var pluginName string
    
    if strings.HasPrefix(command, "+") {
        operation = "activate"
        pluginName = command[1:]
    } else if strings.HasPrefix(command, "-") {
        operation = "deactivate"
        pluginName = command[1:]
    } else {
        return "Usage: !ynm +pluginname [#channel] OR !ynm -pluginname [#channel]"
    }
    
    if pluginName == "" {
       return ""// return "Plugin name cannot be empty"
    }
    
    // Determine target channel
    targetChannel := issuingChannel
    if len(parts) > 2 && strings.HasPrefix(parts[2], "#") {
        targetChannel = parts[2]
    }
    
    // Check if user has permission to manage plugins
    if !p.hasPluginManagePermission(sender, targetChannel) {
        return p.GetMessage(sender, YnMLang.MsgAccessDenied)
    }
    
    // Validate plugin exists
    if !p.isValidPlugin(pluginName) {
        return fmt.Sprintf("Unknown plugin: %s. Use '!ynm plugins' to see available plugins.", pluginName)
    }
    
    // Activate or deactivate plugin. Az új csatorna-aktiválási
    // tábla (enable_* kulcs) az irányadó a dispatch számára; a régi
    // plugin_states táblát szinkronban tartjuk.
    active := operation == "activate"
    key := canonicalPluginKey(pluginName)
    if err := p.Db.SetChannelPluginActive(key, targetChannel, active, sender); err != nil {
        return fmt.Sprintf("Error %s plugin %s: %v", operation+"ing", pluginName, err)
    }
    _ = p.Db.SetPluginState(pluginName, targetChannel, active)
    if readBack, ok, err := p.Db.ChannelPluginActive(key, targetChannel); err != nil || !ok || readBack != active {
        return fmt.Sprintf("Error verifying plugin %s state for %s", pluginName, targetChannel)
    }
    
    action := "activated"
    if !active {
        action = "deactivated"
    }
    
    return fmt.Sprintf("Plugin '%s' %s for channel %s", pluginName, action, targetChannel)
}

// handleListPluginsCommand lists plugins and their status for a channel
// This version sends multiple messages by calling the IRC client directly
func (p *YnmAdminPlugin) handleListPluginsCommand(sender string, channel string) string {
    // Get active plugins for the specific channel
    activePlugins, err := p.Db.GetActivePluginsForChannel(channel)
    if err != nil {
        return fmt.Sprintf("Error retrieving active plugins: %v", err)
    }
    
    // Create a map for quick lookup
    activeMap := make(map[string]bool)
    for _, plugin := range activePlugins {
        activeMap[plugin] = true
    }
    
    // List of available plugins (you can expand this based on your actual plugins)
    availablePlugins := []string{"ora", "media", "admin", "nameday", "xp", "weather", "seen", "sms"}
    
    var activeList, inactiveList []string
    for _, plugin := range availablePlugins {
        if activeMap[plugin] {
            activeList = append(activeList, plugin)
        } else {
            inactiveList = append(inactiveList, plugin)
        }
    }
    
    // Send the header message first
    if p.Bot != nil {
        p.Bot.SendMessage(channel, fmt.Sprintf("Plugin status for %s:", channel))
        
        // Send active plugins
        if len(activeList) > 0 {
            p.Bot.SendMessage(channel, fmt.Sprintf("Active: %s", strings.Join(activeList, ", ")))
        }
        
        // Send inactive plugins  
        if len(inactiveList) > 0 {
            p.Bot.SendMessage(channel, fmt.Sprintf("Inactive: %s", strings.Join(inactiveList, ", ")))
        }
        
        // Send usage message
        p.Bot.SendMessage(channel, "Use: !ynm +name to activate, !ynm -name to deactivate")
    }
    
    // Return empty string since we handled the messages directly
    return ""
}

// hasPluginManagePermission checks if user can manage plugins
func (p *YnmAdminPlugin) hasPluginManagePermission(sender string, channel string) bool {
    hostmask := YnMModule.SimplifyHostmask(sender)
    
    // Check if user is admin/owner
    userInfo, err := p.Db.GetUserInfoByHost(hostmask)
    if err == nil && userInfo != nil {
        if userInfo.Role == "admin" || userInfo.Role == "owner" {
            return true
        }
    }
    
    // Check if user has op/halfop in the channel
    channelUser, err := p.Db.GetUserChannelRole(hostmask, channel)
    if err == nil && channelUser != nil {
        if strings.Contains(channelUser.Role, "op") || channelUser.AutoOp {
            return true
        }
    }
    
    return false
}

// isValidPlugin checks if plugin name is valid
func (p *YnmAdminPlugin) isValidPlugin(pluginName string) bool {
    validPlugins := []string{
        "ora", "media", "admin", "nameday", "xp", "weather", 
        "seen", "sms", "status", "vicc", "tamagotchi", "monitor",
        "link", "forum", "hack", "webhook", "joke", "jellyfininfo",
        "git", "imdb", "xes0", "ssh", "nmap", "dns", "chatgpt", 
        "ip", "pinghost", "learn", "youtube", "debug", "ping",
        "webstatus", "huntorrent", "horoscope", "székelyhon",
    }
    
    for _, valid := range validPlugins {
        if pluginName == valid {
            return true
        }
    }
    // enable_* kulcs is elfogadott (panel formátum).
    return strings.HasPrefix(pluginName, "enable_")
}

// canonicalPluginKey maps legacy !ynm plugin names to enable_* keys.
func canonicalPluginKey(name string) string {
    name = strings.ToLower(strings.TrimSpace(name))
    if strings.HasPrefix(name, "enable_") {
        return name
    }
    legacy := map[string]string{
        "ora": "enable_ora", "media": "enable_jellyfin_info",
        "nameday": "enable_nevnap", "xp": "enable_xp",
        "weather": "enable_idojaras", "seen": "enable_seen",
        "sms": "enable_sms", "status": "enable_status",
        "vicc": "enable_vicc", "monitor": "enable_monitor",
        "git": "enable_git", "imdb": "enable_imdb",
        "ssh": "enable_ssh", "nmap": "enable_nmap",
        "dns": "enable_dns", "ip": "enable_ip",
        "pinghost": "enable_pinghost", "learn": "enable_learn",
        "ping": "enable_ping", "horoscope": "enable_horoszkop",
        "kapu": "enable_kapu", "help": "enable_help",
        "kapuplugin": "enable_kapu",
    }
    if key, ok := legacy[name]; ok {
        return key
    }
    return "enable_" + name
}

// Update the main HandleMessage method to include plugin commands
// Add this case to the switch statement in HandleMessage method:

/*
Add this case in the main switch statement of HandleMessage method after "del":

        case "+", "-":
            // Handle plugin activation/deactivation when command starts with + or -
            return p.handlePluginCommand(msg.Sender, []string{"ynm", parts[1]}, issuingChannel)
        case "plugins":
            return p.handleListPluginsCommand(msg.Sender, issuingChannel)
*/

// Also add these lines to handle the format: !ynm +ora or !ynm -ora
// In the HandleMessage method, after checking for "ynm" command, add:

/*
// Handle plugin activation/deactivation with + or - prefix
if len(parts) >= 2 && (strings.HasPrefix(parts[1], "+") || strings.HasPrefix(parts[1], "-")) {
    return p.handlePluginCommand(msg.Sender, parts, issuingChannel)
}

// Handle plugins listing command
if len(parts) >= 2 && parts[1] == "plugins" {
    targetChannel := issuingChannel
    if len(parts) > 2 && strings.HasPrefix(parts[2], "#") {
        targetChannel = parts[2]
    }
    return p.handleListPluginsCommand(msg.Sender, targetChannel)
}
*/
