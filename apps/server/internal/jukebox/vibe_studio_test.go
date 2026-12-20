package jukebox

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/nexdynamic/fair-play/internal/providers/tidal"
	"github.com/nexdynamic/fair-play/internal/vibe"
	"github.com/pocketbase/dbx"
)

// fakeTidal answers /tracks for the IDs it knows, with a tempo and key each.
func fakeTidal(t *testing.T, known map[string]string) *tidal.Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			w.Write([]byte(`{"access_token":"tok","expires_in":86400}`))
			return
		}
		var data []string
		for _, id := range r.URL.Query()["filter[id]"] {
			if attrs, ok := known[id]; ok {
				data = append(data, `{"id":"`+id+`","type":"tracks","attributes":`+attrs+`}`)
			}
		}
		w.Write([]byte(`{"data":[` + strings.Join(data, ",") + `]}`))
	}))
	t.Cleanup(srv.Close)
	return tidal.New(tidal.Config{ClientID: "id", ClientSecret: "secret", Origin: srv.URL, AuthURL: srv.URL + "/token",
		Wait: func(context.Context, time.Duration) error { return nil }}, nil)
}

func (h *harness) profile(key string) (profileRow, bool) {
	var row profileRow
	err := h.app.DB().NewQuery(`SELECT trackKey, source, sourceId, isrc, match, matchConfidence, bpm, musicalKey, keyScale,
		tones, popularity, status, checkedAt, expiresAt FROM recording_profiles WHERE trackKey = {:key}`).
		Bind(dbx.Params{"key": key}).One(&row)
	return row, err == nil
}

func TestProfilesReadTidalTracksWithinTheirScope(t *testing.T) {
	h := newHarness(t)
	tidalKey := h.shelve("tidal://song/1001", "House")
	keys, err := h.server.addTracks(h.app, []M{{"service": "spop", "uri": "spotify:track:4uLU6hMCjMI75M1A2tKUQC", "title": "Elsewhere", "artist": "Someone", "duration": 200.0}}, "", true)
	if err != nil || len(keys) != 1 {
		t.Fatal(keys, err)
	}
	otherKey := keys[0]
	h.server.tidal = fakeTidal(t, map[string]string{
		"1001": `{"title":"x","isrc":"GBAAA2400001","bpm":122.4,"key":"Eb","keyScale":"MINOR","toneTags":["Groovy"],"popularity":0.3}`,
	})
	h.server.Cfg.Tidal.Scope = "tidal"
	if _, err := h.server.profileBatch(context.Background()); err != nil {
		t.Fatal(err)
	}
	row, ok := h.profile(tidalKey)
	if !ok || row.Status != "ok" || row.BPM != 122.4 || row.MusicalKey != "Eb" || row.KeyScale != "MINOR" || row.ISRC != "GBAAA2400001" ||
		row.Match != "uri" || row.Confidence != 1 || row.Tones != `["Groovy"]` || row.ExpiresAt <= h.server.Wall() {
		t.Fatalf("tidal profile = %+v %v", row, ok)
	}
	if k := row.musicalKey(); k == nil || k.CamelotCode() != "2A" {
		t.Fatalf("key = %v", k)
	}
	// Under the default scope a track from another service isn't described by TIDAL.
	if other, ok := h.profile(otherKey); !ok || other.Status != "none" || other.Source != "" {
		t.Fatalf("other-service profile = %+v %v", other, ok)
	}
	// Readings past their expiry are deleted, whether or not TIDAL is configured.
	h.server.tidal = nil
	if _, err := h.app.DB().NewQuery(`UPDATE recording_profiles SET expiresAt = 1 WHERE trackKey = {:key}`).
		Bind(dbx.Params{"key": tidalKey}).Execute(); err != nil {
		t.Fatal(err)
	}
	if err := h.server.purgeExpiredProfiles(); err != nil {
		t.Fatal(err)
	}
	if _, ok := h.profile(tidalKey); ok {
		t.Fatal("an expired TIDAL reading was kept")
	}
}

func TestMatchConfidenceKeepsVersionsApart(t *testing.T) {
	ours := M{"title": "Night Ferry", "artist": "The Halyards", "duration": 274.0}
	cases := []struct {
		r    tidal.Track
		want bool
	}{
		{tidal.Track{Title: "Night Ferry", Artists: []string{"The Halyards"}, Duration: 275}, true},
		{tidal.Track{Title: "Night Ferry", Version: "Extended Remix", Artists: []string{"The Halyards"}, Duration: 275}, false},
		{tidal.Track{Title: "Night Ferry (Live)", Artists: []string{"The Halyards"}, Duration: 275}, false},
		{tidal.Track{Title: "Night Ferry", Artists: []string{"Someone Else"}, Duration: 274}, false},
		{tidal.Track{Title: "Night Ferry", Artists: []string{"The Halyards"}, Duration: 330}, false},
	}
	for _, c := range cases {
		if got := matchConfidence(ours, c.r) >= searchConfidence; got != c.want {
			t.Errorf("%+v: match %v, want %v", c.r, got, c.want)
		}
	}
}

// describe gives a library track a musical profile as if TIDAL had read it.
func (h *harness) describe(key string, bpm float64, tonic, scale string) {
	h.t.Helper()
	if err := h.server.saveProfile(profileRow{Key: key, Source: "tidal", Match: "uri", Confidence: 1, BPM: bpm, MusicalKey: tonic,
		KeyScale: scale, Popularity: -1, Status: "ok", CheckedAt: h.server.Wall(), ExpiresAt: h.server.Wall() + 3600}); err != nil {
		h.t.Fatal(err)
	}
}

func (h *harness) studioHistory() []vibe.Played {
	_, st := vibeState(Obj(h.server.Engine.Snapshot(), "vibe"))
	if st.History == nil {
		raw, _ := json.Marshal(Obj(h.server.Engine.state, "vibe")["engine"])
		_ = json.Unmarshal(raw, &st)
	}
	return st.History
}

func TestStudioVibePlaysTracksThatFitAndRemembersTheSession(t *testing.T) {
	h, _, _ := liveHarness(t, false)
	alex, _ := h.join("Alex")
	fits := map[string]bool{"tidal://song/1001": true, "tidal://song/1002": true, "tidal://song/1003": true}
	h.describe(h.shelve("tidal://song/1001", "House"), 120, "A", "MINOR")
	h.describe(h.shelve("tidal://song/1002", "House"), 121, "C", "MAJOR")
	h.describe(h.shelve("tidal://song/1003", "House"), 119, "E", "MINOR")
	h.describe(h.shelve("tidal://song/2001", "House"), 170, "F", "MINOR")
	h.describe(h.shelve("tidal://song/2002", "House"), 85, "B", "MAJOR")
	cfg := M{"tempo": M{"target": 120, "tolerance": 3}, "harmonic": 0.8, "variety": 0, "progression": M{"kind": "steady"}}

	preview := h.post("/api/vibe-studio/preview", alex, M{"config": cfg})
	if preview.Status != 200 || len(List(preview.Body, "sample")) == 0 {
		t.Fatalf("preview: %+v", preview)
	}
	first := List(preview.Body, "sample")[0].(M)
	if Num(first, "tempo") < 118 || Num(first, "tempo") > 122 || Str(first, "camelot") == "" {
		t.Fatalf("preview leads with %v", first)
	}

	if r := h.post("/api/vibe-studio/play", alex, M{"config": cfg, "name": "Warm house"}); r.Status != 200 ||
		Str(Obj(Obj(r.Body, "playback"), "vibe"), "name") != "Warm house" {
		t.Fatalf("play: %+v", r)
	}
	eventually(t, func() bool { return fits[h.currentURI()] && h.playbackMode() == "playing" })
	if n := len(h.studioHistory()); n != 1 {
		t.Fatalf("history after one pick = %d", n)
	}
	finish()
	eventually(t, func() bool {
		return len(h.studioHistory()) >= 2 && fits[h.currentURI()] && h.playbackMode() == "playing"
	})

	// A skip is remembered against the track.
	skipped := Str(Obj(h.server.Engine.Snapshot(), "current"), "vibeKey")
	before := len(h.studioHistory())
	if r := h.post("/api/playback", alex, M{"action": "next"}); r.Status != 200 {
		t.Fatalf("next: %+v", r)
	}
	eventually(t, func() bool { return len(h.studioHistory()) > before })
	marked := false
	for _, p := range h.studioHistory() {
		if p.Key == skipped && p.Skipped {
			marked = true
		}
	}
	if !marked {
		t.Fatalf("skip not remembered: %+v", h.studioHistory())
	}

	// The public snapshot shows the vibe's name, not its session.
	if vibe := Obj(Obj(h.get("/api/queue", "").Body, "playback"), "vibe"); Has(vibe, "engine") || Has(vibe, "config") {
		t.Fatalf("public vibe leaks state: %v", vibe)
	}
}

func TestStudioGenreFilterWithDiscovery(t *testing.T) {
	h, _, _ := liveHarnessWith(t, false, func(s *Server) { s.tidal = fakeTidal(t, nil) })
	alex, _ := h.join("Alex")

	const matchingURI = "tidal://song/1001"
	const discoveryURI = "tidal://song/3001"
	// The genre index expands this subgenre to Drum & Bass.
	matching := h.shelve(matchingURI, "Liquid Drum & Bass")
	h.describe(matching, 155, "A", "MINOR")
	h.describe(h.shelve("tidal://song/2001", "House"), 171, "A", "MINOR")
	discoveryKey := likeIdentityKey(discoveryURI, "tidal")
	now := time.Now()
	h.server.vibeDiscovery.seeds = map[string]time.Time{"1001": now, "3001": now}
	h.server.vibeDiscovery.tracks = map[string]discovered{
		discoveryKey: {
			// A perfect tempo and feel match, but no tags, as in TIDAL Discovery.
			candidate: vibe.Candidate{Key: discoveryKey, Title: "Midas", Artist: "Maribou State",
				Tempo: 171, Audio: &vibe.Audio{Energy: 0.95}, Popularity: 1, Confidence: 1, Genres: map[string]bool{}},
			at:    now,
			track: M{"duration": 200.0, "uri": discoveryURI, "service": "tidal", "title": "Midas", "artist": "Maribou State"},
		},
	}

	cfg := M{"genres": []string{"Drum & Bass"}, "discovery": 0.5,
		"tempo": M{"target": 171, "tolerance": 2}, "feel": M{"energy": 0.95}}
	preview := h.post("/api/vibe-studio/preview", alex, M{"config": cfg})
	sample := List(preview.Body, "sample")
	if preview.Status != 200 || Num(preview.Body, "eligible") != 1 || Num(Obj(preview.Body, "rejected"), "genre") != 2 ||
		len(sample) != 1 || Str(sample[0].(M), "key") != matching {
		t.Fatalf("Drum & Bass preview should show only the matching subgenre: %+v", preview)
	}
	if r := h.post("/api/vibe-studio/play", alex, M{"config": cfg, "name": "Intense Drum & Bass"}); r.Status != 200 {
		t.Fatalf("start Drum & Bass: %+v", r)
	}
	eventually(t, func() bool { return h.currentURI() == matchingURI && h.playbackMode() == "playing" })
	finish()
	eventually(t, func() bool {
		state := h.server.Engine.Snapshot()
		return Str(state, "mode") == "waiting" &&
			Str(state, "message") == "Nothing in Intense Drum & Bass can play right now." &&
			Obj(state, "current") == nil
	})

	// New only isolates the cached discovery so the play assertion is deterministic.
	newOnly := With(cfg, "discovery", 1.0)
	empty := h.post("/api/vibe-studio/preview", alex, M{"config": newOnly})
	if empty.Status != 200 || Num(empty.Body, "eligible") != 0 || len(List(empty.Body, "sample")) != 0 {
		t.Fatalf("Drum & Bass preview without matching discoveries should be empty: %+v", empty)
	}
	anyGenre := With(newOnly, "genres", nil)
	anyPreview := h.post("/api/vibe-studio/preview", alex, M{"config": anyGenre})
	sample = List(anyPreview.Body, "sample")
	if anyPreview.Status != 200 || Num(anyPreview.Body, "eligible") != 1 ||
		len(sample) != 1 || Str(sample[0].(M), "key") != discoveryKey {
		t.Fatalf("Any genre preview should include the untagged discovery: %+v", anyPreview)
	}
	if r := h.post("/api/vibe-studio/play", alex, M{"config": anyGenre, "name": "Any genre"}); r.Status != 200 {
		t.Fatalf("start Any genre: %+v", r)
	}
	eventually(t, func() bool { return h.currentURI() == discoveryURI && h.playbackMode() == "playing" })
}

func TestSavedVibesBelongToTheirOwner(t *testing.T) {
	h := newHarness(t)
	alex, _ := h.join("Alex")
	bea, _ := h.join("Bea")
	r := h.post("/api/vibe-studio/save", alex, M{"name": "Sunday morning", "config": M{"moods": []any{"relaxed"}, "harmonic": 0.3}})
	if r.Status != 200 || len(List(r.Body, "saved")) != 1 {
		t.Fatalf("save: %+v", r)
	}
	id := Str(r.Body, "id")
	if r := h.post("/api/vibe-studio/save", alex, M{"name": "", "config": M{}}); r.Status != 400 {
		t.Fatalf("unnamed vibe saved: %+v", r)
	}
	if r := h.post("/api/vibe-studio/save", alex, M{"name": "Bad", "config": M{"progression": M{"kind": "spiral"}}}); r.Status != 400 {
		t.Fatalf("invalid vibe saved: %+v", r)
	}
	if r := h.post("/api/vibe-studio/delete", bea, M{"id": id}); r.Status != 400 {
		t.Fatalf("someone else deleted it: %+v", r)
	}
	if r := h.post("/api/vibe-studio/save", bea, M{"id": id, "name": "Mine now", "config": M{}}); r.Status != 400 {
		t.Fatalf("someone else renamed it: %+v", r)
	}
	if got := h.get("/api/vibe-studio", bea); got.Status != 200 || len(List(got.Body, "saved")) != 0 {
		t.Fatalf("bea sees alex's vibes: %+v", got.Body["saved"])
	}
	got := h.get("/api/vibe-studio", alex)
	saved := List(got.Body, "saved")
	if len(saved) != 1 || Str(saved[0].(M), "name") != "Sunday morning" || Obj(got.Body, "options") == nil {
		t.Fatalf("studio: %+v", got.Body)
	}
	if r := h.post("/api/vibe-studio/delete", alex, M{"id": id}); r.Status != 200 || len(List(r.Body, "saved")) != 0 {
		t.Fatalf("delete: %+v", r)
	}
}
