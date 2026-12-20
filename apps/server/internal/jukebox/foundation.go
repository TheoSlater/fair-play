package jukebox

// Foundations: migrations, application settings, the route policy table and
// the one authorisation check every route goes through. See
// docs/generalisation/foundations.md for the model and its API.

import (
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/nexdynamic/fair-play/internal/access"
	"github.com/nexdynamic/fair-play/internal/migrate"
	"github.com/nexdynamic/fair-play/internal/settings"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/router"
)

// Migrations after the EnsureSchema baseline, in order. Never edit or reorder
// one that has shipped; add the next number.
var Migrations = []migrate.Migration{
	{ID: 1, Name: "app settings", Up: settings.EnsureCollection},
	{ID: 2, Name: "people roles", Up: func(tx core.App) error {
		people, err := tx.FindCollectionByNameOrId(People)
		if err != nil {
			return err
		}
		if people.Fields.GetByName(access.RoleField) == nil {
			people.Fields.Add(&core.TextField{Name: access.RoleField, Max: 16})
		}
		return tx.Save(people)
	}},
	{ID: 3, Name: "identity", Up: identityMigration},
	{ID: 4, Name: "music services and catalogue", Up: migrateProviders},
}

// Prepare readies a database for this version of Fair Play: the baseline
// schema, then every pending migration, then a check that the environment's
// enforced settings are valid. It installs the role guards. Run it once per
// app before New, from the server and from every command that writes.
func Prepare(app core.App, google GoogleConfig) error {
	if err := EnsureSchema(app, google); err != nil {
		return err
	}
	if _, err := migrate.Run(app, Migrations, migrate.Options{Log: app.Logger().Info}); err != nil {
		return err
	}
	store, err := settings.Open(app, settings.Instance(), settings.Options{Getenv: googleWorkspaceEnv(google, nil)})
	if err != nil {
		return err
	}
	if err := applyPeopleAuth(app, store); err != nil {
		return err
	}
	access.BindGuards(app)
	return nil
}

// RouteInfo is one registered route and its policy.
type RouteInfo struct {
	Method string
	Path   string
	Policy access.Policy
}

// RouteTable lists the routes in registration order (docs/generalisation/routes.md).
func (s *Server) RouteTable() []RouteInfo { return append([]RouteInfo(nil), s.routes...) }

// handle registers a route behind its policy. It is the only way Fair Play
// adds a route.
func (s *Server) handle(r *router.Router[*core.RequestEvent], method, path string, policy access.Policy, h func(*core.RequestEvent) error) {
	if policy.Permission == "" && !policy.Public {
		panic("route without a policy: " + method + " " + path)
	}
	s.routes = append(s.routes, RouteInfo{Method: method, Path: path, Policy: policy})
	r.Route(method, path, func(e *core.RequestEvent) error {
		if err := s.Authorize(e, policy); err != nil {
			return s.replyError(e, err, "")
		}
		return h(e)
	})
}

const actorKey = "fairplay.actor"

// Actor is who is asking and what they may do.
type Actor struct {
	Person *core.Record // nil: nobody has joined in this browser
	Role   access.Role
	Grants access.Set
}

// ActorOf is the request's actor, as Authorize found it.
func ActorOf(e *core.RequestEvent) *Actor {
	actor, _ := e.Get(actorKey).(*Actor)
	return actor
}

// Actor resolves who is asking: the PocketBase auth record when it belongs
// to an active person, with the permissions the instance gives their role.
// A suspended or removed person is nobody (their sessions were revoked as
// well). Legacy browser tokens no longer identify anyone here: /api/me
// exchanges them once for a session.
func (s *Server) Actor(e *core.RequestEvent) *Actor {
	if actor := ActorOf(e); actor != nil {
		return actor
	}
	var person *core.Record
	if e.Auth != nil && e.Auth.Collection().Name == People && e.Auth.GetString(access.StatusField) == access.Active {
		person = e.Auth
	}
	if person == nil {
		person = s.ticketPerson(e)
	}
	role := access.RoleOf(person)
	actor := &Actor{Person: person, Role: role, Grants: s.Grants(role)}
	e.Set(actorKey, actor)
	return actor
}

// denials are the answers when a guest lacks what members have, so the
// browser can offer sign-in in place.
var denials = map[access.Permission]*PlayerError{
	access.LikesVote:       {Msg: "Sign in to change likes.", Status: 403, Code: "likes_sign_in"},
	access.LibraryEdit:     {Msg: "Sign in to change the library.", Status: 403, Code: "library_sign_in"},
	access.GenresEdit:      {Msg: "Sign in to change the library.", Status: 403, Code: "library_sign_in"},
	access.DiagnosticsRead: {Msg: "Sign in to use the developer tools.", Status: 403, Code: "developer_sign_in"},
}

// Authorize is the check every route makes: its feature must be on, and the
// actor must hold its permission.
func (s *Server) Authorize(e *core.RequestEvent, policy access.Policy) error {
	if policy.Feature != "" && !s.Settings.Bool(policy.Feature) {
		return &PlayerError{Msg: "This is switched off.", Status: http.StatusNotFound, Code: "feature_off"}
	}
	if policy.Public {
		return nil
	}
	actor := s.Actor(e)
	if actor.Grants.Has(policy.Permission) {
		return nil
	}
	if denial, ok := denials[policy.Permission]; ok && (actor.Person == nil || actor.Role == access.Guest) {
		copied := *denial
		return &copied
	}
	if actor.Person == nil {
		if s.Grants(access.Guest).Has(policy.Permission) {
			return errJoinFirst
		}
		return &PlayerError{Msg: "Join to see this.", Status: http.StatusUnauthorized, Code: "join_required"}
	}
	return &PlayerError{Msg: "You don't have access to this.", Status: http.StatusForbidden, Code: "forbidden"}
}

// Clock is now on the instance's clock: the configured time zone, or the
// server's own when none is set.
func (s *Server) Clock() time.Time {
	now := s.Cfg.Now()
	if s.Settings != nil && s.Settings.String(settings.InstanceTimezone) != "" {
		return now.In(s.Settings.Zone())
	}
	return now
}

// Zone is the instance's time zone for days, hours and stats.
func (s *Server) Zone() *time.Location {
	if s.Settings == nil {
		return time.Local
	}
	return s.Settings.Zone()
}

// Room is the instance's word for where the music plays ("office").
func (s *Server) Room() string {
	if s.Settings == nil {
		return "room"
	}
	return s.Settings.String(settings.TermsRoom)
}

// MixName is the vibe that plays the whole library ("Office Mix").
func (s *Server) MixName() string { return titleWords(s.Room()) + " Mix" }

func titleWords(text string) string {
	words := strings.Fields(text)
	for i, w := range words {
		r, size := utf8.DecodeRuneInString(w)
		words[i] = string(unicode.ToUpper(r)) + w[size:]
	}
	return strings.Join(words, " ")
}

// publishSettings sends the public settings to every browser.
func (s *Server) publishSettings(snapshot settings.Snapshot) {
	s.Events.Update(M{"settings": snapshot})
}

// settingsChanged follows a change an admin made.
func (s *Server) settingsChanged(snapshot settings.Snapshot) {
	s.publishSettings(snapshot)
	s.playbackSettingsChanged()
	if !s.Settings.Bool(settings.FeatureVibes) && s.Engine != nil && s.Engine.vibe() != nil {
		if _, err := s.Engine.SetVibe("", ""); err != nil {
			s.App.Logger().Warn("vibes switched off", "error", err)
		}
	}
	// The mix's name and the room's word appear in the queue, vibes and library.
	s.PublishQueue()
}

func (s *Server) publicSettings(*core.RequestEvent) (any, error) { return s.Settings.Public(), nil }

func (s *Server) adminSettings(*core.RequestEvent) (any, error) {
	return M{"revision": s.Settings.Revision(), "settings": s.Settings.Describe()}, nil
}

// changeSetting stores {key, value} or resets {key, reset: true}.
func (s *Server) changeSetting(e *core.RequestEvent, body M) (any, error) {
	if s.Cfg.ReadOnly {
		return nil, userErr("Settings are read-only here.")
	}
	key := Str(body, "key")
	by := ""
	if actor := ActorOf(e); actor != nil && actor.Person != nil {
		by = actor.Person.Id
	}
	var err error
	if Bool(body, "reset") {
		if err = s.checkSettingChanges(e, map[string]any{key: nil}); err == nil {
			err = s.Settings.Reset(key, by)
		}
	} else if value, ok := body["value"]; ok {
		var checked any
		if checked, err = s.Settings.Check(key, value); err == nil {
			if err = s.checkSettingChanges(e, map[string]any{key: checked}); err == nil {
				err = s.Settings.Set(key, value, by)
			}
		}
	} else {
		return nil, userErr("Choose a value or reset to the default.")
	}
	if err != nil {
		return nil, settingError(err)
	}
	return s.adminSettings(e)
}

// claimAdmin makes the person asking an administrator with the bootstrap token.
func (s *Server) claimAdmin(e *core.RequestEvent, body M) (any, error) {
	person, err := s.Person(e, body)
	if err != nil {
		return nil, err
	}
	if err := s.limited(e, limitClaim); err != nil {
		return nil, err
	}
	if admins, err := access.Admins(s.App); err != nil {
		return nil, err
	} else if len(admins) > 0 {
		s.bootstrap.Retire()
	}
	if !s.bootstrap.Redeem(Str(body, "code")) {
		return nil, &PlayerError{Msg: "That code didn't work.", Status: http.StatusForbidden, Code: "bad_code"}
	}
	if err := access.Grant(s.App, person.Id); err != nil {
		return nil, err
	}
	s.App.Logger().Info("administrator added with the bootstrap code", "person", person.Id)
	fresh, err := s.App.FindRecordById(People, person.Id)
	if err != nil {
		return nil, err
	}
	return s.WithToken(fresh)
}

// offerBootstrap prints a one-time code while no administrator exists.
func (s *Server) offerBootstrap() error {
	admins, err := access.Admins(s.App)
	if err != nil || len(admins) > 0 {
		return err
	}
	var code string
	s.bootstrap, code = access.NewBootstrap()
	// Printed, not logged: PocketBase's log is kept in the database.
	fmt.Printf("\nFair Play has no administrator. Redeem this one-time code from a browser that has joined\n"+
		"(POST /api/admin/claim {\"code\": …}), or run `fairplay admin grant <person id>`:\n\n    %s\n\n", code)
	return nil
}
