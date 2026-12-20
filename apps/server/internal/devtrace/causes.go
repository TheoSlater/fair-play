package devtrace

import (
	"net"
	"net/http"
	"strings"
	"time"
)

// Causes: what started a piece of work, so the console can group everything
// it led to. A request carries its trace in its context; work that has no
// context (the engine saving and publishing, Volumio's socket) takes the
// trace of the one cause running at the time. When two causes overlap the
// trace is left empty rather than guessed.

// ambientNodes are the parts that report without a context.
var ambientNodes = map[string]bool{"engine": true, "live": true}

type scope struct {
	id     int64
	origin Origin
}

// Enter marks origin as running until the returned leave is called.
func (t *Tracer) Enter(origin Origin) func() {
	if origin.Trace == "" {
		return func() {}
	}
	t.mu.Lock()
	t.scopeID++
	id := t.scopeID
	t.scopes = append(t.scopes, scope{id: id, origin: origin})
	t.mu.Unlock()
	return func() {
		t.mu.Lock()
		for i, s := range t.scopes {
			if s.id == id {
				t.scopes = append(t.scopes[:i], t.scopes[i+1:]...)
				break
			}
		}
		t.mu.Unlock()
	}
}

// Ambient is the one cause running now, or nothing when none or several are.
func (t *Tracer) Ambient() Origin {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.ambientLocked()
}

func (t *Tracer) ambientLocked() Origin {
	var found Origin
	for _, s := range t.scopes {
		if found.Trace != "" && found.Trace != s.origin.Trace {
			return Origin{}
		}
		if found.Trace == "" || found.Person == "" {
			found = s.origin
		}
	}
	return found
}

// Begin sends the start of a request or call to open consoles and returns
// its span; the finished event carries the same span with phase "end". A
// start is not kept in the ring: the end replaces it.
func (t *Tracer) Begin(e Event) int64 {
	t.mu.Lock()
	t.next++
	e.ID, e.Span, e.Phase = t.next, t.next, "start"
	if e.At == 0 {
		e.At = seconds(t.now())
	}
	t.fillLocked(&e)
	for ch := range t.subs {
		select {
		case ch <- e:
		default:
		}
	}
	t.mu.Unlock()
	return e.Span
}

func (t *Tracer) fillLocked(e *Event) {
	if e.Trace != "" || !ambientNodes[e.From] {
		return
	}
	if a := t.ambientLocked(); a.Trace != "" {
		e.Trace = a.Trace
		if e.Person == "" {
			e.Person = a.Person
		}
	}
}

// Published notes which trace caused a live-stream revision, so each
// browser's copy of it joins the same group.
func (t *Tracer) Published(revision int, trace string) {
	if trace == "" {
		return
	}
	t.mu.Lock()
	t.published[revision%len(t.published)] = published{revision, trace}
	t.mu.Unlock()
}

// PublishedTrace is the trace that caused revision, if still known.
func (t *Tracer) PublishedTrace(revision int) string {
	t.mu.Lock()
	defer t.mu.Unlock()
	p := t.published[revision%len(t.published)]
	if p.revision != revision {
		return ""
	}
	return p.trace
}

type published struct {
	revision int
	trace    string
}

type browser struct {
	name string
	seen time.Time
}

// BrowserKey identifies a browser by address and user agent. The live
// stream and artwork are fetched without credentials; this lets the console
// name them after the person whose signed-in requests come from the same
// browser. It is a label only and grants nothing.
func BrowserKey(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	return host + " " + r.UserAgent()
}

// SeeBrowser remembers who uses the browser with key.
func (t *Tracer) SeeBrowser(key, name string) {
	if name == "" {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	now := t.now()
	t.browsers[key] = browser{name, now}
	if len(t.browsers) > 200 {
		for k, b := range t.browsers {
			if now.Sub(b.seen) > 24*time.Hour {
				delete(t.browsers, k)
			}
		}
	}
}

// BrowserName is who last used the browser with key, or "".
func (t *Tracer) BrowserName(key string) string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.browsers[key].name
}

// Summary shortens a published value for the console: text and numbers as
// they are, lists as their length, objects two levels deep.
func Summary(v any) any { return summary(v, 2) }

func summary(v any, depth int) any {
	switch x := v.(type) {
	case nil, bool, float64, float32, int, int64:
		return x
	case string:
		if len(x) > 80 {
			return strings.TrimSpace(x[:79]) + "…"
		}
		return x
	case []any:
		return map[string]any{"count": len(x)}
	case map[string]any:
		if depth == 0 {
			return map[string]any{"fields": len(x)}
		}
		out := make(map[string]any, len(x))
		n := 0
		for k, value := range x {
			if n == 16 {
				break
			}
			out[k] = summary(value, depth-1)
			n++
		}
		return out
	}
	return nil
}
