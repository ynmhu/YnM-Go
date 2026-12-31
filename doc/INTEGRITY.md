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

# Integritás védelem / Integrity protection

Márkus kérése alapján (2026-12-29): a hivatalos YnM-Go telepítés
aláírt manifesttel indul. Ha a bináris vagy egy kritikus fájl az
aláírás után módosul, a bot **nem indul el**, világos hibával.
Panel fájl módosulása figyelmeztetést ad (napló + dashboard állapot),
de nem állítja meg a botot.

## Hogyan működik

- Ed25519 kulcspár. A **privát kulcs csak a szerveren van**
  (`/root/.config/ynm-go/integrity.key`, 0600, root), repóba soha nem kerül.
- A publikus kulcs: `data/integrity.pub`, az aláírt manifest:
  `data/integrity-manifest.json` (bináris + panel fájlok SHA-256).
- Induláskor a bot ellenőrzi az aláírást és a hasheket
  (`internal/integrity`, `main.go: verifyIntegrity`).
- Élesben systemd `ExecStartPre` root-owned ellenőrző is fut
  (`/usr/local/sbin/ynm-go-verify-integrity`), így a manifest
  törlése sem kerüli meg a védelmet.
- Nincs romboló csapda: módosítás esetén csak az indulás áll meg.

## Őszinte korlát

Aki letölti a forráskódot, ki tudja venni az ellenőrzést és újra
tudja fordítani — nyílt forrásnál ezt senki nem tudja megakadályozni.
A védelem azt adja, hogy a hivatalos telepítés nem babrálható
észrevétlenül, és csak a kulcs birtokosa tud aláírt kiadást készíteni.

## Új kiadás aláírása (root, CT105)

```bash
cd /home/ynm/YnM-Go
go build -o /usr/local/lib/ynm-go/ynm-integrity ./cmd/ynm-integrity
/usr/local/lib/ynm-go/ynm-integrity sign \
  -priv /root/.config/ynm-go/integrity.key \
  -out data/integrity-manifest.json \
  -bot-root /home/ynm/YnM-Go -panel-root /home/ynm/public_html
/usr/local/sbin/ynm-go-verify-integrity   # ellenőrzés
systemctl restart ynm-go
```

Ha elfelejted aláírni build után, a bot nem indul — ez szándékos.
Vészhelyzeti kikapcsolás (root): `systemctl edit ynm-go` és az
`ExecStartPre` sor felülírása, plusz a manifest átnevezése. Utána
írd alá újra rendesen.

---

EN: The official deployment starts with a signed manifest. A modified
binary refuses to start; panel changes warn. The private key lives only
on the server (0600, root), never in the repo. Source rebuilds can
remove the check — the guarantee is tamper-evidence for the official
install and that only the key holder can sign a release.
