package jukebox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/nexdynamic/fair-play/internal/devmock"
	"github.com/nexdynamic/fair-play/internal/providers/discogs"
	"github.com/nexdynamic/fair-play/internal/providers/listenbrainz"
	"github.com/pocketbase/dbx"
)

// brainzRecorder wraps a handler and remembers each request it was sent.
type brainzRecorder struct {
	mu      sync.Mutex
	next    http.Handler
	paths   []string
	headers []http.Header
}

func (r *brainzRecorder) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	r.mu.Lock()
	r.paths = append(r.paths, req.Method+" "+req.URL.Path)
	r.headers = append(r.headers, req.Header.Clone())
	next := r.next
	r.mu.Unlock()
	next.ServeHTTP(w, req)
}

func (r *brainzRecorder) count(path string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for _, p := range r.paths {
		if p == path {
			n++
		}
	}
	return n
}

func brainzHarness(t *testing.T, handler http.Handler) (*harness, *brainzRecorder) {
	t.Helper()
	recorder := &brainzRecorder{next: handler}
	server := httptest.NewServer(recorder)
	t.Cleanup(server.Close)
	h := newHarness(t, func(c *Config) {
		c.ListenBrainz = listenbrainz.Config{Token: "secret-user-token", Contact: "https://office.example.test", Origin: server.URL}
	})
	h.server.startListenBrainz()
	return h, recorder
}

func drainEnrichment(t *testing.T, h *harness) {
	t.Helper()
	for more := true; more; {
		var err error
		if more, err = h.server.enrichNext(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
}

func TestListenBrainzTagsTracksInOneBatch(t *testing.T) {
	h, recorder := brainzHarness(t, &devmock.ListenBrainz{})
	token := Str(h.signIn("", "dev-priya").Body, "token")
	h.post("/api/library/tracks", token, M{"track": With(song(1, "Marlow Vance feat. Someone"), "title", "Song 1 (Radio Edit)")})
	h.post("/api/library/tracks", token, M{"track": song(2, "Unknown Band")})
	drainEnrichment(t, h)

	tracks, _, _ := libraryOf(t, h)
	first, missing := tracks["Song 1 (Radio Edit)"], tracks["Song 2"]
	if Str(first, "enrichment") != "done" || len(List(first, "genres")) == 0 {
		t.Fatalf("enriched: %v", first)
	}
	for _, genre := range strings_(List(first, "genres")) {
		if _, known := h.server.genres.lookup(genre); !known {
			t.Fatalf("unknown genre %q", genre)
		}
	}
	if Str(missing, "enrichment") != "none" || len(List(missing, "genres")) != 0 {
		t.Fatalf("not on ListenBrainz: %v", missing)
	}
	// One batch lookup, one single lookup for the miss, one metadata request.
	if recorder.count("POST /1/metadata/lookup/") != 1 || recorder.count("GET /1/metadata/lookup/") != 1 ||
		recorder.count("POST /1/metadata/recording/") != 1 {
		t.Fatalf("requests: %v", recorder.paths)
	}
	header := recorder.headers[0]
	if header.Get("Authorization") != "Token secret-user-token" || header.Get("User-Agent") != "FairPlay/1.0 ( https://office.example.test )" {
		t.Fatalf("request headers: %v", header)
	}

	// The token never reaches the browser.
	diagnostics := h.get("/api/diagnostics", h.developer())
	raw := jsonText(diagnostics.Body)
	if strings.Contains(raw, "secret-user-token") {
		t.Fatal("diagnostics exposed the ListenBrainz token")
	}
	tagging, _ := diagnostics.Body["tagging"].(map[string]any)
	activity, _ := diagnostics.Body["taggingActivity"].(map[string]any)
	brainz, _ := activity["listenBrainz"].(map[string]any)
	totals, _ := brainz["totals"].(map[string]any)
	if Str(tagging, "source") != "ListenBrainz" || tagging["listenBrainzResolved"] != float64(1) ||
		totals["batches"] != float64(1) || totals["matched"] != float64(1) || totals["unmatched"] != float64(1) || totals["tagged"] != float64(1) {
		t.Fatalf("diagnostics: %s", raw)
	}
	if quota, _ := brainz["quota"].(map[string]any); quota["limit"] != float64(30) || quota["remaining"] != float64(29) {
		t.Fatalf("quota: %v", brainz["quota"])
	}
}

func TestListenBrainzReusesSavedMBIDs(t *testing.T) {
	h, recorder := brainzHarness(t, &devmock.ListenBrainz{})
	token := Str(h.signIn("", "dev-priya").Body, "token")
	h.post("/api/library/tracks", token, M{"track": song(1, "Marlow Vance")})
	drainEnrichment(t, h)
	if _, err := h.app.DB().NewQuery(`UPDATE library_tracks SET enrichment = 'retag', genres = '[]'`).Execute(); err != nil {
		t.Fatal(err)
	}
	drainEnrichment(t, h)
	if recorder.count("POST /1/metadata/lookup/") != 1 || recorder.count("POST /1/metadata/recording/") != 2 {
		t.Fatalf("a saved MBID should skip the lookup: %v", recorder.paths)
	}
	tracks, _, _ := libraryOf(t, h)
	if track := tracks["Song 1"]; Str(track, "enrichment") != "done" || len(List(track, "genres")) == 0 {
		t.Fatalf("retagged from the saved MBID: %v", track)
	}
}

// fixedBrainz answers every lookup with the same recording and the given tags.
func fixedBrainz(t *testing.T, name, credit, release, tags string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/1/metadata/lookup/":
			fmt.Fprintf(w, `[{"index":0,"recording_mbid":"00000000-0000-0000-0000-000000000001","recording_name":%q,
				"artist_credit_name":%q,"release_name":%q,"artist_mbids":["00000000-0000-0000-0000-0000000000aa"]}]`, name, credit, release)
		case "/1/metadata/recording/":
			fmt.Fprintf(w, `{"00000000-0000-0000-0000-000000000001":{"recording":{},"release":{"name":%q},"tag":%s}}`, release, tags)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	})
}

func TestListenBrainzPrefersRecordingEvidence(t *testing.T) {
	artistTags := `"artist":[{"artist_mbid":"00000000-0000-0000-0000-0000000000aa","tag":"jazz","count":9},
		{"artist_mbid":"00000000-0000-0000-0000-0000000000bb","tag":"metal","count":20}]`
	for _, tc := range []struct {
		name, album, release, tags string
		want                       []string
	}{
		{"recording first", "Album", "Album",
			`{"recording":[{"tag":"deep house","count":3}],"release_group":[{"tag":"drum and bass","count":8}],` + artistTags + `}`, []string{"Deep House"}},
		{"release group when the album agrees", "Album (Deluxe Edition)", "Album",
			`{"recording":[{"tag":"british","count":3}],"release_group":[{"tag":"drum and bass","count":8}],` + artistTags + `}`, []string{"Drum & Bass"}},
		{"artist when the album differs", "Greatest Hits", "Album",
			`{"recording":[],"release_group":[{"tag":"drum and bass","count":8}],` + artistTags + `}`, []string{"Jazz"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, _ := brainzHarness(t, fixedBrainz(t, "Song 1", "Marlow Vance", tc.release, tc.tags))
			token := Str(h.signIn("", "dev-priya").Body, "token")
			h.post("/api/library/tracks", token, M{"track": With(song(1, "Marlow Vance"), "album", tc.album)})
			drainEnrichment(t, h)
			tracks, _, _ := libraryOf(t, h)
			if got := strings_(List(tracks["Song 1"], "genres")); !slices.Equal(got, tc.want) {
				t.Fatalf("genres = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestListenBrainzRejectsOtherVersions(t *testing.T) {
	tags := `{"recording":[{"tag":"deep house","count":3}]}`
	for _, tc := range []struct{ asked, found string }{
		{"Song 1 (Kygo Remix)", "Song 1"},
		{"Song 1", "Song 1 (Live)"},
		{"Song 1 - Acoustic", "Song 1"},
	} {
		t.Run(tc.asked, func(t *testing.T) {
			h, _ := brainzHarness(t, fixedBrainz(t, tc.found, "Marlow Vance", "Album", tags))
			token := Str(h.signIn("", "dev-priya").Body, "token")
			h.post("/api/library/tracks", token, M{"track": With(song(1, "Marlow Vance"), "title", tc.asked)})
			drainEnrichment(t, h)
			var status, mbid, genres string
			if err := h.app.DB().NewQuery(`SELECT enrichment, recordingMbid, genres FROM library_tracks`).Row(&status, &mbid, &genres); err != nil {
				t.Fatal(err)
			}
			if status != "none" || mbid != "" || genres != "[]" {
				t.Fatalf("accepted another version: %s %q %s", status, mbid, genres)
			}
			activity := h.server.taggingSnapshot().ListenBrainz
			if activity.Totals.Rejected != 1 || len(activity.Batch.Rejections) != 1 {
				t.Fatalf("rejection not reported: %+v", activity)
			}
		})
	}
}

func TestBusyLookupsCostNoAttemptAndFailedOnesComeBack(t *testing.T) {
	handler := &switchHandler{next: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	})}
	h, _ := brainzHarness(t, handler)
	token := Str(h.signIn("", "dev-priya").Body, "token")
	h.post("/api/library/tracks", token, M{"track": song(1, "Marlow Vance")})
	state := func() (status string, attempts, after float64) {
		t.Helper()
		row := struct {
			Status   string  `db:"enrichment"`
			Attempts float64 `db:"enrichAttempts"`
			After    float64 `db:"enrichAfter"`
		}{}
		if err := h.app.DB().NewQuery(`SELECT enrichment, enrichAttempts, enrichAfter FROM library_tracks`).One(&row); err != nil {
			t.Fatal(err)
		}
		return row.Status, row.Attempts, row.After - h.server.Wall()
	}

	if _, err := h.server.enrichNext(context.Background()); !errors.Is(err, errSourceBusy) {
		t.Fatalf("busy lookup: %v", err)
	}
	if status, attempts, after := state(); status != "pending" || attempts != 0 || after < 50 || after > 70 {
		t.Fatalf("after busy: %s %v %v", status, attempts, after)
	}
	diagnostics := h.get("/api/diagnostics", h.developer())
	failures, _ := diagnostics.Body["failures"].([]any)
	if len(failures) != 1 || !strings.Contains(jsonText(failures[0]), "HTTP 503") {
		t.Fatalf("busy lookup missing from diagnostics: %v", diagnostics.Body)
	}
	if activity := h.server.taggingSnapshot().ListenBrainz; !strings.Contains(activity.Error, "HTTP 503") {
		t.Fatalf("ListenBrainz error not reported: %+v", activity)
	}

	// Real errors use up attempts; the last marks the track failed for a day.
	h.server.startListenBrainz() // forget the cooldown
	if _, err := h.app.DB().NewQuery(`UPDATE library_tracks SET enrichAttempts = 3, enrichAfter = 0`).Execute(); err != nil {
		t.Fatal(err)
	}
	handler.set(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusBadRequest) }))
	if _, err := h.server.enrichNext(context.Background()); err == nil || errors.Is(err, errSourceBusy) {
		t.Fatalf("bad request should be an error: %v", err)
	}
	if status, attempts, after := state(); status != "failed" || attempts != 0 || after < enrichRetry-10 {
		t.Fatalf("after last attempt: %s %v %v", status, attempts, after)
	}

	// A day later it is tried again.
	handler.set(&devmock.ListenBrainz{})
	if _, err := h.app.DB().NewQuery(`UPDATE library_tracks SET enrichAfter = 0`).Execute(); err != nil {
		t.Fatal(err)
	}
	if _, err := h.server.enrichNext(context.Background()); err != nil {
		t.Fatal(err)
	}
	if status, _, _ := state(); status != "done" {
		t.Fatalf("retried: %s", status)
	}
	diagnostics = h.get("/api/diagnostics", h.developer())
	if failures, _ := diagnostics.Body["failures"].([]any); diagnostics.Status != http.StatusOK || len(failures) != 0 {
		t.Fatalf("successful retry should clear the recorded failure: %v", diagnostics.Body)
	}
}

type switchHandler struct {
	mu   sync.Mutex
	next http.Handler
}

func (s *switchHandler) set(next http.Handler) {
	s.mu.Lock()
	s.next = next
	s.mu.Unlock()
}

func (s *switchHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	next := s.next
	s.mu.Unlock()
	next.ServeHTTP(w, r)
}

func TestListenBrainzGenresNeedAgreement(t *testing.T) {
	h := newHarness(t)
	ones := func(names ...string) []listenbrainz.Tag {
		out := []listenbrainz.Tag{}
		for _, name := range names {
			out = append(out, listenbrainz.Tag{Name: name, Count: 1})
		}
		return out
	}
	// One listener's long list of single votes is no consensus.
	dump := ones("breakbeat", "deep house", "downtempo", "drum and bass", "edm", "indie folk", "pop")
	if got := h.server.trustedGenres(mergeVotes(dump, dump)); len(got) != 0 {
		t.Fatalf("one-vote dump = %v", got)
	}
	// A small artist's one or two single votes are believed.
	if got := h.server.trustedGenres(mergeVotes(ones("jazz house", "unrelated tag"))); !slices.Equal(got, []string{"Jazz House"}) {
		t.Fatalf("lone vote = %v", got)
	}
	// With real votes, only the genres near the top count, strongest first.
	votes := mergeVotes([]listenbrainz.Tag{{Name: "electronic", Count: 2}, {Name: "downtempo", Count: 10}},
		[]listenbrainz.Tag{{Name: "trip hop", Count: 4}, {Name: "ambient", Count: 1}})
	if got := h.server.trustedGenres(votes); !slices.Equal(got, []string{"Downtempo", "Trip Hop"}) {
		t.Fatalf("voted = %v", got)
	}
}

func TestRetagReplacesOnlyLookedUpGenres(t *testing.T) {
	h, _ := brainzHarness(t, &devmock.ListenBrainz{})
	token := Str(h.signIn("", "dev-priya").Body, "token")
	for i, artist := range []string{"Old Rules", "Edited", "Provider", "Unknown Act"} {
		h.post("/api/library/tracks", token, M{"track": song(i+1, artist)})
	}
	set := func(artist, sql string) {
		t.Helper()
		if _, err := h.app.DB().NewQuery(`UPDATE library_tracks SET ` + sql + ` WHERE json_extract(track, '$.artist') = {:a}`).
			Bind(dbx.Params{"a": artist}).Execute(); err != nil {
			t.Fatal(err)
		}
	}
	// Tagged under the old rules; edited by hand; given genres by its provider
	// and not yet looked up; tagged before but now unknown to ListenBrainz.
	set("Old Rules", `enrichment = 'done', tagRules = 0, genres = '["Drum & Bass"]'`)
	set("Edited", `enrichment = 'done', tagRules = 0, genres = '["Soul"]', genreEdited = 1`)
	set("Provider", `genres = '["Folk"]'`)
	set("Unknown Act", `enrichment = 'done', tagRules = 0, genres = '["Funk"]'`)
	if err := retagLibrary(h.app); err != nil {
		t.Fatal(err)
	}
	drainEnrichment(t, h)
	tracks, _, _ := libraryOf(t, h)
	old, edited, provider, unknown := tracks["Song 1"], tracks["Song 2"], tracks["Song 3"], tracks["Song 4"]
	if Str(old, "enrichment") != "done" || slices.Contains(strings_(List(old, "genres")), "Drum & Bass") || len(List(old, "genres")) == 0 {
		t.Fatalf("retagged: %v", old)
	}
	if !slices.Equal(strings_(List(edited, "genres")), []string{"Soul"}) || Str(edited, "enrichment") != "done" {
		t.Fatalf("edited: %v", edited)
	}
	if !slices.Equal(strings_(List(provider, "genres")), []string{"Folk"}) || Str(provider, "enrichment") != "done" {
		t.Fatalf("provider: %v", provider)
	}
	// A miss never removes genres that were already saved.
	if !slices.Equal(strings_(List(unknown, "genres")), []string{"Funk"}) || Str(unknown, "enrichment") != "done" {
		t.Fatalf("unknown: %v", unknown)
	}
	if err := retagLibrary(h.app); err != nil {
		t.Fatal(err)
	}
	var waiting int
	if err := h.app.DB().NewQuery(`SELECT count(*) FROM library_tracks WHERE enrichment = 'retag'`).Row(&waiting); err != nil || waiting != 0 {
		t.Fatalf("retag again: %d %v", waiting, err)
	}
}

func TestMusicBrainzRetriesMoveToListenBrainzAndKeepGenres(t *testing.T) {
	h := newHarness(t)
	reason := jsonText(M{"at": 1, "reason": "MusicBrainz is backing off after a rate limit or unavailable response."})
	for _, row := range []struct {
		id, status, genres, failure string
		after                       float64
	}{
		{"waiting", "pending", `[]`, reason, 9e12},
		{"failed", "failed", `["House"]`, reason, 9e12},
		{"retag", "retag", `["Soul"]`, reason, 9e12},
		{"other", "pending", `[]`, jsonText(M{"at": 1, "reason": "Discogs returned HTTP 500"}), 9e12},
		{"done", "done", `["Jazz"]`, "", 0},
	} {
		_, err := h.app.DB().NewQuery(`INSERT INTO library_tracks (id,trackKey,track,genres,enrichment,enrichAttempts,enrichAfter,enrichFailure,tagRules)
			VALUES ({:id},{:id},'{}',{:genres},{:status},2,{:after},{:failure},99)`).Bind(dbx.Params{
			"id": row.id, "status": row.status, "genres": row.genres, "after": row.after, "failure": row.failure,
		}).Execute()
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := retagLibrary(h.app); err != nil {
		t.Fatal(err)
	}
	type state struct {
		ID       string  `db:"id"`
		Status   string  `db:"enrichment"`
		Genres   string  `db:"genres"`
		Attempts float64 `db:"enrichAttempts"`
		After    float64 `db:"enrichAfter"`
		Failure  string  `db:"failure"`
	}
	var rows []state
	if err := h.app.DB().NewQuery(`SELECT id, enrichment, genres, enrichAttempts, enrichAfter,
		coalesce(enrichFailure, '') AS failure FROM library_tracks ORDER BY id`).All(&rows); err != nil {
		t.Fatal(err)
	}
	got := map[string]state{}
	for _, row := range rows {
		got[row.ID] = row
	}
	for id, want := range map[string]state{
		"waiting": {Status: "pending", Genres: `[]`},
		"failed":  {Status: "pending", Genres: `["House"]`},
		"retag":   {Status: "retag", Genres: `["Soul"]`},
	} {
		row := got[id]
		if row.Status != want.Status || row.Genres != want.Genres || row.Attempts != 0 || row.After != 0 || (row.Failure != "" && row.Failure != "null") {
			t.Errorf("%s: %+v", id, row)
		}
	}
	if row := got["other"]; row.After == 0 || row.Attempts != 2 {
		t.Errorf("other provider's retry changed: %+v", row)
	}
	if row := got["done"]; row.Status != "done" || row.Genres != `["Jazz"]` {
		t.Errorf("finished track changed: %+v", row)
	}
}

func TestListenBrainzWaitsForAFullBatchWhileDiscogsIsBusy(t *testing.T) {
	h, _ := brainzHarness(t, &devmock.ListenBrainz{})
	h.server.discogs = discogs.New(discogs.Config{Token: "example"}) // only its presence matters here
	insert := func(id, status string) {
		t.Helper()
		if _, err := h.app.DB().NewQuery(`INSERT INTO library_tracks (id,trackKey,track,genres,enrichment)
			VALUES ({:id},{:id},{:track},'[]',{:status})`).Bind(dbx.Params{"id": id, "status": status,
			"track": jsonText(M{"artist": "A", "title": id})}).Execute(); err != nil {
			t.Fatal(err)
		}
	}
	insert("discogs-next", "pending")
	for i := range listenbrainz.MaxBatch - 1 {
		insert(fmt.Sprintf("brainz-%02d", i), brainzWaiting)
	}
	if h.server.brainzDue() {
		t.Fatal("a partial batch should wait while Discogs has work")
	}
	insert("brainz-last", brainzWaiting)
	if !h.server.brainzDue() {
		t.Fatal("a full batch should run")
	}
	if _, err := h.app.DB().NewQuery(`UPDATE library_tracks SET enrichment = 'done' WHERE id = 'discogs-next'`).Execute(); err != nil {
		t.Fatal(err)
	}
	if _, err := h.app.DB().NewQuery(`DELETE FROM library_tracks WHERE id = 'brainz-last'`).Execute(); err != nil {
		t.Fatal(err)
	}
	if !h.server.brainzDue() {
		t.Fatal("a partial batch should run once Discogs is idle")
	}
}

func TestListenBrainzIsReleasedWhenDisabled(t *testing.T) {
	h := newHarness(t)
	if _, err := h.app.DB().NewQuery(`INSERT INTO library_tracks (id,trackKey,track,genres,enrichment,enrichAfter)
		VALUES ('x','x','{}','[]','brainz',5)`).Execute(); err != nil {
		t.Fatal(err)
	}
	h.server.startListenBrainz()
	var status string
	if err := h.app.DB().NewQuery(`SELECT enrichment FROM library_tracks`).Row(&status); err != nil || status != "pending" {
		t.Fatalf("status = %q, err=%v", status, err)
	}
	if h.server.brainz != nil || h.server.taggingSnapshot().ListenBrainz != nil {
		t.Fatal("ListenBrainz should stay off without a token")
	}
	raw, _ := json.Marshal(h.server.taggingSnapshot())
	if !strings.Contains(string(raw), `"listenBrainz":null`) {
		t.Fatalf("snapshot: %s", raw)
	}
}

func TestListenBrainzSearchesMissesOneByOne(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/1/metadata/lookup/":
			fmt.Fprint(w, `[{"index":0},{"index":1}]`)
		case r.Method == http.MethodGet && r.URL.Query().Get("recording_name") == "Oceans":
			fmt.Fprint(w, `{"recording_mbid":"00000000-0000-0000-0000-000000000001","recording_name":"Oceans",
				"artist_credit_name":"RY X & Ólafur Arnalds","release_name":"Oceans","artist_mbids":["00000000-0000-0000-0000-0000000000aa"]}`)
		case r.Method == http.MethodGet:
			fmt.Fprint(w, `{"recording_mbid":"00000000-0000-0000-0000-000000000002","recording_name":"Other",
				"artist_credit_name":"Someone Else","release_name":"x","artist_mbids":[]}`)
		case r.URL.Path == "/1/metadata/recording/":
			fmt.Fprint(w, `{"00000000-0000-0000-0000-000000000001":{"release":{"name":"Oceans"},"tag":{"recording":[{"tag":"downtempo","count":4}]}}}`)
		}
	})
	h, recorder := brainzHarness(t, handler)
	token := Str(h.signIn("", "dev-priya").Body, "token")
	h.post("/api/library/tracks", token, M{"track": With(song(1, "RY X"), "title", "Oceans", "album", "Oceans")})
	h.post("/api/library/tracks", token, M{"track": song(2, "Marlow Vance")})
	drainEnrichment(t, h)
	tracks, _, _ := libraryOf(t, h)
	if got := strings_(List(tracks["Oceans"], "genres")); !slices.Equal(got, []string{"Downtempo"}) {
		t.Fatalf("collaboration found by the single lookup: %v", tracks["Oceans"])
	}
	if Str(tracks["Song 2"], "enrichment") != "none" {
		t.Fatalf("a fuzzy answer for another artist must be rejected: %v", tracks["Song 2"])
	}
	if recorder.count("GET /1/metadata/lookup/") != 2 {
		t.Fatalf("requests: %v", recorder.paths)
	}
	totals := h.server.taggingSnapshot().ListenBrainz.Totals
	if totals.Searched != 2 || totals.Matched != 1 || totals.Rejected != 1 {
		t.Fatalf("totals: %+v", totals)
	}
}

func TestDiscogsMissesGetOneListenBrainzLookupOnceEnabled(t *testing.T) {
	h, _ := brainzHarness(t, &devmock.ListenBrainz{})
	h.server.discogs = discogs.New(discogs.Config{Token: "example", Origin: artistCatalogue(t)})
	for _, row := range []struct {
		id, genres string
		rules      int
		edited     bool
	}{
		{"discogs-miss", `[]`, discogsTagRules, false},
		{"checked", `[]`, brainzTagRules, false},
		{"edited", `[]`, discogsTagRules, true},
		{"has-genres", `["House"]`, discogsTagRules, false},
	} {
		if _, err := h.app.DB().NewQuery(`INSERT INTO library_tracks (id,trackKey,track,genres,enrichment,tagRules,genreEdited)
			VALUES ({:id},{:id},{:track},{:genres},'none',{:rules},{:edited})`).Bind(dbx.Params{"id": row.id, "genres": row.genres,
			"rules": row.rules, "edited": row.edited, "track": jsonText(M{"artist": "Marlow Vance", "title": row.id})}).Execute(); err != nil {
			t.Fatal(err)
		}
	}
	h.server.startListenBrainz()
	var queued []string
	if err := h.app.DB().NewQuery(`SELECT id FROM library_tracks WHERE enrichment = 'brainz'`).Column(&queued); err != nil || !slices.Equal(queued, []string{"discogs-miss"}) {
		t.Fatalf("queued %v err %v", queued, err)
	}
	drainEnrichment(t, h)
	h.server.startListenBrainz()
	var rules int
	var status string
	if err := h.app.DB().NewQuery(`SELECT enrichment, tagRules FROM library_tracks WHERE id = 'discogs-miss'`).Row(&status, &rules); err != nil ||
		status != "done" || rules != brainzTagRules {
		t.Fatalf("after batch: %s %d %v", status, rules, err)
	}
	// A track ListenBrainz already checked gets the artist-style fallback instead.
	if got := readTrack(t, h, "checked"); got.Status != "done" || got.Rules != artistTagRules {
		t.Fatalf("checked: %+v", got)
	}
}
