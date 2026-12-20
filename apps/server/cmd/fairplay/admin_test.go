package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/nexdynamic/fair-play/internal/access"
	"github.com/nexdynamic/fair-play/internal/jukebox"
	"github.com/nexdynamic/fair-play/internal/settings"
	"github.com/pocketbase/pocketbase/core"
	_ "github.com/pocketbase/pocketbase/migrations"
)

func TestInstanceFileImport(t *testing.T) {
	app := core.NewBaseApp(core.BaseAppConfig{DataDir: t.TempDir()})
	if err := app.Bootstrap(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.ResetBootstrapState() })
	if err := ready(app); err == nil {
		t.Fatal("a database the server never started must be refused")
	}
	if err := jukebox.Prepare(app, jukebox.GoogleConfig{}); err != nil {
		t.Fatal(err)
	}
	people, _ := app.FindCollectionByNameOrId(jukebox.People)
	person := core.NewRecord(people)
	person.Set("name", "Robin")
	person.SetRandomPassword()
	if err := app.Save(person); err != nil {
		t.Fatal(err)
	}
	write := func(body string) string {
		path := filepath.Join(t.TempDir(), "instance.json")
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	// A bad value anywhere changes nothing.
	bad := write(`{"settings": {"terms.room": "studio", "instance.timezone": "Nowhere/Else"}, "admins": ["` + person.Id + `"]}`)
	if err := importInstance(app, bad); err == nil {
		t.Fatal("imported an invalid file")
	}
	if admins, _ := access.Admins(app); len(admins) != 0 {
		t.Fatal("a failed import granted an administrator")
	}
	good := write(`{"settings": {"terms.room": "studio", "instance.timezone": "Europe/London", "instance.locale": "en-GB"}, "admins": ["` + person.Id + `"]}`)
	if err := importInstance(app, good); err != nil {
		t.Fatal(err)
	}
	store, _ := settings.Open(app, settings.Instance(), settings.Options{Getenv: func(string) (string, bool) { return "", false }})
	if store.String(settings.TermsRoom) != "studio" || store.Zone().String() != "Europe/London" || store.String(settings.InstanceLocale) != "en-GB" {
		t.Fatal(store.Public())
	}
	if admins, _ := access.Admins(app); len(admins) != 1 || admins[0].Id != person.Id {
		t.Fatal("administrator not granted")
	}
	if err := importInstance(app, write(`{"admins": ["nobody"]}`)); err == nil {
		t.Fatal("granted an unknown id")
	}
	if err := importInstance(app, write(`{"settings": {"made.up": 1}}`)); err == nil {
		t.Fatal("imported an unknown setting")
	}
}
