// ╔══════════════════════════════════════════════════════════
// ║                      YnM-Go IRC Bot
// ║        Modern, többhálózatos IRC-bot Go nyelven
// ╠══════════════════════════════════════════════════════════
// ║  Szerzői jog © 2025–2026 Márkus (markus@ynm.hu)
// ║
// ║  🌐 https://ynm.hu        – YnM főoldal
// ║  🤖 https://ynm-go.ynm.hu – Bot oldala és dokumentáció
// ║  🐳 https://bot.ynm.hu    – Docker verzió panelje
// ║  🧪 https://demo.ynm.hu   – Online demo
// ║  📊 https://uptime.ynm.hu – Bot uptime rangsor
// ║  💬 https://forum.ynm.hu  – Hivatalos fórum
// ║  🗂️ https://git.ynm.hu/markus/YnM-Go – Forráskód
// ║
// ║  Az YnM-Go rendszert Márkus építette és irányítja,
// ║  AI-asszisztens segítségével. Ember áll a rendszer mögött.
// ║
// ║  Minden jog fenntartva. A kód Márkus tulajdona;
// ║  terjesztése vagy módosítása csak a szerző írásos
// ║  engedélyével engedélyezett.
// ╚══════════════════════════════════════════════════════════

package YnMIrC

import (
	"strings"
	"testing"
	"time"

	"git.ynm.hu/markus/YnM-Go/YnMConfig"
)

func gateClient() *Client {
	return &Client{
		config: &YnMConfig.Config{
			NickName:       "docker",
			ConsoleChannel: "#YnM",
			NickServLogin:  true,
		},
		channels: make(map[string]*Channel),
		nick:     "docker",
	}
}

func TestLoginGate(t *testing.T) {
	c := gateClient()
	// Login előtt: csak console engedélyezett, az is csak 001 után.
	if c.joinAllowedLocked("#YnM") {
		t.Fatal("001 előtt console sem mehet")
	}
	c.registered = true
	if c.joinAllowedLocked("#YnM") {
		t.Fatal("login-before-join: console sem mehet login előtt")
	}
	if c.joinAllowedLocked("#Magyar") {
		t.Fatal("login előtt #Magyar nem mehet")
	}
	// Sorba állítás login előtt.
	c.queueOrSendJoin("JOIN #Magyar", "#Magyar")
	c.queueOrSendJoin("JOIN #Magyar", "#Magyar")
	if len(c.pendingJoins) != 1 {
		t.Fatalf("pending dedup: %d", len(c.pendingJoins))
	}
	// Login kész után engedélyezett.
	c.authComplete = true
	if !c.joinAllowedLocked("#Magyar") {
		t.Fatal("login után #Magyar mehet")
	}
}

func TestLoginGateNoAuthAndAutoJoin(t *testing.T) {
	c := gateClient()
	c.config.NickServLogin = false
	c.registered = true
	if !c.joinAllowedLocked("#Magyar") {
		t.Fatal("azonosítás nélkül 001 után mehet")
	}
	c.config.NickServLogin = true
	c.config.AutoJoinWithoutLogin = true
	if !c.joinAllowedLocked("#Magyar") {
		t.Fatal("kifejezett AutoJoinWithoutLogin enged")
	}
}

func TestMarkRegisteredExactNick(t *testing.T) {
	c := gateClient()
	c.markRegistered("Docker")
	if c.GetNick() != "Docker" {
		t.Fatalf("valódi nick: %q", c.GetNick())
	}
	if !c.registered || c.authComplete {
		t.Fatal("001 után registered igen, auth még nem")
	}
}

// Reconnect után az Undernet X login flagjeinek resetelődniük kell,
// különben login nem megy ki újra és login-timeout loop lesz.
// A többszörös Disconnect csak egy reconnect jelet adhat.
func TestDisconnectResetsUndernetAndDedupesReconnect(t *testing.T) {
	c := gateClient()
	c.disconnectChan = make(chan struct{}, 4)
	c.connected = true
	c.undernetLoginSent = true
	c.undernetLoggedIn = true
	c.Disconnect(false)
	c.Disconnect(false)
	c.Disconnect(false)
	if c.undernetLoginSent || c.undernetLoggedIn {
		t.Fatal("undernet flagek nem resetelődtek disconnectkor")
	}
	if len(c.disconnectChan) != 1 {
		t.Fatalf("reconnect jel dedup: %d, várt 1", len(c.disconnectChan))
	}
}

func TestLoginBeforeJoinOptionOff(t *testing.T) {
	c := gateClient()
	c.registered = true
	c.config.AutoJoinWithoutLogin = true // opció kikapcsolva
	if !c.joinAllowedLocked("#YnM") || !c.joinAllowedLocked("#Magyar") {
		t.Fatal("opció kikapcsolva: login nélkül is beléphet szobákba")
	}
}

// Már loginolt Undernet állapotban nincs újra LOGIN/MODE/Warn:
// retryLogin és UndernetLogin csendes no-op.
func TestUndernetAlreadyLoggedInNoRetry(t *testing.T) {
	c := gateClient()
	c.config.NickServLogin = false
	c.config.Undernet.Enabled = true
	c.config.Undernet.Username = "teszt"
	c.config.Undernet.Password = "titok"
	c.config.Undernet.Modes = "+iwx"
	c.registered = true
	c.connected = true
	c.undernetLoggedIn = true
	c.retryLogin()
	c.UndernetLogin()
	if c.undernetLoginPending || c.undernetXProbePending {
		t.Fatal("loginolt állapotban nem indulhat INFO/LOGIN próba")
	}
	if c.lastLoginWarn != "" {
		t.Fatalf("loginolt állapotban Warn nem lehet: %q", c.lastLoginWarn)
	}
}

// X INFO válasz után a függő LOGIN kiküldésre kerül (kapcsolat nélkül
// hibával tér vissza, de a pending állapot megszűnik, X online jelölve).
func TestUndernetXOnlineSendsPendingLogin(t *testing.T) {
	c := gateClient()
	c.config.NickServLogin = false
	c.config.Undernet.Enabled = true
	c.config.Undernet.Username = "teszt"
	c.config.Undernet.Password = "titok"
	c.undernetLoginPending = true
	c.undernetXProbePending = true
	c.noteUndernetXOnline()
	if !c.undernetXOnline {
		t.Fatal("X online flag nem állt be")
	}
	if c.undernetLoginPending || c.undernetXProbePending {
		t.Fatal("LOGIN kiküldése után pending nem maradhat")
	}
}

func TestUndernetLoginHintRejectsChannelEcho(t *testing.T) {
	cases := []struct {
		line string
		want bool
	}{
		{":irc.ynm.hu 900 * * YnM-Beta :You are now logged in as YnM-Beta", true},
		{":X!cservice@undernet.org NOTICE YnM-Go :You are now logged in as teszt (users.undernet.org)", true},
		{":NickServ!services@services.ynm.hu NOTICE Docker :This nickname is registered and protected", true},
		{":YnM-Beta!~o@Beta.ynm.hu PRIVMSG #ynm-debug :🐛 [DEBUG] undernet login hint: :irc.ynm.hu 900 * * YnM-Beta :You are now logged in as YnM-Beta", false},
		{":Docker!~o@ynm-go-docker.ynm.hu PRIVMSG #YnM-Docker-Debug :You are now logged in as Docker", false},
		{":Valaki!~u@host NOTICE #ynm-debug :You are now logged in as Valaki", false},
		{":Valaki!~u@host NOTICE YnM-Beta :You are now logged in as Valaki", false},
	}
	for _, tc := range cases {
		nick := "YnM-Beta"
		if strings.Contains(tc.line, " NOTICE YnM-Go ") {
			nick = "YnM-Go"
		}
		if strings.Contains(tc.line, " NOTICE Docker ") {
			nick = "Docker"
		}
		if got := isUndernetLoginHint(tc.line, nick); got != tc.want {
			t.Fatalf("isUndernetLoginHint(%q)=%v, want %v", tc.line, got, tc.want)
		}
	}
}

func TestUndernetXProbeDelayBackoff(t *testing.T) {
	want := []time.Duration{
		1 * time.Minute, 5 * time.Minute, 10 * time.Minute,
		30 * time.Minute, 60 * time.Minute, 60 * time.Minute, 60 * time.Minute,
	}
	for i, w := range want {
		if got := undernetXProbeDelay(i); got != w {
			t.Errorf("attempt %d: got %s want %s", i, got, w)
		}
	}
}

// Console fallback csak összesen 1 perc sikertelen login után,
// Warn egyszer, login után info a többi szobába lépésről.
func TestConsoleFallbackAfterOneMinute(t *testing.T) {
	steps := loginGateSteps()
	var total time.Duration
	for _, st := range steps {
		total += st.wait
		if st.joinConsole {
			break
		}
	}
	if total != time.Minute {
		t.Fatalf("console fallback %v után, várt 1m", total)
	}
	c := gateClient()
	c.registered = true
	var reports []string
	c.OnError = func(level, msg string) { reports = append(reports, level+": "+msg) }
	if c.joinAllowedLocked("#YnM") {
		t.Fatal("1 perc előtt console sem mehet login nélkül")
	}
	c.joinConsoleFallback("#YnM")
	c.joinConsoleFallback("#YnM")
	if !c.joinAllowedLocked("#YnM") {
		t.Fatal("console fallback után console visszalépés mehet")
	}
	if c.joinAllowedLocked("#Magyar") {
		t.Fatal("console fallback után más szoba login nélkül nem mehet")
	}
	if len(reports) != 1 || reports[0] != "Warn: belépett console chanba, de nem sikerült loginolni" {
		t.Fatalf("Warn egyszer kell: %v", reports)
	}
	c.markAuthComplete("teszt")
	if len(reports) != 2 || reports[1] != "info: login sikerült, belép többi szobába" {
		t.Fatalf("login után info kell: %v", reports)
	}
	if !c.joinAllowedLocked("#Magyar") {
		t.Fatal("login után többi szoba mehet")
	}
}
