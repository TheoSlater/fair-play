package access

import (
	"errors"
	"testing"

	"github.com/pocketbase/pocketbase/core"
	_ "github.com/pocketbase/pocketbase/migrations"
)

func peopleApp(t *testing.T) core.App {
	t.Helper()
	app := core.NewBaseApp(core.BaseAppConfig{DataDir: t.TempDir()})
	if err := app.Bootstrap(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.ResetBootstrapState() })
	people := core.NewAuthCollection(People)
	people.Fields.Add(&core.TextField{Name: "name"}, &core.BoolField{Name: "guest"}, &core.TextField{Name: RoleField, Max: 16}, &core.TextField{Name: StatusField, Max: 16})
	if email, ok := people.Fields.GetByName("email").(*core.EmailField); ok {
		email.Required = false
	}
	if err := app.Save(people); err != nil {
		t.Fatal(err)
	}
	BindGuards(app)
	return app
}

func person(t *testing.T, app core.App, name string, guest bool) *core.Record {
	t.Helper()
	collection, _ := app.FindCollectionByNameOrId(People)
	record := core.NewRecord(collection)
	record.Set("name", name)
	record.Set("guest", guest)
	record.SetRandomPassword()
	if err := app.Save(record); err != nil {
		t.Fatal(err)
	}
	return record
}

func reload(t *testing.T, app core.App, r *core.Record) *core.Record {
	t.Helper()
	fresh, err := app.FindRecordById(People, r.Id)
	if err != nil {
		t.Fatal(err)
	}
	return fresh
}

func TestRoleDefaultsNest(t *testing.T) {
	admin, member, guest := Defaults(Administrator, true), Defaults(Member, true), Defaults(Guest, true)
	if !admin.Covers(member) || !member.Covers(guest) || !guest.Covers(Defaults(Anonymous, true)) {
		t.Fatal("each role holds everything the weaker one does")
	}
	if len(Defaults(Anonymous, false)) != 0 {
		t.Fatal("without public listening, nobody who hasn't joined reads anything")
	}
	for _, info := range Registry {
		if !admin.Has(info.Permission) {
			t.Fatal("administrators hold every permission")
		}
		if info.Admin && member.Has(info.Permission) {
			t.Fatalf("%s is for administrators", info.Permission)
		}
	}
	if member.Has(RolesAssign) || guest.Has(LikesVote) {
		t.Fatal("defaults")
	}
}

func TestRoleOf(t *testing.T) {
	app := peopleApp(t)
	g, m := person(t, app, "G", true), person(t, app, "M", false)
	if RoleOf(nil) != Anonymous || RoleOf(g) != Guest || RoleOf(m) != Member {
		t.Fatal(RoleOf(g), RoleOf(m))
	}
	m.Set(RoleField, "superuser")
	if err := app.Save(m); !errors.Is(err, ErrRole) {
		t.Fatalf("unknown role saved: %v", err)
	}
}

func TestNobodyIsCreatedAnAdministrator(t *testing.T) {
	app := peopleApp(t)
	collection, _ := app.FindCollectionByNameOrId(People)
	record := core.NewRecord(collection)
	record.Set("name", "Sneaky")
	record.Set(RoleField, "admin")
	record.SetRandomPassword()
	if err := app.Save(record); !errors.Is(err, ErrEscalation) {
		t.Fatalf("created an administrator: %v", err)
	}
}

func TestTheLastAdministratorStays(t *testing.T) {
	app := peopleApp(t)
	a, b := person(t, app, "A", false), person(t, app, "B", false)
	if err := Grant(app, a.Id); err != nil {
		t.Fatal(err)
	}
	if err := Revoke(app, a.Id); !errors.Is(err, ErrLastAdmin) {
		t.Fatalf("revoked the last admin: %v", err)
	}
	if err := app.Delete(reload(t, app, a)); !errors.Is(err, ErrLastAdmin) {
		t.Fatalf("deleted the last admin: %v", err)
	}
	if err := Grant(app, b.Id); err != nil {
		t.Fatal(err)
	}
	if err := Revoke(app, a.Id); err != nil {
		t.Fatal(err)
	}
	if err := Assign(app, reload(t, app, b), b.Id, Member); !errors.Is(err, ErrLastAdmin) {
		t.Fatalf("the last admin demoted themselves: %v", err)
	}
	admins, _ := Admins(app)
	if len(admins) != 1 || admins[0].Id != b.Id {
		t.Fatal(admins)
	}
}

func TestAssignRefusesEscalation(t *testing.T) {
	app := peopleApp(t)
	admin, member, guest := person(t, app, "A", false), person(t, app, "M", false), person(t, app, "G", true)
	if err := Grant(app, admin.Id); err != nil {
		t.Fatal(err)
	}
	admin = reload(t, app, admin)
	if err := Assign(app, member, member.Id, Administrator); !errors.Is(err, ErrNotAllowed) {
		t.Fatalf("a member made themselves admin: %v", err)
	}
	if err := Assign(app, guest, member.Id, Guest); !errors.Is(err, ErrNotAllowed) {
		t.Fatalf("a guest changed a role: %v", err)
	}
	if err := Assign(app, nil, member.Id, Administrator); !errors.Is(err, ErrNotAllowed) {
		t.Fatal(err)
	}
	if err := Assign(app, admin, guest.Id, Member); err != nil || RoleOf(reload(t, app, guest)) != Member {
		t.Fatalf("an admin promotes a guest: %v", err)
	}
	if err := Assign(app, admin, member.Id, Role("owner")); !errors.Is(err, ErrRole) {
		t.Fatal(err)
	}
}

func TestBootstrapCodeWorksOnce(t *testing.T) {
	b, code := NewBootstrap()
	if len(code) < 40 || !b.Live() {
		t.Fatal("a long, live code")
	}
	if b.Redeem("wrong") || !b.Live() {
		t.Fatal("a wrong code must fail and leave it live")
	}
	if !b.Redeem(code) || b.Redeem(code) || b.Live() {
		t.Fatal("the code works exactly once")
	}
	// Wrong guesses never retire the code: anyone could otherwise lock setup
	// out until a restart. Guessing 192 bits is hopeless, and each address
	// is rate-limited where the code is redeemed.
	b, code = NewBootstrap()
	for range 1000 {
		b.Redeem("guess")
	}
	if !b.Redeem(code) {
		t.Fatal("guesses retired the code")
	}
	var none *Bootstrap
	if none.Redeem(code) || none.Live() {
		t.Fatal("no code, no admin")
	}
}

func TestPolicies(t *testing.T) {
	if Need(QueueRead).String() != "queue.read" || Open("x").String() != "public" ||
		Need(VibeSet).When("features.vibes").String() != "vibe.set (when features.vibes)" {
		t.Fatal("policy strings")
	}
	defer func() {
		if recover() == nil {
			t.Fatal("an unknown permission must panic")
		}
	}()
	Need("made.up")
}
