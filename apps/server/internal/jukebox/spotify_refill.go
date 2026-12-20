package jukebox

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/nexdynamic/fair-play/internal/vibe"
)

const spotifyReserve = 8

// Volumio ignores search offsets. Alternate genres within each release
// window, then narrow from decades to individual years. Release date only
// partitions the search; the usual Studio ranking still chooses the music.
func spotifyWindow(n, year int) string {
	const first = 1950
	if year < first {
		return strconv.Itoa(year)
	}
	decades := (year-first)/10 + 1
	years := year - first + 1
	n %= decades + years
	if n < decades {
		// Start in the 1990s and wrap around after the current decade.
		start := first + ((n+(1990-first)/10)%decades)*10
		return fmt.Sprintf("%d-%d", start, min(start+9, year))
	}
	return strconv.Itoa(year - (n - decades))
}

// One cursor belongs to the single background worker. No work is enqueued by
// a preview, and no provider call runs while holding the playback gate.
type spotifyRefill struct {
	started      float64
	next, misses int
	after        time.Time
	fullUntil    time.Time
	step         uint64
}

func (s *Server) activeDiscovery() M {
	state := s.Engine.Snapshot()
	v := Obj(state, "vibe")
	if !Bool(state, "enabled") || Str(state, "mode") == "paused" || Num(Obj(v, "config"), "discovery") != 1 ||
		Str(v, "session") != s.QueueSession() || !s.spotifyDiscoveryEnabled() {
		return nil
	}
	return v
}

func (s *Server) runSpotifyRefill(ctx context.Context) {
	var cursor spotifyRefill
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-timer.C:
			s.refillSpotify(ctx, &cursor, now)
			timer.Reset(15 * time.Second)
		}
	}
}

func (s *Server) refillSpotify(parent context.Context, r *spotifyRefill, now time.Time) {
	v := s.activeDiscovery()
	if v == nil || parent.Err() != nil {
		return
	}
	started := Num(v, "startedAt")
	if started != r.started {
		*r = spotifyRefill{started: started}
	}
	if now.Before(r.after) {
		return
	}
	cfg, st := vibeState(v)
	if st.Step == r.step && now.Before(r.fullUntil) {
		return
	}
	// Exclude both recorded plays and the current session's reservations.
	set, err := s.vibeCandidates(true)
	if err != nil {
		return
	}
	ranked, _ := vibe.Rank(cfg, set.pool, st, 0)
	if len(ranked) >= spotifyReserve {
		r.step, r.fullUntil = st.Step, now.Add(time.Minute)
		return
	}
	genres := s.discoveryGenres(cfg.Genres)
	if len(genres) == 0 {
		return
	}
	d := &s.spotifyVibes
	select {
	case d.slot <- struct{}{}:
	default:
		return
	}
	defer func() { <-d.slot }()
	genre := genres[r.next%len(genres)]
	window := spotifyWindow(r.next/len(genres), now.Year())
	term := `genre:"` + genre + `" year:` + window
	ctx, cancel := context.WithTimeout(parent, 14*time.Second)
	defer cancel()
	current := func() bool {
		active := s.activeDiscovery()
		return ctx.Err() == nil && active != nil && Num(active, "startedAt") == started
	}
	if !current() {
		return
	}
	batch, err := s.verifiedSpotifyBatch(ctx, genre, window, current)
	if err != nil {
		r.after = now.Add(time.Minute)
		return
	}
	if !current() {
		return
	}
	r.next++
	// Keep useful batches in the bounded cache even if a search returns only
	// duplicates. A hit under another genre can still be new to this vibe.
	known := set.pool[:0]
	for _, c := range set.pool {
		if c.Familiar {
			known = append(known, c)
		} else {
			delete(set.tracks, c.Key)
		}
	}
	for _, choice := range ranked {
		known = append(known, choice.Candidate)
		set.tracks[choice.Key] = M{}
	}
	set.pool = known
	before := len(set.pool)
	if err := s.includeDiscoveries(&set, batch); err != nil {
		return
	}
	fresh := set.pool[before:]
	eligible, _ := vibe.Rank(cfg, fresh, st, 0)
	if len(eligible) == 0 {
		r.misses++
		if r.misses >= 4 {
			r.after = now.Add(5 * time.Minute)
			r.misses = 0
		}
		return
	}
	if !current() {
		return
	}
	r.misses = 0
	d.store(term, batch)
	s.Engine.logf("spotify_discovery_refill remaining=%d added=%d window=%s", len(ranked), len(eligible), window)
	// The usual queue event only dispatches while idle, checks for outside
	// playback and puts human requests ahead of the vibe.
	s.offer("queue")
}
