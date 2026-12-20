package jukebox

import (
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/pocketbase/pocketbase/core"
)

func TestOfficeLikesFollowThePersonAndPublishOnlyPublicChanges(t *testing.T) {
	h := newHarness(t)
	updates := []M{}
	h.server.Events.Bind("", func(change M) {
		if Has(change, "votes") {
			updates = append(updates, change)
		}
	})
	old := M{"status": "play", "service": "tidal", "uri": "tidal://song/42", "title": "First", "genre": "Jazz; House"}
	first := Str(h.server.PlayerPayload(old), "likeKey")
	second := Str(h.server.PlayerPayload(With(old, "uri", "tidal://song/43", "title", "Second", "genre", "Soul")), "likeKey")
	if first == "" || second == "" || first == second {
		t.Fatalf("track keys = %q, %q", first, second)
	}

	guest, _ := h.join("A guest")
	payload := M{"key": first, "liked": true, "person": "ignored", "track": M{"title": "forged"}}
	if got := h.post("/api/likes", guest, payload); got.Status != http.StatusForbidden {
		t.Fatalf("guest vote: %#v", got)
	}
	priya := Str(h.signIn(guest, "dev-priya").Body, "token")
	otherBrowser := Str(h.signIn("", "dev-priya").Body, "token")
	sam := Str(h.signIn("", "dev-sam").Body, "token")
	if priya == "" || otherBrowser == "" || sam == "" {
		t.Fatal("missing Google sign-in token")
	}
	for i, token := range []string{priya, otherBrowser, sam} {
		expect := 1.0
		if i == 2 {
			expect = 2
		}
		got := h.post("/api/likes", token, payload)
		if got.Status != 200 || Num(got.Body, "count") != expect || Str(Obj(got.Body, "track"), "title") != "First" {
			t.Fatalf("vote %d: %#v", i, got)
		}
	}
	if got := h.post("/api/likes", priya, M{"key": strings.Repeat("0", 64), "liked": true}); got.Status != 404 {
		t.Fatalf("unobserved track: %#v", got)
	}

	got := h.get("/api/likes", "")
	pool := List(got.Body, "tracks")
	if got.Status != 200 || len(pool) != 1 {
		t.Fatalf("public pool: %#v", got)
	}
	row := pool[0].(M)
	if Str(row, "key") != first || Num(row, "count") != 2 || Has(row, "liked") || Has(row, "people") {
		t.Fatalf("public row: %#v", row)
	}
	genres := List(row, "genres")
	if len(genres) != 2 || genres[0] != "Jazz" || genres[1] != "House" {
		t.Fatalf("player genres: %#v", genres)
	}
	if got := h.get("/api/likes/mine", ""); got.Status != 403 {
		t.Fatalf("private votes: %#v", got)
	}
	renamed := h.post("/api/join", priya, M{"name": "Mixtape"})
	priya = Str(renamed.Body, "token")
	if got := h.get("/api/likes/mine", priya); got.Status != 200 || len(List(got.Body, "keys")) != 1 || List(got.Body, "keys")[0] != first {
		t.Fatalf("renamed person's votes: %#v", got)
	}
	if got := h.post("/api/likes/genres", sam, M{"key": first, "genres": []string{" Jazz fusion ", "jazz fusion", "Soul"}}); got.Status != 200 ||
		len(List(got.Body, "genres")) != 2 || List(got.Body, "genres")[0] != "Jazz Fusion" {
		t.Fatalf("genre edit: %#v", got)
	}
	for _, token := range []string{otherBrowser, sam} {
		if got := h.post("/api/likes", token, M{"key": first, "liked": false}); got.Status != 200 {
			t.Fatalf("unlike: %#v", got)
		}
	}
	if got := h.get("/api/likes", ""); got.Status != 200 || len(List(got.Body, "tracks")) != 0 {
		t.Fatalf("zero-vote track remains in pool: %#v", got)
	}
	if got := h.get("/api/likes?track="+second, ""); got.Status != 200 || Num(got.Body, "count") != 0 {
		t.Fatalf("second track: %#v", got)
	}
	if len(updates) != 4 {
		t.Fatalf("expected four vote changes, got %#v", updates)
	}
	for _, update := range updates {
		if len(update) != 2 || update["votesRecovery"] != nil {
			t.Fatalf("private information in live update: %#v", update)
		}
	}
}

func TestOfficeLikesCanonicalTrackKeysAndSightingExpiry(t *testing.T) {
	h := newHarness(t)
	now := h.server.Cfg.Now()
	h.server.Cfg.Now = func() time.Time { return now }
	state := M{"status": "play", "service": "spop", "uri": "spotify:track:abcdefghijklmnopqrstuv", "title": "The song"}
	key := Str(h.server.PlayerPayload(state), "likeKey")
	alias := Str(h.server.PlayerPayload(With(state, "service", "spotify")), "likeKey")
	if key == "" || key != alias {
		t.Fatalf("Spotify aliases: %q and %q", key, alias)
	}
	for _, change := range []M{{"status": "stop"}, {"volatile": true}, {"uri": "spotify:playlist:abcdef"}} {
		if got := h.server.PlayerPayload(Merge(state, change)); Has(got, "likeKey") {
			t.Fatalf("unreliable track offered a vote: %#v", got)
		}
	}
	now = now.Add(likeHistoryAge + time.Second)
	if got := h.get("/api/likes?track="+key, ""); got.Status != 404 {
		t.Fatalf("expired observation: %#v", got)
	}
}

func TestOfficeLikesFillMissingGenresWithoutReplacingManualEdits(t *testing.T) {
	h := newHarness(t)
	sam := Str(h.signIn("", "dev-sam").Body, "token")
	state := M{"status": "play", "service": "tidal", "uri": "tidal://song/42", "title": "First"}
	key := Str(h.server.PlayerPayload(state), "likeKey")
	vote := M{"key": key, "liked": true}
	if got := h.post("/api/likes", sam, vote); got.Status != 200 || len(List(got.Body, "genres")) != 0 {
		t.Fatalf("first vote with missing genres: %#v", got)
	}
	h.server.PlayerPayload(With(state, "genres", []any{"House", "Soul"}))
	if got := h.post("/api/likes", sam, vote); got.Status != 200 || len(List(got.Body, "genres")) != 2 || Num(got.Body, "count") != 1 {
		t.Fatalf("metadata backfill on retry: %#v", got)
	}
	if got := h.post("/api/likes/genres", sam, M{"key": key, "genres": []string{}}); got.Status != 200 {
		t.Fatalf("clearing genres: %#v", got)
	}
	h.server.PlayerPayload(With(state, "genre", "Jazz"))
	if got := h.post("/api/likes", sam, vote); got.Status != 200 || len(List(got.Body, "genres")) != 0 || Num(got.Body, "count") != 1 {
		t.Fatalf("manual genres overwritten: %#v", got)
	}
}

func TestVoteHookPublishesOnlyCommittedRecords(t *testing.T) {
	h := newHarness(t)
	h.server.bindPersistenceEvents()
	updates := []M{}
	h.server.Events.Bind("test", func(change M) { updates = append(updates, change) })
	save := func(tx core.App) error {
		collection, err := tx.FindCollectionByNameOrId("track_likes")
		if err != nil {
			return err
		}
		vote := core.NewRecord(collection)
		vote.Load(M{"trackKey": strings.Repeat("a", 64), "person": "test-voter", "votedAt": h.server.Wall()})
		return tx.Save(vote)
	}
	rollback := errors.New("rollback")
	if err := h.server.App.RunInTransaction(func(tx core.App) error {
		if err := save(tx); err != nil {
			return err
		}
		return rollback
	}); !errors.Is(err, rollback) || len(updates) != 0 {
		t.Fatalf("rolled-back transaction: err=%v updates=%v", err, updates)
	}
	if err := h.server.App.RunInTransaction(save); err != nil || len(updates) != 1 || !Has(updates[0], "votes") {
		t.Fatalf("committed transaction: err=%v updates=%v", err, updates)
	}
}

func TestConcurrentVotesKeepExactlyOneVotePerPersonAndTrack(t *testing.T) {
	h := newHarness(t)
	key := Str(h.server.PlayerPayload(M{"status": "play", "service": "tidal", "uri": "tidal://song/91", "title": "Concurrent"}), "likeKey")
	tokens := []string{Str(h.signIn("", "dev-priya").Body, "token"), Str(h.signIn("", "dev-sam").Body, "token")}
	run := func(liked bool) {
		t.Helper()
		results := make(chan response, 12)
		for i := 0; i < cap(results); i++ {
			token := tokens[i%len(tokens)]
			go func() { results <- h.post("/api/likes", token, M{"key": key, "liked": liked}) }()
		}
		for i := 0; i < cap(results); i++ {
			if got := <-results; got.Status != http.StatusOK {
				t.Errorf("vote %v: %d %v", liked, got.Status, got.Body)
			}
		}
	}
	run(true)
	if got := h.get("/api/likes?track="+key, ""); Num(got.Body, "count") != 2 {
		t.Fatalf("duplicate votes: %v", got.Body)
	}
	run(false)
	if got := h.get("/api/likes?track="+key, ""); Num(got.Body, "count") != 0 {
		t.Fatalf("votes survived unlike: %v", got.Body)
	}
}
