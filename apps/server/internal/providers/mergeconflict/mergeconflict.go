// Package mergeconflict is Fair Play's custom audio catalogue: published
// recordings in a PocketBase collection, read over HTTPS. Metadata only;
// audio goes directly to Volumio. Merge Conflict, the band whose catalogue
// it was written for (a port of merge_conflict.py), is its preset
// (MergeConflict); any other catalogue configures its name, service id,
// collection and field names (Config).
//
// Exported API:
//
//	const Service, Collection, Fields
//	const TTL, Timeout, MaxBytes, MaxPages, MaxRecords
//	type SourceError{Message, Status, Code}
//	type Config{Origin, LongSeconds}
//	func ConfigFromEnv(getenv func(string) string) (Config, error)  // MERGE_CONFLICT_ORIGIN, MERGE_CONFLICT_LONG_SECONDS
//	func ValidateOrigin(origin string) (string, error)
//	type Record                          // one normalised recording (fixed shape)
//	func Normalise(raw any) (Record, error)
//	func (Record) Public() map[string]any  // public(record): no private fields
//	func RecordingID(uri any) (string, error)
//	func AudioURL(origin string, r Record) (string, error)
//	type Catalogue; func NewCatalogue(cfg Config, client *http.Client) *Catalogue
//	func (*Catalogue) Origin() string; LongSeconds() int
//	func (*Catalogue) Catalogue() (Listing, error)
//	func (*Catalogue) ResolveShare(slug string) (map[string]any, error)
//	func (*Catalogue) Resolve(uri string, fresh bool) (Record, error)
//	func (*Catalogue) Prepare(uri string) (map[string]any, error)   // public record + streamUri
//	type Listing{Recordings, Stale, Issue, Rejected, LongRecordingSeconds}
//
// Records are a fixed struct; everything handed to the server as a track
// (Public, ResolveShare, Prepare, Listing.Recordings) is map[string]any so it
// can be stored and extended like any other track.
package mergeconflict

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"math"
	"net/http"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/nexdynamic/fair-play/internal/providers/internal/pycompat"
)

const (
	Service    = "merge-conflict"
	Collection = "pbc_3660498186"
	TTL        = 300 * time.Second
	Timeout    = 8 * time.Second
	MaxBytes   = 2_000_000
	MaxPages   = 50
	MaxRecords = 5000
	Fields     = "id,collectionId,title,kind,published,recordedAt,durationSeconds,slug,audio,note,tags,commitId"
	// DefaultLongSeconds is MERGE_CONFLICT_LONG_SECONDS' default.
	DefaultLongSeconds = 900
)

// AudioTypes are the Content-Types accepted for a recording's audio file.
var AudioTypes = map[string]bool{"audio/mpeg": true, "audio/mp3": true, "audio/wav": true, "audio/wave": true, "audio/x-wav": true,
	"audio/vnd.wave": true, "audio/flac": true, "audio/x-flac": true, "audio/mp4": true, "audio/x-m4a": true, "application/octet-stream": true}

var (
	idPattern   = regexp.MustCompile(`^[a-z0-9]{15}$`)
	filename    = regexp.MustCompile(`^(?i:[A-Za-z0-9][A-Za-z0-9_.-]{0,239}\.(mp3|wav|flac|m4a))$`)
	reference   = regexp.MustCompile(`^merge-conflict://sessions/([a-z0-9]{15})$`)
	slugPattern = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,160}$`)
	tags        = regexp.MustCompile(`<[^>]*>`)
)

// SourceError is a Merge Conflict failure with an HTTP status and stable code.
type SourceError struct {
	Message string
	Status  int
	Code    string
}

func (e *SourceError) Error() string { return e.Message }

func sourceError(message string, statusCode ...any) *SourceError {
	e := &SourceError{Message: message, Status: 502, Code: "merge_conflict_unavailable"}
	if len(statusCode) > 0 {
		e.Status = statusCode[0].(int)
	}
	if len(statusCode) > 1 {
		e.Code = statusCode[1].(string)
	}
	return e
}

// Config is one catalogue's configuration.
type Config struct {
	Origin      string // fixed origin, no trailing slash; empty switches the catalogue off
	LongSeconds int    // recordings at least this long need confirmation
	// Name is shown as the source and the artist ("Merge Conflict").
	Name string
	// Service is the service id stored with every track ("merge-conflict").
	// Empty applies the Merge Conflict preset to every field below.
	Service string
	// Collection is the PocketBase collection's name ("sessions").
	Collection string
	// CollectionID, when set, must match every record's collectionId.
	CollectionID string
	// Fields maps Fair Play's field names to the collection's
	// (settings.CatalogueFieldNames); missing names use the defaults.
	Fields map[string]string
	// TTL is how long the catalogue and a recording are cached.
	TTL time.Duration
	// MaxRecords caps the catalogue.
	MaxRecords int
	// Kinds are the kind values accepted; empty accepts any short word.
	Kinds []string
}

// DefaultFields are the Merge Conflict collection's field names.
var DefaultFields = map[string]string{"title": "title", "kind": "kind", "published": "published",
	"recordedAt": "recordedAt", "duration": "durationSeconds", "slug": "slug", "audio": "audio", "note": "note", "tags": "tags"}

// MergeConflict is the preset for the band's own catalogue.
func MergeConflict(origin string, longSeconds int) Config {
	return Config{Origin: origin, LongSeconds: longSeconds, Name: "Merge Conflict", Service: Service, Collection: "sessions",
		CollectionID: Collection, Fields: DefaultFields, TTL: TTL, MaxRecords: MaxRecords, Kinds: []string{"session", "cut"}}
}

// complete fills what a Config leaves out: everything from the preset when
// it names no service, otherwise the defaults.
func (c Config) complete() Config {
	if c.Service == "" {
		preset := MergeConflict(c.Origin, c.LongSeconds)
		return preset
	}
	fields := map[string]string{}
	for k, v := range DefaultFields {
		fields[k] = v
	}
	for k, v := range c.Fields {
		fields[k] = v
	}
	c.Fields = fields
	if c.Name == "" {
		c.Name = c.Service
	}
	if c.TTL <= 0 {
		c.TTL = TTL
	}
	if c.MaxRecords <= 0 || c.MaxRecords > MaxRecords {
		c.MaxRecords = MaxRecords
	}
	if c.LongSeconds <= 0 {
		c.LongSeconds = DefaultLongSeconds
	}
	return c
}

// fieldList is the fields query parameter: what Normalise reads, nothing else.
func (c Config) fieldList() string {
	names := []string{"id", "collectionId"}
	for _, key := range []string{"title", "kind", "published", "recordedAt", "duration", "slug", "audio", "note", "tags"} {
		if name := c.Fields[key]; name != "" {
			names = append(names, name)
		}
	}
	return strings.Join(names, ",")
}

// files is the collection as the file URL names it.
func (c Config) files() string {
	if c.CollectionID != "" {
		return c.CollectionID
	}
	return c.Collection
}

func (c Config) records() string { return "/api/collections/" + c.Collection + "/records" }

// ValidateOrigin applies the Python import-time check: a fixed HTTPS origin.
func ValidateOrigin(origin string) (string, error) {
	origin = strings.TrimRight(origin, "/")
	u, err := pycompat.SplitURL(origin)
	bad := errors.New("MERGE_CONFLICT_ORIGIN must be a fixed HTTPS origin.")
	if err != nil {
		return "", bad
	}
	port, hasPort, err := u.Port()
	if err != nil {
		return "", bad
	}
	user, _, password, _ := u.Userinfo()
	if u.Scheme != "https" || u.Hostname() == "" || user != "" || password != "" || (hasPort && port != 443) ||
		u.Path != "" || u.Query != "" || u.Fragment != "" || strings.Contains(origin, "#") || strings.HasSuffix(origin, "?") {
		return "", bad
	}
	return origin, nil
}

// ConfigFromEnv reads MERGE_CONFLICT_ORIGIN and MERGE_CONFLICT_LONG_SECONDS
// through getenv (os.Getenv in production; a map lookup in tests).
func ConfigFromEnv(getenv func(string) string) (Config, error) {
	// No origin, no Merge Conflict: a fresh install contacts no catalogue.
	origin := getenv("MERGE_CONFLICT_ORIGIN")
	if origin != "" {
		var err error
		if origin, err = ValidateOrigin(origin); err != nil {
			return Config{}, err
		}
	}
	long := DefaultLongSeconds
	if raw := getenv("MERGE_CONFLICT_LONG_SECONDS"); raw != "" {
		n, err := pycompat.Int(raw)
		if err != nil {
			return Config{}, fmt.Errorf("MERGE_CONFLICT_LONG_SECONDS: invalid literal for int(): %q", raw)
		}
		long = int(n)
	}
	return Config{Origin: origin, LongSeconds: max(60, long)}, nil
}

// errRedirect marks a refused redirect; it is the SourceError the Python
// NoRedirect handler raised.
var errRedirect = sourceError("Merge Conflict redirected the request. Try again later.")

// NewHTTPClient returns a client that refuses every redirect with a SourceError.
// It does not limit addresses: the server gives catalogues a netguard client.
func NewHTTPClient() *http.Client {
	return &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return errRedirect }}
}

// ---------------------------------------------------------------- records

// Record is one normalised, published recording. audio is the private
// validated filename (Python's "_audio") and never leaves the package except
// through AudioURL.
type Record struct {
	ID         string
	Title      string
	Duration   int
	Kind       string // "Session" or "Cut"
	RecordedAt string
	Note       string
	Tags       []string
	Format     string
	Available  bool
	Reason     string
	audio      string
	service    string // the catalogue's service id, name and collection
	name       string
	collection string
}

// Public is public(record): the track shape with private fields removed.
func (r Record) Public() map[string]any {
	tags := make([]any, len(r.Tags))
	for i, t := range r.Tags {
		tags[i] = t
	}
	service, name, collection := r.service, r.name, r.collection
	if service == "" {
		service, name, collection = Service, "Merge Conflict", "sessions"
	}
	return map[string]any{"id": r.ID, "recordingId": r.ID, "uri": service + "://" + collection + "/" + r.ID,
		"service": service, "source": name, "title": r.Title, "artist": name,
		"album": "", "duration": r.Duration, "kind": r.Kind, "recordedAt": r.RecordedAt, "note": r.Note, "tags": tags,
		"format": r.Format, "available": r.Available, "reason": r.Reason, "art": ""}
}

var errInvalid = errors.New("invalid recording")

func text(value any, maximum int, required bool) (string, error) {
	s, ok := value.(string)
	if !ok || pycompat.Len(s) > maximum || (required && pycompat.Strip(s) == "") {
		return "", fmt.Errorf("%w: Invalid recording text.", errInvalid)
	}
	cleaned := pycompat.Strip(html.UnescapeString(tags.ReplaceAllString(s, "")))
	if required && cleaned == "" {
		return "", fmt.Errorf("%w: Empty recording text.", errInvalid)
	}
	return cleaned, nil
}

// Normalise is the strict boundary for a Merge Conflict record.
func Normalise(raw any) (Record, error) { return MergeConflict("", 0).Normalise(raw) }

var kindPattern = regexp.MustCompile(`^[a-z][a-z0-9-]{0,23}$`)

// Normalise is the strict boundary: no remote URL, pathname or file token is
// accepted from a record. Errors wrap a ValueError-equivalent sentinel.
func (c Config) Normalise(raw any) (Record, error) {
	c = c.complete()
	f := c.Fields
	record, ok := raw.(map[string]any)
	if !ok || record[f["published"]] != true {
		return Record{}, fmt.Errorf("%w: Recording is not published.", errInvalid)
	}
	id, ok := record["id"].(string)
	if !ok || !idPattern.MatchString(id) || (c.CollectionID != "" && record["collectionId"] != c.CollectionID) {
		return Record{}, fmt.Errorf("%w: Invalid recording identity.", errInvalid)
	}
	title, err := text(record[f["title"]], 300, true)
	if err != nil {
		return Record{}, err
	}
	kind, _ := record[f["kind"]].(string)
	switch {
	case f["kind"] == "":
		kind = ""
	case len(c.Kinds) > 0 && !slices.Contains(c.Kinds, kind), len(c.Kinds) == 0 && !kindPattern.MatchString(kind):
		return Record{}, fmt.Errorf("%w: Invalid recording kind.", errInvalid)
	}
	date, err := text(record[f["recordedAt"]], 40, true)
	if err != nil {
		return Record{}, err
	}
	if !isoDateTime(strings.ReplaceAll(date, "Z", "+00:00")) {
		return Record{}, fmt.Errorf("%w: Invalid isoformat string: %q", errInvalid, date)
	}
	duration, ok := number(record[f["duration"]])
	if !ok || math.IsNaN(duration) || math.IsInf(duration, 0) || !(duration > 0 && duration <= 604800) {
		return Record{}, fmt.Errorf("%w: Invalid recording duration.", errInvalid)
	}
	audio, _ := record[f["audio"]].(string)
	match := filename.FindStringSubmatch(audio)
	available := match != nil && !strings.Contains(audio, "..")
	rawTags, present := record[f["tags"]]
	if f["tags"] == "" {
		rawTags, present = nil, false
	}
	if !present || rawTags == nil {
		rawTags = []any{}
	}
	list, ok := rawTags.([]any)
	if !ok || len(list) > 40 {
		return Record{}, fmt.Errorf("%w: Invalid recording tags.", errInvalid)
	}
	cleanTags := make([]string, 0, len(list))
	for _, tag := range list {
		t, err := text(tag, 100, true)
		if err != nil {
			return Record{}, err
		}
		cleanTags = append(cleanTags, t)
	}
	noteValue := record[f["note"]]
	if noteValue == nil || f["note"] == "" {
		noteValue = ""
	}
	note, err := text(noteValue, 10000, false)
	if err != nil {
		return Record{}, err
	}
	r := Record{ID: id, Title: title, Duration: int(duration), Kind: titleCase(kind), RecordedAt: date, Note: note, Tags: cleanTags,
		Available: available, Reason: "No supported audio file is available.", service: c.Service, name: c.Name, collection: c.Collection}
	if available {
		r.Format, r.Reason, r.audio = strings.ToUpper(match[1]), "", audio
	}
	return r, nil
}

// number is isinstance(v, (int, float)) and not bool, for json.Number or float64.
func number(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	case json.Number:
		f, err := strconv.ParseFloat(string(x), 64)
		if err != nil {
			var numErr *strconv.NumError
			if errors.As(err, &numErr) && errors.Is(numErr.Err, strconv.ErrRange) {
				return f, true // huge ints/floats: rejected by the range check
			}
			return 0, false
		}
		return f, true
	}
	return 0, false
}

var (
	isoDate = regexp.MustCompile(`^(?:([0-9]{4})-([0-9]{2})-([0-9]{2})|([0-9]{4})([0-9]{2})([0-9]{2})|([0-9]{4})-?W([0-9]{2})(?:-?([1-7]))?)`)
	isoTime = regexp.MustCompile(`^([0-9]{2})(?::?([0-9]{2})(?::?([0-9]{2})(?:[.,]([0-9]+))?)?)?` +
		`(?:Z|([+-])([0-9]{2})(?::?([0-9]{2})(?::?([0-9]{2})(?:\.([0-9]{1,6}))?)?)?)?$`)
)

// isoDateTime approximates Python 3.11+ datetime.fromisoformat acceptance.
func isoDateTime(s string) bool {
	m := isoDate.FindStringSubmatch(s)
	if m == nil {
		return false
	}
	atoi := func(x string) int { n, _ := strconv.Atoi(x); return n }
	switch {
	case m[1] != "" || m[4] != "":
		y, mo, d := atoi(m[1]+m[4]), atoi(m[2]+m[5]), atoi(m[3]+m[6])
		if y < 1 || mo < 1 || mo > 12 || d < 1 || d > time.Date(y, time.Month(mo)+1, 0, 0, 0, 0, 0, time.UTC).Day() {
			return false
		}
	default:
		y, w := atoi(m[7]), atoi(m[8])
		if y < 1 || w < 1 || w > 53 {
			return false
		}
		if w == 53 { // only long ISO years have week 53
			if _, last := time.Date(y, 12, 28, 0, 0, 0, 0, time.UTC).ISOWeek(); last != 53 {
				return false
			}
		}
	}
	rest := s[len(m[0]):]
	if rest == "" {
		return true
	}
	_, size := firstRune(rest)
	rest = rest[size:] // any single separator character
	t := isoTime.FindStringSubmatch(rest)
	if t == nil {
		return false
	}
	if atoi(t[1]) > 23 || (t[2] != "" && atoi(t[2]) > 59) || (t[3] != "" && atoi(t[3]) > 59) {
		return false
	}
	if t[5] != "" && (atoi(t[6]) > 23 || (t[7] != "" && atoi(t[7]) > 59) || (t[8] != "" && atoi(t[8]) > 59)) {
		return false
	}
	return true
}

func firstRune(s string) (rune, int) {
	for _, r := range s {
		return r, len(string(r))
	}
	return 0, 0
}

func titleCase(word string) string {
	if word == "" {
		return ""
	}
	return strings.ToUpper(word[:1]) + word[1:]
}

// RecordingID extracts the id from a merge-conflict://sessions/<id> reference.
func RecordingID(uri any) (string, error) {
	s, _ := uri.(string)
	if m := reference.FindStringSubmatch(s); m != nil {
		return m[1], nil
	}
	return "", sourceError("Choose a recording from Merge Conflict.", 400, "bad_recording")
}

// RecordingID extracts the id from this catalogue's <service>://<collection>/<id> reference.
func (c Config) RecordingID(uri any) (string, error) {
	c = c.complete()
	s, _ := uri.(string)
	if id, ok := strings.CutPrefix(s, c.Service+"://"+c.Collection+"/"); ok && idPattern.MatchString(id) {
		return id, nil
	}
	return "", sourceError("Choose a recording from "+c.Name+".", 400, "bad_recording")
}

// AudioURL is the recording's file URL on origin, in the Merge Conflict collection.
func AudioURL(origin string, r Record) (string, error) {
	return MergeConflict(origin, 0).AudioURL(r)
}

// AudioURL is the recording's file URL on the catalogue's origin.
func (c Config) AudioURL(r Record) (string, error) {
	c = c.complete()
	if !r.Available || !filename.MatchString(r.audio) || strings.Contains(r.audio, "..") || !idPattern.MatchString(r.ID) {
		return "", sourceError("This recording has no supported audio file.", 400, "recording_unavailable")
	}
	return c.Origin + "/api/files/" + c.files() + "/" + r.ID + "/" + pycompat.Quote(r.audio, ""), nil
}

// ---------------------------------------------------------------- catalogue

// Listing is what Catalogue returns to the page.
type Listing struct {
	Recordings           []map[string]any `json:"recordings"`
	Stale                bool             `json:"stale"`
	Issue                string           `json:"issue"`
	Rejected             int              `json:"rejected"`
	LongRecordingSeconds int              `json:"longRecordingSeconds"`
}

type cached struct {
	at     time.Time
	record Record
}

// Catalogue caches the published catalogue and individual recordings.
type Catalogue struct {
	cfg         Config
	origin      string
	longSeconds int
	client      *http.Client
	// Now is the monotonic clock; tests replace it.
	Now func() time.Time

	mu       sync.Mutex
	records  []Record
	loaded   bool
	updated  time.Time
	retryAt  time.Time
	details  map[string]cached
	order    []string // details keys in insertion order (Python dict order)
	rejected int
}

// NewCatalogue builds a catalogue for cfg. A nil client gets NewHTTPClient();
// a supplied client should refuse redirects the same way.
func NewCatalogue(cfg Config, client *http.Client) *Catalogue {
	if client == nil {
		client = NewHTTPClient()
	}
	cfg = cfg.complete()
	return &Catalogue{cfg: cfg, origin: cfg.Origin, longSeconds: cfg.LongSeconds, client: client, Now: time.Now, details: map[string]cached{}}
}

// Config is the catalogue's configuration, completed.
func (c *Catalogue) Config() Config { return c.cfg }

// Name is the catalogue's name, for messages.
func (c *Catalogue) Name() string { return c.cfg.Name }

// errorf is a SourceError naming this catalogue in place of Merge Conflict.
func (c *Catalogue) named(err error) error {
	var se *SourceError
	if c.cfg.Name == "Merge Conflict" || !errors.As(err, &se) {
		return err
	}
	copied := *se
	copied.Message = strings.ReplaceAll(se.Message, "Merge Conflict", c.cfg.Name)
	return &copied
}

// Origin is the configured Merge Conflict origin.
func (c *Catalogue) Origin() string { return c.origin }

// LongSeconds is the configured long-recording threshold.
func (c *Catalogue) LongSeconds() int { return c.longSeconds }

func asSourceError(err error) (*SourceError, bool) {
	var se *SourceError
	ok := errors.As(err, &se)
	return se, ok
}

// fetchJSON is _json(path, params).
func (c *Catalogue) fetchJSON(path string, params ...[2]string) (map[string]any, error) {
	url := c.origin + path
	if len(params) > 0 {
		url += "?" + pycompat.URLEncode(params...)
	}
	ctx, cancel := context.WithTimeout(context.Background(), Timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, sourceError("Merge Conflict is not answering. Try again in a moment.")
	}
	req.Header.Set("Accept", "application/json")
	resp, err := c.client.Do(req)
	if err != nil {
		if se, ok := asSourceError(err); ok {
			return nil, se
		}
		return nil, sourceError("Merge Conflict is not answering. Try again in a moment.")
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		if resp.StatusCode == 404 {
			return nil, sourceError("This Merge Conflict recording is no longer published.", 400, "recording_unavailable")
		}
		return nil, sourceError("Merge Conflict could not return the recording.")
	}
	if resp.StatusCode != 200 {
		return nil, sourceError("Merge Conflict did not return its catalogue.")
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, MaxBytes+1))
	if err != nil {
		return nil, sourceError("Merge Conflict is not answering. Try again in a moment.")
	}
	if len(raw) > MaxBytes {
		return nil, sourceError("Merge Conflict returned too much metadata.")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var data any
	if err := dec.Decode(&data); err != nil || dec.More() {
		return nil, sourceError("Merge Conflict is not answering. Try again in a moment.")
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, sourceError("Merge Conflict is not answering. Try again in a moment.")
	}
	m, ok := data.(map[string]any)
	if !ok {
		return nil, sourceError("Merge Conflict is not answering. Try again in a moment.")
	}
	return m, nil
}

// exactInt is Python's `type(v) is int`.
func exactInt(v any) (int, bool) {
	n, ok := v.(json.Number)
	if !ok || strings.ContainsAny(string(n), ".eE") {
		return 0, false
	}
	i, err := strconv.Atoi(string(n))
	return i, err == nil
}

// equalsInt is Python's `v == n` for a decoded JSON value (True == 1, 1.0 == 1).
func equalsInt(v any, n int) bool {
	switch x := v.(type) {
	case bool:
		return (x && n == 1) || (!x && n == 0)
	case json.Number:
		f, err := strconv.ParseFloat(string(x), 64)
		return err == nil && f == float64(n)
	case float64:
		return x == float64(n)
	}
	return false
}

const staleIssue = "Merge Conflict could not refresh. Showing the last catalogue."

// Catalogue returns the published recordings, newest first, refreshing at most
// every TTL and falling back to the last good catalogue for 15 s after a failure.
func (c *Catalogue) listing() (Listing, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.Now()
	stale, issue := false, ""
	if !c.loaded || now.Sub(c.updated) >= c.cfg.TTL {
		if now.Before(c.retryAt) {
			if !c.loaded {
				return Listing{}, sourceError("Merge Conflict is not answering. Try again shortly.")
			}
			stale, issue = true, staleIssue
		} else if records, rejected, err := c.load(now); err != nil {
			c.retryAt = now.Add(15 * time.Second)
			if !c.loaded {
				return Listing{}, err
			}
			stale, issue = true, staleIssue
		} else {
			c.records, c.loaded = records, true
			c.updated, c.rejected = now, rejected
		}
	}
	out := make([]map[string]any, len(c.records))
	for i, r := range c.records {
		out[i] = r.Public()
	}
	return Listing{Recordings: out, Stale: stale, Issue: issue, Rejected: c.rejected, LongRecordingSeconds: c.longSeconds}, nil
}

func (c *Catalogue) load(now time.Time) ([]Record, int, error) {
	var records []Record
	seen := map[string]bool{}
	rejected, page := 0, 1
	deadline := now.Add(20 * time.Second)
	for {
		if c.Now().After(deadline) {
			return nil, 0, sourceError("Merge Conflict catalogue pagination took too long.")
		}
		data, err := c.fetchJSON(c.cfg.records(),
			[2]string{"page", strconv.Itoa(page)}, [2]string{"perPage", "100"}, [2]string{"filter", c.cfg.Fields["published"] + " = true"},
			[2]string{"sort", "-" + c.cfg.Fields["recordedAt"]}, [2]string{"fields", c.cfg.fieldList()})
		if err != nil {
			return nil, 0, err
		}
		pages, ok := exactInt(data["totalPages"])
		items, isList := data["items"].([]any)
		if !ok || pages < 0 || pages > MaxPages || !equalsInt(data["page"], page) || !isList || len(items) > 100 {
			return nil, 0, sourceError("Merge Conflict returned an invalid catalogue page.")
		}
		for _, raw := range items {
			record, err := c.cfg.Normalise(raw)
			if err != nil {
				rejected++
				continue
			}
			if seen[record.ID] {
				return nil, 0, sourceError("Merge Conflict repeated a recording across pages.")
			}
			seen[record.ID] = true
			records = append(records, record)
		}
		if len(records) > c.cfg.MaxRecords {
			return nil, 0, sourceError("The Merge Conflict catalogue is too large.")
		}
		if page >= pages {
			break
		}
		if len(items) == 0 {
			return nil, 0, sourceError("Merge Conflict returned an incomplete catalogue.")
		}
		page++
	}
	sort.SliceStable(records, func(i, j int) bool { return records[i].RecordedAt > records[j].RecordedAt })
	if records == nil {
		records = []Record{}
	}
	return records, rejected, nil
}

// ResolveShare finds the one published, playable recording with this share slug.
func (c *Catalogue) resolveShare(slug string) (map[string]any, error) {
	if !slugPattern.MatchString(slug) {
		return nil, sourceError("That Merge Conflict recording link is invalid.", 400)
	}
	slugField := c.cfg.Fields["slug"]
	if slugField == "" {
		return nil, c.named(sourceError("That Merge Conflict recording link is invalid.", 400))
	}
	result, err := c.fetchJSON(c.cfg.records(),
		[2]string{"filter", c.cfg.Fields["published"] + ` = true && ` + slugField + ` = "` + slug + `"`}, [2]string{"perPage", "2"},
		[2]string{"fields", c.cfg.fieldList()})
	if err != nil {
		return nil, err
	}
	records, _ := pycompat.Get(result, "items", []any{}).([]any)
	if len(records) == 1 {
		if raw, ok := records[0].(map[string]any); ok && raw[slugField] == slug {
			if record, err := c.cfg.Normalise(raw); err == nil && record.Available {
				return record.Public(), nil
			}
		}
	}
	return nil, sourceError("This Merge Conflict recording is unavailable.", 404, "recording_unavailable")
}

// Resolve returns the current published record for a merge-conflict:// URI,
// from a TTL cache unless fresh is set.
func (c *Catalogue) resolve(uri string, fresh bool) (Record, error) {
	id, err := c.cfg.RecordingID(uri)
	if err != nil {
		return Record{}, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if hit, ok := c.details[id]; !fresh && ok && c.Now().Sub(hit.at) < c.cfg.TTL {
		return hit.record, nil
	}
	data, err := c.fetchJSON(c.cfg.records()+"/"+id, [2]string{"fields", c.cfg.fieldList()})
	if err != nil {
		return Record{}, err
	}
	record, err := c.cfg.Normalise(data)
	if err != nil {
		return Record{}, sourceError("This Merge Conflict recording is no longer available.", 400, "recording_unavailable")
	}
	if record.ID != id {
		return Record{}, sourceError("Merge Conflict returned the wrong recording.")
	}
	if !record.Available {
		return Record{}, sourceError(record.Reason, 400, "recording_unavailable")
	}
	if _, exists := c.details[id]; !exists {
		c.order = append(c.order, id)
	}
	c.details[id] = cached{at: c.Now(), record: record}
	if len(c.details) > c.cfg.MaxRecords {
		oldest := c.order[0]
		c.order = c.order[1:]
		delete(c.details, oldest)
	}
	return record, nil
}

// Prepare revalidates publication (never trusting a queued URL or cached
// state) and checks the audio file with a HEAD request only. A full recording
// never passes through Fair Play. It returns the public track plus streamUri.
func (c *Catalogue) prepare(uri string) (map[string]any, error) {
	record, err := c.resolve(uri, true)
	if err != nil {
		return nil, err
	}
	url, err := c.cfg.AudioURL(record)
	if err != nil {
		return nil, err
	}
	unavailable := sourceError("The Merge Conflict audio file could not be opened.", 400, "recording_unavailable")
	ctx, cancel := context.WithTimeout(context.Background(), Timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, url, nil)
	if err != nil {
		return nil, unavailable
	}
	req.Header.Set("Range", "bytes=0-0")
	resp, err := c.client.Do(req)
	if err != nil {
		if se, ok := asSourceError(err); ok {
			return nil, se
		}
		return nil, unavailable
	}
	resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, unavailable
	}
	contentType, _, _ := strings.Cut(resp.Header.Get("Content-Type"), ";")
	if (resp.StatusCode != 200 && resp.StatusCode != 206) || resp.Header.Get("Content-Length") == "0" ||
		!AudioTypes[strings.ToLower(contentType)] {
		return nil, sourceError("The Merge Conflict audio file is unavailable.", 400, "recording_unavailable")
	}
	track := record.Public()
	track["streamUri"] = url
	return track, nil
}

// Catalogue returns the published recordings, newest first, refreshing at most
// every TTL and falling back to the last good catalogue for 15 s after a failure.
func (c *Catalogue) Catalogue() (Listing, error) {
	listing, err := c.listing()
	return listing, c.named(err)
}

// ResolveShare finds the one published, playable recording with this share slug.
func (c *Catalogue) ResolveShare(slug string) (map[string]any, error) {
	record, err := c.resolveShare(slug)
	return record, c.named(err)
}

// Resolve returns the current published record for a catalogue URI, from a
// TTL cache unless fresh is set.
func (c *Catalogue) Resolve(uri string, fresh bool) (Record, error) {
	record, err := c.resolve(uri, fresh)
	return record, c.named(err)
}

// Prepare revalidates publication and checks the audio file with a HEAD
// request only. It returns the public track plus streamUri.
func (c *Catalogue) Prepare(uri string) (map[string]any, error) {
	track, err := c.prepare(uri)
	return track, c.named(err)
}
