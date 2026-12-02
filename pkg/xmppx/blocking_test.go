package xmppx

import (
	"encoding/xml"
	"testing"
)

func TestBlockingPayloads(t *testing.T) {
	for _, tt := range []struct {
		v    any
		want string
	}{
		{blockCommand{Items: []blockItem{{JID: "bob@example.net"}}}, `<block xmlns="urn:xmpp:blocking"><item jid="bob@example.net"></item></block>`},
		{unblockCommand{Items: []blockItem{{JID: "bob@example.net"}}}, `<unblock xmlns="urn:xmpp:blocking"><item jid="bob@example.net"></item></unblock>`},
		{rosterQuery{Items: []RosterItem{{JID: "bob@example.net", Subscription: "remove"}}}, `<query xmlns="jabber:iq:roster"><item jid="bob@example.net" subscription="remove"></item></query>`},
	} {
		got, err := xml.Marshal(tt.v)
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != tt.want {
			t.Errorf("got %s, want %s", got, tt.want)
		}
	}
}
