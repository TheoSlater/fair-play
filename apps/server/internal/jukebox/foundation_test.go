package jukebox

import (
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nexdynamic/fair-play/internal/access"
	"github.com/nexdynamic/fair-play/internal/migrate"
	"github.com/nexdynamic/fair-play/internal/settings"
	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/apis"
	"github.com/pocketbase/pocketbase/core"
)

var updateDocs = flag.Bool("update-docs", false, "rewrite docs/generalisation/routes.md")

// legacyTables are every collection the server kept before the foundations
// work, with the data a running instance has in them.
var legacyTables = []string{People, Requests, Turns, Runtime, SourceAccess, TrackLinks, "liked_tracks", "genres",
	"library_tracks", "library_collections", "library_items", "track_likes", LegacyDevices, Plays, PlayEvents, "_externalAuths"}

func dump(t *testing.T, app core.App, table string, skip ...string) string {
	t.Helper()
	rows := []dbx.NullStringMap{}
	if err := app.DB().NewQuery("SELECT * FROM " + table + " ORDER BY id").All(&rows); err != nil {
		t.Fatal(table, err)
	}
	out := make([]map[string]string, len(rows))
	for i, row := range rows {
		out[i] = map[string]string{}
		for k, v := range row {
			if !contains(skip, k) {
				out[i][k] = v.String
			}
		}
	}
	raw, _ := json.Marshal(out)
	return string(raw)
}

func contains(list []string, item string) bool {
	for _, x := range list {
		if x == item {
			return true
		}
	}
	return false
}

func exec(t *testing.T, app core.App, query string, params dbx.Params) {
	t.Helper()
	if _, err := app.DB().NewQuery(query).Bind(params).Execute(); err != nil {
		t.Fatal(query, err)
	}
}

// seedLegacy fills a database made by the legacy EnsureSchema alone with
// synthetic data in every collection.
func seedLegacy(t *testing.T, app core.App) (member, guest string) {
	t.Helper()
	people, _ := app.FindCollectionByNameOrId(People)
	add := func(name string, isGuest bool, email string) string {
		r := core.NewRecord(people)
		r.Set("name", name)
		r.Set("guest", isGuest)
		r.Set("fullName", name+" Example")
		if email != "" {
			r.SetEmail(email)
		}
		r.SetRandomPassword()
		if err := app.Save(r); err != nil {
			t.Fatal(err)
		}
		return r.Id
	}
	member, guest = add("Robin", false, "robin@example.com"), add("Kit", true, "")
	link := core.NewExternalAuth(app)
	link.SetCollectionRef(people.Id)
	link.SetRecordRef(member)
	link.SetProvider("google")
	link.SetProviderId("google-subject-1")
	if err := app.Save(link); err != nil {
		t.Fatal(err)
	}
	track := `{"service":"tidal","uri":"tidal://song/1001","title":"Song","artist":"Artist"}`
	p := dbx.Params{"m": member, "g": guest, "track": track}
	for _, q := range []string{
		`INSERT INTO requests (id, number, person, session, track, created, played, error, position) VALUES ('req000000000001', 1, {:m}, '2026-11-02', {:track}, 1, 1, '', 0)`,
		`INSERT INTO requests (id, number, person, session, track, created, played, error, position) VALUES ('req000000000002', 2, {:g}, '2026-11-02', {:track}, 2, 0, '', 0)`,
		`INSERT INTO turns (id, person, session, sequence) VALUES ('turn00000000001', {:m}, '2026-11-02', 3)`,
		`INSERT INTO runtime (id, state) VALUES ('playbackengine1', '{"enabled":true,"vibe":{"name":"House"}}')`,
		`INSERT INTO source_access (id, source, session, enabled, changedBy, changedAt, owner, schedule, offAt, waiting, ownerOnly)
			VALUES ('srcaccess000001', 'tidal', '2026-11-02', 1, {:m}, 5, {:m}, 'weekdays', '17:30', 'hold', 1)`,
		`INSERT INTO track_links (id, trackKey, service, uri, track, matched, checkedAt) VALUES ('link00000000001', 'k1', 'spotify', 'spotify:track:1', {:track}, 1, 9)`,
		`INSERT INTO liked_tracks (id, trackKey, track, genres, genreEdited) VALUES ('liked0000000001', 'k1', {:track}, '["House"]', 1)`,
		`INSERT INTO genres (id, name, norm, parent, aliases, custom, createdBy) VALUES ('genre0000000001', 'Office Bangers', 'office bangers', '', '[]', 1, {:m})`,
		`INSERT INTO library_tracks (id, trackKey, track, genres, genreEdited, tags, enrichment, enrichAttempts, enrichAfter, tagRules, removed, pinned, addedBy, addedAt, recordingMbid)
			VALUES ('libtrack0000001', 'k2', {:track}, '["Jazz"]', 1, '[]', 'done', 0, 0, 9, 0, 1, {:m}, 7, '00000000-0000-0000-0000-000000000001')`,
		`INSERT INTO library_collections (id, kind, mode, title, createdBy, createdAt, genres) VALUES ('collection00001', 'playlist', 'managed', 'Fridays', {:m}, 8, '[]')`,
		`INSERT INTO library_items (id, collection, trackKey, position) VALUES ('libitem00000001', 'collection00001', 'k2', 1)`,
		`INSERT INTO track_likes (id, trackKey, person, votedAt) VALUES ('like00000000001', 'k1', {:m}, 10)`,
		`INSERT INTO legacy_devices (id, token, person) VALUES ('device000000001', 'digest', {:g})`,
		`INSERT INTO plays (id, startedAt, endedAt, listened, duration, ref, trackKey, track, genres, origin, request, person, vibe, session)
			VALUES ('play00000000001', 100, 200, 100, 200, 'tidal://song/1001', 'k1', {:track}, '["House"]', 'request', 1, {:m}, 'Office Mix', '2026-11-02')`,
		`INSERT INTO play_events (id, at, kind, person, play, session, data) VALUES ('event0000000001', 150, 'skip', {:g}, 'play00000000001', '2026-11-02', '{}')`,
	} {
		exec(t, app, q, p)
	}
	return member, guest
}

func TestMigrationsKeepEveryLegacyRecord(t *testing.T) {
	dir := t.TempDir()
	app := core.NewBaseApp(core.BaseAppConfig{DataDir: dir})
	if err := app.Bootstrap(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.ResetBootstrapState() })
	google := GoogleConfig{ClientID: "client", ClientSecret: "secret"}
	// The database as the server before migrations left it.
	if err := EnsureSchema(app, google); err != nil {
		t.Fatal(err)
	}
	member, guest := seedLegacy(t, app)
	// The legacy server restarted at least once since (its own start-up backfills ran).
	if err := EnsureSchema(app, google); err != nil {
		t.Fatal(err)
	}
	before := map[string]string{}
	for _, table := range legacyTables {
		before[table] = dump(t, app, table, "updated")
	}

	if err := Prepare(app, google); err != nil {
		t.Fatal(err)
	}
	for _, table := range legacyTables {
		skip := []string{"updated"}
		if table == People {
			// Fields added by migrations, checked below.
			skip = append(skip, access.RoleField, access.StatusField, fieldStatusAt, fieldPasswordSet, fieldInvitedBy, fieldInvitation)
		}
		if after := dump(t, app, table, skip...); after != before[table] {
			t.Errorf("%s changed:\nbefore %s\nafter  %s", table, before[table], after)
		}
	}
	done, err := migrate.List(app)
	if err != nil || len(done) != len(Migrations) {
		t.Fatalf("applied %v, %v", done, err)
	}
	m, _ := app.FindRecordById(People, member)
	g, _ := app.FindRecordById(People, guest)
	if access.RoleOf(m) != access.Member || access.RoleOf(g) != access.Guest {
		t.Fatal("existing people keep their default roles")
	}
	for _, p := range []*core.Record{m, g} {
		if p.GetString(access.StatusField) != access.Active || p.GetBool(fieldPasswordSet) || p.GetString(fieldInvitation) != "" {
			t.Fatalf("existing people stay active accounts without a chosen password: %v", p.PublicExport())
		}
	}
	// An instance that already had people was set up before setup existed.
	store, err := settings.Open(app, settings.Instance(), settings.Options{Getenv: noEnv})
	if err != nil || !store.Bool(settings.SetupCompleted) {
		t.Fatalf("existing instance counts as set up: %v", err)
	}
	if links, _ := app.FindAllExternalAuthsByRecord(m); len(links) != 1 || links[0].ProviderId() != "google-subject-1" {
		t.Fatal("Google link lost")
	}
	// A second start changes nothing.
	if err := Prepare(app, google); err != nil {
		t.Fatal(err)
	}
	if again, _ := migrate.List(app); len(again) != len(done) {
		t.Fatal("migrations ran twice")
	}
}

func TestSettingsAreServedPublishedAndEnforced(t *testing.T) {
	h := newHarness(t)
	var sent []M
	h.server.Events.Bind("", func(changes M) { sent = append(sent, changes) })
	r := h.get("/api/instance", "")
	values := Obj(r.Body, "values")
	if r.Status != 200 || Str(values, settings.InstanceName) != "Fair Play" || Str(values, settings.TermsRoom) != "room" {
		t.Fatalf("public settings: %+v", r)
	}
	member, _ := h.join("Robin")
	if r := h.get("/api/admin/settings", member); r.Status != http.StatusForbidden {
		t.Fatalf("a guest read admin settings: %d", r.Status)
	}
	if r := h.post("/api/admin/settings", member, M{"key": settings.TermsRoom, "value": "office"}); r.Status != http.StatusForbidden {
		t.Fatalf("a guest changed a setting: %d", r.Status)
	}

	// The first administrator, by the one-time code.
	var code string
	h.server.bootstrap, code = access.NewBootstrap()
	if r := h.post("/api/admin/claim", member, M{"code": "nope"}); r.Status != http.StatusForbidden {
		t.Fatalf("a wrong code: %d", r.Status)
	}
	claimed := h.post("/api/admin/claim", member, M{"code": code})
	if claimed.Status != 200 || Str(claimed.Body, "role") != "admin" {
		t.Fatalf("claim: %+v", claimed)
	}
	admin := Str(claimed.Body, "token")
	other, _ := h.join("Kit")
	if r := h.post("/api/admin/claim", other, M{"code": code}); r.Status != http.StatusForbidden {
		t.Fatal("the code worked twice")
	}

	r = h.post("/api/admin/settings", admin, M{"key": settings.TermsRoom, "value": "Office"})
	if r.Status != 200 {
		t.Fatalf("set: %+v", r)
	}
	if h.server.MixName() != "Office Mix" || Str(Obj(h.get("/api/instance", "").Body, "values"), settings.TermsRoom) != "office" {
		t.Fatal("the room's word applies at once")
	}
	published := false
	for _, changes := range sent {
		if snapshot, ok := changes["settings"].(settings.Snapshot); ok && snapshot.Values[settings.TermsRoom] == "office" && snapshot.Revision == 1 {
			published = true
		}
	}
	if !published {
		t.Fatalf("settings change not published: %v", sent)
	}
	if r := h.post("/api/admin/settings", admin, M{"key": settings.InstanceLocale, "value": "!!"}); r.Status != 400 {
		t.Fatalf("invalid value: %+v", r)
	}

	// Guests off: nobody new joins; people who joined keep their name changes.
	h.post("/api/admin/settings", admin, M{"key": settings.AccessGuests, "value": false})
	if r := h.post("/api/join", "", M{"name": "Late"}); r.Status != http.StatusForbidden || Str(r.Body, "code") != "guests_off" {
		t.Fatalf("joined with guests off: %+v", r)
	}
	if r := h.post("/api/join", other, M{"name": "Kit Two"}); r.Status != 200 {
		t.Fatalf("rename: %+v", r)
	}

	// Public listening off: the queue needs a person.
	if r := h.get("/api/queue", ""); r.Status != 200 {
		t.Fatalf("public queue: %d", r.Status)
	}
	h.post("/api/admin/settings", admin, M{"key": settings.AccessPublicRead, "value": false})
	if r := h.get("/api/queue", ""); r.Status != http.StatusBadRequest {
		t.Fatalf("queue without joining: %d", r.Status)
	}
	if r := h.get("/api/queue", other); r.Status != 200 {
		t.Fatalf("queue for a guest: %d", r.Status)
	}

	// Feature flags switch routes off.
	h.post("/api/admin/settings", admin, M{"key": settings.FeatureVibes, "value": false})
	if r := h.get("/api/vibes", other); r.Status != http.StatusNotFound || Str(r.Body, "code") != "feature_off" {
		t.Fatalf("vibes with the feature off: %+v", r)
	}
	if r := h.post("/api/admin/settings", admin, M{"key": settings.FeatureVibes, "reset": true}); r.Status != 200 {
		t.Fatal(r)
	}
	if r := h.get("/api/vibes", other); r.Status != 200 {
		t.Fatalf("vibes after reset: %d", r.Status)
	}
	me := h.post("/api/me", admin, M{})
	if !strings.Contains(fmt.Sprint(me.Body["permissions"]), "settings.manage") {
		t.Fatalf("profile permissions: %v", me.Body)
	}
}

func TestTheLastAdministratorCannotBeRemovedThroughPocketBase(t *testing.T) {
	h := newHarness(t)
	_, body := h.join("Robin")
	if err := access.Grant(h.app, Str(body, "id")); err != nil {
		t.Fatal(err)
	}
	person, _ := h.app.FindRecordById(People, Str(body, "id"))
	if err := h.app.Delete(person); err == nil {
		t.Fatal("deleted the only administrator")
	}
}

// TestEveryRouteHasAPolicy checks the route table and keeps
// docs/generalisation/routes.md in step (go test -run RouteTable -update-docs).
func TestEveryRouteHasAPolicy(t *testing.T) {
	h := newHarness(t)
	table := routesMarkdown(t, h)
	path := filepath.Join("..", "..", "..", "..", "docs", "generalisation", "routes.md")
	if *updateDocs {
		if err := os.WriteFile(path, []byte(table), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	current, err := os.ReadFile(path)
	if err != nil || string(current) != table {
		t.Fatalf("docs/generalisation/routes.md is out of date: go test ./internal/jukebox -run TestEveryRouteHasAPolicy -update-docs")
	}
}

func routesMarkdown(t *testing.T, h *harness) string {
	t.Helper()
	fresh, err := New(h.server.Cfg, h.app)
	if err != nil {
		t.Fatal(err)
	}
	fresh.Stream = http.NotFoundHandler()
	router, err := apis.NewRouter(h.app)
	if err != nil {
		t.Fatal(err)
	}
	fresh.Routes(&core.ServeEvent{App: h.app, Router: router})
	rows := fresh.RouteTable()
	seen := map[string]bool{}
	var b strings.Builder
	b.WriteString("# Route policies\n\nGenerated by `go test ./internal/jukebox -run TestEveryRouteHasAPolicy -update-docs`; the test fails when this table and the code disagree.\n\n")
	b.WriteString("Every route is registered through `Server.handle`, which runs `Server.Authorize` before the handler. PocketBase's own routes (`/api/collections/…`, `/api/realtime`, `/api/settings`, `/_/`) keep PocketBase's rules: Fair Play's collections have no public rules, so only superusers reach them there.\n\n")
	b.WriteString("| Method | Path | Policy | Notes |\n|---|---|---|---|\n")
	for _, row := range rows {
		key := row.Method + " " + row.Path
		if seen[key] {
			t.Fatalf("%s registered twice", key)
		}
		seen[key] = true
		if row.Policy.Permission == "" && !row.Policy.Public {
			t.Fatalf("%s has no policy", key)
		}
		fmt.Fprintf(&b, "| %s | `%s` | `%s` | %s |\n", row.Method, row.Path, row.Policy, row.Policy.Note)
	}
	b.WriteString("\n## Built-in roles\n\n| Permission | Administrator | Member | Guest | Not joined |\n|---|---|---|---|---|\n")
	mark := func(set access.Set, p access.Permission) string {
		if set.Has(p) {
			return "yes"
		}
		return ""
	}
	anon := access.Defaults(access.Anonymous, true)
	for _, info := range access.Registry {
		p := info.Permission
		fmt.Fprintf(&b, "| `%s` — %s | %s | %s | %s | %s |\n", p, info.Description, mark(access.Defaults(access.Administrator, true), p),
			mark(access.Defaults(access.Member, true), p), mark(access.Defaults(access.Guest, true), p), mark(anon, p))
	}
	b.WriteString("\n“Not joined” holds its permissions only while `access.publicRead` is on.\n")
	return b.String()
}
