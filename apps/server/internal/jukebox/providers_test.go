package jukebox

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/nexdynamic/fair-play/internal/devmock"
	"github.com/nexdynamic/fair-play/internal/settings"
	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/router"
)

// services is /api/services as a list of ids.
func (h *harness) serviceIDs(token string) []string {
	h.t.Helper()
	r := h.get("/api/services", token)
	if r.Status != 200 {
		h.t.Fatalf("services: %d %v", r.Status, r.Body)
	}
	ids := []string{}
	for _, svc := range List(r.Body, "services") {
		ids = append(ids, Str(svc.(M), "id"))
	}
	return ids
}

func withLegacyInputs(t *testing.T, in LegacyInputs) {
	t.Helper()
	saved := ReadLegacyInputs
	ReadLegacyInputs = func() (LegacyInputs, error) { return in, nil }
	t.Cleanup(func() { ReadLegacyInputs = saved })
}

// legacyApp is a database as the server before migrations left it, with
// synthetic data.
func legacyApp(t *testing.T) (core.App, string, string) {
	t.Helper()
	app := core.NewBaseApp(core.BaseAppConfig{DataDir: t.TempDir()})
	if err := app.Bootstrap(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.ResetBootstrapState() })
	if err := EnsureSchema(app, GoogleConfig{ClientID: "client", ClientSecret: "secret"}); err != nil {
		t.Fatal(err)
	}
	member, guest := seedLegacy(t, app)
	return app, member, guest
}

func storedProviders(t *testing.T, app core.App) map[string]any {
	t.Helper()
	store, err := settings.Open(app, settings.Providers(), settings.Options{Getenv: func(string) (string, bool) { return "", false }})
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]any{}
	for _, entry := range store.Describe() {
		if entry.Source == settings.FromStored {
			out[entry.Key] = entry.Value
		}
	}
	return out
}

func TestMigrationMovesOwnersAndTheCatalogueIntoSettings(t *testing.T) {
	app, member, guest := legacyApp(t)
	exec(t, app, `INSERT INTO requests (id, number, person, session, track, created, played, error, position)
		VALUES ('req000000000003', 3, {:m}, '2026-11-02', {:track}, 3, 1, '', 0)`,
		dbx.Params{"m": member, "track": `{"service":"merge-conflict","uri":"merge-conflict://sessions/abcdefghijklmno","title":"Jam"}`})
	withLegacyInputs(t, LegacyInputs{
		// tidal already has an owner by id; Kit is matched by name; nobody is called Sam.
		Owners:              map[string]string{"tidal": "Kit", "spop": "kit", "ytmusic": "Sam"},
		MergeConflictOrigin: "https://recordings.example.com/",
	})
	if err := Prepare(app, GoogleConfig{ClientID: "client", ClientSecret: "secret"}); err != nil {
		t.Fatal(err)
	}
	stored := storedProviders(t, app)
	for _, service := range []string{"tidal", "spotify", "ytmusic"} {
		if stored[settings.ServiceKey(service, "account")] != settings.AccountPersonal {
			t.Errorf("%s is not a personal account: %v", service, stored)
		}
	}
	if _, ok := stored[settings.ServiceKey("soundcloud", "account")]; ok {
		t.Error("soundcloud became personal")
	}
	if stored[settings.ServiceKey("soundcloud", "enabled")] != false {
		t.Error("an existing install keeps SoundCloud off")
	}
	if stored[settings.CatalogueService] != "merge-conflict" || stored[settings.CatalogueName] != "Merge Conflict" ||
		stored[settings.CatalogueOrigin] != "https://recordings.example.com" || stored[settings.CatalogueEnabled] != true {
		t.Errorf("catalogue: %v", stored)
	}
	owner := func(source string) string {
		r, err := app.FindFirstRecordByData(SourceAccess, "source", source)
		if err != nil {
			return ""
		}
		return r.GetString("owner")
	}
	if owner("tidal") != member {
		t.Error("an owner already stored by id was replaced")
	}
	if owner("spotify") != guest {
		t.Errorf("spotify owner %q, want Kit", owner("spotify"))
	}
	if owner("ytmusic") != "" {
		t.Error("an unknown name was given an owner")
	}
	// The source access settings stay as they were.
	tidal, _ := app.FindFirstRecordByData(SourceAccess, "source", "tidal")
	if tidal.GetString("schedule") != "weekdays" || tidal.GetString("offAt") != "17:30" || !tidal.GetBool("ownerOnly") {
		t.Error("source access settings changed")
	}
}

func TestMigrationLeavesOwnersTheOldServerAlreadySeeded(t *testing.T) {
	app, _, _ := legacyApp(t)
	exec(t, app, `INSERT INTO runtime (id, state) VALUES ({:id}, '{}')`, dbx.Params{"id": ownersSeeded})
	withLegacyInputs(t, LegacyInputs{Owners: map[string]string{"spop": "Kit"}, DisabledSet: true})
	if err := Prepare(app, GoogleConfig{ClientID: "client", ClientSecret: "secret"}); err != nil {
		t.Fatal(err)
	}
	if r, err := app.FindFirstRecordByData(SourceAccess, "source", "spotify"); err == nil && r.GetString("owner") != "" {
		t.Fatal("an account someone let go was handed back")
	}
	stored := storedProviders(t, app)
	if stored[settings.ServiceKey("spotify", "account")] != settings.AccountPersonal {
		t.Error("the account is still personal")
	}
	if _, ok := stored[settings.ServiceKey("soundcloud", "enabled")]; ok {
		t.Error("JUKEBOX_DISABLED_SERVICES set: the migration doesn't choose")
	}
	if _, ok := stored[settings.CatalogueService]; ok {
		t.Error("no Merge Conflict data: no catalogue")
	}
}

func TestAFreshInstallHasNoCatalogueAndEveryServiceShared(t *testing.T) {
	h := newHarness(t)
	if stored := storedProviders(t, h.app); len(stored) != 0 {
		t.Fatalf("fresh install stored %v", stored)
	}
	token, _ := h.join("Robin")
	for _, svc := range List(h.get("/api/services", token).Body, "services") {
		m := svc.(M)
		if Str(m, "kind") != ProviderStream || Bool(m, "personal") {
			t.Errorf("fresh install service %v", m)
		}
	}
	if r := h.get("/api/catalogue", token); r.Status != http.StatusForbidden {
		t.Fatalf("catalogue on a fresh install: %d", r.Status)
	}
}

func TestCatalogueRefusesLoopbackAndPrivateAddresses(t *testing.T) {
	h := newHarness(t)
	admin, _ := h.admin("Robin")
	set := func(key string, value any) response {
		return h.post("/api/admin/providers/settings", admin, M{"key": key, "value": value})
	}
	for key, value := range settings.MergeConflictPreset {
		if r := set(key, value); r.Status != 200 {
			t.Fatalf("%s: %d %v", key, r.Status, r.Body)
		}
	}
	for _, origin := range []string{"http://127.0.0.1:8090", "http://localhost:8090", "http://[::1]:8090", "http://169.254.169.254", "http://10.0.0.1"} {
		if r := set(settings.CatalogueOrigin, origin); r.Status != 200 {
			t.Fatalf("%s: %d %v", origin, r.Status, r.Body)
		}
		set(settings.CatalogueEnabled, true)
		r := h.post("/api/admin/providers/test", admin, M{"kind": "catalogue"})
		if r.Status != 200 || Bool(r.Body, "ok") {
			t.Fatalf("%s tested %d %v", origin, r.Status, r.Body)
		}
	}
	// The private allowance never opens loopback or link-local.
	set(settings.CatalogueAllowPrivate, true)
	for _, origin := range []string{"http://127.0.0.1:8090", "http://169.254.169.254"} {
		set(settings.CatalogueOrigin, origin)
		if r := h.post("/api/admin/providers/test", admin, M{"kind": "catalogue"}); Bool(r.Body, "ok") ||
			!strings.Contains(Str(r.Body, "error"), "isn't allowed") {
			t.Fatalf("%s with private allowed: %v", origin, r.Body)
		}
	}
	// People can't reach the settings.
	member, _ := h.join("Kit")
	if r := h.post("/api/admin/providers/settings", member, M{"key": settings.CatalogueOrigin, "value": "https://x.example.com"}); r.Status != http.StatusForbidden {
		t.Fatalf("member changed provider settings: %d", r.Status)
	}
	if r := h.get("/api/admin/providers", member); r.Status != http.StatusForbidden {
		t.Fatalf("member read providers: %d", r.Status)
	}
}

func TestProviderSettingsNeverShowCredentials(t *testing.T) {
	h := newHarness(t)
	admin, _ := h.admin("Robin")
	secret := "discogs-secret-token-value"
	if r := h.post("/api/admin/providers/settings", admin, M{"key": settings.DiscogsToken, "value": secret}); r.Status != 200 {
		t.Fatalf("set token: %d %v", r.Status, r.Body)
	}
	for _, path := range []string{"/api/admin/providers", "/api/admin/providers/settings", "/api/admin/setup/providers"} {
		r := h.get(path, admin)
		raw, _ := json.Marshal(r.Body)
		if r.Status != 200 || strings.Contains(string(raw), secret) {
			t.Fatalf("%s: %d leaks or fails", path, r.Status)
		}
	}
	got := redact("GET https://api.example.com/?token=abc123&q=1 failed for "+secret, secret)
	if strings.Contains(got, "abc123") || strings.Contains(got, secret) {
		t.Fatalf("redact: %s", got)
	}
}

func TestMissingPlayerPluginsHideTheirServices(t *testing.T) {
	h, _, _ := liveHarness(t, false)
	admin, _ := h.admin("Robin")
	devmock.Update(func(p *devmock.PlayerState) { p.MissingSources = []string{"ytmusic", "soundcloud"} })
	if r := h.post("/api/admin/providers/refresh", admin, M{}); r.Status != 200 {
		t.Fatalf("refresh: %d %v", r.Status, r.Body)
	}
	ids := strings.Join(h.serviceIDs(admin), ",")
	if strings.Contains(ids, "ytmusic") || strings.Contains(ids, "soundcloud") || !strings.Contains(ids, "tidal") {
		t.Fatalf("services with ytmusic and soundcloud missing: %s", ids)
	}
	statuses, err := h.server.ProviderStatuses()
	if err != nil {
		t.Fatal(err)
	}
	for _, st := range statuses {
		if st.ID == "ytmusic" && (st.Installed != Yes && st.Installed != No || st.Available || st.Reason != "not_installed") {
			t.Fatalf("ytmusic status %+v", st)
		}
	}
	if h.server.ServiceEnabled("ytmusic") {
		t.Fatal("ytmusic still on")
	}
}

func TestRemoteVolumioHasNoHostFeatures(t *testing.T) {
	h := newHarness(t, func(c *Config) {
		c.Volumio, c.SocketURL = "http://volumio.example.com:3000", "http://volumio.example.com:3000"
		c.SpotifyDaemon, c.SpotifyConfig, c.Journal = "http://127.0.0.1:9879", "/dev/null", true
	})
	host := h.server.prov.host
	if host.Local || host.SpotifyRadio || host.Journal || host.PluginConfig {
		t.Fatalf("remote player host %+v", host)
	}
	if _, err := (noSpotify{}).Prepare(nil, nil); err == nil {
		t.Fatal("native radio without a host")
	}
	for _, svc := range h.server.PublicServices() {
		for _, c := range svc.Capabilities {
			if c == CapNativeRadio {
				t.Fatalf("%s offers native radio without the host", svc.ID)
			}
		}
	}
	if engine := h.server.Player(); engine.Kind() != "volumio" || engine.Endpoints().REST != "http://volumio.example.com:3000" {
		t.Fatalf("engine %v %+v", engine.Kind(), engine.Endpoints())
	}
}

func TestOriginTrustsOnlyConfiguredProxies(t *testing.T) {
	proxies, err := parseTrustedProxies("10.0.0.0/8, 192.168.1.5")
	if err != nil || len(proxies) != 2 {
		t.Fatal(proxies, err)
	}
	if _, err := parseTrustedProxies("everyone"); err == nil {
		t.Fatal("accepted a name")
	}
	s := &Server{Cfg: Config{TrustedProxies: proxies}}
	origin := func(remote string) string {
		r := httptest.NewRequest(http.MethodGet, "http://fairplay.local/", nil)
		r.RemoteAddr = remote
		r.Header.Set("X-Forwarded-Proto", "https")
		r.Header.Set("X-Forwarded-Host", "music.example.com")
		return s.requestOrigin(&core.RequestEvent{Event: router.Event{Request: r}})
	}
	if got := origin("10.1.2.3:5000"); got != "https://music.example.com" {
		t.Errorf("trusted proxy: %s", got)
	}
	if got := origin("192.168.1.5:5000"); got != "https://music.example.com" {
		t.Errorf("trusted address: %s", got)
	}
	if got := origin("203.0.113.9:5000"); got != "http://fairplay.local" {
		t.Errorf("untrusted peer: %s", got)
	}
	s.Cfg.TrustedProxies = nil
	if got := origin("10.1.2.3:5000"); got != "http://fairplay.local" {
		t.Errorf("no proxies configured: %s", got)
	}
}

// A fresh install has no player address, so it contacts no device on the
// network until an administrator sets one.
func TestAFreshInstallContactsNoPlayer(t *testing.T) {
	h := newHarness(t, func(c *Config) { c.Volumio = "" })
	if h.server.Cfg.Volumio != "" || h.server.Cfg.SocketURL != "" {
		t.Fatalf("fresh install player %q / %q", h.server.Cfg.Volumio, h.server.Cfg.SocketURL)
	}
	if _, err := h.server.FetchVolumio("browse", nil, 0); !errors.Is(err, errNoPlayer) {
		t.Fatalf("getState with no player: %v", err)
	}
	steps := h.server.ProviderSetupSteps()
	if steps[0].ID != "player" || steps[0].Done || steps[0].Problem != "not_configured" {
		t.Fatalf("player step %+v", steps[0])
	}
}
