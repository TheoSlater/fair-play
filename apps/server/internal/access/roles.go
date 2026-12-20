package access

import (
	"errors"

	"github.com/pocketbase/pocketbase/core"
)

// Configurable roles.
//
// Administrators always hold every permission and cannot be reconfigured.
// Members and guests start with the built-in defaults (Defaults); an
// instance may replace either list (settings roles.member and roles.guest),
// but never with a protected permission: managing settings, people, roles,
// invitations, providers, logs or people's data stays with administrators.

// protected are the permissions that manage the instance itself.
var protected = map[Permission]bool{
	SettingsRead: true, SettingsManage: true, PeopleManage: true, RolesAssign: true,
	InvitationsManage: true, ProvidersManage: true, LogsRead: true, DataManage: true,
}

// Protected reports a permission only administrators may hold.
func Protected(p Permission) bool { return protected[p] }

// Describe is a permission's description, or its name when unregistered.
func Describe(p Permission) string {
	for _, info := range Registry {
		if info.Permission == p {
			return info.Description
		}
	}
	return string(p)
}

// Configured is the instance's role configuration.
type Configured struct {
	// Member and Guest replace the built-in permissions when not nil.
	Member, Guest []Permission
	// PublicRead is access.publicRead: what people who haven't joined may read.
	PublicRead bool
}

// Grants is what a role may do under this configuration.
func (c Configured) Grants(role Role) Set {
	var custom []Permission
	switch role {
	case Member:
		custom = c.Member
	case Guest:
		custom = c.Guest
	}
	if custom == nil {
		return Defaults(role, c.PublicRead)
	}
	out := Set{}
	for _, p := range custom {
		if Known(p) && !Protected(p) {
			out[p] = true
		}
	}
	return out
}

// Permissions converts stored names, keeping nil (the built-in list) as nil.
func Permissions(names []string) []Permission {
	if names == nil {
		return nil
	}
	out := make([]Permission, 0, len(names))
	for _, name := range names {
		out = append(out, Permission(name))
	}
	return out
}

// ErrSelf refuses changing your own role.
var ErrSelf = errors.New("You can't change your own role.")

// ErrInactive refuses giving a role to someone suspended or removed.
var ErrInactive = errors.New("Reactivate this person first.")

// AssignAs gives target a role on behalf of actor under the instance's
// configuration. The actor must hold roles.assign, may not change their own
// role (no self-escalation, and no admin locking themselves out), and must
// cover both the target's current role and the new one: only an
// administrator changes an administrator. The last administrator keeps the
// role (BindGuards). Everything is read and written in one transaction.
func AssignAs(app core.App, actorID, targetID string, role Role, roles Configured) error {
	if !Valid(role) {
		return ErrRole
	}
	if actorID == targetID {
		return ErrSelf
	}
	return app.RunInTransaction(func(tx core.App) error {
		actor, err := tx.FindRecordById(People, actorID)
		if err != nil || actor.GetString(StatusField) != "" {
			return ErrNotAllowed
		}
		mine := roles.Grants(RoleOf(actor))
		if !mine.Has(RolesAssign) {
			return ErrNotAllowed
		}
		target, err := tx.FindRecordById(People, targetID)
		if err != nil {
			return err
		}
		if target.GetString(StatusField) != "" {
			return ErrInactive
		}
		if !mine.Covers(roles.Grants(role)) || !mine.Covers(roles.Grants(RoleOf(target))) {
			return ErrEscalation
		}
		// The kind of person's default is stored as empty (see RoleOf).
		if role == Member && !target.GetBool("guest") || role == Guest && target.GetBool("guest") {
			target.Set(RoleField, "")
		} else {
			target.Set(RoleField, string(role))
		}
		return tx.Save(target)
	})
}

// StatusField is the people field marking a suspended or removed person;
// empty is active.
const StatusField = "status"

// Statuses.
const (
	Active    = ""
	Suspended = "suspended"
	Removed   = "removed"
)
