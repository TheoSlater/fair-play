package jukebox

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nexdynamic/fair-play/internal/devmock"
	"github.com/nexdynamic/fair-play/internal/providers/discogs"
	"github.com/nexdynamic/fair-play/internal/vibe"
)

func discoverySong(uri, title string) M {
	return M{"duration": 200.0, "service": "spop", "type": "song", "uri": uri, "title": title, "artist": "The Halyards"}
}

func mockSingles(titles ...string) func(context.Context, string, string) ([]discogs.Single, error) {
	return func(context.Context, string, string) ([]discogs.Single, error) {
		var result []discogs.Single
		for _, title := range titles {
			result = append(result, discogs.Single{Artist: "The Halyards", Title: title})
		}
		return result, nil
	}
}

func TestSpotifyOnlyStudio(t *testing.T) {
	h := newHarness(t, func(c *Config) { c.DisabledServices["tidal"] = true })
	token, _ := h.join("Alex")
	s := h.server
	fake := &searchOnly{found: searchFound(
		discoverySong(devmock.SpotifySeed, "New song"),
		discoverySong(devmock.SpotifyRadio[0], "Old song - Remastered"),
		discoverySong(devmock.SpotifyRadio[1], "Renamed song"),
		discoverySong("spotify:album:4uLU6hMCjMI75M1A2tKUQC", "Album"),
	)}
	s.Live = fake
	s.spotifyVibes.singles = mockSingles("New song", "Old song - Remastered", "Renamed song")
	id := strings.TrimPrefix(devmock.SpotifySeed, "spotify:track:")
	s.features, _ = fakeReccoBeats(t, map[string]string{id: `{"href":"https://open.spotify.com/track/` + id + `","tempo":123,"key":1,"mode":1,"energy":0.73,"danceability":0.51,"valence":0.33,"acousticness":0.01,"liveness":0.09,"instrumentalness":0,"speechiness":0.06,"loudness":-5.9}`})
	if _, err := h.app.DB().NewQuery(`INSERT INTO plays (id,trackKey,track,startedAt) VALUES
 ('oldtidal','tidal', '{"title":"Old song","artist":"The Halyards","service":"tidal"}',1),
 ('oldspotify',{:known},'{}',2)`).Bind(map[string]any{"known": likeIdentityKey(devmock.SpotifyRadio[1], "spop")}).Execute(); err != nil {
		t.Fatal(err)
	}
	options := h.get("/api/vibe-studio", token)
	if !Bool(Obj(Obj(options.Body, "options"), "discovery"), "spotify") {
		t.Fatalf("missing control: %v", options.Status)
	}
	cfg := M{"genres": []string{"House"}, "discovery": 1.0}
	preview := func(cfg M) M {
		r := h.post("/api/vibe-studio/preview", token, M{"config": cfg})
		if r.Status != 200 {
			t.Fatalf("preview: %v", r)
		}
		return r.Body
	}
	preview(With(cfg, "discovery", 0))
	if len(fake.terms) != 0 {
		t.Fatal("Library searched Spotify")
	}
	for range 2 {
		p := preview(cfg)
		if Num(p, "eligible") != 1 || Num(p, "profiled") != 1 || Num(List(p, "sample")[0].(M), "energy") != 0.73 || Str(List(p, "sample")[0].(M), "title") != "New song" {
			t.Fatalf("preview %v, searches %v", p, fake.terms)
		}
	}
	if len(fake.terms) != 2 || fake.terms[0] != `spop:artist:"The Halyards" track:"New song"` {
		t.Fatal(fake.terms)
	}
	track, _, _, err := s.pickStudioTrack(M{"config": Normalise(cfg), "startedAt": s.Wall()})
	if err != nil || Str(track, "uri") != devmock.SpotifySeed || len(fake.terms) != 2 {
		t.Fatalf("pick: %v %v", track, err)
	}
	fake.found = searchFound()
	if Num(preview(With(cfg, "genres", []string{"Jazz"})), "eligible") != 0 {
		t.Fatal("House leaked into Jazz")
	}
	if _, err := h.app.DB().NewQuery(`INSERT INTO plays (id,trackKey,track,startedAt) VALUES ('played',{:key},'{}',3)`).Bind(map[string]any{"key": likeIdentityKey(devmock.SpotifySeed, "spop")}).Execute(); err != nil {
		t.Fatal(err)
	}
	if Num(preview(cfg), "eligible") != 0 {
		t.Fatal("played discovery came back")
	}
	s.Cfg.DisabledServices["spotify"] = true
	if s.discoveryPlayable() || Num(preview(With(cfg, "genres", []string{"Rock"})), "eligible") != 0 || len(fake.terms) != 4 {
		t.Fatal("disabled source used")
	}
}

type delayedGenreSearch struct {
	Transport
	calls   atomic.Int32
	release chan struct{}
}

func (f *delayedGenreSearch) SearchPlugin(ctx context.Context, plugin, term string) (M, error) {
	if f.calls.Add(1) == 1 {
		return nil, errors.New("unavailable")
	}
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-f.release:
		return searchFound(discoverySong(devmock.SpotifySeed, "Late song")), nil
	}
}

func TestStudioSlowSpotifyAndRetry(t *testing.T) {
	h := newHarness(t)
	f := &delayedGenreSearch{release: make(chan struct{})}
	s := h.server
	s.Live = f
	s.spotifyVibes.singles = mockSingles("Late song")
	cfg := vibe.Config{Genres: []string{"House"}, Discovery: 1}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if s.prepareSpotify(ctx, cfg) {
		t.Fatal("failed search reported success")
	}
	done := make(chan bool, 3)
	for range 3 {
		go func() { done <- s.prepareSpotify(ctx, cfg) }()
	}
	eventually(t, func() bool { return f.calls.Load() == 2 })
	// A delayed search cannot hold the lock the playback engine needs.
	if _, err := s.vibeCandidates(true); err != nil {
		t.Fatal(err)
	}
	close(f.release)
	for range 3 {
		if !<-done {
			t.Fatal("retry failed")
		}
	}
	if f.calls.Load() != 2 || len(s.spotifyVibes.all()) != 1 {
		t.Fatal("overlapping previews repeated a search")
	}
}

func TestVerifiedDiscoveryRecordings(t *testing.T) {
	s := newHarness(t).server
	const clip = "3VyhKbnEF4VQurk0hdbEH5"
	const full = "5QFKSp85LlOERXi3vXCN2j"
	s.features, _ = fakeReccoBeats(t, map[string]string{
		clip: `{"href":"https://open.spotify.com/track/` + clip + `","durationMs":25302}`,
		full: `{"href":"https://open.spotify.com/track/` + full + `","durationMs":327000}`,
	})
	unknown := func(id string) M { return With(discoverySong("spotify:track:"+id, "Test"), "duration", 0.0) }
	got, err := s.checkSpotifyLengths(context.Background(), []M{unknown(clip), unknown(full), unknown("0Bb4OI5kQmvHnlqU5MwJoR")})
	if err != nil || len(got) != 1 || Num(got[0], "duration") != 327 || Str(got[0], "uri") != "spotify:track:"+full {
		t.Fatalf("verified: %v %v", got, err)
	}
	song := discoverySong(devmock.SpotifySeed, "Test")
	if !discoverySongOK(With(song, "duration", 120.0)) || discoverySongOK(With(song, "duration", 119.0)) {
		t.Fatal("minimum length")
	}
	for _, title := range []string{"Intro", "Interlude", "Test - Audio Log", "Test (Mixed)", "Continuous DJ Mix", "Outro"} {
		if discoverySongOK(With(song, "title", title)) || discoverySongOK(With(song, "album", title)) {
			t.Errorf("accepted %q", title)
		}
	}
	single := discogs.Single{Artist: "The Halyards", Title: "Test"}
	if !sameSingle(song, single) || sameSingle(With(song, "artist", "Other"), single) || sameSingle(With(song, "title", "Test (Metal Remix)"), single) {
		t.Fatal("single matching")
	}
}
