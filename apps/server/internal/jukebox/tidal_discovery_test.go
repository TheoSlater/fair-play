package jukebox

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/nexdynamic/fair-play/internal/devmock"
	"github.com/nexdynamic/fair-play/internal/providers/tidal"
)

// tidalCatalogue fakes TIDAL's REST API: similar tracks for one seed, and track attributes by ID.
func tidalCatalogue(t *testing.T, similar map[string][]string, tracks map[string]string) *tidal.Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			w.Write([]byte(`{"access_token":"tok","expires_in":86400}`))
			return
		}
		var data []string
		if rest, ok := strings.CutPrefix(r.URL.Path, "/tracks/"); ok && strings.HasSuffix(rest, "/relationships/similarTracks") {
			for _, id := range similar[strings.TrimSuffix(rest, "/relationships/similarTracks")] {
				data = append(data, `{"id":"`+id+`","type":"tracks"}`)
			}
		} else {
			for _, id := range r.URL.Query()["filter[id]"] {
				if attrs, ok := tracks[id]; ok {
					data = append(data, `{"id":"`+id+`","type":"tracks","attributes":`+attrs+
						`,"relationships":{"artists":{"data":[{"id":"a1","type":"artists"}]}}}`)
				}
			}
		}
		w.Write([]byte(`{"data":[` + strings.Join(data, ",") + `],"included":[{"id":"a1","type":"artists","attributes":{"name":"The Halyards"}}]}`))
	}))
	t.Cleanup(srv.Close)
	return tidal.New(tidal.Config{ClientID: "id", ClientSecret: "secret", Origin: srv.URL, AuthURL: srv.URL + "/token",
		Wait: func(context.Context, time.Duration) error { return nil }}, nil)
}

func waitDiscovery(t *testing.T, s *Server) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		s.vibeDiscovery.mu.Lock()
		busy := s.vibeDiscovery.busy
		s.vibeDiscovery.mu.Unlock()
		if !busy {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("discovery didn't finish")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestTidalDiscoveryPlaysElsewhereWithTidalOff(t *testing.T) {
	h := newHarness(t, func(c *Config) {
		c.DisabledServices = map[string]bool{"tidal": true, "ytmusic": true, "soundcloud": true}
	})
	s := h.server
	// Cross-service use of TIDAL's suggestions needs the linked (or all) scope.
	s.Cfg.Tidal.Scope = "linked"
	s.tidal = tidalCatalogue(t, map[string][]string{"100": {"201", "202"}}, map[string]string{
		"201": `{"title":"Harbour Lights","isrc":"GBAAA2400001","duration":"PT3M30S","popularity":0.6}`,
		"202": `{"title":"Only On Tidal","isrc":"GBAAA2400002","duration":"PT4M","popularity":0.9}`,
	})
	s.features, _ = fakeReccoBeats(t, map[string]string{"GBAAA2400001": `{"isrc":"GBAAA2400001","tempo":118,"key":9,"mode":0,"energy":0.42,"danceability":0.71,"valence":0.55,"acousticness":0.3,"liveness":0.1,"instrumentalness":0,"speechiness":0.05,"loudness":-8}`})
	fake := &searchOnly{found: searchFound(M{"type": "song", "service": "spop", "uri": devmock.SpotifySeed, "title": "Harbour Lights", "artist": "The Halyards", "duration": 211.0})}
	s.Live = fake

	// A library track played from Spotify seeds TIDAL through its profile.
	if _, err := h.app.DB().NewQuery(`INSERT INTO recording_profiles (id, trackKey, source, sourceId, status) VALUES ('p1', 'lib', 'tidal', '100', 'ok')`).Execute(); err != nil {
		t.Fatal(err)
	}
	seed := s.tidalSeed("lib", M{"service": "spop", "uri": "spotify:track:x"})
	if seed != "100" {
		t.Fatalf("seed = %q", seed)
	}
	if !s.discoveryPlayable() {
		t.Fatal("TIDAL's catalogue should be usable with TIDAL off and Spotify on")
	}
	s.discover([]string{seed})
	waitDiscovery(t, s)

	got := s.tidalDiscoveries()
	if len(got) != 1 {
		t.Fatalf("discoveries = %+v (searches %v)", got, fake.terms)
	}
	d := got[0]
	if Str(d.track, "uri") != devmock.SpotifySeed || d.candidate.Key != likeIdentityKey(devmock.SpotifySeed, "spop") {
		t.Fatalf("not playing from Spotify: %v", d.track)
	}
	if d.candidate.Tempo != 118 || d.candidate.Audio == nil || d.candidate.Audio.Energy != 0.42 || d.candidate.MusicalKey == nil {
		t.Fatalf("ReccoBeats readings missing: %+v", d.candidate)
	}

	// With TIDAL back on, the same suggestion plays from TIDAL again.
	delete(s.Cfg.DisabledServices, "tidal")
	got = s.tidalDiscoveries()
	if len(got) != 2 || !strings.HasPrefix(Str(got[0].track, "uri"), "tidal://song/") {
		t.Fatalf("with TIDAL on: %+v", got)
	}
}

func TestTidalDiscoveryStaysOnTidalByDefault(t *testing.T) {
	// Without TIDAL's approval for cross-service use (the default scope),
	// TIDAL's suggestions only play from TIDAL.
	h := newHarness(t, func(c *Config) {
		c.DisabledServices = map[string]bool{"tidal": true, "ytmusic": true, "soundcloud": true}
	})
	s := h.server
	s.tidal = tidalCatalogue(t, nil, nil)
	s.Live = &searchOnly{found: searchFound()}
	if s.tidalDiscoveryPlayable() {
		t.Fatal("TIDAL's suggestions were offered on Spotify without the linked scope")
	}
	delete(s.Cfg.DisabledServices, "tidal")
	if !s.tidalDiscoveryPlayable() {
		t.Fatal("TIDAL's suggestions should play on TIDAL")
	}
}

func TestTidalDiscoveryNeedsSomewhereToPlay(t *testing.T) {
	h := newHarness(t, func(c *Config) {
		c.DisabledServices = map[string]bool{"tidal": true, "spotify": true, "spop": true, "ytmusic": true, "soundcloud": true}
	})
	s := h.server
	s.tidal = tidalCatalogue(t, nil, nil)
	if s.tidalDiscoveryPlayable() {
		t.Fatal("nothing can play TIDAL's suggestions")
	}
}
