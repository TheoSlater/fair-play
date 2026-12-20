package mergeconflict

// Offline source-boundary tests: a fake RoundTripper stands in for Merge
// Conflict, so nothing here reaches the network or streams real audio.

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

func record(changes map[string]any) map[string]any {
	data := map[string]any{"id": strings.Repeat("a", 15), "collectionId": Collection, "published": true, "audio": "session_a.mp3",
		"title": "Session <b>one</b>", "kind": "session", "recordedAt": "2026-11-10 12:00:00.000Z",
		"durationSeconds": 1200, "note": "A session", "tags": nil, "waveformPeaks": nil}
	for k, v := range changes {
		data[k] = v
	}
	return data
}

func page(items []any, number, pages int) map[string]any {
	if items == nil {
		items = []any{}
	}
	return map[string]any{"page": number, "perPage": 100, "totalPages": pages, "items": items}
}

type fake struct {
	mu       sync.Mutex
	requests []*http.Request
	respond  func(*http.Request) (*http.Response, error)
}

func (f *fake) RoundTrip(r *http.Request) (*http.Response, error) {
	f.mu.Lock()
	f.requests = append(f.requests, r)
	f.mu.Unlock()
	resp, err := f.respond(r)
	if resp != nil {
		resp.Request = r
	}
	return resp, err
}

func (f *fake) gets() []*http.Request {
	var out []*http.Request
	for _, r := range f.requests {
		if r.Method == http.MethodGet {
			out = append(out, r)
		}
	}
	return out
}

func body(status int, raw string, header http.Header) *http.Response {
	if header == nil {
		header = http.Header{}
	}
	return &http.Response{StatusCode: status, Header: header, Body: io.NopCloser(strings.NewReader(raw))}
}

func jsonBody(v any) *http.Response {
	raw, _ := json.Marshal(v)
	return body(200, string(raw), nil)
}

// serve answers each GET with the next value (the last repeats); HEAD gets a
// valid audio answer.
func serve(values ...any) func(*http.Request) (*http.Response, error) {
	var mu sync.Mutex
	i := 0
	return func(r *http.Request) (*http.Response, error) {
		if r.Method == http.MethodHead {
			return body(200, "", http.Header{"Content-Length": {"1"}, "Content-Type": {"audio/mpeg"}}), nil
		}
		mu.Lock()
		v := values[min(i, len(values)-1)]
		i++
		mu.Unlock()
		if err, ok := v.(error); ok {
			return nil, err
		}
		if resp, ok := v.(*http.Response); ok {
			return resp, nil
		}
		return jsonBody(v), nil
	}
}

func source(respond func(*http.Request) (*http.Response, error)) (*Catalogue, *fake) {
	f := &fake{respond: respond}
	client := NewHTTPClient()
	client.Transport = f
	return NewCatalogue(Config{Origin: testOrigin, LongSeconds: DefaultLongSeconds}, client), f
}

func isSourceError(err error) bool {
	var se *SourceError
	return errors.As(err, &se)
}

func TestSource_test_catalogue_is_concise_published_and_newest_first(t *testing.T) {
	c, _ := source(serve(page([]any{record(nil), record(map[string]any{"id": strings.Repeat("b", 15), "recordedAt": "2026-11-11 12:00:00Z"}),
		record(map[string]any{"published": false})}, 1, 1)))
	result, err := c.Catalogue()
	if err != nil {
		t.Fatal(err)
	}
	if result.Recordings[0]["id"] != strings.Repeat("b", 15) || result.Rejected != 1 {
		t.Error(result.Recordings[0]["id"], result.Rejected)
	}
	for _, key := range []string{"waveformPeaks", "_audio", "streamUri"} {
		if _, ok := result.Recordings[0][key]; ok {
			t.Error("leaked", key)
		}
	}
	second := result.Recordings[1]
	if second["title"] != "Session one" || len(second["tags"].([]any)) != 0 || second["art"] != "" {
		t.Error(second)
	}
	raw, _ := json.Marshal(result)
	if strings.Contains(string(raw), "api/files") || strings.Contains(string(raw), "waveformPeaks") {
		t.Error(string(raw))
	}
}

func TestSource_test_real_pagination_does_not_assume_requested_page_size(t *testing.T) {
	c, f := source(serve(page([]any{record(nil)}, 1, 2), page([]any{record(map[string]any{"id": strings.Repeat("b", 15)})}, 2, 2)))
	result, err := c.Catalogue()
	if err != nil || len(result.Recordings) != 2 {
		t.Fatal(result, err)
	}
	if got := f.requests[1].URL.Query().Get("page"); got != "2" {
		t.Error(got)
	}
	first := f.requests[0].URL.Query()
	if first.Get("filter") != "published = true" || strings.Contains(first.Get("fields"), "waveformPeaks") {
		t.Error(first)
	}
	if f.requests[0].Header.Get("Accept") != "application/json" || f.requests[0].URL.Host != "merge-conflict.example.test" {
		t.Error(f.requests[0].Header, f.requests[0].URL)
	}
}

func TestSource_test_empty_and_invalid_pagination(t *testing.T) {
	c, _ := source(serve(page(nil, 1, 0)))
	if result, err := c.Catalogue(); err != nil || len(result.Recordings) != 0 || result.Recordings == nil {
		t.Error(result, err)
	}
	for _, b := range []any{page(nil, 1, 51), page([]any{record(nil)}, 2, 1), map[string]any{"page": 1, "totalPages": true, "items": []any{}},
		map[string]any{"page": 1, "totalPages": 1.0, "items": []any{}}} {
		if b, ok := b.(map[string]any); ok && b["totalPages"] == 1.0 {
			c, _ := source(serve(body(200, `{"page":1,"totalPages":1.0,"items":[]}`, nil))) // type(1.0) is not int
			if _, err := c.Catalogue(); !isSourceError(err) {
				t.Error("float totalPages accepted", err)
			}
			continue
		}
		c, _ := source(serve(b))
		if _, err := c.Catalogue(); !isSourceError(err) {
			t.Error(b, err)
		}
	}
}

func TestSource_test_repeated_and_truncated_pages_fail_instead_of_silent_truncation(t *testing.T) {
	for _, bodies := range [][]any{{page([]any{record(nil)}, 1, 2), page([]any{record(nil)}, 2, 2)}, {page(nil, 1, 2)}} {
		c, _ := source(serve(bodies...))
		if _, err := c.Catalogue(); !isSourceError(err) {
			t.Error(bodies, err)
		}
	}
}

func TestSource_test_strict_fields_and_untrusted_filenames(t *testing.T) {
	for _, fields := range []map[string]any{{"title": nil}, {"title": "<b></b>"}, {"id": "../x"}, {"durationSeconds": true}, {"durationSeconds": math.NaN()},
		{"recordedAt": "yesterday"}, {"kind": "Not a kind!"}, {"tags": []any{42}}, {"note": false}, {"collectionId": "other"}, {"published": false}} {
		if _, err := Normalise(record(fields)); !errors.Is(err, errInvalid) {
			t.Error(fields, err)
		}
	}
	for _, name := range []string{"../secret.mp3", "http://evil.test/a.mp3", "a%2fsecret.mp3", `a\b.wav`, "x.mp3?token=secret", "x.exe", "x..wav"} {
		item, err := Normalise(record(map[string]any{"audio": name}))
		if err != nil {
			t.Fatal(name, err)
		}
		if item.Available {
			t.Error(name, "available")
		}
		if _, err := AudioURL(testOrigin, item); !isSourceError(err) {
			t.Error(name, err)
		}
	}
}

func TestSource_test_mp3_wav_and_discovered_flac_m4a_formats(t *testing.T) {
	for _, ext := range []string{"mp3", "wav", "flac", "m4a"} {
		item, err := Normalise(record(map[string]any{"audio": "session.2_" + ext + "." + ext, "tags": []any{"one", "two"}, "kind": "cut"}))
		if err != nil || !item.Available || item.Kind != "Cut" {
			t.Fatal(ext, item, err)
		}
		got, _ := AudioURL(testOrigin, item)
		if want := testOrigin + "/api/files/" + Collection + "/" + strings.Repeat("a", 15) + "/session.2_" + ext + "." + ext; got != want {
			t.Error(got, want)
		}
	}
}

func TestSource_test_network_timeout_json_and_response_size_are_bounded(t *testing.T) {
	for _, raw := range []string{"{oops", "[]", strings.Repeat("x", MaxBytes+1)} {
		c, _ := source(serve(body(200, raw, nil)))
		if _, err := c.fetchJSON("/api/x"); !isSourceError(err) {
			t.Error(raw[:min(10, len(raw))], err)
		}
	}
	c, _ := source(serve(context.DeadlineExceeded))
	if _, err := c.fetchJSON("/api/x"); !isSourceError(err) {
		t.Error(err)
	}
	var deadline time.Duration
	c, f := source(func(r *http.Request) (*http.Response, error) {
		d, ok := r.Context().Deadline()
		if ok {
			deadline = time.Until(d)
		}
		return body(200, "{}", nil), nil
	})
	if _, err := c.fetchJSON("/api/x", [2]string{"filter", "published = true"}); err != nil {
		t.Fatal(err)
	}
	if deadline <= Timeout-time.Second || deadline > Timeout {
		t.Error("timeout", deadline)
	}
	if q, _ := url.ParseQuery(f.requests[0].URL.RawQuery); q.Get("filter") != "published = true" {
		t.Error(q)
	}
}

func TestSource_test_redirects_are_not_followed(t *testing.T) {
	c, f := source(func(*http.Request) (*http.Response, error) {
		return body(302, "", http.Header{"Location": {"http://169.254.169.254/"}}), nil
	})
	_, err := c.fetchJSON("/api/x")
	var se *SourceError
	if !errors.As(err, &se) || !strings.Contains(se.Message, "redirected") {
		t.Error(err)
	}
	if len(f.requests) != 1 {
		t.Error("redirect followed", len(f.requests))
	}
}

type clock struct{ now time.Time }

func (c *clock) Now() time.Time { return c.now }

func TestSource_test_cache_cooldown_and_stale_catalogue(t *testing.T) {
	c, f := source(serve(page([]any{record(nil)}, 1, 1)))
	clk := &clock{now: time.Unix(1000, 0)}
	c.Now = clk.Now
	_, _ = c.Catalogue()
	_, _ = c.Catalogue()
	if len(f.requests) != 1 {
		t.Error("fetches", len(f.requests))
	}
	clk.now = clk.now.Add(TTL + time.Second)
	f.respond = serve(&SourceError{Message: "offline", Status: 502, Code: "merge_conflict_unavailable"})
	before := len(f.requests)
	for range 2 {
		result, err := c.Catalogue()
		if err != nil || !result.Stale || len(result.Recordings) != 1 {
			t.Error(result, err)
		}
	}
	if len(f.requests)-before != 1 {
		t.Error("fetches during cooldown", len(f.requests)-before)
	}
}

func TestSource_test_playback_revalidates_publication_and_uses_head_only(t *testing.T) {
	uri := "merge-conflict://sessions/" + strings.Repeat("a", 15)
	c, f := source(serve(record(nil)))
	for range 2 {
		if _, err := c.Resolve(uri, false); err != nil {
			t.Fatal(err)
		}
	}
	ready, err := c.Prepare(uri)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.gets()) != 2 {
		t.Error("GETs", len(f.gets()))
	}
	last := f.requests[len(f.requests)-1]
	if last.Method != http.MethodHead || last.Header.Get("Range") != "bytes=0-0" {
		t.Error(last.Method, last.Header)
	}
	if !strings.HasPrefix(ready["streamUri"].(string), testOrigin+"/api/files/") {
		t.Error(ready["streamUri"])
	}
	for _, failure := range []map[string]any{record(map[string]any{"published": false}), record(map[string]any{"audio": ""})} {
		f.respond = serve(failure)
		if _, err := c.Prepare(uri); !isSourceError(err) {
			t.Error(failure, err)
		}
	}
	// Python patched _json itself to raise a raw HTTPError; through the real
	// fetch path a 404 becomes the "no longer published" SourceError.
	f.respond = serve(body(404, "", nil))
	var se *SourceError
	if _, err := c.Prepare(uri); !errors.As(err, &se) || se.Code != "recording_unavailable" || se.Status != 400 {
		t.Error(err)
	}
}

func TestPrepareRejectsBadAudioHeadersAndRedirects(t *testing.T) {
	uri := "merge-conflict://sessions/" + strings.Repeat("a", 15)
	for _, head := range []*http.Response{
		body(200, "", http.Header{"Content-Length": {"0"}, "Content-Type": {"audio/mpeg"}}),
		body(200, "", http.Header{"Content-Type": {"text/html"}}),
		body(204, "", http.Header{"Content-Type": {"audio/mpeg"}}),
		body(403, "", nil),
		body(302, "", http.Header{"Location": {"http://169.254.169.254/"}}),
	} {
		c, _ := source(func(r *http.Request) (*http.Response, error) {
			if r.Method == http.MethodHead {
				return head, nil
			}
			return jsonBody(record(nil)), nil
		})
		if _, err := c.Prepare(uri); !isSourceError(err) {
			t.Error(head.StatusCode, head.Header, err)
		}
	}
}

func TestResolveShareAndRecordingID(t *testing.T) {
	c, f := source(serve(map[string]any{"items": []any{record(map[string]any{"slug": "my-session"})}}))
	got, err := c.ResolveShare("my-session")
	if err != nil || got["id"] != strings.Repeat("a", 15) {
		t.Fatal(got, err)
	}
	if q := f.requests[0].URL.Query(); q.Get("filter") != `published = true && slug = "my-session"` || q.Get("perPage") != "2" {
		t.Error(q)
	}
	var se *SourceError
	if _, err := c.ResolveShare(`x" || true`); !errors.As(err, &se) || se.Status != 400 {
		t.Error(err)
	}
	f.respond = serve(map[string]any{"items": []any{record(map[string]any{"slug": "other"})}})
	if _, err := c.ResolveShare("my-session"); !errors.As(err, &se) || se.Status != 404 {
		t.Error(err)
	}
	for _, uri := range []any{"https://evil.test/audio.mp3", "merge-conflict://sessions/../a", "merge-conflict://sessions/" + strings.Repeat("a", 15) + "?x=1", nil} {
		if _, err := RecordingID(uri); !errors.As(err, &se) || se.Code != "bad_recording" {
			t.Error(uri, err)
		}
	}
}

func TestConfigFromEnv(t *testing.T) {
	env := func(values map[string]string) func(string) string { return func(k string) string { return values[k] } }
	cfg, err := ConfigFromEnv(env(nil))
	if err != nil || cfg.Origin != "" || cfg.LongSeconds != 900 {
		t.Error(cfg, err)
	}
	cfg, _ = ConfigFromEnv(env(map[string]string{"MERGE_CONFLICT_ORIGIN": "https://example.test/", "MERGE_CONFLICT_LONG_SECONDS": "5"}))
	if cfg.Origin != "https://example.test" || cfg.LongSeconds != 60 {
		t.Error(cfg)
	}
	for _, origin := range []string{"http://example.test", "https://example.test:8443", "https://u:p@example.test", "https://example.test/x", "https://example.test?x=1", "https://"} {
		if _, err := ConfigFromEnv(env(map[string]string{"MERGE_CONFLICT_ORIGIN": origin})); err == nil {
			t.Error("accepted", origin)
		}
	}
	if _, err := ConfigFromEnv(env(map[string]string{"MERGE_CONFLICT_LONG_SECONDS": "lots"})); err == nil {
		t.Error("accepted bad long seconds")
	}
}

func TestIsoDates(t *testing.T) {
	for _, ok := range []string{"2026-11-10 12:00:00.000+00:00", "2026-11-10T12:00:00+00:00", "2026-11-10", "20261110T1200", "2026-11-10T12", "2026-W45-2", "2026-11-10 12:00:00.123456789"} {
		if !isoDateTime(ok) {
			t.Error("rejected", ok)
		}
	}
	for _, bad := range []string{"yesterday", "2026-13-01", "2026-02-30", "2026-11-10 25:00", "2026-11-10T12:00:00+0", ""} {
		if isoDateTime(bad) {
			t.Error("accepted", bad)
		}
	}
}

const testOrigin = "https://merge-conflict.example.test"
