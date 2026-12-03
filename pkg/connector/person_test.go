package connector

import (
	"context"
	"errors"
	"testing"

	"maunium.net/go/mautrix/bridgev2"
	"maunium.net/go/mautrix/bridgev2/database"
	"maunium.net/go/mautrix/bridgev2/networkid"
	"maunium.net/go/mautrix/event"
	"mellium.im/xmpp/jid"

	"github.com/keplersj/mautrix-xmpp/pkg/xmppx"
)

func blockEvent(portalKey func() *bridgev2.Portal, block, spam bool) *bridgev2.MatrixBlockUser {
	return &bridgev2.MatrixBlockUser{
		Content: &event.BeeperBlockUserEventContent{Block: block, ReportSpam: spam},
		Portal:  portalKey(),
	}
}

func TestHandleMatrixBlockUserRejects(t *testing.T) {
	tc := newTestClient(t)
	dm := func() *bridgev2.Portal {
		return &bridgev2.Portal{Portal: &database.Portal{PortalKey: makeDMPortalKey(aliceJID, jid.MustParse(bobJID))}}
	}
	muc := func() *bridgev2.Portal {
		return &bridgev2.Portal{Portal: &database.Portal{PortalKey: makeMUCPortalKey(aliceJID, jid.MustParse("room@muc.example.org"))}}
	}
	ctx := context.Background()
	if err := tc.HandleMatrixBlockUser(ctx, blockEvent(dm, true, true)); !errors.Is(err, errReportSpamUnsupported) {
		t.Errorf("report spam: got %v", err)
	}
	if err := tc.HandleMatrixBlockUser(ctx, blockEvent(muc, true, false)); !errors.Is(err, bridgev2.ErrNonDMBlockUser) {
		t.Errorf("group chat: got %v", err)
	}
}

func TestRemoveConnectionRejectsOccupant(t *testing.T) {
	tc := newTestClient(t)
	occupant := makeOccupantUserID(jid.MustParse("room@muc.example.org/Bob"))
	if err := tc.RemoveConnection(context.Background(), occupant); err == nil {
		t.Error("occupant: expected an error")
	}
}

func TestBlockCapability(t *testing.T) {
	tc := newTestClient(t)
	dm := &bridgev2.Portal{Portal: &database.Portal{PortalKey: makeDMPortalKey(aliceJID, jid.MustParse(bobJID))}}
	muc := &bridgev2.Portal{Portal: &database.Portal{PortalKey: makeMUCPortalKey(aliceJID, jid.MustParse("room@muc.example.org"))}}
	if tc.GetCapabilities(context.Background(), dm).BlockUser {
		t.Error("BlockUser set without server support")
	}
	tc.blocking = true
	if !tc.GetCapabilities(context.Background(), dm).BlockUser {
		t.Error("BlockUser not set for a DM with server support")
	}
	if tc.GetCapabilities(context.Background(), muc).BlockUser {
		t.Error("BlockUser set for a group chat")
	}
}

func TestAddConnection(t *testing.T) {
	tc := newTestClient(t)
	ctx := context.Background()
	if err := tc.AddConnection(ctx, "alice@example.com"); err != nil {
		t.Fatal(err)
	}
	tc.roster["carol@example.com"] = xmppx.RosterItem{JID: "carol@example.com", Name: "Carol", Subscription: "from", Groups: []string{"Friends"}}
	if err := tc.AddConnection(ctx, "carol@example.com"); err != nil {
		t.Fatal(err)
	}
	want := []string{
		`<query xmlns="jabber:iq:roster"><item jid="alice@example.com"></item></query>`,
		`<presence xmlns="jabber:client" type="subscribe" to="alice@example.com"></presence>`,
		`<query xmlns="jabber:iq:roster"><item jid="carol@example.com" name="Carol"><group>Friends</group></item></query>`,
		`<presence xmlns="jabber:client" type="subscribe" to="carol@example.com"></presence>`,
	}
	if len(tc.sentXML) != len(want) {
		t.Fatalf("sent %d stanzas, want %d: %q", len(tc.sentXML), len(want), tc.sentXML)
	}
	for i := range want {
		if tc.sentXML[i] != want[i] {
			t.Errorf("stanza %d:\n got %s\nwant %s", i, tc.sentXML[i], want[i])
		}
	}
}

func TestAddConnectionRejects(t *testing.T) {
	tc := newTestClient(t)
	ctx := context.Background()
	for _, id := range []networkid.UserID{
		makeOccupantUserID(jid.MustParse("room@muc.example.org/Bob")),
		aliceJID,
		"not a jid@",
	} {
		if err := tc.AddConnection(ctx, id); err == nil {
			t.Errorf("%q: expected an error", id)
		}
	}
	if len(tc.sentXML) != 0 {
		t.Errorf("sent stanzas: %q", tc.sentXML)
	}
}

func TestConnectionState(t *testing.T) {
	tc := newTestClient(t)
	ctx := context.Background()
	for _, item := range []xmppx.RosterItem{
		{JID: "both@example.com", Subscription: "both"},
		{JID: "to@example.com", Subscription: "to"},
		{JID: "from@example.com", Subscription: "from"},
		{JID: "none@example.com", Subscription: "none"},
		{JID: "asked@example.com", Subscription: "none", Ask: "subscribe"},
		{JID: "askedfrom@example.com", Subscription: "from", Ask: "subscribe"},
	} {
		tc.roster[item.JID] = item
	}
	for id, want := range map[networkid.UserID]string{
		"both@example.com":      ConnectionConnected,
		"to@example.com":        ConnectionConnected,
		"from@example.com":      "",
		"none@example.com":      "",
		"asked@example.com":     ConnectionPending,
		"askedfrom@example.com": ConnectionPending,
		"stranger@example.com":  "",
	} {
		got, err := tc.ConnectionState(ctx, id)
		if err != nil {
			t.Errorf("%s: %v", id, err)
		} else if got != want {
			t.Errorf("%s: got %q, want %q", id, got, want)
		}
	}
	occupant := makeOccupantUserID(jid.MustParse("room@muc.example.org/Bob"))
	if _, err := tc.ConnectionState(ctx, occupant); err == nil {
		t.Error("occupant: expected an error")
	}
	if _, err := tc.ConnectionState(ctx, aliceJID); err == nil {
		t.Error("own JID: expected an error")
	}
}
