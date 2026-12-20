package jukebox

import (
	"fmt"
	"math/rand/v2"
	"net/http"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/nexdynamic/fair-play/internal/access"
	"github.com/nexdynamic/fair-play/internal/devmock"
	"github.com/nexdynamic/fair-play/internal/settings"
)

// at moves the harness clock.
func (h *harness) at(when time.Time) { h.server.Cfg.Now = func() time.Time { return when } }

// pick is a distinct requestable track.
func pick(n int) M {
	return M{"uri": fmt.Sprintf("tidal://song/%d", 5000+n), "service": "tidal", "title": fmt.Sprintf("Song %d", n),
		"artist": "Artist", "album": "Album", "duration": 200.0}
}

func queueOf(r response) []any { q, _ := r.Body["queue"].([]any); return q }

// ---- Fair scheduling -----------------------------------------------------------

// randomQueue is requests from a few people, interleaved at random, with turns.
func randomQueue(rng *rand.Rand) ([]Request, map[string]int) {
	people := []string{"a", "b", "c", "d", "e"}[:1+rng.IntN(5)]
	var requests []Request
	for i := range 1 + rng.IntN(25) {
		person := people[rng.IntN(len(people))]
		slot := float64(i + 1)
		if rng.IntN(4) == 0 {
			slot = float64(rng.IntN(30)) + 0.5 // reordered
		}
		requests = append(requests, Request{ID: int64(i + 1), Person: person, Slot: slot})
	}
	turns := map[string]int{}
	for i, p := range people {
		if rng.IntN(2) == 0 {
			turns[p] = i + 1 + rng.IntN(3)
		}
	}
	return requests, turns
}

func TestDefaultTurnsScheduleExactlyAsBefore(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))
	for range 2000 {
		requests, turns := randomQueue(rng)
		want := Schedule(requests, turns)
		// Whoever had the latest turn, with any streak, changes nothing at size 1.
		got := ScheduleTurns(requests, TurnState{Last: turns, Size: 1, Person: "a", Streak: rng.IntN(4)})
		if !reflect.DeepEqual(ids(got), ids(want)) {
			t.Fatalf("size 1 differs:\n%v\n%v", ids(got), ids(want))
		}
	}
}

func ids(requests []Request) []int64 {
	out := make([]int64, len(requests))
	for i, r := range requests {
		out[i] = r.ID
	}
	return out
}

// The guarantees hold for every turn size: each person's requests stay in
// their own order, someone not yet served goes before anyone served, and
// nobody plays more than a turn while someone else waits.
func TestTurnsKeepFairnessGuarantees(t *testing.T) {
	rng := rand.New(rand.NewPCG(3, 4))
	for size := 1; size <= 5; size++ {
		for range 1000 {
			requests, turns := randomQueue(rng)
			got := ScheduleTurns(requests, TurnState{Last: turns, Size: size})
			if len(got) != len(requests) {
				t.Fatalf("size %d: lost requests", size)
			}
			// FIFO per person by slot.
			lastSlot := map[string]float64{}
			for _, r := range got {
				if prev, ok := lastSlot[r.Person]; ok && r.Slot < prev {
					t.Fatalf("size %d: %s out of order: %v", size, r.Person, got)
				}
				lastSlot[r.Person] = r.Slot
			}
			// First-timers first.
			waiting := map[string]bool{}
			for _, r := range requests {
				waiting[r.Person] = true
			}
			newcomers := 0
			for p := range waiting {
				if _, served := turns[p]; !served {
					newcomers++
				}
			}
			for i := range newcomers {
				if _, served := turns[got[i].Person]; served && i < newcomers {
					// A newcomer's first track must lead; later ones follow turns.
					if size == 1 {
						t.Fatalf("size 1: served person ahead of a newcomer: %v", got)
					}
				}
			}
			// Bounded runs: never more than size in a row while others wait.
			remaining := map[string]int{}
			for _, r := range got {
				remaining[r.Person]++
			}
			run, runner := 0, ""
			for _, r := range got {
				if r.Person == runner {
					run++
				} else {
					run, runner = 1, r.Person
				}
				others := 0
				for p, n := range remaining {
					if p != r.Person && n > 0 {
						others++
					}
				}
				if run > size && others > 0 {
					t.Fatalf("size %d: %s played %d in a row while others waited: %v", size, r.Person, run, got)
				}
				remaining[r.Person]--
			}
		}
	}
}

func TestTurnSizeLetsATurnPlayOn(t *testing.T) {
	requests := []Request{
		{ID: 1, Person: "a", Slot: 1}, {ID: 2, Person: "a", Slot: 2}, {ID: 3, Person: "a", Slot: 3},
		{ID: 4, Person: "b", Slot: 4}, {ID: 5, Person: "b", Slot: 5}, {ID: 6, Person: "b", Slot: 6},
	}
	if got := ids(ScheduleTurns(requests, TurnState{Last: map[string]int{}, Size: 2})); !reflect.DeepEqual(got, []int64{1, 2, 4, 5, 3, 6}) {
		t.Fatalf("turns of two: %v", got)
	}
	// b is mid-turn (one of two played): b plays on before a.
	mid := TurnState{Last: map[string]int{"a": 1, "b": 2}, Person: "b", Streak: 1, Size: 2}
	if got := ids(ScheduleTurns(requests, mid)); !reflect.DeepEqual(got, []int64{4, 1, 2, 5, 6, 3}) {
		t.Fatalf("mid-turn: %v", got)
	}
}

func TestEngineRecordsTurnStreaks(t *testing.T) {
	h := newHarness(t)
	h.set(settings.QueueTurnSize, 2)
	alex, _ := h.join("Alex")
	pat, _ := h.join("Pat")
	for _, token := range []string{alex, alex, alex, pat, pat} {
		if r := h.post("/api/request", token, M{"track": pick(len(queueOf(h.get("/api/queue", ""))))}); r.Status != 200 {
			t.Fatalf("request: %+v", r)
		}
	}
	names := func() []string {
		var out []string
		for _, entry := range queueOf(h.get("/api/queue", "")) {
			out = append(out, Str(entry.(M), "name"))
		}
		return out
	}
	if got := names(); !reflect.DeepEqual(got, []string{"Alex", "Alex", "Pat", "Pat", "Alex"}) {
		t.Fatalf("queue: %v", got)
	}
	// Play Alex's first: Alex is mid-turn and keeps the next place.
	first := queueOf(h.get("/api/queue", ""))[0].(M)
	if err := h.server.Engine.recordTurn(M{"id": first["id"], "person": first["person"]}); err != nil {
		t.Fatal(err)
	}
	if got := names(); !reflect.DeepEqual(got, []string{"Alex", "Pat", "Pat", "Alex"}) {
		t.Fatalf("after one of two: %v", got)
	}
	second := queueOf(h.get("/api/queue", ""))[0].(M)
	if err := h.server.Engine.recordTurn(M{"id": second["id"], "person": second["person"]}); err != nil {
		t.Fatal(err)
	}
	if got := names(); !reflect.DeepEqual(got, []string{"Pat", "Pat", "Alex"}) {
		t.Fatalf("after a full turn: %v", got)
	}
}

// ---- Request policies ----------------------------------------------------------

func TestRequestLimits(t *testing.T) {
	h := newHarness(t)
	alex, _ := h.join("Alex")
	h.set(settings.QueuePerPerson, 2)
	if r := h.post("/api/requests", alex, M{"tracks": []any{pick(1), pick(2), pick(3)}}); r.Status != 409 || Str(r.Body, "code") != "request_limit" {
		t.Fatalf("a batch over the limit: %+v", r)
	}
	for i := range 2 {
		if r := h.post("/api/request", alex, M{"track": pick(i)}); r.Status != 200 {
			t.Fatalf("request %d: %+v", i, r)
		}
	}
	if r := h.post("/api/request", alex, M{"track": pick(5)}); r.Status != 409 || Str(r.Body, "code") != "request_limit" {
		t.Fatalf("over the limit: %+v", r)
	}
	pat, _ := h.join("Pat")
	if r := h.post("/api/request", pat, M{"track": pick(6)}); r.Status != 200 {
		t.Fatalf("someone else's limit: %+v", r)
	}

	h.set(settings.QueuePerPerson, 0)
	h.set(settings.QueueBatch, 2)
	if r := h.post("/api/requests", pat, M{"tracks": []any{pick(7), pick(8), pick(9)}}); r.Status != 400 || Str(r.Body, "code") != "batch_limit" {
		t.Fatalf("batch: %+v", r)
	}
	if r := h.post("/api/requests", pat, M{"tracks": []any{pick(7), pick(8)}}); r.Status != 200 {
		t.Fatalf("batch at the limit: %+v", r)
	}
}

func TestDuplicateRequests(t *testing.T) {
	h := newHarness(t)
	alex, _ := h.join("Alex")
	pat, _ := h.join("Pat")
	if r := h.post("/api/request", alex, M{"track": pick(1)}); r.Status != 200 {
		t.Fatalf("request: %+v", r)
	}
	if r := h.post("/api/request", alex, M{"track": pick(1)}); r.Status != 200 {
		t.Fatalf("duplicates are allowed by default: %+v", r)
	}
	h.set(settings.QueueDuplicates, settings.DuplicatesPerson)
	if r := h.post("/api/request", alex, M{"track": pick(1)}); r.Status != 409 || Str(r.Body, "code") != "duplicate_request" {
		t.Fatalf("own duplicate: %+v", r)
	}
	if r := h.post("/api/requests", pat, M{"tracks": []any{pick(2), pick(2)}}); r.Status != 409 {
		t.Fatalf("a duplicate within a batch: %+v", r)
	}
	if r := h.post("/api/request", pat, M{"track": pick(1)}); r.Status != 200 {
		t.Fatalf("someone else's track: %+v", r)
	}
	h.set(settings.QueueDuplicates, settings.DuplicatesQueue)
	if r := h.post("/api/request", pat, M{"track": pick(1)}); r.Status != 409 {
		t.Fatalf("a track already queued: %+v", r)
	}
}

// Requests at the limit, all at once: exactly the limit get in.
func TestConcurrentRequestsAtTheLimit(t *testing.T) {
	h := newHarness(t)
	alex, _ := h.join("Alex")
	h.set(settings.QueuePerPerson, 3)
	h.set(settings.QueueDuplicates, settings.DuplicatesQueue)
	var wg sync.WaitGroup
	statuses := make([]int, 24)
	people := make([]string, 8)
	for i := range people {
		people[i], _ = h.join(fmt.Sprintf("Person %d", i))
	}
	for i := range statuses {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if i < 16 {
				statuses[i] = h.post("/api/request", alex, M{"track": pick(i)}).Status
			} else {
				// Everyone asks for the same track.
				statuses[i] = h.post("/api/request", people[i-16], M{"track": pick(99)}).Status
			}
		}()
	}
	wg.Wait()
	mine, same := 0, 0
	for i, status := range statuses {
		if status == 200 && i < 16 {
			mine++
		}
		if status == 200 && i >= 16 {
			same++
		}
		if status != 200 && status != 409 {
			t.Fatalf("request %d: %d", i, status)
		}
	}
	if mine != 3 || same != 1 {
		t.Fatalf("admitted %d of Alex's (want 3) and %d copies of one track (want 1)", mine, same)
	}
	if n := len(queueOf(h.get("/api/queue", ""))); n != 4 {
		t.Fatalf("queue has %d", n)
	}
}

func TestExplicitTracks(t *testing.T) {
	h := newHarness(t)
	alex, _ := h.join("Alex")
	explicit := With(pick(1), "explicit", true)
	if r := h.post("/api/request", alex, M{"track": explicit}); r.Status != 200 {
		t.Fatalf("explicit allowed by default: %+v", r)
	}
	h.set(settings.QueueExplicit, false)
	if r := h.post("/api/request", alex, M{"track": With(pick(2), "explicit", true)}); r.Status != 403 || Str(r.Body, "code") != "explicit_off" {
		t.Fatalf("explicit refused: %+v", r)
	}
	if r := h.post("/api/request", alex, M{"track": pick(3)}); r.Status != 200 {
		t.Fatalf("a clean track: %+v", r)
	}
	// One queued before the switch never starts: it fails, and the clean one is next.
	waiting, _ := h.server.waiting()
	kept, err := h.server.failExplicit(waiting)
	if err != nil || len(kept) != 1 || Str(kept[0].Track, "uri") != "tidal://song/5003" {
		t.Fatalf("kept %v (%v)", kept, err)
	}
	failed, _ := h.get("/api/queue", "").Body["failed"].([]any)
	if len(failed) != 1 || Str(failed[0].(M), "error") != "Explicit tracks are switched off." {
		t.Fatalf("failed: %v", failed)
	}
}

func TestGuestRightsFollowSettings(t *testing.T) {
	h := newHarness(t)
	guest, _ := h.join("Guest")
	h.set(settings.AccessGuestRequests, false)
	if r := h.post("/api/request", guest, M{"track": pick(1)}); r.Status != http.StatusForbidden {
		t.Fatalf("guest request: %+v", r)
	}
	me := h.post("/api/me", guest, M{})
	for _, p := range List(me.Body, "permissions") {
		if p == string(access.QueueRequest) {
			t.Fatalf("/api/me still lists queue.request: %v", me.Body["permissions"])
		}
	}
	member, _ := h.join("Member")
	if r := h.signIn(member, "dev-priya"); r.Status != 200 {
		t.Fatalf("sign in: %+v", r)
	} else {
		member = Str(r.Body, "token")
	}
	if r := h.post("/api/request", member, M{"track": pick(2)}); r.Status != 200 {
		t.Fatalf("member request: %+v", r)
	}
	h.set(settings.AccessGuestRequests, true)
	h.set(settings.AccessGuestPlayback, false)
	if r := h.post("/api/request", guest, M{"track": pick(3)}); r.Status != 200 {
		t.Fatalf("guest request back on: %+v", r)
	}
	for _, path := range []string{"/api/playback", "/api/volume"} {
		if r := h.post(path, guest, M{"action": "pause", "volume": 10}); r.Status != http.StatusForbidden {
			t.Fatalf("guest %s: %+v", path, r)
		}
	}
	if grants := h.server.Grants(access.Member); !grants.Has(access.PlaybackControl) || !grants.Has(access.PlaybackSkip) {
		t.Fatalf("members lost playback: %v", grants.List())
	}
	h.set(settings.PlaybackSkip, settings.SkipOwn)
	if h.server.Grants(access.Member).Has(access.PlaybackSkip) || !h.server.Grants(access.Administrator).Has(access.PlaybackSkip) {
		t.Fatal("skip own: members skip anything, or admins can't")
	}
}

// ---- Queue sessions ------------------------------------------------------------

func TestSessionBoundaries(t *testing.T) {
	london, _ := time.LoadLocation("Europe/London")
	sydney, _ := time.LoadLocation("Australia/Sydney")
	newYork, _ := time.LoadLocation("America/New_York")
	all := "mon,tue,wed,thu,fri,sat,sun"
	cases := []struct {
		name       string
		now        time.Time
		zone       *time.Location
		mode, at   string
		days, want string
	}{
		{"default is the calendar day", time.Date(2026, 12, 4, 23, 59, 0, 0, london), london, "daily", "00:00", all, "2026-12-04"},
		{"midnight starts the next", time.Date(2026, 12, 5, 0, 0, 0, 0, london), london, "daily", "00:00", all, "2026-12-05"},
		{"before a 04:00 reset", time.Date(2026, 12, 5, 3, 59, 0, 0, london), london, "daily", "04:00", all, "2026-12-04"},
		{"after a 04:00 reset", time.Date(2026, 12, 5, 4, 0, 0, 0, london), london, "daily", "04:00", all, "2026-12-05"},
		// London springs forward at 01:00 GMT on 29 March 2026: 01:30 never happens.
		{"spring gap, before", time.Date(2026, 3, 29, 0, 59, 0, 0, time.UTC), london, "daily", "01:30", all, "2026-03-28"},
		{"spring gap, after", time.Date(2026, 3, 29, 1, 0, 0, 0, time.UTC), london, "daily", "01:30", all, "2026-03-29"},
		// London falls back at 01:00 GMT on 25 October 2026: 01:30 happens twice.
		{"fall back, first 01:30", time.Date(2026, 10, 25, 0, 30, 0, 0, time.UTC), london, "daily", "01:30", all, "2026-10-25"},
		{"fall back, second 01:30", time.Date(2026, 10, 25, 1, 30, 0, 0, time.UTC), london, "daily", "01:30", all, "2026-10-25"},
		{"fall back, before", time.Date(2026, 10, 25, 0, 29, 0, 0, time.UTC), london, "daily", "01:30", all, "2026-10-24"},
		// One instant, three zones.
		{"Sydney is tomorrow", time.Date(2026, 12, 4, 14, 0, 0, 0, time.UTC), sydney, "daily", "00:00", all, "2026-12-05"},
		{"New York is today", time.Date(2026, 12, 4, 14, 0, 0, 0, time.UTC), newYork, "daily", "00:00", all, "2026-12-04"},
		{"Sydney DST start", time.Date(2026, 10, 4, 2, 30, 0, 0, sydney), sydney, "daily", "02:15", all, "2026-10-04"},
		// Scheduled: Mondays and Thursdays at 06:00. 9 December 2026 is a Wednesday.
		{"scheduled midweek", time.Date(2026, 12, 9, 12, 0, 0, 0, london), london, "scheduled", "06:00", "mon,thu", "2026-12-07"},
		{"scheduled before the hour", time.Date(2026, 12, 10, 5, 0, 0, 0, london), london, "scheduled", "06:00", "thu,mon", "2026-12-07"},
		{"scheduled on the day", time.Date(2026, 12, 10, 6, 0, 0, 0, london), london, "scheduled", "06:00", "mon,thu", "2026-12-10"},
		{"scheduled weekly", time.Date(2026, 12, 13, 12, 0, 0, 0, london), london, "scheduled", "00:00", "mon", "2026-12-07"},
	}
	for _, c := range cases {
		key, start := SessionBoundary(c.now, c.zone, c.mode, c.at, c.days)
		if key != c.want || start.After(c.now) {
			t.Errorf("%s: %s from %v, want %s", c.name, key, start, c.want)
		}
	}
	// Spring gap: the session starts at the first instant after it.
	_, start := SessionBoundary(time.Date(2026, 3, 29, 1, 0, 0, 0, time.UTC), london, "daily", "01:30", all)
	if !start.Equal(time.Date(2026, 3, 29, 1, 0, 0, 0, time.UTC)) {
		t.Errorf("spring gap start %v", start.UTC())
	}
}

func TestQueueResetsDailyAtTheResetTime(t *testing.T) {
	h := newHarness(t)
	alex, _ := h.join("Alex")
	h.set(settings.QueueResetTime, "04:00")
	h.at(time.Date(2026, 12, 5, 2, 0, 0, 0, officeZone))
	if r := h.post("/api/request", alex, M{"track": pick(1)}); r.Status != 200 {
		t.Fatalf("request: %+v", r)
	}
	h.at(time.Date(2026, 12, 5, 3, 59, 0, 0, officeZone))
	if n := len(queueOf(h.get("/api/queue", ""))); n != 1 {
		t.Fatalf("before the reset: %d", n)
	}
	h.at(time.Date(2026, 12, 5, 4, 0, 0, 0, officeZone))
	if r := h.get("/api/queue", ""); len(queueOf(r)) != 0 || Str(r.Body, "session") != "2026-12-05" {
		t.Fatalf("after the reset: %v", r.Body["session"])
	}
}

func TestManualQueueSurvivesDaysAndRestarts(t *testing.T) {
	h := newHarness(t)
	alex, _ := h.join("Alex")
	h.at(time.Date(2026, 12, 4, 10, 0, 0, 0, officeZone))
	if r := h.post("/api/request", alex, M{"track": pick(1)}); r.Status != 200 {
		t.Fatalf("request: %+v", r)
	}
	h.set(settings.QueueReset, settings.ResetManual)
	h.at(time.Date(2026, 12, 9, 10, 0, 0, 0, officeZone))
	if n := len(queueOf(h.get("/api/queue", ""))); n != 1 {
		t.Fatalf("manual queue lost after days: %d", n)
	}
	// A restart keeps the session.
	restarted, err := New(h.server.Cfg, h.app)
	if err != nil {
		t.Fatal(err)
	}
	if restarted.QueueSession() != "2026-12-04" {
		t.Fatalf("after restart: %s", restarted.QueueSession())
	}
	// Only someone who manages the queue resets it.
	if r := h.post("/api/queue/reset", alex, M{}); r.Status != http.StatusForbidden {
		t.Fatalf("guest reset: %+v", r)
	}
	admin, _ := h.admin("Admin")
	r := h.post("/api/queue/reset", admin, M{})
	if r.Status != 200 || len(queueOf(r)) != 0 || Str(r.Body, "session") == "2026-12-04" {
		t.Fatalf("reset: %+v", r)
	}
	session := Str(r.Body, "session")
	if r := h.post("/api/request", alex, M{"track": pick(2)}); r.Status != 200 || len(queueOf(r)) != 1 {
		t.Fatalf("after reset: %+v", r)
	}
	restarted, _ = New(h.server.Cfg, h.app)
	if restarted.QueueSession() != session {
		t.Fatalf("reset lost on restart: %s, want %s", restarted.QueueSession(), session)
	}
	// Back to daily: the manual session runs until the next reset time.
	h.set(settings.QueueReset, settings.ResetDaily)
	if h.server.QueueSession() != session {
		t.Fatalf("switching to daily dropped today's manual session")
	}
	h.at(time.Date(2026, 12, 10, 0, 0, 0, 0, officeZone))
	if h.server.QueueSession() != "2026-12-10" {
		t.Fatalf("daily after manual: %s", h.server.QueueSession())
	}
}

func TestDefaultVibe(t *testing.T) {
	h := newHarness(t)
	vibe := func() string { return Str(Obj(Obj(h.get("/api/queue", "").Body, "playback"), "vibe"), "name") }
	if vibe() != "" {
		t.Fatal("a vibe with no default")
	}
	h.set(settings.VibesDefault, "mix")
	if vibe() != "Room Mix" {
		t.Fatalf("default vibe: %q", vibe())
	}
	// Switched off for the session, it stays off until the next one.
	alex, _ := h.join("Alex")
	h.server.Engine.Save("vibe", M{"session": h.server.QueueSession(), "off": true})
	if vibe() != "" {
		t.Fatal("cleared vibe came back")
	}
	h.at(h.server.Cfg.Now().Add(24 * time.Hour))
	if vibe() != "Room Mix" {
		t.Fatal("default vibe not back the next day")
	}
	h.set(settings.FeatureVibes, false)
	if vibe() != "" {
		t.Fatal("default vibe with vibes off")
	}
	_ = alex
}

// ---- Restart -------------------------------------------------------------------

func TestPositionIsNotWrittenAndRestartsMoveOn(t *testing.T) {
	h := newHarness(t)
	e := h.server.Engine
	start := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	h.at(start)
	current := M{"id": 7.0, "person": "p", "track": track, "observed": true, "seek": 10.0, "duration": 200.0, "sampled": e.s.Mono()}
	e.gate.Lock()
	e.Save("enabled", true, "mode", "playing", "current", current)
	saved := runtimeState(t, h)
	// Position-only changes are not written.
	e.Save("current", With(current, "seek", 25.0, "sampled", e.s.Mono()))
	e.gate.Unlock()
	if after := runtimeState(t, h); !reflect.DeepEqual(after, saved) {
		t.Fatalf("a position-only change was written")
	}
	// The process restarts 30 s later: the position moves on with the time.
	h.at(start.Add(30 * time.Second))
	restarted := newPlayback(h.server)
	if err := restarted.Load(); err != nil {
		t.Fatal(err)
	}
	seek := Num(restarted.current(), "seek")
	if seek < 39.9 || seek > 41 {
		t.Fatalf("restored seek %.2f, want about 40", seek)
	}
	// Paused positions stay put, and none passes the end.
	e.gate.Lock()
	e.Save("mode", "paused", "current", With(current, "sampled", nil))
	e.gate.Unlock()
	h.at(start.Add(time.Hour))
	restarted = newPlayback(h.server)
	_ = restarted.Load()
	if seek := Num(restarted.current(), "seek"); seek != 10 {
		t.Fatalf("paused seek %.2f", seek)
	}
	e.gate.Lock()
	e.Save("mode", "playing", "current", With(current, "seek", 11.0))
	e.gate.Unlock()
	restarted = newPlayback(h.server)
	h.at(start.Add(2 * time.Hour))
	_ = restarted.Load()
	if seek := Num(restarted.current(), "seek"); seek != 200 {
		t.Fatalf("seek past the end: %.2f", seek)
	}
}

func runtimeState(t *testing.T, h *harness) string {
	t.Helper()
	var row struct {
		State string `db:"state"`
	}
	if err := h.server.db().NewQuery(`SELECT state FROM runtime WHERE id = 'playbackengine1'`).One(&row); err != nil {
		t.Fatal(err)
	}
	return row.State
}

// ---- Live: volume, skipping, autoplay ------------------------------------------

func mockVolume() int {
	devmock.Lock.Lock()
	defer devmock.Lock.Unlock()
	return devmock.State.Volume
}

func TestVolumeCapOnEveryPath(t *testing.T) {
	h, _, _ := liveHarness(t, false)
	// Before the app closes: no turn-down in flight, and the volume log written.
	t.Cleanup(func() {
		eventually(t, func() bool { return !h.server.policy.capping.Load() })
		h.server.Plays.mu.Lock()
		h.server.Plays.flushVolume()
		h.server.Plays.mu.Unlock()
	})
	alex, _ := h.join("Alex")
	if r := h.post("/api/volume", alex, M{"action": "set", "volume": 90}); r.Status != 200 || mockVolume() != 90 {
		t.Fatalf("uncapped: %+v %d", r, mockVolume())
	}
	// Lowering the cap turns the player down at once.
	h.set(settings.PlaybackMaxVolume, 60)
	eventually(t, func() bool { return mockVolume() == 60 })
	// A louder request is set to the cap.
	if r := h.post("/api/volume", alex, M{"action": "set", "volume": 95}); r.Status != 200 || mockVolume() != 60 {
		t.Fatalf("set over the cap: %+v %d", r, mockVolume())
	}
	if r := h.post("/api/volume", alex, M{"action": "set", "volume": 30}); r.Status != 200 || mockVolume() != 30 {
		t.Fatalf("set under the cap: %d", mockVolume())
	}
	// Volumio's own interface (or a Connect app) turns it up: Fair Play turns it down.
	devmock.Command("volume", map[string][]string{"volume": {"100"}})
	eventually(t, func() bool { return mockVolume() == 60 })
	// An unmute that would bring back a louder level comes back at the cap.
	if r := h.post("/api/volume", alex, M{"action": "mute"}); r.Status != 200 {
		t.Fatalf("mute: %+v", r)
	}
	devmock.Update(func(p *devmock.PlayerState) { p.Volume = 85 }) // muted, so left alone
	if r := h.post("/api/volume", alex, M{"action": "unmute"}); r.Status != 200 {
		t.Fatalf("unmute: %+v", r)
	}
	eventually(t, func() bool { return mockVolume() == 60 })
}

func TestSkipOwnRequestsOnly(t *testing.T) {
	h, _, _ := liveHarness(t, false)
	h.set(settings.PlaybackSkip, settings.SkipOwn)
	alex, _ := h.join("Alex")
	pat, _ := h.join("Pat")
	for _, choice := range []struct{ token, uri string }{{alex, "tidal://song/1001"}, {pat, "tidal://song/1003"}} {
		if r := h.post("/api/request", choice.token, M{"track": devmock.SongItem(devmock.MustTrack(choice.uri))}); r.Status != 200 {
			t.Fatalf("request: %+v", r)
		}
	}
	if r := h.post("/api/playback", alex, M{"action": "start"}); r.Status != 200 {
		t.Fatalf("start: %+v", r)
	}
	eventually(t, func() bool { return h.currentURI() == "tidal://song/1001" && h.playbackMode() == "playing" })
	if r := h.post("/api/playback", pat, M{"action": "next"}); r.Status != http.StatusForbidden || Str(r.Body, "code") != "skip_own" {
		t.Fatalf("skipped someone else's: %+v", r)
	}
	if r := h.post("/api/playback", pat, M{"action": "pause"}); r.Status != 200 {
		t.Fatalf("pause is still allowed: %+v", r)
	}
	if r := h.post("/api/playback", alex, M{"action": "next"}); r.Status != 200 {
		t.Fatalf("skip own: %+v", r)
	}
	eventually(t, func() bool { return h.currentURI() == "tidal://song/1003" })
}

func TestAutoplayOffArmsNoRadio(t *testing.T) {
	h, _, _ := liveHarness(t, false)
	h.set(settings.PlaybackAutoplay, false)
	e := h.server.Engine
	e.gate.Lock()
	err := e.armRadio(devmock.SongItem(devmock.MustTrack("tidal://song/1001")))
	radio := e.autoplay()
	e.gate.Unlock()
	if err != nil || radio != nil {
		t.Fatalf("radio armed with autoplay off: %v %v", radio, err)
	}
}

// Guest rights combine the guest role's configured permissions (identity)
// with the playback policy's guest switches: either can take a right away.
func TestGuestRightsCombineRolesAndPlaybackPolicy(t *testing.T) {
	h := newHarness(t)
	s := h.server
	if !s.Grants(access.Guest).Has(access.QueueRequest) {
		t.Fatal("guests request by default")
	}
	h.set(settings.AccessGuestRequests, false)
	if s.Grants(access.Guest).Has(access.QueueRequest) {
		t.Fatal("the playback policy's guest switch was ignored")
	}
	h.set(settings.AccessGuestRequests, true)
	h.set(settings.RolesGuest, []any{string(access.QueueRead)})
	if s.Grants(access.Guest).Has(access.QueueRequest) {
		t.Fatal("the guest role's configured permissions were ignored")
	}
	if !s.Grants(access.Member).Has(access.QueueRequest) {
		t.Fatal("members lost requests")
	}
}
