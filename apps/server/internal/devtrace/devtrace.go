// Package devtrace records what the server is doing for the developer tools:
// every request in, every call out (Volumio's socket and REST API, the genre
// sources, artwork, sign-in), playback state changes, search slots and the
// matcher. It keeps a bounded ring of recent events and fans new ones out to
// the developer consoles that are open; nothing is written to disk.
//
// Events never carry secrets: outgoing calls record the host and path only,
// never the query string or headers.
package devtrace

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"sort"
	"sync"
	"time"
)

// Kinds, matching the developer console's colours.
const (
	KindSearch   = "search"
	KindPlayback = "playback"
	KindVolumio  = "volumio"
	KindExternal = "external"
	KindData     = "data"
	KindError    = "error"
)

// Event is one thing that happened. From and To name parts of the system as
// the console's map draws them (browsers, api, live, db, engine, search,
// matcher, tagger, sync, profiles, features, volumio, discogs, listenbrainz,
// lastfm, merge, tidal, reccobeats, art, google).
type Event struct {
	ID     int64    `json:"id"`
	At     float64  `json:"at"` // unix seconds
	Kind   string   `json:"kind"`
	From   string   `json:"from"`
	To     string   `json:"to"`
	Label  string   `json:"label"`
	Trace  string   `json:"trace,omitempty"`
	Person string   `json:"person,omitempty"`
	Ms     *float64 `json:"ms,omitempty"`
	// Span ties the start of a request or call (phase "start", sent to open
	// consoles only) to its end (phase "end").
	Span   int64          `json:"span,omitempty"`
	Phase  string         `json:"phase,omitempty"`
	Detail map[string]any `json:"detail,omitempty"`
}

// Transition is one change of playback mode or phase.
type Transition struct {
	At     float64 `json:"at"`
	From   string  `json:"from"`
	To     string  `json:"to"`
	Reason string  `json:"reason,omitempty"`
}

// Search is one person's (or the matcher's) search, for the search table.
type Search struct {
	At      float64  `json:"at"`
	Who     string   `json:"who"`
	Term    string   `json:"term"`
	Sources []string `json:"sources"`
	Waited  float64  `json:"waitedMs"`
	Ms      float64  `json:"ms"`
	Results int      `json:"results"`
	Outcome string   `json:"outcome"` // done, busy, cancelled, failed, yielded
}

type sample struct {
	at     time.Time
	ms     float64
	failed bool
	node   string
}

const (
	ringSize        = 1000
	sampleWindow    = 5 * time.Minute
	transitionLimit = 60
	searchLimit     = 40
)

// Tracer is the process's record. The zero value is not usable; use New.
type Tracer struct {
	mu          sync.Mutex
	next        int64
	ring        []Event
	subs        map[chan Event]struct{}
	in, out     []sample
	transitions []Transition
	searches    []Search
	holders     []string // search slot holders, in the order they took them
	scopes      []scope
	scopeID     int64
	published   [64]published
	browsers    map[string]browser
	now         func() time.Time
}

// New returns an empty tracer.
func New() *Tracer {
	return &Tracer{subs: map[chan Event]struct{}{}, browsers: map[string]browser{}, now: time.Now}
}

// Default is the process-wide tracer the server and its clients report to.
var Default = New()

func seconds(t time.Time) float64 { return float64(t.UnixMilli()) / 1000 }

// Emit records an event and sends it to every open console. A console that
// can't keep up misses events rather than slowing the server down.
func (t *Tracer) Emit(e Event) {
	t.mu.Lock()
	t.next++
	e.ID = t.next
	if e.At == 0 {
		e.At = seconds(t.now())
	}
	t.fillLocked(&e)
	if len(t.ring) >= ringSize {
		copy(t.ring, t.ring[1:])
		t.ring = t.ring[:ringSize-1]
	}
	t.ring = append(t.ring, e)
	for ch := range t.subs {
		select {
		case ch <- e:
		default:
		}
	}
	t.mu.Unlock()
}

// Recent returns up to limit of the newest events, oldest first.
func (t *Tracer) Recent(limit int) []Event {
	t.mu.Lock()
	defer t.mu.Unlock()
	start := max(0, len(t.ring)-limit)
	return append([]Event(nil), t.ring[start:]...)
}

// Subscribe returns a channel of new events and a function that closes it.
func (t *Tracer) Subscribe() (<-chan Event, func()) {
	ch := make(chan Event, 256)
	t.mu.Lock()
	t.subs[ch] = struct{}{}
	t.mu.Unlock()
	var once sync.Once
	return ch, func() {
		once.Do(func() {
			t.mu.Lock()
			delete(t.subs, ch)
			t.mu.Unlock()
		})
	}
}

// Watchers is how many consoles are open.
func (t *Tracer) Watchers() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.subs)
}

func (t *Tracer) trimLocked(list []sample) []sample {
	cut := t.now().Add(-sampleWindow)
	i := 0
	for i < len(list) && list[i].at.Before(cut) {
		i++
	}
	return list[i:]
}

// Request records a finished request into the server, for the traffic figures.
func (t *Tracer) Request(d time.Duration, failed bool) {
	t.mu.Lock()
	t.in = append(t.trimLocked(t.in), sample{at: t.now(), ms: ms(d), failed: failed})
	t.mu.Unlock()
}

// Call records a finished call out to node, for the traffic figures.
func (t *Tracer) Call(node string, d time.Duration, failed bool) {
	t.mu.Lock()
	t.out = append(t.trimLocked(t.out), sample{at: t.now(), ms: ms(d), failed: failed, node: node})
	t.mu.Unlock()
}

// Transition records a playback state change and emits it.
func (t *Tracer) Transition(from, to, reason string) {
	t.mu.Lock()
	t.transitions = append(t.transitions, Transition{At: seconds(t.now()), From: from, To: to, Reason: reason})
	if len(t.transitions) > transitionLimit {
		t.transitions = t.transitions[len(t.transitions)-transitionLimit:]
	}
	t.mu.Unlock()
	label := from + " → " + to
	if reason != "" {
		label += ", " + reason
	}
	t.Emit(Event{Kind: KindPlayback, From: "engine", To: "engine", Label: label, Detail: map[string]any{"from": from, "to": to}})
}

// Transitions returns the recent playback state changes, oldest first.
func (t *Tracer) Transitions() []Transition {
	t.mu.Lock()
	defer t.mu.Unlock()
	return append([]Transition(nil), t.transitions...)
}

// Searched records a finished search.
func (t *Tracer) Searched(s Search) {
	t.mu.Lock()
	t.searches = append(t.searches, s)
	if len(t.searches) > searchLimit {
		t.searches = t.searches[len(t.searches)-searchLimit:]
	}
	t.mu.Unlock()
}

// Searches returns recent searches, newest first.
func (t *Tracer) Searches() []Search {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := make([]Search, len(t.searches))
	for i, s := range t.searches {
		out[len(out)-1-i] = s
	}
	return out
}

// Hold notes who holds a search slot until the returned release is called.
func (t *Tracer) Hold(who string) func() {
	t.mu.Lock()
	t.holders = append(t.holders, who)
	t.mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			t.mu.Lock()
			for i, h := range t.holders {
				if h == who {
					t.holders = append(t.holders[:i], t.holders[i+1:]...)
					break
				}
			}
			t.mu.Unlock()
		})
	}
}

// Holders returns who holds the search slots.
func (t *Tracer) Holders() []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return append([]string{}, t.holders...)
}

// Traffic summarises the last few minutes of requests and calls.
type Traffic struct {
	InPerSec      float64            `json:"inPerSec"`
	InP50         float64            `json:"inP50"`
	InP95         float64            `json:"inP95"`
	OutPerSec     float64            `json:"outPerSec"`
	VolumioMs     float64            `json:"volumioMs"`
	Errors        int                `json:"errors"`
	ErrorsBy      map[string]int     `json:"errorsBy"`
	PerMinute     map[string]int     `json:"perMinute"`
	InHistory     []float64          `json:"inHistory"`
	OutHistory    []float64          `json:"outHistory"`
	VolumioRecent []float64          `json:"volumioHistory"`
	NodeMs        map[string]float64 `json:"nodeMs"`
}

func percentile(sorted []float64, p float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	return sorted[min(len(sorted)-1, int(float64(len(sorted))*p))]
}

// history buckets counts per 5 seconds over the last 2 minutes, as a rate.
func history(list []sample, now time.Time) []float64 {
	const buckets, width = 24, 5 * time.Second
	out := make([]float64, buckets)
	for _, s := range list {
		age := now.Sub(s.at)
		if age < 0 || age >= buckets*width {
			continue
		}
		out[buckets-1-int(age/width)] += 1 / width.Seconds()
	}
	return out
}

// Traffic returns the current traffic figures.
func (t *Tracer) Traffic() Traffic {
	t.mu.Lock()
	t.in, t.out = t.trimLocked(t.in), t.trimLocked(t.out)
	in, out := append([]sample(nil), t.in...), append([]sample(nil), t.out...)
	now := t.now()
	t.mu.Unlock()

	tr := Traffic{ErrorsBy: map[string]int{}, PerMinute: map[string]int{}, NodeMs: map[string]float64{}}
	var lastMinute []float64
	for _, s := range in {
		age := now.Sub(s.at)
		if age < 10*time.Second {
			tr.InPerSec += 0.1
		}
		if age < time.Minute {
			lastMinute = append(lastMinute, s.ms)
			tr.PerMinute["api"]++
		}
		if s.failed {
			tr.Errors++
			tr.ErrorsBy["api"]++
		}
	}
	sort.Float64s(lastMinute)
	tr.InP50, tr.InP95 = percentile(lastMinute, 0.5), percentile(lastMinute, 0.95)
	nodeTimes := map[string][]float64{}
	for _, s := range out {
		age := now.Sub(s.at)
		if age < 10*time.Second {
			tr.OutPerSec += 0.1
		}
		if age < time.Minute {
			tr.PerMinute[s.node]++
			nodeTimes[s.node] = append(nodeTimes[s.node], s.ms)
		}
		if s.failed {
			tr.Errors++
			if s.node == "volumio" {
				tr.ErrorsBy["volumio"]++
			} else {
				tr.ErrorsBy["services"]++
			}
		}
		if s.node == "volumio" && age < 2*time.Minute {
			tr.VolumioRecent = append(tr.VolumioRecent, s.ms)
		}
	}
	for node, times := range nodeTimes {
		sort.Float64s(times)
		tr.NodeMs[node] = percentile(times, 0.5)
	}
	tr.VolumioMs = tr.NodeMs["volumio"]
	if n := len(tr.VolumioRecent); n > 40 {
		tr.VolumioRecent = tr.VolumioRecent[n-40:]
	}
	tr.InHistory, tr.OutHistory = history(in, now), history(out, now)
	return tr
}

func ms(d time.Duration) float64 { return float64(d.Microseconds()) / 1000 }

// Ms returns a duration as milliseconds for an event.
func Ms(d time.Duration) *float64 {
	v := ms(d)
	return &v
}

type ctxKey struct{}

// Origin is who caused a piece of work: the request's trace id and person.
type Origin struct {
	Trace  string
	Person string
	From   string // the part of the system doing the work (search, matcher, tagger…)
}

// With returns ctx carrying origin.
func With(ctx context.Context, origin Origin) context.Context {
	return context.WithValue(ctx, ctxKey{}, origin)
}

// From returns the origin ctx carries, if any.
func From(ctx context.Context) Origin {
	if ctx == nil {
		return Origin{}
	}
	origin, _ := ctx.Value(ctxKey{}).(Origin)
	return origin
}

// NewTrace returns a short random id tying one request's events together.
func NewTrace() string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}
