#!/bin/bash
# ╔══════════════════════════════════════════════════════════
# ║                      YnM-Go IRC Bot
# ║        Modern, többhálózatos IRC-bot Go nyelven
# ╠══════════════════════════════════════════════════════════
# ║  Szerzői jog © 2025–2026 Márkus (markus@ynm.hu)
# ║
# ║  🌐 https://ynm.hu        – YnM főoldal
# ║  🤖 https://ynm-go.ynm.hu – Bot oldala és dokumentáció
# ║  🐳 https://bot.ynm.hu    – Docker verzió panelje
# ║  🧪 https://demo.ynm.hu   – Online demo
# ║  📊 https://uptime.ynm.hu – Bot uptime rangsor
# ║  💬 https://forum.ynm.hu  – Hivatalos fórum
# ║  🗂️ https://git.ynm.hu/markus/YnM-Go – Forráskód
# ║
# ║  Az YnM-Go rendszert Márkus építette és irányítja,
# ║  AI-asszisztens segítségével. Ember áll a rendszer mögött.
# ║
# ║  Minden jog fenntartva. A kód Márkus tulajdona;
# ║  terjesztése vagy módosítása csak a szerző írásos
# ║  engedélyével engedélyezett.
# ╚══════════════════════════════════════════════════════════

set -euo pipefail
SRC="$(cd "$(dirname "$0")" && pwd)"
TS="$(date +%Y%m%d-%H%M%S)"
BK="/root/backups/ynm-go-demo-$TS"
mkdir -p "$BK"
for f in /usr/local/lib/ynm-go-demo /etc/systemd/system/ynm-go-demo.service \
         /etc/systemd/system/ynm-go-demo-controller.service /etc/sudoers.d/ynm-go-demo; do
  [ -e "$f" ] && cp -a "$f" "$BK/" || true
done
echo "backup: $BK"
id ynm-demo >/dev/null 2>&1 || useradd --system --home-dir /var/lib/ynm-go-demo --shell /usr/sbin/nologin ynm-demo
mkdir -p /usr/local/lib/ynm-go-demo/templates /var/lib/ynm-go-demo/run
install -m 755 /home/ynm/YnM-Go/YnM-Go /usr/local/lib/ynm-go-demo/YnM-Go
install -m 644 "$SRC/controller.py" /usr/local/lib/ynm-go-demo/controller.py
install -m 644 "$SRC/resolv.conf" /usr/local/lib/ynm-go-demo/resolv.conf
install -m 644 "$SRC/demo-ynm.yaml" /usr/local/lib/ynm-go-demo/templates/demo-ynm.yaml
install -m 644 "$SRC/xp.yaml" /usr/local/lib/ynm-go-demo/templates/xp.yaml
install -m 644 "$SRC/ynm-go-demo.service" /etc/systemd/system/ynm-go-demo.service
install -m 644 "$SRC/ynm-go-demo-controller.service" /etc/systemd/system/ynm-go-demo-controller.service
install -m 440 "$SRC/ynm-go-demo.sudoers" /etc/sudoers.d/ynm-go-demo
visudo -cf /etc/sudoers.d/ynm-go-demo
chown -R ynm-demo:ynm-demo /var/lib/ynm-go-demo
chmod 750 /var/lib/ynm-go-demo
systemctl daemon-reload
systemctl enable --now ynm-go-demo-controller.service
systemctl is-active ynm-go-demo-controller.service
echo OK
# nft izoláció (uid-alapú LAN tiltás) — külön, kézzel ellenőrizve élesítve:
#   install -m 644 ynm-go-demo.nft /etc/nftables.d/ynm-go-demo.nft
#   include sor /etc/nftables.conf végére, majd: nft -f /etc/nftables.d/ynm-go-demo.nft
