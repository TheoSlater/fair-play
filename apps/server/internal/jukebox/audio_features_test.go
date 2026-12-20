package jukebox

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/nexdynamic/fair-play/internal/providers/reccobeats"
	"github.com/pocketbase/dbx"
)

// fakeReccoBeats answers /v1/audio-features for the Spotify IDs and ISRCs it
// knows. An ISRC answers with two releases, as the real service does.
func fakeReccoBeats(t *testing.T, known map[string]string) (*reccobeats.Client, *[]string) {
	t.Helper()
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ids := r.URL.Query().Get("ids")
		asked = append(asked, ids)
		var rows []string
		for _, id := range strings.Split(ids, ",") {
			if row, ok := known[id]; ok {
				rows = append(rows, row)
				if reccobeats.ValidISRC(id) {
					rows = append(rows, strings.Replace(row, `"energy":`, `"energy":0.01,"x":`, 1))
				}
			}
		}
		w.Write([]byte(`{"content":[` + strings.Join(rows, ",") + `]}`))
	}))
	t.Cleanup(srv.Close)
	return reccobeats.New(reccobeats.Config{Origin: srv.URL, Wait: func(context.Context, time.Duration) error { return nil }}, nil), &asked
}

func (h *harness) features(key string) (featureRow, bool) {
	var row featureRow
	err := h.app.DB().NewQuery(`SELECT trackKey, source, sourceId, isrc, match, matchConfidence, tempo, pitchClass, mode, energy,
		danceability, valence, acousticness, liveness, instrumentalness, speechiness, loudness, status, checkedAt, expiresAt
		FROM audio_features WHERE trackKey = {:key}`).Bind(dbx.Params{"key": key}).One(&row)
	return row, err == nil
}

func TestAudioFeaturesFindTracksBySpotifyIDAndISRC(t *testing.T) {
	h := newHarness(t)
	keys, err := h.server.addTracks(h.app, []M{
		{"service": "spop", "uri": "spotify:track:0VjIjW4GlUZAMYd2vXMi3b", "title": "Lights", "artist": "Someone", "duration": 200.0},
		{"service": "spop", "uri": "spotify:track:4uLU6hMCjMI75M1A2tKUQC", "title": "Unknown here", "artist": "Nobody", "duration": 180.0},
		{"service": "ytmusic", "uri": "ytmusic/song@abc", "title": "Video only", "artist": "Somebody", "duration": 210.0},
	}, "", true)
	if err != nil || len(keys) != 3 {
		t.Fatal(keys, err)
	}
	spotifyKey, missingKey, youtubeKey := keys[0], keys[1], keys[2]
	tidalKey := h.shelve("tidal://song/1001", "House")
	// TIDAL gave this track an ISRC but no audio analysis.
	if err := h.server.saveProfile(profileRow{Key: tidalKey, Source: "tidal", SourceID: "1001", ISRC: "GBAAA2400001", Status: "ok",
		Popularity: 0.4, CheckedAt: h.server.Wall(), ExpiresAt: h.server.Wall() + 3600}); err != nil {
		t.Fatal(err)
	}
	client, asked := fakeReccoBeats(t, map[string]string{
		"0VjIjW4GlUZAMYd2vXMi3b": `{"href":"https://open.spotify.com/track/0VjIjW4GlUZAMYd2vXMi3b","isrc":"USUG11904206","tempo":171.0,
			"key":1,"mode":1,"energy":0.73,"danceability":0.51,"valence":0.33,"acousticness":0.01,"liveness":0.09,"instrumentalness":0,
			"speechiness":0.06,"loudness":-5.9}`,
		"GBAAA2400001": `{"href":"https://open.spotify.com/track/1osaeyoush18TPCnoCf0ZK","isrc":"GBAAA2400001","tempo":122.0,
			"key":3,"mode":0,"energy":0.6,"danceability":0.8,"valence":0.7,"acousticness":0.2,"liveness":0.1,"instrumentalness":0.5}`,
	})
	h.server.features = client
	if more, err := h.server.featureBatch(context.Background()); err != nil || !more {
		t.Fatal(more, err)
	}
	if len(*asked) != 2 {
		t.Fatalf("requests = %v", *asked)
	}
	row, ok := h.features(spotifyKey)
	if !ok || row.Status != "ok" || row.Match != "uri" || row.Confidence != 1 || row.Tempo != 171 || row.Energy != 0.73 ||
		row.SourceID != "0VjIjW4GlUZAMYd2vXMi3b" || row.ISRC != "USUG11904206" || row.ExpiresAt <= h.server.Wall() {
		t.Fatalf("spotify = %+v %v", row, ok)
	}
	if k := row.musicalKey(); k == nil || k.CamelotCode() != "3B" {
		t.Fatalf("key = %v", k)
	}
	// The first release of an ISRC stands for the recording.
	row, ok = h.features(tidalKey)
	if !ok || row.Status != "ok" || row.Match != "isrc" || row.Confidence != 0.95 || row.Energy != 0.6 || row.Tempo != 122 {
		t.Fatalf("isrc = %+v %v", row, ok)
	}
	if k := row.musicalKey(); k == nil || k.CamelotCode() != "2A" {
		t.Fatalf("isrc key = %v", k)
	}
	if row, ok := h.features(missingKey); !ok || row.Status != "none" || row.Match != "uri" {
		t.Fatalf("unknown = %+v %v", row, ok)
	}
	if row, ok := h.features(youtubeKey); !ok || row.Status != "none" || row.Match != "" ||
		row.ExpiresAt > h.server.Wall()+featuresNoIDWait.Seconds()+1 {
		t.Fatalf("no id = %+v %v", row, ok)
	}
	// Nothing is due until something changes.
	if jobs, err := h.server.featureJobs(10); err != nil || len(jobs) != 0 {
		t.Fatalf("still due: %+v %v", jobs, err)
	}
	// An ISRC arriving for the YouTube track makes it due at once.
	if err := h.server.saveProfile(profileRow{Key: youtubeKey, Source: "tidal", ISRC: "GBAAA2400002", Status: "ok", Popularity: -1,
		CheckedAt: h.server.Wall(), ExpiresAt: h.server.Wall() + 3600}); err != nil {
		t.Fatal(err)
	}
	if jobs, err := h.server.featureJobs(10); err != nil || len(jobs) != 1 || jobs[0].Key != youtubeKey {
		t.Fatalf("due after ISRC: %+v %v", jobs, err)
	}

	// The engine sees measured tempo, key and sound.
	set, err := h.server.vibeCandidates(false)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range set.pool {
		if c.Key == spotifyKey && (c.Audio == nil || c.Audio.Energy != 0.73 || c.Tempo != 171 || c.MusicalKey == nil) {
			t.Fatalf("candidate = %+v", c)
		}
		if c.Key == missingKey && c.Audio != nil {
			t.Fatalf("unknown track has audio: %+v", c)
		}
	}
	if set.featured != 2 {
		t.Fatalf("featured = %d", set.featured)
	}
}
