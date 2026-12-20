package volumio_test

import (
	"context"
	"math"
	"testing"
	"time"

	"github.com/nexdynamic/fair-play/internal/devmock"
	"github.com/nexdynamic/fair-play/internal/volumio"
)

// Port of SocketProtocol.test_real_mock_handshake_commands_and_completion_event:
// a real local Engine.IO handshake and command/state exchange, no office API.
func realMockHandshake(t *testing.T, transports []string) {
	previous := devmock.SaveState()
	defer devmock.RestoreState(previous)
	devmock.SetTrack(devmock.MustTrack("tidal://song/1001"))
	devmock.Update(func(s *devmock.PlayerState) { s.Offline = false })
	mock, err := devmock.StartSocket("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer mock.Close()
	client := volumio.New(mock.URL, volumio.Options{Transports: transports})
	defer client.Close()
	client.Start()
	deadline := time.Now().Add(4 * time.Second)
	for {
		if _, err := client.Snapshot(); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("no state within 4s")
		}
		time.Sleep(10 * time.Millisecond)
	}
	snapshot := func() volumio.State {
		s, err := client.Snapshot()
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	must := func(_ map[string]any, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(client.Command("pause", nil))
	if snapshot()["status"] != "pause" {
		t.Fatal("not paused")
	}
	must(client.Command("play", nil))
	if snapshot()["status"] != "play" {
		t.Fatal("not playing")
	}
	must(client.Command("volume", map[string]any{"volume": 63}))
	if snapshot()["volume"] != 63.0 {
		t.Fatalf("volume = %v", snapshot()["volume"])
	}
	item := map[string]any{"uri": "tidal://song/1002", "title": "Next", "service": "tidal"}
	if err := client.Replace(item, func(s volumio.State) bool { return s["uri"] == item["uri"] }); err != nil {
		t.Fatal(err)
	}
	if seek := snapshot()["seek"].(float64); seek >= 5000 {
		t.Fatalf("seek = %v", seek)
	}
	resumed, err := client.SeekTo(49, func(s volumio.State) bool { return s["uri"] == item["uri"] })
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(resumed["seek"].(float64)/1000-49) > 3 {
		t.Fatalf("resumed at %v", resumed["seek"])
	}
	revision := client.Revision()
	devmock.Update(func(s *devmock.PlayerState) { s.SeekBase, s.Status = 99999, "play" })
	ended, err := client.Wait(revision, func(s volumio.State) bool { return s["status"] == "stop" }, 3*time.Second, "")
	if err != nil || ended["status"] != "stop" {
		t.Fatalf("ended = %v, %v", ended, err)
	}
}

func TestSocketProtocol_real_mock_handshake_commands_and_completion_event(t *testing.T) {
	realMockHandshake(t, []string{"polling"})
}

func TestSocketProtocol_real_mock_handshake_over_websocket(t *testing.T) {
	realMockHandshake(t, []string{"websocket"})
}

func TestSocketProtocol_real_mock_handshake_with_polling_upgrade(t *testing.T) {
	realMockHandshake(t, []string{"polling", "websocket"})
}

func TestSocketProtocol_search_queue_settings_and_provider_toast(t *testing.T) {
	previous := devmock.SaveState()
	defer devmock.RestoreState(previous)
	devmock.SetTrack(devmock.MustTrack("tidal://song/1001"))
	mock, err := devmock.StartSocket("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer mock.Close()
	client := volumio.New(mock.URL, volumio.Options{Transports: []string{"polling"}})
	defer client.Close()
	client.Start()
	for i := 0; i < 400; i++ {
		if _, err := client.Snapshot(); err == nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	result, err := client.SearchPlugin(context.Background(), "tidal", "harbour")
	if err != nil {
		t.Fatal(err)
	}
	lists := result["navigation"].(map[string]any)["lists"].([]any)
	if len(lists[0].(map[string]any)["items"].([]any)) == 0 {
		t.Fatalf("no tracks: %v", result)
	}
	queue, err := client.NativeQueue()
	if err != nil || len(queue) != 1 {
		t.Fatalf("queue = %v, %v", queue, err)
	}
	settings, err := client.YoutubeSettings()
	if err != nil || settings["autoplay"] != false {
		t.Fatalf("settings = %v, %v", settings, err)
	}
	settings["autoplay"] = true
	if err := client.SetYoutubeSettings(settings); err != nil {
		t.Fatal(err)
	}
	if err := client.Emit("mockProviderFailure", map[string]any{"next": true}); err != nil {
		t.Fatal(err)
	}
	err = client.Replace(map[string]any{"uri": "tidal://song/2001", "service": "tidal"}, func(s volumio.State) bool { return s["uri"] == "tidal://song/2001" })
	var provider *volumio.ProviderPlaybackError
	if err == nil || !asProvider(err, &provider) || provider.Message != "TIDAL: Session does not have streaming privileges (HTTP 401)" {
		t.Fatalf("err = %v", err)
	}
}

func asProvider(err error, target **volumio.ProviderPlaybackError) bool {
	p, ok := err.(*volumio.ProviderPlaybackError)
	*target = p
	return ok
}

func TestSocketProtocol_offline_mock_refuses_and_reconnects(t *testing.T) {
	previous := devmock.SaveState()
	defer devmock.RestoreState(previous)
	devmock.SetTrack(devmock.MustTrack("tidal://song/1001"))
	mock, err := devmock.StartSocket("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer mock.Close()
	client := volumio.New(mock.URL, volumio.Options{Transports: []string{"polling"}})
	defer client.Close()
	client.Start()
	wait := func(cond func() bool, what string) {
		t.Helper()
		for i := 0; i < 500; i++ {
			if cond() {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal(what)
	}
	wait(client.Connected, "never connected")
	devmock.Update(func(s *devmock.PlayerState) { s.Offline = true })
	wait(func() bool { return !client.Connected() }, "offline not noticed")
	devmock.Update(func(s *devmock.PlayerState) { s.Offline = false })
	wait(client.Connected, "did not reconnect")
}
