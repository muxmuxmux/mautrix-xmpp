package connector

import (
	"context"
	"errors"
	"fmt"

	"maunium.net/go/mautrix/bridgev2"
	"maunium.net/go/mautrix/bridgev2/networkid"

	"github.com/keplersj/mautrix-xmpp/pkg/xmppx"
)

var (
	errBlockingUnsupported   = errors.New("the XMPP server does not support blocking (XEP-0191)")
	errReportSpamUnsupported = errors.New("reporting spam is not supported on XMPP")
)

// discoverBlocking reports whether the server supports XEP-0191. The feature
// is advertised on the server domain; some servers also list it on the
// account, which accountInfo already holds.
func (c *XMPPClient) discoverBlocking(ctx context.Context, s *xmppx.Session, accountInfo *xmppx.DiscoInfo) bool {
	if accountInfo.HasFeature(xmppx.NSBlocking) {
		return true
	}
	info, err := s.DiscoInfo(ctx, c.account.Domain().String())
	if err != nil {
		c.log.Warn().Err(err).Msg("Failed to query server features")
		return false
	}
	return info.HasFeature(xmppx.NSBlocking)
}

// HandleMatrixBlockUser blocks or unblocks the contact of a 1:1 chat with
// XEP-0191. bridgev2 records the portal's blocked state once this succeeds.
func (c *XMPPClient) HandleMatrixBlockUser(ctx context.Context, msg *bridgev2.MatrixBlockUser) error {
	if msg.Content.ReportSpam {
		return errReportSpamUnsupported
	}
	peer, isMUC, err := parsePortalID(msg.Portal.ID)
	if err != nil {
		return err
	} else if isMUC {
		return bridgev2.ErrNonDMBlockUser
	}
	s, err := c.session()
	if err != nil {
		return err
	}
	c.mu.Lock()
	blocking := c.blocking
	c.mu.Unlock()
	if !blocking {
		return errBlockingUnsupported
	}
	bare := peer.Bare().String()
	if msg.Content.Block {
		err = s.Block(ctx, bare)
	} else {
		err = s.Unblock(ctx, bare)
	}
	if err != nil {
		if msg.Content.Block {
			return fmt.Errorf("failed to block %s: %w", bare, err)
		}
		return fmt.Errorf("failed to unblock %s: %w", bare, err)
	}
	return nil
}

// RemoveConnection removes a contact from the account's roster, which also
// cancels the presence subscriptions in both directions. The server's roster
// push updates the local roster.
func (c *XMPPClient) RemoveConnection(ctx context.Context, userID networkid.UserID) error {
	j, isOccupant, err := parseUserID(userID)
	if err != nil {
		return fmt.Errorf("invalid user ID %q: %w", userID, err)
	} else if isOccupant {
		return fmt.Errorf("%q is a group chat occupant, not a contact", userID)
	}
	s, err := c.session()
	if err != nil {
		return err
	}
	bare := j.Bare().String()
	if err = s.RemoveRosterItem(ctx, bare); err != nil {
		return fmt.Errorf("failed to remove %s from the roster: %w", bare, err)
	}
	return nil
}

// Connection states reported by ConnectionState.
const (
	ConnectionConnected = "connected"
	ConnectionPending   = "pending"
)

// contactJID parses a contact's user ID into its bare JID, rejecting group
// chat occupants and the account itself.
func (c *XMPPClient) contactJID(userID networkid.UserID) (string, error) {
	j, isOccupant, err := parseUserID(userID)
	if err != nil {
		return "", fmt.Errorf("invalid user ID %q: %w", userID, err)
	} else if isOccupant {
		return "", fmt.Errorf("%q is a group chat occupant, not a contact", userID)
	}
	bare := j.Bare()
	if bare.Equal(c.account.Bare()) {
		return "", fmt.Errorf("%q is this account", userID)
	}
	return bare.String(), nil
}

// AddConnection adds a contact to the account's roster (RFC 6121 §2.3) and
// asks to see their presence (§3.1). A contact already in the roster keeps
// its name and groups. The server's roster push updates the local roster,
// including the pending ask="subscribe" state.
func (c *XMPPClient) AddConnection(ctx context.Context, userID networkid.UserID) error {
	bare, err := c.contactJID(userID)
	if err != nil {
		return err
	}
	item := xmppx.RosterItem{JID: bare}
	c.mu.Lock()
	if existing, ok := c.roster[bare]; ok {
		item.Name = existing.Name
		item.Groups = existing.Groups
	}
	c.mu.Unlock()
	if err = c.setRosterItem(ctx, item); err != nil {
		return fmt.Errorf("failed to add %s to the roster: %w", bare, err)
	}
	if err = c.sendPresence(ctx, &xmppx.Presence{Type: "subscribe", To: bare}); err != nil {
		return fmt.Errorf("failed to request a presence subscription from %s: %w", bare, err)
	}
	return nil
}

// ConnectionState reports, from the local roster, whether the account sees
// the contact's presence (ConnectionConnected), has asked to
// (ConnectionPending) or neither ("").
func (c *XMPPClient) ConnectionState(ctx context.Context, userID networkid.UserID) (string, error) {
	bare, err := c.contactJID(userID)
	if err != nil {
		return "", err
	}
	c.mu.Lock()
	item, ok := c.roster[bare]
	c.mu.Unlock()
	return rosterConnectionState(item, ok), nil
}

func rosterConnectionState(item xmppx.RosterItem, inRoster bool) string {
	switch {
	case !inRoster:
		return ""
	case item.Subscription == "both" || item.Subscription == "to":
		return ConnectionConnected
	case item.Ask == "subscribe":
		return ConnectionPending
	}
	return ""
}
