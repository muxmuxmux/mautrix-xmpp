package xmppx

import (
	"context"
	"encoding/xml"
)

// RosterItem is an RFC 6121 roster item.
type RosterItem struct {
	JID          string   `xml:"jid,attr"`
	Name         string   `xml:"name,attr,omitempty"`
	Subscription string   `xml:"subscription,attr,omitempty"`
	Ask          string   `xml:"ask,attr,omitempty"`
	Groups       []string `xml:"group"`
}

type rosterQuery struct {
	XMLName xml.Name     `xml:"jabber:iq:roster query"`
	Items   []RosterItem `xml:"item"`
}

// Roster fetches the account's roster.
func (s *Session) Roster(ctx context.Context) ([]RosterItem, error) {
	var res rosterQuery
	if err := s.IQ(ctx, "get", "", rosterQuery{}, &res); err != nil {
		return nil, err
	}
	return res.Items, nil
}

// RemoveRosterItem removes a contact from the account's roster (RFC 6121
// §2.5). The server also cancels the presence subscriptions in both
// directions and pushes the removal back to us.
func (s *Session) RemoveRosterItem(ctx context.Context, jid string) error {
	return s.IQ(ctx, "set", "", rosterQuery{Items: []RosterItem{{JID: jid, Subscription: "remove"}}}, nil)
}

// SetRosterItem adds or updates a roster item (RFC 6121 §2.3). The item
// replaces any existing one, so it must carry the name and groups to keep.
// The subscription and ask states belong to the server and are not sent.
func (s *Session) SetRosterItem(ctx context.Context, item RosterItem) error {
	item.Subscription, item.Ask = "", ""
	return s.IQ(ctx, "set", "", rosterQuery{Items: []RosterItem{item}}, nil)
}

// VCard is the subset of XEP-0054 vcard-temp the bridge uses.
type VCard struct {
	XMLName  xml.Name `xml:"vcard-temp vCard"`
	FullName string   `xml:"FN,omitempty"`
	Nickname string   `xml:"NICKNAME,omitempty"`
	Photo    *struct {
		Type   string `xml:"TYPE"`
		BinVal string `xml:"BINVAL"`
		ExtVal string `xml:"EXTVAL"`
	} `xml:"PHOTO"`
}

// GetVCard fetches an entity's vCard. A missing vCard is returned as an empty
// one.
func (s *Session) GetVCard(ctx context.Context, to string) (*VCard, error) {
	var res VCard
	err := s.IQ(ctx, "get", to, struct {
		XMLName xml.Name `xml:"vcard-temp vCard"`
	}{}, &res)
	if err != nil {
		if IsStanzaError(err, "item-not-found") || IsStanzaError(err, "service-unavailable") || IsStanzaError(err, "feature-not-implemented") {
			return &VCard{}, nil
		}
		return nil, err
	}
	return &res, nil
}

// EnableCarbons turns on XEP-0280 message carbons.
func (s *Session) EnableCarbons(ctx context.Context) error {
	return s.IQ(ctx, "set", "", struct {
		XMLName xml.Name `xml:"urn:xmpp:carbons:2 enable"`
	}{}, nil)
}
