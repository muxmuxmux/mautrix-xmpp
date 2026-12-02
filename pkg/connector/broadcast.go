package connector

import (
	"context"
	"encoding/xml"
	"sync"
	"time"

	"github.com/rs/zerolog"
	"maunium.net/go/mautrix/bridgev2/networkid"
	"mellium.im/xmpp/jid"

	"github.com/keplersj/mautrix-xmpp/pkg/xmppx"
)

// BroadcastKind is something the client would announce about the user.
type BroadcastKind int

const (
	// BroadcastPresence is the session's available presence, which also
	// covers joining group chats: a join is presence the room's occupants see.
	BroadcastPresence BroadcastKind = iota
	// BroadcastReceipt is a XEP-0184 delivery receipt.
	BroadcastReceipt
)

// ContactPresence is one contact's presence as the server delivered it.
type ContactPresence struct {
	// Reset marks a new session: drop every earlier presence of this login.
	// The other fields are empty.
	Reset bool
	// JID is the contact's bare JID.
	JID jid.JID
	// Available is false for unavailable presence.
	Available bool
	// Show is "", "chat", "away", "xa" or "dnd".
	Show string
	// Status is the contact's status text.
	Status string
}

// DefaultQuietPollInterval is how often a quiet session (one that announces
// no presence) reads the archives for new messages.
const DefaultQuietPollInterval = time.Minute

func (c *XMPPClient) mayBroadcast(kind BroadcastKind, chat networkid.PortalKey) bool {
	if c.main.MayBroadcast == nil {
		return true
	}
	return c.main.MayBroadcast(c.login, kind, chat)
}

func (xc *XMPPConnector) quietPollInterval() time.Duration {
	if xc.QuietPollInterval > 0 {
		return xc.QuietPollInterval
	}
	return DefaultQuietPollInterval
}

// RefreshBroadcast applies a change of MayBroadcast(BroadcastPresence) to a
// live session. The session is replaced, so presence and room membership
// start clean: going quiet ends the old session (contacts see it go offline),
// and announcing again starts one with available presence, joins the rooms
// and catches up from the archives.
func (c *XMPPClient) RefreshBroadcast() {
	if !c.connected.Load() {
		return
	}
	if c.announcing.Load() == c.mayBroadcast(BroadcastPresence, networkid.PortalKey{}) {
		return
	}
	c.log.Info().Msg("Presence policy changed, starting a new session")
	c.mgr.Reconnect()
}

// initialPresence is the available presence a new session sends, or nil when
// the session must stay quiet.
func (c *XMPPClient) initialPresence() *xmppx.Presence {
	if !c.mayBroadcast(BroadcastPresence, networkid.PortalKey{}) {
		return nil
	}
	prio := c.main.Config.PresencePriority
	return &xmppx.Presence{Priority: &prio}
}

// resetContactPresence tells OnContactPresence that a new session starts, so
// presence from the previous one no longer holds.
func (c *XMPPClient) resetContactPresence() {
	if c.main.OnContactPresence != nil {
		c.main.OnContactPresence(c.login, ContactPresence{Reset: true})
	}
}

// NSInvisible is XEP-0186 Invisible Command.
const NSInvisible = "urn:xmpp:invisible:0"

// invisibleCommand asks the server to route messages to this session without
// broadcasting its presence. probe='false' keeps the server from probing
// contacts on our behalf.
type invisibleCommand struct {
	XMLName xml.Name `xml:"urn:xmpp:invisible:0 invisible"`
	Probe   string   `xml:"probe,attr"`
}

// startQuiet sets up a session that announces nothing: no initial presence and
// no room joins. Without available presence the server keeps 1:1 messages for
// later instead of routing them to this session (RFC 6121 8.5.2.1.1). Where
// the server offers XEP-0186, the session becomes invisible so 1:1 messages
// still arrive live. Either way new messages are also read from the account
// and room archives on a timer, which covers servers without XEP-0186 and
// rooms, which a quiet session never joins.
func (c *XMPPClient) startQuiet(ctx context.Context, s *xmppx.Session) {
	c.goInvisible(ctx, s)
	c.watchBookmarkedRooms(ctx, s)
	c.mu.Lock()
	if c.lastSeen.IsZero() {
		c.lastSeen = time.Now()
	}
	c.mu.Unlock()
	go c.pollQuiet(zerolog.Ctx(ctx).WithContext(context.Background()), s)
}

// goInvisible sends the XEP-0186 invisible command when the server offers it.
// It never sends presence: an invisible session receives messages without one.
func (c *XMPPClient) goInvisible(ctx context.Context, s *xmppx.Session) bool {
	log := zerolog.Ctx(ctx)
	info, err := s.DiscoInfo(ctx, c.account.Domain().String())
	if err != nil || !info.HasFeature(NSInvisible) {
		log.Debug().Err(err).Msg("Server offers no invisibility; reading archives only")
		return false
	}
	if err = s.IQ(ctx, "set", "", invisibleCommand{Probe: "false"}, nil); err != nil {
		log.Warn().Err(err).Msg("Failed to become invisible; reading archives only")
		return false
	}
	log.Debug().Msg("Session is invisible")
	return true
}

// watchBookmarkedRooms registers the autojoin rooms without joining them, so
// their archives can be read.
func (c *XMPPClient) watchBookmarkedRooms(ctx context.Context, s *xmppx.Session) {
	log := zerolog.Ctx(ctx)
	bookmarks, err := s.Bookmarks(ctx)
	if err != nil {
		log.Warn().Err(err).Msg("Failed to fetch bookmarks")
		return
	}
	var wg sync.WaitGroup
	sem := make(chan struct{}, 8)
	for _, bm := range bookmarks {
		if !bm.Autojoin {
			continue
		}
		wg.Add(1)
		sem <- struct{}{}
		go func(bm xmppx.Bookmark) {
			defer wg.Done()
			defer func() { <-sem }()
			c.watchRoom(ctx, s, bm)
		}(bm)
	}
	wg.Wait()
}

func (c *XMPPClient) watchRoom(ctx context.Context, s *xmppx.Session, bm xmppx.Bookmark) {
	nick := bm.Nick
	if nick == "" {
		nick = c.defaultNick()
	}
	room := &mucRoom{jid: bm.JID.Bare(), name: bm.Name, password: bm.Password, occupants: make(map[string]*mucOccupant)}
	if occ, err := bm.JID.Bare().WithResource(nick); err == nil {
		room.occupant = occ
	}
	info, err := s.DiscoInfo(ctx, room.jid.String())
	if err != nil {
		zerolog.Ctx(ctx).Warn().Err(err).Stringer("room", room.jid).Msg("Failed to query room features")
	}
	room.mam = info.HasFeature(xmppx.NSMAM)
	if room.name == "" {
		room.name = info.IdentityName("conference")
	}
	c.mu.Lock()
	if old, ok := c.rooms[room.jid.String()]; ok && old.subject != nil {
		room.subject = old.subject
	}
	c.rooms[room.jid.String()] = room
	c.mu.Unlock()
}

// pollQuiet reads the archives until the session ends.
func (c *XMPPClient) pollQuiet(ctx context.Context, s *xmppx.Session) {
	ticker := time.NewTicker(c.main.quietPollInterval())
	defer ticker.Stop()
	for {
		select {
		case <-s.Done():
			return
		case <-ticker.C:
		}
		c.mu.Lock()
		since := c.lastSeen
		c.mu.Unlock()
		c.catchUp(ctx, s, since)
	}
}

// handleContactPresence passes a contact's presence to OnContactPresence.
func (c *XMPPClient) handleContactPresence(p *xmppx.Presence) {
	if c.main.OnContactPresence == nil || p.MUCUser != nil {
		return
	}
	switch p.Type {
	case "", "available", "unavailable":
	default:
		return
	}
	from, err := parseBareJID(p.From)
	if err != nil || from.Equal(c.account) {
		return
	}
	c.mu.Lock()
	_, inRoster := c.roster[from.String()]
	_, isRoom := c.rooms[from.String()]
	c.mu.Unlock()
	if !inRoster || isRoom {
		return
	}
	c.main.OnContactPresence(c.login, ContactPresence{
		JID:       from,
		Available: p.Type != "unavailable",
		Show:      p.Show,
		Status:    p.Status,
	})
}
