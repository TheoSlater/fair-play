package devtrace

import (
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"
)

var (
	hostsMu sync.RWMutex
	hosts   = map[string]string{} // exact host → node, set at start (Volumio's address)
)

// SetHost names the node a host belongs to (Volumio's LAN address, say).
func SetHost(host, node string) {
	hostsMu.Lock()
	hosts[strings.ToLower(host)] = node
	hostsMu.Unlock()
}

// Node names the part of the system a host belongs to, and who calls it.
func Node(host string) (to, from string) {
	host = strings.ToLower(host)
	hostsMu.RLock()
	node, ok := hosts[host]
	hostsMu.RUnlock()
	if ok {
		return node, "engine"
	}
	switch {
	case strings.HasSuffix(host, "discogs.com"):
		return "discogs", "tagger"
	case strings.HasSuffix(host, "listenbrainz.org"), strings.HasSuffix(host, "musicbrainz.org"):
		return "listenbrainz", "tagger"
	case strings.HasSuffix(host, "tidal.com"):
		return "tidal", "profiles"
	case strings.HasSuffix(host, "reccobeats.com"):
		return "reccobeats", "features"
	case strings.HasSuffix(host, "last.fm"), strings.HasSuffix(host, "audioscrobbler.com"):
		return "lastfm", "tagger"
	case strings.Contains(host, "mergeconflict"), strings.Contains(host, "merge-conflict"):
		return "merge", "sync"
	case strings.HasSuffix(host, "googleapis.com"), strings.HasSuffix(host, "google.com"):
		return "google", "api"
	}
	return "art", "api"
}

// Transport wraps base so every call out is recorded with its host, path,
// status and time. Query strings and headers are never recorded.
func Transport(base http.RoundTripper) http.RoundTripper {
	if base == nil {
		base = http.DefaultTransport
	}
	if _, ok := base.(*transport); ok {
		return base
	}
	return &transport{base: base}
}

type transport struct{ base http.RoundTripper }

func (t *transport) RoundTrip(r *http.Request) (*http.Response, error) {
	if strings.HasPrefix(r.URL.Path, "/socket.io/") {
		return t.base.RoundTrip(r) // Volumio's socket reports its own events.
	}
	to, from := Node(r.URL.Hostname())
	origin := From(r.Context())
	if origin.From != "" {
		from = origin.From
	}
	status, kind := 0, KindExternal
	if to == "volumio" {
		kind = KindVolumio
	}
	label := fmt.Sprintf("%s %s%s", r.Method, r.URL.Host, shortPath(r.URL.Path))
	span := Default.Begin(Event{Kind: kind, From: from, To: to, Label: label, Trace: origin.Trace, Person: origin.Person})
	start := time.Now()
	resp, err := t.base.RoundTrip(r)
	elapsed := time.Since(start)
	if err != nil {
		kind, label = KindError, label+" failed"
	} else {
		status = resp.StatusCode
		label = fmt.Sprintf("%d %s", status, label)
		if status >= 500 || status == 429 {
			kind = KindError
		}
	}
	failed := kind == KindError
	Default.Call(to, elapsed, failed)
	detail := map[string]any{"method": r.Method, "host": r.URL.Host, "path": r.URL.Path}
	if status > 0 {
		detail["status"] = status
	}
	if err != nil {
		detail["error"] = err.Error()
	}
	Default.Emit(Event{Kind: kind, From: from, To: to, Label: label, Trace: origin.Trace, Person: origin.Person, Ms: Ms(elapsed), Span: span, Phase: "end", Detail: detail})
	return resp, err
}

func shortPath(path string) string {
	if len(path) > 48 {
		return path[:47] + "…"
	}
	return path
}
