package jukebox

// TIDAL as a catalogue for discovery, whichever service plays.
//
// TIDAL's REST API runs on the app's own credentials, not anyone's account.
// Its similar-track suggestions are read with ReccoBeats (by ISRC) for
// tempo, key and feel, since TIDAL withholds those from our access tier.
//
// With TIDAL_ENRICH_SCOPE set to linked or all, the suggestions also work
// with TIDAL switched off as a music source: each is matched to the same
// recording on a source that is on (through Volumio's search for that
// source) and plays from there, seeded by what played from any source.
// That is cross-service use of TIDAL's data, which TIDAL's terms reserve
// for approved apps, so the default scope (tidal) keeps suggestions to
// TIDAL playback, as profiles are.

import (
	"context"
	"sort"
	"time"

	"github.com/nexdynamic/fair-play/internal/providers/reccobeats"
	"github.com/nexdynamic/fair-play/internal/providers/tidal"
	"github.com/nexdynamic/fair-play/internal/vibe"
)

// Sources a TIDAL suggestion can be matched onto, in order of preference.
var elsewhere = []string{"spotify", "ytmusic"}

const (
	// Matches per discovery round: each is one search on the player.
	resolvePerRound = 8
	// A suggestion with no match elsewhere isn't searched for again for a while.
	resolveRetry = 6 * time.Hour
)

// tidalDiscoveryPlayable reports whether TIDAL's suggestions could play now:
// on TIDAL itself, or matched onto another source the player can search.
func (s *Server) tidalDiscoveryPlayable() bool {
	if s.tidal == nil {
		return false
	}
	return s.ServiceEnabled("tidal") || len(s.elsewhereSources()) > 0
}

func (s *Server) elsewhereSources() []string {
	if s.Live == nil || s.Cfg.ReadOnly || s.Cfg.Tidal.Scope == "tidal" || s.Cfg.Tidal.Scope == "" {
		return nil
	}
	var out []string
	for _, service := range elsewhere {
		if s.ServiceEnabled(service) {
			out = append(out, service)
		}
	}
	return out
}

// tidalSeed is the TIDAL track ID for something a vibe played: its own ID
// when it played from TIDAL, otherwise the recording its profile matched.
func (s *Server) tidalSeed(key string, track M) string {
	if id := tidal.IDFromURI(Str(track, "uri")); id != "" {
		return id
	}
	var id string
	_ = s.db().NewQuery(`SELECT sourceId FROM recording_profiles WHERE trackKey = {:key} AND source = 'tidal' AND status = 'ok' LIMIT 1`).
		Bind(map[string]any{"key": key}).Row(&id)
	return id
}

// readTidalAudio fills tempo, key and feel from ReccoBeats by ISRC. A miss
// leaves the suggestion as it was; the engine weighs missing readings itself.
func (s *Server) readTidalAudio(ctx context.Context, found []discovered) {
	if s.features == nil {
		return
	}
	var isrcs []string
	at := map[string][]int{}
	for i, d := range found {
		if !reccobeats.ValidISRC(d.isrc) {
			continue
		}
		if _, ok := at[d.isrc]; !ok {
			isrcs = append(isrcs, d.isrc)
		}
		at[d.isrc] = append(at[d.isrc], i)
	}
	for start := 0; start < len(isrcs); start += reccobeats.MaxISRCs {
		batch := isrcs[start:min(start+reccobeats.MaxISRCs, len(isrcs))]
		rows, err := s.features.ByISRCs(ctx, batch)
		if err != nil {
			return
		}
		// One ISRC can come back as many releases; the first with a tempo wins.
		done := map[string]bool{}
		for _, f := range rows {
			if done[f.ISRC] || f.Tempo <= 0 {
				continue
			}
			done[f.ISRC] = true
			for _, i := range at[f.ISRC] {
				applyFeatures(&found[i].candidate, f)
			}
		}
	}
}

func applyFeatures(c *vibe.Candidate, f reccobeats.Features) {
	if c.Tempo <= 0 {
		c.Tempo = vibe.NormaliseTempo(f.Tempo)
	}
	if c.MusicalKey == nil {
		c.MusicalKey = featureRow{PitchClass: float64(f.Key), Mode: float64(f.Mode)}.musicalKey()
	}
	c.Audio = &vibe.Audio{Energy: f.Energy, Valence: f.Valence, Danceability: f.Danceability, Acousticness: f.Acousticness,
		Instrumentalness: f.Instrumentalness, Liveness: f.Liveness}
}

// matchElsewhere finds the same recording on a source that's playing, with
// the matcher the library uses to link tracks across sources.
func (s *Server) matchElsewhere(ctx context.Context, d discovered) M {
	term := searchTerm(d.track)
	if term == "" {
		return nil
	}
	for _, service := range s.elsewhereSources() {
		found, err := s.SearchSources(ctx, term, service)
		if err != nil {
			continue
		}
		if match := bestMatch(d.track, service, found); match != nil {
			return match
		}
	}
	return nil
}

// resolveElsewhere matches suggestions that have no source to play on yet,
// a few per round, while TIDAL itself is off.
func (s *Server) resolveElsewhere(ctx context.Context) {
	if s.ServiceEnabled("tidal") || len(s.elsewhereSources()) == 0 {
		return
	}
	d := &s.vibeDiscovery
	var due []discovered
	d.mu.Lock()
	for _, t := range d.tracks {
		if t.alt == nil && time.Since(t.tried) > resolveRetry && discoverySongOK(t.track) {
			due = append(due, t)
		}
	}
	d.mu.Unlock()
	// Spend the searches on the most popular suggestions first.
	sort.SliceStable(due, func(i, j int) bool { return due[i].candidate.Popularity > due[j].candidate.Popularity })
	for i, t := range due {
		if i >= resolvePerRound || ctx.Err() != nil || s.ServiceEnabled("tidal") {
			return
		}
		if i > 0 {
			select {
			case <-ctx.Done():
				return
			case <-time.After(150 * time.Millisecond):
			}
		}
		alt := s.matchElsewhere(ctx, t)
		d.mu.Lock()
		if cur, ok := d.tracks[t.candidate.Key]; ok {
			cur.alt, cur.tried = alt, time.Now()
			d.tracks[t.candidate.Key] = cur
		}
		d.mu.Unlock()
	}
}

// tidalDiscoveries are TIDAL's suggestions as they can play now: from
// TIDAL when it's on, otherwise from the source each was matched onto.
func (s *Server) tidalDiscoveries() []discovered {
	if s.tidal == nil {
		return nil
	}
	all := s.vibeDiscovery.all()
	if s.ServiceEnabled("tidal") {
		return all
	}
	out := make([]discovered, 0, len(all))
	for _, d := range all {
		if d.alt == nil || !s.ServiceEnabled(Str(d.alt, "service")) {
			continue
		}
		service := Str(d.alt, "service")
		d.candidate.Key = likeIdentityKey(Str(d.alt, "uri"), service)
		d.track = d.alt
		out = append(out, d)
	}
	return out
}
