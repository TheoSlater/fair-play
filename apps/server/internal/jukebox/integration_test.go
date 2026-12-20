package jukebox

import (
	"bufio"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nexdynamic/fair-play/internal/devmock"
	"github.com/nexdynamic/fair-play/internal/providers/mergeconflict"
	"github.com/pocketbase/pocketbase/apis"
	"github.com/pocketbase/pocketbase/core"
)

func TestLiveRuntimeFollowsPlayerAndAdvancesFairQueue(t *testing.T) {
	h, _, _ := liveHarness(t, false)
	alex, _ := h.join("Alex")
	pat, _ := h.join("Pat")
	for _, choice := range []struct{ token, uri string }{
		{alex, "tidal://song/1001"}, {alex, "tidal://song/1002"}, {pat, "tidal://song/1003"},
	} {
		choiceTrack := devmock.MustTrack(choice.uri)
		r := h.post("/api/request", choice.token, M{"track": devmock.SongItem(choiceTrack)})
		if r.Status != 200 {
			t.Fatalf("queue request: %+v", r)
		}
	}
	r := h.post("/api/playback", alex, M{"action": "start"})
	if r.Status != 200 {
		t.Fatalf("start: %+v", r)
	}
	eventually(t, func() bool { return h.currentURI() == "tidal://song/1001" && h.playbackMode() == "playing" })
	if r := h.post("/api/playback", alex, M{"action": "pause"}); r.Status != 200 {
		t.Fatalf("pause: %+v", r)
	}
	eventually(t, func() bool { return h.currentURI() == "tidal://song/1001" && h.playbackMode() == "paused" })
	if r := h.post("/api/playback", alex, M{"action": "resume"}); r.Status != 200 {
		t.Fatalf("resume: %+v", r)
	}
	eventually(t, func() bool { return h.playbackMode() == "playing" })
	if r := h.post("/api/playback", alex, M{"action": "next"}); r.Status != 200 {
		t.Fatalf("next: %+v", r)
	}
	eventually(t, func() bool { return h.currentURI() == "tidal://song/1003" && h.playbackMode() == "playing" })
}

func TestShadowStreamsPlayerButCannotDispatch(t *testing.T) {
	h, _, _ := liveHarness(t, true)
	token, _ := h.join("Alex")
	if r := h.post("/api/playback", token, M{"action": "start"}); r.Status != 400 {
		t.Fatalf("shadow allowed playback: %+v", r)
	}
	if r := h.post("/api/volume", token, M{"volume": 30}); r.Status == 200 {
		t.Fatalf("shadow allowed volume: %+v", r)
	}
	devmock.SetTrack(devmock.MustTrack("tidal://song/1001"))
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", h.http.URL+"/api/events", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	lines := bufio.NewScanner(resp.Body)
	for lines.Scan() {
		if strings.Contains(lines.Text(), "tidal://song/1001") {
			return
		}
	}
	t.Fatalf("shadow did not stream a player change: %v", lines.Err())
}

func TestSpotifyObserverConfirmsNativeRadioAndSkip(t *testing.T) {
	_, player, spotify := liveHarness(t, false)
	seed := devmock.SpotifySeed
	devmock.SetTrack(devmock.MustTrack(seed))
	devmock.SpotifySetSeed(seed)
	events := make(chan M, 10)
	session, err := spotify.Prepare(M{"uri": seed, "service": "spop"}, func(v M) { events <- v })
	if err != nil || Str(session, "kind") != "spotify-native" {
		t.Fatalf("prepare = %v, %v", session, err)
	}
	if err := spotify.NextTrack(player); err != nil {
		t.Fatal(err)
	}
	select {
	case proof := <-events:
		uri := Str(proof, "uri")
		if uri == seed || !spotify.Confirms(uri) || !spotify.AtBoundary(uri) {
			t.Fatalf("unconfirmed next track: %v", proof)
		}
		state, err := spotify.PlaybackState(M{"service": "spop", "uri": seed}, seed)
		if err != nil || Str(state, "uri") != uri || Num(state, "duration") <= 0 {
			t.Fatalf("corrected player state = %v, %v", state, err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no native Spotify event")
	}
}

func liveHarness(t *testing.T, readOnly bool) (*harness, Transport, *spotifyObserver) {
	t.Helper()
	return liveHarnessWith(t, readOnly, nil)
}

// liveHarnessWith runs prepare on the server before its background work
// starts, so tests can swap clients without racing it.
func liveHarnessWith(t *testing.T, readOnly bool, prepare func(*Server)) (*harness, Transport, *spotifyObserver) {
	t.Helper()
	saved := devmock.SaveState()
	devmock.Update(func(p *devmock.PlayerState) { *p = devmock.PlayerState{Status: "stop", Volume: 42} })
	t.Cleanup(func() { devmock.RestoreState(saved) })
	vol := httptest.NewServer(devmock.VolumioHandler())
	t.Cleanup(vol.Close)
	socket, err := devmock.StartSocket("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = socket.Close() })
	daemon, err := devmock.StartSpotify("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = daemon.Close() })
	spotifyConfig := filepath.Join(t.TempDir(), "spotify.yml")
	if err := os.WriteFile(spotifyConfig, []byte("disable_autoplay: false\n"), 0600); err != nil {
		t.Fatal(err)
	}
	h := newHarnessWith(t, prepare, func(c *Config) {
		c.Volumio, c.SocketURL, c.Transports = vol.URL, socket.URL, []string{"websocket"}
		c.SpotifyDaemon, c.SpotifyConfig, c.ReadOnly = daemon.URL, spotifyConfig, readOnly
	})
	stop, err := h.server.Start(mergeconflict.Config{Origin: devmock.MergeConflictOrigin(), LongSeconds: 900}, devmock.MergeConflictClient())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(stop)
	router, err := apis.NewRouter(h.app)
	if err != nil {
		t.Fatal(err)
	}
	h.server.Routes(&core.ServeEvent{App: h.app, Router: router})
	mux, err := router.BuildMux()
	if err != nil {
		t.Fatal(err)
	}
	h.http = httptest.NewServer(mux)
	t.Cleanup(h.http.Close)
	eventually(t, func() bool {
		_, err := h.server.Live.Snapshot()
		return err == nil
	})
	return h, h.server.Live, h.server.Spotify.(*spotifyObserver)
}

func (h *harness) currentURI() string {
	return Str(Obj(Obj(h.server.Engine.Snapshot(), "current"), "track"), "uri")
}
func (h *harness) playbackMode() string { return Str(h.server.Engine.Snapshot(), "mode") }

func eventually(t *testing.T, predicate func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if predicate() {
			return
		}
	}
	t.Fatal("condition did not become true")
}

func TestConcurrentRequestsAndReorderingWhileVolumioIsUnavailable(t *testing.T) {
	h := newHarness(t) // The configured Volumio address does not accept connections.
	alex, _ := h.join("Alex")
	pat, _ := h.join("Pat")
	results := make(chan response, 4)
	for i, token := range []string{alex, pat, alex, pat} {
		uri := fmt.Sprintf("tidal://song/%d", 1001+i%3)
		go func() {
			results <- h.post("/api/request", token, M{"track": devmock.SongItem(devmock.MustTrack(uri))})
		}()
	}
	for range 4 {
		if response := <-results; response.Status != 200 {
			t.Errorf("concurrent request: %v", response)
		}
	}
	readQueue := func() []any {
		t.Helper()
		queue := List(h.get("/api/queue", "").Body, "queue")
		if len(queue) != 4 {
			t.Fatalf("queue = %v", queue)
		}
		return queue
	}
	before := readQueue()
	alexIDs := []float64{}
	for _, raw := range before {
		item := raw.(M)
		if Str(item, "name") == "Alex" {
			alexIDs = append(alexIDs, Num(item, "id"))
		}
	}
	if len(alexIDs) != 2 {
		t.Fatalf("Alex's requests: %v", alexIDs)
	}
	if got := h.post("/api/reorder", alex, M{"ids": []float64{alexIDs[1], alexIDs[0]}}); got.Status != 200 {
		t.Fatalf("reorder: %v", got)
	}
	after := readQueue()
	for i, raw := range before {
		old, next := raw.(M), after[i].(M)
		want := Num(old, "id")
		if Str(old, "name") == "Alex" {
			want = alexIDs[0] + alexIDs[1] - want
		}
		if Num(next, "id") != want {
			t.Fatalf("reorder changed a fair slot: %v -> %v", before, after)
		}
	}
	if got := h.get("/api/library?view=catalogue", ""); got.Status != 200 {
		t.Fatalf("catalogue unavailable without Volumio: %v", got)
	}
}
