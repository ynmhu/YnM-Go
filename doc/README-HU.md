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

Egy erőteljes, moduláris IRC bot Go-ban, plugin rendszerrel. Önhosztolt környezetekhez tervezve, alacsony erőforrás-felhasználással és maximális testreszabási lehetőséggel.

---

## 🌍 Támogatás & Hivatalos Linkek

### 🇭🇺 Magyar
- **Fórum:** https://forum.ynm.hu/c/ynm-go/13
- **Fejlesztés:** https://git.ynm.hu/Markus/YnM-Go

### 🇷🇴 Română
- **Forum:** https://forum.ynm.hu/c/ynm-go/13
- **Dezvoltare:** https://git.ynm.hu/Markus/YnM-Go

### 🇬🇧 English
- **Forum:** https://forum.ynm.hu/c/ynm-go/13
- **Development:** https://git.ynm.hu/Markus/YnM-Go

> **Megjegyzés:** A projektet innentől kezdve Markus fejleszti. Segítségért kizárólag a hivatalos fórumon nyújtunk támogatást.

---

## ▶️ Élő demo — próbáld ki

**[https://demo.ynm.hu](https://demo.ynm.hu)** — belépés felhasználónév
`demo`, jelszó `demo` (regisztráció nem kell), aktiváld a demo botot és
teszteld a pluginokat élőben a LiberaChat `#YnM-Go` szobájában
(`YnM-Go-Demo` nick). Egyszerre egy közös demo fut legfeljebb 30 percig,
utána magától leáll és az ideiglenes adatai törlődnek. Csak biztonságos
pluginok mennek (`!help`, `!quote`, `!nevnap`, `!horoszkop`, `!lista`,
`!szavazas`, `!fordit`, `!lang hu|ro|en`); a veszélyes parancsok (ssh,
restart, update stb.) ki vannak kapcsolva, a demo nem fér hozzá az éles
YnM rendszerhez. A demo oldal HU/RO/EN nyelvű (alapértelmezés: angol).

## 🆕 Újdonságok (2026-12-27 – 2026-12-28)

Két napos nagy fejlesztési kör, minden élesben fut az YnM hálózaton:

### 🤖 Multi-bot / slave hálózat — teljesen a botba építve

Egy fő YnM-Go bot kezel **child (slave) botokat más IRC hálózatokon**
(Undernet, Dalnet, Libera, … akár 10–20 hálózat). A child csak csatlakozik
és Unix socketon (`0600`) továbbít; a jogot, plugin-kapcsolókat és
parancsokat a fő bot ellenőrzi/feldolgozza, a válasz a childon megy vissza
a saját hálózatán — a fő bot sosem szól közvetlenül a slave hálózat
felhasználóihoz. Teljes leírás: [MULTIBOT.md](../MULTIBOT.md), példa config:
`YnMConfig/slaves.example.yaml`.

- **Scoped jogosultság** — effektív jog = max(global, server-global,
  channel). Undernet `#Magyar` MOD jog Dalneten semmit nem ér, YnM IRC jog
  nem szivárog át azonos nevű szobába másik hálózaton. Scoped
  VIP/MOD/ADMIN/OWNER jog panelben adható (🤖 Multi-bot) YnM userre vagy
  hostmaskra. `!o`/`!h` MOD+, `!v` VIP+.
- **Bejelentkezés másik hálózaton** — privátban `login <user> <jelszó>` a
  child botnak; session csak arra a bot/hálózat + hostra szól,
  `remember_host: true` esetén a host a fiókhoz kötődik. Nick önmagában
  sosem azonosít. Csatornában login tiltva, jelszó nem logolódik, rate
  limit 5 hiba / 10 perc. `!whoami`, `logout`.
- **Master-offline away + silence** — fő bot leállásakor a slave online
  marad változatlan nickkel, AWAY üzenete
  `YnM-Go is OFFLINE - Can't get any commands`, és **semmilyen parancsot
  nem dolgoz fel**, amíg a master vissza nem tér (socket-szakadás
  érzékelés, nulla polling terhelés; visszatéréskor AWAY magától törlődik).
- **Botonkénti / csatornánkénti kapcsolók** — plugin és parancs slave
  botonként és csatornánként kapcsolható (csatorna kapcsoló erősebb a bot
  szintűnél, parancs kapcsoló a pluginnál). SASL, NickServ, server
  password, Undernet X, TLS, nyelv botonként állítható.
- **Slave uptime heartbeat** — minden slave induláskor regisztrál a
  nyilvános uptime oldalon (uptime.ynm.hu) és percenként heartbeatet küld
  (nick, szerver, online/offline, `YnM-Go Slave` típus, verzió, futási
  idő), így a slave botok is látszanak a fő bot mellett; per-bot kulcs
  0600 joggal `data/.ynm_bot/` alatt, belső IP nem kerül ki, leálláskor
  offline heartbeat megy.
- **Master↔slave health ping** — a master 60 mp-enként `ping`
  heartbeatet küld, a slave `pong`-gal válaszol; csak 3 perc teljes csend
  után záródik a beragadt kapcsolat (egyszeri log, spam nélkül, slave
  magától újracsatlakozik). A health check sosem olvas az élő
  kapcsolatról, így nem ölheti meg az egészséges slave-et.
- Multi-bot panel API csak loopback (`127.0.0.1:4467`); titok sosem jön
  vissza panelre, csak `has_*_password` jelzés.

### 💬 Reply mode, denial-once, history védelem

- **Reply mode** — minden felhasználó választja, hogyan válaszoljon a bot:
  `!replymode private|notice|channel` (alias `!reply`, `!valaszmod`),
  panelben is: **Profil → Bot Reply Mode**. Alapértelmezés privát üzenet.
  Érzékeny parancsok (login, jelszócsere) mindig privátban válaszolnak;
  sima csevegés/XP/üdvözlés csatornában marad. Slave hálózaton a child bot
  kézbesíti a választ a választott módban.
- **Denial once** — jog nélküli felhasználó **egyszer** kap „ehhez VIP/MOD
  jog kell” választ, utána a bot semmilyen parancsára nem válaszol. Csak a
  **hoszt** (`*!*@host`) kerül adatbázisba (`denial_notices`, bot/hálózat
  scope-pal), név nem, nickváltással nem kerülhető meg. Jogadás vagy
  sikeres privát `login` azonnal törli a listából és a bot újra válaszol;
  24 óra után magától lejár. Fő boton és slave-eken is működik.
- **History-replay védelem** — belépéskor a szerver által visszaküldött
  régi üzeneteket (CHATHISTORY batch / régi `server-time`) a bot minden
  plugin előtt eldobja, így régi `!kapu nyit` sosem fut le újra restart
  után. Tag nélküli szerveren belépés után 10 mp védőablak van.

### 🖥️ Panel, nyelv, pluginok

- **Plugin ki/be kapcsoló panelben** (🔌 Pluginok, admin/owner): 68
  kapcsoló, configba mentődik, bot újraindítás után lép érvénybe. Védett
  pluginok (API, control, help) webről nem kapcsolhatók ki.
- **Panel ↔ bot nyelvszinkron** — panelen HU/RO/EN választás azonnal
  átállítja a bot közös alapnyelvét API-n, újraindítás nélkül; egyéni
  `!lang hu|ro|en` felülírja. Alapértelmezés angol.
- **Jog alapján `!help`** — pluginokból generálva, csak a saját szint
  parancsai, privátban érkezik, `!help <parancs>` részletekkel;
  83 parancs + 15 alias.
- **Jogosultság audit** — `!kell`/`!info`/`!jf` VIP minimum; veszélyes
  parancsok (`!restart`, `!die`, `!ssh`, `!service`) owner/admin szinten,
  slave-ről érkezve is kikényszerítve.

### 🎬 Filmkérés és média automatizálás

- **`!kell <cím> <év>`** — magyar cím keresés Seerr/TMDB + Radarr
  pontozással; egyetlen egyértelmű találat automatikusan kérés + letöltés
  (csak magyar szinkron/felirat, max 1080p, max 3 GB, felnőtt tartalom
  soha), több találatnál top 3 lista. Letöltés a megfelelő kategóriamappába
  (`f` új film, `r` régi, `m` magyar, `n` animáció) a legtöbb szabad
  hellyel rendelkező lemezre.
- **Automatikus teljesítés** — függő kérések percenként ellenőrizve; film
  megjelenésekor a kérés magától teljesül, kérő egyszer értesítést kap az
  eredeti csatornában. PIN csak függőben látszik; `!ok <PIN>` kézi
  teljesítés.
- **Transmission watcher** — új/befejezett letöltés bejelentése
  (`!transmission`), felnőtt címek szűrve.
- **Lemez telítettség őr** — ≥95% esetén esti figyelmeztetés, ≥98% esetén
  azonnali riasztás és tele lemezre töltés szüneteltetése, törlés nélkül.
- **Copyright watch** — AcoustID ujjlenyomat + ID3 + fájlnév ellenőrzés új
  zenéknél, csak jelzés, nem töröl (`!jogvedelem`).

### 📈 Monitorozás, API, egyéb

- **Uptime Kuma integráció** — bot 30 mp-enként lekérdezi a státuszoldalt,
  2 egymás utáni offline heartbeat után indokkal riaszt `#YnM`-be,
  helyreállást is jelez; `!uptime` minden monitort mutat.
- **Publikus bot-uptime API** — bot regisztráció (`POST /api/register`,
  kulcs egyszer látszik, hash tárolással) és heartbeat; nyilvános oldalon
  nick, szerver, online/offline, bot típus/verzió, élő uptime számláló —
  szobanév és belső adat nélkül.
- **Napi idézet** — 500 egyedi magyar Muse & YnM tanács (érzelmes és
  vicces vegyesen), minden reggel **07:30-kor (Europe/Bucharest)** a
  `#Magyar` szobába, 500 napig ismétlés nélkül rotálva; `!quote` /
  `!idezet` a mai idézetet adja. Slave bot is kiteheti a saját hálózatán
  (botonként `daily_quote_channels`, pl. Undernet `#pestiek`).
- **REST API** — státusz/uptime/statisztika, auth, csatornák/felhasználók/
  dashboard, plugin kapcsolók, nyelv, multi-bot kezelés; admin végpontok
  tokennel, rate limit és security headerek.
- **XP / statisztika** — `!xp`, `!rank`, `!topxp`, `!stats`, `!ranks`,
  level-up bejelentések, web statisztika grafikonokkal és
  „ki kivel beszél” social graph.
- **Join/restart bejelentések** — részletes restart indok csak admin
  csatornában; többi szoba és Discord csak `Online <idő>`. Dekoráció
  `∿∿🤖∿∿` csak üzenet elején, YAML-ban csatornánként választható.
- **Biztonsági takarítás** — repóban nincs titok: valós config, adatbázis,
  log és slave bináris git-ignored; example configokban csak `CHANGE_ME`
  placeholder; monitor/webhook titok env-ből vagy `data/.ynm_bot/` alatti
  ignored fájlból olvasódik.

## 📦 Docker Futtatás

### Rendszerkövetelmények
- **API port:** 2525 (alapértelmezés)
- **Port mapping:** `8585:2525` (host:container)

### Docker Image-ek

```bash
# GitHub Container Registry
ghcr.io/ynmhu/ynm-go:latest

# YnM Git Registry
git.ynm.hu/markus/ynm-go:latest
```

> **Tipp:** Produkció esetén verzió tag-et használj (pl. `:2026-01-07`), teszt esetén a `:latest` megfelelő.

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

## ⚙️ Telepítés & Build

### Klónozás és Felépítés

```bash
# Repository klónozása
git clone https://git.ynm.hu/Markus/YnM-Go.git
cd YnM-Go

# Függőségek letöltése
go mod tidy

# Bot fordítása
go build -o YnM-Go
```

### Konfigurálás

```bash
# Konfigurációs mappa megnyitása
cd YnMConfig

# Alapértelmezés másolása
cp example-ynm.yaml ynm.yaml

# Szerkesztés
nano ynm.yaml
```

#### Wichtig Konfigurációs Pontok

| Szekció | Leírás |
|---------|--------|
| **IRC Kapcsolat** | Server, Port, NickName, UserName, RealName |
| **NickServ** | NickservBotnick, NickservNick, NickservPass |
| **SASL/TLS** | SASL, SASLUser, SASLPass, TLS, TLSCert, TLSKey |
| **Console** | Console (log csatorna), ConsoleKey (jelszó) |
| **Pluginok** | `true/false` opciók az egyes funkciók kikapcsolásához |
| **Adatbázisok** | LogDir, data_dir, seen_db, SmsDBPath |
| **Ütemezés** | Ping, Joke, Nevnap, topic_update_interval |

### Bot Indítása

```bash
./YnM-Go
```

---

## 🎯 Elérhető Pluginek

### 🛡️ Admin & Jogosultságkezelés
- Admin parancsok – jogosultságkezelés, automatikus VOICE/OP
- Automatikus módok beállítása

## IRC bot – Aktív pluginek listája

* 🛡️ Admin parancsok – jogosultságkezelés, automatikus VOICE/OP
* 📺 Médiaajánló – legfrissebb film/sorozat ajánlása
* ⏫ Médiafeltöltés figyelő – Jellyfin webhook alapján
* ✏️ Média kérés – felhasználói igények kezelése, „kell” és „keresek”
* ✅ Feltöltés visszaigazolás – kérések teljesítése
* 🗑️ Média kérés törlése – admin parancs
* 🔎 Média információ – keresés és részletes adatok
* 🤖 Tamagotchi játék – saját IRC kisállat gondozása (!tama)
* ❌⭕ X és 0 játék – fejlett interaktív játék IRC-n
* 🤣 Napi vicc – véletlenszerű vagy napi poénok
* 👀 Seen plugin – felhasználók utolsó üzenetének nyilvántartása
* 📰 RSS olvasó – HunTorrent vagy más feedek automatikus figyelése
* 🔍 IMDB kereső – film/sorozat információk címből (!imdb)
* 🎬 TMDb kereső – részletes film/sorozat/színész API integráció (fejlesztés alatt)
* 🍿 Random film ajánló – ország vagy népszerűség alapján válogatva
* ✉️ Mail olvasó – IRC-n keresztül hozzáférhető e-mail doboz
* ⛅ Időjárás – OpenWeatherMap vagy wttr.in integráció
* 🎂 Névnap értesítő – napi névnapok küldése reggelente
* ⌨️ Shell parancsok – előre meghatározott biztonságos parancsok (!ssh, !nmap, !dns, !ip)
* 🖥️ Resource monitor – CPU, memória, load figyelése és SQLite-ba mentés
* 🔴 Push értesítések – webhook események fogadása (pl. Jellyfin down)
* 🛠️ Szolgáltatásfigyelés – portok és szolgáltatások online állapotának követése
* 📡 Ping plugin – !ping / !pong parancsok és host elérhetőség
* 🧠 ChatGPT – mesterséges intelligencia válaszok IRC-n keresztül
* ⚡ XP rendszer – aktivitás alapú szintlépés és motivációs rendszer
* 📅 Óra / idő – pontos idő küldése (!ora)
* 🧠 Debug plugin – teszteléshez és hibafigyeléshez használható
* 📦 Tanuló plugin – !learn parancs egyedi válaszok tanítására
* 🌍 DNS / IP info – domain vagy IP cím alapján információ (!dns, !ip)
* 🦠 BruteForce figyelő – `/var/log/auth.log` valós idejű brute force ellenőrzés
* 🔁 IRC relay – üzenetek tükrözése másik IRC hálózatba
* 📬 Info/help – !help és !info parancsok válaszai
* 📹 YouTube információ – link alapján: cím, hossz, like szám, stb.
* 🔐 WebAuth – webes hitelesítés engedélyezése IRC parancsokhoz
* 🔄 Autotopic – automatikus topic frissítés a console csatornán
* 🛎️ Service Manager – szolgáltatás menedzsment parancsok (!service)
* 🛡️ Fail2Ban integráció – automatikus IP-tiltás logok alapján
* 🔁 Cycle plugin – csatorna cycle viselkedés ha nincs @ a nicknél
* 📊 Média aktivitás követés – médiafájlok használati statisztikáinak figyelése
* 🗓️ Média feltöltés dátumkövetés – sent_dates.json alapú követés
* 🔑 ConsoleKey – konzolcsatorna jelszóval védett parancsok
* ✉️ SMTP küldés – e-mail küldés/SMTP integráció (mail plugin)
* 🗂️ Git API interakció – commitok és repo információk lekérése IRC-n keresztül
* 🌐 Undernet / X-service integráció – más IRC hálózatokhoz való kapcsolódás és X-service kezelés
* 🔐 SASL autentikáció – IRC SASL login támogatás
* 🧪 Experimental (X) plugin – kísérleti/fejlesztés alatt álló funkciók engedélyezése
---

## 📁 Könyvtárszerkezet

```
YnM-Go/
├── data/              # Adatbázisok és adatok
│   ├── admins.json
│   ├── movies.db
│   ├── xp.db
│   ├── seen.db
│   ├── sent_dates.json
│   └── ...
├── logs/              # Naplófájlok
├── YnMConfig/         # Konfigurációs fájlok
│   ├── ynm.yaml       # Fő konfiguráció
│   ├── media.yaml
│   ├── xp.yaml
│   └── ...
├── YnM/               # Fő bot modulok
├── YnMIrC/            # IRC protokoll
├── YnMPlugins/        # Plugin-ek
├── YnMModuls/         # Modul-ok
└── main.go            # Belépési pont
```

---

## 🔧 Konfigurációs Példa

```yaml
# ════════════════════════════════════════
# IRC Alapbeállítások
# ════════════════════════════════════════

Server: "192.168.0.150"
Port: "6667"
TLSPort: "6697"
TLS: true

NickName: "YnM-Go"
UserName: "YnM"
RealName: "Markus Lajos"

# ════════════════════════════════════════
# NickServ Bejelentkezés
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
# Csatornák & Rendszer
# ════════════════════════════════════════

Console: "#YnM"
Channels:
  - "#Help"
  - "#Magyar"

LogDir: "./logs"
data_dir: "./data"
ReconOnDiscon: "60s"

# ════════════════════════════════════════
# Pluginek Aktiválása (true/false)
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
# Jellyfin Integráció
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
# Ütemezés
# ════════════════════════════════════════

NevnapReggel: "07:30"
JokeSendTime: "08:00"
SzekelyhonInterval: 120m

media_ajanlat:
  channel: "#Magyar"
  time: "21:35"

# ════════════════════════════════════════
# API-k & Kulcsok
# ════════════════════════════════════════

openai:
  api_key: "sk-..."

weather:
  weatherAPIKey: "..."
  defaultLocation: "Budapest"
```

---

## 📊 Egyedi Parancsok

| Parancs | Leírás |
|---------|--------|
| `!help` | Súgó megjelenítése |
| `!whoami` | Jogosultság szint kiírása |
| `!uptime` | Bot felüli ideje |
| `!status` | Rendszer állapota |
| `!chatgpt <szöveg>` | AI válasz |
| `!imdb <film>` | Film információ |
| `!yt <link>` | YouTube info |
| `!tama` | Tamagotchi játék |
| `!vicc` | Napi vicc |
| `!ssh <host> <port>` | SSH port ellenőrzés |
| `!nmap <host>` | Hálózati scan |
| `!ip <host>` | IP információ |
| `!dns <domain>` | DNS lookup |
| `!ora` | Pontos idő |

---
## 🔗 Gyorsított Linkek

| Erőforrás | Link |
|----------|------|
| 📋 **Hivatalos Fórum** | https://forum.ynm.hu/c/ynm-go/13 |
| 💻 **Fejlesztés** | https://git.ynm.hu/Markus/YnM-Go |
| ⚙️ **Admin Webes Felület** | https://ynm-go.ynm.hu |
| 📊 **Botok Rendelkezésre Állása** | http://uptime.ynm.hu |
| 🔌 **Botok és Pluginok** | https://bot.ynm.hu |

---

### Gyors Navigáció

- **Most kezdesz?** → [Hivatalos Fórum](https://forum.ynm.hu/c/ynm-go/13)
- **Kódot szeretnél közreműködtetni?** → [Fejlesztési Tár](https://git.ynm.hu/Markus/YnM-Go)
- **Botokat szeretnél kezelni?** → [Admin Irányítópult](https://ynm-go.ynm.hu)
- **Szeretnéd ellenőrizni az állapotot?** → [Uptime Státusz](http://uptime.ynm.hu)

---

## 📝 Fejlesztő Információ

**Fejlesztette:** Markus (YnM.hu)  
📧 **Email:** [markus@ynm.hu](mailto:markus@ynm.hu)  
🌐 **Weboldal:** https://ynm.hu  
📋 **Szerzői jog:** 2012-2026 – Minden jog fenntartva.
