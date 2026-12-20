package providererrors

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	errorText = `Could not get TIDAL Stream URL: failed to get stream from provider tidal: got 401: {"status":401,"subStatus":4006,"userMessage":"Session does not have streaming privileges"}`
	reason    = "TIDAL: Session does not have streaming privileges (HTTP 401)"
)

// client mirrors the attempt check VolumioClient.provider_failure applies, so
// the journal's correlation is tested end to end without the real client.
type client struct {
	mu      sync.Mutex
	attempt struct {
		uri, service string
		started      float64
	}
	failure string
	calls   [][2]float64
}

func newClient() *client {
	c := &client{}
	c.attempt.uri, c.attempt.service, c.attempt.started = "tidal://song/2", "tidal", 10
	return c
}

func (c *client) ProviderFailure(uri, service, reason string, started, received float64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls = append(c.calls, [2]float64{started, received})
	if reason == "" || c.attempt.uri != uri || c.attempt.service != service || started < c.attempt.started || received < started {
		return
	}
	c.failure = reason
}

func (c *client) Failure() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.failure
}

func rec(text string, at float64, unit string) map[string]any {
	return map[string]any{"_SYSTEMD_UNIT": unit, "__MONOTONIC_TIMESTAMP": fmt.Sprint(int64(at * 1e6)), "MESSAGE": text}
}

func journal() (*ProviderJournal, *client) {
	c := newClient()
	return NewProviderJournal(c), c
}

func TestCorrelation_test_provider_explanation_and_status_are_preserved_without_transport_noise(t *testing.T) {
	if got := Message(errorText, "TIDAL"); got != reason {
		t.Error(got)
	}
	if got := Message("Failed https://example.test/?token=secret token=secret", "TIDAL"); strings.Contains(got, "secret") {
		t.Error(got)
	}
}

func TestMessageMatchesPython(t *testing.T) {
	raw, err := os.ReadFile("testdata/python_messages.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases [][2]*string
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		want := ""
		if c[1] != nil {
			want = *c[1]
		}
		if got := Message(*c[0], "TIDAL"); got != want {
			t.Errorf("%.60q: got %q want %q", *c[0], got, want)
		}
	}
}

func TestCorrelation_test_exact_queue_uri_and_current_attempt_are_required(t *testing.T) {
	j, c := journal()
	j.Accept(rec(errorText, 11, "volumio.service"))
	if c.Failure() != "" {
		t.Fatal("failed without a queued uri")
	}
	j.Accept(rec("Adding Item to queue: tidal://song/99", 11, "volumio.service"))
	j.Accept(rec(errorText, 12, "volumio.service"))
	if c.Failure() != "" {
		t.Fatal("failed for another uri")
	}
	j.Accept(rec("Adding Item to queue: tidal://song/2", 9, "volumio.service"))
	j.Accept(rec(errorText, 12, "volumio.service"))
	if c.Failure() != "" {
		t.Fatal("failed for a queue entry before this attempt")
	}
	j.Accept(rec("Adding Item to queue: tidal://song/2", 11, "volumio.service"))
	j.Accept(rec(errorText, 12, "volumio.service"))
	if c.Failure() != reason {
		t.Fatal(c.Failure())
	}
}

func TestSpotifyMissingSessionRequiresASpotifyTrackInTheCurrentAttempt(t *testing.T) {
	j, c := journal()
	c.attempt.uri, c.attempt.service = "spotify:track:example", "spop"
	const failure = "error: Aborting Spotify playback: go-librespot has no active session"
	j.Accept(rec("Adding Item to queue: tidal://song/2", 11, "volumio.service"))
	j.Accept(rec(failure, 12, "volumio.service"))
	j.Accept(rec("Adding Item to queue: spotify:track:example", 11, "volumio.service"))
	j.Accept(rec(failure, 52, "volumio.service"))
	if c.Failure() != "" {
		t.Fatal("accepted an unrelated or stale Spotify error")
	}
	j.Accept(rec(failure, 12, "volumio.service"))
	if got := c.Failure(); got != SpotifyNoSession {
		t.Fatalf("Spotify failure = %q", got)
	}
}

func TestCorrelation_test_unrelated_units_logs_toasts_and_invalid_records_cannot_fail_playback(t *testing.T) {
	// The toast half of this Python test exercises VolumioClient._toast and
	// belongs with internal/volumio.
	j, c := journal()
	j.Accept(rec("Adding Item to queue: tidal://song/2", 10.5, "volumio.service"))
	for _, r := range []map[string]any{nil, {}, rec(errorText, 11, "other.service"), rec("Spotify volume error", 11, "volumio.service"), rec(errorText, 1, "volumio.service"),
		{"_SYSTEMD_UNIT": "volumio.service", "MESSAGE": errorText}, {"_SYSTEMD_UNIT": "volumio.service", "MESSAGE": errorText, "__MONOTONIC_TIMESTAMP": "soon"},
		{"_SYSTEMD_UNIT": "volumio.service", "MESSAGE": []any{1.0, 2.0}, "__MONOTONIC_TIMESTAMP": "11000000"}} {
		j.Accept(r)
	}
	if c.Failure() != "" {
		t.Error(c.Failure())
	}
}

func TestCorrelation_test_late_failure_still_correlates_after_command_timeout(t *testing.T) {
	// Journal half only: the command-timeout half drives VolumioClient.replace.
	j, c := journal()
	at := c.attempt.started + 1
	j.Accept(rec("Adding Item to queue: tidal://song/2", at, "volumio.service"))
	j.Accept(rec(errorText, at+13, "volumio.service"))
	if c.Failure() != reason {
		t.Error(c.Failure())
	}
	j.Accept(rec("Adding Item to queue: tidal://song/2", at, "volumio.service"))
	c.failure = ""
	j.Accept(rec(errorText, at+41, "volumio.service")) // more than 40 s later is not this queue entry
	if c.Failure() != "" {
		t.Error(c.Failure())
	}
}

func TestCorrelation_test_old_journal_error_is_not_replayed_after_retry(t *testing.T) {
	j, c := journal()
	j.Accept(rec("Adding Item to queue: tidal://song/2", 11, "volumio.service"))
	c.attempt.started = 13
	j.Accept(rec(errorText, 14, "volumio.service"))
	if c.Failure() != "" {
		t.Error(c.Failure())
	}
	if len(c.calls) != 1 || c.calls[0] != [2]float64{11, 14} {
		t.Error("journal should report the queue time as started", c.calls)
	}
}

func TestJournalStreamSkipsOversizedAndInvalidLines(t *testing.T) {
	r, w := io.Pipe()
	j, c := journal()
	j.Open = func() (io.ReadCloser, error) { return r, nil }
	if !j.Start() {
		t.Fatal("start")
	}
	line := func(m map[string]any) string { b, _ := json.Marshal(m); return string(b) + "\n" }
	huge := rec("Adding Item to queue: tidal://song/99 "+strings.Repeat("x", 70000), 11, "volumio.service")
	go func() {
		io.WriteString(w, "not json\n[1,2]\n")
		io.WriteString(w, line(huge))
		io.WriteString(w, line(rec("Adding Item to queue: tidal://song/2", 11, "volumio.service")))
		io.WriteString(w, line(rec(errorText, 12, "volumio.service")))
	}()
	deadline := time.Now().Add(2 * time.Second)
	for c.Failure() == "" && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if c.Failure() != reason {
		t.Error(c.Failure())
	}
	j.Close()
	select {
	case <-j.done:
	default:
		t.Error("reader still running after Close")
	}
}

func TestStartFailsWhenJournalUnavailable(t *testing.T) {
	j, _ := journal()
	j.Open = func() (io.ReadCloser, error) { return nil, os.ErrNotExist }
	if j.Start() {
		t.Error("started")
	}
	j.Close()
}

func TestOpenJournalctlTerminatesTheCommand(t *testing.T) {
	old := JournalArgs
	defer func() { JournalArgs = old }()
	JournalArgs = []string{"sh", "-c", `printf '{"a":1}\n'; exec sleep 30`}
	stream, err := OpenJournalctl()
	if err != nil {
		t.Skip("no sh:", err)
	}
	buf := make([]byte, 8)
	if n, _ := io.ReadFull(stream, buf); n != 8 || string(buf) != `{"a":1}`+"\n" {
		t.Errorf("%q", buf[:n])
	}
	start := time.Now()
	if err := stream.Close(); err != nil {
		t.Error(err)
	}
	if time.Since(start) > time.Second {
		t.Error("SIGTERM did not stop the command promptly")
	}
}
