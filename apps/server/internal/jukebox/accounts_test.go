package jukebox

import (
	"slices"
	"testing"
	"time"
)

func TestAccountsFollowTheirOwnersSchedule(t *testing.T) {
	now := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC) // a Friday
	h := newHarness(t, func(cfg *Config) { cfg.Now = func() time.Time { return now } })
	h.personal("tidal")
	s := h.server
	if err := s.setOwner("tidal", "ollie1234567890"); err != nil {
		t.Fatal(err)
	}
	on := func() bool {
		rows, err := s.accountRows()
		if err != nil {
			t.Fatal(err)
		}
		return s.accountOn(rows["tidal"])
	}
	settings := func(body M) {
		t.Helper()
		body["source"] = "tidal"
		if err := s.SetAccountSettings("tidal", body, "ollie1234567890"); err != nil {
			t.Fatal(err)
		}
	}
	if on() {
		t.Fatal("on before anyone switched it on")
	}
	settings(M{"schedule": "weekdays", "offAt": "", "waiting": "fallback", "ownerOnly": false})
	if !on() {
		t.Fatal("a weekday schedule did not switch it on")
	}
	if err := s.SetMusicAccount("tidal", false, "", "Priya"); err != nil {
		t.Fatal(err)
	}
	if on() {
		t.Fatal("the schedule overrode a switch off by hand")
	}
	now = now.Add(24 * time.Hour) // Saturday
	if on() {
		t.Fatal("on at the weekend")
	}
	now = now.Add(48 * time.Hour) // Monday, a new day
	if !on() {
		t.Fatal("the schedule did not come back on Monday")
	}
	settings(M{"schedule": "weekdays", "offAt": "09:30", "waiting": "fallback", "ownerOnly": false})
	if on() {
		t.Fatal("still on after its switch-off time")
	}
	if err := s.SetMusicAccount("tidal", true, "", "Priya"); err != nil {
		t.Fatal(err)
	}
	if !on() {
		t.Fatal("switched on by hand after the switch-off time, but off")
	}
}

func TestOnlyTheOwnerChangesSettingsOrSwitchesAnAccountTheyKeep(t *testing.T) {
	h := newHarness(t)
	h.personal("tidal")
	s := h.server
	if err := s.setOwner("tidal", "ollie1234567890"); err != nil {
		t.Fatal(err)
	}
	keep := M{"schedule": "", "offAt": "", "waiting": "hold", "ownerOnly": true}
	if err := s.SetAccountSettings("tidal", keep, "priya1234567890"); err == nil {
		t.Fatal("someone else changed the owner's settings")
	}
	if err := s.SetAccountSettings("tidal", M{"schedule": "", "offAt": "25:00", "waiting": "hold", "ownerOnly": true}, "ollie1234567890"); err == nil {
		t.Fatal("accepted an impossible switch-off time")
	}
	if err := s.SetAccountSettings("tidal", keep, "ollie1234567890"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetMusicAccount("tidal", true, "priya1234567890", "Priya"); err == nil {
		t.Fatal("someone else switched on an account its owner keeps")
	}
	if err := s.SetMusicAccount("tidal", true, "ollie1234567890", "Quinn"); err != nil {
		t.Fatal(err)
	}
	accounts, err := s.MusicAccounts()
	if err != nil {
		t.Fatal(err)
	}
	account := accounts[0].(M)
	if !Bool(account, "enabled") || Str(account, "changedBy") != "Quinn" || Str(account, "whileOff") != "hold" || !Bool(account, "ownerOnly") {
		t.Fatalf("account = %v", account)
	}
}

func TestRequestsOnAnOffAccountFollowItsWaitingPolicy(t *testing.T) {
	h := newHarness(t)
	h.personal("tidal")
	_, ed := h.join("Ed")
	edID := Str(Obj(ed, "person"), "id")
	if edID == "" {
		edID = Str(ed, "id")
	}
	s := h.server
	if err := s.setOwner("tidal", "ollie1234567890"); err != nil {
		t.Fatal(err)
	}
	// Picked from search on Tidal; the same track is in the library, matched on Spotify.
	track := M{"service": "tidal", "uri": "tidal://song/1", "title": "Night Ferry", "artist": "The Halyards", "duration": 274.0}
	key := trackLibraryKey(track)
	if _, err := h.app.DB().NewQuery(`INSERT INTO library_tracks (trackKey, track, addedAt) VALUES ({:key}, {:track}, 1)`).
		Bind(map[string]any{"key": key, "track": `{"service":"tidal","uri":"tidal://song/1","title":"Night Ferry","artist":"The Halyards","duration":274}`}).Execute(); err != nil {
		t.Fatal(err)
	}
	if err := s.saveLink(key, "spotify", M{"service": "spop", "uri": "spotify:track:a", "source": "Spotify", "title": "Night Ferry"}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetMusicAccount("tidal", true, "", "Quinn"); err != nil {
		t.Fatal(err)
	}
	if err := s.addRequests(edID, []M{track}, false); err != nil {
		t.Fatal(err)
	}
	if err := s.SetMusicAccount("tidal", false, "", "Quinn"); err != nil {
		t.Fatal(err)
	}
	policy := func(waiting string) {
		t.Helper()
		if err := s.SetAccountSettings("tidal", M{"schedule": "", "offAt": "", "waiting": waiting, "ownerOnly": false}, "ollie1234567890"); err != nil {
			t.Fatal(err)
		}
	}
	playable := func() int {
		t.Helper()
		queue, err := s.PlayableQueue()
		if err != nil {
			t.Fatal(err)
		}
		return len(queue)
	}
	if playable() != 1 {
		t.Fatal("fallback did not play the Spotify match")
	}
	policy("hold")
	if playable() != 0 {
		t.Fatal("hold played another version")
	}
	if err := s.skipOffRequests(); err != nil {
		t.Fatal(err)
	}
	if waiting, _ := s.waiting(); len(waiting) != 1 {
		t.Fatal("hold dropped the request")
	}
	policy("skip")
	if err := s.skipOffRequests(); err != nil {
		t.Fatal(err)
	}
	if waiting, _ := s.waiting(); len(waiting) != 0 {
		t.Fatal("skip kept the request waiting")
	}
	queue, err := s.GetQueue()
	if err != nil {
		t.Fatal(err)
	}
	failed := List(queue, "failed")
	if len(failed) != 1 || Str(failed[0].(M), "error") != "Tidal was switched off." {
		t.Fatalf("failed = %v", failed)
	}
}

func TestSwitchedOffAccountsCanStillBeSearched(t *testing.T) {
	h := newHarness(t, func(cfg *Config) {
		cfg.DisabledServices = map[string]bool{"ytmusic": true, "soundcloud": true}
	})
	h.personal("spotify")
	s := h.server
	token, _ := h.join("Alex")
	song := M{"type": "song", "service": "spop", "uri": "spotify:track:4uLU6hMCjMI75M1A2tKUQC", "title": "Night Ferry", "artist": "The Halyards", "duration": 274.0}
	fake := &searchOnly{found: searchFound(song)}
	s.Live = fake

	if s.ServiceEnabled("spotify") || !s.ServiceSearchable("spotify") {
		t.Fatal("an account nobody has switched on should be searchable but not playable")
	}
	found := h.get("/api/search?q=night+ferry&source=spotify", token)
	tracks := List(found.Body, "tracks")
	if found.Status != 200 || len(tracks) != 1 || !Bool(tracks[0].(M), "unavailable") {
		t.Fatalf("search: %d %v (searches %v)", found.Status, found.Body, fake.terms)
	}
	if got := h.post("/api/request", token, M{"track": tracks[0]}); got.Status == 200 {
		t.Fatalf("a switched-off track was queued: %v", got.Body)
	}
	queue := h.get("/api/queue", token).Body
	if slices.Contains(strings_(List(queue, "sources")), "spotify") || !slices.Contains(strings_(List(queue, "catalogue")), "spotify") {
		t.Fatalf("sources %v catalogue %v", List(queue, "sources"), List(queue, "catalogue"))
	}

	// A source switched off for the whole player is neither.
	s.Cfg.DisabledServices["spotify"] = true
	if s.ServiceSearchable("spotify") || s.TrackEntry(song) != nil {
		t.Fatal("a disabled source was searchable")
	}
}
