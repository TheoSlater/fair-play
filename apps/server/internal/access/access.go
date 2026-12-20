// Package access is Fair Play's permission model: a registry of permissions,
// the built-in roles and what each may do, the policy every HTTP route
// declares, and the data-layer guards on who holds which role.
//
// A person's role is the people.role field. Empty means the default for the
// kind of person: guests (people.guest) are Guest, everyone else Member.
// A browser with no person at all is Anonymous, which is not a role anyone
// holds; it may read only what the instance makes public.
//
// Administrators are never chosen by name or email. The first is made with a
// one-time bootstrap token (Bootstrap) printed to the server's log, or from
// the command line by person id (fairplay admin grant <id>).
package access

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"sync"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
)

// People is the auth collection that holds roles (jukebox.People).
const People = "people"

// RoleField is the people field that stores a role.
const RoleField = "role"

// Permission names one thing a person may do.
type Permission string

const (
	QueueRead         Permission = "queue.read"         // the queue, the player and the live stream
	QueueRequest      Permission = "queue.request"      // add, reorder, remove and retry your own requests
	QueueManage       Permission = "queue.manage"       // change anyone's requests
	PlaybackControl   Permission = "playback.control"   // start, pause, resume and release
	PlaybackSkip      Permission = "playback.skip"      // skip any track (your own request needs only playback.control)
	PlaybackVolume    Permission = "playback.volume"    // change the volume
	VibeSet           Permission = "vibe.set"           // choose the vibe
	SearchUse         Permission = "search.use"         // search, browse sources and open playlist links
	LibraryRead       Permission = "library.read"       // the library, genres, likes and vibes
	LibraryEdit       Permission = "library.edit"       // add, remove and organise library tracks and collections
	GenresEdit        Permission = "genres.edit"        // tag tracks with genres
	LikesVote         Permission = "likes.vote"         // like and unlike tracks
	AccountsOwn       Permission = "accounts.own"       // claim, switch and set up your own music accounts
	AccountsManage    Permission = "accounts.manage"    // anyone's music accounts
	StatsOwn          Permission = "stats.own"          // your own stats
	RecordRead        Permission = "record.read"        // Track Record stories
	DiagnosticsRead   Permission = "diagnostics.read"   // the developer console and diagnostics
	SettingsRead      Permission = "settings.read"      // every setting, including admin-only ones
	SettingsManage    Permission = "settings.manage"    // change settings
	PeopleManage      Permission = "people.manage"      // rename, remove and merge people
	RolesAssign       Permission = "roles.assign"       // give people roles
	InvitationsManage Permission = "invitations.manage" // invite people
	ProvidersManage   Permission = "providers.manage"   // music sources, the player and metadata services
	LogsRead          Permission = "logs.read"          // the server's logs, which name people and what they did
	DataManage        Permission = "data.manage"        // export anyone's data and run retention
)

// Info describes a permission.
type Info struct {
	Permission  Permission `json:"permission"`
	Description string     `json:"description"`
	// Admin marks permissions only administrators hold by default.
	Admin bool `json:"admin"`
}

// Registry lists every permission, in display order.
var Registry = []Info{
	{QueueRead, "See the queue and what's playing", false},
	{QueueRequest, "Request tracks and manage your own requests", false},
	{QueueManage, "Change anyone's requests", true},
	{PlaybackControl, "Start and pause the music, and skip your own requests", false},
	{PlaybackSkip, "Skip any track", false},
	{PlaybackVolume, "Change the volume", false},
	{VibeSet, "Choose the vibe", false},
	{SearchUse, "Search music sources and open links", false},
	{LibraryRead, "See the library, likes and vibes", false},
	{LibraryEdit, "Add to and organise the library", false},
	{GenresEdit, "Tag tracks with genres", false},
	{LikesVote, "Like tracks", false},
	{AccountsOwn, "Use and set up your own music accounts", false},
	{AccountsManage, "Manage anyone's music accounts", true},
	{StatsOwn, "See your own stats", false},
	{RecordRead, "See Track Record", false},
	{DiagnosticsRead, "Use the developer console", false},
	{SettingsRead, "See every setting", true},
	{SettingsManage, "Change settings", true},
	{PeopleManage, "Manage people", true},
	{RolesAssign, "Give people roles", true},
	{InvitationsManage, "Invite people", true},
	{ProvidersManage, "Manage music sources and services", true},
	{LogsRead, "Read the server logs", true},
	{DataManage, "Export people's data", true},
}

// Known reports a registered permission.
func Known(p Permission) bool {
	for _, info := range Registry {
		if info.Permission == p {
			return true
		}
	}
	return false
}

// Role is a set of permissions people hold.
type Role string

const (
	Administrator Role = "admin"
	Member        Role = "member"
	Guest         Role = "guest"
	// Anonymous is a browser with no person; nobody holds it.
	Anonymous Role = "anonymous"
)

// Assignable roles, strongest first.
var Assignable = []Role{Administrator, Member, Guest}

// Set is a set of permissions.
type Set map[Permission]bool

// Has reports a permission in the set.
func (s Set) Has(p Permission) bool { return s[p] }

// Covers reports whether s holds every permission in other.
func (s Set) Covers(other Set) bool {
	for p, held := range other {
		if held && !s[p] {
			return false
		}
	}
	return true
}

// List is the set's permissions, sorted.
func (s Set) List() []Permission {
	out := make([]Permission, 0, len(s))
	for p, held := range s {
		if held {
			out = append(out, p)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

func setOf(ps ...Permission) Set {
	s := Set{}
	for _, p := range ps {
		s[p] = true
	}
	return s
}

var (
	anonymousRead = []Permission{QueueRead, LibraryRead}
	guestDefaults = append([]Permission{QueueRequest, PlaybackControl, PlaybackSkip, PlaybackVolume, VibeSet, SearchUse,
		AccountsOwn, StatsOwn, RecordRead}, anonymousRead...)
	// The developer console shows everyone's searches and requests by name:
	// members, not guests (roles.guest can add it back).
	memberDefaults = append([]Permission{LibraryEdit, GenresEdit, LikesVote, DiagnosticsRead}, guestDefaults...)
)

// Defaults is a role's built-in permissions. publicRead is the instance's
// access.publicRead setting: whether people who haven't joined may read.
func Defaults(role Role, publicRead bool) Set {
	switch role {
	case Administrator:
		all := Set{}
		for _, info := range Registry {
			all[info.Permission] = true
		}
		return all
	case Member:
		return setOf(memberDefaults...)
	case Guest:
		return setOf(guestDefaults...)
	case Anonymous:
		if publicRead {
			return setOf(anonymousRead...)
		}
	}
	return Set{}
}

// Valid reports an assignable role.
func Valid(role Role) bool {
	for _, r := range Assignable {
		if r == role {
			return true
		}
	}
	return false
}

// RoleOf is a person's role; nil is Anonymous.
func RoleOf(person *core.Record) Role {
	if person == nil {
		return Anonymous
	}
	if role := Role(person.GetString(RoleField)); Valid(role) {
		return role
	}
	if person.GetBool("guest") {
		return Guest
	}
	return Member
}

// Policy is what an HTTP route requires. Every route declares one.
type Policy struct {
	// Permission the actor must hold; empty with Public set.
	Permission Permission
	// Public routes need no permission: the page itself, artwork, joining and
	// signing in, the public settings. Their handlers do their own checks.
	Public bool
	// Feature is a settings key (a feature flag) that must be on.
	Feature string
	// Note explains a public route or an extra check made by the handler.
	Note string
}

// Need is a policy requiring a permission.
func Need(p Permission) Policy {
	if !Known(p) {
		panic("access: unknown permission " + string(p))
	}
	return Policy{Permission: p}
}

// Open is a public policy with the reason it is public.
func Open(note string) Policy { return Policy{Public: true, Note: note} }

// When adds a feature flag to a policy.
func (p Policy) When(feature string) Policy { p.Feature = feature; return p }

// Explain adds a note to a policy.
func (p Policy) Explain(note string) Policy { p.Note = note; return p }

// String is the policy as the route table shows it.
func (p Policy) String() string {
	out := string(p.Permission)
	if p.Public {
		out = "public"
	}
	if p.Feature != "" {
		out += " (when " + p.Feature + ")"
	}
	return out
}

// Errors from the role guards.
var (
	ErrLastAdmin  = errors.New("Fair Play needs at least one administrator.")
	ErrEscalation = errors.New("You can't give a role with more access than your own.")
	ErrNotAllowed = errors.New("You can't change roles.")
	ErrRole       = errors.New("Choose a role: admin, member or guest.")
)

// BindGuards installs the data-layer guards on the people collection. They
// run inside the saving transaction, whoever saves: Fair Play's routes, the
// command line or the PocketBase dashboard.
//   - a role must be assignable (or empty);
//   - nobody is created an administrator;
//   - the last active administrator can't lose the role, be suspended or
//     removed, or be deleted.
func BindGuards(app core.App) {
	app.OnRecordCreateExecute(People).BindFunc(func(e *core.RecordEvent) error {
		role := Role(e.Record.GetString(RoleField))
		if role != "" && !Valid(role) {
			return ErrRole
		}
		if role == Administrator {
			return ErrEscalation
		}
		return e.Next()
	})
	app.OnRecordUpdateExecute(People).BindFunc(func(e *core.RecordEvent) error {
		role := Role(e.Record.GetString(RoleField))
		if role != "" && !Valid(role) {
			return ErrRole
		}
		before := Role(e.Record.Original().GetString(RoleField))
		wasActive := e.Record.Original().GetString(StatusField) == Active
		if before == Administrator && wasActive && (role != Administrator || e.Record.GetString(StatusField) != Active) {
			if err := keepAnAdmin(e.App, e.Record.Id); err != nil {
				return err
			}
		}
		return e.Next()
	})
	app.OnRecordDeleteExecute(People).BindFunc(func(e *core.RecordEvent) error {
		if Role(e.Record.GetString(RoleField)) == Administrator {
			if err := keepAnAdmin(e.App, e.Record.Id); err != nil {
				return err
			}
		}
		return e.Next()
	})
}

// keepAnAdmin fails unless an active administrator other than id remains. It reads
// through app, the transaction the change runs in; SQLite serialises writers,
// so two demotions can't both see the other as the remaining admin.
func keepAnAdmin(app core.App, id string) error {
	var others struct {
		N int `db:"n"`
	}
	err := app.DB().Select("count(*) AS n").From(People).
		Where(dbx.HashExp{RoleField: string(Administrator), StatusField: Active}).AndWhere(dbx.Not(dbx.HashExp{"id": id})).One(&others)
	if err != nil {
		return err
	}
	if others.N == 0 {
		return ErrLastAdmin
	}
	return nil
}

// Assign gives target a role on behalf of actor, who must hold roles.assign,
// every permission of the new role, and every permission of the target's
// current role (nobody demotes someone with more access than they have).
func Assign(app core.App, actor *core.Record, targetID string, role Role) error {
	if !Valid(role) {
		return ErrRole
	}
	mine := Defaults(RoleOf(actor), false)
	if actor == nil || !mine.Has(RolesAssign) {
		return ErrNotAllowed
	}
	return app.RunInTransaction(func(tx core.App) error {
		target, err := tx.FindRecordById(People, targetID)
		if err != nil {
			return err
		}
		if !mine.Covers(Defaults(role, false)) || !mine.Covers(Defaults(RoleOf(target), false)) {
			return ErrEscalation
		}
		target.Set(RoleField, string(role))
		return tx.Save(target)
	})
}

// Grant makes a person an administrator with no acting person: only the
// bootstrap token and the command line call it.
func Grant(app core.App, targetID string) error {
	target, err := app.FindRecordById(People, targetID)
	if err != nil {
		return fmt.Errorf("no person with id %q", targetID)
	}
	target.Set(RoleField, string(Administrator))
	return app.Save(target)
}

// Revoke returns an administrator to their default role (command line).
func Revoke(app core.App, targetID string) error {
	target, err := app.FindRecordById(People, targetID)
	if err != nil {
		return fmt.Errorf("no person with id %q", targetID)
	}
	target.Set(RoleField, "")
	return app.Save(target)
}

// Admins lists the active administrators.
func Admins(app core.App) ([]*core.Record, error) {
	return app.FindAllRecords(People, dbx.HashExp{RoleField: string(Administrator), StatusField: Active})
}

// Bootstrap is a one-time token that makes whoever redeems it an
// administrator. It exists only in memory, while no administrator does; a
// restart issues a new one. Wrong guesses don't retire it (that would let
// anyone block setup); the routes that redeem it rate-limit each address.
type Bootstrap struct {
	mu     sync.Mutex
	digest [32]byte
	live   bool
}

// NewBootstrap issues a token and returns it for printing.
func NewBootstrap() (*Bootstrap, string) {
	var raw [24]byte
	if _, err := rand.Read(raw[:]); err != nil {
		panic(err)
	}
	token := hex.EncodeToString(raw[:])
	return &Bootstrap{digest: sha256.Sum256([]byte(token)), live: true}, token
}

// Live reports an unused token.
func (b *Bootstrap) Live() bool {
	if b == nil {
		return false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.live
}

// Redeem spends the token if it matches.
func (b *Bootstrap) Redeem(token string) bool {
	if b == nil {
		return false
	}
	digest := sha256.Sum256([]byte(token))
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.live {
		return false
	}
	if subtle.ConstantTimeCompare(digest[:], b.digest[:]) != 1 {
		return false
	}
	b.live = false
	return true
}

// Retire ends the token (an administrator now exists).
func (b *Bootstrap) Retire() {
	if b != nil {
		b.mu.Lock()
		b.live = false
		b.mu.Unlock()
	}
}
