// Package settings holds Fair Play's admin-managed application settings: a
// typed registry of definitions, persisted as PocketBase records in the
// app_settings collection, with environment variables that can enforce a
// value admins cannot change.
//
// Configuration in Fair Play comes in layers (see docs/generalisation/foundations.md):
//
//   - deployment configuration: environment variables read once at start
//     (jukebox.ConfigFromEnv); never editable from the app;
//   - application settings (this package): admin-managed, persisted, validated,
//     revisioned and published to browsers when public;
//   - secrets: write-only settings (Definition.Secret) whose values never leave
//     the server in API responses or live events;
//   - per-person preferences, runtime state and discovered capabilities, which
//     live elsewhere.
//
// Precedence for a setting's value, strongest first:
//
//  1. its environment variable (FAIRPLAY_<KEY>, e.g. FAIRPLAY_INSTANCE_NAME):
//     enforced, reported as locked, and refused on Set;
//  2. the value an admin stored;
//  3. the definition's default.
//
// A definition with Restart set takes effect at the next start: Running
// returns the value the process started with, and Describe reports a pending
// change until then.
package settings

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/types"
)

// Collection stores one record per stored setting.
const Collection = "app_settings"

// SchemaVersion is the shape of a stored value. A record written under an
// older version is upgraded by a migration (internal/migrate) before load.
const SchemaVersion = 1

// Kind is a setting's value type.
type Kind string

const (
	KindString Kind = "string"
	KindText   Kind = "text" // longer free text
	KindBool   Kind = "bool"
	KindEnum   Kind = "enum"
	KindInt    Kind = "int"  // a whole number from Min to Max (see kinds.go)
	KindList   Kind = "list" // a list of one-line strings (see kinds.go)
)

// Scope says who may read a setting.
type Scope string

const (
	// Public settings are served to every browser (GET /api/instance and the
	// live "settings" field). Never mark a secret public.
	Public Scope = "public"
	// Admin settings are read only by people allowed to manage settings.
	Admin Scope = "admin"
)

// Source is where a setting's current value comes from.
type Source string

const (
	FromDefault     Source = "default"
	FromStored      Source = "stored"
	FromEnvironment Source = "environment"
)

// Definition describes one setting.
type Definition struct {
	Key         string
	Kind        Kind
	Scope       Scope
	Label       string
	Description string
	Default     any
	Options     []string // KindEnum
	Max         int      // longest string, in characters; the largest KindInt
	Min         int      // the smallest KindInt
	// Restart marks a setting the running server reads only at start.
	Restart bool
	// Secret settings are write-only: no API or live event carries the value.
	Secret bool
	// Check validates and normalises a value already of the right kind.
	Check func(value any) (any, error)
}

// EnvName is the environment variable that enforces the setting.
func (d Definition) EnvName() string {
	var b strings.Builder
	b.WriteString("FAIRPLAY_")
	for i, r := range d.Key {
		switch {
		case r == '.':
			b.WriteByte('_')
		case unicode.IsUpper(r):
			if i > 0 && d.Key[i-1] != '.' {
				b.WriteByte('_')
			}
			b.WriteRune(r)
		default:
			b.WriteRune(unicode.ToUpper(r))
		}
	}
	return b.String()
}

// ErrUnknown is a key the registry does not define.
var ErrUnknown = errors.New("unknown setting")

// ErrLocked is a setting enforced by the environment.
var ErrLocked = errors.New("set by the server's environment")

// Invalid is a value a definition refuses; Msg is safe to show.
type Invalid struct{ Key, Msg string }

func (e *Invalid) Error() string { return e.Msg }

// Validate converts raw (JSON-decoded, or an environment string when fromEnv)
// to the definition's kind and checks it.
func (d Definition) Validate(raw any, fromEnv bool) (any, error) {
	bad := func(format string, args ...any) error {
		return &Invalid{Key: d.Key, Msg: fmt.Sprintf(format, args...)}
	}
	var value any
	switch d.Kind {
	case KindBool:
		switch v := raw.(type) {
		case bool:
			value = v
		case string:
			if !fromEnv {
				return nil, bad("%s must be on or off.", d.Label)
			}
			switch strings.ToLower(strings.TrimSpace(v)) {
			case "1", "true", "on", "yes":
				value = true
			case "0", "false", "off", "no":
				value = false
			default:
				return nil, bad("%s must be on or off.", d.Label)
			}
		default:
			return nil, bad("%s must be on or off.", d.Label)
		}
	case KindInt:
		var n float64
		switch v := raw.(type) {
		case float64:
			n = v
		case int:
			n = float64(v)
		case string:
			parsed, err := strconv.Atoi(strings.TrimSpace(v))
			if !fromEnv || err != nil {
				return nil, bad("%s must be a whole number.", d.Label)
			}
			n = float64(parsed)
		default:
			return nil, bad("%s must be a whole number.", d.Label)
		}
		if n != math.Trunc(n) || math.IsInf(n, 0) {
			return nil, bad("%s must be a whole number.", d.Label)
		}
		if n < float64(d.Min) || n > float64(d.Max) {
			return nil, bad("%s must be from %d to %d.", d.Label, d.Min, d.Max)
		}
		value = int(n)
	case KindString, KindText, KindEnum:
		text, ok := raw.(string)
		if !ok {
			return nil, bad("%s must be text.", d.Label)
		}
		text = strings.TrimSpace(text)
		if d.Kind != KindText && strings.ContainsAny(text, "\r\n") {
			return nil, bad("%s must be one line.", d.Label)
		}
		if d.Max > 0 && len([]rune(text)) > d.Max {
			return nil, bad("%s must be at most %d characters.", d.Label, d.Max)
		}
		if d.Kind == KindEnum {
			found := false
			for _, option := range d.Options {
				found = found || option == text
			}
			if !found {
				return nil, bad("Choose one of: %s.", strings.Join(d.Options, ", "))
			}
		}
		value = text
	default:
		more, err := d.validateMore(raw, fromEnv)
		if err != nil {
			return nil, err
		}
		value = more
	}
	if d.Check != nil {
		return d.Check(value)
	}
	return value, nil
}

// Registry is an ordered set of definitions.
type Registry struct {
	order []string
	defs  map[string]Definition
}

// NewRegistry checks and indexes definitions; it panics on a programming
// error (duplicate key, invalid default, public secret).
func NewRegistry(defs ...Definition) *Registry {
	r := &Registry{defs: map[string]Definition{}}
	for _, d := range defs {
		if _, dup := r.defs[d.Key]; dup || d.Key == "" {
			panic("settings: duplicate or empty key " + d.Key)
		}
		if d.Secret && d.Scope == Public {
			panic("settings: a secret cannot be public: " + d.Key)
		}
		if d.Label == "" {
			d.Label = d.Key
		}
		if d.Default != nil {
			if _, err := d.Validate(d.Default, false); err != nil {
				panic(fmt.Sprintf("settings: default for %s: %v", d.Key, err))
			}
		}
		r.defs[d.Key] = d
		r.order = append(r.order, d.Key)
	}
	return r
}

// Lookup returns a definition.
func (r *Registry) Lookup(key string) (Definition, bool) {
	d, ok := r.defs[key]
	return d, ok
}

// Keys lists the keys in registry order.
func (r *Registry) Keys() []string { return append([]string(nil), r.order...) }

// Snapshot is the public settings as browsers see them.
type Snapshot struct {
	Revision int            `json:"revision"`
	Values   map[string]any `json:"values"`
}

// Entry describes one setting for an admin.
type Entry struct {
	Key            string   `json:"key"`
	Kind           Kind     `json:"kind"`
	Scope          Scope    `json:"scope"`
	Label          string   `json:"label"`
	Description    string   `json:"description,omitempty"`
	Value          any      `json:"value,omitempty"` // absent for secrets
	Default        any      `json:"default,omitempty"`
	Options        []string `json:"options,omitempty"`
	Min            int      `json:"min,omitempty"`
	Max            int      `json:"max,omitempty"`
	Source         Source   `json:"source"`
	Locked         bool     `json:"locked"`
	Restart        bool     `json:"restart"`
	PendingRestart bool     `json:"pendingRestart"`
	Secret         bool     `json:"secret"`
	Set            bool     `json:"set"` // a secret has a value
	UpdatedBy      string   `json:"updatedBy,omitempty"`
	UpdatedAt      float64  `json:"updatedAt,omitempty"`
}

type stored struct {
	value     any
	updatedBy string
	updatedAt float64
}

// Store is the live settings of one app.
type Store struct {
	app      core.App
	registry *Registry
	getenv   func(string) (string, bool)
	now      func() time.Time

	mu       sync.RWMutex
	stored   map[string]stored
	env      map[string]any
	boot     map[string]any // Restart settings as the process started
	revision int
	watchers []func(Snapshot)
}

// Options configure a Store; zero values use the process environment and clock.
type Options struct {
	Getenv func(string) (string, bool)
	Now    func() time.Time
}

// Open loads the stored settings and the environment's enforced values. The
// app_settings collection must exist (see EnsureCollection).
func Open(app core.App, registry *Registry, options Options) (*Store, error) {
	s := &Store{app: app, registry: registry, getenv: options.Getenv, now: options.Now,
		stored: map[string]stored{}, env: map[string]any{}, boot: map[string]any{}}
	if s.getenv == nil {
		s.getenv = os.LookupEnv
	}
	if s.now == nil {
		s.now = time.Now
	}
	for _, key := range registry.order {
		d := registry.defs[key]
		raw, ok := s.getenv(d.EnvName())
		if !ok {
			continue
		}
		value, err := d.Validate(raw, true)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", d.EnvName(), err)
		}
		s.env[key] = value
	}
	if err := s.load(); err != nil {
		return nil, err
	}
	for _, key := range registry.order {
		if registry.defs[key].Restart {
			s.boot[key], _ = s.current(key)
		}
	}
	return s, nil
}

// Reload rereads the stored values (after an import or an external edit);
// Restart settings keep their start-up value.
func (s *Store) Reload() error {
	if err := s.load(); err != nil {
		return err
	}
	s.notify()
	return nil
}

func (s *Store) load() error {
	var rows []struct {
		Key       string  `db:"key"`
		Value     string  `db:"value"`
		Revision  int     `db:"revision"`
		UpdatedBy string  `db:"updatedBy"`
		UpdatedAt float64 `db:"updatedAt"`
	}
	if err := s.app.RecordQuery(Collection).Select("key", "value", "revision", "updatedBy", "updatedAt").All(&rows); err != nil {
		return fmt.Errorf("load settings: %w", err)
	}
	values, revision := map[string]stored{}, 0
	for _, row := range rows {
		revision = max(revision, row.Revision)
		d, known := s.registry.defs[row.Key]
		if !known || row.Value == "" || row.Value == "null" {
			continue // a reset, or a setting this version no longer has
		}
		var raw any
		if err := json.Unmarshal([]byte(row.Value), &raw); err != nil {
			continue
		}
		value, err := d.Validate(raw, false)
		if err != nil {
			continue // stored under rules since tightened: the default applies
		}
		values[row.Key] = stored{value: value, updatedBy: row.UpdatedBy, updatedAt: row.UpdatedAt}
	}
	s.mu.Lock()
	s.stored, s.revision = values, revision
	s.mu.Unlock()
	return nil
}

func (s *Store) current(key string) (any, Source) {
	if v, ok := s.env[key]; ok {
		return v, FromEnvironment
	}
	if v, ok := s.stored[key]; ok {
		return v.value, FromStored
	}
	return s.registry.defs[key].Default, FromDefault
}

// Running is the value in effect in this process.
func (s *Store) Running(key string) any {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if v, ok := s.boot[key]; ok {
		return v
	}
	v, _ := s.current(key)
	return v
}

// String is Running for a text setting.
func (s *Store) String(key string) string {
	text, _ := s.Running(key).(string)
	return text
}

// Bool is Running for an on/off setting.
func (s *Store) Bool(key string) bool {
	on, _ := s.Running(key).(bool)
	return on
}

// Revision increases with every stored change.
func (s *Store) Revision() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.revision
}

// Public is the snapshot browsers receive: public settings as they run now.
func (s *Store) Public() Snapshot {
	s.mu.RLock()
	defer s.mu.RUnlock()
	values := map[string]any{}
	for _, key := range s.registry.order {
		d := s.registry.defs[key]
		if d.Scope != Public || d.Secret {
			continue
		}
		if v, ok := s.boot[key]; ok {
			values[key] = v
		} else {
			values[key], _ = s.current(key)
		}
	}
	return Snapshot{Revision: s.revision, Values: values}
}

// Describe lists every setting for an admin; secrets carry only whether they are set.
func (s *Store) Describe() []Entry {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]Entry, 0, len(s.registry.order))
	for _, key := range s.registry.order {
		d := s.registry.defs[key]
		value, source := s.current(key)
		entry := Entry{Key: key, Kind: d.Kind, Scope: d.Scope, Label: d.Label, Description: d.Description,
			Options: d.Options, Min: d.Min, Max: d.Max, Source: source, Locked: source == FromEnvironment,
			Restart: d.Restart, Secret: d.Secret}
		if row, ok := s.stored[key]; ok {
			entry.UpdatedBy, entry.UpdatedAt = row.updatedBy, row.updatedAt
		}
		if d.Secret {
			entry.Set = source != FromDefault
		} else {
			entry.Value, entry.Default = value, d.Default
			if boot, ok := s.boot[key]; ok {
				entry.PendingRestart = !jsonEqual(boot, value)
			}
		}
		out = append(out, entry)
	}
	return out
}

// Secret returns a secret's value for server-side use only.
func (s *Store) Secret(key string) string {
	return s.String(key)
}

// Set validates and stores a value. by is the person id making the change ("" for the system).
func (s *Store) Set(key string, raw any, by string) error {
	d, ok := s.registry.defs[key]
	if !ok {
		return ErrUnknown
	}
	if _, locked := s.env[key]; locked {
		return ErrLocked
	}
	value, err := d.Validate(raw, false)
	if err != nil {
		return err
	}
	return s.write(key, value, by)
}

// Reset returns a setting to its default.
func (s *Store) Reset(key, by string) error {
	if _, ok := s.registry.defs[key]; !ok {
		return ErrUnknown
	}
	if _, locked := s.env[key]; locked {
		return ErrLocked
	}
	return s.write(key, nil, by)
}

func (s *Store) write(key string, value any, by string) error {
	encoded, err := json.Marshal(value)
	if err != nil {
		return err
	}
	now := float64(s.now().UnixMilli()) / 1000
	err = s.app.RunInTransaction(func(tx core.App) error {
		var top struct {
			N int `db:"n"`
		}
		if err := tx.DB().NewQuery(`SELECT coalesce(max(revision), 0) AS n FROM ` + Collection).One(&top); err != nil {
			return err
		}
		record, err := tx.FindFirstRecordByFilter(Collection, "key = {:key}", dbx.Params{"key": key})
		if err != nil {
			collection, cerr := tx.FindCollectionByNameOrId(Collection)
			if cerr != nil {
				return cerr
			}
			record = core.NewRecord(collection)
			record.Set("key", key)
		}
		record.Set("value", types.JSONRaw(encoded))
		record.Set("schema", SchemaVersion)
		record.Set("revision", top.N+1)
		record.Set("updatedBy", by)
		record.Set("updatedAt", now)
		return tx.Save(record)
	})
	if err != nil {
		return err
	}
	if err := s.load(); err != nil {
		return err
	}
	s.notify()
	return nil
}

// Watch calls fn with the public snapshot after every change.
func (s *Store) Watch(fn func(Snapshot)) {
	s.mu.Lock()
	s.watchers = append(s.watchers, fn)
	s.mu.Unlock()
}

func (s *Store) notify() {
	s.mu.RLock()
	watchers := slices.Clone(s.watchers)
	s.mu.RUnlock()
	snapshot := s.Public()
	for _, fn := range watchers {
		fn(snapshot)
	}
}

func jsonEqual(a, b any) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}

// EnsureCollection creates the app_settings collection (used by migration 1).
func EnsureCollection(app core.App) error {
	if _, err := app.FindCollectionByNameOrId(Collection); err == nil {
		return nil
	}
	collection := core.NewBaseCollection(Collection)
	collection.Fields.Add(
		&core.TextField{Name: "key", Required: true, Max: 80},
		&core.JSONField{Name: "value", MaxSize: 64 << 10},
		&core.NumberField{Name: "schema", OnlyInt: true},
		&core.NumberField{Name: "revision", OnlyInt: true},
		&core.TextField{Name: "updatedBy", Max: 24},
		&core.NumberField{Name: "updatedAt"},
	)
	collection.AddIndex("idx_app_settings_key", true, "key", "")
	// Only Fair Play's routes read or write settings (rules nil: superusers only).
	return app.Save(collection)
}
