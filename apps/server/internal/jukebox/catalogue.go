package jukebox

// The custom catalogue: published recordings on an administrator's own
// PocketBase server (internal/providers/mergeconflict), with a name, a service
// id, an icon, a collection and field names from the provider settings.
// Merge Conflict is the office's: MERGE_CONFLICT_ORIGIN applies its preset
// and locks it. A fresh install has none, contacts nothing and shows nothing.
//
// Requests to the catalogue go through a netguard client: the address is
// checked against the IP actually dialled (no DNS rebinding), private
// addresses need the catalogue.allowPrivate allowance, loopback and
// link-local are always refused, redirects are refused, and responses,
// pages, records and time are bounded by the catalogue package.

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/nexdynamic/fair-play/internal/netguard"
	"github.com/nexdynamic/fair-play/internal/providers/mergeconflict"
	"github.com/nexdynamic/fair-play/internal/settings"
)

// CatalogueConfig is the catalogue's effective configuration.
type CatalogueConfig struct {
	mergeconflict.Config
	Enabled      bool
	Icon         string
	AllowPrivate bool
	// Problem says why a configured catalogue can't be used, for admins.
	Problem string
}

// complete reports whether the catalogue has everything it needs.
func (c CatalogueConfig) complete() bool {
	return c.Origin != "" && c.Service != "" && c.Name != "" && c.Collection != "" && c.Problem == ""
}

type catalogueRuntime struct {
	s        *Server
	override *mergeconflict.Config // MERGE_CONFLICT_ORIGIN: the preset, locked
	client   *http.Client          // a test's or the mock's; nil uses netguard

	mu  sync.RWMutex
	cfg CatalogueConfig
	cat *mergeconflict.Catalogue
}

func newCatalogueRuntime(s *Server, override *mergeconflict.Config, client *http.Client) *catalogueRuntime {
	c := &catalogueRuntime{s: s, override: override, client: client}
	c.reconfigure()
	return c
}

// catalogue is the running catalogue (never nil after New).
func (s *Server) catalogue() *catalogueRuntime {
	if s.prov == nil {
		return nil
	}
	s.prov.mu.RLock()
	defer s.prov.mu.RUnlock()
	return s.prov.catalogue
}

var refreshEvery = map[string]time.Duration{"5m": 5 * time.Minute, "15m": 15 * time.Minute, "1h": time.Hour, "6h": 6 * time.Hour}

// readCatalogueConfig is the catalogue as the provider settings describe it.
func readCatalogueConfig(store *settings.Store, longSeconds int) CatalogueConfig {
	if store == nil {
		return CatalogueConfig{}
	}
	cfg := CatalogueConfig{Enabled: store.Bool(settings.CatalogueEnabled), Icon: store.String(settings.CatalogueIcon),
		AllowPrivate: store.Bool(settings.CatalogueAllowPrivate)}
	cfg.Origin = store.String(settings.CatalogueOrigin)
	cfg.Name = store.String(settings.CatalogueName)
	cfg.Service = store.String(settings.CatalogueService)
	cfg.Collection = store.String(settings.CatalogueCollection)
	cfg.CollectionID = store.String(settings.CatalogueCollectionID)
	cfg.LongSeconds = longSeconds
	cfg.TTL = refreshEvery[store.String(settings.CatalogueRefresh)]
	cfg.MaxRecords, _ = strconv.Atoi(store.String(settings.CatalogueMaxRecords))
	fields, err := settings.ParseCatalogueFields(store.String(settings.CatalogueFields))
	if err != nil {
		cfg.Problem = "field_names"
	}
	cfg.Fields = fields
	if cfg.CollectionID == mergeconflict.Collection && cfg.Service == mergeconflict.Service {
		cfg.Kinds = []string{"session", "cut"}
	}
	if strings.HasPrefix(cfg.Origin, "http://") && !cfg.AllowPrivate {
		cfg.Problem = "insecure"
	}
	return cfg
}

// reconfigure rereads the settings, keeping the cache when nothing changed.
func (c *catalogueRuntime) reconfigure() {
	long := int(c.s.mergeLongSeconds)
	if long <= 0 {
		long = mergeconflict.DefaultLongSeconds
	}
	cfg := readCatalogueConfig(c.s.Providers, long)
	if c.override != nil && c.override.Origin != "" {
		preset := mergeconflict.MergeConflict(c.override.Origin, max(long, c.override.LongSeconds))
		cfg = CatalogueConfig{Config: preset, Enabled: true, Icon: settings.MergeConflictPreset[settings.CatalogueIcon]}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cat != nil && reflect.DeepEqual(cfg, c.cfg) {
		return
	}
	c.cfg = cfg
	c.cat = nil
	if cfg.complete() {
		client := c.client
		if client == nil {
			client = netguard.Policy{AllowPrivate: cfg.AllowPrivate, Timeout: mergeconflict.Timeout}.Client()
		}
		c.cat = mergeconflict.NewCatalogue(cfg.Config, client)
	}
}

func (c *catalogueRuntime) config() CatalogueConfig {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.cfg
}

// usable is a catalogue that is on and complete.
func (c *catalogueRuntime) usable() bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.cfg.Enabled && c.cat != nil
}

func (c *catalogueRuntime) current() (*mergeconflict.Catalogue, error) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if !c.cfg.Enabled || c.cat == nil {
		return nil, &SourceError{Msg: "This catalogue is switched off.", Code: "source_disabled", Status: 403}
	}
	return c.cat, nil
}

// track records how a call to the catalogue went, for admins.
func (c *catalogueRuntime) track(err error) error {
	var source *mergeconflict.SourceError
	if err != nil && errors.As(err, &source) && source.Status < 500 {
		return recordingError(err) // a bad recording isn't the catalogue failing
	}
	secrets, now := c.s.secrets(), c.s.Wall()
	c.s.prov.mu.Lock()
	activity := c.s.activityLocked("catalogue")
	if err == nil {
		activity.State, activity.LastOK = "idle", now
	} else {
		activity.State, activity.LastError, activity.ErrorAt = "failing", redact(err.Error(), secrets...), now
	}
	c.s.prov.mu.Unlock()
	return recordingError(err)
}

func (c *catalogueRuntime) Catalogue() (M, error) {
	cat, err := c.current()
	if err != nil {
		return nil, err
	}
	value, err := cat.Catalogue()
	if err = c.track(err); err != nil {
		return nil, err
	}
	cfg := c.config()
	return M{"recordings": value.Recordings, "stale": value.Stale, "issue": value.Issue, "rejected": value.Rejected,
		"longRecordingSeconds": value.LongRecordingSeconds, "service": cfg.Service, "name": cfg.Name, "icon": cfg.Icon}, nil
}

func (c *catalogueRuntime) Resolve(uri string) (M, error) {
	cat, err := c.current()
	if err != nil {
		return nil, err
	}
	v, err := cat.Resolve(uri, false)
	if err = c.track(err); err != nil {
		return nil, err
	}
	return v.Public(), nil
}

func (c *catalogueRuntime) ResolveShare(slug string) (M, error) {
	cat, err := c.current()
	if err != nil {
		return nil, err
	}
	v, err := cat.ResolveShare(slug)
	return v, c.track(err)
}

func (c *catalogueRuntime) Prepare(uri string) (M, error) {
	cat, err := c.current()
	if err != nil {
		return nil, err
	}
	v, err := cat.Prepare(uri)
	return v, c.track(err)
}

// sharePattern matches the catalogue's share links: <origin>/sessions/<slug>
// for Merge Conflict, <origin>/<collection>/<slug> for any other.
func (c *catalogueRuntime) shareSlug(link string) (string, bool) {
	cfg := c.config()
	if !cfg.Enabled || cfg.Origin == "" || cfg.Fields["slug"] == "" {
		return "", false
	}
	pattern := regexp.MustCompile(`(?i)^` + regexp.QuoteMeta(cfg.Origin) + `/` + regexp.QuoteMeta(cfg.Collection) +
		`/([a-zA-Z0-9_-]{1,160})/?(?:[?#].*)?$`)
	if m := pattern.FindStringSubmatch(strings.TrimSpace(link)); m != nil {
		return m[1], true
	}
	return "", false
}

// test loads the catalogue now, for setup: how many recordings it offers and
// how many it refused. The error is safe to show.
func (c *catalogueRuntime) test(ctx context.Context) M {
	cfg := c.config()
	out := M{"ok": false, "configured": cfg.complete()}
	if !cfg.complete() {
		out["error"] = "The catalogue needs an address, a name, an id and a collection."
		if cfg.Problem == "insecure" {
			out["error"] = "Use https, or allow a private address."
		}
		return out
	}
	if c.client == nil {
		if u, err := url.Parse(cfg.Origin); err == nil {
			if err := (netguard.Policy{AllowPrivate: cfg.AllowPrivate}).Resolve(ctx, u.Hostname()); err != nil {
				out["error"] = "That address isn't allowed: it is on this machine or a private network."
				if !errors.Is(err, netguard.ErrRefused) {
					out["error"] = "That address didn't resolve."
				}
				return out
			}
		}
	}
	// A fresh catalogue, so the test never answers from the cache.
	client := c.client
	if client == nil {
		client = netguard.Policy{AllowPrivate: cfg.AllowPrivate, Timeout: mergeconflict.Timeout}.Client()
	}
	listing, err := mergeconflict.NewCatalogue(cfg.Config, client).Catalogue()
	if err != nil {
		var source *mergeconflict.SourceError
		out["error"] = "The catalogue didn't answer."
		if errors.As(err, &source) {
			out["error"] = source.Message
		}
		return out
	}
	out["ok"], out["recordings"], out["rejected"] = true, len(listing.Recordings), listing.Rejected
	return out
}

// isCatalogue reports the configured catalogue's service id, on or off.
func (s *Server) isCatalogue(service string) bool {
	c := s.catalogue()
	return c != nil && service != "" && service == c.config().Service
}

// catalogueService is the catalogue's service id, or "" when there is none.
func (s *Server) catalogueService() string {
	if c := s.catalogue(); c != nil && c.config().complete() {
		return c.config().Service
	}
	return ""
}

// ServiceName is a service's display name: a Volumio service's, or the
// catalogue's configured name.
func (s *Server) ServiceName(service string) string {
	if name, ok := Services[service]; ok {
		return name
	}
	if s.isCatalogue(service) {
		return s.catalogue().config().Name
	}
	return service
}

// catalogueURI is the shape of a catalogue recording reference,
// <service>://<collection>/<record id>, whatever catalogue it came from.
var catalogueURI = regexp.MustCompile(`^([a-z][a-z0-9-]{1,31})://[A-Za-z_][A-Za-z0-9_]{0,63}/[a-z0-9]{15}$`)

func isCatalogueURI(service, uri string) bool {
	m := catalogueURI.FindStringSubmatch(uri)
	return m != nil && m[1] == service && !settings.ReservedServices[service]
}

func (s *Server) catalogueStatus() (ProviderStatus, bool) {
	c := s.catalogue()
	if c == nil {
		return ProviderStatus{}, false
	}
	cfg := c.config()
	if cfg.Service == "" {
		return ProviderStatus{}, false
	}
	name := cfg.Name
	if name == "" {
		name = "Catalogue"
	}
	st := ProviderStatus{ID: cfg.Service, Name: name, Kind: ProviderCatalogue, Icon: cfg.Icon,
		Capabilities: []string{CapRecordings, CapShareLinks}, Supported: true, Installed: Yes, Configured: cfg.complete(),
		Authenticated: Unknown, Enabled: cfg.Enabled, Available: c.usable() && s.ServiceEnabled(cfg.Service),
		Locked: s.lockedKeys(settings.CatalogueEnabled, settings.CatalogueName, settings.CatalogueService, settings.CatalogueIcon,
			settings.CatalogueOrigin, settings.CatalogueCollection, settings.CatalogueCollectionID, settings.CatalogueMaxRecords)}
	if c.override != nil && c.override.Origin != "" {
		st.Locked = []string{settings.CatalogueEnabled, settings.CatalogueName, settings.CatalogueService, settings.CatalogueIcon,
			settings.CatalogueOrigin, settings.CatalogueCollection, settings.CatalogueCollectionID, settings.CatalogueMaxRecords}
	}
	activity := s.activitySnapshot("catalogue")
	if activity.LastOK > 0 {
		st.Authenticated = Yes
	}
	st.Status = &activity
	switch {
	case !st.Enabled:
		st.Reason, activity.State = "off", "off"
	case !st.Configured:
		st.Reason = "not_configured"
	case activity.State == "failing":
		st.Reason = "unreachable"
	}
	return st, true
}
