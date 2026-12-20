package jukebox

import (
	"compress/gzip"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
)

func TestLargeResponsesAreGzippedForBrowsersThatAccept(t *testing.T) {
	items := make([]any, 400)
	for i := range items {
		items[i] = M{"title": "Night Ferry", "artist": "The Halyards"}
	}
	for _, accept := range []string{"gzip", ""} {
		rec := httptest.NewRecorder()
		e := &core.RequestEvent{}
		e.Request = httptest.NewRequest(http.MethodGet, "/api/library", nil)
		e.Request.Header.Set("Accept-Encoding", accept)
		e.Response = rec
		if err := reply(e, http.StatusOK, M{"tracks": items}); err != nil {
			t.Fatal(err)
		}
		var body io.Reader = rec.Body
		zipped := rec.Header().Get("Content-Encoding") == "gzip"
		if zipped != (accept == "gzip") {
			t.Fatalf("accept %q: gzipped %v", accept, zipped)
		}
		if zipped {
			zr, err := gzip.NewReader(rec.Body)
			if err != nil {
				t.Fatal(err)
			}
			body = zr
		}
		var data M
		if err := json.NewDecoder(body).Decode(&data); err != nil || len(List(data, "tracks")) != 400 {
			t.Fatalf("accept %q: %v %d", accept, err, len(List(data, "tracks")))
		}
		if rec.Header().Get("Vary") != "Accept-Encoding" {
			t.Fatalf("vary %q", rec.Header().Get("Vary"))
		}
	}
}

func TestAcceptsGzip(t *testing.T) {
	for header, want := range map[string]bool{"gzip, deflate, br": true, "br;q=1.0, gzip;q=0.8": true, "gzip;q=0": false, "identity": false, "": false} {
		r, _ := http.NewRequest(http.MethodGet, "/", nil)
		r.Header.Set("Accept-Encoding", header)
		if acceptsGzip(r) != want {
			t.Errorf("%q: want %v", header, want)
		}
	}
}

func TestTheLibraryIsBuiltOncePerChange(t *testing.T) {
	h := newHarness(t, func(*Config) {})
	first := h.get("/api/library", "")
	h.server.libraryCache.mu.Lock()
	built := h.server.libraryCache.built
	h.server.libraryCache.mu.Unlock()
	second := h.get("/api/library", "")
	h.server.libraryCache.mu.Lock()
	reused := h.server.libraryCache.built.Equal(built)
	h.server.libraryCache.mu.Unlock()
	if first.Status != 200 || second.Status != 200 || !reused {
		t.Fatalf("library %d %d, reused %v", first.Status, second.Status, reused)
	}
	h.server.publishLibrary()
	h.get("/api/library", "")
	h.server.libraryCache.mu.Lock()
	rebuilt := !h.server.libraryCache.built.Equal(built)
	h.server.libraryCache.mu.Unlock()
	if !rebuilt {
		t.Fatal("a library change did not rebuild the list")
	}
}

func TestBackgroundLibraryChangesPublishTogether(t *testing.T) {
	h := newHarness(t, func(*Config) {})
	h.server.libraryQuiet = 50 * time.Millisecond
	before := h.server.libraryRevision.Load()
	for i := 0; i < 5; i++ {
		h.server.publishLibrarySoon()
	}
	time.Sleep(200 * time.Millisecond)
	after := h.server.libraryRevision.Load()
	if after != before+1 {
		t.Fatalf("five background changes published %d times, want once", after-before)
	}
}

func TestCatalogueSnapshotCostAndVoteIsolation(t *testing.T) {
	h := newHarness(t)
	err := h.server.App.RunInTransaction(func(tx core.App) error {
		for i := 0; i < 600; i++ {
			key := fmt.Sprintf("%064x", i)
			_, err := tx.DB().Insert("library_tracks", dbx.Params{
				"trackKey": key, "genres": `["House"]`, "enrichment": "done", "pinned": true,
				"track": jsonText(M{"title": fmt.Sprintf("Fixture track %d", i), "service": "tidal", "uri": fmt.Sprintf("tidal://song/%d", i)}),
			}).Execute()
			if err != nil {
				return err
			}
			if i%3 == 0 {
				_, err = tx.DB().Insert("track_likes", dbx.Params{"trackKey": key, "person": "fixture-voter", "votedAt": 1}).Execute()
				if err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	db, ok := h.server.App.ConcurrentDB().(*dbx.DB)
	if !ok {
		t.Fatal("expected a PocketBase SQLite connection")
	}
	count := 0
	oldLog := db.QueryLogFunc
	db.QueryLogFunc = func(_ context.Context, _ time.Duration, _ string, _ *sql.Rows, _ error) { count++ }
	defer func() { db.QueryLogFunc = oldLog }()
	for _, path := range []string{"/api/library", "/api/library?view=catalogue", "/api/likes/votes"} {
		count = 0
		start := time.Now()
		response := h.get(path, "")
		if response.Status != http.StatusOK {
			t.Fatalf("%s: %v", path, response.Body)
		}
		t.Logf("%s: %d SQL reads, %d JSON bytes, %v cold handler", path, count, len(jsonText(response.Body)), time.Since(start))
		if strings.Contains(path, "view=") && Has(List(response.Body, "tracks")[0].(M), "likedBy") {
			t.Fatal("catalogue embeds vote data")
		}
	}
	built := h.server.catalogueCache.built
	h.server.publishVotes()
	count = 0
	if response := h.get("/api/library?view=catalogue", ""); response.Status != 200 ||
		!h.server.catalogueCache.built.Equal(built) || count != 0 {
		t.Fatalf("vote publication invalidated catalogue cache: %d SQL reads", count)
	}
}
