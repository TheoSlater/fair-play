package jukebox

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/nexdynamic/fair-play/internal/devmock"
	"github.com/nexdynamic/fair-play/internal/providers/providererrors"
)

func TestSpotifySessionRecovery(t *testing.T) {
	for _, scenario := range []string{"slow reconnect", "still missing", "outside playback", "already connected", "busy", "cooldown", "restart denied", "late start"} {
		t.Run(scenario, func(t *testing.T) {
			now := time.Now()
			h := newHarness(t, func(c *Config) { c.Now = func() time.Time { return now } })
			token, _ := h.join("Listener")
			track := M{"service": "spop", "title": "Spotify test", "uri": devmock.SpotifySeed}
			if r := h.post("/api/request", token, M{"track": track}); r.Status != 200 {
				t.Fatalf("add: %+v", r)
			}
			live := &spotifyTimeoutTransport{state: M{"status": "stop"}}
			h.server.Live = live
			e := h.server.Engine
			e.connected = true
			code, restarts := 204, 0
			e.spotifyRecovery = &spotifyRecovery{
				status: func() int { return code },
				restart: func() error {
					restarts++
					if scenario == "restart denied" {
						return errors.New("denied")
					}
					return nil
				},
			}
			check := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			tick := func(seconds int) {
				t.Helper()
				now = now.Add(time.Duration(seconds) * time.Second)
				check(e.CheckRetry())
			}
			e.Save("enabled", true)
			check(e.dispatch())
			id := e.current()["id"]
			report := func() {
				check(e.HandleEvent(Event{Kind: "provider_error", Revision: live.Revision(), Payload: M{
					"started": e.current()["dispatch_started"], "uri": devmock.SpotifySeed, "service": "spop", "reason": providererrors.SpotifyNoSession,
				}}))
			}
			check(e.retryProviderStartup(providererrors.SpotifyNoSession))
			report()
			if Obj(e.state, "providerIssue") != nil {
				t.Fatal("premature warning")
			}
			expected := 1
			switch scenario {
			case "already connected":
				code = 200
				expected = 0
			case "busy":
				code = 0
				expected = 0
			case "cooldown":
				e.Save("spotify_restart_after", e.s.Wall()+30)
				check(e.Load())
				expected = 0
			case "outside playback":
				live.state = M{"status": "pause", "uri": "tidal://song/2", "service": "tidal"}
			}
			tick(1)
			if scenario == "outside playback" {
				if restarts != 0 || len(live.started) != 1 || Bool(e.state, "enabled") {
					t.Fatal("interrupted outside playback")
				}
				return
			}
			if restarts != expected {
				t.Fatalf("restarts=%d state=%v", restarts, e.Snapshot())
			}
			if restarts == 1 && scenario != "restart denied" {
				report()
				tick(12)
				if len(live.started) != 1 || restarts != 1 {
					t.Fatal("did not wait for session")
				}
				if scenario == "late start" {
					live.state = With(track, "status", "play")
					tick(2)
					if len(live.started) != 1 || Str(e.state, "mode") != "playing" {
						t.Fatal("late playback restarted")
					}
					return
				}
				if scenario == "still missing" {
					tick(12)
				} else {
					code = 200
					tick(2)
				}
			}
			if len(live.started) != 2 || live.started[1] != devmock.SpotifySeed || e.current()["id"] != id {
				t.Fatalf("lost reservation: %v %v", live.started, e.Snapshot())
			}
			if scenario == "still missing" || scenario == "restart denied" {
				report()
				tick(300)
				if restarts != 1 || len(live.started) != 2 || !strings.Contains(Str(Obj(e.state, "providerIssue"), "message"), "re-authorize") || Bool(e.state, "enabled") {
					t.Fatalf("unbounded or silent failure: %v", e.Snapshot())
				}
				return
			}
			check(e.observe(With(track, "status", "play")))
			if Str(e.state, "mode") != "playing" || Obj(e.state, "providerIssue") != nil {
				t.Fatalf("not recovered: %v", e.Snapshot())
			}
		})
	}
}

func TestSpotifySessionWarningOnReload(t *testing.T) {
	h := newHarness(t)
	e := h.server.Engine
	code := 204
	e.spotifyRecovery = &spotifyRecovery{status: func() int { return code }}
	e.Save("providerIssue", M{"service": "spotify", "message": "Spotify is disconnected. Re-authorize the account in Volumio’s Spotify plugin settings."})
	if err := e.Load(); err != nil || Obj(e.state, "providerIssue") == nil {
		t.Fatalf("lost active warning: %v", err)
	}
	code = 200
	if err := e.Load(); err != nil || Obj(e.state, "providerIssue") != nil {
		t.Fatalf("stale warning: %v", err)
	}
}
