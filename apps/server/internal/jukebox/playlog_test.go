package jukebox

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/nexdynamic/fair-play/internal/devmock"
	"github.com/pocketbase/dbx"
)

type playRow struct {
	ID         string  `db:"id"`
	StartedAt  float64 `db:"startedAt"`
	EndedAt    float64 `db:"endedAt"`
	Listened   float64 `db:"listened"`
	TrackKey   string  `db:"trackKey"`
	Track      string  `db:"track"`
	Genres     string  `db:"genres"`
	Origin     string  `db:"origin"`
	Person     string  `db:"person"`
	Vibe       string  `db:"vibe"`
	VibeBy     string  `db:"vibeBy"`
	Ending     string  `db:"ending"`
	EndedBy    string  `db:"endedBy"`
	PeakVolume float64 `db:"peakVolume"`
	Estimated  bool    `db:"estimated"`
}

func (r playRow) uri() string {
	track := M{}
	_ = json.Unmarshal([]byte(r.Track), &track)
	return Str(track, "uri")
}

type eventRow struct {
	Kind   string `db:"kind"`
	Person string `db:"person"`
	Play   string `db:"play"`
	Data   string `db:"data"`
}

func (h *harness) plays() []playRow {
	h.t.Helper()
	var rows []playRow
	h.server.mu.RLock()
	defer h.server.mu.RUnlock()
	if err := h.app.DB().NewQuery(`SELECT * FROM plays ORDER BY startedAt, rowid`).All(&rows); err != nil {
		h.t.Fatal(err)
	}
	return rows
}

func (h *harness) playOf(uri string) (playRow, bool) {
	for _, row := range h.plays() {
		if row.uri() == uri {
			return row, true
		}
	}
	return playRow{}, false
}

func (h *harness) playEvents() []eventRow {
	h.t.Helper()
	var rows []eventRow
	h.server.mu.RLock()
	defer h.server.mu.RUnlock()
	if err := h.app.DB().NewQuery(`SELECT kind, person, play, data FROM play_events ORDER BY at, rowid`).All(&rows); err != nil {
		h.t.Fatal(err)
	}
	return rows
}

func (h *harness) request(token, uri string) {
	h.t.Helper()
	if r := h.post("/api/request", token, M{"track": devmock.SongItem(devmock.MustTrack(uri))}); r.Status != 200 {
		h.t.Fatalf("request %s: %+v", uri, r)
	}
}

func TestPlayLogFollowsRequestsSkipsFinishesAndTakeovers(t *testing.T) {
	h, _, _ := liveHarness(t, false)
	h.server.Plays.quiet = 80 * time.Millisecond
	alex, alexBody := h.join("Alex")
	pat, _ := h.join("Pat")
	alexID := Str(alexBody, "id")
	h.request(alex, "tidal://song/1001")
	h.request(alex, "tidal://song/1002")
	h.request(pat, "tidal://song/1003")

	if r := h.post("/api/playback", alex, M{"action": "start"}); r.Status != 200 {
		t.Fatalf("start: %+v", r)
	}
	eventually(t, func() bool { row, ok := h.playOf("tidal://song/1001"); return ok && row.EndedAt == 0 })
	if r := h.post("/api/playback", alex, M{"action": "pause"}); r.Status != 200 {
		t.Fatalf("pause: %+v", r)
	}
	eventually(t, func() bool { return h.playbackMode() == "paused" })
	if r := h.post("/api/playback", alex, M{"action": "resume"}); r.Status != 200 {
		t.Fatalf("resume: %+v", r)
	}
	eventually(t, func() bool { return h.playbackMode() == "playing" })

	// Three quick changes settle into one logged change.
	for _, level := range []int{30, 35, 38} {
		if r := h.post("/api/volume", alex, M{"action": "set", "volume": level}); r.Status != 200 {
			t.Fatalf("volume: %+v", r)
		}
	}
	eventually(t, func() bool {
		for _, event := range h.playEvents() {
			if event.Kind == "volume" {
				return true
			}
		}
		return false
	})

	if r := h.post("/api/playback", alex, M{"action": "next"}); r.Status != 200 {
		t.Fatalf("next: %+v", r)
	}
	eventually(t, func() bool { row, ok := h.playOf("tidal://song/1001"); return ok && row.EndedAt > 0 })
	first, _ := h.playOf("tidal://song/1001")
	if first.Origin != "request" || first.Person != alexID || first.Ending != "skipped" || first.EndedBy != alexID {
		t.Fatalf("skipped play = %+v", first)
	}
	if first.TrackKey == "" || first.Estimated {
		t.Fatalf("skipped play identity = %+v", first)
	}

	// Pat's track plays to its end, then Alex's second request starts.
	eventually(t, func() bool { return h.currentURI() == "tidal://song/1003" && h.playbackMode() == "playing" })
	devmock.Update(func(p *devmock.PlayerState) {
		p.SeekBase, p.Since = p.Track.Duration-0.3, float64(time.Now().UnixNano())/1e9
	})
	eventually(t, func() bool { row, ok := h.playOf("tidal://song/1003"); return ok && row.EndedAt > 0 })
	if row, _ := h.playOf("tidal://song/1003"); row.Ending != "finished" || row.EndedBy != "" {
		t.Fatalf("finished play = %+v", row)
	}

	// Someone plays their own music on the speakers.
	eventually(t, func() bool { row, ok := h.playOf("tidal://song/1002"); return ok && row.EndedAt == 0 })
	devmock.SetTrack(devmock.MustTrack("tidal://song/2001"))
	eventually(t, func() bool { _, ok := h.playOf("tidal://song/2001"); return ok })
	if row, _ := h.playOf("tidal://song/1002"); row.Ending != "takeover" {
		t.Fatalf("taken over play = %+v", row)
	}
	if row, _ := h.playOf("tidal://song/2001"); row.Origin != "outside" || row.Person != "" || row.EndedAt != 0 {
		t.Fatalf("outside play = %+v", row)
	}

	kinds := map[string]eventRow{}
	volumes := 0
	for _, event := range h.playEvents() {
		kinds[event.Kind] = event
		if event.Kind == "volume" {
			volumes++
		}
	}
	for _, kind := range []string{"start", "pause", "resume", "skip", "volume", "takeover"} {
		if _, ok := kinds[kind]; !ok {
			t.Fatalf("no %s event in %+v", kind, h.playEvents())
		}
	}
	if volumes != 1 {
		t.Fatalf("volume changes were not debounced: %d events", volumes)
	}
	volume := M{}
	_ = json.Unmarshal([]byte(kinds["volume"].Data), &volume)
	if Num(volume, "from") != 42 || Num(volume, "to") != 38 || kinds["volume"].Person != alexID {
		t.Fatalf("volume event = %+v", kinds["volume"])
	}
	if skip := kinds["skip"]; skip.Person != alexID || skip.Play != first.ID {
		t.Fatalf("skip event = %+v, first play %s", skip, first.ID)
	}
}

func TestPlayLogRecordsWhoStartedAVibe(t *testing.T) {
	h, _, _ := liveHarness(t, false)
	alex, alexBody := h.join("Alex")
	for _, uri := range []string{"tidal://song/1001", "tidal://song/1002", "tidal://song/1003"} {
		h.shelve(uri, "House")
	}
	if r := h.post("/api/vibe", alex, M{"vibe": "House"}); r.Status != 200 {
		t.Fatalf("vibe: %+v", r)
	}
	eventually(t, func() bool {
		for _, row := range h.plays() {
			if row.Origin == "vibe" {
				return true
			}
		}
		return false
	})
	var vibe playRow
	for _, row := range h.plays() {
		if row.Origin == "vibe" {
			vibe = row
		}
	}
	if vibe.Vibe != "House" || vibe.VibeBy != Str(alexBody, "id") || vibe.Person != "" || vibe.Genres != `["House"]` {
		t.Fatalf("vibe play = %+v", vibe)
	}
	if r := h.post("/api/vibe", alex, M{"vibe": nil}); r.Status != 200 {
		t.Fatalf("clear vibe: %+v", r)
	}
	var on, off bool
	for _, event := range h.playEvents() {
		on = on || (event.Kind == "vibe-on" && event.Person == Str(alexBody, "id"))
		off = off || (event.Kind == "vibe-off" && event.Person == Str(alexBody, "id"))
	}
	if !on || !off {
		t.Fatalf("vibe events = %+v", h.playEvents())
	}
}

func TestPlayLogBackfillsEarlierRequestsOnce(t *testing.T) {
	h := newHarness(t)
	key := h.shelve("tidal://song/1001", "House")
	played, _ := json.Marshal(devmock.SongItem(devmock.MustTrack("tidal://song/1001")))
	failed, _ := json.Marshal(devmock.SongItem(devmock.MustTrack("tidal://song/1002")))
	waiting, _ := json.Marshal(devmock.SongItem(devmock.MustTrack("tidal://song/1003")))
	for _, r := range []struct {
		number, played float64
		track          []byte
		error          string
	}{{1, 1, played, ""}, {2, -1, failed, "Couldn’t play it."}, {3, 0, waiting, ""}} {
		if _, err := h.app.DB().NewQuery(`INSERT INTO requests (number, person, session, track, created, played, error, position)
			VALUES ({:number}, 'p1', '2026-11-11', {:track}, {:created}, {:played}, {:error}, 0)`).
			Bind(dbx.Params{"number": r.number, "track": string(r.track), "created": 1_700_000_000 + r.number, "played": r.played, "error": r.error}).Execute(); err != nil {
			t.Fatal(err)
		}
	}
	for range 2 {
		if err := backfillPlays(h.app); err != nil {
			t.Fatal(err)
		}
	}
	rows := h.plays()
	if len(rows) != 2 {
		t.Fatalf("backfilled %d plays: %+v", len(rows), rows)
	}
	if rows[0].Ending != "finished" || !rows[0].Estimated || rows[0].TrackKey != key || rows[0].Genres != `["House"]` || rows[0].Listened == 0 || rows[0].Person != "p1" {
		t.Fatalf("played backfill = %+v", rows[0])
	}
	if rows[1].Ending != "failed" || rows[1].Listened != 0 || rows[1].EndedAt != rows[1].StartedAt {
		t.Fatalf("failed backfill = %+v", rows[1])
	}
}

func TestPlayLogEndsPlaysLeftOpenByAnEarlierRun(t *testing.T) {
	h := newHarness(t)
	for i, ref := range []string{"request:1", "request:2"} {
		if _, err := h.app.DB().NewQuery(`INSERT INTO plays (id, startedAt, endedAt, listened, duration, ref, track, genres, ending, session)
			VALUES ({:id}, {:started}, 0, 50, 200, {:ref}, '{}', '[]', '', '2026-12-04')`).
			Bind(dbx.Params{"id": newRecordID(), "started": 1000 + i, "ref": ref}).Execute(); err != nil {
			t.Fatal(err)
		}
	}
	h.server.Plays.Observe(h.server.Engine, M{"status": "stop"})
	for _, row := range h.plays() {
		if row.EndedAt != row.StartedAt+50 || row.Ending != "stopped" {
			t.Fatalf("left open = %+v", row)
		}
	}
}

func TestPlayLogLetsAReleasedSongFinish(t *testing.T) {
	h, _, _ := liveHarness(t, false)
	alex, alexBody := h.join("Alex")
	h.request(alex, "tidal://song/1001")
	if r := h.post("/api/playback", alex, M{"action": "start"}); r.Status != 200 {
		t.Fatalf("start: %+v", r)
	}
	eventually(t, func() bool { row, ok := h.playOf("tidal://song/1001"); return ok && row.EndedAt == 0 })
	if r := h.post("/api/playback", alex, M{"action": "release"}); r.Status != 200 {
		t.Fatalf("release: %+v", r)
	}
	// The song carries on after the release; it is still the same play.
	devmock.Update(func(p *devmock.PlayerState) {})
	time.Sleep(150 * time.Millisecond)
	if rows := h.plays(); len(rows) != 1 || rows[0].EndedAt != 0 {
		t.Fatalf("released song split or ended: %+v", rows)
	}
	devmock.Update(func(p *devmock.PlayerState) {
		p.SeekBase, p.Since = p.Track.Duration-0.3, float64(time.Now().UnixNano())/1e9
	})
	eventually(t, func() bool { row, _ := h.playOf("tidal://song/1001"); return row.EndedAt > 0 })
	if row, _ := h.playOf("tidal://song/1001"); row.Ending != "finished" {
		t.Fatalf("released song = %+v", row)
	}
	released := false
	for _, event := range h.playEvents() {
		released = released || (event.Kind == "release" && event.Person == Str(alexBody, "id") && event.Play != "")
	}
	if !released {
		t.Fatalf("events = %+v", h.playEvents())
	}
}

func TestPlayLogAdoptsThePlayStillGoingAfterARestart(t *testing.T) {
	h := newHarness(t)
	track := devmock.SongItem(devmock.MustTrack("tidal://song/1001"))
	raw, _ := json.Marshal(playTrack(track))
	id := newRecordID()
	if _, err := h.app.DB().NewQuery(`INSERT INTO plays (id, startedAt, endedAt, listened, duration, ref, track, genres, origin, ending, session)
		VALUES ({:id}, 1000, 0, 50, 200, 'request:5', {:track}, '[]', 'request', '', '2026-12-04')`).
		Bind(dbx.Params{"id": id, "track": string(raw)}).Execute(); err != nil {
		t.Fatal(err)
	}
	e := h.server.Engine
	e.setState(M{"enabled": true, "mode": "playing", "current": M{"id": 5.0, "person": "p1", "track": track, "observed": true}})
	playing := M{"status": "play", "uri": "tidal://song/1001", "service": "tidal", "seek": 60000, "duration": 200, "volume": 40}
	h.server.Plays.Observe(e, playing)
	if rows := h.plays(); len(rows) != 1 || rows[0].ID != id || rows[0].EndedAt != 0 {
		t.Fatalf("restart split the play: %+v", rows)
	}
	time.Sleep(50 * time.Millisecond)
	e.setState(M{"enabled": true, "mode": "waiting", "current": nil})
	h.server.Plays.Observe(e, M{"status": "stop", "uri": "tidal://song/1001", "service": "tidal", "seek": 61000})
	row := h.plays()[0]
	if row.EndedAt == 0 || row.Listened < 50 || row.PeakVolume != 40 || row.Ending != "stopped" {
		t.Fatalf("adopted play = %+v", row)
	}
}
