<div align="center">

# 🤖 YnM-Go

### A modern, modular IRC bot written in Go

**Web panel · REST API · Jellyfin media integration · Discord & Telegram bridges · Docker-ready**

[![Go](https://img.shields.io/badge/Go-1.25+-00ADD8?logo=go&logoColor=white)](https://go.dev)
[![Docker](https://img.shields.io/badge/Docker-ready-2496ED?logo=docker&logoColor=white)](#-quick-start-with-docker)
[![License](https://img.shields.io/badge/License-Apache%202.0-blue.svg)](LICENSE)
[![Website](https://img.shields.io/badge/Website-ynm--go.ynm.hu-2ea44f)](https://ynm-go.ynm.hu)
[![Forum](https://img.shields.io/badge/Forum-forum.ynm.hu-orange)](https://forum.ynm.hu/c/ynm-go/13)

[🌐 Website](https://ynm-go.ynm.hu) ·
[🎬 Movie requests](https://ynm-go.ynm.hu/keresek) ·
[📋 Forum](https://forum.ynm.hu/c/ynm-go/13) ·
[🇭🇺 Magyar leírás](doc/README-HU.md) ·
[🇷🇴 Română](doc/README-RO.md) ·
[🇬🇧 English docs](doc/README-EN.md)

</div>

---

**YnM-Go** is a self-hosted IRC bot that goes far beyond classic channel
management. It runs your community's everyday automation — media library
announcements, movie requests, news feeds, quizzes, monitoring and alerts —
and exposes everything through a **web admin panel** and a **REST API**,
so you manage it from your browser, not from config files and party lines.

It powers the [YnM.hu](https://ynm.hu) community in production, bridges IRC
with Discord and Telegram, and talks to services like Jellyfin through their
official APIs.

## ✨ Highlights

| | |
|---|---|
| 🖥️ **Web admin panel** | Users, channels, topics, modes, bans, bot control, logs and database — with light/dark theme, mobile-friendly. Live demo: [ynm-go.ynm.hu](https://ynm-go.ynm.hu) |
| 🎬 **Jellyfin media integration** | New movies & episodes announced automatically via the Jellyfin API, playback activity, search, recommendations and a public [movie request list](https://ynm-go.ynm.hu/keresek) with PIN approval — requests are even auto-completed when the title appears in the library |
| 🔌 **REST API & webhooks** | Full API for status, users, channels and control; incoming webhooks forwarded to IRC/Discord (monitoring alerts, SMART disk warnings, …) |
| 💬 **Multi-platform bridges** | IRC ⇄ Discord ⇄ Telegram message relay |
| 📰 **News & forum feeds** | RSS and Discourse forum announcements posted to your channels |
| 🛡️ **Roles & audit log** | Built-in global/channel roles (owner, admin, mod, VIP), permission system and full audit tracking — see [PERMISSIONS](doc/PERMISSIONS.md) |
| 🎲 **Community fun** | Quiz game, XP/levels, jokes, horoscope, name days, seen, weather, IMDb/YouTube info and more |
| 📈 **Monitoring** | Uptime, disk SMART, host/resource monitoring with channel alerts |
| 🐳 **Docker native** | One-command deployment, tiny footprint, SQLite storage — no external database needed |

## 💪 How it compares

| Feature | Eggdrop | Sopel | **YnM-Go** |
|---------|:-------:|:-----:|:----------:|
| Web admin panel | ❌ | ❌ | ✅ Built-in |
| REST API | ❌ | ⚠️ Basic | ✅ Complete |
| Docker support | ⚠️ Hacky | ✅ | ✅ Native |
| Role-based access | ⚠️ TCL scripts | ⚠️ Python plugins | ✅ Built-in |
| Audit logging | ❌ | ❌ | ✅ Full tracking |
| Media integration (Jellyfin) | ❌ | ❌ | ✅ API-based |
| Discord / Telegram bridge | ❌ | ⚠️ Plugins | ✅ Built-in |
| Performance | Single-threaded | Python | Go concurrency |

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

### Configuration at a glance

| Section | What it controls |
|---------|------------------|
| IRC connection | Server, port, nick, username, realname, TLS |
| NickServ / SASL | Authentication with services |
| Channels | Auto-join list, console/log channel |
| Plugins | `enable_*` switches for every feature |
| Media (Jellyfin) | `jellyfin_url` + API token — no database access needed |
| Web / API | Panel backend port, webhook listener |
| Databases | SQLite files under `data/` |

> 🔒 Keep your `ynm.yaml` private — it contains passwords and API tokens.
> The repository only ships `example-ynm.yaml` with placeholders.

## 💬 Selected commands

| Command | Description |
|---------|-------------|
| `!help` | List available commands |
| `!info <title>` | Movie/series info from the media library |
| `!film` | Random movie recommendation |
| `!kell <title> <year>` | Request a movie (appears on the [request list](https://ynm-go.ynm.hu/keresek)) |
| `!ok <PIN>` | Approve a completed movie request |
| `!hirek` | Latest news |
| `!seen <nick>` | When a user was last seen |
| `!xp` | Your XP / level |
| `!nevnap` | Today's name days |
| `!ping` | Bot responsiveness check |

## 📚 Documentation

- 🇬🇧 [English](doc/README-EN.md) · 🇭🇺 [Magyar](doc/README-HU.md) · 🇷🇴 [Română](doc/README-RO.md)
- 🔐 [Permission system](doc/PERMISSIONS.md)
- 📋 [Community forum](https://forum.ynm.hu/c/ynm-go/13)

## 🔗 Links

| Resource | Link |
|----------|------|
| 🌐 Website & web panel | https://ynm-go.ynm.hu |
| 🎬 Movie request list | https://ynm-go.ynm.hu/keresek |
| 📋 Forum | https://forum.ynm.hu/c/ynm-go/13 |
| 💻 Source (YnM Git) | https://git.ynm.hu/markus/YnM-Go |
| 🐙 Source (GitHub mirror) | https://github.com/ynmhu/YnM-Go |
| 🏠 YnM platform | https://ynm.hu |

## 📄 License

Licensed under the [Apache License 2.0](LICENSE).

---

<div align="center">

**Developed by Markus** · [markus@ynm.hu](mailto:markus@ynm.hu) · [ynm.hu](https://ynm.hu)

© 2012–2026 YnM — Made with ❤️ for the IRC community

</div>
