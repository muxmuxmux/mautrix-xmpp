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
