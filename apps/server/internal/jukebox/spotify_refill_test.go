package jukebox

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/nexdynamic/fair-play/internal/vibe"
)

type refillTransport struct {
	spotifyTimeoutTransport
	terms        []string
	result       M
	events       []Event
	duringSearch func()
}

func (f *refillTransport) Offer(e Event) { f.events = append(f.events, e) }
func (f *refillTransport) SearchPlugin(ctx context.Context, plugin, term string) (M, error) {
	f.terms = append(f.terms, plugin+":"+term)
	if f.duringSearch != nil {
		f.duringSearch()
	}
	return f.result, nil
}

func refillSong(i int) M {
	return discoverySong(fmt.Sprintf("spotify:track:%022d", i), fmt.Sprintf("Track %d", i))
}

func refillHarness(t *testing.T) (*Server, *refillTransport, M) {
	h := newHarness(t, func(c *Config) { c.DisabledServices["tidal"] = true })
	s := h.server
	f := &refillTransport{result: searchFound(refillSong(9))}
	f.state = M{"status": "stop"}
	s.Live = f
	s.spotifyVibes.singles = mockSingles("Track 9")
	s.Engine.connected = true
	cfg := vibe.DefaultConfig()
	cfg.Genres = []string{"House"}
	cfg.Discovery = 1
	v := M{"session": s.SessionKey(), "startedAt": s.Wall(), "config": asM(cfg), "name": "Test House", "engine": asM(vibe.State{})}
	s.Engine.Save("vibe", v, "enabled", true, "mode", "waiting")
	return s, f, v
}

func TestSpotifyRefillThresholdAndHistory(t *testing.T) {
	s, f, v := refillHarness(t)
	ctx := context.Background()
	now := s.Clock()
	var cursor spotifyRefill
	var songs []M
	for i := range spotifyReserve {
		songs = append(songs, refillSong(i))
	}
	batch, err := s.spotifyGenreTracks(ctx, "house", searchFound(songs...))
	if err != nil {
		t.Fatal(err)
	}
	s.spotifyVibes.singles = mockSingles("Track 1")
	s.spotifyVibes.store("house", batch)
	s.refillSpotify(ctx, &cursor, now)
	if len(f.terms) != 0 {
		t.Fatal("refilled with eight left")
	}
	st := vibe.State{}
	st = st.Remember(batch[0].candidate, 0)
	s.Engine.Save("vibe", With(v, "engine", asM(st)))
	f.result = searchFound(refillSong(0), refillSong(1))
	s.refillSpotify(ctx, &cursor, now.Add(15*time.Second))
	if len(f.events) != 0 || len(f.terms) != 1 || f.terms[0] != `spop:artist:"The Halyards" track:"Track 1"` {
		t.Fatalf("duplicate batch: %v %v", f.events, f.terms)
	}
	s.spotifyVibes.singles = mockSingles("Track 8")
	f.result = searchFound(refillSong(8))
	s.refillSpotify(ctx, &cursor, now.Add(30*time.Second))
	if len(f.events) != 1 || f.events[0].Kind != "queue" || len(f.terms) != 2 || f.terms[1] != `spop:artist:"The Halyards" track:"Track 8"` {
		t.Fatalf("fresh batch: %v %v", f.events, f.terms)
	}
	s.refillSpotify(ctx, &cursor, now.Add(45*time.Second))
	if len(f.terms) != 2 {
		t.Fatal("continued after replenishing")
	}
}

func TestSpotifyRefillWakesEmptyStudio(t *testing.T) {
	s, f, _ := refillHarness(t)
	s.refillSpotify(context.Background(), &spotifyRefill{}, s.Clock())
	if len(f.events) != 1 || len(f.started) != 0 {
		t.Fatal("refill should only signal the scheduler")
	}
	if err := s.Engine.HandleEvent(f.events[0]); err != nil {
		t.Fatal(err)
	}
	if len(f.started) != 1 || f.started[0] != Str(refillSong(9), "uri") {
		t.Fatalf("dispatch: %v", f.started)
	}
}

func TestSpotifyRefillGuards(t *testing.T) {
	for _, scenario := range []string{"mixed", "paused", "disabled", "expired", "busy", "switched", "off during search", "cancelled"} {
		t.Run(scenario, func(t *testing.T) {
			s, f, v := refillHarness(t)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			want := 0
			switch scenario {
			case "mixed":
				s.Engine.Save("vibe", With(v, "config", With(Obj(v, "config"), "discovery", 0.75)))
			case "paused":
				s.Engine.Save("mode", "paused")
			case "disabled":
				s.Cfg.DisabledServices["spotify"] = true
			case "expired":
				s.Engine.Save("vibe", With(v, "session", "yesterday"))
			case "busy":
				s.spotifyVibes.slot <- struct{}{}
			case "switched":
				want = 1
				f.duringSearch = func() { s.Engine.Save("vibe", With(v, "startedAt", s.Wall()+1)) }
			case "off during search":
				want = 1
				f.duringSearch = func() { s.Cfg.DisabledServices["spotify"] = true }
			case "cancelled":
				want = 1
				f.duringSearch = cancel
			}
			s.refillSpotify(ctx, &spotifyRefill{}, s.Clock())
			if len(f.terms) != want || len(f.events) > 0 || len(s.spotifyVibes.all()) > 0 {
				t.Fatalf("unexpected search or result %v %v", f.terms, f.events)
			}
		})
	}
}

func TestSpotifyRefillBackoff(t *testing.T) {
	s, f, _ := refillHarness(t)
	f.result = searchFound()
	var cursor spotifyRefill
	now := s.Clock()
	for i := range 8 {
		s.refillSpotify(context.Background(), &cursor, now.Add(time.Duration(i)*15*time.Second))
	}
	if len(f.terms) != 4 {
		t.Fatalf("no backoff %v", f.terms)
	}
	s.refillSpotify(context.Background(), &cursor, now.Add(6*time.Minute))
	if len(f.terms) != 5 {
		t.Fatal("did not resume")
	}
	windows := map[string]bool{}
	for i := range 85 {
		windows[spotifyWindow(i, 2026)] = true
	}
	if len(windows) != 85 || !windows["2026"] || !windows["1950"] {
		t.Fatal(windows)
	}
}

func TestSpotifyRefillDelayedReply(t *testing.T) {
	s, f, _ := refillHarness(t)
	waiting, release, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	f.duringSearch = func() { close(waiting); <-release }
	go func() { defer close(done); s.refillSpotify(context.Background(), &spotifyRefill{}, s.Clock()) }()
	select {
	case <-waiting:
	case <-time.After(3 * time.Second):
		close(release)
		t.Fatal("search did not start")
	}
	// The engine can handle a change of vibe while a search is outstanding.
	s.refillSpotify(context.Background(), &spotifyRefill{}, s.Clock())
	s.Engine.Save("vibe", nil)
	close(release)
	<-done
	if len(f.events) != 0 || len(f.terms) != 1 || len(s.spotifyVibes.all()) > 0 {
		t.Fatal("late search was applied or repeated")
	}
}

func TestSpotifyRefillProviderFailure(t *testing.T) {
	s, _, _ := refillHarness(t)
	f := &delayedGenreSearch{release: make(chan struct{}), Transport: s.Live}
	close(f.release)
	s.spotifyVibes.singles = mockSingles("Late song")
	s.Live = f
	var r spotifyRefill
	now := s.Clock()
	s.refillSpotify(context.Background(), &r, now)
	s.refillSpotify(context.Background(), &r, now.Add(15*time.Second))
	if f.calls.Load() != 1 || r.next != 0 {
		t.Fatal("no error backoff")
	}
	s.refillSpotify(context.Background(), &r, now.Add(time.Minute))
	if f.calls.Load() != 2 || r.next != 1 || len(s.spotifyVibes.all()) != 1 {
		t.Fatal("failed to retry")
	}
}
