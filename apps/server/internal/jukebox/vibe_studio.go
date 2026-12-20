package jukebox

import (
	"context"
	"encoding/json"
	"hash/fnv"
	"math"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/nexdynamic/fair-play/internal/access"
	"github.com/nexdynamic/fair-play/internal/providers/tidal"
	"github.com/nexdynamic/fair-play/internal/settings"
	"github.com/nexdynamic/fair-play/internal/vibe"
	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/router"
)

// Vibe Studio: vibes made from a configuration (genres, moods, tempo, key
// mixing, progression, discovery) instead of a single genre. The Vibe Engine
// (internal/vibe) picks each track; this file feeds it candidates, keeps
// its session state with the vibe in the playback engine, saves people's
// vibes and serves the studio's options and previews.

const (
	SavedVibes = "saved_vibes"
	// maxSavedVibes is how many vibes one person may keep.
	maxSavedVibes = 30
	// previewLength is how many tracks a preview plays forward.
	previewLength = 12
	// assumedMinutes is a track's length when a preview plays a session forward.
	assumedMinutes = 4.0
	// discoveryTTL is how long a seed's similar tracks are reused.
	discoveryTTL = 6 * time.Hour
	// discoveryLimit bounds the in-memory discovery pool.
	discoveryLimit = 400
)

// moodTags are crowd tags (Last.fm) that describe a feel rather than a genre.
// They supplement TIDAL's tone tags; a tag counts only if it is literally one
// of these, so no feel is inferred from a genre.
var moodTags = map[string]bool{"chill": true, "chillout": true, "mellow": true, "relaxing": true, "relaxed": true, "calm": true,
	"dreamy": true, "melancholic": true, "melancholy": true, "sad": true, "happy": true, "upbeat": true, "energetic": true,
	"dark": true, "groovy": true, "uplifting": true, "atmospheric": true, "romantic": true, "intense": true, "aggressive": true,
	"euphoric": true, "sensual": true, "hypnotic": true, "warm": true, "moody": true, "peaceful": true, "playful": true}

// candidateSet is the engine's pool plus what it takes to play a pick.
type candidateSet struct {
	pool   []vibe.Candidate
	tracks map[string]M // trackKey → the playable track
	// tidalProfiles counts candidates described by TIDAL, for attribution.
	tidalProfiles int
	// featured counts candidates with measured audio features.
	featured int
}

// vibeCandidates builds the pool: every playable library track with its
// genres, likes and musical profile, plus discovered tracks when the vibe
// wants discovery and the corresponding source is on.
func (s *Server) vibeCandidates(discovery bool) (candidateSet, error) {
	members, err := s.vibePool()
	if err != nil {
		return candidateSet{}, err
	}
	profiles, err := s.profiles()
	if err != nil {
		return candidateSet{}, err
	}
	features, err := s.audioFeatures()
	if err != nil {
		return candidateSet{}, err
	}
	var tagRows []struct {
		Key  string `db:"trackKey"`
		Tags string `db:"tags"`
	}
	if err := s.db().NewQuery(`SELECT trackKey, tags FROM library_tracks WHERE removed = 0 AND tags <> '[]'`).All(&tagRows); err != nil {
		return candidateSet{}, err
	}
	crowd := map[string][]string{}
	for _, row := range tagRows {
		for _, tag := range jsonList(row.Tags) {
			if moodTags[strings.ToLower(strings.TrimSpace(tag))] {
				crowd[row.Key] = append(crowd[row.Key], strings.ToLower(strings.TrimSpace(tag)))
			}
		}
	}
	set := candidateSet{tracks: make(map[string]M, len(members))}
	for _, m := range members {
		c := vibe.Candidate{Key: m.key, Title: Str(m.track, "title"), Artist: Str(m.track, "artist"), Album: Str(m.track, "album"),
			Familiar: true, Likes: m.likes, Genres: m.genres, Popularity: -1, Confidence: 1}
		if p, ok := profiles[m.key]; ok {
			c.Tempo, c.MusicalKey, c.Confidence = p.BPM, p.musicalKey(), p.Confidence
			c.Popularity = p.Popularity
			c.Tones = lowerAll(jsonList(p.Tones))
			if p.Source == "tidal" {
				set.tidalProfiles++
			}
		}
		if f, ok := features[m.key]; ok {
			// Measured audio is the better source for tempo and key; TIDAL
			// withholds both from third-party apps.
			if f.Tempo > 0 {
				c.Tempo = f.Tempo
			}
			if k := f.musicalKey(); k != nil {
				c.MusicalKey = k
			}
			c.Audio = f.audio()
			if _, profiled := profiles[m.key]; !profiled || c.Confidence < f.Confidence {
				c.Confidence = f.Confidence
			}
			set.featured++
		}
		c.Tones = mergeTones(c.Tones, crowd[m.key])
		set.pool = append(set.pool, c)
		set.tracks[m.key] = m.track
	}
	if discovery {
		if err := s.addDiscoveries(&set); err != nil {
			return candidateSet{}, err
		}
	}
	return set, nil
}

func lowerAll(values []string) []string {
	out := make([]string, 0, len(values))
	for _, v := range values {
		out = append(out, strings.ToLower(strings.TrimSpace(v)))
	}
	return out
}

func mergeTones(a, b []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, v := range append(append([]string{}, a...), b...) {
		if v != "" && !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	return out
}

// discoveryPlayable reports whether discovered tracks could play now.
func (s *Server) discoveryPlayable() bool {
	return s.spotifyDiscoveryEnabled() || s.tidalDiscoveryPlayable()
}

// discoveryCache holds tracks TIDAL suggested as similar to what a vibe
// played. It lives in memory only: TIDAL's data is cached, never stored.
type discoveryCache struct {
	mu     sync.Mutex
	tracks map[string]discovered
	seeds  map[string]time.Time
	busy   bool
}

type discovered struct {
	candidate vibe.Candidate
	track     M
	at        time.Time
	isrc      string
	// alt is the same recording on another source, for when TIDAL is off;
	// tried is when it was last searched for.
	alt   M
	tried time.Time
}

func (d *discoveryCache) all() []discovered {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := make([]discovered, 0, len(d.tracks))
	for _, t := range d.tracks {
		if time.Since(t.at) < discoveryTTL {
			out = append(out, t)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].candidate.Key < out[j].candidate.Key })
	return out
}

func (d *discoveryCache) size() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return len(d.tracks)
}

// discover asks TIDAL, in the background, for tracks similar to the given
// TIDAL track IDs it hasn't asked about recently, reads them with
// ReccoBeats and, while TIDAL is off, matches them onto a source that's on.
// TIDAL's catalogue is used whether or not TIDAL is a music source.
func (s *Server) discover(seeds []string) {
	if s.tidal == nil || !s.tidalDiscoveryPlayable() {
		return
	}
	d := &s.vibeDiscovery
	d.mu.Lock()
	if d.busy {
		d.mu.Unlock()
		return
	}
	var due []string
	for _, id := range seeds {
		if at, ok := d.seeds[id]; !ok || time.Since(at) > discoveryTTL {
			due = append(due, id)
		}
	}
	d.busy = true
	d.mu.Unlock()
	go func() {
		defer func() { d.mu.Lock(); d.busy = false; d.mu.Unlock() }()
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		defer s.resolveElsewhere(ctx)
		for _, seed := range due[:min(3, len(due))] {
			ids, err := s.tidal.Similar(ctx, seed)
			if err != nil {
				return
			}
			tracks, err := s.tidal.Tracks(ctx, ids[:min(len(ids), tidal.MaxBatch)])
			if err != nil {
				return
			}
			found := make([]discovered, 0, len(tracks))
			for _, t := range tracks {
				uri := "tidal://song/" + t.ID
				key := likeIdentityKey(uri, "tidal")
				c := vibe.Candidate{Key: key, Title: t.Title, Artist: strings.Join(t.Artists, ", "), Popularity: t.Popularity,
					Tempo: vibe.NormaliseTempo(t.BPM), Tones: lowerAll(t.Tones), Genres: map[string]bool{}, Confidence: 1}
				if k, ok := vibe.ParseKey(t.Key, t.KeyScale); ok {
					c.MusicalKey = &k
				}
				found = append(found, discovered{candidate: c, at: time.Now(), isrc: t.ISRC, track: M{"service": "tidal", "uri": uri,
					"title": t.Title, "artist": c.Artist, "duration": t.Duration, "source": "Tidal"}})
			}
			s.readTidalAudio(ctx, found)
			d.mu.Lock()
			if d.tracks == nil {
				d.tracks, d.seeds = map[string]discovered{}, map[string]time.Time{}
			}
			d.seeds[seed] = time.Now()
			for _, f := range found {
				// Keep a match already made for the same suggestion.
				if old, ok := d.tracks[f.candidate.Key]; ok {
					f.alt, f.tried = old.alt, old.tried
				}
				d.tracks[f.candidate.Key] = f
			}
			for len(d.tracks) > discoveryLimit {
				oldest, at := "", time.Now()
				for k, t := range d.tracks {
					if t.at.Before(at) {
						oldest, at = k, t.at
					}
				}
				delete(d.tracks, oldest)
			}
			d.mu.Unlock()
		}
	}()
}

// studioPick is the last pick's explanation, for the developer console.
type studioPick struct {
	At       float64     `json:"at"`
	Vibe     string      `json:"vibe"`
	Millis   float64     `json:"millis"`
	Picked   string      `json:"picked"`
	Report   vibe.Report `json:"report"`
	Top      []pickedTop `json:"top"`
	Discover int         `json:"discovery"`
}

// pickedTop is one of the best-scoring candidates with what it was.
type pickedTop struct {
	vibe.Choice
	Title  string  `json:"title"`
	Artist string  `json:"artist"`
	Tempo  float64 `json:"tempo,omitempty"`
	Key    string  `json:"musicalKey,omitempty"`
}

var lastStudioPick struct {
	sync.Mutex
	pick *studioPick
}

// vibeState reads a studio vibe's engine state and config from the runtime vibe.
func vibeState(v M) (vibe.Config, vibe.State) {
	var cfg vibe.Config
	var st vibe.State
	if raw, err := json.Marshal(v["config"]); err == nil {
		_ = json.Unmarshal(raw, &cfg)
	}
	if raw, err := json.Marshal(v["engine"]); err == nil {
		_ = json.Unmarshal(raw, &st)
	}
	return cfg, st
}

func asM(value any) M {
	raw, err := json.Marshal(value)
	if err != nil {
		return M{}
	}
	var out M
	_ = json.Unmarshal(raw, &out)
	return out
}

// pickStudioTrack chooses a studio vibe's next track. It returns the track,
// its library key, and the vibe with its engine state moved on.
func (s *Server) pickStudioTrack(v M) (M, string, M, error) {
	cfg, st := vibeState(v)
	started := time.Now()
	set, err := s.vibeCandidates(cfg.Discovery > 0)
	if err != nil {
		return nil, "", v, err
	}
	elapsed := math.Max(0, (s.Wall()-Num(v, "startedAt"))/60)
	choice, report, ok := vibe.Next(cfg, set.pool, st, elapsed)
	pick := &studioPick{At: s.Wall(), Vibe: Str(v, "name"), Millis: float64(time.Since(started).Microseconds()) / 1000,
		Report: report, Discover: s.vibeDiscovery.size()}
	if ok {
		pick.Picked = choice.Key
	}
	for _, c := range report.Top {
		top := pickedTop{Choice: c, Title: c.Candidate.Title, Artist: c.Candidate.Artist, Tempo: c.Candidate.Tempo}
		if c.Candidate.MusicalKey != nil {
			top.Key = c.Candidate.MusicalKey.CamelotCode()
		}
		pick.Top = append(pick.Top, top)
	}
	pick.Report.Top = nil
	lastStudioPick.Lock()
	lastStudioPick.pick = pick
	lastStudioPick.Unlock()
	if !ok {
		return nil, "", v, nil
	}
	st = st.Remember(choice.Candidate, elapsed)
	// Seed discovery with what the session has played lately, from any
	// source: library tracks carry the TIDAL recording their profile matched.
	if cfg.Discovery > 0 {
		var seeds []string
		for i := len(st.History) - 1; i >= 0 && len(seeds) < 3; i-- {
			key := st.History[i].Key
			if id := s.tidalSeed(key, set.tracks[key]); id != "" {
				seeds = append(seeds, id)
			}
		}
		s.discover(seeds)
	}
	return s.WithArt(set.tracks[choice.Key]), choice.Key, With(v, "engine", asM(st)), nil
}

// noteVibeSkip marks the playing studio-vibe track as skipped in the
// session, so the engine eases off that artist for a while.
func (e *Playback) noteVibeSkip() {
	v, current := e.vibe(), e.current()
	key := Str(current, "vibeKey")
	if v == nil || v["config"] == nil || key == "" {
		return
	}
	cfg, st := vibeState(v)
	_ = cfg
	for i := len(st.History) - 1; i >= 0; i-- {
		if st.History[i].Key == key {
			st.History[i].Skipped = true
			e.Save("vibe", With(v, "engine", asM(st)))
			return
		}
	}
}

// SetStudioVibe starts (or replaces) a vibe built from cfg. The name is
// what the room sees ("Late-night jazz house").
func (e *Playback) SetStudioVibe(cfg vibe.Config, name, person string) (M, error) {
	cfg, err := cfg.Normalise()
	if err != nil {
		return nil, userErr("%s", err.Error())
	}
	name = Clean(strings.TrimSpace(name), 60)
	if name == "" {
		name = "Custom vibe"
	}
	set, err := e.s.vibeCandidates(cfg.Discovery > 0)
	if err != nil {
		return nil, err
	}
	ranked, _ := vibe.Rank(cfg, set.pool, vibe.State{}, 0)
	if len(ranked) == 0 {
		return nil, userErr("That vibe has nothing to play right now.")
	}
	h := fnv.New64a()
	h.Write([]byte(name + e.s.QueueSession()))
	_, _ = h.Write([]byte(time.Now().String()))
	return e.applyVibe(name, func(M) M {
		return M{"name": name, "session": e.s.QueueSession(), "recent": []any{}, "artist": "", "by": person,
			"config": asM(cfg), "engine": asM(vibe.State{Seed: h.Sum64()}), "startedAt": e.s.Wall()}
	}, person)
}

type savedVibe struct {
	ID        string  `db:"id" json:"id"`
	Name      string  `db:"name" json:"name"`
	Config    string  `db:"config" json:"-"`
	UpdatedAt float64 `db:"updatedAt" json:"updatedAt"`
}

func (s *Server) savedVibes(person string) ([]M, error) {
	var rows []savedVibe
	if err := s.db().NewQuery(`SELECT id, name, config, updatedAt FROM saved_vibes WHERE person = {:person} ORDER BY updatedAt DESC`).
		Bind(dbx.Params{"person": person}).All(&rows); err != nil {
		return nil, err
	}
	out := make([]M, 0, len(rows))
	for _, r := range rows {
		var cfg vibe.Config
		if json.Unmarshal([]byte(r.Config), &cfg) != nil {
			continue
		}
		if cfg, err := cfg.Normalise(); err == nil {
			out = append(out, M{"id": r.ID, "name": r.Name, "config": cfg, "updatedAt": r.UpdatedAt})
		}
	}
	return out, nil
}

// saveVibe creates or updates one of a person's vibes.
func (s *Server) saveVibe(person, id, name string, cfg vibe.Config) (string, error) {
	cfg, err := cfg.Normalise()
	if err != nil {
		return "", userErr("%s", err.Error())
	}
	name = Clean(strings.TrimSpace(name), 60)
	if name == "" {
		return "", userErr("Name the vibe.")
	}
	collection, err := s.App.FindCollectionByNameOrId(SavedVibes)
	if err != nil {
		return "", err
	}
	var record *core.Record
	if id != "" {
		record, err = s.App.FindRecordById(collection, id)
		if err != nil || record.GetString("person") != person {
			return "", userErr("That vibe isn't yours to change.")
		}
	} else {
		n, err := s.App.CountRecords(collection, dbx.HashExp{"person": person})
		if err != nil {
			return "", err
		}
		if n >= maxSavedVibes {
			return "", userErr("You can keep up to %d vibes.", maxSavedVibes)
		}
		record = core.NewRecord(collection)
		record.Set("person", person)
		record.Set("createdAt", s.Wall())
	}
	record.Set("name", name)
	record.Set("config", cfg)
	record.Set("updatedAt", s.Wall())
	return record.Id, s.App.Save(record)
}

func (s *Server) deleteVibe(person, id string) error {
	collection, err := s.App.FindCollectionByNameOrId(SavedVibes)
	if err != nil {
		return err
	}
	record, err := s.App.FindRecordById(collection, id)
	if err != nil || record.GetString("person") != person {
		return userErr("That vibe isn't yours to delete.")
	}
	return s.App.Delete(record)
}

// studioOptions describes what the catalogue can support: the genres and
// moods it has enough tracks for, and how much of it has tempo and key.
func (s *Server) studioOptions(set candidateSet) M {
	names := map[string]string{}
	var rows []struct {
		Name string `db:"name"`
	}
	_ = s.db().NewQuery(`SELECT name FROM genres`).All(&rows)
	for _, r := range rows {
		names[normGenre(r.Name)] = r.Name
	}
	genreCount, moodCount, keyCount := map[string]int{}, map[string]int{}, map[string]int{}
	histogram := make([]int, 0)
	const lo, hi, bucket = 60, 200, 5
	histogram = make([]int, (hi-lo)/bucket)
	familiar, withTempo, withKey, withTones, withAudio := 0, 0, 0, 0, 0
	// Feel histograms: how the library spreads over each measure, in tenths.
	feel := map[string][]int{"energy": make([]int, 10), "mood": make([]int, 10), "danceability": make([]int, 10), "acoustic": make([]int, 10)}
	tenth := func(v float64) int { return min(9, max(0, int(v*10))) }
	for _, c := range set.pool {
		if !c.Familiar {
			continue
		}
		familiar++
		for g := range c.Genres {
			genreCount[g]++
		}
		for _, t := range c.Tones {
			moodCount[t]++
		}
		if len(c.Tones) > 0 {
			withTones++
		}
		if a := c.Audio; a != nil {
			withAudio++
			feel["energy"][tenth(a.Energy)]++
			feel["mood"][tenth(a.Valence)]++
			feel["danceability"][tenth(a.Danceability)]++
			feel["acoustic"][tenth(a.Acousticness)]++
		}
		if c.Tempo > 0 {
			withTempo++
			if i := int(c.Tempo-lo) / bucket; c.Tempo >= lo && i < len(histogram) {
				histogram[i]++
			}
		}
		if c.MusicalKey != nil {
			withKey++
			keyCount[c.MusicalKey.CamelotCode()]++
		}
	}
	genres := []M{}
	for norm, n := range genreCount {
		if n >= vibeMinimum && names[norm] != "" {
			genres = append(genres, M{"name": names[norm], "count": n})
		}
	}
	sort.Slice(genres, func(i, j int) bool {
		if genres[i]["count"].(int) != genres[j]["count"].(int) {
			return genres[i]["count"].(int) > genres[j]["count"].(int)
		}
		return Str(genres[i], "name") < Str(genres[j], "name")
	})
	moods := []M{}
	for name, n := range moodCount {
		if n >= vibeMinimum {
			moods = append(moods, M{"name": name, "count": n})
		}
	}
	sort.Slice(moods, func(i, j int) bool {
		if moods[i]["count"].(int) != moods[j]["count"].(int) {
			return moods[i]["count"].(int) > moods[j]["count"].(int)
		}
		return Str(moods[i], "name") < Str(moods[j], "name")
	})
	if len(moods) > 24 {
		moods = moods[:24]
	}
	share := func(n int) float64 {
		if familiar == 0 {
			return 0
		}
		return math.Round(1000*float64(n)/float64(familiar)) / 1000
	}
	curves := M{}
	for _, kind := range []string{vibe.Steady, vibe.Build, vibe.WindDown, vibe.Waves} {
		curves[kind] = vibe.Curve(kind, 0, 48)
	}
	return M{
		"tracks":    familiar,
		"genres":    genres,
		"moods":     moods,
		"tempo":     M{"coverage": share(withTempo), "histogram": histogram, "from": lo, "step": bucket},
		"keys":      M{"coverage": share(withKey), "counts": keyCount},
		"tones":     M{"coverage": share(withTones)},
		"feel":      M{"coverage": share(withAudio), "histograms": feel},
		"discovery": M{"available": s.discoveryPlayable(), "spotify": s.spotifyDiscoveryEnabled()},
		"curves":    curves,
		// TIDAL's terms ask for attribution wherever its data is shown.
		"attribution": M{"tidal": set.tidalProfiles > 0},
	}
}

// studioPreview plays a vibe forward without playing anything.
func (s *Server) studioPreview(cfg vibe.Config) (M, error) {
	cfg, err := cfg.Normalise()
	if err != nil {
		return nil, userErr("%s", err.Error())
	}
	set, err := s.vibeCandidates(cfg.Discovery > 0)
	if err != nil {
		return nil, err
	}
	raw, _ := json.Marshal(cfg)
	h := fnv.New64a()
	h.Write(raw)
	seq, report := vibe.Sequence(cfg, set.pool, vibe.State{Seed: h.Sum64()}, previewLength, assumedMinutes)
	sample := []M{}
	known := 0
	for i, c := range seq {
		item := M{"key": c.Key, "title": c.Candidate.Title, "artist": c.Candidate.Artist, "familiar": c.Candidate.Familiar,
			"at": float64(i) * assumedMinutes, "score": math.Round(c.Score*1000) / 1000}
		if t := set.tracks[c.Key]; t != nil {
			item["art"] = Str(s.WithArt(t), "albumart")
			item["service"] = Str(t, "service")
		}
		if c.Candidate.Tempo > 0 {
			item["tempo"] = c.Candidate.Tempo
			known++
		}
		if c.TargetTempo > 0 {
			item["targetTempo"] = math.Round(c.TargetTempo*10) / 10
		}
		if a := c.Candidate.Audio; a != nil {
			item["energy"] = math.Round(a.Energy*100) / 100
			item["mood"] = math.Round(a.Valence*100) / 100
		}
		if c.TargetEnergy > 0 {
			item["targetEnergy"] = math.Round(c.TargetEnergy*100) / 100
		}
		if c.Candidate.MusicalKey != nil {
			item["musicalKey"] = c.Candidate.MusicalKey.String()
			item["camelot"] = c.Candidate.MusicalKey.CamelotCode()
		}
		sample = append(sample, item)
	}
	// Seed TIDAL's suggestions from the library tracks this vibe would open
	// with, so a later preview or the first picks can include them.
	if cfg.Discovery > 0 {
		var seeds []string
		for _, c := range seq {
			if !c.Candidate.Familiar || len(seeds) >= 3 {
				continue
			}
			if id := s.tidalSeed(c.Key, set.tracks[c.Key]); id != "" {
				seeds = append(seeds, id)
			}
		}
		s.discover(seeds)
	}
	return M{
		"candidates": report.Candidates,
		"eligible":   report.Eligible,
		"rejected":   report.Rejected,
		"sample":     sample,
		"curve":      vibe.Curve(cfg.Progression.Kind, cfg.Progression.Minutes, 48),
		"profiled":   known,
	}, nil
}

// vibeDiagnostics reports metadata coverage and the engine's last pick.
func (s *Server) vibeDiagnostics(*core.RequestEvent) (any, error) {
	var c struct {
		Tracks     int     `db:"tracks"`
		Profiled   int     `db:"profiled"`
		Tempo      int     `db:"tempo"`
		Key        int     `db:"musicalKey"`
		Modal      int     `db:"modal"`
		Tones      int     `db:"tones"`
		Popularity int     `db:"popularity"`
		ISRC       int     `db:"isrc"`
		None       int     `db:"none"`
		Failed     int     `db:"failed"`
		Confidence float64 `db:"confidence"`
		Genres     int     `db:"genres"`
		Audio      int     `db:"audio"`
		AudioNone  int     `db:"audioNone"`
		AudioNoID  int     `db:"audioNoId"`
		AudioFail  int     `db:"audioFailed"`
	}
	err := s.db().NewQuery(`SELECT count(*) AS tracks,
		coalesce(sum(p.status = 'ok' AND p.expiresAt > {:now}), 0) AS profiled,
		coalesce(sum((p.status = 'ok' AND p.bpm > 0) OR (f.status = 'ok' AND f.tempo > 0)), 0) AS tempo,
		coalesce(sum((p.status = 'ok' AND p.musicalKey <> '') OR (f.status = 'ok' AND f.pitchClass >= 0)), 0) AS musicalKey,
		coalesce(sum(p.status = 'ok' AND p.keyScale NOT IN ('', 'MAJOR', 'MINOR')), 0) AS modal,
		coalesce(sum(p.status = 'ok' AND p.tones <> '[]'), 0) AS tones,
		coalesce(sum(p.status = 'ok' AND p.popularity >= 0), 0) AS popularity,
		coalesce(sum(p.isrc <> ''), 0) AS isrc,
		coalesce(sum(p.status = 'none'), 0) AS none,
		coalesce(sum(p.status = 'failed'), 0) AS failed,
		coalesce(avg(CASE WHEN p.status = 'ok' THEN p.matchConfidence END), 0) AS confidence,
		coalesce(sum(t.genres <> '[]'), 0) AS genres,
		coalesce(sum(f.status = 'ok' AND f.expiresAt > {:now}), 0) AS audio,
		coalesce(sum(f.status = 'none' AND f.match <> ''), 0) AS audioNone,
		coalesce(sum(f.status = 'none' AND f.match = ''), 0) AS audioNoId,
		coalesce(sum(f.status = 'failed'), 0) AS audioFailed
		FROM library_tracks t LEFT JOIN recording_profiles p ON p.trackKey = t.trackKey
		LEFT JOIN audio_features f ON f.trackKey = t.trackKey WHERE t.removed = 0`).
		Bind(dbx.Params{"now": s.Wall()}).One(&c)
	if err != nil {
		return nil, err
	}
	var matches []struct {
		Match string `db:"match"`
		N     int    `db:"n"`
	}
	_ = s.db().NewQuery(`SELECT match, count(*) AS n FROM recording_profiles WHERE status = 'ok' GROUP BY match`).All(&matches)
	byMatch := M{}
	for _, m := range matches {
		byMatch[m.Match] = m.N
	}
	var duplicates int
	_ = s.db().NewQuery(`SELECT count(*) FROM (SELECT isrc FROM recording_profiles WHERE isrc <> '' GROUP BY isrc HAVING count(*) > 1)`).Row(&duplicates)
	share := func(n int) float64 {
		if c.Tracks == 0 {
			return 0
		}
		return math.Round(1000*float64(n)/float64(c.Tracks)) / 1000
	}
	provider := M{"configured": s.tidal != nil, "scope": s.Cfg.Tidal.Scope}
	if s.tidal != nil {
		if until := s.tidal.CoolingUntil(); time.Until(until) > 0 {
			provider["coolingUntil"] = until.Unix()
		}
		provider["tier"] = s.tidal.Tier()
		lastTidalFields.Lock()
		if lastTidalFields.tracks > 0 {
			provider["fields"], provider["sampled"] = lastTidalFields.counts, lastTidalFields.tracks
		}
		lastTidalFields.Unlock()
	}
	var audioMatches []struct {
		Match string `db:"match"`
		N     int    `db:"n"`
	}
	_ = s.db().NewQuery(`SELECT match, count(*) AS n FROM audio_features WHERE status = 'ok' GROUP BY match`).All(&audioMatches)
	audioBy := M{}
	for _, m := range audioMatches {
		audioBy[m.Match] = m.N
	}
	features := M{"configured": s.features != nil, "matches": audioBy, "unknown": c.AudioNone, "noId": c.AudioNoID, "failed": c.AudioFail}
	if s.features != nil {
		if until := s.features.CoolingUntil(); time.Until(until) > 0 {
			features["coolingUntil"] = until.Unix()
		}
	}
	lastStudioPick.Lock()
	pick := lastStudioPick.pick
	lastStudioPick.Unlock()
	return M{
		"tracks": c.Tracks,
		"coverage": M{"profiled": share(c.Profiled), "tempo": share(c.Tempo), "key": share(c.Key), "modal": share(c.Modal),
			"tones": share(c.Tones), "popularity": share(c.Popularity), "isrc": share(c.ISRC), "genres": share(c.Genres),
			"audio": share(c.Audio)},
		"features":        features,
		"matches":         byMatch,
		"matchConfidence": math.Round(c.Confidence*1000) / 1000,
		"duplicateIsrcs":  duplicates,
		"unavailable":     c.None,
		"failed":          c.Failed,
		"tidal":           provider,
		"discovery":       M{"playable": s.discoveryPlayable(), "cached": s.vibeDiscovery.size()},
		"lastPick":        pick,
	}, nil
}

func decodeConfig(value any) (vibe.Config, error) {
	cfg := vibe.DefaultConfig()
	raw, err := json.Marshal(value)
	if err != nil {
		return cfg, err
	}
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return cfg, userErr("That vibe couldn't be read.")
	}
	return cfg, nil
}

func (s *Server) vibeStudioRoutes(r *router.Router[*core.RequestEvent]) {
	feature := settings.FeatureVibes
	s.handle(r, http.MethodGet, "/api/vibe-studio", access.Need(access.LibraryRead).When(feature), s.get(func(e *core.RequestEvent) (any, error) {
		set, err := s.vibeCandidates(false)
		if err != nil {
			return nil, err
		}
		saved := []M{}
		if actor := s.Actor(e); actor != nil && actor.Person != nil {
			if saved, err = s.savedVibes(actor.Person.Id); err != nil {
				return nil, err
			}
		}
		return M{"options": s.studioOptions(set), "saved": saved, "defaults": vibe.DefaultConfig()}, nil
	}))
	s.handle(r, http.MethodPost, "/api/vibe-studio/preview", access.Need(access.LibraryRead).When(feature).Explain("rate-limited"), s.post(func(e *core.RequestEvent, body M) (any, error) {
		if err := s.limited(e, limitPreview); err != nil {
			return nil, err
		}
		cfg, err := decodeConfig(body["config"])
		if err != nil {
			return nil, err
		}
		cfg, err = cfg.Normalise()
		if err != nil {
			return nil, userErr("%s", err.Error())
		}
		ok := true
		if s.Actor(e).Grants.Has(access.SearchUse) {
			ok = s.prepareSpotify(e.Request.Context(), cfg)
		}
		preview, err := s.studioPreview(cfg)
		if err == nil && !ok {
			preview["spotifyFailed"] = true
		}
		return preview, err
	}))
	s.handle(r, http.MethodPost, "/api/vibe-studio/play", access.Need(access.VibeSet).When(feature), s.post(func(e *core.RequestEvent, body M) (any, error) {
		person, err := s.Person(e, body)
		if err != nil {
			return nil, err
		}
		cfg, err := decodeConfig(body["config"])
		if err != nil {
			return nil, err
		}
		cfg, err = cfg.Normalise()
		if err != nil {
			return nil, userErr("%s", err.Error())
		}
		if s.Actor(e).Grants.Has(access.SearchUse) {
			s.prepareSpotify(e.Request.Context(), cfg)
		}
		if err := e.Request.Context().Err(); err != nil {
			return nil, err
		}
		return s.Engine.SetStudioVibe(cfg, AnyStr(body["name"]), person.Id)
	}))
	s.handle(r, http.MethodPost, "/api/vibe-studio/save", access.Need(access.VibeSet).When(feature), s.post(func(e *core.RequestEvent, body M) (any, error) {
		person, err := s.Person(e, body)
		if err != nil {
			return nil, err
		}
		cfg, err := decodeConfig(body["config"])
		if err != nil {
			return nil, err
		}
		id, err := s.saveVibe(person.Id, AnyStr(body["id"]), AnyStr(body["name"]), cfg)
		if err != nil {
			return nil, err
		}
		saved, err := s.savedVibes(person.Id)
		return M{"id": id, "saved": saved}, err
	}))
	s.handle(r, http.MethodPost, "/api/vibe-studio/delete", access.Need(access.VibeSet).When(feature), s.post(func(e *core.RequestEvent, body M) (any, error) {
		person, err := s.Person(e, body)
		if err != nil {
			return nil, err
		}
		if err := s.deleteVibe(person.Id, AnyStr(body["id"])); err != nil {
			return nil, err
		}
		saved, err := s.savedVibes(person.Id)
		return M{"saved": saved}, err
	}))
	s.handle(r, http.MethodGet, "/api/dev/vibe", access.Need(access.DiagnosticsRead), s.get(s.vibeDiagnostics))
	s.handle(r, http.MethodPost, "/api/dev/vibe/purge-tidal", access.Need(access.ProvidersManage), s.post(func(e *core.RequestEvent, body M) (any, error) {
		n, err := s.PurgeTidalProfiles()
		return M{"deleted": n}, err
	}))
}
