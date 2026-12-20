package jukebox

import (
	"context"
	"maps"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/nexdynamic/fair-play/internal/providers/discogs"
	"github.com/nexdynamic/fair-play/internal/providers/reccobeats"
	"github.com/nexdynamic/fair-play/internal/vibe"
)

// Preview, start and refill share one slot. Track handovers never wait on
// Spotify or ReccoBeats. A single slot coalesces overlapping dial changes.
type spotifyDiscovery struct {
	singles func(context.Context, string, string) ([]discogs.Single, error)
	slot    chan struct{}
	mu      sync.Mutex
	batches map[string]spotifyBatch
}

type spotifyBatch struct {
	at     time.Time
	tracks []discovered
}

func (d *spotifyDiscovery) cached(genre string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	b, ok := d.batches[genre]
	return ok && time.Since(b.at) < discoveryTTL
}

func (d *spotifyDiscovery) store(genre string, tracks []discovered) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.batches == nil {
		d.batches = map[string]spotifyBatch{}
	}
	d.batches[genre] = spotifyBatch{time.Now(), tracks}
	// At most 20 genre searches with up to 20 tracks each.
	if len(d.batches) > 20 {
		oldest := genre
		for k, b := range d.batches {
			if b.at.Before(d.batches[oldest].at) {
				oldest = k
			}
		}
		delete(d.batches, oldest)
	}
}

func (d *spotifyDiscovery) all() []discovered {
	d.mu.Lock()
	defer d.mu.Unlock()
	var out []discovered
	for _, b := range d.batches {
		if time.Since(b.at) < discoveryTTL {
			out = append(out, b.tracks...)
		}
	}
	return out
}

func (s *Server) spotifyDiscoveryEnabled() bool {
	return !s.Cfg.ReadOnly && s.Live != nil && s.spotifyVibes.singles != nil && s.ServiceEnabled("spotify")
}

// With no genre selected, start with the room's most common library genres.
func (s *Server) discoveryGenres(selected []string) []string {
	if len(selected) == 0 {
		var rows []struct {
			Name string `db:"name"`
		}
		if err := s.db().NewQuery(`SELECT g.value AS name FROM library_tracks t, json_each(t.genres) g
 WHERE t.removed = 0 GROUP BY g.value ORDER BY count(*) DESC, g.value LIMIT 2`).All(&rows); err != nil {
			return nil
		}
		for _, r := range rows {
			selected = append(selected, r.Name)
		}
	}
	var genres []string
	for _, g := range selected {
		if name, ok := s.genres.lookup(g); ok && !strings.ContainsAny(name, "\"\\:") {
			genres = append(genres, strings.ToLower(name))
		}
	}
	return genres
}

// A failed provider lookup must not block a mixed vibe from using the library.
// Do not cache failures; the next preview can retry.
func (s *Server) prepareSpotify(ctx context.Context, cfg vibe.Config) bool {
	if cfg.Discovery <= 0 || !s.spotifyDiscoveryEnabled() {
		return true
	}
	d := &s.spotifyVibes
	ctx, cancel := context.WithTimeout(ctx, 11*time.Second)
	defer cancel()
	for _, genre := range s.discoveryGenres(cfg.Genres) {
		if d.cached(genre) {
			continue
		}
		select {
		case d.slot <- struct{}{}:
		case <-ctx.Done():
			return false
		}
		ok := func() bool {
			defer func() { <-d.slot }()
			if d.cached(genre) {
				return true
			}
			if ctx.Err() != nil || !s.spotifyDiscoveryEnabled() {
				return false
			}
			tracks, err := s.verifiedSpotifyBatch(ctx, genre, "", s.spotifyDiscoveryEnabled)
			if err != nil || ctx.Err() != nil || !s.spotifyDiscoveryEnabled() {
				return false
			}
			if len(tracks) == 0 {
				return true
			}
			d.store(genre, tracks)
			return true
		}()
		if !ok {
			return false
		}
	}
	return true
}

func (s *Server) spotifyGenreTracks(ctx context.Context, genre string, data M) ([]discovered, error) {
	var items []M
	var tracks []discovered
	var ids []string
	for _, raw := range List(s.Normalise(data), "tracks") {
		item, _ := raw.(M)
		uri := Str(item, "uri")
		if ServiceKey(Str(item, "service")) != "spotify" || !spotifyTrack.MatchString(uri) || Str(item, "title") == "" || Str(item, "artist") == "" {
			continue
		}
		items = append(items, item)
		if len(items) == 20 {
			break
		}
	}
	items, err := s.checkSpotifyLengths(ctx, items)
	if err != nil {
		return nil, err
	}
	for _, item := range items {
		uri := Str(item, "uri")
		c := vibe.Candidate{Key: likeIdentityKey(uri, "spop"), Title: Str(item, "title"), Artist: Str(item, "artist"), Album: Str(item, "album"),
			Genres: map[string]bool{normGenre(genre): true}, Popularity: -1, Confidence: 1}
		tracks = append(tracks, discovered{candidate: c, track: item, at: time.Now()})
		ids = append(ids, reccobeats.SpotifyID(uri))
	}
	if len(ids) > 0 && s.features != nil {
		audioCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		features, _ := s.features.ByIDs(audioCtx, ids)
		for _, f := range features {
			for i, id := range ids {
				if id != f.SpotifyID {
					continue
				}
				c := &tracks[i].candidate
				c.Tempo = vibe.NormaliseTempo(f.Tempo)
				c.MusicalKey = featureRow{PitchClass: float64(f.Key), Mode: float64(f.Mode)}.musicalKey()
				c.Audio = &vibe.Audio{Energy: f.Energy, Valence: f.Valence, Danceability: f.Danceability, Acousticness: f.Acousticness, Instrumentalness: f.Instrumentalness, Liveness: f.Liveness}
			}
		}
	}
	return tracks, nil
}

// Provider IDs differ across services. Also recognise the same lead artist
// and title, ignoring featured credits and edition suffixes.
func discoveryRecording(artist, title string) string {
	a, t := norm(firstArtist(artist)), norm(coreTitle(title))
	if a == "" || t == "" {
		return ""
	}
	return a + "\x00" + t
}

func (s *Server) addDiscoveries(set *candidateSet) error {
	tracks := s.tidalDiscoveries()
	if s.spotifyDiscoveryEnabled() {
		tracks = append(tracks, s.spotifyVibes.all()...)
	}
	return s.includeDiscoveries(set, tracks)
}

func (s *Server) includeDiscoveries(set *candidateSet, tracks []discovered) error {
	if len(tracks) == 0 {
		return nil
	}
	seen, err := s.discoveryHistory()
	if err != nil {
		return err
	}
	for _, c := range set.pool {
		seen[discoveryRecording(c.Artist, c.Title)] = true
	}
	// Prefer the classified result if TIDAL also suggests the same song without tags.
	sort.Slice(tracks, func(i, j int) bool {
		a, b := tracks[i].candidate, tracks[j].candidate
		if len(a.Genres) != len(b.Genres) {
			return len(a.Genres) > len(b.Genres)
		}
		return a.Key < b.Key
	})
	byKey := map[string]int{}
	for _, d := range tracks {
		if !discoverySongOK(d.track) {
			continue
		}
		c := d.candidate
		if i, ok := byKey[c.Key]; ok && len(c.Genres) > 0 {
			for g := range c.Genres {
				set.pool[i].Genres[g] = true
			}
			continue
		}
		song := discoveryRecording(c.Artist, c.Title)
		if seen[c.Key] || set.tracks[c.Key] != nil || (song != "" && seen[song]) {
			continue
		}
		seen[song] = true
		byKey[c.Key] = len(set.pool)
		c.Genres = maps.Clone(c.Genres)
		set.pool = append(set.pool, c)
		set.tracks[c.Key] = d.track
	}
	return nil
}

func (s *Server) discoveryHistory() (map[string]bool, error) {
	// Include past sessions and unavailable originals, even when a track has
	// since left the library. Recheck on every pick, not just at search time.
	var rows []struct {
		Key    string `db:"trackKey"`
		Artist string `db:"artist"`
		Title  string `db:"title"`
	}
	if err := s.db().NewQuery(`SELECT DISTINCT trackKey, coalesce(json_extract(track,'$.artist'),'') AS artist,
		coalesce(json_extract(track,'$.title'),'') AS title FROM (
			SELECT trackKey, track FROM plays UNION ALL SELECT trackKey, track FROM library_tracks WHERE removed = 0
		) WHERE json_valid(track)`).All(&rows); err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for _, r := range rows {
		seen[r.Key] = true
		seen[discoveryRecording(r.Artist, r.Title)] = true
	}
	return seen, nil
}
