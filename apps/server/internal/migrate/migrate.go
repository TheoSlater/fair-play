// Package migrate runs Fair Play's versioned schema and data migrations.
//
// The baseline is jukebox.EnsureSchema: the collections the server has always
// created idempotently at start (version 0). Every change after it is a
// numbered Migration, applied once, in order, each in its own transaction,
// and recorded in the fairplay_migrations collection. Ensure-style additions
// to EnsureSchema stop here: new collections, fields and data changes are
// migrations.
//
// Before a migration marked Destructive (one that drops or rewrites data) the
// runner takes a PocketBase backup of the whole data directory, named
// pre-migration-<id>-<time>.zip, and refuses to continue if it can't.
//
// A database with a migration this binary doesn't know (written by a newer
// Fair Play) is refused rather than run against an older schema.
package migrate

import (
	"context"
	"fmt"
	"sort"
	"time"

	"github.com/pocketbase/pocketbase/core"
)

// Collection records applied migrations.
const Collection = "fairplay_migrations"

// Migration is one step.
type Migration struct {
	ID          int    // 1, 2, 3…; never reused or reordered
	Name        string // short, stable
	Destructive bool   // drops or rewrites existing data: back up first
	Up          func(tx core.App) error
}

// Applied is a recorded migration.
type Applied struct {
	ID        int     `db:"migration" json:"id"`
	Name      string  `db:"name" json:"name"`
	AppliedAt float64 `db:"appliedAt" json:"appliedAt"`
	Backup    string  `db:"backup" json:"backup,omitempty"`
}

// Options adjust a run.
type Options struct {
	// Backup takes a backup and returns its name; nil uses app.CreateBackup.
	Backup func(app core.App, name string) error
	Now    func() time.Time
	Log    func(msg string, args ...any)
}

func ensureCollection(app core.App) error {
	if _, err := app.FindCollectionByNameOrId(Collection); err == nil {
		return nil
	}
	collection := core.NewBaseCollection(Collection)
	collection.Fields.Add(
		&core.NumberField{Name: "migration", OnlyInt: true, Required: true},
		&core.TextField{Name: "name", Required: true, Max: 80},
		&core.NumberField{Name: "appliedAt"},
		&core.TextField{Name: "backup", Max: 200},
	)
	collection.AddIndex("idx_fairplay_migrations_id", true, "migration", "")
	return app.Save(collection)
}

// List returns the recorded migrations, oldest first.
func List(app core.App) ([]Applied, error) {
	if err := ensureCollection(app); err != nil {
		return nil, err
	}
	var done []Applied
	err := app.RecordQuery(Collection).Select("migration", "name", "appliedAt", "backup").OrderBy("migration ASC").All(&done)
	return done, err
}

// Pending is the migrations not yet applied.
func Pending(app core.App, all []Migration) ([]Migration, error) {
	if err := check(all); err != nil {
		return nil, err
	}
	done, err := List(app)
	if err != nil {
		return nil, err
	}
	known := map[int]bool{}
	for _, m := range all {
		known[m.ID] = true
	}
	applied := map[int]bool{}
	for _, d := range done {
		if !known[d.ID] {
			return nil, fmt.Errorf("the database has migration %d (%s), which this Fair Play doesn't know: it was written by a newer version", d.ID, d.Name)
		}
		applied[d.ID] = true
	}
	var out []Migration
	for _, m := range sorted(all) {
		if !applied[m.ID] {
			out = append(out, m)
		}
	}
	return out, nil
}

// Run applies every pending migration and returns what it applied.
func Run(app core.App, all []Migration, options Options) ([]Applied, error) {
	if options.Now == nil {
		options.Now = time.Now
	}
	if options.Backup == nil {
		options.Backup = func(app core.App, name string) error { return app.CreateBackup(context.Background(), name) }
	}
	pending, err := Pending(app, all)
	if err != nil {
		return nil, err
	}
	var applied []Applied
	for _, m := range pending {
		record := Applied{ID: m.ID, Name: m.Name}
		if m.Destructive {
			record.Backup = fmt.Sprintf("pre-migration-%d-%s.zip", m.ID, options.Now().UTC().Format("20060102-150405"))
			if err := options.Backup(app, record.Backup); err != nil {
				return applied, fmt.Errorf("backup before migration %d (%s): %w", m.ID, m.Name, err)
			}
		}
		err := app.RunInTransaction(func(tx core.App) error {
			if err := m.Up(tx); err != nil {
				return err
			}
			collection, err := tx.FindCollectionByNameOrId(Collection)
			if err != nil {
				return err
			}
			row := core.NewRecord(collection)
			record.AppliedAt = float64(options.Now().UnixMilli()) / 1000
			row.Set("migration", record.ID)
			row.Set("name", record.Name)
			row.Set("appliedAt", record.AppliedAt)
			row.Set("backup", record.Backup)
			return tx.Save(row)
		})
		if err != nil {
			return applied, fmt.Errorf("migration %d (%s): %w", m.ID, m.Name, err)
		}
		if options.Log != nil {
			options.Log("migration applied", "id", m.ID, "name", m.Name, "backup", record.Backup)
		}
		applied = append(applied, record)
	}
	return applied, nil
}

func sorted(all []Migration) []Migration {
	out := append([]Migration(nil), all...)
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// check refuses duplicate, unnamed or gapped ids: ids are a history, not a set.
func check(all []Migration) error {
	for i, m := range sorted(all) {
		if m.ID != i+1 || m.Name == "" || m.Up == nil {
			return fmt.Errorf("migrations must be numbered 1, 2, 3… with a name and a step (at %d %q)", m.ID, m.Name)
		}
	}
	return nil
}
