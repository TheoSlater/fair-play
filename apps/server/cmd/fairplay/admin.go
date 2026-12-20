package main

// Command-line administration, run against the same data directory as the
// server (JUKEBOX_DATA). People are always chosen by id, never by name or
// email: list them first with `fairplay people`.
//
//	fairplay people                       list people: id, role, kind, name
//	fairplay admin list                   list administrators
//	fairplay admin grant <person id>      make someone an administrator
//	fairplay admin revoke <person id>     return an administrator to their default role
//	fairplay instance export              print this instance's stored settings and administrators
//	fairplay instance import <file.json>  apply an instance file (see docs/generalisation/foundations.md)
//
// Settings changed here reach a running server at its next start.

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"
	"text/tabwriter"

	"github.com/nexdynamic/fair-play/internal/access"
	"github.com/nexdynamic/fair-play/internal/jukebox"
	"github.com/nexdynamic/fair-play/internal/migrate"
	"github.com/nexdynamic/fair-play/internal/settings"
	"github.com/pocketbase/pocketbase"
	"github.com/pocketbase/pocketbase/core"
	"github.com/spf13/cobra"
)

// InstanceFile is a private instance's configuration, kept outside the
// repository: settings by key, and administrators by person id.
type InstanceFile struct {
	Settings map[string]any `json:"settings"`
	Admins   []string       `json:"admins,omitempty"`
}

// ready migrates a database the server has already created. The schema's
// baseline (and Google sign-in's provider settings) are the server's to write.
func ready(app core.App) error {
	if _, err := app.FindCollectionByNameOrId(jukebox.People); err != nil {
		return errors.New("this data directory has no Fair Play database yet: start Fair Play once first")
	}
	if _, err := migrate.Run(app, jukebox.Migrations, migrate.Options{}); err != nil {
		return err
	}
	access.BindGuards(app)
	return nil
}

func addCommands(app *pocketbase.PocketBase) {
	run := func(fn func(args []string) error) func(*cobra.Command, []string) error {
		return func(_ *cobra.Command, args []string) error {
			if err := ready(app); err != nil {
				return err
			}
			return fn(args)
		}
	}
	people := &cobra.Command{Use: "people", Short: "List people by id", Args: cobra.NoArgs,
		RunE: run(func([]string) error { return listPeople(app, false) })}

	admin := &cobra.Command{Use: "admin", Short: "Manage administrators"}
	admin.AddCommand(
		&cobra.Command{Use: "list", Short: "List administrators", Args: cobra.NoArgs,
			RunE: run(func([]string) error { return listPeople(app, true) })},
		&cobra.Command{Use: "grant <person id>", Short: "Make a person an administrator", Args: cobra.ExactArgs(1),
			RunE: run(func(args []string) error {
				if err := access.Grant(app, args[0]); err != nil {
					return err
				}
				fmt.Printf("%s is now an administrator.\n", args[0])
				return nil
			})},
		&cobra.Command{Use: "revoke <person id>", Short: "Return an administrator to their default role", Args: cobra.ExactArgs(1),
			RunE: run(func(args []string) error {
				if err := access.Revoke(app, args[0]); err != nil {
					return err
				}
				fmt.Printf("%s is no longer an administrator.\n", args[0])
				return nil
			})},
	)

	instance := &cobra.Command{Use: "instance", Short: "Export or import this instance's settings"}
	instance.AddCommand(
		&cobra.Command{Use: "export", Short: "Print stored settings and administrators as an instance file", Args: cobra.NoArgs,
			RunE: run(func([]string) error { return exportInstance(app) })},
		&cobra.Command{Use: "import <file.json>", Short: "Apply an instance file", Args: cobra.ExactArgs(1),
			RunE: run(func(args []string) error { return importInstance(app, args[0]) })},
	)
	app.RootCmd.AddCommand(people, admin, instance)
}

func listPeople(app core.App, adminsOnly bool) error {
	records, err := app.FindAllRecords(jukebox.People)
	if err != nil {
		return err
	}
	sort.Slice(records, func(i, j int) bool { return records[i].GetString("name") < records[j].GetString("name") })
	w := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "ID\tROLE\tKIND\tNAME")
	for _, r := range records {
		role := access.RoleOf(r)
		if adminsOnly && role != access.Administrator {
			continue
		}
		kind := "signed in"
		if r.GetBool("guest") {
			kind = "guest"
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", r.Id, role, kind, r.GetString("name"))
	}
	return w.Flush()
}

func exportInstance(app core.App) error {
	file := InstanceFile{Settings: map[string]any{}}
	for _, registry := range []*settings.Registry{settings.Instance(), settings.Providers()} {
		store, err := settings.Open(app, registry, settings.Options{Getenv: func(string) (string, bool) { return "", false }})
		if err != nil {
			return err
		}
		for _, entry := range store.Describe() {
			if entry.Source == settings.FromStored && !entry.Secret {
				file.Settings[entry.Key] = entry.Value
			}
		}
	}
	admins, err := access.Admins(app)
	if err != nil {
		return err
	}
	for _, a := range admins {
		file.Admins = append(file.Admins, a.Id)
	}
	encoder := json.NewEncoder(os.Stdout)
	encoder.SetIndent("", "  ")
	return encoder.Encode(file)
}

// importInstance checks the whole file before changing anything.
func importInstance(app core.App, path string) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var file InstanceFile
	if err := json.Unmarshal(raw, &file); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	registries := []*settings.Registry{settings.Instance(), settings.Providers()}
	owner := map[string]*settings.Registry{}
	keys := make([]string, 0, len(file.Settings))
	for key, value := range file.Settings {
		var d settings.Definition
		ok := false
		for _, registry := range registries {
			if d, ok = registry.Lookup(key); ok {
				owner[key] = registry
				break
			}
		}
		if !ok {
			return fmt.Errorf("%s: unknown setting %q", path, key)
		}
		if _, err := d.Validate(value, false); err != nil {
			return fmt.Errorf("%s: %s: %w", path, key, err)
		}
		keys = append(keys, key)
	}
	for _, id := range file.Admins {
		if _, err := app.FindRecordById(jukebox.People, id); err != nil {
			return fmt.Errorf("%s: no person with id %q", path, id)
		}
	}
	// Enforced environment values don't block an import: the stored value
	// takes over if the variable is ever removed.
	stores := map[*settings.Registry]*settings.Store{}
	for _, registry := range registries {
		store, err := settings.Open(app, registry, settings.Options{Getenv: func(string) (string, bool) { return "", false }})
		if err != nil {
			return err
		}
		stores[registry] = store
	}
	sort.Strings(keys)
	for _, key := range keys {
		if err := stores[owner[key]].Set(key, file.Settings[key], ""); err != nil {
			return fmt.Errorf("%s: %w", key, err)
		}
	}
	for _, id := range file.Admins {
		if err := access.Grant(app, id); err != nil {
			return err
		}
	}
	fmt.Printf("Imported %d settings and %d administrators. Restart Fair Play to apply them.\n", len(keys), len(file.Admins))
	return nil
}
