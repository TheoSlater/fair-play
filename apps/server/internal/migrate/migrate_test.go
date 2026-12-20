package migrate

import (
	"errors"
	"os"
	"path/filepath"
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
	notes := core.NewBaseCollection("notes")
	notes.Fields.Add(&core.TextField{Name: "text"})
	if err := app.Save(notes); err != nil {
		t.Fatal(err)
	}
	return app
}

func note(t *testing.T, app core.App, text string) {
	t.Helper()
	collection, _ := app.FindCollectionByNameOrId("notes")
	r := core.NewRecord(collection)
	r.Set("text", text)
	if err := app.Save(r); err != nil {
		t.Fatal(err)
	}
}

func count(t *testing.T, app core.App, filter string) int {
	t.Helper()
	n, err := app.CountRecords("notes")
	if filter != "" {
		records, ferr := app.FindRecordsByFilter("notes", filter, "", 0, 0)
		n, err = int64(len(records)), ferr
	}
	if err != nil {
		t.Fatal(err)
	}
	return int(n)
}

func TestRunAppliesOnceInOrder(t *testing.T) {
	app := testApp(t)
	var order []int
	step := func(id int) Migration {
		return Migration{ID: id, Name: "step", Up: func(tx core.App) error { order = append(order, id); return nil }}
	}
	all := []Migration{step(2), step(1), step(3)}
	applied, err := Run(app, all, Options{})
	if err != nil || len(applied) != 3 || order[0] != 1 || order[2] != 3 {
		t.Fatalf("%v %v %v", applied, order, err)
	}
	if again, err := Run(app, all, Options{}); err != nil || len(again) != 0 || len(order) != 3 {
		t.Fatal("a second run applies nothing")
	}
	done, _ := List(app)
	if len(done) != 3 || done[0].ID != 1 || done[0].AppliedAt == 0 {
		t.Fatal(done)
	}
}

func TestAFailedStepChangesNothing(t *testing.T) {
	app := testApp(t)
	note(t, app, "kept")
	broken := []Migration{{ID: 1, Name: "half done", Up: func(tx core.App) error {
		collection, _ := tx.FindCollectionByNameOrId("notes")
		r := core.NewRecord(collection)
		r.Set("text", "half")
		if err := tx.Save(r); err != nil {
			return err
		}
		return errors.New("boom")
	}}}
	if _, err := Run(app, broken, Options{}); err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatal(err)
	}
	if count(t, app, "") != 1 {
		t.Fatal("the failed migration's write was kept")
	}
	if done, _ := List(app); len(done) != 0 {
		t.Fatal("the failed migration was recorded")
	}
}

func TestDestructiveStepsBackUpFirst(t *testing.T) {
	app := testApp(t)
	note(t, app, "old")
	wipe := []Migration{{ID: 1, Name: "wipe notes", Destructive: true, Up: func(tx core.App) error {
		_, err := tx.DB().NewQuery("DELETE FROM notes").Execute()
		return err
	}}}
	// A backup that fails stops the migration before it runs.
	_, err := Run(app, wipe, Options{Backup: func(core.App, string) error { return errors.New("disk full") }})
	if err == nil || count(t, app, "") != 1 {
		t.Fatal("ran without a backup")
	}
	applied, err := Run(app, wipe, Options{})
	if err != nil || len(applied) != 1 || !strings.HasPrefix(applied[0].Backup, "pre-migration-1-") {
		t.Fatalf("%v %v", applied, err)
	}
	if _, err := os.Stat(filepath.Join(app.DataDir(), "backups", applied[0].Backup)); err != nil {
		t.Fatalf("backup missing: %v", err)
	}
	if count(t, app, "") != 0 {
		t.Fatal("the migration didn't run")
	}
}

func TestNewerDatabasesAndBadHistoriesAreRefused(t *testing.T) {
	app := testApp(t)
	noop := func(tx core.App) error { return nil }
	if _, err := Run(app, []Migration{{ID: 1, Name: "a", Up: noop}, {ID: 2, Name: "b", Up: noop}}, Options{}); err != nil {
		t.Fatal(err)
	}
	if _, err := Run(app, []Migration{{ID: 1, Name: "a", Up: noop}}, Options{}); err == nil || !strings.Contains(err.Error(), "newer") {
		t.Fatalf("an older binary ran against a newer database: %v", err)
	}
	for _, bad := range [][]Migration{
		{{ID: 1, Name: "a", Up: noop}, {ID: 3, Name: "gap", Up: noop}},
		{{ID: 1, Name: "a", Up: noop}, {ID: 1, Name: "twice", Up: noop}},
		{{ID: 1, Name: "", Up: noop}},
	} {
		if _, err := Pending(app, bad); err == nil {
			t.Errorf("accepted %v", bad)
		}
	}
}
