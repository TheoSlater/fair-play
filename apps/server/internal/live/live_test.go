package live

import (
	"bufio"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestBroadcast_coalesces_latest_snapshot_and_ignores_unchanged_values(t *testing.T) {
	events := New()
	for i := 0; i < 1000; i++ {
		events.Update(map[string]any{"queue": map[string]any{"n": i}})
	}
	revision, snapshot, _ := events.Read(-1, 0)
	events.Update(map[string]any{"queue": map[string]any{"n": 999}})
	if events.Revision() != revision {
		t.Fatalf("unchanged update bumped revision")
	}
	if !reflect.DeepEqual(snapshot, map[string]any{"queue": map[string]any{"n": 999.0}}) {
		t.Fatalf("snapshot = %v", snapshot)
	}
	if events.Instance() == New().Instance() {
		t.Fatal("instance ids collide")
	}
}

// brokenWriter accepts the headers and first event, then fails on flush
// (Python's BrokenPipeError from wfile.flush).
type brokenWriter struct {
	header http.Header
	status int
	body   strings.Builder
}

func (w *brokenWriter) Header() http.Header         { return w.header }
func (w *brokenWriter) WriteHeader(status int)      { w.status = status }
func (w *brokenWriter) Write(b []byte) (int, error) { return w.body.Write(b) }
func (w *brokenWriter) FlushError() error           { return errors.New("broken pipe") }

func TestBroadcast_sse_initial_snapshot_order_and_cancellation(t *testing.T) {
	events := New()
	events.Update(map[string]any{"queue": map[string]any{"queue": []any{}}, "connection": map[string]any{"connected": true}})
	w := &brokenWriter{header: http.Header{}}
	done := make(chan struct{})
	go func() {
		events.ServeHTTP(w, httptest.NewRequest("GET", "/api/events", nil))
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("stream did not stop on a broken pipe")
	}
	body := w.body.String()
	if !strings.Contains(body, "event: state") {
		t.Fatalf("body = %q", body)
	}
	var value map[string]any
	if err := json.Unmarshal([]byte(strings.SplitN(strings.SplitN(body, "data: ", 2)[1], "\n", 2)[0]), &value); err != nil {
		t.Fatal(err)
	}
	if value["version"] != 1.0 || value["instance"] != events.Instance() {
		t.Fatalf("value = %v", value)
	}
	if _, ok := value["queue"]; !ok {
		t.Fatalf("no queue in %v", value)
	}
	if w.header.Get("Content-Type") != "text/event-stream" || w.header.Get("Cache-Control") != "no-cache, no-transform" ||
		w.header.Get("X-Accel-Buffering") != "no" {
		t.Fatalf("headers = %v", w.header)
	}
	// The slot is released after a failed stream.
	if len(events.clients) != 0 {
		t.Fatal("client slot leaked")
	}
}

func TestBroadcast_client_limit_is_bounded(t *testing.T) {
	events := New()
	for i := 0; i < MaxClients; i++ {
		select {
		case events.clients <- struct{}{}:
		default:
			t.Fatalf("slot %d unavailable", i)
		}
	}
	w := httptest.NewRecorder()
	events.ServeHTTP(w, httptest.NewRequest("GET", "/api/events", nil))
	if w.Code != 503 || w.Body.String() != `{"error": "Too many live connections."}` {
		t.Fatalf("reply = %d %q", w.Code, w.Body.String())
	}
	if w.Header().Get("Content-Type") != "application/json; charset=utf-8" || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("headers = %v", w.Header())
	}
}

func TestBroadcast_stream_sends_only_changed_fields_and_ages_player(t *testing.T) {
	events := New()
	type delivery struct {
		bytes int
		delay time.Duration
	}
	deliveries := make(chan delivery, 2)
	events.Delivered = func(_ *http.Request, _ int, _ []string, bytes int, elapsed time.Duration) {
		deliveries <- delivery{bytes, elapsed}
	}
	events.Update(map[string]any{"queue": []any{}, "player": map[string]any{"status": "play", "sampleAgeMs": 5}})
	server := httptest.NewServer(events)
	defer server.Close()
	resp, err := http.Get(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	reader := bufio.NewReader(resp.Body)
	next := func() (string, map[string]any) {
		t.Helper()
		event, _ := reader.ReadString('\n')
		data, _ := reader.ReadString('\n')
		_, _ = reader.ReadString('\n')
		var value map[string]any
		if err := json.Unmarshal([]byte(strings.TrimPrefix(strings.TrimSpace(data), "data: ")), &value); err != nil {
			t.Fatalf("data %q: %v", data, err)
		}
		return strings.TrimSpace(event), value
	}
	kind, first := next()
	if kind != "event: state" || first["player"].(map[string]any)["sampleAgeMs"].(float64) < 5 {
		t.Fatalf("first = %s %v", kind, first)
	}
	events.Update(map[string]any{"connection": map[string]any{"connected": true}})
	kind, second := next()
	if kind != "event: state" || second["connection"] == nil || second["queue"] != nil || second["player"] != nil {
		t.Fatalf("second = %s %v", kind, second)
	}
	if second["baseRevision"] != first["revision"] {
		t.Fatalf("second frame has incorrect baseline: %v", second)
	}
	<-deliveries
	select {
	case observed := <-deliveries:
		t.Logf("loopback SSE update: %d bytes, %v publication to flush", observed.bytes, observed.delay)
	case <-time.After(time.Second):
		t.Fatal("missing Developer delivery measurement")
	}
	if second["revision"].(float64) != float64(events.Revision()) {
		t.Fatalf("revision = %v", second["revision"])
	}
}

func TestBroadcast_read_waits_for_a_new_revision(t *testing.T) {
	events := New()
	go func() {
		time.Sleep(20 * time.Millisecond)
		events.Update(map[string]any{"x": 1})
	}()
	revision, snapshot, _ := events.Read(0, 2*time.Second)
	if revision != 1 || snapshot["x"] != 1.0 {
		t.Fatalf("read = %d %v", revision, snapshot)
	}
	start := time.Now()
	if revision, _, _ = events.Read(1, 30*time.Millisecond); revision != 1 || time.Since(start) < 25*time.Millisecond {
		t.Fatal("read did not time out")
	}
}

func TestEntityChangesKeepsIndependentMutationsAndMeasuresPayload(t *testing.T) {
	before := make([]any, 600)
	for i := range before {
		before[i] = map[string]any{"key": strconv.Itoa(i), "title": strings.Repeat("Track metadata ", 12)}
	}
	// A slow reader missed an edit, a removal, and an insert. The next
	// authoritative replacement can still express all three changes.
	after := append([]any(nil), before[1:]...)
	after[0] = map[string]any{"key": "1", "title": "edited"}
	after = append(after, map[string]any{"key": "new", "title": "added"})
	delta, ok := entityChanges(before, after, "key")
	if !ok || len(delta["upsert"].([]any)) != 2 || !reflect.DeepEqual(delta["remove"], []any{"0"}) {
		t.Fatalf("changes = %#v", delta)
	}
	full, _ := json.Marshal(after)
	patch, _ := json.Marshal(delta)
	t.Logf("600-track fixture: replacement %d bytes, delta %d bytes", len(full), len(patch))
	if len(patch) >= len(full)/10 {
		t.Fatalf("delta did not materially reduce the payload")
	}
}

func TestBroadcast_view_never_sends_hidden_fields(t *testing.T) {
	events := New()
	events.Update(map[string]any{"queue": map[string]any{"queue": []any{}}, "votes": map[string]any{"votes": map[string]any{}}, "settings": 1})
	w := &brokenWriter{header: http.Header{}}
	r := httptest.NewRequest("GET", "/api/events", nil)
	r = r.WithContext(WithView(r.Context(), func(field string) bool { return field != "votes" }))
	events.ServeHTTP(w, r)
	body := w.body.String()
	if !strings.Contains(body, `"queue"`) || !strings.Contains(body, `"settings"`) {
		t.Fatalf("visible fields missing: %q", body)
	}
	if strings.Contains(body, "votes") {
		t.Fatalf("hidden field sent: %q", body)
	}
}
