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

# YnM-Go-Demo — demo.ynm.hu

Élesítve 2026-12-29, Márkus jóváhagyásával. Egy közös, elszigetelt
YnM-Go-Demo példány, amit bárki aktiválhat legfeljebb 30 percre;
a bot a LiberaChat `#YnM-Go` szobájában tesztelhető pluginokkal.

## Működés

- https://demo.ynm.hu — EN/HU/RO landing, publikus státusz + visszaszámlálás;
  alapértelmezett nyelv angol, támogatott böngészőnyelv (HU/RO/EN) felismerésével,
  a kézi nyelvváltás egy évig cookie-ban mentődik és felülírja a böngészőnyelvet
- Belépés: egyszerű nyilvános **demo / demo** (felhasználónév/jelszó),
  az oldalon kiírva, regisztráció és Authentik nem kell
  (2026-12-29 este átállítva Authentikről Márkus kérésére)
  - `POST /login` JSON, constant-time ellenőrzés, aláírt session cookie
    (HttpOnly, Secure, SameSite=Lax, 2 óra); aláíró kulcs szerveroldalon
    `/var/lib/ynm-go-demo/session.key` (0600, ynm-demo), nem kerül gitbe
  - `POST /logout` törli a cookie-t
  - Sikertelen belépés rate limit: max 10 / 10 perc IP-nként, utána 429
- Aktiválás/deaktiválás csak érvényes demo sessionnel (különben 401);
  aktiválási próbálkozás limit marad: max 10 / 10 perc IP-nként (429)
- Egy aktív demo egyszerre; starter mindenkinél `demo`, deaktiválni csak
  az indító session (state-ben csak a session-id hash-e van) vagy ugyanaz
  az IP tud; legacy, session-hash nélküli startert átállásként bármely
  demo session deaktiválhat
- 30 perc után szerveroldali leállás (vezérlő + systemd `RuntimeMaxSec=1800`),
  ideiglenes adatok törlése, 30 perc lehűlés csak az indító IP-címére
  (nincs user-alapú lehűlés, hogy a közös `demo` ne blokkoljon mindenkit)
- IP meghatározás: nginx CT100-on Cloudflare realip
  (`/etc/nginx/snippets/cloudflare-real-ip.conf` + CF IPv6 tartományok),
  így `X-Real-IP` a valódi kliens; IPv6 cím /64-re normalizálva
- Tesztelhető parancsok a szobában: `!help !quote !nevnap !horoszkop
  !lista !szavazas !fordit !lang` (válasz alapból privátban)

## Izoláció

- Külön felhasználó `ynm-demo`, külön munkakönyvtár `/var/lib/ynm-go-demo/run`,
  minden aktiváláskor frissen generált config titok nélkül
- Éles config/session/token/adatbázis nincs benne; monitor/uptime
  heartbeat env-vel kikapcsolva
- Csak biztonságos plugin-allowlist (`demo-ynm.yaml`); ssh/nmap/service/
  restart/update/számla/film/WhatsApp/Discord/Telegram stb. kikapcsolva
- systemd sandbox: ProtectSystem=strict, ProtectHome, PrivateTmp/Devices,
  NoNewPrivileges, MemoryMax 256M, CPUQuota 50%, TasksMax 64
- nftables (`/etc/nftables.d/ynm-go-demo.nft`, uid 999): új kapcsolat
  belső hálózatra tiltva, internet mehet; DNS nyilvános (1.1.1.1)
- Vezérlő: Python stdlib, CT105 :4477; `X-Real-IP`-t csak CT100/localhost
  felől fogad el, Authentik fejléceket az nginx továbbra is ürít;
  sudo csak a demo unit start/stop-ra
- Nginx CT100: nincs `auth_request`/Authentik outpost, minden útvonal a
  vezérlőre proxyzik; Certbot sorok a vhostban megmaradtak

## Fájlok / telepítés

- `controller.py`, `demo-ynm.yaml`, `xp.yaml`, `resolv.conf`,
  `ynm-go-demo.service`, `ynm-go-demo-controller.service`,
  `ynm-go-demo.sudoers`, `ynm-go-demo.nft`, `demo.ynm.hu.nginx`
- Telepítés CT105: `sudo bash install.sh` (backup `/root/backups/ynm-go-demo-*`)
- Bot binary másolat: `/usr/local/lib/ynm-go-demo/YnM-Go` — bot frissítéskor
  újra kell másolni (install.sh megteszi), éles botot nem érinti
- CT100: vhost `/etc/nginx/sites-available/demo.ynm.hu`, Let's Encrypt
  cert lejárat 2027-03-29, automatikus megújítás
- Authentik oldalon a régi `YnM Go Demo` proxy provider (pk 12) és
  `ynm-go-demo` application már nem használt; törlésük külön koordinált lépés

## Ellenőrzött (2026-12-29 este, demo/demo átállás)

- Publikus oldal/státusz 200 HU/RO/EN, demo/demo belépési adat kiírva,
  Authentik/regisztrációs link nincs az oldalon
- Session nélkül aktiválás/deaktiválás 401 (nincs Authentik redirect),
  rossz jelszó 401, demo/demo belépés 200 + cookie
  (HttpOnly/Secure/SameSite=Lax/Max-Age=7200), kijelentkezés után 401,
  újra belépés működik
- Futó legacy demo (starter `markus`) mellett sessionnel aktiválás 409,
  `can_deactivate: true` (legacy átállás); a futó demót nem állítottuk le
- Login rate limit éles vezérlőn fix IP-vel: 10×401 után 429, helyes
  jelszóval is 429, másik IP-ről belépés megy; aktiválási limit:
  10×409 után 429. Publikus https felől a teszt kliens egress IP-je
  kérésenként rotált, ezért ott a limit nem gyűlt egy IP-re
- Helyi integrációs teszt mockolt systemd-vel: teljes
  aktiválás/deaktiválás ciklus, más session/IP deaktiválás 403,
  ugyanaz az IP / indító session deaktiválhat, legacy deaktiválás,
  IP-cooldown csak indító IP-t blokkol, hamisított cookie 401
- Korábbi ellenőrzések (Authentik-korszak): aktiválás → bot csatlakozott
  LiberaChat #YnM-Go, `!quote !nevnap !lista` válaszolt; `!ssh`
  jogmegtagadás; deaktiválás után run könyvtár üres; LAN elérés demo
  felhasználóból blokkolva; éles YnM-Beta bot érintetlen

## Nyitott / tudnivaló

- Teljes éles aktiválás→deaktiválás ciklus az átállás után még nem futott,
  mert a legacy demo épp futott (lejárat után bárki tesztelheti demo/demo-val)
- `!ido` időjárás demo-ban API kulcs nélkül nem megy, ezért nincs az oldalon
- Jog nélküli parancs után a bot denial-once némítást ad (meglévő YnM-Go
  viselkedés), demo DB minden aktiváláskor törlődik
- A demo/demo belépés nyilvános: bárki aktiválhat, az egy közös demót
  egyszerre egyvalaki használja, utána az indító IP-je 30 percet vár
