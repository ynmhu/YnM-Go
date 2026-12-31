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

package whatsapp

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"git.ynm.hu/markus/YnM-Go/YnMIrC"

	"go.mau.fi/whatsmeow"
	waProto "go.mau.fi/whatsmeow/binary/proto"
	"go.mau.fi/whatsmeow/types"
)

type fakeJoinClient struct {
	connected bool
	info      *types.GroupInfo
	pending   []types.GroupParticipantRequest
	sent      []struct {
		to   string
		text string
	}
	decisions []string
	alt       map[string]types.JID
}

func (f *fakeJoinClient) IsConnected() bool { return f.connected }
func (f *fakeJoinClient) GetGroupInfo(ctx context.Context, jid types.JID) (*types.GroupInfo, error) {
	return f.info, nil
}
func (f *fakeJoinClient) GetGroupRequestParticipants(ctx context.Context, jid types.JID) ([]types.GroupParticipantRequest, error) {
	return f.pending, nil
}
func (f *fakeJoinClient) UpdateGroupRequestParticipants(ctx context.Context, jid types.JID, participantChanges []types.JID, action whatsmeow.ParticipantRequestChange) ([]types.GroupParticipant, error) {
	for _, change := range participantChanges {
		f.decisions = append(f.decisions, string(action)+":"+change.String())
	}
	return []types.GroupParticipant{{JID: participantChanges[0]}}, nil
}
func (f *fakeJoinClient) SendMessage(ctx context.Context, to types.JID, message *waProto.Message, extra ...whatsmeow.SendRequestExtra) (whatsmeow.SendResponse, error) {
	f.sent = append(f.sent, struct {
		to   string
		text string
	}{to.String(), message.GetConversation()})
	return whatsmeow.SendResponse{}, nil
}
func (f *fakeJoinClient) OwnJIDs() []types.JID {
	return []types.JID{types.NewJID("40700000001", types.DefaultUserServer)}
}
func (f *fakeJoinClient) AltJID(ctx context.Context, jid types.JID) (types.JID, error) {
	if alt, ok := f.alt[jid.String()]; ok {
		return alt, nil
	}
	return types.JID{}, nil
}

func joinTestPlugin(t *testing.T, botAdmin bool) (*Plugin, *fakeDispatcher, *fakeJoinClient) {
	t.Helper()
	p, fd, _ := testPlugin(t)
	p.cfg.Admins.WhatsApp = []string{"40700000002"}
	fd.roles["*!*@admin.example"] = "admin"
	store, err := openJoinStore(filepath.Join(t.TempDir(), "join_requests.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(store.close)
	p.joinStore = store
	info := &types.GroupInfo{
		JID: types.NewJID("111", types.GroupServer),
	}
	info.Name = "YnM-Go Teszt"
	info.Participants = []types.GroupParticipant{{
		JID:     types.NewJID("40700000001", types.DefaultUserServer),
		IsAdmin: botAdmin,
	}}
	fake := &fakeJoinClient{
		connected: true,
		info:      info,
		pending: []types.GroupParticipantRequest{{
			JID:         types.NewJID("40700000003", types.DefaultUserServer),
			RequestedAt: time.Now().Add(-time.Minute),
		}},
		alt: map[string]types.JID{},
	}
	p.joinClient = fake
	return p, fd, fake
}

func TestJoinQuestionTrilingualAndNoResend(t *testing.T) {
	p, _, fake := joinTestPlugin(t, true)
	p.pollJoinRequestsOnce()
	if len(fake.sent) != 1 {
		t.Fatalf("sent = %d, want 1 question", len(fake.sent))
	}
	question := fake.sent[0].text
	for _, want := range []string{
		"honnan kaptad a meghívólinket", "miért szeretnél csatlakozni",
		"de unde ai primit linkul de invitație", "de ce vrei să te alături",
		"where did you get the invite link", "why do you want to join",
		"YnM-Go Teszt",
	} {
		if !strings.Contains(question, want) {
			t.Errorf("question missing %q:\n%s", want, question)
		}
	}
	if fake.sent[0].to != "40700000003@s.whatsapp.net" {
		t.Fatalf("question sent to %q", fake.sent[0].to)
	}
	// Second poll must not resend the question.
	p.pollJoinRequestsOnce()
	if len(fake.sent) != 1 {
		t.Fatalf("question resent, sent = %d", len(fake.sent))
	}
	requests, err := p.joinStore.list("", true, 10)
	if err != nil || len(requests) != 1 || requests[0].Status != joinStatusWaiting {
		t.Fatalf("stored = %+v, %v", requests, err)
	}
	if state := p.joinGroupAdminState("#Magyar"); !state.known || !state.isAdmin {
		t.Fatalf("admin state = %+v", state)
	}
}

func TestJoinBotNotGroupAdminSkips(t *testing.T) {
	p, _, fake := joinTestPlugin(t, false)
	p.pollJoinRequestsOnce()
	if len(fake.sent) != 0 {
		t.Fatalf("question sent without group admin: %+v", fake.sent)
	}
	if state := p.joinGroupAdminState("#Magyar"); !state.known || state.isAdmin {
		t.Fatalf("admin state = %+v", state)
	}
	reply, handled := p.handleJoinCommand(ownerMsg("!join status"))
	if !handled || !strings.Contains(reply, "NEM") {
		t.Fatalf("status reply = %q", reply)
	}
}

func TestJoinAnswerNotifyAndApprove(t *testing.T) {
	p, _, fake := joinTestPlugin(t, true)
	p.pollJoinRequestsOnce()
	fake.sent = nil

	handled := p.handleJoinAnswerDM(
		[]string{"40700000003@s.whatsapp.net"}, "40700000003", "Jelentkező Neve",
		"LiberaChat #YnM-Go topicból kaptam a linket, plugint tesztelnék.")
	if !handled {
		t.Fatal("DM answer not handled")
	}
	requests, _ := p.joinStore.list("", true, 10)
	if len(requests) != 1 || requests[0].Status != joinStatusAnswered ||
		!strings.Contains(requests[0].Answer, "LiberaChat") {
		t.Fatalf("answered request = %+v", requests)
	}
	// Applicant ack (trilingual) + admin DM with phone/answer/commands.
	var ack, adminNotice bool
	for _, sent := range fake.sent {
		if sent.to == "40700000003@s.whatsapp.net" && strings.Contains(sent.text, "Köszönjük") &&
			strings.Contains(sent.text, "Mulțumim") && strings.Contains(sent.text, "Thank you") {
			ack = true
		}
		if sent.to == "40700000002@s.whatsapp.net" && strings.Contains(sent.text, "+40700000003") &&
			strings.Contains(sent.text, "!join approve 1") {
			adminNotice = true
		}
	}
	if !ack || !adminNotice {
		t.Fatalf("ack=%v adminNotice=%v sent=%+v", ack, adminNotice, fake.sent)
	}

	// Non-admin must not see phone/answer.
	msg := ownerMsg("!join list")
	msg.Nick, msg.Hostmask = "Valaki", "*!*@other.example"
	reply, _ := p.handleJoinCommand(msg)
	if strings.Contains(reply, "40700000003") || strings.Contains(reply, "LiberaChat") {
		t.Fatalf("non-admin leaked private data: %q", reply)
	}
	// Channel admin of the mapped room can list and approve.
	msg = YnMIrC.Message{Nick: "Admin", Hostmask: "*!*@admin.example", Channel: "#Magyar", Text: "!join list"}
	reply, _ = p.handleJoinCommand(msg)
	if !strings.Contains(reply, "+40700000003") || !strings.Contains(reply, "LiberaChat") {
		t.Fatalf("admin list = %q", reply)
	}
	msg.Text = "!join approve 1"
	reply, _ = p.handleJoinCommand(msg)
	if !strings.Contains(reply, "jóváhagyva") {
		t.Fatalf("approve reply = %q", reply)
	}
	if len(fake.decisions) != 1 || fake.decisions[0] != "approve:40700000003@s.whatsapp.net" {
		t.Fatalf("decisions = %v", fake.decisions)
	}
	stored, _ := p.joinStore.byID(1)
	if stored.Status != joinStatusApproved || stored.DecidedBy != "Admin" {
		t.Fatalf("stored after approve = %+v", stored)
	}
	// Applicant got the trilingual approval DM.
	found := false
	for _, sent := range fake.sent {
		if sent.to == "40700000003@s.whatsapp.net" && strings.Contains(sent.text, "Jóváhagytuk") &&
			strings.Contains(sent.text, "aprobată") && strings.Contains(sent.text, "approved") {
			found = true
		}
	}
	if !found {
		t.Fatalf("approval DM missing: %+v", fake.sent)
	}
}

func TestJoinRejectAndExpiry(t *testing.T) {
	p, _, fake := joinTestPlugin(t, true)
	p.pollJoinRequestsOnce()
	// Expire the unanswered question.
	if _, err := p.joinStore.db.Exec(`UPDATE join_requests SET question_sent_at = ?`,
		time.Now().Add(-48*time.Hour).Unix()); err != nil {
		t.Fatal(err)
	}
	p.pollJoinRequestsOnce()
	stored, _ := p.joinStore.byID(1)
	if stored.Status != joinStatusExpired {
		t.Fatalf("status = %q, want expired", stored.Status)
	}
	// Late answer is still accepted, then owner can reject.
	if !p.handleJoinAnswerDM([]string{"40700000003@s.whatsapp.net"}, "40700000003", "", "késői válasz") {
		t.Fatal("late answer not accepted")
	}
	reply, _ := p.handleJoinCommand(ownerMsg("!join reject 1"))
	if !strings.Contains(reply, "elutasítva") {
		t.Fatalf("reject reply = %q", reply)
	}
	if len(fake.decisions) != 1 || !strings.HasPrefix(fake.decisions[0], "reject:") {
		t.Fatalf("decisions = %v", fake.decisions)
	}
	// Second decision is refused.
	reply, _ = p.handleJoinCommand(ownerMsg("!join approve 1"))
	if !strings.Contains(reply, "már lezárult") {
		t.Fatalf("second decision reply = %q", reply)
	}
}

func TestJoinLIDApplicantPrivacy(t *testing.T) {
	p, _, fake := joinTestPlugin(t, true)
	fake.pending[0].JID = types.NewJID("123456789012345", types.HiddenUserServer)
	p.pollJoinRequestsOnce()
	if len(fake.sent) != 1 || fake.sent[0].to != "123456789012345@lid" {
		t.Fatalf("LID question sent = %+v", fake.sent)
	}
	if !p.handleJoinAnswerDM([]string{"123456789012345@lid"}, "", "LID User", "válasz") {
		t.Fatal("LID answer not matched")
	}
	reply, _ := p.handleJoinCommand(ownerMsg("!join list"))
	if strings.Contains(reply, "123456789012345") {
		t.Fatalf("raw LID leaked in list: %q", reply)
	}
	if !strings.Contains(reply, "telefonszám nem látható") {
		t.Fatalf("list should note hidden phone: %q", reply)
	}
}

func TestJoinStoreFilePrivate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "join_requests.db")
	store, err := openJoinStore(path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.close()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("join store mode = %o, want 600", info.Mode().Perm())
	}
}
