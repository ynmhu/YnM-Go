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

# YnM-Go Multi-bot

Egy fő YnM-Go bot (YnM IRC) kezel child botokat más IRC szervereken
(Undernet, Dalnet, Libera, … akár 10–20 hálózat). A child csak csatlakozik és
továbbít Unix socketon; a jogot, plugin-kapcsolókat és parancsokat a fő bot
ellenőrzi/feldolgozza, a válasz/mode a childon megy vissza.

## Beállítás

Slave bináris forrásból (gitben nincs bináris):

```bash
go build -o YnMModuls/slaves/slave ./YnMModuls/slaves
```

- Fő bot: `YnMConfig/ynm.yaml` → `enable_botmanager: true`,
  `botmanager.config_path: "YnMConfig/slaves.yaml"`.
- Child botok: `YnMConfig/slaves.yaml` (példa: `slaves.example.yaml`) vagy
  panel → **🤖 Multi-bot** (admin/owner). Panel mentés YAML-ba ír, titkokat
  nem mutat vissza; üres titokmező a régi értéket tartja meg.
- Botonként: nick, username, realname, network, server, port, TLS, nyelv,
  csatornák, plugin/parancs kapcsolók bot- és csatornaszinten,
  server password, SASL, NickServ, Undernet X.
- Csatorna lehet egyszerű (`- "#Magyar"`) vagy objektum
  (`name/enabled/key/plugins/commands`).
- Panel API csak loopback: `127.0.0.1:4467`, kívülről nem elérhető.
- Napi idézet slave-re: botonként `daily_quote_channels: ["#pestiek"]`
  (panelben is beállítható). Reggel 07:30-kor (Europe/Bucharest) a fő bot
  átadja a napi Muse & YnM idézetet, a slave írja ki a saját hálózatán.
  A csatorna szerepeljen a bot `channels` listájában is.

## Jogosultság

Effektív jog = a három szint maximuma:

1. **Global** — `users.role` (panel Users): minden szerveren, minden szobában.
   Markus owner: bárhol `!o` opolja magát.
2. **Server-global** — scoped jog csatorna nélkül: csak azon az egy
   bot/szerveren, annak minden szobájában.
3. **Channel** — scoped jog csatornával: csak azon a szerveren, csak abban
   a szobában. Pl. Undernet `#Magyar` MOD jog Dalneten/Liberán nem érvényes,
   és YnM IRC `#Magyar` jog sem szivárog át másik hálózat `#Magyar` szobájába.

Scoped jog panelben adható (Multi-bot oldal alja) YnM felhasználónévre vagy
hostmaskra: VIP / MOD / ADMIN / OWNER. `!o`/`!h` MOD+, `!v` VIP+.

## Bejelentkezés / host

Másik hálózaton (pl. Underneten `csibesz` nick) privátban a child botnak:

```
login Markus <jelszó>
```

Csatornában login nem fogadott el, jelszó nem logolódik. Sikeres login után
session csak arra a bot/hálózatra + hostra szól, és `remember_host: true`
esetén a host mentődik a Markus fiókhoz — legközelebb host alapján is
ugyanaz a globális jog jár. `!whoami` megmutatja az itteni jogot,
`logout` privátban kiléptet.

Nick önmagában soha nem azonosít másik hálózaton: csak session vagy
fiókhoz kötött host.

## Biztonság

- Master↔child Unix socket `0600`, csak beállított+engedélyezett bot,
  csak saját kapcsolatán beszélhet a fő bottal.
- Fő botot/hostot vezérlő parancsok childról tiltva
  (`!restart`, `!die`, `!reload`, `!update`, `!service`, `!ssh`, …).
- Privát plugin parancsok childról nem továbbítódnak (login/logout/help/
  whoami kivétel), mert több plugin közvetlenül a fő botról válaszolna.
- Child config JSON `0600`, indítás után törlődik; titok panel API válaszban
  sosem szerepel, csak `has_*_password` jelzés.
- Login rate limit: 5 hiba / 10 perc / bot+host.

## Teszt

Kikapcsolt példa botot panelben engedélyezz, Start, nézd a státuszt és a
child joinját, privát `login`, majd csatornában `!whoami` és `!o`.
Stop panelből vagy `!bot stop <név>` a fő botnál (admin/owner).

## Reply mode / denial once / away / history

- **Reply mode**: a felhasználó `!replymode private|notice|channel`
  paranccsal vagy panel Profil → Bot Reply Mode alatt választja, hogyan
  válaszoljon a bot (alap: privát). Slave hálózaton a child bot kézbesíti
  a választ a választott módban; a fő bot nem küld közvetlenül a slave
  hálózat felhasználóinak. Érzékeny parancsok mindig privátban válaszolnak.
- **Denial once**: jog nélküli parancsra a bot egyszer válaszol („ehhez
  VIP/MOD jog kell”), utána semmilyen parancsra nem válaszol annak a
  hosztnak (`*!*@host`, `denial_notices` tábla, bot-scope-pal, név nélkül).
  Jogadás vagy sikeres privát `login` azonnal törli a listából; 24 óra
  után lejár. Fő boton és slave-eken is él.
- **Master-offline away + silence**: fő bot leállásakor a slave online
  marad változatlan nickkel, AWAY üzenete
  `YnM-Go is OFFLINE - Can't get any commands`, parancsot nem dolgoz fel.
  Érzékelés Unix socket szakadásból (nincs polling terhelés), AWAY 10 mp
  türelmi idő után áll be, master visszatérésekor törlődik.
- **History-replay védelem**: CHATHISTORY batchben vagy régi
  `server-time`-mal érkező üzenetet a bot minden plugin előtt eldob, így
  régi parancs (pl. `!kapu nyit`) restart/belépés után nem fut le újra.
  Tag nélküli szerveren belépés után 10 mp védőablak van parancsnak
  látszó üzenetekre.
- **Uptime heartbeat**: minden slave induláskor regisztrál az
  uptime.ynm.hu nyilvános API-ján (`POST /api/register`), a per-bot
  kulcsot `data/.ynm_bot/uptime_api_key_<botnév>.txt` fájlban tárolja
  0600 joggal, és percenként heartbeatet küld (`POST /api/heartbeat`):
  nick, szerver, online/offline, `YnM-Go Slave` típus, verzió, futási
  idő. Így a slave botok is megjelennek az uptime.ynm.hu listájában a
  fő bot mellett. Ugyanaz a nick több hálózaton is regisztrálhat
  (nick + szerver pár egyedi). Belső IP nem kerül ki: az YnM IRC
  `irc.ynm.hu:6697` néven jelenik meg, más privát cím helyett a
  hálózat neve látszik. Érvénytelen kulcs esetén a slave
  újraregisztrál; leálláskor offline heartbeatet küld.
