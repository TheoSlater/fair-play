package volumio

import (
	"errors"
	"io"
	"math"
	"net"
	"reflect"
	"strings"
	"testing"
	"time"
)

// fakeSocket is the Go port of test_realtime.Socket: emits are recorded and
// getState/replaceAndPlay/seek push the reply synchronously.
type fakeSocket struct {
	t         *testing.T
	listeners map[string]func(any)
	sent      []sentEvent
	reply     map[string]any
	// emit overrides the default behaviour when set (Python reassigned socket.emit).
	emit func(name string, data any)
}

type sentEvent struct {
	name string
	data any
}

func newFakeSocket(t *testing.T) *fakeSocket {
	return &fakeSocket{t: t, listeners: map[string]func(any){},
		reply: map[string]any{"status": "play", "uri": "tidal://song/1", "seek": 1000, "duration": 100, "random": false, "repeat": false, "volume": 20}}
}

func (f *fakeSocket) On(name string, handler func(any)) {
	if _, dup := f.listeners[name]; dup {
		f.t.Fatalf("listener %q registered twice", name)
	}
	f.listeners[name] = handler
}

func (f *fakeSocket) Connect(string, []string) error { return nil }
func (f *fakeSocket) Connected() bool                { return true }
func (f *fakeSocket) Disconnect() error              { f.listeners["disconnect"](nil); return nil }

func (f *fakeSocket) Emit(name string, args ...any) error {
	var data any
	if len(args) > 0 {
		data = args[0]
	}
	f.sent = append(f.sent, sentEvent{name, data})
	if f.emit != nil {
		f.emit(name, data)
		return nil
	}
	f.defaultEmit(name, data)
	return nil
}

func (f *fakeSocket) defaultEmit(name string, data any) {
	switch name {
	case "getState":
		f.listeners["pushState"](f.reply)
	case "play", "pause", "stop":
		f.reply["status"] = name
	case "volume":
		f.reply["volume"] = data
	case "mute", "unmute":
		f.reply["mute"] = name == "mute"
	case "replaceAndPlay":
		for k, v := range data.(map[string]any)["item"].(map[string]any) {
			f.reply[k] = v
		}
		f.reply["status"], f.reply["seek"] = "play", 0
		f.listeners["pushState"](f.reply)
	case "seek":
		f.reply["seek"] = data.(int) * 1000
		f.listeners["pushState"](f.reply)
	}
}

func (f *fakeSocket) names() []string {
	var out []string
	for _, e := range f.sent {
		out = append(out, e.name)
	}
	return out
}

func setupTransport(t *testing.T) (*Client, *fakeSocket) {
	socket := newFakeSocket(t)
	client := New("http://mock", Options{Socket: socket})
	client.onConnect()
	return client, socket
}

func isTransport(err error) bool {
	var te *TransportError
	return errors.As(err, &te)
}

func TestTransport_initial_state_and_one_listener_per_event_across_reconnect(t *testing.T) {
	client, socket := setupTransport(t)
	client.onDisconnect()
	client.onConnect()
	if len(socket.listeners) != 6 {
		t.Fatalf("listeners = %d", len(socket.listeners))
	}
	snap, err := client.Snapshot()
	if err != nil || snap["uri"] != "tidal://song/1" {
		t.Fatalf("snapshot = %v, %v", snap, err)
	}
	if got := socket.names(); !reflect.DeepEqual(got, []string{"getState", "getQueue", "getState", "getQueue"}) {
		t.Fatalf("sent = %v", got)
	}
}

func TestTransport_commands_confirm_through_state_and_modes_emit_only_when_needed(t *testing.T) {
	client, socket := setupTransport(t)
	if _, err := client.Command("random", map[string]any{"value": "false"}); err != nil {
		t.Fatal(err)
	}
	if _, err := client.Command("repeat", map[string]any{"value": "false"}); err != nil {
		t.Fatal(err)
	}
	if len(socket.sent) != 2 {
		t.Fatalf("sent = %v", socket.names())
	}
	for _, step := range []struct {
		cmd    string
		params map[string]any
	}{{"pause", nil}, {"play", nil}, {"volume", map[string]any{"volume": 45}}, {"volume", map[string]any{"volume": "mute"}},
		{"volume", map[string]any{"volume": "unmute"}}, {"stop", nil}} {
		reply, err := client.Command(step.cmd, step.params)
		if err != nil || reply["response"] != "success" {
			t.Fatalf("%s: %v %v", step.cmd, reply, err)
		}
	}
	snap, _ := client.Snapshot()
	if !pyEq(snap["volume"], 45) {
		t.Fatalf("volume = %v", snap["volume"])
	}
}

func TestTransport_replace_requires_matching_play_state(t *testing.T) {
	client, socket := setupTransport(t)
	item := map[string]any{"uri": "ytmusic/song/2", "service": "ytmusic", "title": "Next"}
	if err := client.Replace(item, func(s State) bool { return s["uri"] == item["uri"] }); err != nil {
		t.Fatal(err)
	}
	last := socket.sent[len(socket.sent)-1]
	want := sentEvent{"replaceAndPlay", map[string]any{"item": item, "list": []any{item}}}
	if !reflect.DeepEqual(last, want) {
		t.Fatalf("last = %#v", last)
	}
	snap, _ := client.Snapshot()
	if snap["status"] != "play" {
		t.Fatalf("status = %v", snap["status"])
	}
}

func TestTransport_emit_alone_is_not_success(t *testing.T) {
	client, _ := setupTransport(t)
	revision := client.Revision()
	if err := client.Emit("pause", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := client.Wait(revision, func(s State) bool { return s["status"] == "pause" }, 0, ""); !isTransport(err) {
		t.Fatalf("err = %v", err)
	}
}

func TestTransport_seek_uses_seconds_and_confirms_position_in_milliseconds(t *testing.T) {
	client, socket := setupTransport(t)
	state, err := client.SeekTo(149, func(s State) bool { return s["uri"] == "tidal://song/1" })
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, e := range socket.sent {
		if e.name == "seek" && e.data == 149 {
			found = true
		}
	}
	if !found {
		t.Fatalf("no seek 149 in %v", socket.sent)
	}
	if !pyEq(state["seek"], 149000) {
		t.Fatalf("seek = %v", state["seek"])
	}
}

func TestTransport_seek_refuses_another_track_or_paused_playback(t *testing.T) {
	for _, changes := range []map[string]any{{"uri": "tidal://other"}, {"status": "pause"}, {"volatile": true}} {
		client, socket := setupTransport(t)
		socket.reply["uri"], socket.reply["status"], socket.reply["volatile"] = "tidal://song/1", "play", false
		for k, v := range changes {
			socket.reply[k] = v
		}
		socket.sent = nil
		if _, err := client.SeekTo(149, func(s State) bool { return s["uri"] == "tidal://song/1" }); !isTransport(err) {
			t.Fatalf("%v: err = %v", changes, err)
		}
		for _, e := range socket.sent {
			if e.name == "seek" {
				t.Fatalf("%v: seek was sent", changes)
			}
		}
	}
}

func TestTransport_seek_does_not_accept_playing_from_zero_as_success(t *testing.T) {
	client, socket := setupTransport(t)
	socket.emit = func(name string, data any) {
		if name != "seek" {
			socket.defaultEmit(name, data)
		}
	}
	client.waitFn = func(after int, predicate func(State) bool, _ time.Duration, attemptID string) (State, error) {
		return client.Wait(after, predicate, 0, attemptID)
	}
	if _, err := client.SeekTo(149, func(State) bool { return true }); !isTransport(err) {
		t.Fatalf("err = %v", err)
	}
}

func TestTransport_disconnect_and_stale_snapshot_fail_closed(t *testing.T) {
	client, _ := setupTransport(t)
	received := client.Received()
	client.clock = func() float64 { return received + 31 }
	if _, err := client.Snapshot(); !isTransport(err) {
		t.Fatalf("stale err = %v", err)
	}
	client.clock = Monotonic
	client.onDisconnect()
	if _, err := client.Command("play", nil); !isTransport(err) {
		t.Fatalf("disconnected err = %v", err)
	}
}

func TestTransport_invalid_states_never_enter_controller(t *testing.T) {
	client, _ := setupTransport(t)
	revision := client.Revision()
	for _, value := range []any{nil, map[string]any{}, map[string]any{"status": "bogus"},
		map[string]any{"status": "play", "seek": math.NaN()}, map[string]any{"status": "stop", "uri": []any{}},
		map[string]any{"status": "play", "title": strings.Repeat("x", 65000)}} {
		client.onState(value)
	}
	if client.Revision() != revision {
		t.Fatalf("revision moved to %d", client.Revision())
	}
}

func TestTransport_overflow_signals_recovery_without_blocking_callback(t *testing.T) {
	client, socket := setupTransport(t)
	client.events = make(chan Event, 1)
	client.onState(socket.reply)
	client.onState(socket.reply)
	if !client.Overflowed() || client.Connected() {
		t.Fatalf("overflow=%v connected=%v", client.Overflowed(), client.Connected())
	}
}

func TestTransport_snapshot_revision_and_receipt_are_atomic(t *testing.T) {
	client, _ := setupTransport(t)
	value, err := client.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	if value["_revision"] != client.Revision() || value["_received"] != client.Received() {
		t.Fatalf("value = %v", value)
	}
}

// mpdProof serves body after an MPD greeting and checks the client's request.
func mpdProof(t *testing.T, body string) bool {
	t.Helper()
	client, _ := setupTransport(t)
	calls := 0
	client.dial = func(network, address string, timeout time.Duration) (net.Conn, error) {
		calls++
		if network != "tcp" || address != "mock:6600" || timeout != time.Second {
			t.Errorf("dial(%q, %q, %v)", network, address, timeout)
		}
		server, conn := net.Pipe()
		go func() {
			defer server.Close()
			_, _ = io.WriteString(server, "OK MPD 0.24.0\n")
			request := make([]byte, 7)
			if _, err := io.ReadFull(server, request); err != nil || string(request) != "status\n" {
				t.Errorf("request = %q, %v", request, err)
				return
			}
			_, _ = io.WriteString(server, body)
		}()
		return conn, nil
	}
	result := client.ConsumedEnd()
	if calls != 1 {
		t.Fatalf("dial calls = %d", calls)
	}
	return result
}

func TestTransport_mpd_consumed_empty_queue_proves_stream_ended(t *testing.T) {
	if !mpdProof(t, "state: stop\nconsume: 1\nplaylistlength: 0\nlastloadedplaylist: \nOK\n") {
		t.Fatal("expected proof")
	}
}

func TestTransport_mpd_manual_stop_retains_song_and_is_not_eof(t *testing.T) {
	if mpdProof(t, "state: stop\nconsume: 1\nplaylistlength: 1\nsong: 0\nsongid: 8\nOK\n") {
		t.Fatal("manual stop accepted")
	}
}

func TestTransport_mpd_proof_rejects_playing_nonconsume_and_error_states(t *testing.T) {
	for _, body := range []string{
		"state: play\nconsume: 1\nplaylistlength: 0\nOK\n",
		"state: stop\nconsume: 0\nplaylistlength: 0\nOK\n",
		"state: stop\nconsume: 1\nplaylistlength: 0\nerror: output unavailable\nOK\n",
		"state: stop\nconsume: 1\nplaylistlength: 0\n",
		"ACK [4@0] {status} permission denied\n",
	} {
		if mpdProof(t, body) {
			t.Fatalf("accepted %q", body)
		}
	}
}

func TestTransport_mpd_unavailable_fails_closed(t *testing.T) {
	client, _ := setupTransport(t)
	client.dial = func(string, string, time.Duration) (net.Conn, error) { return nil, errors.New("unavailable") }
	if client.ConsumedEnd() {
		t.Fatal("expected false")
	}
}

// --- test_provider_errors.Correlation (the parts that exercise the client) ---

const (
	providerErrorText = `Could not get TIDAL Stream URL: failed to get stream from provider tidal: got 401: {"status":401,"subStatus":4006,"userMessage":"Session does not have streaming privileges"}`
	providerReason    = "TIDAL: Session does not have streaming privileges (HTTP 401)"
)

func setupCorrelation(t *testing.T) (*Client, *fakeSocket) {
	client, socket := setupTransport(t)
	client.attempt = &Attempt{ID: "attempt1", URI: "tidal://song/2", Service: "tidal", Started: 10, Revision: client.Revision()}
	return client, socket
}

func TestCorrelation_provider_explanation_and_status_are_preserved_without_transport_noise(t *testing.T) {
	if got, ok := ProviderMessage(providerErrorText, "TIDAL"); !ok || got != providerReason {
		t.Fatalf("message = %q", got)
	}
	if got, _ := ProviderMessage("Failed https://example.test/?token=secret token=secret", "TIDAL"); strings.Contains(got, "secret") {
		t.Fatalf("leaked: %q", got)
	}
}

func TestCorrelation_exact_uri_and_current_attempt_are_required(t *testing.T) {
	client, _ := setupCorrelation(t)
	client.ProviderFailure("tidal://song/99", "tidal", providerReason, 11, 12)
	client.ProviderFailure("tidal://song/2", "tidal", providerReason, 9, 12)
	client.ProviderFailure("tidal://song/2", "spop", providerReason, 11, 12)
	client.ProviderFailure("tidal://song/2", "tidal", providerReason, 12, 11)
	client.ProviderFailure("tidal://song/2", "tidal", "", 11, 12)
	if _, _, ok := client.PendingFailure(); ok {
		t.Fatal("uncorrelated failure recorded")
	}
	client.ProviderFailure("tidal://song/2", "tidal", providerReason, 11, 12)
	if id, reason, ok := client.PendingFailure(); !ok || id != "attempt1" || reason != providerReason {
		t.Fatalf("failure = %q %q %v", id, reason, ok)
	}
}

func TestCorrelation_accepts_the_volumio_spotify_service_alias(t *testing.T) {
	client, _ := setupCorrelation(t)
	client.attempt.Service = "spotify"
	client.attempt.URI = "spotify:track:example"
	client.ProviderFailure("spotify:track:example", "spop", "Spotify is disconnected.", 11, 12)
	if _, reason, ok := client.PendingFailure(); !ok || reason != "Spotify is disconnected." {
		t.Fatalf("Spotify failure = %q, correlated = %t", reason, ok)
	}
}

func TestCorrelation_unrelated_toasts_cannot_fail_playback(t *testing.T) {
	client, _ := setupCorrelation(t)
	for _, event := range []any{
		map[string]any{"type": "error", "title": "TIDAL", "message": providerErrorText},
		map[string]any{"type": "success", "uri": "tidal://song/2", "service": "tidal"},
		nil,
	} {
		client.onToast(event)
	}
	if _, _, ok := client.PendingFailure(); ok {
		t.Fatal("unrelated toast failed playback")
	}
}

func TestCorrelation_toast_with_track_identity_fails_the_attempt(t *testing.T) {
	client, _ := setupCorrelation(t)
	client.attempt.Started = client.clock() - 1
	client.onToast(map[string]any{"type": "error", "title": "TIDAL", "message": providerErrorText, "uri": "tidal://song/2", "service": "tidal"})
	if _, reason, ok := client.PendingFailure(); !ok || reason != providerReason {
		t.Fatalf("failure = %q %v", reason, ok)
	}
}

func TestCorrelation_delayed_failure_cannot_terminate_a_track_already_playing(t *testing.T) {
	client, socket := setupCorrelation(t)
	state := copyState(socket.reply)
	state["uri"] = "tidal://song/2"
	client.onState(state)
	client.ProviderFailure("tidal://song/2", "tidal", providerReason, 11, 12)
	if _, _, ok := client.PendingFailure(); ok {
		t.Fatal("failure recorded for a playing track")
	}
}

func TestCorrelation_provider_failure_wakes_command_wait_immediately(t *testing.T) {
	client, socket := setupCorrelation(t)
	socket.emit = func(name string, _ any) {
		if name == "replaceAndPlay" {
			at := client.attempt.Started
			client.ProviderFailure("tidal://song/2", "tidal", providerReason, at, at)
		}
	}
	start := time.Now()
	err := client.Replace(map[string]any{"uri": "tidal://song/2", "service": "tidal"}, func(s State) bool { return s["uri"] == "tidal://song/2" })
	var provider *ProviderPlaybackError
	if !errors.As(err, &provider) || !strings.Contains(err.Error(), "Session does not have streaming privileges") {
		t.Fatalf("err = %v", err)
	}
	if !isTransport(err) {
		t.Fatal("provider error must also be a TransportError")
	}
	if time.Since(start) > time.Second {
		t.Fatal("wait was not woken")
	}
	if _, ok := client.CurrentAttempt(); ok {
		t.Fatal("attempt kept")
	}
}

func TestCorrelation_late_failure_still_correlates_after_command_timeout(t *testing.T) {
	client, socket := setupCorrelation(t)
	socket.emit = func(string, any) {}
	client.waitFn = func(int, func(State) bool, time.Duration, string) (State, error) {
		return nil, transportError("timeout")
	}
	if err := client.Replace(map[string]any{"uri": "tidal://song/2", "service": "tidal"}, func(State) bool { return false }); !isTransport(err) {
		t.Fatalf("err = %v", err)
	}
	attempt, ok := client.CurrentAttempt()
	if !ok {
		t.Fatal("attempt dropped on timeout")
	}
	at := attempt.Started + 1
	client.ProviderFailure("tidal://song/2", "tidal", providerReason, at, at+13)
	if _, reason, _ := client.PendingFailure(); reason != providerReason {
		t.Fatalf("reason = %q", reason)
	}
	// State refreshes must still work while a replacement failure is pending.
	_, err := client.Wait(client.Revision(), func(State) bool { return false }, 0, "")
	var provider *ProviderPlaybackError
	if !isTransport(err) || errors.As(err, &provider) {
		t.Fatalf("err = %#v", err)
	}
}

func TestCorrelation_old_journal_error_is_not_replayed_after_retry(t *testing.T) {
	client, _ := setupCorrelation(t)
	client.attempt.Started = 13
	client.ProviderFailure("tidal://song/2", "tidal", providerReason, 11, 14) // queued at 11, before this attempt
	if _, _, ok := client.PendingFailure(); ok {
		t.Fatal("old error replayed")
	}
}

// --- test_native_radio.ConfigSafety ---

func TestConfigSafety_only_playback_fields_are_retained_from_native_ui_config(t *testing.T) {
	client := New("http://mock", Options{Socket: newFakeSocket(t)})
	settings := map[string]any{"player": map[string]any{"value": "mpd", "label": "MPD"}, "autoplay": false, "autoplayClearQueue": true,
		"prefetch": true, "preferOpus": false, "addToHistory": true}
	var items []any
	for k, v := range settings {
		items = append(items, map[string]any{"id": k, "value": v})
	}
	items = append(items, map[string]any{"id": "cookie", "value": "private cookie"})
	client.onUIConfig(map[string]any{"sections": []any{map[string]any{"content": items}}})
	got := client.PlaybackSettings()
	if !reflect.DeepEqual(got, settings) {
		t.Fatalf("settings = %v", got)
	}
	if _, ok := got["cookie"]; ok {
		t.Fatal("cookie retained")
	}
}

// --- events channel shape the engine consumes ---

func TestTransport_events_carry_connection_state_and_queue(t *testing.T) {
	client, socket := setupTransport(t)
	client.onQueue([]any{map[string]any{"uri": "a"}})
	var kinds []string
	for len(client.events) > 0 {
		e := <-client.Events()
		kinds = append(kinds, e.Kind)
		if e.Kind == "state" {
			sample := e.Payload.(StateSample)
			if sample.State["_revision"] != e.Revision || sample.State["uri"] != socket.reply["uri"] {
				t.Fatalf("sample = %v", sample)
			}
		}
	}
	if !reflect.DeepEqual(kinds, []string{"connection", "state", "native_queue"}) {
		t.Fatalf("kinds = %v", kinds)
	}
}

func TestTransport_modes_a_volatile_service_does_not_report_are_not_waited_for(t *testing.T) {
	client, socket := setupTransport(t)
	// A stopped Spotify Connect session Volumio still holds as volatile.
	socket.reply = map[string]any{"status": "stop", "service": "spop", "volatile": true, "uri": "spotify:track:1"}
	socket.listeners["pushState"](socket.reply)
	socket.sent = nil
	for _, mode := range []string{"random", "repeat"} {
		if _, err := client.Command(mode, map[string]any{"value": "false"}); err != nil {
			t.Fatalf("%s: %v", mode, err)
		}
	}
	if len(socket.sent) != 0 {
		t.Fatalf("sent = %v", socket.names())
	}
}
