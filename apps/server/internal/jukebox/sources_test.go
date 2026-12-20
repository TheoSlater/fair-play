package jukebox

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"
)

func searchFound(items ...M) M {
	list := make([]any, len(items))
	for i, item := range items {
		list[i] = item
	}
	return M{"navigation": M{"lists": []any{M{"items": list}}}}
}

func TestBestMatchIsTheSameRecordingOnly(t *testing.T) {
	original := M{"title": "Night Ferry (feat. Ada) - 2011 Remaster", "artist": "The Halyards, Ada", "duration": 274.0,
		"service": "tidal", "uri": "tidal://song/1"}
	same := M{"type": "song", "service": "spop", "uri": "spotify:track:a", "title": "Night Ferry", "artist": "The Halyards", "duration": 275.0}
	live := M{"type": "song", "service": "spop", "uri": "spotify:track:b", "title": "Night Ferry (Live)", "artist": "The Halyards", "duration": 274.0}
	long := M{"type": "song", "service": "spop", "uri": "spotify:track:c", "title": "Night Ferry", "artist": "The Halyards", "duration": 320.0}
	other := M{"type": "song", "service": "spop", "uri": "spotify:track:d", "title": "Night Ferry", "artist": "Somebody Else", "duration": 274.0}
	tidal := M{"type": "song", "service": "tidal", "uri": "tidal://song/9", "title": "Night Ferry", "artist": "The Halyards", "duration": 274.0}

	got := bestMatch(original, "spotify", searchFound(live, long, other, tidal, same))
	if Str(got, "uri") != "spotify:track:a" || Str(got, "service") != "spop" || Str(got, "source") != "Spotify" {
		t.Fatalf("match = %v", got)
	}
	if got := bestMatch(original, "spotify", searchFound(live, long, other)); got != nil {
		t.Fatalf("a different recording matched: %v", got)
	}
	// A source that gives no length still matches on title and artist.
	noLength := M{"type": "song", "service": "ytmusic", "uri": "ytmusic/song@x", "title": "Night Ferry", "artist": "The Halyards"}
	if got := bestMatch(original, "ytmusic", searchFound(noLength)); Str(got, "uri") != "ytmusic/song@x" {
		t.Fatalf("no-length match = %v", got)
	}
}

func TestChooseVersionOrder(t *testing.T) {
	track := M{"title": "Night Ferry", "service": "tidal", "uri": "tidal://song/1", "genres": []any{"Jazz"}}
	links := map[string]M{
		"spotify": {"service": "spop", "uri": "spotify:track:a", "source": "Spotify", "duration": 275.0},
		"ytmusic": {"service": "ytmusic", "uri": "ytmusic/song@x", "source": "YouTube Music"},
	}
	all := map[string]bool{"tidal": true, "spotify": true, "ytmusic": true}

	// A vibe: the original while it is on.
	if got, _ := chooseVersion(track, nil, links, all); Str(got, "uri") != "tidal://song/1" {
		t.Fatalf("vibe = %v", got)
	}
	// A person's library request: their own account first.
	got, _ := chooseVersion(track, []string{"ytmusic"}, links, all)
	if Str(got, "uri") != "ytmusic/song@x" || Str(got, "title") != "Night Ferry" || got["genres"] == nil || Str(got, "versionOf") == "" {
		t.Fatalf("own account = %v", got)
	}
	// Their account has no match: the original.
	if got, _ := chooseVersion(track, []string{"soundcloud"}, links, map[string]bool{"soundcloud": true, "tidal": true}); Str(got, "uri") != "tidal://song/1" {
		t.Fatalf("no own match = %v", got)
	}
	// The original is off: any other match that is on.
	if got, _ := chooseVersion(track, nil, links, map[string]bool{"spotify": true}); Str(got, "uri") != "spotify:track:a" {
		t.Fatalf("fallback = %v", got)
	}
	// Nothing on can play it.
	if _, ok := chooseVersion(track, nil, links, map[string]bool{"soundcloud": true}); ok {
		t.Fatal("played with no source on")
	}
	// A search pick (no links) plays only from its own source.
	if _, ok := chooseVersion(track, nil, nil, map[string]bool{"spotify": true}); ok {
		t.Fatal("a search pick switched source")
	}
}

func accountFor(body M, source string) M {
	for _, a := range List(body, "accounts") {
		if account, ok := a.(M); ok && Str(account, "source") == source {
			return account
		}
	}
	return nil
}

func TestMusicAccountOwnership(t *testing.T) {
	h := newHarness(t)
	h.personal("tidal")
	quinn, _ := h.join("Quinn")
	drew, _ := h.join("Drew")

	// Unowned: nobody can switch it on until someone claims it.
	if r := h.post("/api/accounts", drew, M{"source": "tidal", "enabled": true}); r.Status == 200 {
		t.Fatalf("switched on an unowned account: %v", r.Body)
	}
	r := h.post("/api/accounts/owner", quinn, M{"source": "tidal", "claim": true})
	if r.Status != 200 || Str(accountFor(r.Body, "tidal"), "owner") != "Quinn" {
		t.Fatalf("claim: %d %v", r.Status, r.Body)
	}
	// Owned by someone else: no taking it, and no letting it go.
	if r := h.post("/api/accounts/owner", drew, M{"source": "tidal", "claim": true}); r.Status == 200 {
		t.Fatal("took someone else's account")
	}
	if r := h.post("/api/accounts/owner", drew, M{"source": "tidal", "claim": false}); r.Status == 200 {
		t.Fatal("let go of someone else's account")
	}
	if r := h.post("/api/accounts", quinn, M{"source": "tidal", "enabled": true}); r.Status != 200 || !Bool(accountFor(r.Body, "tidal"), "enabled") {
		t.Fatalf("switch on: %d %v", r.Status, r.Body)
	}
	// Letting it go switches it off and leaves it free to claim.
	r = h.post("/api/accounts/owner", quinn, M{"source": "tidal", "claim": false})
	if account := accountFor(r.Body, "tidal"); r.Status != 200 || Bool(account, "enabled") || Str(account, "ownerId") != "" {
		t.Fatalf("release: %d %v", r.Status, r.Body)
	}
	if r := h.post("/api/accounts/owner", drew, M{"source": "tidal", "claim": true}); r.Status != 200 || Str(accountFor(r.Body, "tidal"), "owner") != "Drew" {
		t.Fatalf("claim after release: %d %v", r.Status, r.Body)
	}
}

func TestLibraryRequestPlaysFromAMatchedSource(t *testing.T) {
	h := newHarness(t)
	h.personal("tidal", "ytmusic")
	_, ed := h.join("Ed")
	edID := Str(Obj(ed, "person"), "id")
	if edID == "" {
		edID = Str(ed, "id")
	}
	s := h.server
	track := M{"service": "tidal", "uri": "tidal://song/1", "title": "Night Ferry", "artist": "The Halyards", "duration": 274.0}
	key := trackLibraryKey(track)
	raw := `{"service":"tidal","uri":"tidal://song/1","title":"Night Ferry","artist":"The Halyards","duration":274}`
	if _, err := h.app.DB().NewQuery(`INSERT INTO library_tracks (trackKey, track, addedAt) VALUES ({:key}, {:track}, 1)`).
		Bind(map[string]any{"key": key, "track": raw}).Execute(); err != nil {
		t.Fatal(err)
	}
	if err := s.saveLink(key, "spotify", M{"service": "spop", "uri": "spotify:track:a", "source": "Spotify", "title": "Night Ferry"}); err != nil {
		t.Fatal(err)
	}
	if err := s.saveLink(key, "ytmusic", M{"service": "ytmusic", "uri": "ytmusic/song@x", "source": "YouTube Music", "title": "Night Ferry"}); err != nil {
		t.Fatal(err)
	}
	if err := s.setOwner("ytmusic", edID); err != nil {
		t.Fatal(err)
	}
	if err := s.SetMusicAccount("ytmusic", true, "", "Ed"); err != nil {
		t.Fatal(err)
	}
	// Tidal is off; the request was made from the library.
	request := Clone(track)
	request["library"] = true
	if err := s.addRequests(edID, []M{request}, false); err != nil {
		t.Fatal(err)
	}
	queue, err := s.PlayableQueue()
	if err != nil || len(queue) != 1 {
		t.Fatalf("playable = %v, %v", queue, err)
	}
	enabled, rows, links, err := s.versionContext()
	if err != nil {
		t.Fatal(err)
	}
	// Ed's own account comes before Spotify, which is on too.
	if got, ok := s.requestVersion(queue[0], enabled, rows, links); !ok || Str(got, "uri") != "ytmusic/song@x" {
		t.Fatalf("version = %v", got)
	}
	// A like on the version counts for the library track.
	if got := s.libraryKeyForURI("ytmusic/song@x"); got != key {
		t.Fatalf("like key = %q", got)
	}
}

func TestSchemaAddsOwnerToAnExistingAccountsTable(t *testing.T) {
	h := newHarness(t)
	access, err := h.app.FindCollectionByNameOrId("source_access")
	if err != nil {
		t.Fatal(err)
	}
	access.Fields.RemoveByName("owner")
	if err := h.app.Save(access); err != nil {
		t.Fatal(err)
	}
	if err := EnsureSchema(h.app, h.server.Cfg.Google); err != nil {
		t.Fatal(err)
	}
	if _, err := h.server.accountRows(); err != nil {
		t.Fatalf("owner column missing after upgrade: %v", err)
	}
}

type searchOnly struct {
	Transport
	found M
	terms []string
}

func (f *searchOnly) SearchPlugin(_ context.Context, plugin, term string) (M, error) {
	f.terms = append(f.terms, plugin+":"+term)
	return f.found, nil
}

func TestLinkNextMatchesAndRemembersMisses(t *testing.T) {
	h := newHarness(t, func(cfg *Config) {
		cfg.DisabledServices = map[string]bool{"tidal": true, "ytmusic": true, "soundcloud": true}
	})
	s := h.server
	fake := &searchOnly{found: searchFound(M{"type": "song", "service": "spop", "uri": "spotify:track:a", "title": "Night Ferry", "artist": "The Halyards", "duration": 274.0})}
	s.Live = fake
	track := M{"service": "tidal", "uri": "tidal://song/1", "title": "Night Ferry", "artist": "The Halyards", "duration": 274.0}
	key := trackLibraryKey(track)
	if _, err := h.app.DB().NewQuery(`INSERT INTO library_tracks (trackKey, track, addedAt) VALUES ({:key}, {:track}, 1)`).
		Bind(map[string]any{"key": key, "track": `{"service":"tidal","uri":"tidal://song/1","title":"Night Ferry","artist":"The Halyards","duration":274}`}).Execute(); err != nil {
		t.Fatal(err)
	}
	more, err := s.linkNext(context.Background())
	if err != nil || !more {
		t.Fatalf("linkNext = %v, %v (searched %v)", more, err, fake.terms)
	}
	links, _ := s.libraryLinks(key)
	if Str(links[key]["spotify"], "uri") != "spotify:track:a" {
		t.Fatalf("links = %v (searched %v)", links, fake.terms)
	}
	// Matched: nothing left to search.
	if more, err := s.linkNext(context.Background()); err != nil || more {
		t.Fatalf("second linkNext = %v, %v", more, err)
	}
}

// matcherBlocks answers people at once; the matcher's search hangs until cancelled.
type matcherBlocks struct {
	Transport
	matcherTerm string
}

func (f *matcherBlocks) SearchPlugin(ctx context.Context, plugin, term string) (M, error) {
	if term == f.matcherTerm {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	return searchFound(), nil
}

func TestMatcherGivesItsSlotToAPerson(t *testing.T) {
	h := newHarness(t, func(cfg *Config) {
		cfg.DisabledServices = map[string]bool{"tidal": true, "ytmusic": true, "soundcloud": true}
	})
	s := h.server
	track := M{"service": "tidal", "uri": "tidal://song/1", "title": "Night Ferry", "artist": "The Halyards", "duration": 274.0}
	s.Live = &matcherBlocks{matcherTerm: searchTerm(track)}
	key := trackLibraryKey(track)
	if _, err := h.app.DB().NewQuery(`INSERT INTO library_tracks (trackKey, track, addedAt) VALUES ({:key}, {:track}, 1)`).
		Bind(map[string]any{"key": key, "track": `{"service":"tidal","uri":"tidal://song/1","title":"Night Ferry","artist":"The Halyards","duration":274}`}).Execute(); err != nil {
		t.Fatal(err)
	}
	type outcome struct {
		more bool
		err  error
	}
	matched := make(chan outcome, 1)
	go func() { more, err := s.linkNext(context.Background()); matched <- outcome{more, err} }()
	for deadline := time.Now().Add(2 * time.Second); len(s.searching) == 0; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the matcher never took a slot")
		}
	}
	// Everyone else's slots are taken too: the search is full.
	for i := 1; i < searchSlots; i++ {
		s.searching <- struct{}{}
	}
	start := time.Now()
	if _, err := s.SearchSources(context.Background(), "Night Ferry", "spotify"); err != nil {
		t.Fatalf("person's search: %v", err)
	}
	if waited := time.Since(start); waited > time.Second {
		t.Fatalf("person waited %v for the matcher's slot", waited)
	}
	got := <-matched
	if !got.more || !errors.Is(got.err, errSourceBusy) {
		t.Fatalf("matcher = %v, %v", got.more, got.err)
	}
	// Making way isn't a miss: the track is searched again later.
	var n int
	if err := h.app.DB().NewQuery(`SELECT count(*) FROM track_links`).Row(&n); err != nil || n != 0 {
		t.Fatalf("links after yielding = %d, %v", n, err)
	}
}

// concurrentSearches counts how many searches run at once.
type concurrentSearches struct {
	Transport
	mu        sync.Mutex
	now, most int
	calls     int
}

func (f *concurrentSearches) SearchPlugin(ctx context.Context, plugin, term string) (M, error) {
	f.mu.Lock()
	f.now++
	f.calls++
	f.most = max(f.most, f.now)
	f.mu.Unlock()
	time.Sleep(50 * time.Millisecond)
	f.mu.Lock()
	f.now--
	f.mu.Unlock()
	return searchFound(), nil
}

func TestMatcherSearchesTwoThirdsOfTheSlotsAtOnce(t *testing.T) {
	h := newHarness(t, func(cfg *Config) {
		cfg.DisabledServices = map[string]bool{"tidal": true, "ytmusic": true, "soundcloud": true}
	})
	s := h.server
	fake := &concurrentSearches{}
	s.Live = fake
	for i := range 6 {
		track := fmt.Sprintf(`{"service":"tidal","uri":"tidal://song/%d","title":"Song %d","artist":"Band","duration":200}`, i, i)
		if _, err := h.app.DB().NewQuery(`INSERT INTO library_tracks (trackKey, track, addedAt) VALUES ({:key}, {:track}, {:at})`).
			Bind(map[string]any{"key": fmt.Sprintf("key%d", i), "track": track, "at": i}).Execute(); err != nil {
			t.Fatal(err)
		}
	}
	if more, err := s.linkNext(context.Background()); err != nil || !more {
		t.Fatalf("linkNext = %v, %v", more, err)
	}
	if fake.calls != 4 || fake.most != 4 || linkWorkers != 4 {
		t.Fatalf("searched %d, at most %d at once", fake.calls, fake.most)
	}
	if len(s.searching) != 0 || s.linkHeld.Load() != 0 {
		t.Fatalf("slots still held: %d (matcher %d)", len(s.searching), s.linkHeld.Load())
	}
	// Someone is searching: the matcher leaves the slots alone.
	s.searching <- struct{}{}
	if _, err := s.linkNext(context.Background()); !errors.Is(err, errSourceBusy) || fake.calls != 4 {
		t.Fatalf("matcher searched while a person was: %v, %d calls", err, fake.calls)
	}
	<-s.searching
	if more, err := s.linkNext(context.Background()); err != nil || !more || fake.calls != 6 {
		t.Fatalf("rest = %v, %v, %d calls", more, err, fake.calls)
	}
	var n int
	if err := h.app.DB().NewQuery(`SELECT count(*) FROM track_links`).Row(&n); err != nil || n != 6 {
		t.Fatalf("links = %d, %v", n, err)
	}
}
