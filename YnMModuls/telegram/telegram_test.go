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

package telegram

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"git.ynm.hu/markus/YnM-Go/YnMIrC"
)

const testToken = "123456789:AAEtesttokenfortests1234567890abcd"

type fakeDispatcher struct {
	mu         sync.Mutex
	dispatched []YnMIrC.Message
	ircSent    []string
	linked     []string
	reply      string
}

func (f *fakeDispatcher) DispatchTransportMessage(msg YnMIrC.Message) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.dispatched = append(f.dispatched, msg)
	return f.reply
}
func (f *fakeDispatcher) SendIRC(channel, text string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ircSent = append(f.ircSent, channel+" "+text)
}
func (f *fakeDispatcher) IRCConnected() bool { return true }
func (f *fakeDispatcher) BotNick() string    { return "YnM-Beta" }
func (f *fakeDispatcher) KnownCommand(c string) bool {
	return c == "help" || c == "ping" || c == "vicc"
}
func (f *fakeDispatcher) LinkTelegramUser(nick, hostmask, createRole string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.linked = append(f.linked, nick+" "+hostmask+" "+createRole)
	return nil
}

// mockBotAPI records sendMessage calls; getUpdates returns queued
// updates once, then empty.
type mockBotAPI struct {
	mu      sync.Mutex
	sent    []map[string]interface{}
	updates []Update
	served  bool
}

func (m *mockBotAPI) handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.Path, "/bot"+testToken+"/") {
			w.WriteHeader(404)
			fmt.Fprint(w, `{"ok":false,"error_code":404,"description":"not found"}`)
			return
		}
		method := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
		w.Header().Set("Content-Type", "application/json")
		switch method {
		case "getMe":
			fmt.Fprint(w, `{"ok":true,"result":{"id":999,"is_bot":true,"first_name":"YnM","username":"YnMGoBot"}}`)
		case "deleteWebhook":
			fmt.Fprint(w, `{"ok":true,"result":true}`)
		case "getUpdates":
			m.mu.Lock()
			updates := m.updates
			if m.served {
				updates = nil
			}
			m.served = true
			m.mu.Unlock()
			raw, _ := json.Marshal(updates)
			fmt.Fprintf(w, `{"ok":true,"result":%s}`, raw)
		case "sendMessage":
			var body map[string]interface{}
			_ = json.NewDecoder(r.Body).Decode(&body)
			m.mu.Lock()
			m.sent = append(m.sent, body)
			m.mu.Unlock()
			fmt.Fprint(w, `{"ok":true,"result":{"message_id":1}}`)
		default:
			w.WriteHeader(404)
			fmt.Fprint(w, `{"ok":false,"error_code":404,"description":"unknown method"}`)
		}
	})
}

func (m *mockBotAPI) sentTexts() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []string
	for _, s := range m.sent {
		out = append(out, fmt.Sprintf("%v:%v", s["chat_id"], s["text"]))
	}
	return out
}

func testPlugin(t *testing.T, mock *mockBotAPI, disp *fakeDispatcher) *Plugin {
	t.Helper()
	srv := httptest.NewServer(mock.handler())
	t.Cleanup(srv.Close)
	cfg := &Config{
		Enabled: true, BotToken: testToken,
		OwnerUserID: 111, OwnerNick: "Markus",
		Users: []UserIdentity{{TelegramID: 222, Nick: "Betti", Account: "Betti"}},
		Relay: []RelayMapping{{TelegramChatID: -1001, IRCChannel: "#Magyar", Direction: RelayBoth}},
	}
	cfg.APIBaseURL = srv.URL
	if err := cfg.Normalize(); err != nil {
		t.Fatal(err)
	}
	p := New(cfg, disp)
	p.statePath = filepath.Join(t.TempDir(), "state.json")
	p.seen = map[string]time.Time{}
	p.offset = 0
	p.client = newAPIClient(srv.URL, testToken)
	p.botID, p.botUser = 999, "YnMGoBot"
	return p
}

func TestConfigSaveLoad0600AndTokenValidation(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "telegram.yaml")
	cfg := &Config{Enabled: true, BotToken: testToken, OwnerUserID: 111}
	if err := SaveConfig(path, cfg); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("perm %o, want 600", info.Mode().Perm())
	}
	loaded, err := LoadConfig(path)
	if err != nil || loaded.BotToken != testToken || loaded.OwnerNick != "Markus" {
		t.Fatalf("loaded %+v err %v", loaded, err)
	}
	// Missing file = disabled default, no error.
	def, err := LoadConfig(filepath.Join(dir, "nope.yaml"))
	if err != nil || def.Enabled || def.BotToken != "" {
		t.Fatalf("default %+v err %v", def, err)
	}
	// Bad token rejected without echoing it.
	bad := &Config{Enabled: true, BotToken: "not-a-token"}
	if err := SaveConfig(path, bad); err == nil || strings.Contains(err.Error(), "not-a-token") {
		t.Fatalf("bad token err = %v", err)
	}
	// Group-readable config refused.
	_ = os.Chmod(path, 0o640)
	if _, err := LoadConfig(path); err == nil {
		t.Fatal("0640 config must be refused")
	}
}

func TestIdentityOwnerUserVisitor(t *testing.T) {
	cfg := &Config{OwnerUserID: 111, OwnerNick: "Markus",
		Users: []UserIdentity{{TelegramID: 222, Nick: "Betti", Account: "Betti"}}}
	_ = cfg.Normalize()
	nick, account, host := cfg.IdentityFor(111, "Whatever")
	if nick != "Markus" || account != "Markus" || host != "Markus!telegram@111.telegram" {
		t.Fatalf("owner %s %s %s", nick, account, host)
	}
	nick, account, _ = cfg.IdentityFor(222, "X")
	if nick != "Betti" || account != "Betti" {
		t.Fatalf("user %s %s", nick, account)
	}
	nick, account, _ = cfg.IdentityFor(333, "Józsi Pista")
	if account != "" || nick == "" {
		t.Fatalf("visitor %s %q", nick, account)
	}
}

func TestPrivateCommandDispatchOwner(t *testing.T) {
	mock := &mockBotAPI{}
	disp := &fakeDispatcher{reply: "segítség szöveg"}
	p := testPlugin(t, mock, disp)
	p.handleMessage(&Message{
		MessageID: 1, Text: "/help@YnMGoBot",
		From: &User{ID: 111, FirstName: "M"},
		Chat: Chat{ID: 111, Type: "private"},
	})
	if len(disp.dispatched) != 1 {
		t.Fatalf("dispatched %d", len(disp.dispatched))
	}
	msg := disp.dispatched[0]
	if msg.Text != "!help" || msg.Source != "telegram" || msg.Account != "Markus" || msg.Channel != "" {
		t.Fatalf("msg %+v", msg)
	}
	if sent := mock.sentTexts(); len(sent) != 1 || !strings.Contains(sent[0], "segítség") {
		t.Fatalf("sent %v", sent)
	}
}

func TestGroupRelayAndBlockedCommand(t *testing.T) {
	mock := &mockBotAPI{}
	disp := &fakeDispatcher{reply: "vicc válasz"}
	p := testPlugin(t, mock, disp)
	// Plain group chat relays to IRC.
	p.handleMessage(&Message{
		MessageID: 2, Text: "szia mindenki",
		From: &User{ID: 222, Username: "betti"},
		Chat: Chat{ID: -1001, Type: "supergroup"},
	})
	if len(disp.ircSent) != 1 || !strings.Contains(disp.ircSent[0], "#Magyar [TG] Betti: szia") {
		t.Fatalf("ircSent %v", disp.ircSent)
	}
	// Group command dispatches with mapped channel.
	p.handleMessage(&Message{
		MessageID: 3, Text: "!vicc",
		From: &User{ID: 222, Username: "betti"},
		Chat: Chat{ID: -1001, Type: "supergroup"},
	})
	if len(disp.dispatched) != 1 || disp.dispatched[0].Channel != "#Magyar" {
		t.Fatalf("dispatched %+v", disp.dispatched)
	}
	// Password command in group: blocked, never dispatched/relayed.
	p.handleMessage(&Message{
		MessageID: 4, Text: "!chgpass regi uj",
		From: &User{ID: 111},
		Chat: Chat{ID: -1001, Type: "supergroup"},
	})
	if len(disp.dispatched) != 1 || len(disp.ircSent) != 1 {
		t.Fatalf("blocked command leaked: dispatched %d irc %v", len(disp.dispatched), disp.ircSent)
	}
	// Bot senders ignored entirely (loop protection).
	p.handleMessage(&Message{
		MessageID: 5, Text: "!vicc",
		From: &User{ID: 999, IsBot: true},
		Chat: Chat{ID: -1001, Type: "supergroup"},
	})
	if len(disp.dispatched) != 1 {
		t.Fatal("bot message dispatched")
	}
	// Duplicate message_id dropped.
	p.handleMessage(&Message{
		MessageID: 3, Text: "!vicc",
		From: &User{ID: 222, Username: "betti"},
		Chat: Chat{ID: -1001, Type: "supergroup"},
	})
	if len(disp.dispatched) != 1 {
		t.Fatal("duplicate dispatched")
	}
}

func TestAnonymousAdminGroupRelay(t *testing.T) {
	mock := &mockBotAPI{}
	disp := &fakeDispatcher{}
	p := testPlugin(t, mock, disp)
	// Anonymous admin: From=GroupAnonymousBot (is_bot), SenderChat=group.
	p.handleMessage(&Message{
		MessageID: 20, Text: "(Teszt) anonymous admin",
		From:       &User{ID: 1087968824, IsBot: true, Username: "GroupAnonymousBot"},
		SenderChat: &Chat{ID: -1001, Type: "supergroup", Title: "YnM-Go", Username: "ynm_go_chat"},
		Chat:       Chat{ID: -1001, Type: "supergroup", Username: "ynm_go_chat"},
	})
	if len(disp.ircSent) != 1 || !strings.Contains(disp.ircSent[0], "#Magyar [TG] @ynm_go_chat: (Teszt) anonymous admin") {
		t.Fatalf("ircSent %v", disp.ircSent)
	}
	// Automatic forward of a channel post: channel_post relays it, not this.
	p.handleMessage(&Message{
		MessageID: 21, Text: "auto forward", IsAutomaticForward: true,
		From:       &User{ID: 136817688, IsBot: true, Username: "Channel_Bot"},
		SenderChat: &Chat{ID: -1002, Type: "channel", Username: "ynm_go"},
		Chat:       Chat{ID: -1001, Type: "supergroup"},
	})
	// Sensitive command from anonymous admin: never relayed/dispatched.
	p.handleMessage(&Message{
		MessageID: 22, Text: "!chgpass regi uj",
		From:       &User{ID: 1087968824, IsBot: true},
		SenderChat: &Chat{ID: -1001, Type: "supergroup"},
		Chat:       Chat{ID: -1001, Type: "supergroup"},
	})
	if len(disp.ircSent) != 1 || len(disp.dispatched) != 0 {
		t.Fatalf("leaked: irc %v dispatched %d", disp.ircSent, len(disp.dispatched))
	}
}

func TestIRCToTelegramRelayAndSensitiveSkip(t *testing.T) {
	mock := &mockBotAPI{}
	disp := &fakeDispatcher{}
	p := testPlugin(t, mock, disp)
	p.HandleMessage(YnMIrC.Message{Nick: "Jozsi", Channel: "#Magyar", Text: "hello IRC-ről", Command: "PRIVMSG"})
	p.HandleMessage(YnMIrC.Message{Nick: "ML", Channel: "#Magyar", Text: "!meghivo valaki@example.com", Command: "PRIVMSG"})
	p.HandleMessage(YnMIrC.Message{Nick: "Jozsi", Channel: "#Masik", Text: "nem relayezett", Command: "PRIVMSG"})
	p.RelayOutgoing("#Magyar", "🤖 bot üzenet")
	sent := mock.sentTexts()
	if len(sent) != 2 || !strings.Contains(sent[0], "[IRC] Jozsi: hello") || !strings.Contains(sent[1], "bot üzenet") {
		t.Fatalf("sent %v", sent)
	}
	for _, s := range sent {
		if strings.Contains(s, "meghivo") || strings.Contains(s, "example.com") {
			t.Fatalf("sensitive relayed: %v", sent)
		}
	}
}

func TestApplySettingsWriteOnlyTokenAndHotStart(t *testing.T) {
	mock := &mockBotAPI{}
	disp := &fakeDispatcher{}
	p := testPlugin(t, mock, disp)
	dir := t.TempDir()
	p.SetConfigPath(filepath.Join(dir, "telegram.yaml"))
	// Save without token field: stored token kept, status hides it.
	st, err := p.ApplySettings(Settings{
		Enabled: true, OwnerUserID: 111, OwnerNick: "Markus",
		Relay: []RelayMapping{{TelegramChatID: -1001, IRCChannel: "#Magyar", Direction: RelayBoth}},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Stop()
	if !st.Configured || !st.Enabled {
		t.Fatalf("status %+v", st)
	}
	raw, _ := json.Marshal(st)
	if strings.Contains(string(raw), testToken) {
		t.Fatal("token leaked in status")
	}
	// Wait for poll loop getMe against mock.
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if p.Status().BotUsername == "YnMGoBot" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if p.Status().BotUsername != "YnMGoBot" {
		t.Fatalf("bot username not resolved: %+v", p.Status())
	}
	if len(disp.linked) == 0 || !strings.Contains(disp.linked[0], "owner") {
		t.Fatalf("owner not linked: %v", disp.linked)
	}
	// Clearing token disables.
	st, err = p.ApplySettings(Settings{Enabled: true, BotToken: "-", OwnerUserID: 111})
	if err != nil || st.Configured || st.Enabled {
		t.Fatalf("clear: %+v err %v", st, err)
	}
}

func TestChunkAndStrip(t *testing.T) {
	long := strings.Repeat("szó ", 2000)
	chunks := chunkText(long, 4000)
	if len(chunks) < 2 {
		t.Fatalf("chunks %d", len(chunks))
	}
	for _, c := range chunks {
		if len([]rune(c)) > 4000 {
			t.Fatal("chunk too long")
		}
	}
	if got := stripIRCCodes("\x0304piros\x03 \x02vastag\x02"); got != "piros vastag" {
		t.Fatalf("strip %q", got)
	}
}

func TestChannelPostRelayAndOwnEchoLoop(t *testing.T) {
	mock := &mockBotAPI{}
	disp := &fakeDispatcher{}
	p := testPlugin(t, mock, disp)
	p.cfg.Relay = append(p.cfg.Relay, RelayMapping{
		TelegramChat: "@ynm_go", IRCChannel: "#Magyar",
		Direction: RelayBoth, Kind: "channel",
	})
	if err := p.cfg.Normalize(); err != nil {
		t.Fatal(err)
	}
	// Human admin channel post -> IRC.
	post := &Message{MessageID: 10, Text: "Új hír (Teszt)",
		Chat: Chat{ID: -100999, Type: "channel", Username: "ynm_go", Title: "YnM"}}
	p.handleChannelPost(post)
	if len(disp.ircSent) != 1 || !strings.Contains(disp.ircSent[0], "[TG] @ynm_go: Új hír") {
		t.Fatalf("ircSent %v", disp.ircSent)
	}
	// Replay of same post dropped (idempotent).
	p.handleChannelPost(post)
	if len(disp.ircSent) != 1 {
		t.Fatal("duplicate channel post relayed")
	}
	// Bot news to channel, then its echo back: no loop to IRC.
	p.RelayOutgoing("#Magyar", "🤖 (Teszt) bot hír")
	sent := mock.sentTexts()
	foundChannel := false
	for _, x := range sent {
		if strings.Contains(x, "@ynm_go:") && strings.Contains(x, "bot hír") {
			foundChannel = true
		}
	}
	if !foundChannel {
		t.Fatalf("bot news not sent to @ynm_go: %v", sent)
	}
	p.handleChannelPost(&Message{MessageID: 1, Text: "🤖 (Teszt) bot hír",
		Chat: Chat{ID: -100999, Type: "channel", Username: "ynm_go"}})
	if len(disp.ircSent) != 1 {
		t.Fatalf("own echo looped to IRC: %v", disp.ircSent)
	}
	// Ordinary IRC human chat goes to group only, never news channel.
	mock.mu.Lock()
	mock.sent = nil
	mock.mu.Unlock()
	p.HandleMessage(YnMIrC.Message{Nick: "Jozsi", Channel: "#Magyar", Text: "sima chat", Command: "PRIVMSG"})
	for _, x := range mock.sentTexts() {
		if strings.Contains(x, "@ynm_go") {
			t.Fatalf("IRC chat posted to news channel: %v", mock.sentTexts())
		}
	}
	if len(mock.sentTexts()) != 1 {
		t.Fatalf("group relay missing: %v", mock.sentTexts())
	}
}

func TestPersistentDedupAndOffsetSurviveRestart(t *testing.T) {
	mock := &mockBotAPI{}
	disp := &fakeDispatcher{}
	p := testPlugin(t, mock, disp)
	p.offset = 4242
	if p.markSeen("tg:-1001:77") {
		t.Fatal("first markSeen reported duplicate")
	}
	// Simulated restart: new plugin, same state file.
	p2 := New(p.cfg, disp)
	p2.statePath = p.statePath
	p2.seen = map[string]time.Time{}
	p2.offset = 0
	p2.loadState()
	if p2.offset != 4242 {
		t.Fatalf("offset %d, want 4242", p2.offset)
	}
	if !p2.markSeen("tg:-1001:77") {
		t.Fatal("seen key lost across restart")
	}
	info, err := os.Stat(p.statePath)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("state perm %v err %v", info, err)
	}
}

func TestChannelUsernameMappingValidation(t *testing.T) {
	cfg := &Config{Relay: []RelayMapping{
		{TelegramChat: "ynm_go", IRCChannel: "#Magyar", Kind: "channel"},
	}}
	if err := cfg.Normalize(); err != nil {
		t.Fatal(err)
	}
	if cfg.Relay[0].TelegramChat != "@ynm_go" || cfg.Relay[0].Target() != "@ynm_go" {
		t.Fatalf("mapping %+v", cfg.Relay[0])
	}
	if _, ok := cfg.MappingForChat(-100999, "YnM_Go"); !ok {
		t.Fatal("username match failed")
	}
	bad := &Config{Relay: []RelayMapping{{TelegramChat: "@x", IRCChannel: "#Magyar"}}}
	if err := bad.Normalize(); err == nil {
		t.Fatal("bad username accepted")
	}
}

func TestMusicFingerprintNormalization(t *testing.T) {
	a := musicFingerprint("  Szép   Dal.MP3 ", " Notak ")
	b := musicFingerprint("szép dal", "notak")
	if a != b {
		t.Fatalf("fingerprint normalizálás: %q != %q", a, b)
	}
	if musicFingerprint("dal", "Notak") == musicFingerprint("dal", "Mulatos") {
		t.Fatal("kategória nem része a fingerprintnek")
	}
}

// PostMusic dedup perzisztens: ugyanaz a dal restart (új adapter,
// ugyanaz a seen fájl) után sem megy ki újra; lastPostTime is
// megmarad (rate limit restart után is él).
func TestPostMusicDedupPersistent(t *testing.T) {
	var mu sync.Mutex
	sends := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		sends++
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"ok":true,"result":{"message_id":1}}`)
	}))
	defer srv.Close()
	seenFile := filepath.Join(t.TempDir(), "sub", "telegram_music_seen.json")
	mk := func() *TelegramAdapter {
		return &TelegramAdapter{
			enabled: true, botToken: testToken,
			channelID: "-1006084920420", apiBase: srv.URL,
			seenFile: seenFile, minInterval: time.Hour,
		}
	}
	ta := mk()
	ta.minInterval = 0
	if err := ta.PostMusic("Szép Dal.mp3", "Notak", "2026-12-31"); err != nil {
		t.Fatal(err)
	}
	if err := ta.PostMusic(" szép  dal ", "notak", "2026-12-31"); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	if sends != 1 {
		t.Fatalf("dedup: sends=%d, want 1", sends)
	}
	mu.Unlock()
	if _, err := os.Stat(seenFile + ".tmp"); !os.IsNotExist(err) {
		t.Fatal("tmp fájl maradt az atomi mentés után")
	}
	// Új adapter (restart): seen + lastPostTime a fájlból jön.
	ta2 := mk()
	if err := ta2.PostMusic("Szép Dal", "Notak", "2026-12-31"); err != nil {
		t.Fatal(err)
	}
	if err := ta2.PostMusic("Másik Dal", "Notak", "2026-12-31"); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if sends != 1 {
		t.Fatalf("restart után sends=%d, want 1 (dedup+rate limit)", sends)
	}
	if ta2.lastPostTime.IsZero() {
		t.Fatal("lastPostTime nem állt vissza a seen fájlból")
	}
}
