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

# YnM Go Bot

A powerful, modular IRC bot written in Go with a plugin system. Designed for self-hosted environments, low resource usage, and maximum customization.

---

## 🌍 Support & Official Links

### 🇭🇺 Hungarian
- **Forum:** https://forum.ynm.hu/c/ynm-go/13
- **Development:** https://git.ynm.hu/Markus/YnM-Go

### 🇷🇴 Romanian
- **Forum:** https://forum.ynm.hu/c/ynm-go/13
- **Development:** https://git.ynm.hu/Markus/YnM-Go

### 🇬🇧 English
- **Forum:** https://forum.ynm.hu/c/ynm-go/13
- **Development:** https://git.ynm.hu/Markus/YnM-Go

> **Note:** The project is now maintained by Markus. Support is provided exclusively on the official forum.

---

## ▶️ Live demo — try it

**[https://demo.ynm.hu](https://demo.ynm.hu)** — log in with username
`demo`, password `demo` (no registration), activate the demo bot and test
the plugins live in the LiberaChat `#YnM-Go` channel (`YnM-Go-Demo` nick).
One shared demo runs for up to 30 minutes, then stops itself and wipes its
temporary data. Only safe plugins are enabled (`!help`, `!quote`,
`!nevnap`, `!horoszkop`, `!lista`, `!szavazas`, `!fordit`,
`!lang hu|ro|en`); dangerous commands (ssh, restart, update, …) are off and
the demo has no access to the production YnM system. The demo page speaks
HU/RO/EN (English by default).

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

## 📦 Docker Deployment

### System Requirements
- **API port:** 2525 (default)
- **Port mapping:** `8585:2525` (host:container)

### Docker Images

```bash
# GitHub Container Registry
ghcr.io/ynmhu/ynm-go:latest

# YnM Git Registry
git.ynm.hu/markus/ynm-go:latest
```

> **Tip:** For production, use version tags (e.g., `:2026-01-07`). For testing, `:latest` is fine.

### Docker Run

```bash
docker run -d --name YnM-Go \
  --restart unless-stopped \
  -p 8585:2525 \
  -v "$(pwd)/YnMConfig:/app/YnMConfig" \
  -v "$(pwd)/data:/app/data" \
  -v "$(pwd)/logs:/app/logs" \
  -e TZ=Europe/Budapest \
  ghcr.io/ynmhu/ynm-go:latest
```

### Docker Compose

```yaml
services:
  ynm-bot:
    image: git.ynm.hu/markus/ynm-go:latest
    container_name: YnM-Go
    restart: unless-stopped
    ports:
      - "8585:2525"
    volumes:
      - ./YnMConfig:/app/YnMConfig
      - ./data:/app/data
      - ./logs:/app/logs
    environment:
      - TZ=Europe/Budapest
```

---

## ⚙️ Installation & Build

### Clone and Build

```bash
# Clone the repository
git clone https://git.ynm.hu/Markus/YnM-Go.git
cd YnM-Go

# Download dependencies
go mod tidy

# Build the bot
go build -o YnM-Go
```

### Configuration

```bash
# Navigate to config directory
cd YnMConfig

# Copy default configuration
cp example-ynm.yaml ynm.yaml

# Edit configuration
nano ynm.yaml
```

#### Important Configuration Points

| Section | Description |
|---------|-------------|
| **IRC Connection** | Server, Port, NickName, UserName, RealName |
| **NickServ** | NickservBotnick, NickservNick, NickservPass |
| **SASL/TLS** | SASL, SASLUser, SASLPass, TLS, TLSCert, TLSKey |
| **Console** | Console (log channel), ConsoleKey (password) |
| **Plugins** | `true/false` options to enable/disable features |
| **Databases** | LogDir, data_dir, seen_db, SmsDBPath |
| **Scheduling** | Ping, Joke, Nevnap, topic_update_interval |

### Start the Bot

```bash
./YnM-Go
```

---

## 🎯 Available Plugins

 ## IRC Bot – Active Plugins List

* 🛡️ Admin Commands – permission management, automatic VOICE/OP
* 📺 Media Recommendations – shows latest uploaded movies/series
* ⏫ Media Upload Monitor – detects new Jellyfin uploads via webhook
* ✏️ Media Requests – users can request movies/series (“kell” and “keresek”)
* ✅ Upload Confirmation – marks requests as completed
* 🗑️ Request Deletion – admin command to delete a media request
* 🔎 Media Info – search and detailed info on media content
* 🤖 Tamagotchi Game – raise a digital pet via IRC (!tama)
* ❌⭕ Tic-Tac-Toe Game – interactive IRC-based XO implementation
* 🤣 Daily Joke – fetches a daily or random joke
* 👀 Seen Plugin – tracks when users were last seen on IRC
* 📰 RSS Reader – monitors custom feeds like HunTorrent
* 🔍 IMDB Lookup – fetches info about movies/series by title (!imdb)
* 🎬 TMDb Search – movie/series/actor info via TMDb API (in development)
* 🍿 Random Movie Recommender – picks movies by popularity or region
* ✉️ Mail Reader – access mailbox through IRC (!mail)
* ⛅ Weather Info – fetches weather via OpenWeatherMap or wttr.in
* 🎂 Nameday Notifier – posts today’s namedays every morning
* ⌨️ Shell Commands – safe predefined commands (!ssh, !nmap, !dns, !ip)
* 🖥️ Resource Monitor – CPU, memory, load tracking, saved to SQLite
* 🔴 Push Notifications – alerts for service events (e.g., Jellyfin down)
* 🛠️ Service Uptime Checker – port monitoring and online status reports
* 📡 Ping Plugin – simple !ping and host reachability check
* 🧠 ChatGPT Integration – smart AI replies in IRC chat
* ⚡ XP System – user level-up system based on activity
* 📅 Time Plugin – returns current time (!ora)
* 🧠 Debug Plugin – used for test and debug logging
* 📦 Learn Plugin – allows learning custom replies via !learn
* 🌍 DNS / IP Info – domain or IP-based info lookup (!dns, !ip)
* 🦠 BruteForce Monitor – monitors `/var/log/auth.log` for brute force attacks
* 🔁 IRC Relay – mirrors messages between two IRC networks
* 📬 Info/Help – responds to !help and !info with usage instructions
* 📹 YouTube Info – extracts title, duration, likes from YouTube links
* 🔐 WebAuth – enables web authentication for IRC commands
* 🔄 Autotopic – automatic topic updates on the console channel
* 🛎️ Service Manager – service management commands (!service)
* 🛡️ Fail2Ban integration – automatic IP banning based on log files
* 🔁 Cycle plugin – channel cycling behavior when no @ is present on the nick
* 📊 Media activity tracking – monitoring usage statistics of media files
* 🗓️ Media upload date tracking – tracking based on sent_dates.json
* 🔑 ConsoleKey – console channel protected with a password for commands
* ✉️ SMTP sending – email sending / SMTP integration (mail plugin)
* 🗂️ Git API interaction – fetching commit and repository information via IRC
* 🌐 Undernet / X-service integration – connecting to other IRC networks and X-service management
* 🔐 SASL authentication – IRC SASL login support
* 🧪 Experimental (X) plugin – enables experimental / in-development features

---

## 📁 Directory Structure

```
YnM-Go/
├── data/              # Databases and data
│   ├── admins.json
│   ├── movies.db
│   ├── xp.db
│   ├── seen.db
│   ├── sent_dates.json
│   └── ...
├── logs/              # Log files
├── YnMConfig/         # Configuration files
│   ├── ynm.yaml       # Main configuration
│   ├── media.yaml
│   ├── xp.yaml
│   └── ...
├── YnM/               # Core bot modules
├── YnMIrC/            # IRC protocol
├── YnMPlugins/        # Plugins
├── YnMModuls/         # Modules
└── main.go            # Entry point
```

---

## 🔧 Configuration Example

```yaml
# ════════════════════════════════════════
# IRC Basic Settings
# ════════════════════════════════════════

Server: "192.168.0.150"
Port: "6667"
TLSPort: "6697"
TLS: true

NickName: "YnM-Go"
UserName: "YnM"
RealName: "Markus Lajos"

# ════════════════════════════════════════
# NickServ Login
# ════════════════════════════════════════

SASL: true
SASLUser: "YnM-Go"
SASLPass: \"CHANGE_ME\"

NickservBotnick: "NickServ"
NickservNick: "YnM-Go"
NickservPass: \"CHANGE_ME\"

Autologin: true
AutoJoinWithoutLogin: false

# ════════════════════════════════════════
# Channels & System
# ════════════════════════════════════════

Console: "#YnM"
Channels:
  - "#Help"
  - "#Magyar"

LogDir: "./logs"
data_dir: "./data"
ReconOnDiscon: "60s"

# ════════════════════════════════════════
# Plugin Activation (true/false)
# ════════════════════════════════════════

Plugins:
  enable_ping: true
  enable_xp: true
  enable_movie: true
  enable_media_upload: true
  enable_chatgpt: true
  enable_git: true
  enable_ssh: true
  enable_nmap: true
  enable_webstatus: true

# ════════════════════════════════════════
# Jellyfin Integration
# ════════════════════════════════════════

jellyfin_db_path: "/var/lib/jellyfin/data/library.db"
movie_db_path: "./data/movies.db"
movie_requests_channel: "#Magyar"

media_upload:
  enabled: true
  channels:
    - "#Magyar"
  interval_minutes: 1
  jellyfin_db: "/var/lib/jellyfin/data/library.db"

# ════════════════════════════════════════
# Scheduling
# ════════════════════════════════════════

NevnapReggel: "07:30"
JokeSendTime: "08:00"
SzekelyhonInterval: 120m

media_ajanlat:
  channel: "#Magyar"
  time: "21:35"

# ════════════════════════════════════════
# APIs & Keys
# ════════════════════════════════════════

openai:
  api_key: "sk-..."

weather:
  weatherAPIKey: "..."
  defaultLocation: "Budapest"
```

---

## 📊 Custom Commands

| Command | Description |
|---------|-------------|
| `!help` | Display help message |
| `!whoami` | Show user permission level |
| `!uptime` | Bot uptime |
| `!status` | System status |
| `!chatgpt <text>` | AI response |
| `!imdb <movie>` | Movie information |
| `!yt <link>` | YouTube info |
| `!tama` | Tamagotchi game |
| `!vicc` | Daily joke |
| `!ssh <host> <port>` | SSH port check |
| `!nmap <host>` | Network scan |
| `!ip <host>` | IP information |
| `!dns <domain>` | DNS lookup |
| `!ora` | Current time |

---
## 🔗 Quick Links

| Resource | Link |
|----------|------|
| 📋 **Official Forum** | https://forum.ynm.hu/c/ynm-go/13 |
| 💻 **Development** | https://git.ynm.hu/Markus/YnM-Go |
| ⚙️ **Admin Web UI** | https://ynm-go.ynm.hu |
| 📊 **Bot Uptime Monitor** | http://uptime.ynm.hu |
| 🔌 **Bots & Plugins** | https://bot.ynm.hu |

---

### Quick Navigation

- **Getting Started?** → [Official Forum](https://forum.ynm.hu/c/ynm-go/13)
- **Contributing Code?** → [Development Repository](https://git.ynm.hu/Markus/YnM-Go)
- **Managing Bots?** → [Admin Dashboard](https://ynm-go.ynm.hu)
- **Check Status?** → [Uptime Status](http://uptime.ynm.hu)

---
## 📝 Developer Information

**Developed by:** Markus (YnM.hu)  
📧 **Email:** [markus@ynm.hu](mailto:markus@ynm.hu)  
🌐 **Website:** https://ynm.hu  
📋 **Copyright:** 2012-2025 – All rights reserved.
