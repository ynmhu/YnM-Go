<!--
  ╔══════════════════════════════════════════════════════════
  ║                      YnM-Go IRC Bot
  ║        Modern, többhálózatos IRC-bot Go nyelven
  ╠══════════════════════════════════════════════════════════
  ║  Szerzői jog © 2025–2026 Márkus (markus@ynm.hu)
  ║
  ║  🌐 https://ynm.hu        – YnM főoldal
  ║  🤖 https://ynm-go.ynm.hu – Bot oldala és dokumentáció
  ║  🐳 https://bot.ynm.hu    – Docker verzió panelje
  ║  🧪 https://demo.ynm.hu   – Online demo
  ║  📊 https://uptime.ynm.hu – Bot uptime rangsor
  ║  💬 https://forum.ynm.hu  – Hivatalos fórum
  ║  🗂️ https://git.ynm.hu/markus/YnM-Go – Forráskód
  ║
  ║  Az YnM-Go rendszert Márkus építette és irányítja,
  ║  AI-asszisztens segítségével. Ember áll a rendszer mögött.
  ║
  ║  Minden jog fenntartva. A kód Márkus tulajdona;
  ║  terjesztése vagy módosítása csak a szerző írásos
  ║  engedélyével engedélyezett.
  ╚══════════════════════════════════════════════════════════
-->

# YnM-Go Permission System ⚡

## Role Hierarchy 🏰
**OWNER (5) > ADMIN (4) > MOD (3) > VIP (2) > USER (1)**

---

## 1. GLOBAL PERMISSIONS 🌐
*Only OWNER can give global permissions!*

**Commands:**
- 🎯 `!ynm add vip Username` → Global VIP (all channels)  
- 🛡️ `!ynm add mod Username` → Global Mod (all channels)  
- 🔑 `!ynm add admin Username` → Global Admin (all channels)  

**Access:**
- 🌍 All YNM commands in ALL channels  
- 🤖 Can use bot anywhere they join  

**Example:**  
🎯 `!ynm add vip TestUser`  
_Result: TestUser can use !v, !h, !o in #chan1, #chan2, #chan3..._

---

## 2. LOCAL PERMISSIONS 📌
*Permissions are channel-specific*

**Who can give local permissions?**
- 👑 **OWNER:** can give VIP, MOD, ADMIN in any channel  
- 🛡️ **ADMIN:** can give VIP, MOD (not other ADMINS or OWNER)  
- ⚔️ **MOD:** can give VIP only (not MODS, ADMINS or OWNER)  
- ✋ **VIP:** cannot give any permissions  

**Commands:**
- 🎯 `!ynm add vip #Channel Username` → Local VIP (only in #Channel)  
- 🛡️ `!ynm add mod #Channel Username` → Local Mod (only in #Channel)  
- 🔑 `!ynm add admin #Channel Username` → Local Admin (only in #Channel)  

**Access:**
- 📌 Only in specified channel  
- 🚫 No access in other channels  

**Example:**  
🎯 `!ynm add vip #Teszt User123`  
_Result: User123 can use !v only in #Teszt channel. In #OtherChannel: no bot access!_

---

## 3. COMMAND ACCESS BY ROLE 🎮

**Mode Commands:**
- 🎤 `!v` (voice) → VIP, MOD, ADMIN, OWNER  
- ✋ `!h` (halfop) → MOD, ADMIN, OWNER  
- 👑 `!o` (op) → ADMIN, OWNER  
- 📝 `!t` (topic) → MOD, ADMIN, OWNER  

**Bot Access Rule:**
- 🔑 VIP or higher role required to use bot commands  
- 📌 Role must be in THAT channel (local or global)

---

## 4. PRACTICAL EXAMPLES 📝

**Example 1: Local VIP**  
🎯 `!ynm add vip #GameRoom Player1`  
- ✅ Player1 can use !v in #GameRoom  
- ❌ Cannot use bot in #MusicRoom  
- ❌ Cannot use !h or !o anywhere  

**Example 2: Global Mod**  
🛡️ `!ynm add mod Moderator99`  
- ✅ Can use !v, !h in ALL channels  
- ✅ Can give local VIP in channels where they have MOD role  
- ❌ Cannot use !o (needs ADMIN)  

**Example 3: Local Admin**  
🔑 `!ynm add admin #Support HelpDesk`  
- ✅ Can use !v, !h, !o in #Support  
- ✅ Can give local VIP/MOD in #Support  
- ❌ Cannot use bot in #OtherChannel  

**Example 4: Global VIP**  
🎯 `!ynm add vip VIPUser`  
- ✅ Can use !v in ALL channels  
- ❌ Cannot give any permissions  
- ❌ Cannot use !h or !o

---

## 5. IMPORTANT RULES ⚠️
- 🌍 Global roles override local restrictions  
- 👑 Higher roles include lower role commands (Admin can use !v, !h, !o)  
- 📌 Permissions are checked per-channel  
- ❌ No role = no bot access in that channel  
- 👑 Owner can do everything everywhere

---

## 6. TROUBLESHOOTING 🛠️

**User can't use bot in channel?**
- ✅ Check if they have VIP+ role in that channel  
- ✅ Check if they have global VIP+ role  
- ✅ Check if bot is active in that channel  

**User can't give permissions?**
- ✅ Check if they have required role (MOD for VIP, ADMIN for MOD, etc.)  
- ✅ Check if they're trying to give equal/higher role  
- ✅ Check if they're in the right channel  

**Bot not responding?**
- ✅ Check if user has at least VIP role in that channel  
- ✅ Check if command prefix is correct (! or botnick)  
- ✅ Check bot logs for errors


#LIVE
[20:29:03] (Mod): !ynm add vip #YnM Vip
[20:29:03] (YnM-Beta): 📍 Lokális VIP jog hozzáadása folyamatban 1 felhasználóhoz (#ynm)...
[20:29:04] *** YnM-Beta sets mode: +v Vip
[20:29:04] (YnM-Beta): ✅ Lokális VIP jog hozzáadva: Vip -> #ynm
[20:29:07] (Mod): !ynm del vip #YnM Vip
[20:29:07] (YnM-Beta): 📍 Lokális VIP jog törlése folyamatban 1 felhasználótól (#ynm)...
[20:29:07] (YnM-Beta): ✅ VIP jog elvéve: Vip @ #ynm (törölte: Mod)
[20:29:08] *** YnM-Beta sets mode: -v Vip
[20:29:09] (Mod): !ynm add vip #YnM Vip
[20:29:09] (YnM-Beta): 📍 Lokális VIP jog hozzáadása folyamatban 1 felhasználóhoz (#ynm)...
[20:29:09] (YnM-Beta): ✅ VIP jog visszaadva: Vip @ #ynm (felelős: Mod)
[20:29:10] *** YnM-Beta sets mode: +v Vip
[20:29:10] (YnM-Beta): ✅ VIP jog visszaadva: Vip @ #ynm (hozzáadta: Mod, most módosította: Mod)
[20:29:12] (Admin): !ynm del vip #YnM Vip
[20:29:12] (YnM-Beta): 📍 Lokális VIP jog törlése folyamatban 1 felhasználótól (#ynm)...
[20:29:12] (YnM-Beta): ✅ VIP jog elvéve: Vip @ #ynm (módosította: Admin, eredeti hozzáadó: Mod)
[20:29:13] *** YnM-Beta sets mode: -v Vip
[20:29:18] (Admin): !ynm add vip #YnM Vip
[20:29:18] (YnM-Beta): 📍 Lokális VIP jog hozzáadása folyamatban 1 felhasználóhoz (#ynm)...
[20:29:19] (YnM-Beta): ✅ VIP jog visszaadva és átvették a jogosultságokat: Vip @ #ynm (új felelős: Admin, korábbi felelős: Mod)
[20:29:19] *** YnM-Beta sets mode: +v Vip
[20:29:20] (YnM-Beta): ✅ VIP jog visszaadva: Vip @ #ynm (hozzáadta: Mod, most módosította: Admin)
[20:29:25] (Mod): !ynm del vip #YnM Vip
[20:29:25] (YnM-Beta): 📍 Lokális VIP jog törlése folyamatban 1 felhasználótól (#ynm)...
[20:29:26] (YnM-Beta): ❌ Nem veheted el a VIP jogot: Vip (hozzáadta: Admin, role: admin, te: mod)
[20:29:27] (Mod): !ynm add vip #YnM Vip
[20:29:27] (YnM-Beta): 📍 Lokális VIP jog hozzáadása folyamatban 1 felhasználóhoz (#ynm)...
[20:29:27] (YnM-Beta): ❌ Nem adhatod vissza a VIP jogot: Vip (hozzáadta: Admin, utoljára módosította: Admin)

## Scoped multi-bot permissions (2026-12-28)

On slave (child) bots the effective role is the maximum of three levels:

1. **Global** (`users.role`) — every server, every channel.
2. **Server-global** scoped role (no channel) — only that one
   bot/network, all its channels.
3. **Channel** scoped role — only that server and that channel. A MOD
   right in Undernet `#Magyar` does not apply on Dalnet, and YnM-IRC
   rights never leak into a same-named channel on another network.

Scoped VIP/MOD/ADMIN/OWNER rights are granted in the panel
(🤖 Multi-bot) per YnM username or hostmask (`multibot_roles` table).
`!o`/`!h` require MOD+, `!v` requires VIP+. On another network a user
identifies with private `login <user> <password>` to the child bot
(session bound to bot/network + host, optional `remember_host`); a nick
alone never identifies anyone.

**Denial once:** a command without the required role gets exactly one
denial reply; afterwards the bot ignores all commands from that host
(`*!*@host` stored in `denial_notices`, scoped per bot, no nick stored).
Granting a role or a successful private login clears the entry
immediately; entries expire after 24 hours.

---

# Jogok / Permissions

Szintskála mindenhol: **0 = felhasználó, 1 = VIP, 2 = mod,
3 = admin, 4 = owner**.

## Plugin jogszint panelről

Panel → **Pluginok**: minden plugin mellett jogszint választó van.
A beállított szint azonnal érvényes (nincs újraindítás): a plugin
parancsai attól a szinttől használhatók fő botton, WhatsAppon és
slave hálózatokon is. Tárolás: `plugin_permissions` tábla
(`plugin_key`, `min_level`). Alapérték a beépített parancs-joglista
(`YnMCmd/ynm_help.go`), felülírás nélkül az érvényes.

Veszélyes parancsok nem vihetők a védett padló alá panelről sem:
`!restart/!die/!reload/!update` és az AI parancsok owner (4),
`!service/!ssh/!nmap/!kapu/!mode` admin (3) minimum
(`internal/command/plugin.go: FloorFor`).

Megjegyzés: néhány plugin belül is ellenőriz jogot (pl. alparancs
szinten). A panel szint a kapu; ha alacsonyabbra állítod, mint a
plugin belső ellenőrzése, a belső szabály továbbra is érvényes.

## Parancs előjelek

Minden parancs működik három előjellel és nickkel is:

- `!status`, `.status`, `-status`
- `YnM-Go status`, `YnM-Go: status`, `YnM-Beta, .lista tej`

A profil oldalon (Panel → Profile → Command Character) állítható a
saját előjel (`!`, `.`, `-`), online, újraindítás nélkül. A három
előjel ettől függetlenül mindig működik; a profil érték a súgóban
megjelenő formát adja.

EN: Levels 0=user, 1=VIP, 2=mod, 3=admin, 4=owner. Panel → Plugins
sets a per-plugin minimum level, effective immediately on main bot,
WhatsApp and slaves; dangerous commands keep a protected floor.
Commands work with `!`, `.`, `-` and nick addressing
(`YnM-Go status`); the profile command character is set online.
