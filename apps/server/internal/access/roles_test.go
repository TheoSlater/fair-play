package access

import (
	"errors"
	"testing"
)

func TestConfiguredRolesNeverHoldProtectedPermissions(t *testing.T) {
	roles := Configured{Member: []Permission{QueueRead, RolesAssign, SettingsManage}, Guest: []Permission{}}
	member := roles.Grants(Member)
	if !member.Has(QueueRead) || member.Has(RolesAssign) || member.Has(SettingsManage) {
		t.Fatalf("member: %v", member.List())
	}
	if len(roles.Grants(Guest)) != 0 {
		t.Fatal("an empty list means no permissions, not the defaults")
	}
	if !roles.Grants(Administrator).Covers(Defaults(Administrator, false)) {
		t.Fatal("administrators always hold everything")
	}
	if !(Configured{}).Grants(Member).Covers(Defaults(Member, false)) {
		t.Fatal("nil keeps the defaults")
	}
}

func TestAssignAsRefusesSelfEscalationAndInactive(t *testing.T) {
	app := peopleApp(t)
	admin, member, guest := person(t, app, "Ada", false), person(t, app, "Mo", false), person(t, app, "Gus", true)
	if err := Grant(app, admin.Id); err != nil {
		t.Fatal(err)
	}
	roles := Configured{}
	if err := AssignAs(app, member.Id, member.Id, Administrator, roles); !errors.Is(err, ErrSelf) {
		t.Fatalf("self: %v", err)
	}
	if err := AssignAs(app, member.Id, guest.Id, Member, roles); !errors.Is(err, ErrNotAllowed) {
		t.Fatalf("member assigning: %v", err)
	}
	if err := AssignAs(app, admin.Id, guest.Id, Member, roles); err != nil {
		t.Fatal(err)
	}
	if RoleOf(reload(t, app, guest)) != Member {
		t.Fatal("guest not promoted")
	}
	if err := AssignAs(app, admin.Id, member.Id, Member, roles); err != nil || reload(t, app, member).GetString(RoleField) != "" {
		t.Fatalf("a member's default role is stored empty: %v", err)
	}
	m := reload(t, app, member)
	m.Set(StatusField, Suspended)
	if err := app.Save(m); err != nil {
		t.Fatal(err)
	}
	if err := AssignAs(app, admin.Id, member.Id, Administrator, roles); !errors.Is(err, ErrInactive) {
		t.Fatalf("inactive: %v", err)
	}
	a := reload(t, app, admin)
	a.Set(StatusField, Suspended)
	if err := app.Save(a); !errors.Is(err, ErrLastAdmin) {
		t.Fatalf("suspending the last active admin: %v", err)
	}
}
