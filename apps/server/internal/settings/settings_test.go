package settings

import (
	"errors"
	"strings"
	"testing"

	"github.com/pocketbase/pocketbase/core"
	_ "github.com/pocketbase/pocketbase/migrations"
)

func testApp(t *testing.T) core.App {
	t.Helper()
	app := core.NewBaseApp(core.BaseAppConfig{DataDir: t.TempDir()})
	if err := app.Bootstrap(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.ResetBootstrapState() })
	if err := EnsureCollection(app); err != nil {
		t.Fatal(err)
	}
	return app
}

func env(values map[string]string) Options {
	return Options{Getenv: func(key string) (string, bool) { v, ok := values[key]; return v, ok }}
}

func TestEnvNames(t *testing.T) {
	for key, want := range map[string]string{
		"instance.name": "FAIRPLAY_INSTANCE_NAME", "access.publicRead": "FAIRPLAY_ACCESS_PUBLIC_READ", "terms.room": "FAIRPLAY_TERMS_ROOM",
	} {
		if got := (Definition{Key: key}).EnvName(); got != want {
			t.Errorf("%s: %s, want %s", key, got, want)
		}
	}
}

func TestDefaultsSetValidateAndReset(t *testing.T) {
	app := testApp(t)
	s, err := Open(app, Instance(), env(nil))
	if err != nil {
		t.Fatal(err)
	}
	var published []Snapshot
	s.Watch(func(snapshot Snapshot) { published = append(published, snapshot) })
	if s.String(InstanceName) != "Fair Play" || s.String(TermsRoom) != "room" || !s.Bool(AccessGuests) || s.Revision() != 0 {
		t.Fatalf("defaults: %v", s.Public())
	}
	if err := s.Set(TermsRoom, "Office", "p1"); err != nil {
		t.Fatal(err)
	}
	if s.String(TermsRoom) != "office" || s.Revision() != 1 || len(published) != 1 || published[0].Values[TermsRoom] != "office" {
		t.Fatalf("set: %q rev %d %v", s.String(TermsRoom), s.Revision(), published)
	}
	var invalid *Invalid
	for key, value := range map[string]any{TermsRoom: "of fice!", InstanceName: "", AccessGuests: "yes", InstanceLocale: "not a tag!",
		InstanceTimezone: "Mars/Olympus", InstanceDescription: strings.Repeat("x", 281)} {
		if err := s.Set(key, value, "p1"); !errors.As(err, &invalid) {
			t.Errorf("%s=%v: %v", key, value, err)
		}
	}
	if err := s.Set("nope", 1, ""); !errors.Is(err, ErrUnknown) {
		t.Fatal(err)
	}
	if err := s.Set(InstanceLocale, "en-gb", ""); err != nil || s.String(InstanceLocale) != "en-GB" {
		t.Fatalf("locale: %v %q", err, s.String(InstanceLocale))
	}
	if err := s.Reset(TermsRoom, "p1"); err != nil {
		t.Fatal(err)
	}
	if s.String(TermsRoom) != "room" || s.Revision() != 3 {
		t.Fatalf("reset: %q rev %d", s.String(TermsRoom), s.Revision())
	}
	// A second store over the same database sees the same values and revision.
	again, err := Open(app, Instance(), env(nil))
	if err != nil || again.String(InstanceLocale) != "en-GB" || again.Revision() != 3 {
		t.Fatalf("reopen: %v %q %d", err, again.String(InstanceLocale), again.Revision())
	}
}

func TestEnvironmentEnforcesAndLocks(t *testing.T) {
	app := testApp(t)
	if _, err := Open(app, Instance(), env(map[string]string{"FAIRPLAY_ACCESS_GUESTS": "maybe"})); err == nil {
		t.Fatal("an invalid enforced value must stop the start")
	}
	s, err := Open(app, Instance(), env(map[string]string{"FAIRPLAY_ACCESS_GUESTS": "off", "FAIRPLAY_INSTANCE_NAME": "Studio"}))
	if err != nil {
		t.Fatal(err)
	}
	if s.Bool(AccessGuests) || s.String(InstanceName) != "Studio" {
		t.Fatal("environment values must apply")
	}
	if err := s.Set(AccessGuests, true, ""); !errors.Is(err, ErrLocked) {
		t.Fatal(err)
	}
	if err := s.Reset(InstanceName, ""); !errors.Is(err, ErrLocked) {
		t.Fatal(err)
	}
	for _, entry := range s.Describe() {
		if entry.Key == AccessGuests && (!entry.Locked || entry.Source != FromEnvironment) {
			t.Fatalf("%+v", entry)
		}
	}
}

func TestRestartSettingsWaitForTheNextStart(t *testing.T) {
	app := testApp(t)
	s, _ := Open(app, Instance(), env(nil))
	if err := s.Set(InstanceTimezone, "Europe/London", ""); err != nil {
		t.Fatal(err)
	}
	if s.String(InstanceTimezone) != "" || s.Public().Values[InstanceTimezone] != "" {
		t.Fatal("a restart setting must keep its start-up value")
	}
	pending := false
	for _, entry := range s.Describe() {
		if entry.Key == InstanceTimezone {
			pending = entry.PendingRestart && entry.Value == "Europe/London" && entry.Restart
		}
	}
	if !pending {
		t.Fatal("the change must show as pending a restart")
	}
	next, _ := Open(app, Instance(), env(nil))
	if next.Zone().String() != "Europe/London" {
		t.Fatal(next.Zone())
	}
}

func TestSecretsAreWriteOnly(t *testing.T) {
	app := testApp(t)
	registry := NewRegistry(
		Definition{Key: "service.token", Kind: KindString, Scope: Admin, Label: "Token", Secret: true, Default: ""},
		Definition{Key: "service.name", Kind: KindString, Scope: Public, Default: "x"},
	)
	s, _ := Open(app, registry, env(nil))
	if err := s.Set("service.token", "hunter2-hunter2", "p1"); err != nil {
		t.Fatal(err)
	}
	if s.Secret("service.token") != "hunter2-hunter2" {
		t.Fatal("the server reads its secret")
	}
	if _, ok := s.Public().Values["service.token"]; ok {
		t.Fatal("secret in public snapshot")
	}
	for _, entry := range s.Describe() {
		if entry.Key == "service.token" && (entry.Value != nil || !entry.Set || entry.Default != nil) {
			t.Fatalf("secret described: %+v", entry)
		}
	}
	defer func() {
		if recover() == nil {
			t.Fatal("a public secret must be refused")
		}
	}()
	NewRegistry(Definition{Key: "leak", Kind: KindString, Scope: Public, Secret: true})
}

func TestStoredValuesBrokenByNewRulesFallBack(t *testing.T) {
	app := testApp(t)
	s, _ := Open(app, Instance(), env(nil))
	if err := s.Set(InstanceName, "Old name", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := app.DB().NewQuery(`UPDATE app_settings SET value = '42' WHERE key = 'instance.name'`).Execute(); err != nil {
		t.Fatal(err)
	}
	if err := s.Reload(); err != nil || s.String(InstanceName) != "Fair Play" {
		t.Fatalf("%v %q", err, s.String(InstanceName))
	}
}
