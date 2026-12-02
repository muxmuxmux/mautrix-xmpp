package xmppx

import (
	"context"
	"encoding/xml"
	"errors"
)

// NSBlocking is the XEP-0191 Blocking Command namespace.
const NSBlocking = "urn:xmpp:blocking"

type blockItem struct {
	JID string `xml:"jid,attr"`
}

type blockCommand struct {
	XMLName xml.Name    `xml:"urn:xmpp:blocking block"`
	Items   []blockItem `xml:"item"`
}

type unblockCommand struct {
	XMLName xml.Name    `xml:"urn:xmpp:blocking unblock"`
	Items   []blockItem `xml:"item"`
}

// Block adds a JID to the account's XEP-0191 blocklist.
func (s *Session) Block(ctx context.Context, jid string) error {
	if jid == "" {
		return errors.New("no JID to block")
	}
	return s.IQ(ctx, "set", "", blockCommand{Items: []blockItem{{JID: jid}}}, nil)
}

// Unblock removes a JID from the account's XEP-0191 blocklist. An empty JID
// is rejected: an unblock without items would clear the whole blocklist.
func (s *Session) Unblock(ctx context.Context, jid string) error {
	if jid == "" {
		return errors.New("no JID to unblock")
	}
	return s.IQ(ctx, "set", "", unblockCommand{Items: []blockItem{{JID: jid}}}, nil)
}
