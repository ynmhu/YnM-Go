#!/usr/bin/env python3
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

"""YnM-Go-Demo vezérlő — demo.ynm.hu

Egy közös, elszigetelt YnM-Go-Demo példány indítása/leállítása.
- Aktiválás csak egyszerű, nyilvános demo belépés után (demo/demo,
  aláírt session cookie; nincs Authentik, nincs regisztráció).
- Egy aktív demo egyszerre, max 30 perc (systemd RuntimeMaxSec is),
  utána adattörlés + 30 perc lehűlés az indító IP-címére.
- Deaktiválni csak az indító session, vagy ugyanaz az IP tud
  (legacy, session-hash nélküli indítót bármely demo session leállíthat).
Éles config/session/token/adatbázis nem kerül a demo környezetbe.
"""
import base64
import hashlib
import ipaddress
import hmac
import json
import os
import secrets
import shutil
import subprocess
import threading
import time
from http.cookies import SimpleCookie
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from urllib.parse import urlparse, parse_qs

BIND = ("0.0.0.0", 4477)
RUN_DIR = "/var/lib/ynm-go-demo/run"
STATE_FILE = "/var/lib/ynm-go-demo/state.json"
SESSION_KEY_FILE = "/var/lib/ynm-go-demo/session.key"
TEMPLATE_DIR = "/usr/local/lib/ynm-go-demo/templates"
UNIT = "ynm-go-demo.service"
MAX_SECONDS = 30 * 60
COOLDOWN_SECONDS = 30 * 60
SESSION_SECONDS = 2 * 60 * 60
COOKIE_NAME = "ynm_demo_session"
LANG_COOKIE_NAME = "ynm_demo_lang"
DEFAULT_LANG = "en"
SUPPORTED_LANGS = ("en", "hu", "ro")
DEMO_USERNAME = "demo"
DEMO_PASSWORD = "demo"  # nyilvános demo belépés, Márkus kérése
TRUSTED_SOURCES = {"192.168.0.10", "127.0.0.1"}  # CT100 nginx + localhost teszt

lock = threading.Lock()
attempts = {}        # ip -> [timestamps] aktiválás/deaktiválás
login_failures = {}  # ip -> [timestamps] sikertelen belépés
_session_key = None


def session_key():
    """Aláíró kulcs szerveroldali fájlból (0600), első indításkor generálva."""
    global _session_key
    if _session_key is not None:
        return _session_key
    key = None
    try:
        with open(SESSION_KEY_FILE, "rb") as f:
            raw = f.read().strip()
        key = bytes.fromhex(raw.decode())
        if len(key) < 32:
            key = None
    except Exception:
        key = None
    if key is None:
        key = secrets.token_bytes(32)
        os.makedirs(os.path.dirname(SESSION_KEY_FILE), exist_ok=True)
        fd = os.open(SESSION_KEY_FILE, os.O_WRONLY | os.O_CREAT | os.O_TRUNC, 0o600)
        try:
            os.write(fd, key.hex().encode())
        finally:
            os.close(fd)
    try:
        os.chmod(SESSION_KEY_FILE, 0o600)
    except Exception:
        pass
    _session_key = key
    return key


def _b64e(raw):
    return base64.urlsafe_b64encode(raw).decode().rstrip("=")


def _b64d(text):
    return base64.urlsafe_b64decode(text + "=" * (-len(text) % 4))


def make_session_cookie():
    now = int(time.time())
    payload = {"u": DEMO_USERNAME, "sid": secrets.token_hex(16),
               "iat": now, "exp": now + SESSION_SECONDS}
    body = _b64e(json.dumps(payload, separators=(",", ":")).encode())
    sig = _b64e(hmac.new(session_key(), body.encode(), hashlib.sha256).digest())
    return f"{body}.{sig}"


def parse_session(cookie_header):
    """Érvényes demo session payload, vagy None."""
    if not cookie_header:
        return None
    try:
        jar = SimpleCookie()
        jar.load(cookie_header)
        morsel = jar.get(COOKIE_NAME)
        if morsel is None:
            return None
        body, sig = morsel.value.split(".", 1)
        expected = _b64e(hmac.new(session_key(), body.encode(), hashlib.sha256).digest())
        if not hmac.compare_digest(sig, expected):
            return None
        payload = json.loads(_b64d(body))
        if payload.get("u") != DEMO_USERNAME:
            return None
        if not isinstance(payload.get("sid"), str) or not payload["sid"]:
            return None
        if int(payload.get("exp", 0)) <= int(time.time()):
            return None
        return payload
    except Exception:
        return None


def sid_hash(session):
    return hashlib.sha256(session["sid"].encode()).hexdigest()


def cookie_value(cookie_header, name):
    if not cookie_header:
        return None
    try:
        jar = SimpleCookie()
        jar.load(cookie_header)
        morsel = jar.get(name)
        return morsel.value if morsel is not None else None
    except Exception:
        return None


def browser_language(accept_language):
    """Első támogatott nyelv az Accept-Language fejlécből, q-érték szerint."""
    choices = []
    for index, part in enumerate((accept_language or "").split(",")):
        fields = [field.strip() for field in part.split(";")]
        if not fields or not fields[0]:
            continue
        lang = fields[0].lower().split("-", 1)[0]
        if lang not in SUPPORTED_LANGS:
            continue
        quality = 1.0
        for field in fields[1:]:
            if field.lower().startswith("q="):
                try:
                    quality = float(field[2:])
                except ValueError:
                    quality = 0.0
        if quality > 0:
            choices.append((-quality, index, lang))
    return min(choices)[2] if choices else None


def choose_language(explicit=None, saved=None, accept_language=None):
    """Nyelv: explicit választás > mentett választás > böngésző > angol."""
    for candidate in (explicit, saved):
        if candidate in SUPPORTED_LANGS:
            return candidate
    return browser_language(accept_language) or DEFAULT_LANG


def load_state():
    try:
        with open(STATE_FILE) as f:
            return json.load(f)
    except Exception:
        return {"starter": None, "started_at": 0, "ends_at": 0, "cooldowns": {}}


def save_state(st):
    os.makedirs(os.path.dirname(STATE_FILE), exist_ok=True)
    tmp = STATE_FILE + ".tmp"
    with open(tmp, "w") as f:
        json.dump(st, f)
    os.replace(tmp, STATE_FILE)


def unit_active():
    r = subprocess.run(["systemctl", "is-active", UNIT],
                       capture_output=True, text=True, timeout=10)
    return r.stdout.strip() == "active"


def systemctl(action):
    return subprocess.run(["sudo", "-n", "/usr/bin/systemctl", action, UNIT],
                          capture_output=True, text=True, timeout=30)


def prepare_run_dir():
    if os.path.isdir(RUN_DIR):
        shutil.rmtree(RUN_DIR)
    os.makedirs(os.path.join(RUN_DIR, "YnMConfig"))
    os.makedirs(os.path.join(RUN_DIR, "data"))
    os.makedirs(os.path.join(RUN_DIR, "logs"))
    shutil.copy(os.path.join(TEMPLATE_DIR, "demo-ynm.yaml"),
                os.path.join(RUN_DIR, "YnMConfig", "ynm.yaml"))
    shutil.copy(os.path.join(TEMPLATE_DIR, "xp.yaml"),
                os.path.join(RUN_DIR, "YnMConfig", "xp.yaml"))


def cleanup_run_dir():
    if os.path.isdir(RUN_DIR):
        shutil.rmtree(RUN_DIR, ignore_errors=True)
    os.makedirs(RUN_DIR, exist_ok=True)


def prune_cooldowns(st, now):
    # Csak IP-alapú lehűlés él tovább; a régi user:* kulcsok nem blokkolnak.
    st["cooldowns"] = {k: v for k, v in st.get("cooldowns", {}).items()
                       if k.startswith("ip:") and v > now}
    return st["cooldowns"]


def finalize(st, reason):
    """Demo vége: leállítás, adattörlés, IP-alapú lehűlés."""
    if unit_active():
        systemctl("stop")
    cleanup_run_dir()
    now = time.time()
    cds = prune_cooldowns(st, now)
    if st.get("starter_ip"):
        cds["ip:" + st["starter_ip"]] = now + COOLDOWN_SECONDS
    st["starter"] = None
    st["starter_ip"] = None
    st["starter_session_hash"] = None
    st["started_at"] = 0
    st["ends_at"] = 0
    st["last_reason"] = reason
    save_state(st)


def can_deactivate(st, session, ip):
    if session is None:
        return False
    starter_hash = st.get("starter_session_hash")
    if not starter_hash:
        # Legacy állapot (pl. Authentik-korszakbeli starter, session-hash
        # nélkül): átállásként bármely demo session deaktiválhat.
        return True
    return hmac.compare_digest(starter_hash, sid_hash(session)) \
        or st.get("starter_ip") == ip


def current_status(session=None, ip=None):
    with lock:
        st = load_state()
        active = unit_active()
        now = time.time()
        if active and st.get("ends_at") and now >= st["ends_at"]:
            finalize(st, "expired")
            active = False
        elif not active and st.get("starter"):
            finalize(st, "stopped")
        remaining = max(0, int(st["ends_at"] - now)) if active and st.get("ends_at") else 0
        return {
            "active": active,
            "remaining_seconds": remaining,
            "max_seconds": MAX_SECONDS,
            "starter": st.get("starter") if active else None,
            "channel": "#YnM-Go",
            "server": "irc.libera.chat",
            "nick": "YnM-Go-Demo",
            "logged_in": session is not None,
            "username": DEMO_USERNAME if session is not None else None,
            "can_deactivate": bool(active and can_deactivate(st, session, ip)),
        }


def watcher():
    while True:
        time.sleep(10)
        try:
            current_status()
        except Exception:
            pass


def rate_check(store, ip, limit=10, window=600):
    """True, ha az IP elérte a limitet az ablakban."""
    now = time.time()
    hist = [t for t in store.get(ip, []) if now - t < window]
    store[ip] = hist
    return len(hist) >= limit


PAGE = """<!DOCTYPE html>
<html lang="{lang}"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>YnM-Go-Demo — demo.ynm.hu</title>
<style>
:root{{--bg:#0d1117;--card:#161b22;--fg:#e6edf3;--muted:#8b949e;--acc:#2ea043;--acc2:#1f6feb;--bad:#f85149}}
@media(prefers-color-scheme:light){{:root{{--bg:#f6f8fa;--card:#fff;--fg:#1f2328;--muted:#59636e}}}}
*{{box-sizing:border-box}}body{{margin:0;font-family:system-ui,sans-serif;background:var(--bg);color:var(--fg)}}
.wrap{{max-width:820px;margin:0 auto;padding:20px 16px 48px}}
header{{display:flex;justify-content:space-between;align-items:center;gap:12px;flex-wrap:wrap}}
h1{{font-size:28px;margin:8px 0}}.muted{{color:var(--muted)}}
.card{{background:var(--card);border:1px solid rgba(128,128,128,.25);border-radius:14px;padding:18px;margin:16px 0}}
.dot{{display:inline-block;width:12px;height:12px;border-radius:50%;background:var(--bad);margin-right:8px}}
.dot.on{{background:var(--acc)}}#count{{font-size:34px;font-weight:700;font-variant-numeric:tabular-nums}}
button,a.btn{{display:inline-block;border:0;border-radius:10px;padding:12px 20px;font-size:16px;cursor:pointer;
 text-decoration:none;color:#fff;background:var(--acc);margin:6px 8px 6px 0}}
button.stop{{background:var(--bad)}}a.btn.alt,button.alt{{background:var(--acc2)}}
button:disabled{{opacity:.45;cursor:not-allowed}}
input{{display:block;width:100%;max-width:320px;margin:6px 0;padding:11px 12px;font-size:16px;
 border-radius:10px;border:1px solid rgba(128,128,128,.4);background:var(--bg);color:var(--fg)}}
label{{display:block;margin-top:10px;color:var(--muted);font-size:14px}}
code{{background:rgba(128,128,128,.18);padding:2px 7px;border-radius:6px}}
.lang a{{color:var(--muted);text-decoration:none;margin-left:10px}}.lang a.cur{{color:var(--fg);font-weight:700}}
#msg{{min-height:24px;margin-top:10px}}
</style></head><body><div class="wrap">
<header><h1>🤖 YnM-Go-Demo</h1>
<nav class="lang" aria-label="Language"><a href="?lang=en" class="{cen}">EN</a><a href="?lang=hu" class="{chu}">HU</a><a href="?lang=ro" class="{cro}">RO</a></nav></header>
<p>{intro}</p>
<div class="card">
 <div><span class="dot" id="dot"></span><strong id="state">{loading}</strong></div>
 <div id="count"></div>
 <p class="muted">{where}</p>
 <div id="loginbox">
  <h2>{logintitle}</h2>
  <p>{creds}</p>
  <label for="username">{username}</label>
  <input id="username" name="username" value="demo" autocomplete="username">
  <label for="password">{password}</label>
  <input id="password" name="password" type="password" value="demo" autocomplete="current-password">
  <button class="alt" id="loginbtn" onclick="login()">{login}</button>
 </div>
 <div id="loggedbox" style="display:none">
  <p><strong>{loggedin}</strong></p>
  <button class="alt" onclick="logout()">{logout}</button>
 </div>
 <div>
  <button id="start" onclick="act('activate')">{activate}</button>
  <button id="stop" class="stop" onclick="act('deactivate')">{deactivate}</button>
  <a class="btn alt" href="https://web.libera.chat/#YnM-Go" target="_blank" rel="noopener">{openchat}</a>
 </div>
 <div id="msg"></div>
</div>
<div class="card"><h2>{trytitle}</h2><p>{trytext}</p>
<p><code>!help</code> <code>!quote</code> <code>!nevnap</code> <code>!horoszkop</code> <code>!horoszkop Kos</code> <code>!lista</code>
<code>!szavazas</code> <code>!fordit</code> <code>!lang hu|ro|en</code></p></div>
<div class="card"><h2>{rulestitle}</h2><p>{rules}</p></div>
<p class="muted">{credit}</p>
</div>
<script>
let remaining=0,active=false,loggedIn=false,canDeactivate=false;
async function refresh(){{
 try{{const r=await fetch('/api/status');const s=await r.json();
  active=s.active;remaining=s.remaining_seconds;
  loggedIn=!!s.logged_in;canDeactivate=!!s.can_deactivate;
  document.getElementById('dot').className='dot'+(active?' on':'');
  document.getElementById('state').textContent=active?'{online}':'{offline}';
  document.getElementById('loginbox').style.display=loggedIn?'none':'';
  document.getElementById('loggedbox').style.display=loggedIn?'':'none';
  document.getElementById('start').disabled=active||!loggedIn;
  document.getElementById('stop').disabled=!active||!loggedIn||!canDeactivate;
 }}catch(e){{}}
}}
setInterval(()=>{{if(active&&remaining>0)remaining--;
 const m=String(Math.floor(remaining/60)).padStart(2,'0'),s=String(remaining%60).padStart(2,'0');
 document.getElementById('count').textContent=active?(m+':'+s):'';}},1000);
async function login(){{
 const msg=document.getElementById('msg');msg.textContent='…';
 try{{const r=await fetch('/login',{{method:'POST',headers:{{'Content-Type':'application/json'}},
   body:JSON.stringify({{username:document.getElementById('username').value,
                         password:document.getElementById('password').value}})}});
  const s=await r.json();
  msg.textContent=r.ok?'{loginok}':(s.error||r.status);
 }}catch(e){{msg.textContent=''+e;}}
 refresh();
}}
async function logout(){{
 const msg=document.getElementById('msg');
 try{{await fetch('/logout',{{method:'POST'}});msg.textContent='{logoutok}';}}
 catch(e){{msg.textContent=''+e;}}
 refresh();
}}
async function act(what){{
 const msg=document.getElementById('msg');msg.textContent='…';
 try{{const r=await fetch('/'+what,{{method:'POST'}});const s=await r.json();
  msg.textContent=(r.status===401)?'{loginrequired}':(s.message||s.error||r.status);
 }}catch(e){{msg.textContent=''+e;}}
 refresh();
}}
document.getElementById('password').addEventListener('keydown',e=>{{if(e.key==='Enter')login();}});
refresh();setInterval(refresh,15000);
</script></body></html>"""

TEXTS = {
    "hu": dict(
        intro="Próbáld ki az YnM-Go IRC botot élőben, a LiberaChat <b>#YnM-Go</b> szobájában. "
              "Aktiválás után a demo bot legfeljebb <b>30 percig</b> fut, utána magától leáll és az ideiglenes adatai törlődnek.",
        loading="Állapot betöltése…", online="Demo bot online", offline="Demo bot leállítva",
        where="Szerver: <b>irc.libera.chat</b> · Szoba: <b>#YnM-Go</b> · Nick: <b>YnM-Go-Demo</b>",
        logintitle="Demo belépés",
        creds="Nyilvános demo belépés, regisztráció nem kell — felhasználónév: <b>demo</b> · jelszó: <b>demo</b>",
        username="Felhasználónév", password="Jelszó",
        login="Belépés", logout="Kijelentkezés", loggedin="Belépve: demo",
        loginok="Sikeres belépés, most aktiválhatod a demót.",
        logoutok="Kijelentkeztél.",
        loginrequired="Előbb lépj be a demo/demo adatokkal.",
        activate="▶ Aktiválás (30 perc)", deactivate="■ Deaktiválás", openchat="Szoba megnyitása",
        trytitle="Mit tesztelhetsz a szobában?",
        trytext="A demo biztonságos pluginokkal fut. Írd be a szobába például:",
        rulestitle="Szabályok",
        rules="Egyszerre egy közös demo fut. Aktiválni a nyilvános demo belépés után lehet "
              "(felhasználónév: demo, jelszó: demo), regisztráció nem kell. "
              "Lejárat vagy deaktiválás után az indító IP-címére 30 perc lehűlés következik. "
              "Deaktiválni csak az indító, vagy ugyanarról az IP-címről lehet. "
              "A demo elszigetelt: nincs hozzáférése az éles YnM rendszerhez, számlákhoz, médiához vagy otthonvezérléshez. "
              "Veszélyes parancsok (ssh, restart, update stb.) ki vannak kapcsolva.",
        credit="Az YnM rendszert Márkus építette és irányítja, ember van mögötte, az AI csak segít. · "
               "<a href=\"https://ynm-go.ynm.hu\">ynm-go.ynm.hu</a> · <a href=\"https://forum.ynm.hu\">forum.ynm.hu</a>",
    ),
    "ro": dict(
        intro="Încearcă botul IRC YnM-Go live, în canalul <b>#YnM-Go</b> de pe LiberaChat. "
              "După activare, botul demo rulează cel mult <b>30 de minute</b>, apoi se oprește singur și datele temporare sunt șterse.",
        loading="Se încarcă starea…", online="Bot demo online", offline="Bot demo oprit",
        where="Server: <b>irc.libera.chat</b> · Canal: <b>#YnM-Go</b> · Nick: <b>YnM-Go-Demo</b>",
        logintitle="Autentificare demo",
        creds="Autentificare demo publică, fără înregistrare — utilizator: <b>demo</b> · parolă: <b>demo</b>",
        username="Utilizator", password="Parolă",
        login="Autentificare", logout="Deconectare", loggedin="Autentificat: demo",
        loginok="Autentificare reușită, acum poți activa demo-ul.",
        logoutok="Te-ai deconectat.",
        loginrequired="Autentifică-te mai întâi cu datele demo/demo.",
        activate="▶ Activare (30 min)", deactivate="■ Dezactivare", openchat="Deschide canalul",
        trytitle="Ce poți testa în canal?",
        trytext="Demo-ul rulează cu pluginuri sigure. Scrie în canal, de exemplu:",
        rulestitle="Reguli",
        rules="Rulează un singur demo comun odată. Activarea se face după autentificarea demo publică "
              "(utilizator: demo, parolă: demo), fără înregistrare. "
              "După expirare sau dezactivare, adresa IP care a pornit demo-ul are 30 de minute de pauză. "
              "Dezactivarea o poate face doar cel care a pornit demo-ul sau de la aceeași adresă IP. "
              "Demo-ul este izolat: nu are acces la sistemul YnM real, facturi, media sau controlul casei. "
              "Comenzile periculoase (ssh, restart, update etc.) sunt dezactivate.",
        credit="Sistemul YnM este construit și condus de Márkus, un om este în spatele lui, AI-ul doar ajută. · "
               "<a href=\"https://ynm-go.ynm.hu\">ynm-go.ynm.hu</a> · <a href=\"https://forum.ynm.hu\">forum.ynm.hu</a>",
    ),
    "en": dict(
        intro="Try the YnM-Go IRC bot live in the LiberaChat <b>#YnM-Go</b> channel. "
              "After activation the demo bot runs for at most <b>30 minutes</b>, then stops by itself and its temporary data is deleted.",
        loading="Loading status…", online="Demo bot online", offline="Demo bot stopped",
        where="Server: <b>irc.libera.chat</b> · Channel: <b>#YnM-Go</b> · Nick: <b>YnM-Go-Demo</b>",
        logintitle="Demo login",
        creds="Public demo login, no registration needed — username: <b>demo</b> · password: <b>demo</b>",
        username="Username", password="Password",
        login="Log in", logout="Log out", loggedin="Logged in: demo",
        loginok="Login successful, you can now activate the demo.",
        logoutok="You have logged out.",
        loginrequired="Log in first with the demo/demo credentials.",
        activate="▶ Activate (30 min)", deactivate="■ Deactivate", openchat="Open channel",
        trytitle="What can you test in the channel?",
        trytext="The demo runs with safe plugins only. Type in the channel, for example:",
        rulestitle="Rules",
        rules="One shared demo runs at a time. Activation works after the public demo login "
              "(username: demo, password: demo), no registration needed. "
              "After expiry or deactivation, the IP address that started the demo gets a 30-minute cooldown. "
              "Only the starter, or the same IP address, can deactivate. "
              "The demo is isolated: no access to the live YnM system, bills, media or home control. "
              "Dangerous commands (ssh, restart, update, etc.) are disabled.",
        credit="The YnM system is built and directed by Márkus, a human is behind it, the AI only helps. · "
               "<a href=\"https://ynm-go.ynm.hu\">ynm-go.ynm.hu</a> · <a href=\"https://forum.ynm.hu\">forum.ynm.hu</a>",
    ),
}


API_MESSAGES = {
    "en": {
        "logged_out": "Logged out.",
        "login_ok": "Login successful.",
        "activated": "Demo activated for 30 minutes: irc.libera.chat #YnM-Go",
        "deactivated": "Demo deactivated, temporary data deleted.",
        "login_required": "login required",
        "already_running": "demo already running",
        "not_running": "demo not running",
        "cooldown": "cooldown, wait {wait}s",
        "only_starter": "only the starter session or the same IP can deactivate",
        "invalid_login": "invalid username or password",
        "too_many_login": "too many login attempts",
        "too_many_attempts": "too many attempts",
        "start_failed": "start failed",
    },
    "hu": {
        "logged_out": "Kijelentkezve.",
        "login_ok": "Sikeres belépés.",
        "activated": "Demo aktiválva 30 percre: irc.libera.chat #YnM-Go",
        "deactivated": "Demo deaktiválva, adatok törölve.",
        "login_required": "belépés szükséges",
        "already_running": "a demo már fut",
        "not_running": "a demo nem fut",
        "cooldown": "lehűlés, várj {wait} mp-et",
        "only_starter": "csak az indító session vagy ugyanaz az IP deaktiválhat",
        "invalid_login": "hibás felhasználónév vagy jelszó",
        "too_many_login": "túl sok belépési próbálkozás",
        "too_many_attempts": "túl sok próbálkozás",
        "start_failed": "az indítás nem sikerült",
    },
    "ro": {
        "logged_out": "Te-ai deconectat.",
        "login_ok": "Autentificare reușită.",
        "activated": "Demo activat pentru 30 de minute: irc.libera.chat #YnM-Go",
        "deactivated": "Demo dezactivat, datele temporare au fost șterse.",
        "login_required": "autentificare necesară",
        "already_running": "demo-ul rulează deja",
        "not_running": "demo-ul nu rulează",
        "cooldown": "pauză, așteaptă {wait}s",
        "only_starter": "doar sesiunea care a pornit demo-ul sau aceeași adresă IP îl poate dezactiva",
        "invalid_login": "utilizator sau parolă incorectă",
        "too_many_login": "prea multe încercări de autentificare",
        "too_many_attempts": "prea multe încercări",
        "start_failed": "pornirea a eșuat",
    },
}


class Handler(BaseHTTPRequestHandler):
    server_version = "YnM-Go-Demo"

    def log_message(self, fmt, *args):
        pass

    def client_ip(self):
        ip = self.client_address[0]
        if ip in TRUSTED_SOURCES:
            # nginx X-Real-IP-t ír felül a valódi címmel (Cloudflare mögött
            # realip modullal); az X-Forwarded-For első eleme kliens által
            # hamisítható, ezért nem azt használjuk.
            real = self.headers.get("X-Real-IP", "").strip()
            xff = self.headers.get("X-Forwarded-For", "")
            if real:
                ip = real
            elif xff:
                ip = xff.split(",")[-1].strip()
        # IPv6 privacy címek egy /64-en belül rotálnak: az IP-alapú
        # limit/lehűlés kulcsa ezért /64-re normalizált.
        try:
            addr = ipaddress.ip_address(ip)
            if addr.version == 6:
                ip = str(ipaddress.ip_network(f"{ip}/64", strict=False).network_address)
        except ValueError:
            pass
        return ip

    def session(self):
        return parse_session(self.headers.get("Cookie", ""))

    def language(self, explicit=None):
        return choose_language(
            explicit=explicit,
            saved=cookie_value(self.headers.get("Cookie", ""), LANG_COOKIE_NAME),
            accept_language=self.headers.get("Accept-Language", ""),
        )

    def message(self, key, **values):
        return API_MESSAGES[self.language()][key].format(**values)

    def origin_ok(self):
        origin = self.headers.get("Origin", "")
        if not origin:
            return True
        return urlparse(origin).netloc == self.headers.get("Host", "")

    def send_json(self, code, obj, extra_headers=None):
        body = json.dumps(obj).encode()
        self.send_response(code)
        self.send_header("Content-Type", "application/json; charset=utf-8")
        self.send_header("Content-Length", str(len(body)))
        self.send_header("Cache-Control", "no-store")
        self.send_header("X-Content-Type-Options", "nosniff")
        for name, value in (extra_headers or []):
            self.send_header(name, value)
        self.end_headers()
        self.wfile.write(body)

    def read_json(self):
        try:
            length = int(self.headers.get("Content-Length", "0"))
        except ValueError:
            return None
        if length <= 0 or length > 4096:
            return None
        try:
            return json.loads(self.rfile.read(length).decode("utf-8"))
        except Exception:
            return None

    def do_GET(self):
        u = urlparse(self.path)
        if u.path == "/api/status":
            self.send_json(200, current_status(self.session(), self.client_ip()))
        elif u.path == "/authcheck":
            # Régi Authentik-korszakbeli útvonal: már csak a főoldalra visz.
            self.send_response(302)
            self.send_header("Location", "/")
            self.end_headers()
        elif u.path == "/":
            explicit_lang = parse_qs(u.query).get("lang", [None])[0]
            lang = self.language(explicit_lang)
            t = dict(TEXTS[lang])
            t.update(lang=lang, chu="cur" if lang == "hu" else "",
                     cro="cur" if lang == "ro" else "", cen="cur" if lang == "en" else "")
            body = PAGE.format(**t).encode()
            self.send_response(200)
            self.send_header("Content-Type", "text/html; charset=utf-8")
            self.send_header("Content-Length", str(len(body)))
            self.send_header("Cache-Control", "no-store")
            self.send_header("Content-Language", lang)
            self.send_header("Vary", "Accept-Language, Cookie")
            if explicit_lang in SUPPORTED_LANGS:
                self.send_header(
                    "Set-Cookie",
                    f"{LANG_COOKIE_NAME}={lang}; Path=/; Max-Age=31536000; "
                    "Secure; SameSite=Lax",
                )
            self.send_header("X-Content-Type-Options", "nosniff")
            self.end_headers()
            self.wfile.write(body)
        else:
            self.send_json(404, {"error": "not found"})

    def do_HEAD(self):
        self.send_response(200)
        self.send_header("Content-Type", "text/html; charset=utf-8")
        self.end_headers()

    def do_POST(self):
        u = urlparse(self.path)
        if u.path not in ("/login", "/logout", "/activate", "/deactivate"):
            self.send_json(404, {"error": "not found"})
            return
        if not self.origin_ok():
            self.send_json(403, {"error": "bad origin"})
            return
        ip = self.client_ip()
        if u.path == "/login":
            self.handle_login(ip)
        elif u.path == "/logout":
            clear = (f"{COOKIE_NAME}=; Path=/; Max-Age=0; "
                     "Expires=Thu, 01 Jan 1970 00:00:00 GMT; "
                     "HttpOnly; Secure; SameSite=Lax")
            self.send_json(200, {"message": self.message("logged_out")},
                           [("Set-Cookie", clear)])
        else:
            self.handle_action(u.path, ip)

    def handle_login(self, ip):
        data = self.read_json()
        if not isinstance(data, dict):
            self.send_json(400, {"error": "JSON body required"})
            return
        with lock:
            if rate_check(login_failures, ip, limit=10, window=600):
                self.send_json(429, {"error": self.message("too_many_login")})
                return
        username = data.get("username")
        password = data.get("password")
        if not isinstance(username, str):
            username = ""
        if not isinstance(password, str):
            password = ""
        user_ok = hmac.compare_digest(username.encode(), DEMO_USERNAME.encode())
        pass_ok = hmac.compare_digest(password.encode(), DEMO_PASSWORD.encode())
        if not (user_ok & pass_ok):
            with lock:
                login_failures.setdefault(ip, []).append(time.time())
            self.send_json(401, {"error": self.message("invalid_login")})
            return
        with lock:
            login_failures.pop(ip, None)
        cookie = (f"{COOKIE_NAME}={make_session_cookie()}; Path=/; "
                  f"Max-Age={SESSION_SECONDS}; HttpOnly; Secure; SameSite=Lax")
        self.send_json(200, {"message": self.message("login_ok"), "username": DEMO_USERNAME},
                       [("Set-Cookie", cookie)])

    def handle_action(self, path, ip):
        session = self.session()
        if session is None:
            self.send_json(401, {"error": self.message("login_required")})
            return
        now = time.time()
        with lock:
            hist = [t for t in attempts.get(ip, []) if now - t < 600]
            hist.append(now)
            attempts[ip] = hist
            if len(hist) > 10:
                self.send_json(429, {"error": self.message("too_many_attempts")})
                return
            st = load_state()
            if path == "/activate":
                if unit_active():
                    self.send_json(409, {"error": self.message("already_running")})
                    return
                if st.get("starter"):
                    finalize(st, "stopped")
                    st = load_state()
                cds = prune_cooldowns(st, now)
                if cds.get("ip:" + ip, 0) > now:
                    wait = int(cds["ip:" + ip] - now)
                    self.send_json(429, {"error": self.message("cooldown", wait=wait)})
                    return
                prepare_run_dir()
                r = systemctl("start")
                if r.returncode != 0:
                    cleanup_run_dir()
                    self.send_json(500, {"error": self.message("start_failed")})
                    return
                st["starter"] = DEMO_USERNAME
                st["starter_ip"] = ip
                st["starter_session_hash"] = sid_hash(session)
                st["started_at"] = now
                st["ends_at"] = now + MAX_SECONDS
                save_state(st)
                self.send_json(200, {"message": self.message("activated"),
                                     "remaining_seconds": MAX_SECONDS})
            else:  # deactivate
                if not unit_active():
                    self.send_json(409, {"error": self.message("not_running")})
                    return
                if not can_deactivate(st, session, ip):
                    self.send_json(403, {"error": self.message("only_starter")})
                    return
                finalize(st, "deactivated")
                self.send_json(200, {"message": self.message("deactivated")})


if __name__ == "__main__":
    os.makedirs(os.path.dirname(STATE_FILE), exist_ok=True)
    session_key()  # aláíró kulcs fájl létrehozása 0600 joggal, ha még nincs
    threading.Thread(target=watcher, daemon=True).start()
    ThreadingHTTPServer(BIND, Handler).serve_forever()
