package nativeradio

import (
	"reflect"
	"testing"
)

func yt() map[string]any {
	return map[string]any{"uri": "ytmusic/song@opaque=seed", "service": "ytmusic", "type": "song", "title": "Seed", "duration": 100}
}

func settings() map[string]any {
	return map[string]any{"player": map[string]any{"value": "mpd", "label": "MPD"}, "autoplay": false, "autoplayClearQueue": true,
		"prefetch": true, "preferOpus": false, "addToHistory": true}
}

func with(m map[string]any, kv ...any) map[string]any {
	out := deepCopy(m)
	for i := 0; i < len(kv); i += 2 {
		out[kv[i].(string)] = kv[i+1]
	}
	return out
}

// fakeTransport records every call, like unittest.mock.Mock.
type fakeTransport struct {
	calls    []string
	queue    []map[string]any
	settings map[string]any
	saved    []map[string]any
}

func (f *fakeTransport) NativeQueue() ([]map[string]any, error) {
	f.calls = append(f.calls, "native_queue")
	return f.queue, nil
}

func (f *fakeTransport) YouTubeSettings() (map[string]any, error) {
	f.calls = append(f.calls, "youtube_settings")
	return deepCopy(f.settings), nil
}

func (f *fakeTransport) SetYouTubeSettings(s map[string]any) error {
	f.calls = append(f.calls, "set_youtube_settings")
	f.saved = append(f.saved, s)
	return nil
}

func TestContracts_test_tidal_and_spotify_never_enable_cross_provider_or_connect_features(t *testing.T) {
	transport := &fakeTransport{}
	for _, service := range []string{"tidal", "spop", "spotify", "merge-conflict"} {
		session, err := Prepare(transport, with(yt(), "service", service))
		if err != nil || session["status"] != "unavailable" {
			t.Error(service, session, err)
		}
	}
	if len(transport.calls) != 0 {
		t.Error(transport.calls)
	}
}

func TestContracts_test_youtube_preserves_playback_configuration_and_baseline(t *testing.T) {
	transport := &fakeTransport{queue: []map[string]any{yt()}, settings: settings()}
	session, err := Prepare(transport, yt())
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(session["baseline"], []any{yt()["uri"]}) {
		t.Error(session["baseline"])
	}
	if !reflect.DeepEqual(session["original"], settings()) {
		t.Error(session["original"])
	}
	if session["changed"] != true || session["status"] != "armed" {
		t.Error(session["changed"], session["status"])
	}
	if len(transport.saved) != 0 {
		t.Error("settings changed during prepare")
	}
	if err := Enable(transport, session); err != nil {
		t.Fatal(err)
	}
	if len(transport.saved) != 1 || !reflect.DeepEqual(transport.saved[0], with(settings(), "autoplay", true, "autoplayClearQueue", false)) {
		t.Error(transport.saved)
	}
}

func TestContracts_test_restore_only_settings_owned_by_fair_play(t *testing.T) {
	transport := &fakeTransport{queue: []map[string]any{}, settings: settings()}
	session, _ := Prepare(transport, yt())
	transport.settings = with(settings(), "autoplay", true, "autoplayClearQueue", false)
	if err := Restore(transport, session); err != nil {
		t.Fatal(err)
	}
	if len(transport.saved) != 1 || !reflect.DeepEqual(transport.saved[0], settings()) {
		t.Error(transport.saved)
	}
	transport.saved = nil
	transport.settings = with(settings(), "autoplay", true, "autoplayClearQueue", false, "prefetch", false)
	if err := Restore(transport, session); err != nil {
		t.Fatal(err)
	}
	if len(transport.saved) != 0 {
		t.Error(transport.saved)
	}
}

func TestUnchangedSettingsNeedNoEnableOrRestore(t *testing.T) {
	transport := &fakeTransport{settings: with(settings(), "autoplay", true, "autoplayClearQueue", false)}
	session, _ := Prepare(transport, yt())
	if session["changed"] != false {
		t.Fatal(session["changed"])
	}
	_ = Enable(transport, session)
	_ = Restore(transport, session)
	_ = Restore(transport, nil)
	if len(transport.saved) != 0 {
		t.Error(transport.saved)
	}
}

func TestMatchesRequiresTheExactURI(t *testing.T) {
	if !Matches(map[string]any{"uri": "ytmusic/a"}, map[string]any{"uri": "ytmusic/a", "title": "x"}) {
		t.Error("same uri")
	}
	if Matches(map[string]any{"uri": "ytmusic/a", "title": "Seed"}, map[string]any{"uri": "ytmusic/b", "title": "Seed"}) {
		t.Error("equal titles")
	}
	if Matches(map[string]any{"uri": ""}, map[string]any{"uri": ""}) || Matches(map[string]any{}, map[string]any{}) {
		t.Error("empty uri")
	}
}

func TestCapabilityFallback(t *testing.T) {
	if c := CapabilityFor("soundcloud"); c.Supported || c.Message != "This source has no verified native radio integration." {
		t.Error(c)
	}
	if !CapabilityFor("ytmusic").Supported {
		t.Error("ytmusic")
	}
}
