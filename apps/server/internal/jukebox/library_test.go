package jukebox

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/nexdynamic/fair-play/internal/devmock"
	"github.com/pocketbase/dbx"
)

type stubResolver struct{ result M }

func (r *stubResolver) Resolve(*Server, string) (M, error) { return Clone(r.result), nil }

func song(n int, artist string) M {
	return M{"uri": "tidal://song/" + string(rune('0'+n)), "service": "tidal", "title": "Song " + string(rune('0'+n)),
		"artist": artist, "album": "Album", "duration": 200.0, "available": true}
}

func libraryOf(t *testing.T, h *harness) (map[string]M, []M, M) {
	t.Helper()
	got := h.get("/api/library", "")
	if got.Status != 200 {
		t.Fatalf("library: %d %v", got.Status, got.Body)
	}
	tracks := map[string]M{}
	for _, raw := range List(got.Body, "tracks") {
		track := raw.(M)
		tracks[Str(Obj(track, "track"), "title")] = track
	}
	collections := []M{}
	for _, raw := range List(got.Body, "collections") {
		collections = append(collections, raw.(M))
	}
	return tracks, collections, Obj(got.Body, "people")
}

func strings_(list []any) []string {
	out := []string{}
	for _, v := range list {
		out = append(out, AnyStr(v))
	}
	return out
}

func TestLibraryTracksNeedSignInAndShowWhoAddedThem(t *testing.T) {
	h := newHarness(t)
	guest, _ := h.join("Guest")
	if got := h.post("/api/library/tracks", guest, M{"track": song(1, "Artist")}); got.Status != http.StatusForbidden {
		t.Fatalf("guest add: %d %v", got.Status, got.Body)
	}
	priya := h.signIn("", "dev-priya")
	token, id := Str(priya.Body, "token"), Str(Obj(priya.Body, "record"), "id")
	if got := h.post("/api/library/tracks", token, M{"track": M{"uri": "file:///etc/passwd", "service": "mpd", "title": "x"}}); got.Status != 400 {
		t.Fatalf("bad track: %d %v", got.Status, got.Body)
	}
	if got := h.post("/api/library/tracks", token, M{"track": song(1, "Artist")}); got.Status != 200 {
		t.Fatalf("add: %d %v", got.Status, got.Body)
	}
	tracks, _, people := libraryOf(t, h)
	track := tracks["Song 1"]
	if Str(track, "addedBy") != id || !Bool(track, "pinned") || Str(track, "enrichment") != "pending" {
		t.Fatalf("track: %v", track)
	}
	if Str(Obj(people, id), "name") != "Priya" || Has(Obj(people, id), "email") {
		t.Fatalf("people: %v", people)
	}
	if got := h.post("/api/library/tracks/remove", token, M{"key": Str(track, "key")}); got.Status != 200 {
		t.Fatalf("remove: %v", got.Body)
	}
	if tracks, _, _ := libraryOf(t, h); len(tracks) != 0 {
		t.Fatalf("unpinned track with nothing holding it stays: %v", tracks)
	}
}

func TestGenresAutocompleteAndCanonicalise(t *testing.T) {
	h := newHarness(t)
	token := Str(h.signIn("", "dev-priya").Body, "token")
	h.post("/api/library/tracks", token, M{"track": song(1, "Artist")})
	tracks, _, _ := libraryOf(t, h)
	key := Str(tracks["Song 1"], "key")
	got := h.post("/api/library/tracks/genres", token, M{"key": key, "genres": []any{"dnb", " drum & bass ", "Office  Bangers"}})
	if got.Status != 200 || !slices.Equal(strings_(List(got.Body, "genres")), []string{"Drum & Bass", "Office Bangers"}) {
		t.Fatalf("genres: %d %v", got.Status, got.Body)
	}
	list := h.get("/api/genres", "")
	names := map[string]M{}
	for _, raw := range List(list.Body, "genres") {
		names[Str(raw.(M), "name")] = raw.(M)
	}
	if !Bool(names["Office Bangers"], "custom") || Num(names["Office Bangers"], "uses") != 1 || Num(names["Drum & Bass"], "uses") != 1 || !has(names, "House") {
		t.Fatalf("vocabulary: %v", names["Office Bangers"])
	}
	// Typed differently later, the custom genre is reused, not duplicated.
	again := h.post("/api/library/tracks/genres", token, M{"key": key, "genres": []any{"office bangers"}})
	if !slices.Equal(strings_(List(again.Body, "genres")), []string{"Office Bangers"}) {
		t.Fatalf("reuse: %v", again.Body)
	}
}

func TestLastFMTagsBecomeGenresUnlessEdited(t *testing.T) {
	lastfm := httptest.NewServer(devmock.LastFMHandler())
	t.Cleanup(lastfm.Close)
	h := newHarness(t, func(c *Config) { c.LastFM = LastFMConfig{APIKey: "key", URL: lastfm.URL} })
	token := Str(h.signIn("", "dev-priya").Body, "token")
	h.post("/api/library/tracks", token, M{"track": song(1, "Marlow Vance feat. Someone")})
	h.post("/api/library/tracks", token, M{"track": song(2, "Marlow Vance")})
	tracks, _, _ := libraryOf(t, h)
	h.post("/api/library/tracks/genres", token, M{"key": Str(tracks["Song 2"], "key"), "genres": []any{"Soul"}})
	for more := true; more; {
		var err error
		if more, err = h.server.enrichNext(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	tracks, _, _ = libraryOf(t, h)
	first, second := tracks["Song 1"], tracks["Song 2"]
	if Str(first, "enrichment") == "pending" || Str(second, "enrichment") == "pending" {
		t.Fatalf("not enriched: %v %v", first, second)
	}
	if !slices.Equal(strings_(List(second, "genres")), []string{"Soul"}) {
		t.Fatalf("an edit wins over Last.fm: %v", second["genres"])
	}
	// Both tracks share a primary artist, so the same tags; noise like "seen live" never becomes a genre.
	for _, genre := range strings_(List(first, "genres")) {
		if _, known := h.server.genres.lookup(genre); !known {
			t.Fatalf("unknown genre %q from tags", genre)
		}
	}
}

func TestImportedPlaylistsSyncDetachAndBelongToTheirOwner(t *testing.T) {
	h := newHarness(t)
	resolver := &stubResolver{M{"provider": "tidal", "kind": "playlist", "id": "p1", "title": "Friday House", "service": "tidal",
		// Typed as the real resolver returns them, not as decoded JSON.
		// Song 3 can't play anywhere (no URI); Song 6 is on a source switched off for now and still joins.
		"tracks": []M{song(1, "A"), song(2, "B"), {"position": 3, "available": false, "title": "Song 3"},
			With(With(song(6, "F"), "available", false), "reason", "Switched off for now.")}}}
	h.server.Playlist = resolver
	priya := Str(h.signIn("", "dev-priya").Body, "token")
	sam := Str(h.signIn("", "dev-sam").Body, "token")

	got := h.post("/api/library/import", priya, M{"url": "https://tidal.com/playlist/p1", "mode": "synced", "genres": []any{"house", "Office Bangers"}})
	if got.Status != 200 || Bool(got.Body, "existing") {
		t.Fatalf("import: %d %v", got.Status, got.Body)
	}
	id := Str(got.Body, "collection")
	if again := h.post("/api/library/import", sam, M{"url": "https://tidal.com/playlist/p1"}); Str(again.Body, "collection") != id || !Bool(again.Body, "existing") {
		t.Fatalf("second import of the same playlist: %v", again.Body)
	}
	tracks, collections, _ := libraryOf(t, h)
	playlist := collections[0]
	if len(collections) != 1 || Str(playlist, "mode") != "synced" || len(List(playlist, "tracks")) != 3 ||
		!slices.Equal(strings_(List(playlist, "genres")), []string{"House", "Office Bangers"}) || has(tracks, "Song 3") || !has(tracks, "Song 6") {
		t.Fatalf("collection: %v tracks %v", playlist, tracks)
	}
	if Bool(tracks["Song 1"], "pinned") || len(List(tracks["Song 1"], "collections")) != 1 {
		t.Fatalf("collection track: %v", tracks["Song 1"])
	}

	// The source drops a track and adds another.
	resolver.result["tracks"] = []M{song(2, "B"), song(4, "D")}
	if got := h.post("/api/library/collections/sync", sam, M{"id": id}); got.Status != 200 {
		t.Fatalf("sync: %v", got.Body)
	}
	tracks, collections, _ = libraryOf(t, h)
	if has(tracks, "Song 1") || !has(tracks, "Song 4") || len(List(collections[0], "tracks")) != 2 {
		t.Fatalf("after sync: %v", tracks)
	}

	// Anyone signed in can tag it; only its owner can detach or remove it.
	if got := h.post("/api/library/collections/update", sam, M{"id": id, "genres": []any{"Deep House"}}); got.Status != 200 {
		t.Fatalf("tag: %v", got.Body)
	}
	if got := h.post("/api/library/collections/detach", sam, M{"id": id}); got.Status != 403 {
		t.Fatalf("detach by another person: %d", got.Status)
	}
	if got := h.post("/api/library/tracks", priya, M{"track": song(5, "E"), "collection": id}); got.Status != 400 {
		t.Fatalf("editing a synced playlist: %d", got.Status)
	}
	if got := h.post("/api/library/collections/detach", priya, M{"id": id}); got.Status != 200 {
		t.Fatalf("detach: %v", got.Body)
	}
	if got := h.post("/api/library/tracks", sam, M{"track": song(5, "E"), "collection": id}); got.Status != 200 {
		t.Fatalf("add to a managed playlist: %v", got.Body)
	}
	// The library is the office's: anyone who can change it can remove a playlist.
	if got := h.post("/api/library/collections/remove", sam, M{"id": id}); got.Status != 200 {
		t.Fatalf("remove by another person: %v", got.Body)
	}
	if tracks, collections, _ := libraryOf(t, h); len(tracks) != 0 || len(collections) != 0 {
		t.Fatalf("removing the playlist leaves nothing behind: %v %v", tracks, collections)
	}
}

func TestLikesHoldTracksAndShowWhoLikesThem(t *testing.T) {
	h := newHarness(t)
	key := Str(h.server.PlayerPayload(M{"status": "play", "service": "tidal", "uri": "tidal://song/42", "title": "Liked"}), "likeKey")
	priya := h.signIn("", "dev-priya")
	token, id := Str(priya.Body, "token"), Str(Obj(priya.Body, "record"), "id")
	if got := h.post("/api/likes", token, M{"key": key, "liked": true}); got.Status != 200 {
		t.Fatalf("like: %v", got.Body)
	}
	tracks, _, people := libraryOf(t, h)
	liked := tracks["Liked"]
	if !slices.Equal(strings_(List(liked, "likedBy")), []string{id}) || Str(liked, "addedBy") != id || Str(Obj(people, id), "name") == "" {
		t.Fatalf("liked track: %v", liked)
	}
	if got := h.post("/api/likes", token, M{"key": key, "liked": false}); got.Status != 200 {
		t.Fatalf("unlike: %v", got.Body)
	}
	if tracks, _, _ := libraryOf(t, h); len(tracks) != 0 {
		t.Fatalf("unliked track with nothing else holding it: %v", tracks)
	}
}

func has(m map[string]M, key string) bool { _, ok := m[key]; return ok }

func TestRemovingTracksHidesThemUntilRestoredOrAddedAgain(t *testing.T) {
	h := newHarness(t)
	priya := Str(h.signIn("", "dev-priya").Body, "token")
	sam := Str(h.signIn("", "dev-sam").Body, "token")
	for i := 1; i <= 3; i++ {
		h.post("/api/library/tracks", priya, M{"track": song(i, "Artist")})
	}
	tracks, _, _ := libraryOf(t, h)
	liked, other := Str(tracks["Song 1"], "key"), Str(tracks["Song 2"], "key")
	if _, err := h.app.DB().NewQuery(`INSERT INTO track_likes (trackKey, person, votedAt) VALUES ({:key}, 'someone', 1)`).
		Bind(dbx.Params{"key": liked}).Execute(); err != nil {
		t.Fatal(err)
	}

	// Anyone signed in can take tracks out, even one held by someone's like.
	if got := h.post("/api/library/tracks/remove", sam, M{"keys": []any{liked, other}}); got.Status != 200 {
		t.Fatalf("remove: %v", got.Body)
	}
	if tracks, _, _ := libraryOf(t, h); len(tracks) != 1 || !has(tracks, "Song 3") {
		t.Fatalf("after remove: %v", tracks)
	}
	if pool, err := h.server.vibePool(); err != nil || len(pool) != 1 {
		t.Fatalf("vibe pool still has removed tracks: %d %v", len(pool), err)
	}

	// Undo brings them back exactly, likes included.
	if got := h.post("/api/library/tracks/restore", sam, M{"keys": []any{liked}}); got.Status != 200 {
		t.Fatalf("restore: %v", got.Body)
	}
	tracks, _, _ = libraryOf(t, h)
	if !has(tracks, "Song 1") || Num(tracks["Song 1"], "count") != 1 || has(tracks, "Song 2") {
		t.Fatalf("after restore: %v", tracks)
	}
	// Adding it again on purpose does too.
	h.post("/api/library/tracks", priya, M{"track": song(2, "Artist")})
	if tracks, _, _ := libraryOf(t, h); !has(tracks, "Song 2") {
		t.Fatalf("added again: %v", tracks)
	}
	if got := h.post("/api/library/tracks/remove", "", M{"key": liked}); got.Status == 200 {
		t.Fatalf("remove without signing in: %v", got.Body)
	}
}
