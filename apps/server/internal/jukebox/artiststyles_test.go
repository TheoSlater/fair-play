package jukebox

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/nexdynamic/fair-play/internal/devmock"
	"github.com/nexdynamic/fair-play/internal/providers/discogs"
	"github.com/pocketbase/dbx"
)

// artistCatalogue serves Discogs artist searches: Marlow Vance has three
// releases of their own, and two artists share the name K2.
func artistCatalogue(t *testing.T) string {
	t.Helper()
	host := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/database/search" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		switch r.URL.Query().Get("artist") {
		case "Marlow Vance":
			fmt.Fprint(w, `{"results":[
				{"id":1,"master_id":10,"title":"Marlow Vance - A","style":["Deep House","Techno"]},
				{"id":2,"master_id":10,"title":"Marlow Vance - A","style":["Deep House"]},
				{"id":3,"master_id":11,"title":"Marlow Vance - B","style":["Deep House"]},
				{"id":4,"title":"Marlow Vance - C","style":["Techno","Disco"]},
				{"id":5,"title":"Marlow Vance - Mix","format":["Compilation"],"style":["Ambient"]}]}`)
		case "K2":
			fmt.Fprint(w, `{"results":[
				{"id":1,"title":"K2 - A","style":["Noise"]},
				{"id":2,"title":"K2 (3) - B","style":["Noise"]},
				{"id":3,"title":"K2 - C","style":["Noise"]}]}`)
		default:
			fmt.Fprint(w, `{"results":[]}`)
		}
	}))
	t.Cleanup(host.Close)
	return host.URL
}

func insertTrack(t *testing.T, h *harness, id, artist, status, genres string, rules int) {
	t.Helper()
	if _, err := h.app.DB().NewQuery(`INSERT INTO library_tracks (id,trackKey,track,genres,enrichment,tagRules)
		VALUES ({:id},{:id},{:track},{:genres},{:status},{:rules})`).Bind(dbx.Params{"id": id, "genres": genres, "status": status,
		"rules": rules, "track": jsonText(M{"artist": artist, "title": "unknown " + id})}).Execute(); err != nil {
		t.Fatal(err)
	}
}

type trackState struct {
	Status string `db:"enrichment"`
	Rules  int    `db:"tagRules"`
	Genres string `db:"genres"`
}

func readTrack(t *testing.T, h *harness, id string) trackState {
	t.Helper()
	var row trackState
	if err := h.app.DB().NewQuery(`SELECT enrichment, tagRules, genres FROM library_tracks WHERE id = {:id}`).
		Bind(dbx.Params{"id": id}).One(&row); err != nil {
		t.Fatal(err)
	}
	return row
}

func TestListenBrainzMissesUseSharedArtistStyles(t *testing.T) {
	h, _ := brainzHarness(t, &devmock.ListenBrainz{})
	h.server.discogs = discogs.New(discogs.Config{Token: "example", Origin: artistCatalogue(t), Wait: noWait})
	insertTrack(t, h, "vance", "Marlow Vance feat. Someone", brainzWaiting, `[]`, discogsTagRules)
	insertTrack(t, h, "k2", "K2", brainzWaiting, `[]`, discogsTagRules)
	insertTrack(t, h, "nobody", "Nobody Known", brainzWaiting, `[]`, discogsTagRules)
	drainEnrichment(t, h)

	if got := readTrack(t, h, "vance"); got.Status != "done" || got.Rules != artistTagRules || !slices.Equal(jsonList(got.Genres), []string{"Deep House", "Techno"}) {
		t.Fatalf("vance: %+v", got)
	}
	for _, id := range []string{"k2", "nobody"} {
		if got := readTrack(t, h, id); got.Status != "none" || got.Rules != artistTagRules || got.Genres != "[]" {
			t.Fatalf("%s: %+v", id, got)
		}
	}
	h.server.startListenBrainz()
	if got := readTrack(t, h, "nobody"); got.Status != "none" {
		t.Fatalf("checked again: %+v", got)
	}
}

func TestArtistStylesQueueOnceAndKeepEdits(t *testing.T) {
	h := newHarness(t, func(c *Config) {
		c.Discogs = discogs.Config{Token: "example", Origin: artistCatalogue(t)}
	})
	insertTrack(t, h, "miss", "Marlow Vance", "none", `[]`, discogsTagRules)
	insertTrack(t, h, "kept", "Marlow Vance", "none", `["Soul"]`, discogsTagRules)
	insertTrack(t, h, "edited", "Marlow Vance", "none", `[]`, discogsTagRules)
	if _, err := h.app.DB().NewQuery(`UPDATE library_tracks SET genreEdited = 1 WHERE id = 'edited'`).Execute(); err != nil {
		t.Fatal(err)
	}
	h.server.startDiscogs()
	h.server.startListenBrainz()
	if got := readTrack(t, h, "miss"); got.Status != artistWaiting {
		t.Fatalf("not queued: %+v", got)
	}
	for _, id := range []string{"kept", "edited"} {
		if got := readTrack(t, h, id); got.Status != "none" {
			t.Fatalf("%s queued: %+v", id, got)
		}
	}
	drainEnrichment(t, h)
	if got := readTrack(t, h, "miss"); got.Status != "done" || !slices.Equal(jsonList(got.Genres), []string{"Deep House", "Techno"}) {
		t.Fatalf("miss: %+v", got)
	}
}

func TestDiscogsOnlyMissFallsBackToArtistStyles(t *testing.T) {
	h := newHarness(t, func(c *Config) {
		c.Discogs = discogs.Config{Token: "example", Origin: artistCatalogue(t)}
	})
	h.server.startDiscogs()
	h.server.startListenBrainz()
	insertTrack(t, h, "new", "Marlow Vance", "pending", `[]`, 0)
	drainEnrichment(t, h)
	if got := readTrack(t, h, "new"); got.Status != "done" || got.Rules != artistTagRules || !slices.Equal(jsonList(got.Genres), []string{"Deep House", "Techno"}) {
		t.Fatalf("new: %+v", got)
	}
}
