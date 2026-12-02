package connector

import (
	"context"
	"errors"
	"testing"

	"maunium.net/go/mautrix/bridgev2"
	"maunium.net/go/mautrix/bridgev2/database"
	"maunium.net/go/mautrix/event"
	"mellium.im/xmpp/jid"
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
