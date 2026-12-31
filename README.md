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

<div align="center">

# 🤖 YnM-Go

### Modern modular IRC bot in Go — multi-network slave bots, web panel, REST API, Jellyfin, Discord, Telegram, Docker

**Web panel · REST API · Jellyfin media integration · Discord & Telegram bridges · Docker-ready**

[![Go](https://img.shields.io/badge/Go-1.25+-00ADD8?logo=go&logoColor=white)](https://go.dev)
[![Docker](https://img.shields.io/badge/Docker-ready-2496ED?logo=docker&logoColor=white)](#-quick-start-with-docker)
[![License](https://img.shields.io/badge/License-Apache%202.0-blue.svg)](LICENSE)
[![Website](https://img.shields.io/badge/Website-ynm--go.ynm.hu-2ea44f)](https://ynm-go.ynm.hu)
[![Forum](https://img.shields.io/badge/Forum-forum.ynm.hu-orange)](https://forum.ynm.hu/c/ynm-go/13)
[![Live Demo](https://img.shields.io/badge/Live%20Demo-demo.ynm.hu-brightgreen)](https://demo.ynm.hu)

[🌐 Website](https://ynm-go.ynm.hu) ·
[▶️ **Live demo — try it**](https://demo.ynm.hu) ·
[🎬 Movie requests](https://ynm-go.ynm.hu/keresek) ·
[📋 Forum](https://forum.ynm.hu/c/ynm-go/13) ·
[🇭🇺 Magyar leírás](doc/README-HU.md) ·
[🇷🇴 Română](doc/README-RO.md) ·
[🇬🇧 English docs](doc/README-EN.md)

</div>

---

**YnM-Go** is a self-hosted IRC bot that goes far beyond classic channel
management. It runs your community's everyday automation — media library
announcements, movie requests, news feeds, XP and community fun, monitoring
and alerts — and exposes everything through a **web admin panel** and a
**REST API**, so you manage it from your browser, not from config files and
party lines.

It powers the [YnM.hu](https://ynm.hu) community in production, connects IRC
with Discord and Telegram, and talks to services like Jellyfin, Home
Assistant, Nextcloud and Discourse through their APIs.

> **Everything is modular.** Almost every feature below is a plugin or module
> that can be switched on or off with an `enable_*` option in the
> configuration (see [Configuration](#-configuration-files)). Features marked
> *(optional)* only run when enabled and configured.

## ▶️ Try the live demo

**[https://demo.ynm.hu](https://demo.ynm.hu)** — log in with username
`demo`, password `demo` (no registration), activate the demo bot and test
the plugins live in the LiberaChat `#YnM-Go` channel (`YnM-Go-Demo` nick).
One shared demo runs for up to 30 minutes, then stops itself and wipes its
temporary data. Only safe plugins are enabled (`!help`, `!quote`,
`!nevnap`, `!horoszkop`, `!lista`, `!szavazas`, `!fordit`,
`!lang hu|ro|en`); dangerous commands (ssh, restart, update, …) are off and
the demo has no access to the production YnM system. The demo page speaks
HU/RO/EN (English by default).

## ✨ Highlights

| | |
|---|---|
| 🖥️ **Web admin panel** | Users, channels, topics, modes, bans, bot control, audit logs and database — light/dark theme, mobile-friendly. Live: [ynm-go.ynm.hu](https://ynm-go.ynm.hu) |
| 🎬 **Jellyfin media integration** | New movies & episodes announced automatically, playback activity, search, recommendations and a public [movie request list](https://ynm-go.ynm.hu/keresek) with PIN approval — requests auto-complete when the title appears in the library |
| 🔌 **REST API & webhooks** | 47+ API endpoints for status, users, channels, bans and control; incoming webhooks (incl. WhatsApp/Meta) forwarded to IRC/Discord |
| 💬 **Multi-platform** | Discord commands & announcements, Telegram notifications, multi-bot slave network (see below) |
| 📰 **News, forum & RSS feeds** | YnM news, Székelyhon, Discourse forum, torrent RSS and music announcements posted to your channels |
| 🛡️ **Roles & audit log** | Built-in global/channel roles (owner, admin, mod, VIP), sessions, permission system and audit tracking — see [PERMISSIONS](doc/PERMISSIONS.md) |
| 🎲 **Community fun** | XP/levels & ranks, jokes, horoscope, name days, on-this-day, quotes, seen, weather, IMDb/YouTube info |
| 🤖 **AI assistant** | `!gpt` via OpenRouter with automatic model fallback on rate limits |
| 📈 **Monitoring & security** | Disk SMART, resources, services, fail2ban & SSH brute-force alerts, mail/Nextcloud watchers |
| 🐳 **Docker native** | One-command deployment, tiny footprint, SQLite storage — no external database needed |

## 🆕 What's new (2026-12-27 – 2026-12-28)

A big two-day upgrade round, all live in production on the YnM network:

### 🤖 Multi-bot / slave network — fully built into the bot

One main YnM-Go bot manages **child (slave) bots on other IRC networks**
(Undernet, Dalnet, Libera, … up to 10–20 networks). A child only connects
and forwards over a local Unix socket (`0600`); the main bot checks
permissions and plugin switches and processes every command, and the
reply/mode goes back through the child on its own network — the main bot
never speaks directly to users on a slave network. Full guide:
[MULTIBOT.md](MULTIBOT.md), example config:
`YnMConfig/slaves.example.yaml`.

- **Scoped permissions** — effective role = max(global, server-global,
  channel). A MOD right in Undernet `#Magyar` is worth nothing on Dalnet,
  and YnM-IRC rights never leak into a same-named channel elsewhere.
  Scoped VIP/MOD/ADMIN/OWNER rights are granted in the panel
  (**🤖 Multi-bot**) per YnM user or hostmask. `!o`/`!h` need MOD+, `!v` VIP+.
- **Login on other networks** — private `login <user> <password>` to the
  child bot; the session is bound to that bot/network + host, and with
  `remember_host: true` the host is linked to the account. A nick alone
  never identifies anyone. Channel login is refused, passwords are never
  logged, login is rate-limited (5 failures / 10 min). `!whoami`, `logout`.
- **Master-offline away + silence** — if the main bot goes down, slaves
  stay online with unchanged nick, set AWAY
  `YnM-Go is OFFLINE - Can't get any commands`, and process **no**
  commands at all until the master returns (socket-drop detection, zero
  polling load; AWAY clears automatically on reconnect).
- **Per-bot / per-channel switches** — plugins and commands can be
  enabled per slave bot and per channel (channel switch wins over bot
  switch, command switch wins over plugin switch). SASL, NickServ,
  server password, Undernet X, TLS and language are per-bot settings.
- **Slave uptime heartbeat** — every slave auto-registers on the public
  uptime page (uptime.ynm.hu) and heartbeats every minute (nick, server,
  online/offline, `YnM-Go Slave` type, version, runtime), so slaves show
  next to the main bot; the per-bot key is stored 0600 under
  `data/.ynm_bot/`, internal IPs never leak, and an offline heartbeat is
  sent on shutdown.
- **Master↔slave health ping** — the master sends a `ping` heartbeat
  every 60 s and the slave answers `pong`; only 3 minutes of total
  silence closes a stuck connection (single log line, no spam, slave
  reconnects by itself). The health check never reads from the live
  connection, so it can no longer kill healthy slaves.
- Panel API for multi-bot management is loopback-only (`127.0.0.1:4467`);
  secrets are never returned to the panel (only `has_*_password` flags).

> **Slave binary:** the child-bot binary is not stored in git. Build it from
> source before starting a slave:
> `go build -o YnMModuls/slaves/slave ./YnMModuls/slaves`

### 💬 Reply mode, denial-once, history protection

- **Reply mode** — every user chooses how the bot answers:
  `!replymode private|notice|channel` (aliases `!reply`, `!valaszmod`),
  also in the panel under **Profile → Bot Reply Mode**. Default is
  private message. Sensitive commands (login, password change, …) always
  answer privately; normal chat/XP/greetings stay in-channel. On slave
  networks the child bot delivers the answer in the chosen mode.
- **Denial once, then silence** — a user without the required role gets
  exactly **one** "you need VIP/MOD/… role" reply; after that the bot
  ignores all their commands. Only the **host** (`*!*@host`) is stored in
  the `denial_notices` table (scoped per bot/network), never the nick, so
  nick changes don't bypass it. Granting a role (or a successful private
  `login`) removes the entry immediately and the bot answers again;
  entries expire after 24 hours. Works on the main bot and on slaves.
- **History-replay protection** — messages replayed by the IRC server on
  join (CHATHISTORY batch / old `server-time`) are dropped before any
  plugin sees them, so an old `!kapu nyit` in the scrollback can never
  re-run a command after a restart. On servers without IRCv3 tags a
  10-second guard window after join covers command-like messages.

### 🖥️ Panel, language, plugins

- **Plugin on/off switches in the panel** (🔌 Plugins, admin/owner):
  68 switches, saved to config, applied on bot restart. Core plugins
  (API, control, help) are protected from being switched off via web.
- **Panel ↔ bot language sync** — choosing HU/RO/EN in the panel sets the
  bot's shared default language instantly via API (no restart); a user's
  own `!lang hu|ro|en` still overrides it for themselves. Default: English.
- **Role-based `!help`** — help is generated from the plugins, shows only
  what your role can use, arrives privately, `!help <command>` gives
  details; 83 commands + 15 aliases.
- **Permission audit** — `!kell`/`!info`/`!jf` now require VIP minimum;
  dangerous commands (`!restart`, `!die`, `!ssh`, `!service`, …) stay
  owner/admin-only, also enforced for slave-originated commands.

### 🎬 Film requests & media automation

- **`!kell <title> <year>`** — Hungarian-title search via Seerr/TMDB +
  Radarr with scoring; a single clear match is auto-requested and
  downloaded (Hungarian dub/subtitles only, max 1080p, max 3 GB, never
  adult content), ambiguous matches list the top 3. The download lands in
  the right category folder (`f` new films, `r` classics, `m` Hungarian,
  `n` animation, …) on the disk with the most free space.
- **Auto-completion watcher** — pending requests are checked every minute;
  when the film appears in the library the request completes itself and
  the requester is notified once in the original channel. PINs are only
  visible while a request is pending; `!ok <PIN>` completes manually.
- **Transmission watcher** — new/finished downloads announced
  (`!transmission` for status), adult titles filtered out.
- **Disk capacity guard** — warns in the evening window at ≥95% full,
  critical alert + pause of downloads to a full disk at ≥98% (no deletes).
- **Copyright watch** — AcoustID fingerprint + ID3 + filename checks on
  new music uploads, alert-only, never deletes (`!jogvedelem`).

### 📈 Monitoring, API, misc

- **Uptime Kuma integration** — the bot polls the status page every 30 s,
  alerts `#YnM` with the failure reason after 2 consecutive offline
  heartbeats, and announces recovery; `!uptime` shows all monitors.
- **Public bot-uptime API** — bots register (`POST /api/register`, key
  shown once, stored hashed) and heartbeat; the public page shows nick,
  server, online/offline, bot type/version and a live uptime counter —
  no channel names, no internal data.
- **Daily quote** — 500 unique Hungarian Muse & YnM advices (emotional
  and funny mixed), posted every morning at **07:30 Europe/Bucharest**
  to `#Magyar`, rotating without repeats for 500 days; `!quote` /
  `!idezet` shows today's quote. Slaves can post it on their own network
  too (`daily_quote_channels` per bot, e.g. Undernet `#pestiek`).
- **REST API** — status/uptime/stats, auth, channels/users/dashboard,
  plugin switches, language, multi-bot management; admin endpoints
  require a token, rate limits and security headers included.
- **XP / stats** — `!xp`, `!rank`, `!topxp`, `!stats`, `!ranks`,
  level-up announcements, web statistics with charts and a
  "who talks to whom" social graph.
- **Join/restart announcements** — detailed restart reason only in the
  admin channel; other channels and Discord get a plain `Online <time>`.
  Decoration `∿∿🤖∿∿` only at the start of the message, configurable
  per channel in YAML.
- **Security cleanup** — no secrets in the repository: real configs, the
  database, logs and the slave binary are git-ignored; example configs
  contain only `CHANGE_ME` placeholders; monitor/webhook secrets are read
  from environment or ignored files under `data/.ynm_bot/`.

## 💪 How it compares

| Feature | Eggdrop | Sopel | **YnM-Go** |
|---------|:-------:|:-----:|:----------:|
| Web admin panel | ❌ | ❌ | ✅ Built-in |
| REST API | ❌ | ⚠️ Basic | ✅ 47+ endpoints |
| Docker support | ⚠️ Hacky | ✅ | ✅ Native |
| Role-based access | ⚠️ Scripts | ⚠️ Plugins | ✅ Built-in |
| Audit logging | ❌ | ❌ | ✅ Full tracking |
| Media integration (Jellyfin) | ❌ | ❌ | ✅ Built-in |
| Discord / Telegram | ❌ | ⚠️ Plugins | ✅ Built-in |
| Master/slave bot network | ⚠️ Botnet | ❌ | ✅ Built-in |
| Performance | Single-threaded | Python | Go concurrency |

---

## 🧩 Full feature list

The bot is built from **50 plugins** (`YnMPlugins/`), **7 modules**
(`YnMModuls/`: media, ynmapi, discord, telegram, botmanager, slaves, quiz),
core commands (`YnMCmd/`), the admin/owner system (`YnMAdmin/`), a SQLite
layer (`YnMDb/`), its own IRC client (`YnMIrC/`) and HU/EN/RO language files
(`YnMLang/`).

### 🎬 Media / Jellyfin *(optional, per-feature switches)*

- **New-media announcements** — watches the Jellyfin library and announces
  new movies/episodes to IRC and Discord (`enable_media_upload`)
- **Movie requests with PIN** — `!kell <title> <year>` files a request, shown
  on the public [request list](https://ynm-go.ynm.hu/keresek); `!keresek`
  lists pending requests, `!ok <PIN>` approves/completes, `!del <PIN>`
  deletes; requests **auto-complete** when the title appears in the library
  (`enable_movie`, `enable_movie_request`, `enable_movie_completion`,
  `enable_movie_deletion`)
- **Library search & info** — `!info <title>` tells whether a title is in the
  library and what it is about (`enable_jellyfin_info`)
- **Recommendations** — `!film` suggests a random movie (`enable_media_ajanlat`)
- **Playback activity & user management** — `!jf`, `!jfstatus` report who is
  watching what; `!jfsuspend` / `!jfunsuspend` / `!jfreset` manage Jellyfin
  users, with warning stages for inactive/abusing accounts
  (`enable_media_activity`)
- **IMDb lookup** — `!imdb <title>` (`enable_imdb`)
- **MP3 / music library scanner** — `!mp3scan`, `!mp3info`, `!mp3test`,
  AcoustID fingerprint checks for the Legszebb Nóták collection, scheduled
  auto-scan (`enable_mp3scanner`)

### 👥 Community & everyday commands

- **Seen** — `!seen <nick>`: when a user was last active and what they said
  (`enable_seen`)
- **Offline messages (SMS)** — `!sms <nick> <message>` is delivered when the
  user next speaks; `!sms list`, `!sms clear`, `!sms help` (`enable_sms`)
- **Reminders** — `!ora 12h <text>`, `!orak` lists, `!delora` deletes
  (`enable_ora`)
- **Name days** — `!nevnap`, plus automatic morning/evening announcements
  (`enable_nameday`)
- **Weather** — `!ido <city>` (`enable_weather`)
- **Horoscope** — `!horoszkop <sign> [napi|heti|havi|hétvégi]`
  (`enable_horoscope`)
- **Jokes** — `!vicc` (with refresh/test/debug admin variants) (`enable_vicc`,
  `enable_joke`)
- **On this day** — `!ma` / `!onthisday`, also posted on a schedule
  (`enable_onthisday` via config)
- **Quotes** — `!quote` / `!idezet`, plus a daily scheduled quote
  (`enable_quote`)
- **Learn / factoid database** — `!learn add|del|rep`, recall with
  `??<keyword>` (`enable_learn`)
- **Link archiving** — URLs posted in channels are stored per channel/nick
  (`enable_link`)
- **YouTube link info** — posted YouTube links are expanded with title/info
  (`enable_yt`)
- **Join messages** — configurable welcome message on join, IRC and Discord
  variants (`enable_joinmessage`, `enable_joinmessage_discord`)
- **Help** — `!help` lists the commands your role may use (`enable_help`)
- **Ping** — `!ping`, plus automatic server ping/keepalive (`enable_ping`)

### 🏆 XP, levels & games

- **XP system** — activity-based XP with levels/ranks per channel:
  `!xp`, `!xp top` / `!xptop`, `!xp stats`, `!xp ranks` / `!ranks`,
  `!xp <nick>`, admin `!xp save|debug|file|del` (`enable_xp`, `xp.yaml`)
- **Quiz module** — question/answer game engine in `YnMModuls/quiz`
  (in development; not yet wired into the plugin manager)

### 🤖 AI

- **`!gpt <question>`** — AI answers via **OpenRouter**
  (OpenAI-compatible chat API), configurable primary model with automatic
  fallback to other models on rate limits, retry with backoff
  (`enable_chatgpt`)

### 📰 News, RSS & external feeds *(optional)*

- **YnM news** — RSS polling of ynm.hu news, announced to IRC/Discord
  (`enable_hirek`, `hirek.yaml`)
- **Székelyhon news** — scheduled news announcements (`enable_szekelyhon`)
- **Discourse forum** — new forum topics/posts announced from
  [forum.ynm.hu](https://forum.ynm.hu) (`enable_forum`, `forum.yaml`)
- **Torrent RSS** — `!torrent` / `!rss` / `!huntorrent` / `!ht` / `!ncore` /
  `!nc` list latest uploads per configured feed; `!torrentconfig` /
  `!tconfig` manage feeds (`enable_huntorrent`, `rss.yaml`)
- **HunTorrent chat bridge** — relays the tracker's chat (`enable_huntorrent`)
- **Legszebb Nóták** — latest-music announcements to IRC, Discord, Telegram
  and Facebook (`enable_latest_music`)
- **Git watcher** — repository/commit announcements to IRC/Discord,
  `!checkgit` (`enable_git`)

### 🛡️ Moderation, roles & administration

- **Role system** — owner > admin > mod > VIP, **global or per-channel**,
  stored in SQLite; see [PERMISSIONS](doc/PERMISSIONS.md)
- **Channel modes** — `!o` / `!h` / `!v` (op/halfop/voice), `!t` topic,
  `!mode`, `!clearmode`; stored modes are re-applied automatically
  (automode on join)
- **User/channel management** — `!ynm add|del chan|user|vip|mod|admin`,
  `!ynm channels`, `!ynm info [nick]`, per-channel plugin switches
  `!ynm +plugin [#channel]` / `!ynm -plugin [#channel]`, `!ynm plugins`
- **Accounts & sessions** — private-message `login` / `logout` / `auth`,
  `setpass`, `chgpass`, `forgetpass` (e-mail reset), `setmail`,
  `addhost` / `delhost`, session debugging (`sessiondebug`,
  `!debugsessions`), `!session` / `!whoami` on slave bots
- **Personal settings** — `!ynm set char|welcome|pass|lang` (HU/EN/RO)
- **First-owner bootstrap** — the first `!ynm` on a fresh install claims
  ownership of the console channel
- **Audit log** — security-relevant actions are logged (`logaudit`)
- **Topic automation** — `!topic [all|status|db|#channel]`, scheduled topic
  updates with live info (`enable_autotopic`)
- **Cycle** — `!cycle` parts/rejoins a channel and restores modes
- **Bot control** — owner-only `!restart` / `!reboot`, `!die`, `!reload` /
  `!rebuild` (build + restart), `!rehash` (config reload), `!uptime`,
  `!version`, `!update`, `!upgrade` (git update check/apply with
  notifications) (`enable_control`, `enable_update`, `enable_uptime`)
- **Partyline console** — telnet-style console with `.help`, `.who`,
  `.status`, `.channels`, `.console`, `.msg`, `.raw`, `.logs`, `.restart`,
  `.die` (`console.enabled`)
- **Status reports** — `!status [full|network|disk|system|pid|global|admins|
  mods|vips|owner|help]`, `!stats [global]`, `!ynmstatus` (`enable_status`)

### 🌐 Bridges & bot network *(optional)*

- **Discord** — commands work from Discord (accounts linked by Discord ID),
  announcements (news, media, music, git, name days, webhooks) are mirrored
  to Discord channels; `!who` / `!discordinfo` in Discord (`enable_discord`)
- **Telegram** — music and admin notifications posted to a Telegram
  channel/chat (`enable_telegram`)
- **WhatsApp module** — built-in IRC↔WhatsApp bridge (whatsmeow, one
  process): group↔channel relay with link previews, `!clear` revoke,
  commands run from WhatsApp with phone→account identity mapping and
  the same permissions as IRC, working even while IRC is down.
  Join-request screening for admin-approval groups: applicants get one
  private HU/RO/EN question (where did you get the invite link, why do
  you want to join), answers are stored privately, admins/owner are
  notified by WhatsApp DM and decide with `!join list|approve|reject|status`
  (bot number must be a group admin; phone/answer only ever shown
  privately to admin/owner).
  Private config `YnMConfig/whatsapp.yaml` (0600, gitignored — phone
  numbers/group IDs never enter the repo; see
  `YnMConfig/example-whatsapp.yaml`) (`enable_whatsapp`)
- **WhatsApp webhook** — incoming Meta/WhatsApp messages forwarded to IRC
  (part of the webhook plugin, `enable_webhook`)
- **Alexa / Node-RED** — voice announcements via Node-RED on highlights and
  movie requests (`enable_alexa`)
- **Home Assistant gate control** — `!kapu nyit|zar|allapot` opens/closes/
  checks a gate via the Home Assistant REST API, with per-action cooldown,
  channel allow-list and audit log (`enable_kapu`, `kapu.yaml`)
- **Master/slave bots** — slave bots on other networks/channels forward
  commands and login sessions to the master; standalone fallback mode;
  managed with `!bot list|status|start|stop|restart|kill [name|all]`
  (`enable_botmanager`, `slaves.yaml`)

### 🔌 Web panel, REST API & webhooks *(optional)*

- **Web admin panel** at [ynm-go.ynm.hu](https://ynm-go.ynm.hu) — dashboard,
  profile/avatar, users, channels (topic/mode/bans/sync), channel users,
  roles, passwords, database tools, audit logs, bot control, memory stats;
  `!web` in IRC links your account (`enable_ynmapi`, `ynm-api.yaml`)
- **REST API** — 39 role-protected endpoints (full table below), CORS
  allow-list, localhost bypass for local tooling
- **Incoming webhooks** — `POST /webhook` forwards alerts (monitoring,
  SMART, WhatsApp, …) to configured IRC/Discord channels
  (`enable_webhook`, `webhook.yaml`)
- **External triggers** — configurable keywords in chat fire an outgoing
  webhook (global or per-channel, rate-limited) (`enable_ExTrigger`)

### 📈 Monitoring, security & automation *(optional)*

- **Disk monitor** — SMART/health checks with channel alerts, `!diskstatus`
  (`enable_disk_monitor`, `disks.yaml`)
- **Resource monitor** — CPU/RAM/load watching with thresholds and alerts;
  `!monitor`, `!stopmonitor`, `!resourcestatus` (`enable_resource_monitor`)
- **Service monitor** — systemd service state watching with alerts
  (`enable_monitor`, `monitor.yaml`)
- **Service manager** — `!service <name> start|stop|restart|status|reload`
  (admin, rate-limited) (`enable_service_m`)
- **Fail2ban watcher** — ban/unban events announced (`enable_fail2ban`)
- **SSH brute-force watcher** — failed/successful SSH logins announced
  (`enable_bruteforce`)
- **Mailwatch** — IMAP mailbox polling with regex rules; matching mail is
  announced to configured channels (`enable_mailwatch`, `mailwatch.yaml`)
- **Bill tracker** — private admin commands `!viz 500`, `!villany`, `!gaz`, `!szamla lista`, `!szamla havi`; e-mail proposals via admin API (`enable_szamla`)
- **E-mail sending** — SMTP for password resets and notifications
  (`enable_mail`)

### 🧰 Network & utility tools *(optional, admin-gated where sensitive)*

- `!dns <host>` / `!nslookup` — DNS lookups (`enable_dns`)
- `!ip <address>` — IP information (`enable_ip`)
- `!pinghost <host>` — host reachability (`enable_pinghost`)
- `!ssh <host> <port>` — SSH service check (`enable_ssh`)
- `!nmap <host> [ports] [speed=…] [ipv4|ipv6|udp]` — port scan with banner
  grabbing, `!nmap help|status|stop` (`enable_nmap`)
- **CTCP** replies (`enable_ctcp`), **debug** tooling (`enable_debug`)

### 🔐 IRC core

- Own IRC client: TLS, SASL, NickServ identification, Undernet-style auth,
  auto-reconnect, channel mode/topic tracking, flood protection
- SQLite storage for users, roles, channels, modes, bans, topics, plugin
  states, audit log, seen/XP/link databases — no external DB server
- Multi-language replies (Hungarian / English / Romanian), per-user language
  and command prefix

---

## 💬 Command reference

Most commands use the `!` prefix (per-user prefix is configurable) and
require VIP level or higher in the channel; admin/owner commands are marked.
Only enabled plugins answer — see the `enable_*` switches.

<details>
<summary><b>🎬 Media / Jellyfin</b></summary>

| Command | Description |
|---------|-------------|
| `!kell <title> [year]` | Request a movie/series (PIN issued, [request list](https://ynm-go.ynm.hu/keresek)) |
| `!info <title>` | Is it in the library? What is it about? |
| `!film` | Random movie recommendation |
| `!keresek` | List pending requests (mod+) |
| `!ok <PIN>` | Approve/complete a request (admin) |
| `!del <PIN>` | Delete a request (admin) |
| `!jf` / `!jfstatus` | Jellyfin playback activity |
| `!jfsuspend` / `!jfunsuspend` / `!jfreset` | Manage Jellyfin users (admin) |
| `!imdb <title>` | IMDb lookup |
| `!mp3scan` / `!mp3info` / `!mp3test` / `!mp3debug` / `!testacoustid` | MP3 library scan & AcoustID checks (admin) |

</details>

<details>
<summary><b>👥 Community</b></summary>

| Command | Description |
|---------|-------------|
| `!help` | Commands available to your role |
| `!seen <nick>` | Last seen activity |
| `!sms <nick> <message>` · `!sms list [detail]` · `!sms clear` · `!sms help` | Offline messages |
| `!ora <when> <text>` · `!orak` · `!delora` | Reminders |
| `!nevnap` | Today's name days |
| `!ido <city>` | Weather |
| `!horoszkop <sign> [napi\|heti\|havi\|hétvégi]` | Horoscope |
| `!vicc` | Joke |
| `!ma` / `!onthisday` | On this day |
| `!quote` / `!idezet` | Quote |
| `!learn add\|del\|rep …` · `??<keyword>` | Factoid database |
| `!ping` | Responsiveness check |
| `!gpt <question>` | AI assistant (OpenRouter) |
| `!xp` · `!xp top`/`!xptop` · `!xp stats` · `!xp ranks`/`!ranks` · `!xp <nick>` | XP / levels |

</details>

<details>
<summary><b>📰 News & feeds</b></summary>

| Command | Description |
|---------|-------------|
| `!torrent` / `!rss` / `!huntorrent` / `!ht` / `!ncore` / `!nc` | Latest uploads from the configured torrent RSS feed |
| `!torrentconfig` / `!tconfig` | Torrent feed configuration (admin) |
| `!checkgit` | Check watched git repositories |

News, forum, Székelyhon and latest-music announcements are automatic
(scheduled/RSS polling), no command needed.

</details>

<details>
<summary><b>🛡️ Moderation & administration</b></summary>

| Command | Description |
|---------|-------------|
| `!o [nick]` / `!h [nick]` / `!v [nick]` | Give op / halfop / voice |
| `!t <topic>` | Set channel topic |
| `!mode …` / `!clearmode` | Channel modes |
| `!ynm add chan #channel` · `!ynm del chan #channel` | Manage channels |
| `!ynm add user #channel nick role` · `!ynm del user …` | Manage channel users |
| `!ynm add vip\|mod\|admin [#channel] nick…` · `!ynm del vip\|mod\|admin …` | Roles (no channel = global) |
| `!ynm channels` · `!ynm info [nick]` | Channel list / user info |
| `!ynm +plugin [#channel]` · `!ynm -plugin [#channel]` · `!ynm plugins` | Per-channel plugin switches |
| `!ynm set char\|welcome\|pass\|lang <value>` | Personal settings |
| `login` / `logout` / `auth` (private) | Account session |
| `setpass` · `chgpass` · `forgetpass` · `setmail` (private) | Password & e-mail |
| `addhost` / `delhost` (private) | Hostmask management |
| `!session` / `!whoami` · `sessiondebug` · `!debugsessions` | Session info/debug |
| `!cycle [#channel]` · `!cycle auto on\|off` | Channel rejoin |
| `!topic [all\|status\|db\|#channel]` | Topic automation (owner) |
| `!status […]` · `!stats [global]` · `!ynmstatus` | Status reports |
| `!uptime` | Bot & host uptime |
| `!version` · `!update` · `!upgrade` | Version / git update (owner) |
| `!restart` / `!reboot` · `!die` · `!reload` / `!rebuild` · `!rehash` | Bot control (owner) |
| `!bot list\|status\|start\|stop\|restart\|kill [name\|all]` | Slave bot management |
| `!web` | Web panel account link |
| `.help` `.who` `.status` `.channels` `.console` `.msg` `.raw` `.logs` `.restart` `.die` | Partyline console |

</details>

<details>
<summary><b>📈 Monitoring, security & tools</b></summary>

| Command | Description |
|---------|-------------|
| `!diskstatus` | Disk health status |
| `!monitor` / `!stopmonitor` / `!resourcestatus` | Resource monitoring |
| `!service <name> start\|stop\|restart\|status\|reload` | systemd service control (admin) |
| `!kapu nyit\|zar\|allapot` | Home Assistant gate open/close/status |
| `!dns <host>` / `!nslookup <host>` | DNS lookup |
| `!ip <address>` | IP information |
| `!pinghost <host>` | Host reachability |
| `!ssh <host> <port>` | SSH check |
| `!nmap <host> [options]` · `!nmap help\|status\|stop` | Port scan (admin) |
| `!who` / `!discordinfo` | Discord user info (in Discord) |

Fail2ban, SSH brute-force, mailwatch, Nextcloud tasks, service/disk/resource
alerts and webhook forwarding are automatic — no command needed.

</details>

---

## 🔌 REST API

Base path is configurable (`bot_prefix` in `ynm-api.yaml`); endpoints below
are relative to it. Public endpoints need no login; the rest require a
session with the listed role (or a localhost request).

<details>
<summary><b>All 39 endpoints</b></summary>

| Endpoint | Access | Purpose |
|----------|--------|---------|
| `/auth` | public | Login / authentication |
| `/status` | public | Bot status |
| `/bot-stats` | public | Public bot statistics |
| `/max-uses-options` | role/localhost | Password max-uses options |
| `/dashboard` | role/localhost | Panel dashboard data |
| `/profile` · `/profile/avatar` | VIP+ | Own profile & avatar |
| `/permissions` | role/localhost | Effective permissions |
| `/stats` | VIP+ | Statistics |
| `/audit` · `/audit-logs` | VIP+ | Audit log |
| `/users` · `/users/` (PUT/DELETE) · `/users/effective-role` | VIP+ | User management |
| `/channels` · `/channels/detail` · `/channels/full-detail` | VIP+ | Channel list & details |
| `/channels/list-stats` · `/channels/with-users` | VIP+ | Channels with stats/users |
| `/channels/topic` · `/channels/mode` · `/channels/sync` | VIP+ | Topic, modes, sync |
| `/channels/bans` · `/channels/ban-remove` | VIP+ | Channel bans |
| `/channel-users` · `/channel-users/add` · `/channel-users/update` · `/channel-users/delete` | VIP+ | Channel membership & roles |
| `/control` | VIP+ | Bot control (restart/reload/reconnect/status) |
| `/memory` | VIP+ | Memory statistics |
| `/database` · `/database/stats` · `/database/generate` | VIP+ | Database tools |
| `/database/passwords` | VIP+ | Password records |
| `/password/change` · `/password/add` · `/password/list` · `/password/delete` | VIP+ | Password management |
| `/user/password/change` | VIP+ | Change own password |

Plus the separate webhook listener: `POST /webhook` (alerts & WhatsApp/Meta
messages forwarded to IRC/Discord).

</details>

---

## 🚀 Quick start with Docker

```bash
mkdir ynm-go-bot && cd ynm-go-bot
```

Create `docker-compose.yaml`:

```yaml
services:
  ynm-bot:
    image: ghcr.io/ynmhu/ynm-go:latest
    container_name: YnM-Go
    restart: unless-stopped
    ports:
      - "8585:2525"   # Web API / panel backend
    volumes:
      - ./YnMConfig:/app/YnMConfig
      - ./data:/app/data
      - ./logs:/app/logs
    environment:
      - TZ=Europe/Budapest
```

Then copy the example config, edit it, and start:

```bash
# YnMConfig/example-ynm.yaml -> YnMConfig/ynm.yaml, then edit:
# IRC server, nick, channels, NickServ/SASL, enabled plugins
docker compose up -d
docker compose logs -f
```

## ⚙️ Build from source

Requirements: **Go 1.25+**

```bash
git clone https://git.ynm.hu/markus/YnM-Go.git
cd YnM-Go
go mod tidy
go build -buildvcs=false -o YnM-Go .

cp YnMConfig/example-ynm.yaml YnMConfig/ynm.yaml
nano YnMConfig/ynm.yaml   # set your server, nick and channels
./YnM-Go
```

## 🗂️ Configuration files

All configuration lives in `YnMConfig/`. Only the `example-*.yaml` files are
shipped in the repository — copy and edit them; the rest are created/used by
the corresponding optional feature.

| File | Controls |
|------|----------|
| `ynm.yaml` (from `example-ynm.yaml`) | Main config: IRC server/nick/channels, NickServ/SASL/TLS, console, **`enable_*` plugin switches**, Discord/Telegram/Jellyfin/media, weather, AI, monitoring basics |
| `ynm-api.yaml` (from `example-web-api.yaml`) | Web panel / REST API: port, routing prefix, website URL, allowed CORS origins |
| `rss.yaml` (from `example-rss.yaml`) | Torrent RSS feeds |
| `forum.yaml` | Discourse forum announcements |
| `hirek.yaml` | YnM news RSS announcements |
| `webhook.yaml` | Incoming webhook routing to channels |
| `xp.yaml` | XP/levels: rates, ranks, per-channel settings |
| `monitor.yaml` | Service monitoring |
| `disks.yaml` | Disk SMART monitoring |
| `kapu.yaml` | Home Assistant gate control |
| `mailwatch.yaml` | IMAP mail watching rules |
| `slaves.yaml` | Master/slave bot definitions |

> 🔒 Keep your real `*.yaml` files private — they contain passwords and API
> tokens. Never commit them; the repository only ships examples with
> placeholders.

## 📚 Documentation

- 🇬🇧 [English](doc/README-EN.md) · 🇭🇺 [Magyar](doc/README-HU.md) · 🇷🇴 [Română](doc/README-RO.md)
- 🔐 [Permission system](doc/PERMISSIONS.md)
- 📋 [Community forum](https://forum.ynm.hu/c/ynm-go/13)

## 🔗 Links

| Resource | Link |
|----------|------|
| 🌐 Website & web panel | https://ynm-go.ynm.hu |
| ▶️ Live demo (demo / demo) | https://demo.ynm.hu |
| 🎬 Movie request list | https://ynm-go.ynm.hu/keresek |
| 📋 Forum | https://forum.ynm.hu/c/ynm-go/13 |
| 💻 Source (YnM Git) | https://git.ynm.hu/markus/YnM-Go |
| 🐙 Source (GitHub mirror) | https://github.com/ynmhu/YnM-Go |
| 🏠 YnM platform | https://ynm.hu |

## 🔎 Search keywords

**English:** IRC bot, Go IRC bot, Golang chatbot, multi-network IRC bot, slave bot, Eggdrop alternative, Sopel alternative, IRC channel management, IRC moderation bot, web admin panel, REST API bot, Jellyfin bot, Discord bridge, Telegram bridge, WhatsApp bridge, Docker IRC bot, self-hosted automation, home server bot, Uptime Kuma alerts, Home Assistant IRC, Discourse notifications, movie request bot, Radarr Sonarr automation.

**Magyar:** IRC bot, magyar IRC bot, Go bot, többhálózatos IRC bot, slave bot, Eggdrop alternatíva, csatornakezelő bot, moderátor bot, webes admin panel, REST API, Jellyfin filmkérés, Discord híd, Telegram híd, WhatsApp híd, Docker bot, otthoni szerver automatizálás, napi idézet bot, névnap és horoszkóp bot.

**Română:** bot IRC, bot IRC în Go, bot multi-rețea, bot slave, alternativă Eggdrop, administrare canal IRC, bot de moderare, panou web de administrare, API REST, integrare Jellyfin, punte Discord, punte Telegram, punte WhatsApp, bot Docker, automatizare server acasă.

## 📄 License

Licensed under the [Apache License 2.0](LICENSE).

---

<div align="center">

**Developed by Markus** · [markus@ynm.hu](mailto:markus@ynm.hu) · [ynm.hu](https://ynm.hu)

© 2012–2026 YnM — Made with ❤️ for the IRC community

</div>
