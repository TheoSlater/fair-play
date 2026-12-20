package jukebox

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nexdynamic/fair-play/internal/devmock"
	"github.com/nexdynamic/fair-play/internal/providers/discogs"
	"github.com/nexdynamic/fair-play/internal/providers/listenbrainz"
	"github.com/pocketbase/dbx"
)

func TestDiscogsEnrichmentPrefersExactReleaseAndFallsBack(t *testing.T) {
	host := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/database/search":
			if r.URL.Query().Get("artist") != "DJ Koze" {
				fmt.Fprint(w, `{"results":[]}`)
				return
			}
			fmt.Fprint(w, `{"results":[{"id":1,"title":"DJ Koze - Pick Up"}]}`)
		case "/releases/1":
			fmt.Fprint(w, `{"title":"Pick Up","artists":[{"name":"DJ Koze"}],"styles":["Disco"],
				"tracklist":[{"position":"1","title":"Pick Up"}]}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(host.Close)
	brainz := httptest.NewServer(&devmock.ListenBrainz{})
	t.Cleanup(brainz.Close)
	h := newHarness(t, func(cfg *Config) {
		cfg.Discogs = discogs.Config{Token: "example", Origin: host.URL}
		cfg.ListenBrainz = listenbrainz.Config{Token: "example", Origin: brainz.URL}
	})
	token := Str(h.signIn("", "dev-priya").Body, "token")
	for i, track := range []M{
		With(song(1, "DJ Koze"), "title", "Pick Up", "album", "Pick Up"),
		song(2, "Marlow Vance"),
		song(3, "Another Artist"),
	} {
		if res := h.post("/api/library/tracks", token, M{"track": track}); res.Status != http.StatusOK {
			t.Fatalf("add track %d: %v", i, res)
		}
	}
	if _, err := h.app.DB().NewQuery(`UPDATE library_tracks SET enrichment = 'none', tagRules = 2,
		genreEdited = (json_extract(track,'$.artist') = 'Another Artist')`).Execute(); err != nil {
		t.Fatal(err)
	}
	h.server.startDiscogs()
	h.server.startListenBrainz()
	if h.server.discogs == nil {
		t.Fatal("Discogs client did not start")
	}

	if _, genres, source, err := h.server.findGenres(context.Background(), M{"artist": "DJ Koze", "title": "Pick Up", "album": "Pick Up"}, false); err != nil || !slices.Equal(genres, []string{"Disco"}) || source != "https://www.discogs.com/release/1" {
		t.Fatalf("exact result: %v, %v", genres, err)
	}

	type state struct {
		Artist     string `db:"artist"`
		Status     string `db:"enrichment"`
		Rules      int    `db:"tagRules"`
		Genres     string `db:"genres"`
		DiscogsURL string `db:"discogsUrl"`
	}
	get := func() map[string]state {
		t.Helper()
		var rows []state
		if err := h.app.DB().NewQuery(`SELECT json_extract(track, '$.artist') AS artist, enrichment, tagRules, genres, discogsUrl FROM library_tracks`).All(&rows); err != nil {
			t.Fatal(err)
		}
		states := map[string]state{}
		for _, row := range rows {
			states[row.Artist] = row
		}
		return states
	}
	states := get()
	if states["DJ Koze"].Status != "retag" || states["Another Artist"].Status != "none" {
		t.Fatalf("backfill selection: %v", states)
	}
	if _, err := h.app.DB().NewQuery(`UPDATE library_tracks SET addedAt = 0 WHERE json_extract(track,'$.artist') = 'DJ Koze'`).Execute(); err != nil {
		t.Fatal(err)
	}
	// Discogs tags one track and hands the other to ListenBrainz, which runs
	// once Discogs has nothing left.
	for range 3 {
		if more, err := h.server.enrichNext(context.Background()); err != nil || !more {
			t.Fatalf("enrichment: %t, %v", more, err)
		}
	}
	states = get()
	if row := states["DJ Koze"]; row.Status != "done" || row.Rules != discogsTagRules || !strings.Contains(row.Genres, "Disco") || row.DiscogsURL != "https://www.discogs.com/release/1" {
		t.Fatalf("saved Discogs genres: %+v", row)
	}
	if row := states["Marlow Vance"]; row.Status != "done" || row.Rules != brainzTagRules || slices.Contains(jsonList(row.Genres), "Disco") || row.DiscogsURL != "" {
		t.Fatalf("saved ListenBrainz fallback: %+v", row)
	}
	var mbid string
	if err := h.app.DB().NewQuery(`SELECT recordingMbid FROM library_tracks WHERE json_extract(track,'$.artist') = 'Marlow Vance'`).Row(&mbid); err != nil || len(mbid) != 36 {
		t.Fatalf("saved recording MBID = %q, err=%v", mbid, err)
	}
}

func TestDiscogsContinuesDuringListenBrainzBackoff(t *testing.T) {
	var fallbackCalls atomic.Int32
	brainz := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fallbackCalls.Add(1)
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	t.Cleanup(brainz.Close)

	host := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/database/search":
			fmt.Fprint(w, `{"results":[{"id":1,"title":"DJ Koze - Pick Up"}]}`)
		case "/releases/1":
			fmt.Fprint(w, `{"title":"Pick Up","artists":[{"name":"DJ Koze"}],"styles":["Disco"],
				"tracklist":[{"position":"1","title":"Pick Up"}]}`)
		default:
			t.Errorf("unexpected Discogs path %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(host.Close)
	h := newHarness(t, func(cfg *Config) {
		cfg.Discogs = discogs.Config{Token: "example", Origin: host.URL}
		cfg.ListenBrainz = listenbrainz.Config{Token: "example", Origin: brainz.URL}
	})
	h.server.startDiscogs()
	h.server.startListenBrainz()
	for i, title := range []string{"No match", "Another miss", "Pick Up"} {
		_, err := h.app.DB().NewQuery(`INSERT INTO library_tracks (id,trackKey,track,genres,enrichment,addedAt)
			VALUES ({:id},{:id},{:track},'[]','pending',{:addedAt})`).Bind(dbx.Params{
			"id": fmt.Sprintf("track-%d", i), "track": jsonText(M{"artist": "DJ Koze", "album": "Pick Up", "title": title}), "addedAt": i,
		}).Execute()
		if err != nil {
			t.Fatal(err)
		}
	}

	// Discogs works through every track first; its misses wait for one batch.
	for i := range 3 {
		if more, err := h.server.enrichNext(context.Background()); !more || err != nil {
			t.Fatalf("Discogs lookup %d: more=%t, err=%v", i, more, err)
		}
	}
	if fallbackCalls.Load() != 0 {
		t.Fatalf("ListenBrainz asked before Discogs finished: %d", fallbackCalls.Load())
	}
	if more, err := h.server.enrichNext(context.Background()); !more || !errors.Is(err, errSourceBusy) {
		t.Fatalf("batch should hit the 503: more=%t, err=%v", more, err)
	}
	if more, err := h.server.enrichNext(context.Background()); more || err != nil {
		t.Fatalf("nothing should be due during the cooldown: more=%t, err=%v", more, err)
	}
	if fallbackCalls.Load() != 1 {
		t.Fatalf("ListenBrainz requests = %d, want 1", fallbackCalls.Load())
	}
	var deferred int
	if err := h.app.DB().NewQuery(`SELECT count(*) FROM library_tracks
		WHERE enrichment='brainz' AND enrichAttempts=0 AND enrichAfter > {:soon}`).
		Bind(dbx.Params{"soon": h.server.Wall() + 50}).Row(&deferred); err != nil || deferred != 2 {
		t.Fatalf("tracks due after cooldown = %d, err=%v", deferred, err)
	}
	var source string
	if err := h.app.DB().NewQuery(`SELECT discogsUrl FROM library_tracks WHERE id='track-2' AND enrichment='done'`).Row(&source); err != nil || source != "https://www.discogs.com/release/1" {
		t.Fatalf("saved Discogs source = %q, err=%v", source, err)
	}
	if delay := h.server.enrichmentDelay(); delay < 50*time.Second || delay > 61*time.Second {
		t.Fatalf("next wake = %s, want about a minute", delay)
	}
}

func TestDiscogsRetagsOlderAutomaticGenresOnce(t *testing.T) {
	var fallbackCalls atomic.Int32
	brainz := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fallbackCalls.Add(1)
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	t.Cleanup(brainz.Close)
	host := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/database/search":
			fmt.Fprint(w, `{"results":[{"id":1,"title":"Artist - Album"}]}`)
		case "/releases/1":
			fmt.Fprint(w, `{"title":"Album","artists":[{"name":"Artist"}],"styles":["Disco"],
				"tracklist":[{"position":"1","title":"Matched"}]}`)
		default:
			t.Errorf("unexpected Discogs path %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(host.Close)
	h := newHarness(t, func(cfg *Config) {
		cfg.Discogs = discogs.Config{Token: "example", Origin: host.URL}
		cfg.ListenBrainz = listenbrainz.Config{Token: "example", Origin: brainz.URL}
	})
	for _, track := range []struct {
		title, source string
		edited        bool
	}{
		{title: "Matched"},
		{title: "No match"},
		{title: "Manual", edited: true},
		{title: "Already Discogs", source: "https://www.discogs.com/release/2"},
	} {
		_, err := h.app.DB().NewQuery(`INSERT INTO library_tracks
			(id,trackKey,track,genres,tags,genreEdited,enrichment,tagRules,discogsUrl)
			VALUES ({:id},{:id},{:track},'["House"]','["existing tag"]',{:edited},'done',3,{:source})`).Bind(dbx.Params{
			"id": track.title, "track": jsonText(M{"artist": "Artist", "album": "Album", "title": track.title}),
			"edited": track.edited, "source": track.source,
		}).Execute()
		if err != nil {
			t.Fatal(err)
		}
	}
	h.server.startDiscogs()
	h.server.startListenBrainz()
	for range 2 {
		if more, err := h.server.enrichNext(context.Background()); !more || err != nil {
			t.Fatalf("retag lookup: more=%t, err=%v", more, err)
		}
	}
	h.server.startDiscogs()
	if more, err := h.server.enrichNext(context.Background()); more || err != nil {
		t.Fatalf("retag should be complete after restart: more=%t, err=%v", more, err)
	}
	if fallbackCalls.Load() != 0 {
		t.Fatalf("already-tagged tracks called ListenBrainz %d times", fallbackCalls.Load())
	}
	for _, want := range []struct {
		title, genres, tags, source string
		rules                       int
	}{
		{"Matched", `["Disco"]`, "[]", "https://www.discogs.com/release/1", discogsTagRules},
		{"No match", `["House"]`, `["existing tag"]`, "", discogsTagRules},
		{"Manual", `["House"]`, `["existing tag"]`, "", 3},
		{"Already Discogs", `["House"]`, `["existing tag"]`, "https://www.discogs.com/release/2", 3},
	} {
		var status, genres, tags, source string
		var rules int
		err := h.app.DB().NewQuery(`SELECT enrichment, genres, tags, discogsUrl, tagRules
			FROM library_tracks WHERE trackKey={:id}`).Bind(dbx.Params{"id": want.title}).Row(&status, &genres, &tags, &source, &rules)
		if err != nil || status != "done" || genres != want.genres || tags != want.tags || source != want.source || rules != want.rules {
			t.Errorf("%s: got %s %s %s %q %d, err=%v", want.title, status, genres, tags, source, rules, err)
		}
	}
}
