package jukebox

// Live stream access (docs/generalisation/hardening.md §15): every field of
// the live state belongs to a permission, each stream sends only the fields
// its viewer may see, and a browser that is signed in opens the stream with a
// short-lived, single-use ticket rather than its session token in the URL.

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"sync"
	"time"

	"github.com/nexdynamic/fair-play/internal/access"
	"github.com/nexdynamic/fair-play/internal/live"
	"github.com/nexdynamic/fair-play/internal/settings"
	"github.com/pocketbase/pocketbase/core"
)

// liveFields maps every live state field to what a viewer needs to see it:
// the permission of the REST route serving the same data, and its feature.
// A field missing here is never sent (fail closed); TestLiveFieldsAreMapped
// keeps the list complete.
var liveFields = map[string]access.Policy{
	"queue":              access.Need(access.QueueRead),
	"player":             access.Need(access.QueueRead),
	"connection":         access.Need(access.QueueRead),
	"settings":           access.Open("public settings, as /api/instance"),
	"services":           access.Need(access.LibraryRead),
	"libraryTracks":      access.Need(access.LibraryRead),
	"libraryCollections": access.Need(access.LibraryRead),
	"libraryPeople":      access.Need(access.LibraryRead),
	"libraryRecovery":    access.Need(access.LibraryRead),
	"votes":              access.Need(access.LibraryRead),
	"votesRecovery":      access.Need(access.LibraryRead),
	"vibeCards":          access.Need(access.LibraryRead).When(settings.FeatureVibes),
}

// liveView is what a set of grants may see of the live state.
type liveView map[string]bool

func (s *Server) liveView(grants access.Set) liveView {
	view := liveView{}
	for field, policy := range liveFields {
		if policy.Feature != "" && !s.Settings.Bool(policy.Feature) {
			continue
		}
		if policy.Public || grants.Has(policy.Permission) {
			view[field] = true
		}
	}
	return view
}

func (v liveView) same(other liveView) bool {
	if len(v) != len(other) {
		return false
	}
	for field := range v {
		if !other[field] {
			return false
		}
	}
	return true
}

// serveLive streams the live state for as long as the caller may read it.
// When access changes (a setting, a role, a suspension, revoked sessions)
// the stream checks again: it ends if the caller may no longer read it, or
// may now see different fields, and the browser reconnects for a snapshot
// that matches.
func (s *Server) serveLive(e *core.RequestEvent, policy access.Policy) error {
	_ = http.NewResponseController(e.Response).SetWriteDeadline(time.Time{})
	view := s.liveView(s.Actor(e).Grants)
	ctx, cancel := s.whileAllowed(e, policy, func(grants access.Set) bool { return s.liveView(grants).same(view) })
	defer cancel()
	e.Response.Header().Set("Referrer-Policy", "no-referrer")
	s.Stream.ServeHTTP(e.Response, e.Request.WithContext(live.WithView(ctx, func(field string) bool { return view[field] })))
	return nil
}

// whileAllowed is the request's context, cancelled at the first access
// change after which the caller no longer holds policy, or keep (when given)
// refuses their grants. Long-lived responses (streams) serve under it.
func (s *Server) whileAllowed(e *core.RequestEvent, policy access.Policy, keep func(access.Set) bool) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(e.Request.Context())
	var personID, tokenKey string
	if actor := s.Actor(e); actor.Person != nil {
		personID, tokenKey = actor.Person.Id, actor.Person.TokenKey()
	}
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case <-s.accessChanges():
				grants, ok := s.liveGrants(policy, personID, tokenKey)
				if !ok || keep != nil && !keep(grants) {
					cancel()
					return
				}
			}
		}
	}()
	return ctx, cancel
}

// liveGrants re-checks a long-lived request: the person must still be
// active with the same sessions, and their role (or nobody's, for an
// anonymous stream) must still hold the policy. It returns their grants now.
func (s *Server) liveGrants(policy access.Policy, personID, tokenKey string) (access.Set, bool) {
	if policy.Feature != "" && !s.Settings.Bool(policy.Feature) {
		return nil, false
	}
	var person *core.Record
	if personID != "" {
		fresh, err := s.App.FindRecordById(People, personID)
		if err != nil || fresh.TokenKey() != tokenKey || fresh.GetString(access.StatusField) != access.Active {
			return nil, false
		}
		person = fresh
	}
	grants := s.Grants(access.RoleOf(person))
	return grants, policy.Public || grants.Has(policy.Permission)
}

// stillAllowed reports whether a long-lived request may go on.
func (s *Server) stillAllowed(policy access.Policy, personID, tokenKey string) bool {
	_, ok := s.liveGrants(policy, personID, tokenKey)
	return ok
}

// ---- Stream tickets ---------------------------------------------------------

const (
	// liveTicketTTL is how long a ticket waits to be used.
	liveTicketTTL = 60 * time.Second
	// liveTicketLimit bounds outstanding tickets.
	liveTicketLimit = 4096
	// liveTicketPath is the only route that accepts a ticket.
	liveTicketPath = "/api/events"
)

type liveTicket struct {
	person   string
	tokenKey string
	expires  time.Time
}

// liveTickets are single-use, short-lived stand-ins for a session token in
// the live stream's URL: EventSource can't send an Authorization header,
// and a session token in a URL ends up in logs and history. Only a hash is
// kept, in memory: a restart drops outstanding tickets, and the browser asks
// for another.
type liveTickets struct {
	mu      sync.Mutex
	tickets map[[32]byte]liveTicket
}

var errTicketsBusy = &PlayerError{Msg: "Too many live connections. Try again in a moment.", Status: http.StatusTooManyRequests, Code: "rate_limited"}

func (t *liveTickets) issue(person *core.Record, now time.Time) (string, error) {
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	token := hex.EncodeToString(raw[:])
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.tickets == nil {
		t.tickets = map[[32]byte]liveTicket{}
	}
	for key, ticket := range t.tickets {
		if !now.Before(ticket.expires) {
			delete(t.tickets, key)
		}
	}
	if len(t.tickets) >= liveTicketLimit {
		return "", errTicketsBusy
	}
	t.tickets[sha256.Sum256([]byte(token))] = liveTicket{person: person.Id, tokenKey: person.TokenKey(), expires: now.Add(liveTicketTTL)}
	return token, nil
}

// redeem uses a ticket up, valid or not.
func (t *liveTickets) redeem(token string, now time.Time) (liveTicket, bool) {
	if len(token) != 64 {
		return liveTicket{}, false
	}
	key := sha256.Sum256([]byte(token))
	t.mu.Lock()
	defer t.mu.Unlock()
	ticket, ok := t.tickets[key]
	delete(t.tickets, key)
	return ticket, ok && now.Before(ticket.expires)
}

// ticketPerson is the person a live stream ticket stands for: still active,
// with the sessions they had when it was issued.
func (s *Server) ticketPerson(e *core.RequestEvent) *core.Record {
	if e.Request.URL.Path != liveTicketPath || e.Request.Method != http.MethodGet {
		return nil
	}
	token := e.Request.URL.Query().Get("ticket")
	if token == "" {
		return nil
	}
	ticket, ok := s.liveTickets.redeem(token, time.Now())
	if !ok {
		return nil
	}
	person, err := s.App.FindRecordById(People, ticket.person)
	if err != nil || person.TokenKey() != ticket.tokenKey || person.GetString(access.StatusField) != access.Active {
		return nil
	}
	return person
}

// liveTicket answers POST /api/events/ticket for a signed-in person.
func (s *Server) liveTicket(e *core.RequestEvent, _ M) (any, error) {
	actor := s.Actor(e)
	if actor.Person == nil {
		return nil, errJoinFirst
	}
	token, err := s.liveTickets.issue(actor.Person, time.Now())
	if err != nil {
		return nil, err
	}
	return M{"ticket": token, "expiresIn": int(liveTicketTTL / time.Second)}, nil
}
