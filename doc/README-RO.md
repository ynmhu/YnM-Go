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

Un bot IRC puternic și modular scris în Go cu sistem de plugin. Conceput pentru medii auto-găzduite, consum redus de resurse și personalizare maximă.

---

## 🌍 Suport & Linkuri Oficiale

### 🇭🇺 Maghiară
- **Forum:** https://forum.ynm.hu/c/ynm-go/13
- **Dezvoltare:** https://git.ynm.hu/Markus/YnM-Go

### 🇷🇴 Română
- **Forum:** https://forum.ynm.hu/c/ynm-go/13
- **Dezvoltare:** https://git.ynm.hu/Markus/YnM-Go

### 🇬🇧 Engleză
- **Forum:** https://forum.ynm.hu/c/ynm-go/13
- **Dezvoltare:** https://git.ynm.hu/Markus/YnM-Go

> **Notă:** Proiectul este acum menținut de Markus. Suportul este oferit exclusiv pe forum oficial.

---

## ▶️ Demo live — încearcă-l

**[https://demo.ynm.hu](https://demo.ynm.hu)** — autentificare cu
utilizatorul `demo`, parola `demo` (fără înregistrare), activează botul
demo și testează pluginurile live în canalul `#YnM-Go` de pe LiberaChat
(nick `YnM-Go-Demo`). Rulează un singur demo comun, maximum 30 de minute,
apoi se oprește singur și își șterge datele temporare. Sunt active doar
pluginuri sigure (`!help`, `!quote`, `!nevnap`, `!horoszkop`, `!lista`,
`!szavazas`, `!fordit`, `!lang hu|ro|en`); comenzile periculoase (ssh,
restart, update etc.) sunt oprite, iar demo-ul nu are acces la sistemul
YnM de producție. Pagina demo este în HU/RO/EN (implicit: engleză).

## 🆕 Noutăți (2026-12-27 – 2026-12-28)

O rundă mare de dezvoltare de două zile, totul live în producție pe rețeaua YnM:

### 🤖 Rețea multi-bot / slave — integrată complet în bot

Un bot principal YnM-Go gestionează **boți child (slave) pe alte rețele
IRC** (Undernet, Dalnet, Libera, … până la 10–20 de rețele). Child-ul doar
se conectează și redirecționează printr-un socket Unix local (`0600`);
botul principal verifică permisiunile și comutatoarele de pluginuri și
procesează fiecare comandă, iar răspunsul se întoarce prin child pe rețeaua
lui — botul principal nu vorbește niciodată direct cu utilizatorii de pe o
rețea slave. Ghid complet: [MULTIBOT.md](../MULTIBOT.md), config exemplu:
`YnMConfig/slaves.example.yaml`.

- **Permisiuni scoped** — rol efectiv = max(global, server-global,
  channel). Un drept MOD în `#Magyar` pe Undernet nu valorează nimic pe
  Dalnet, iar drepturile YnM-IRC nu se scurg într-un canal cu același nume
  pe altă rețea. Drepturile scoped VIP/MOD/ADMIN/OWNER se dau din panou
  (🤖 Multi-bot) per utilizator YnM sau hostmask. `!o`/`!h` MOD+, `!v` VIP+.
- **Login pe alte rețele** — privat `login <user> <parolă>` către child;
  sesiunea e legată de acel bot/rețea + host, cu `remember_host: true`
  hostul se leagă de cont. Nick-ul singur nu identifică pe nimeni. Login în
  canal refuzat, parola nu se loghează, rate limit 5 eșecuri / 10 min.
  `!whoami`, `logout`.
- **Away + silence la master offline** — dacă botul principal cade,
  slave-urile rămân online cu nick neschimbat, setează AWAY
  `YnM-Go is OFFLINE - Can't get any commands` și nu procesează **nicio**
  comandă până revine masterul (detectare prin ruperea socketului, zero
  polling; AWAY se șterge automat la reconectare).
- **Comutatoare per bot / per canal** — pluginuri și comenzi activabile per
  slave și per canal (comutatorul de canal câștigă față de cel de bot, cel
  de comandă față de plugin). SASL, NickServ, server password, Undernet X,
  TLS și limbă per bot.
- **Heartbeat uptime slave** — fiecare slave se înregistrează automat pe
  pagina publică de uptime (uptime.ynm.hu) și trimite heartbeat la fiecare
  minut (nick, server, online/offline, tip `YnM-Go Slave`, versiune,
  runtime), deci slave-urile apar lângă botul principal; cheia per-bot e
  stocată 0600 sub `data/.ynm_bot/`, IP-urile interne nu ies, la oprire
  se trimite heartbeat offline.
- **Health ping master↔slave** — masterul trimite heartbeat `ping` la
  60 s, slave-ul răspunde `pong`; doar 3 minute de tăcere totală închid o
  conexiune blocată (un singur log, fără spam, slave-ul se reconectează
  singur). Health check-ul nu citește niciodată din conexiunea vie, deci
  nu mai poate omorî slave-uri sănătoase.
- API-ul de panou multi-bot e doar loopback (`127.0.0.1:4467`); secretele
  nu se întorc niciodată în panou, doar indicatoare `has_*_password`.

### 💬 Reply mode, denial-once, protecție history

- **Reply mode** — fiecare utilizator alege cum răspunde botul:
  `!replymode private|notice|channel` (alias `!reply`, `!valaszmod`), și
  din panou: **Profil → Bot Reply Mode**. Implicit mesaj privat. Comenzile
  sensibile (login, schimbare parolă) răspund mereu privat; chatul/XP/
  saluturile rămân în canal. Pe rețele slave child-ul livrează răspunsul.
- **Denial once** — utilizatorul fără rol primește **o singură dată**
  răspunsul „ai nevoie de rol VIP/MOD”, după aceea botul ignoră toate
  comenzile lui. Doar **hostul** (`*!*@host`) se salvează în baza de date
  (`denial_notices`, scope per bot/rețea), niciodată nick-ul. Acordarea
  unui rol sau un `login` privat reușit șterge intrarea imediat; expiră
  după 24 de ore. Funcționează pe botul principal și pe slave-uri.
- **Protecție history-replay** — mesajele vechi retrimise de server la
  join (batch CHATHISTORY / `server-time` vechi) sunt aruncate înainte de
  orice plugin, deci un vechi `!kapu nyit` nu se mai execută după restart.
  Pe servere fără taguri IRCv3 există o fereastră de protecție de 10 secunde.

### 🖥️ Panou, limbă, pluginuri

- **Comutatoare plugin on/off în panou** (🔌 Pluginuri, admin/owner): 68 de
  comutatoare, salvate în config, active după restartul botului. Pluginurile
  de bază (API, control, help) sunt protejate.
- **Sincronizare limbă panou ↔ bot** — alegerea HU/RO/EN în panou schimbă
  instant limba implicită a botului prin API, fără restart; `!lang hu|ro|en`
  personal o suprascrie. Implicit engleză.
- **`!help` după rol** — generat din pluginuri, doar comenzile nivelului
  tău, privat, `!help <comandă>` cu detalii; 83 comenzi + 15 aliasuri.
- **Audit permisiuni** — `!kell`/`!info`/`!jf` minim VIP; comenzi
  periculoase (`!restart`, `!die`, `!ssh`, `!service`) doar owner/admin,
  impus și pentru comenzi venite de pe slave.

### 🎬 Cereri de filme și automatizare media

- **`!kell <titlu> <an>`** — căutare după titlu maghiar prin Seerr/TMDB +
  Radarr cu scoruri; un singur rezultat clar = cerere + descărcare automată
  (doar dublaj/subtitrare maghiară, max 1080p, max 3 GB, niciodată conținut
  adult), rezultate multiple = listă top 3. Descărcarea ajunge în folderul
  de categorie potrivit, pe discul cu cel mai mult spațiu liber.
- **Finalizare automată** — cererile în așteptare verificate la fiecare
  minut; când filmul apare în bibliotecă cererea se finalizează singură și
  solicitantul e notificat o dată în canalul original. PIN-ul e vizibil
  doar cât cererea e în așteptare; `!ok <PIN>` finalizare manuală.
- **Transmission watcher** — anunțuri descărcare nouă/finalizată
  (`!transmission`), titluri adulte filtrate.
- **Gardă spațiu disc** — avertizare seara la ≥95%, alertă critică + pauză
  descărcări pe disc plin la ≥98%, fără ștergeri.
- **Copyright watch** — verificare AcoustID + ID3 + nume fișier la muzică
  nouă, doar alertă, nu șterge (`!jogvedelem`).

### 📈 Monitorizare, API, diverse

- **Integrare Uptime Kuma** — botul interoghează pagina de status la 30 s,
  alertează `#YnM` cu motivul după 2 heartbeat-uri offline consecutive și
  anunță recuperarea; `!uptime` arată toate monitoarele.
- **API public bot-uptime** — înregistrare bot (`POST /api/register`, cheia
  afișată o dată, stocată hash) și heartbeat; pagina publică arată nick,
  server, online/offline, tip/versiune bot și contor uptime live — fără
  nume de canale sau date interne.
- **Citat zilnic** — 500 de sfaturi unice Muse & YnM în maghiară
  (emoționale și amuzante), postate în fiecare dimineață la **07:30
  Europe/Bucharest** în `#Magyar`, rotite fără repetare timp de 500 de
  zile; `!quote` / `!idezet` arată citatul de azi. Și slave-urile îl pot
  posta pe rețeaua lor (`daily_quote_channels` per bot, ex. Undernet
  `#pestiek`).
- **REST API** — status/uptime/statistici, auth, canale/utilizatori/
  dashboard, comutatoare plugin, limbă, gestionare multi-bot; endpointuri
  admin cu token, rate limit și headere de securitate.
- **XP / statistici** — `!xp`, `!rank`, `!topxp`, `!stats`, `!ranks`,
  anunțuri level-up, statistici web cu grafice și graf social
  „cine vorbește cu cine”.
- **Anunțuri join/restart** — motiv detaliat de restart doar în canalul
  admin; celelalte canale și Discord primesc doar `Online <ora>`.
  Decorația `∿∿🤖∿∿` doar la începutul mesajului, configurabil per canal.
- **Curățenie de securitate** — niciun secret în repo: configurile reale,
  baza de date, logurile și binarul slave sunt git-ignored; configurile
  exemplu conțin doar placeholder `CHANGE_ME`; secretele monitor/webhook
  se citesc din environment sau din fișiere ignorate sub `data/.ynm_bot/`.

## 📦 Implementare Docker

### Cerințe de Sistem
- **Port API:** 2525 (implicit)
- **Mapare port:** `8585:2525` (gazdă:container)

### Imagini Docker

```bash
# GitHub Container Registry
ghcr.io/ynmhu/ynm-go:latest

# YnM Git Registry
git.ynm.hu/markus/ynm-go:latest
```

> **Sfat:** Pentru producție, utilizează tag-uri de versiune (ex: `:2026-01-07`). Pentru testare, `:latest` este adecvat.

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

## ⚙️ Instalare & Compilare

### Clonare și Compilare

```bash
# Clonează repository-ul
git clone https://git.ynm.hu/Markus/YnM-Go.git
cd YnM-Go

# Descarcă dependențele
go mod tidy

# Compilează botul
go build -o YnM-Go
```

### Configurare

```bash
# Navighează în directorul de configurare
cd YnMConfig

# Copiază configurația implicită
cp example-ynm.yaml ynm.yaml

# Editează configurația
nano ynm.yaml
```

#### Puncte Importante de Configurare

| Secțiune | Descriere |
|----------|-----------|
| **Conexiune IRC** | Server, Port, NickName, UserName, RealName |
| **NickServ** | NickservBotnick, NickservNick, NickservPass |
| **SASL/TLS** | SASL, SASLUser, SASLPass, TLS, TLSCert, TLSKey |
| **Consolă** | Console (canal jurnal), ConsoleKey (parolă) |
| **Plugin-uri** | Opțiuni `true/false` pentru a activa/dezactiva funcții |
| **Baze de date** | LogDir, data_dir, seen_db, SmsDBPath |
| **Programare** | Ping, Joke, Nevnap, topic_update_interval |

### Pornește Botul

```bash
./YnM-Go
```

---

## 🎯 Plugin-uri Disponibile

### 🛡️ Admin & Gestionare Permisiuni
- Comenzi admin – gestionare permisiuni, VOICE/OP autometic
- Atribuire modul automată

### 📺 Plugin-uri Media
- **Recomandări Media** – sugerează filme/seriale încărcate recent
- **Monitor Încărcare Media** – detectează încărcări noi via webhook-uri Jellyfin
- **Cereri Media** – utilizatorii pot solicita filme/seriale ("kell" și "keresek")
- **Confirmare Încărcare** – marchează cererile ca finalizate
- **Ștergere Cerere** – comandă admin pentru eliminarea cererilor
- **Info Media** – căutare și informații detaliate despre conținut
- **Urmărire Activitate Media** – statistici și monitorizare utilizare

### 🎮 Jocuri
- **Tamagotchi** – crește un animal digital via IRC (!tama)
- **Tic-Tac-Toe** – joc interactiv bazat pe IRC

### 📰 Informații & Căutare
- **Căutare IMDB** – informații despre filme/seriale (!imdb)
- **Căutare TMDb** – date detaliate via API
- **Info YouTube** – extragere date video
- **Recomandator Film Aleatoriu** – după țară sau popularitate
- **Cititor RSS** – monitorizare HunTorrent și alte feed-uri

### ⚡ Funcții Utilizator
- **Plugin Seen** – urmărește ultimul mesaj al utilizatorului
- **Sistem XP** – niveluri bazate pe activitate
- **Cititor Mail** – acces poștă via IRC
- **Glume Zilei** – umor aleatoriu sau zilei
- **Notificator Zile Onomastice** – anunțuri zilei
- **Tamagotchi** – simulare îngrijire animal

### 🌐 Rețea & Sistem
- **Comenzi Shell** – !ssh, !nmap, !dns, !ip
- **Plugin Ping** – verificare accesibilitate gazdă
- **Monitor Brute Force** – monitorizare `/var/log/auth.log`
- **Integrare Fail2Ban** – blocare IP automată
- **Monitor Servicii** – urmărire disponibilitate port și servicii
- **Monitor Resurse** – monitorizare CPU, memorie, load

### 🤖 Inteligență Artificială & Altele
- **Integrare ChatGPT** – răspunsuri AI via IRC
- **Vreme** – integrare OpenWeatherMap sau wttr.in
- **Horoscop** – horoscop zilei
- **Plugin Learn** – predă răspunsuri personalizate (!learn)
- **Git API** – informații repository și commit
- **Suport Webhook** – notificări push
- **WebAuth** – autentificare web pentru comenzi IRC
- **Autotopic** – actualizări topic automată
- **Releu IRC** – reflectă mesaje pe alte rețele
- **SASL & TLS** – conexiuni securizate

---

## 📁 Structura Directoarelor

```
YnM-Go/
├── data/              # Baze de date și date
│   ├── admins.json
│   ├── movies.db
│   ├── xp.db
│   ├── seen.db
│   ├── sent_dates.json
│   └── ...
├── logs/              # Fișiere jurnal
├── YnMConfig/         # Fișiere configurare
│   ├── ynm.yaml       # Configurație principală
│   ├── media.yaml
│   ├── xp.yaml
│   └── ...
├── YnM/               # Module bot nucleu
├── YnMIrC/            # Protocol IRC
├── YnMPlugins/        # Plugin-uri
├── YnMModuls/         # Module
└── main.go            # Punct de intrare
```

---

## 🔧 Exemplu de Configurare

```yaml
# ════════════════════════════════════════
# Setări Bază IRC
# ════════════════════════════════════════

Server: "192.168.0.150"
Port: "6667"
TLSPort: "6697"
TLS: true

NickName: "YnM-Go"
UserName: "YnM"
RealName: "Markus Lajos"

# ════════════════════════════════════════
# Autentificare NickServ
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
# Canale & Sistem
# ════════════════════════════════════════

Console: "#YnM"
Channels:
  - "#Help"
  - "#Magyar"

LogDir: "./logs"
data_dir: "./data"
ReconOnDiscon: "60s"

# ════════════════════════════════════════
# Activare Plugin-uri (true/false)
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
# Integrare Jellyfin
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
# Programare
# ════════════════════════════════════════

NevnapReggel: "07:30"
JokeSendTime: "08:00"
SzekelyhonInterval: 120m

media_ajanlat:
  channel: "#Magyar"
  time: "21:35"

# ════════════════════════════════════════
# API-uri & Chei
# ════════════════════════════════════════

openai:
  api_key: "sk-..."

weather:
  weatherAPIKey: "..."
  defaultLocation: "Budapest"
```

---

## 📊 Comenzi Personalizate

| Comandă | Descriere |
|---------|-----------|
| `!help` | Afișează mesajul de ajutor |
| `!whoami` | Arată nivelul permisiuni utilizator |
| `!uptime` | Timp funcționare bot |
| `!status` | Status sistem |
| `!chatgpt <text>` | Răspuns AI |
| `!imdb <film>` | Informații film |
| `!yt <link>` | Info YouTube |
| `!tama` | Joc Tamagotchi |
| `!vicc` | Glumă zilei |
| `!ssh <gazdă> <port>` | Verificare port SSH |
| `!nmap <gazdă>` | Scanare rețea |
| `!ip <gazdă>` | Informații IP |
| `!dns <domeniu>` | Căutare DNS |
| `!ora` | Oră curentă |

---
## 🔗 Linkuri Rapide

| Resursa | Link |
|---------|------|
| 📋 **Forum Oficial** | https://forum.ynm.hu/c/ynm-go/13 |
| 💻 **Dezvoltare** | https://git.ynm.hu/Markus/YnM-Go |
| ⚙️ **Interfață Admin Web** | https://ynm-go.ynm.hu |
| 📊 **Monitorul de Disponibilitate Boti** | http://uptime.ynm.hu |
| 🔌 **Boti și Plugin-uri** | https://bot.ynm.hu |

---

### Navigare Rapidă

- **Abia începi?** → [Forum Oficial](https://forum.ynm.hu/c/ynm-go/13)
- **Vrei să contribui la cod?** → [Depozit Dezvoltare](https://git.ynm.hu/Markus/YnM-Go)
- **Vrei să gestionezi boti?** → [Panou de Control Admin](https://ynm-go.ynm.hu)
- **Vrei să verifici starea?** → [Stare Disponibilitate](http://uptime.ynm.hu)

---
## 📝 Informații Dezvoltator

**Dezvoltat de:** Markus (YnM.hu)  
📧 **Email:** [markus@ynm.hu](mailto:markus@ynm.hu)  
🌐 **Website:** https://ynm.hu  
📋 **Copyright:** 2012-2025 – Toate drepturile rezervate.
