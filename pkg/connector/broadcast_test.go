package connector

import (
	"context"
	"encoding/xml"
	"testing"
	"time"

	"mellium.im/xmpp/jid"

	"github.com/keplersj/mautrix-xmpp/pkg/xmppx"
	"maunium.net/go/mautrix/bridgev2"
	"maunium.net/go/mautrix/bridgev2/networkid"
)

func deny(*bridgev2.UserLogin, BroadcastKind, networkid.PortalKey) bool { return false }

func TestQuietSessionSendsNoPresence(t *testing.T) {
	tc := newTestClient(t)
	if tc.initialPresence() == nil {
		t.Fatal("without a policy the session must announce, as upstream does")
	}
	tc.main.MayBroadcast = deny
	if p := tc.initialPresence(); p != nil {
		t.Fatalf("quiet session would send presence %+v", p)
	}
	tc.main.MayBroadcast = func(_ *bridgev2.UserLogin, k BroadcastKind, _ networkid.PortalKey) bool {
		return k != BroadcastPresence
	}
	if p := tc.initialPresence(); p != nil {
		t.Fatalf("presence denied but would send %+v", p)
	}
}

func receiptRequest() *xmppx.Message {
	return &xmppx.Message{
		From: bobJID + "/phone", To: aliceJID + "/bridge", Type: xmppx.MessageChat, ID: "m1",
		Body: "hello", ReceiptRequest: &xmppx.Empty{},
	}
}

// captureSends replaces the stanza sender with one that reports to a channel.
func captureSends(tc *testClient) chan *xmppx.Message {
	ch := make(chan *xmppx.Message, 4)
	tc.sendStanza = func(_ context.Context, msg *xmppx.Message, _ bool) error {
		ch <- msg
		return nil
	}
	return ch
}

func TestReceiptsFollowPolicy(t *testing.T) {
	tc := newTestClient(t)
	sent := captureSends(tc)
	tc.handle(receiptRequest())
	select {
	case msg := <-sent:
		if msg.ReceiptReceived == nil || msg.ReceiptReceived.ID != "m1" {
			t.Fatalf("sent %+v", msg)
		}
	case <-time.After(time.Second):
		t.Fatal("without a policy a receipt request is answered, as upstream does")
	}

	tc = newTestClient(t)
	var asked []networkid.PortalKey
	tc.main.MayBroadcast = func(_ *bridgev2.UserLogin, k BroadcastKind, chat networkid.PortalKey) bool {
		asked = append(asked, chat)
		return false
	}
	sent = captureSends(tc)
	events := tc.handle(receiptRequest())
	select {
	case msg := <-sent:
		t.Fatalf("receipts denied but sent %+v", msg)
	case <-time.After(200 * time.Millisecond):
	}
	if len(events) != 1 {
		t.Fatalf("the message itself must still arrive, got %d events", len(events))
	}
	if len(asked) != 1 || asked[0] != makeDMPortalKey(aliceJID, jid.MustParse(bobJID)) {
		t.Fatalf("the receipt must be decided for its chat, asked %v", asked)
	}
}

func TestQuietCatchUpReadsUnjoinedRooms(t *testing.T) {
	tc := newTestClient(t)
	tc.joinRoom()
	tc.rooms[roomJID].joined = false
	tc.announcing.Store(true)
	if _, rooms := tc.catchUpSources(); len(rooms) != 0 {
		t.Fatalf("an announcing session reads only joined rooms, got %v", rooms)
	}
	tc.announcing.Store(false)
	if _, rooms := tc.catchUpSources(); len(rooms) != 1 || rooms[0] != roomJID {
		t.Fatalf("a quiet session reads the watched room's archive, got %v", rooms)
	}
}

func TestContactPresence(t *testing.T) {
	tc := newTestClient(t)
	tc.roster[bobJID] = xmppx.RosterItem{JID: bobJID}
	tc.joinRoom()
	var got []ContactPresence
	tc.main.OnContactPresence = func(_ *bridgev2.UserLogin, p ContactPresence) { got = append(got, p) }

	tc.resetContactPresence()
	got = got[1:]
	tc.HandlePresence(nil, &xmppx.Presence{From: bobJID + "/phone", Show: "away", Status: "lunch"})
	tc.HandlePresence(nil, &xmppx.Presence{From: bobJID + "/phone", Type: "unavailable"})
	tc.HandlePresence(nil, &xmppx.Presence{From: "eve@example.com/x"})                         // not in roster
	tc.HandlePresence(nil, &xmppx.Presence{From: bobJID, Type: "subscribe"})                   // not presence state
	tc.HandlePresence(nil, &xmppx.Presence{From: roomJID + "/Bob", MUCUser: &xmppx.MUCUser{}}) // occupant
	tc.HandlePresence(nil, &xmppx.Presence{From: aliceJID + "/laptop"})                        // ourselves

	if len(got) != 2 {
		t.Fatalf("got %d presences: %+v", len(got), got)
	}
	bob := jid.MustParse(bobJID)
	if !got[0].JID.Equal(bob) || !got[0].Available || got[0].Show != "away" || got[0].Status != "lunch" {
		t.Errorf("first = %+v", got[0])
	}
	if got[1].Available {
		t.Errorf("second = %+v", got[1])
	}
}

func TestInvisibleCommandShape(t *testing.T) {
	raw, err := xml.Marshal(invisibleCommand{Probe: "false"})
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != `<invisible xmlns="urn:xmpp:invisible:0" probe="false"></invisible>` {
		t.Fatalf("invisible command = %s", raw)
	}
}
