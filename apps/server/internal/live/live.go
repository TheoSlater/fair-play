// Package live is the Go port of live_events.py: a bounded latest-snapshot
// broadcast for the browser. Slow clients recover from the newest snapshot;
// they never accumulate a backlog of events.
//
// API:
//
//	func New() *Events
//	func (e *Events) Instance() string                   // random hex id per process
//	func (e *Events) Update(changes map[string]any)      // update(**changes)
//	func (e *Events) Read(after int, timeout time.Duration) (revision int, snapshot map[string]any, playerAt time.Time)
//	func (e *Events) Revision() int
//	func (e *Events) ServeHTTP(w http.ResponseWriter, r *http.Request) // GET /api/events (SSE)
//
// Update stores a JSON-normalised deep copy of each field and bumps the
// revision only when some field actually changed. ServeHTTP streams
// "event: state" with {"version":1,"instance","revision","serverTime",
// ...changed fields} (player.sampleAgeMs aged to the send time) and
// "event: heartbeat" / "data: {}" after 10s without a change; at most
// MaxClients streams run at once (503 JSON otherwise).
package live

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"maps"
	"net/http"
	"reflect"
	"sort"
	"strconv"
	"sync"
	"time"
)

// MaxClients bounds concurrent SSE streams.
const MaxClients = 16

var log = slog.Default().With("logger", "fairplay.events")

// Events holds the revisioned snapshot.
type Events struct {
	instance string

	mu          sync.Mutex
	changed     chan struct{}
	revision    int
	snapshot    map[string]any
	order       []string
	playerAt    time.Time
	publishedAt time.Time

	clients chan struct{}
	viewers map[*http.Request]struct{}

	// Delivered, when set before serving, is told each time a browser is
	// sent a revision and which fields it carried.
	Delivered func(r *http.Request, revision int, fields []string, bytes int, elapsed time.Duration)
}

// New returns an empty broadcast with a fresh instance id.
func New() *Events {
	var b [16]byte
	_, _ = rand.Read(b[:])
	return &Events{
		instance: hex.EncodeToString(b[:]),
		changed:  make(chan struct{}),
		snapshot: map[string]any{},
		clients:  make(chan struct{}, MaxClients),
		viewers:  map[*http.Request]struct{}{},
	}
}

// Clients is how many browsers are streaming.
func (e *Events) Clients() int { return len(e.clients) }

// Viewers returns the requests of the browsers streaming now.
func (e *Events) Viewers() []*http.Request {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make([]*http.Request, 0, len(e.viewers))
	for r := range e.viewers {
		out = append(out, r)
	}
	return out
}

// Instance identifies this process's stream, so clients notice restarts.
func (e *Events) Instance() string { return e.instance }

// Revision is the current snapshot revision.
func (e *Events) Revision() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.revision
}

func normalize(v any) any {
	data, err := json.Marshal(v)
	if err != nil {
		return v
	}
	var out any
	if json.Unmarshal(data, &out) != nil {
		return v
	}
	return out
}

func equal(a, b any) bool { return reflect.DeepEqual(a, b) }

// Update merges changes into the snapshot. Nothing happens (no revision)
// when every value equals the stored one; a missing field equals nil.
func (e *Events) Update(changes map[string]any) {
	e.Publish(changes)
}

// Publish is Update that returns the new revision and the fields that
// changed; nothing changed returns no fields and the current revision.
func (e *Events) Publish(changes map[string]any) (int, []string) {
	normalized := make(map[string]any, len(changes))
	keys := make([]string, 0, len(changes))
	for k, v := range changes {
		normalized[k] = normalize(v)
		keys = append(keys, k)
	}
	sort.Strings(keys)
	e.mu.Lock()
	defer e.mu.Unlock()
	var changed []string
	for _, k := range keys {
		if !equal(e.snapshot[k], normalized[k]) {
			changed = append(changed, k)
		}
	}
	if len(changed) == 0 {
		return e.revision, nil
	}
	if _, ok := changes["player"]; ok {
		e.playerAt = time.Now()
	}
	for _, k := range keys {
		if _, exists := e.snapshot[k]; !exists {
			e.order = append(e.order, k)
		}
		e.snapshot[k] = normalized[k]
	}
	e.revision++
	e.publishedAt = time.Now()
	close(e.changed)
	e.changed = make(chan struct{})
	return e.revision, changed
}

// Read waits up to timeout for a revision other than after (use -1 for the
// current state at once) and returns it with a deep copy of the snapshot and
// the time the player field last changed.
func (e *Events) Read(after int, timeout time.Duration) (int, map[string]any, time.Time) {
	revision, snapshot, playerAt, _, _ := e.read(context.Background(), after, timeout)
	return revision, deepCopy(snapshot).(map[string]any), playerAt
}

func (e *Events) read(ctx context.Context, after int, timeout time.Duration) (int, map[string]any, time.Time, []string, time.Time) {
	deadline := time.Now().Add(timeout)
	e.mu.Lock()
	defer e.mu.Unlock()
	for e.revision == after {
		remaining := time.Until(deadline)
		if remaining <= 0 || ctx.Err() != nil {
			break
		}
		ch := e.changed
		e.mu.Unlock()
		timer := time.NewTimer(remaining)
		select {
		case <-ch:
		case <-timer.C:
		case <-ctx.Done():
		}
		timer.Stop()
		e.mu.Lock()
	}
	return e.revision, maps.Clone(e.snapshot), e.playerAt, append([]string(nil), e.order...), e.publishedAt
}

func deepCopy(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, item := range x {
			out[k] = deepCopy(item)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, item := range x {
			out[i] = deepCopy(item)
		}
		return out
	}
	return v
}

// entityChanges compares authoritative replacements, so a slow reader can
// skip intermediate revisions without losing unrelated record changes.
func entityChanges(previous, next any, id string) (map[string]any, bool) {
	before, oldOK := previous.([]any)
	after, newOK := next.([]any)
	if !oldOK || !newOK {
		return nil, false
	}
	old := make(map[string]any, len(before))
	for _, item := range before {
		row := item.(map[string]any)
		old[row[id].(string)] = item
	}
	upsert := []any{}
	for _, item := range after {
		row := item.(map[string]any)
		key := row[id].(string)
		if !equal(old[key], item) {
			upsert = append(upsert, item)
		}
		delete(old, key)
	}
	remove := make([]string, 0, len(old))
	for key := range old {
		remove = append(remove, key)
	}
	sort.Strings(remove)
	// Keep the wire encoder's JSON-normalised value contract.
	return normalize(map[string]any{"upsert": upsert, "remove": remove}).(map[string]any), true
}

func votesDelta(previous, next any) (map[string]any, bool) {
	old, oldOK := previous.(map[string]any)
	current, currentOK := next.(map[string]any)
	if !oldOK || !currentOK {
		return nil, false
	}
	before, _ := old["votes"].(map[string]any)
	after, _ := current["votes"].(map[string]any)
	upsert := map[string]any{}
	remove := []any{}
	for key, value := range after {
		if !equal(before[key], value) {
			upsert[key] = value
		}
	}
	for key := range before {
		if _, exists := after[key]; !exists {
			remove = append(remove, key)
		}
	}
	delta := map[string]any{"votes": upsert, "remove": remove}
	if !equal(old["people"], current["people"]) {
		delta["people"] = current["people"]
	}
	return delta, true
}

func reply(w http.ResponseWriter, data any, status int) {
	var b []byte
	b = appendPy(b, data)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Length", strconv.Itoa(len(b)))
	w.WriteHeader(status)
	_, _ = w.Write(b)
}

type viewKey struct{}

// WithView limits the stream served for r's context to the fields visible
// says the viewer may see. A field it refuses is never sent, not even as a
// delta. Without a view every field is sent.
func WithView(ctx context.Context, visible func(field string) bool) context.Context {
	return context.WithValue(ctx, viewKey{}, visible)
}

func viewOf(ctx context.Context) func(string) bool {
	visible, _ := ctx.Value(viewKey{}).(func(string) bool)
	if visible == nil {
		return func(string) bool { return true }
	}
	return visible
}

// ServeHTTP streams Server-Sent Events until the client goes away or a
// write fails (15s write deadline per event).
func (e *Events) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	select {
	case e.clients <- struct{}{}:
	default:
		reply(w, map[string]any{"error": "Too many live connections."}, http.StatusServiceUnavailable)
		return
	}
	defer func() { <-e.clients }()
	e.mu.Lock()
	e.viewers[r] = struct{}{}
	e.mu.Unlock()
	defer func() {
		e.mu.Lock()
		delete(e.viewers, r)
		e.mu.Unlock()
	}()
	rc := http.NewResponseController(w)
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache, no-transform")
	h.Set("X-Accel-Buffering", "no")
	h.Set("Connection", "keep-alive")
	w.WriteHeader(http.StatusOK)
	previous, revision := map[string]any{}, -1
	var delivered []string
	ctx := r.Context()
	visible := viewOf(ctx)
	for ctx.Err() == nil {
		next, snapshot, playerAt, order, publishedAt := e.read(ctx, revision, 10*time.Second)
		if ctx.Err() != nil {
			return
		}
		_ = rc.SetWriteDeadline(time.Now().Add(15 * time.Second))
		if publishedAt.IsZero() || revision == -1 {
			publishedAt = time.Now()
		}
		var frame []byte
		if next == revision {
			frame = []byte("event: heartbeat\ndata: {}\n\n")
		} else {
			fields := []pyField{{"version", 1}, {"instance", e.instance}, {"revision", next},
				{"baseRevision", revision}, {"serverTime", float64(time.Now().UnixNano()) / 1e9}}
			var names []string
			for _, k := range order {
				if !visible(k) {
					continue
				}
				v := snapshot[k]
				if old, ok := previous[k]; ok && equal(old, v) || !ok && v == nil {
					continue
				}
				if k == "player" {
					if player, ok := v.(map[string]any); ok {
						aged := deepCopy(player).(map[string]any)
						age, _ := aged["sampleAgeMs"].(float64)
						aged["sampleAgeMs"] = age + max(0, time.Since(playerAt).Seconds())*1000
						v = aged
					}
				}
				wireName := k
				switch k {
				case "votes":
					if delta, ok := votesDelta(previous[k], v); ok {
						wireName, v = "votesDelta", delta
					}
				case "libraryTracks", "libraryCollections":
					id := "key"
					if k == "libraryCollections" {
						id = "id"
					}
					if delta, ok := entityChanges(previous[k], v, id); ok {
						wireName, v = k+"Delta", delta
					}
				}
				fields = append(fields, pyField{wireName, v})
				names = append(names, wireName)
			}
			frame = append([]byte("event: state\ndata: "), appendPyFields(nil, fields)...)
			frame = append(frame, "\n\n"...)
			log.Debug("frontend_delivery", "revision", next, "fields", names, "bytes", len(frame))
			previous, revision, delivered = snapshot, next, names
		}
		if _, err := w.Write(frame); err != nil {
			return
		}
		if err := rc.Flush(); err != nil {
			return
		}
		if e.Delivered != nil && delivered != nil {
			e.Delivered(r, next, delivered, len(frame), time.Since(publishedAt))
			delivered = nil
		}
	}
}
