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
	"testing"

	waProto "go.mau.fi/whatsmeow/binary/proto"
	"go.mau.fi/whatsmeow/types"
	"google.golang.org/protobuf/proto"
)

func TestParseTopicCommand(t *testing.T) {
	cases := []struct {
		in    string
		isCmd bool
		unpin bool
		text  string
	}{
		{"!topic Sziasztok, ez a téma", true, false, "Sziasztok, ez a téma"},
		{"!topic", true, false, ""},
		{"!pin hello", true, false, "hello"},
		{"!unpin", true, true, ""},
		{"!topic torol", true, true, ""},
		{"!topic töröl", true, true, ""},
		{"!TOPIC Nagybetű", true, false, "Nagybetű"},
		{"topic hello", false, false, ""},
		{"!topics hello", false, false, ""},
		{"szia !topic", false, false, ""},
		{"", false, false, ""},
	}
	for _, c := range cases {
		got := parseTopicCommand(c.in)
		if got.isCommand != c.isCmd || got.unpin != c.unpin || got.text != c.text {
			t.Errorf("parseTopicCommand(%q) = %+v, want isCmd=%v unpin=%v text=%q",
				c.in, got, c.isCmd, c.unpin, c.text)
		}
	}
}

func TestQuotedMessageKey(t *testing.T) {
	group := types.NewJID("12345", types.GroupServer)
	msg := &waProto.Message{ExtendedTextMessage: &waProto.ExtendedTextMessage{
		Text: proto.String("!topic"),
		ContextInfo: &waProto.ContextInfo{
			StanzaID:      proto.String("ABC123"),
			Participant:   proto.String("40700000000@s.whatsapp.net"),
			QuotedMessage: &waProto.Message{Conversation: proto.String("eredeti")},
		},
	}}
	key := quotedMessageKey(msg, group)
	if key == nil || key.GetID() != "ABC123" || key.GetRemoteJID() != group.String() ||
		key.GetParticipant() != "40700000000@s.whatsapp.net" {
		t.Fatalf("quotedMessageKey = %+v", key)
	}
	if quotedMessageKey(&waProto.Message{Conversation: proto.String("!topic")}, group) != nil {
		t.Fatal("no quote must give nil key")
	}
}

func TestBuildPinMessage(t *testing.T) {
	key := &waProto.MessageKey{
		RemoteJID: proto.String("12345@g.us"),
		ID:        proto.String("ABC123"),
	}
	pin := buildPinMessage(key, false).GetPinInChatMessage()
	if pin == nil || pin.GetType() != waProto.PinInChatMessage_PIN_FOR_ALL ||
		pin.GetKey().GetID() != "ABC123" || pin.GetSenderTimestampMS() == 0 {
		t.Fatalf("pin message = %+v", pin)
	}
	unpin := buildPinMessage(key, true).GetPinInChatMessage()
	if unpin.GetType() != waProto.PinInChatMessage_UNPIN_FOR_ALL {
		t.Fatalf("unpin type = %v", unpin.GetType())
	}
}
