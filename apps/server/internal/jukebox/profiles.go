package jukebox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/nexdynamic/fair-play/internal/devtrace"
	"math"
	"strings"
	"sync"
	"time"

	"github.com/nexdynamic/fair-play/internal/providers/tidal"
	"github.com/nexdynamic/fair-play/internal/vibe"
	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
)

// Musical profiles: tempo, key, tone tags and popularity for library
// recordings, kept apart from genres (enrich.go) so each source can be
// refreshed on its own terms.
//
// A library track (its trackKey) is the canonical recording: its matched
// versions on other sources (track_links) share one profile. A profile row
// records where its readings came from (source, sourceId), how the recording
// was matched (match, matchConfidence) and its ISRC, so equivalent recordings
// can be recognised without assuming that similar titles are the same.
//
// TIDAL is the only profile source today. Its Developer Terms allow only
// temporary caching, so every TIDAL row expires (expiresAt) and is refreshed
// or deleted; and its scope setting decides which recordings it may describe:
//   - "tidal" (default): library tracks added from TIDAL;
//   - "linked": also tracks with a matched TIDAL version;
//   - "all": any track, found by ISRC or a validated search. Combining TIDAL
//     data with other services needs TIDAL's written approval.

const (
	RecordingProfiles = "recording_profiles"
	// profileTTL is how long a TIDAL reading is kept before it is read again.
	profileTTL = 30 * 24 * time.Hour
	// profileMissWait is how long a recording TIDAL has no data for waits.
	profileMissWait = 14 * 24 * time.Hour
	// profileFailWait is how long a failed batch waits.
	profileFailWait = time.Hour
	// profilePause spaces batches so enrichment never competes with playback.
	profilePause = 2 * time.Second
	// searchConfidence is the least confidence a search match needs.
	searchConfidence = 0.8
)

// TidalConfig is the TIDAL client plus what the jukebox may do with it.
type TidalConfig struct {
	tidal.Config
	// Scope is "tidal", "linked" or "all" (see above).
	Scope string
}

func ensureProfileCollections(app core.App) error {
	specs := []struct {
		name    string
		fields  []core.Field
		indexes [][3]string
	}{
		{RecordingProfiles, []core.Field{
			&core.TextField{Name: "trackKey", Required: true, Max: 64},
			&core.TextField{Name: "source", Max: 16},
			&core.TextField{Name: "sourceId", Max: 64},
			&core.TextField{Name: "isrc", Max: 16},
			&core.TextField{Name: "match", Max: 16}, // uri, link, isrc, search
			&core.NumberField{Name: "matchConfidence"},
			&core.NumberField{Name: "bpm"},
			&core.TextField{Name: "musicalKey", Max: 16},
			&core.TextField{Name: "keyScale", Max: 24},
			&core.JSONField{Name: "tones", MaxSize: 4 << 10},
			&core.NumberField{Name: "popularity"},    // −1 unknown
			&core.TextField{Name: "status", Max: 16}, // ok, none, failed
			&core.NumberField{Name: "checkedAt"},
			&core.NumberField{Name: "expiresAt"},
		}, [][3]string{{"idx_recording_profiles_track", "trackKey", "1"}, {"idx_recording_profiles_isrc", "isrc", ""},
			{"idx_recording_profiles_expires", "expiresAt", ""}}},
		{AudioFeatures, audioFeatureFields(), [][3]string{{"idx_audio_features_track", "trackKey", "1"},
			{"idx_audio_features_expires", "expiresAt", ""}}},
		{SavedVibes, []core.Field{
			&core.TextField{Name: "person", Required: true, Max: 24},
			&core.TextField{Name: "name", Required: true, Max: 60},
			&core.JSONField{Name: "config", Required: true, MaxSize: 16 << 10},
			&core.NumberField{Name: "createdAt"},
			&core.NumberField{Name: "updatedAt"},
		}, [][3]string{{"idx_saved_vibes_person", "person", ""}}},
	}
	for _, spec := range specs {
		if existing, err := app.FindCollectionByNameOrId(spec.name); err == nil {
			added := false
			for _, field := range spec.fields {
				if existing.Fields.GetByName(field.GetName()) == nil {
					existing.Fields.Add(field)
					added = true
				}
			}
			if added {
				if err := app.Save(existing); err != nil {
					return fmt.Errorf("%s fields: %w", spec.name, err)
				}
			}
			continue
		}
		collection := core.NewBaseCollection(spec.name)
		collection.Fields.Add(spec.fields...)
		for _, index := range spec.indexes {
			collection.AddIndex(index[0], index[2] == "1", index[1], "")
		}
		if err := app.Save(collection); err != nil {
			return fmt.Errorf("%s collection: %w", spec.name, err)
		}
	}
	return nil
}

// profileRow is a stored profile.
type profileRow struct {
	Key        string  `db:"trackKey"`
	Source     string  `db:"source"`
	SourceID   string  `db:"sourceId"`
	ISRC       string  `db:"isrc"`
	Match      string  `db:"match"`
	Confidence float64 `db:"matchConfidence"`
	BPM        float64 `db:"bpm"`
	MusicalKey string  `db:"musicalKey"`
	KeyScale   string  `db:"keyScale"`
	Tones      string  `db:"tones"`
	Popularity float64 `db:"popularity"`
	Status     string  `db:"status"`
	CheckedAt  float64 `db:"checkedAt"`
	ExpiresAt  float64 `db:"expiresAt"`
}

// musicalKey is the row's key, if TIDAL gave a usable one.
func (p profileRow) musicalKey() *vibe.Key {
	if p.MusicalKey == "" {
		return nil
	}
	k, ok := vibe.ParseKey(p.MusicalKey, p.KeyScale)
	if !ok {
		return nil
	}
	return &k
}

// profiles reads the current (unexpired) profiles, by trackKey.
func (s *Server) profiles() (map[string]profileRow, error) {
	var rows []profileRow
	err := s.db().NewQuery(`SELECT trackKey, source, sourceId, isrc, match, matchConfidence, bpm, musicalKey, keyScale,
		tones, popularity, status, checkedAt, expiresAt FROM recording_profiles WHERE status = 'ok' AND expiresAt > {:now}`).
		Bind(dbx.Params{"now": s.Wall()}).All(&rows)
	out := make(map[string]profileRow, len(rows))
	for _, r := range rows {
		out[r.Key] = r
	}
	return out, err
}

func (s *Server) wakeProfiles() {
	select {
	case s.profileWake <- struct{}{}:
	default:
	}
}

// runProfiles reads profiles for library tracks in batches until ctx ends,
// and deletes readings past their expiry whether or not TIDAL is configured.
func (s *Server) runProfiles(ctx context.Context) {
	ctx = devtrace.With(ctx, devtrace.Origin{From: "profiles", Person: "Profiles"})
	for {
		if err := s.purgeExpiredProfiles(); err != nil {
			s.App.Logger().Warn("profiles purge", "error", err.Error())
		}
		more := false
		if s.tidal != nil {
			var err error
			more, err = s.profileBatch(ctx)
			if err != nil && !errors.Is(err, tidal.ErrCoolingDown) && !errors.Is(err, context.Canceled) {
				s.App.Logger().Warn("profiles", "error", err.Error())
			}
		}
		wait := 10 * time.Minute
		if more {
			wait = profilePause
		}
		if s.tidal != nil {
			if cool := time.Until(s.tidal.CoolingUntil()); cool > wait {
				wait = cool
			}
		}
		t := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-s.profileWake:
		case <-t.C:
		}
		t.Stop()
	}
}

func (s *Server) purgeExpiredProfiles() error {
	_, err := s.db().NewQuery(`DELETE FROM recording_profiles WHERE source = 'tidal' AND expiresAt <= {:now}`).
		Bind(dbx.Params{"now": s.Wall()}).Execute()
	return err
}

// PurgeTidalProfiles deletes every stored TIDAL reading.
func (s *Server) PurgeTidalProfiles() (int64, error) {
	res, err := s.db().NewQuery(`DELETE FROM recording_profiles WHERE source = 'tidal'`).Execute()
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return n, nil
}

type profileJob struct {
	Key   string `db:"trackKey"`
	Track string `db:"track"`
	// Links is the matched TIDAL version's track JSON, when there is one.
	Link string `db:"link"`
}

// profileJobs picks library tracks with no current profile that are due,
// newest first so what the room just added is described soonest.
func (s *Server) profileJobs(n int) ([]profileJob, error) {
	var jobs []profileJob
	err := s.db().NewQuery(`SELECT t.trackKey, t.track, coalesce(l.track, '') AS link FROM library_tracks t
		LEFT JOIN track_links l ON l.trackKey = t.trackKey AND l.service = 'tidal' AND l.matched = 1
		LEFT JOIN recording_profiles p ON p.trackKey = t.trackKey
		WHERE t.removed = 0 AND (p.id IS NULL OR p.expiresAt <= {:now})
		ORDER BY t.addedAt DESC LIMIT {:n}`).Bind(dbx.Params{"now": s.Wall(), "n": n * 4}).All(&jobs)
	return jobs, err
}

// profileTarget is how a library track is found on TIDAL.
type profileTarget struct {
	job        profileJob
	track      M
	id         string
	match      string
	confidence float64
}

// profileBatch reads one batch of up to tidal.MaxBatch tracks. It reports
// whether there may be more to do.
func (s *Server) profileBatch(ctx context.Context) (bool, error) {
	jobs, err := s.profileJobs(tidal.MaxBatch)
	if err != nil || len(jobs) == 0 {
		return false, err
	}
	scope := s.Cfg.Tidal.Scope
	var targets []profileTarget
	var skipped []profileJob
	for _, job := range jobs {
		var track M
		if err := json.Unmarshal([]byte(job.Track), &track); err != nil {
			continue
		}
		t := profileTarget{job: job, track: track}
		switch {
		case ServiceKey(Str(track, "service")) == "tidal" && tidal.IDFromURI(Str(track, "uri")) != "":
			t.id, t.match, t.confidence = tidal.IDFromURI(Str(track, "uri")), "uri", 1
		case scope != "tidal" && job.Link != "":
			var link M
			if json.Unmarshal([]byte(job.Link), &link) == nil && tidal.IDFromURI(Str(link, "uri")) != "" {
				// The linker matched it by title, artist and length: likely, not certain.
				t.id, t.match, t.confidence = tidal.IDFromURI(Str(link, "uri")), "link", 0.9
			}
		}
		if t.id == "" && scope == "all" {
			found, confidence, err := s.searchTidal(ctx, track)
			if err != nil {
				return false, err
			}
			if found != "" {
				t.id, t.match, t.confidence = found, "search", confidence
			}
		}
		if t.id == "" {
			skipped = append(skipped, job)
		} else {
			targets = append(targets, t)
		}
		if len(targets) == tidal.MaxBatch {
			break
		}
	}
	now := s.Wall()
	// Tracks TIDAL may not describe under the scope wait before being looked at again.
	for _, job := range skipped {
		if err := s.saveProfile(profileRow{Key: job.Key, Status: "none", Popularity: -1, CheckedAt: now,
			ExpiresAt: now + profileMissWait.Seconds()}); err != nil {
			return false, err
		}
	}
	if len(targets) == 0 {
		return len(jobs) > len(skipped), nil
	}
	ids := make([]string, len(targets))
	for i, t := range targets {
		ids[i] = t.id
	}
	tracks, err := s.tidal.Tracks(ctx, ids)
	if err != nil {
		if errors.Is(err, tidal.ErrCoolingDown) || errors.Is(err, context.Canceled) {
			return false, err
		}
		for _, t := range targets {
			_ = s.saveProfile(profileRow{Key: t.job.Key, Status: "failed", Popularity: -1, CheckedAt: now,
				ExpiresAt: now + profileFailWait.Seconds()})
		}
		return false, err
	}
	byID := map[string]tidal.Track{}
	tempo, keyed := 0, 0
	for _, tr := range tracks {
		byID[tr.ID] = tr
		if tr.BPM > 0 {
			tempo++
		}
		if tr.Key != "" && tr.Key != "UNKNOWN" {
			keyed++
		}
	}
	noteTidalFields(tracks)
	if s.features != nil {
		defer s.wakeFeatures() // New ISRCs let audio features find these tracks.
	}
	devtrace.Default.Emit(devtrace.Event{Kind: devtrace.KindData, From: "profiles", To: "db",
		Label:  fmt.Sprintf("Profiled %d of %d tracks (%d with tempo, %d with key)", len(tracks), len(targets), tempo, keyed),
		Detail: M{"asked": len(targets), "found": len(tracks), "tempo": tempo, "key": keyed, "skipped": len(skipped)}})
	for _, t := range targets {
		tr, ok := byID[t.id]
		if !ok {
			if err := s.saveProfile(profileRow{Key: t.job.Key, Source: "tidal", SourceID: t.id, Status: "none", Popularity: -1,
				CheckedAt: now, ExpiresAt: now + profileMissWait.Seconds()}); err != nil {
				return false, err
			}
			continue
		}
		if err := s.saveProfile(profileFromTidal(t, tr, now)); err != nil {
			return false, err
		}
	}
	return true, nil
}

// profileFromTidal maps a TIDAL track onto a profile, keeping only readings
// that are believable: no tempo outside 40–250 BPM, no key TIDAL marks unknown.
func profileFromTidal(t profileTarget, tr tidal.Track, now float64) profileRow {
	row := profileRow{Key: t.job.Key, Source: "tidal", SourceID: tr.ID, ISRC: tr.ISRC, Match: t.match,
		Confidence: t.confidence, BPM: vibe.NormaliseTempo(tr.BPM), Popularity: -1, Status: "ok",
		CheckedAt: now, ExpiresAt: now + profileTTL.Seconds()}
	if tr.Popularity >= 0 && tr.Popularity <= 1 {
		row.Popularity = tr.Popularity
	}
	if _, ok := vibe.ParseKey(tr.Key, tr.KeyScale); ok {
		row.MusicalKey, row.KeyScale = tr.Key, tr.KeyScale
	}
	tones := []string{}
	for _, tone := range tr.Tones {
		if tone = strings.TrimSpace(tone); tone != "" && len(tones) < 12 {
			tones = append(tones, tone)
		}
	}
	row.Tones = jsonText(tones)
	return row
}

// saveProfile writes a profile row, replacing the track's previous one.
func (s *Server) saveProfile(p profileRow) error {
	if p.Tones == "" {
		p.Tones = "[]"
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	collection, err := s.App.FindCollectionByNameOrId(RecordingProfiles)
	if err != nil {
		return err
	}
	record, err := s.App.FindFirstRecordByData(collection, "trackKey", p.Key)
	if err != nil {
		record = core.NewRecord(collection)
		record.Set("trackKey", p.Key)
	}
	record.Load(map[string]any{"source": p.Source, "sourceId": p.SourceID, "isrc": p.ISRC, "match": p.Match,
		"matchConfidence": p.Confidence, "bpm": p.BPM, "musicalKey": p.MusicalKey, "keyScale": p.KeyScale,
		"tones": p.Tones, "popularity": p.Popularity, "status": p.Status, "checkedAt": p.CheckedAt, "expiresAt": p.ExpiresAt})
	return s.App.Save(record)
}

// searchTidal finds a library track on TIDAL by artist and title, accepting
// only a result that agrees on title, first artist, version and length.
func (s *Server) searchTidal(ctx context.Context, track M) (string, float64, error) {
	results, err := s.tidal.Search(ctx, firstArtist(Str(track, "artist"))+" "+coreTitle(Str(track, "title")))
	if err != nil {
		return "", 0, err
	}
	best, bestScore := "", 0.0
	for _, r := range results[:min(len(results), 10)] {
		if score := matchConfidence(track, r); score > bestScore {
			best, bestScore = r.ID, score
		}
	}
	if bestScore < searchConfidence {
		return "", 0, nil
	}
	return best, bestScore, nil
}

// versionWords mark a different recording of the same song.
var versionWords = []string{"remix", "live", "edit", "remaster", "acoustic", "instrumental", "demo", "extended", "mix", "version", "dub", "rework"}

// matchConfidence says how sure Fair Play is that a TIDAL track is the same
// recording as a library track: 0 when the title, artist, version or length
// disagree; up to 1 when everything agrees.
func matchConfidence(track M, r tidal.Track) float64 {
	if norm(coreTitle(Str(track, "title"))) != norm(coreTitle(r.Title)) {
		return 0
	}
	artist := norm(firstArtist(Str(track, "artist")))
	found := false
	for _, a := range r.Artists {
		if norm(a) == artist {
			found = true
			break
		}
	}
	if !found {
		return 0
	}
	ours := strings.ToLower(Str(track, "title"))
	theirs := strings.ToLower(r.Title + " " + r.Version)
	for _, w := range versionWords {
		if strings.Contains(ours, w) != strings.Contains(theirs, w) {
			return 0
		}
	}
	confidence := 0.85
	if d := Num(track, "duration"); d > 0 && r.Duration > 0 {
		gap := math.Abs(d - r.Duration)
		switch {
		case gap > math.Max(6, d*0.04):
			return 0
		case gap <= 2:
			confidence = 0.95
		}
	}
	return confidence
}

// tidalScope reads TIDAL_ENRICH_SCOPE, defaulting to the narrowest scope.
func tidalScope(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "linked":
		return "linked"
	case "all":
		return "all"
	}
	return "tidal"
}

func (s *Server) startTidal() {
	if !s.Cfg.Tidal.Enabled() {
		return
	}
	s.tidal = tidal.New(s.Cfg.Tidal.Config, nil)
}

// profileStatus is the profile worker at a glance, for the live system map.
func (s *Server) profileStatus() M {
	out := M{"configured": s.tidal != nil}
	if s.tidal == nil {
		return out
	}
	var due int
	_ = s.db().NewQuery(`SELECT count(*) FROM library_tracks t LEFT JOIN recording_profiles p ON p.trackKey = t.trackKey
		WHERE t.removed = 0 AND (p.trackKey IS NULL OR p.expiresAt <= {:now})`).Bind(dbx.Params{"now": s.Wall()}).Row(&due)
	out["due"] = due
	if until := s.tidal.CoolingUntil(); time.Until(until) > 0 {
		out["coolingUntil"] = float64(until.Unix())
	}
	return out
}

// lastTidalFields counts, per audio field, how TIDAL sent it in the last
// batch (absent, empty or set), so diagnostics can tell redaction from
// tracks TIDAL has not analysed.
var lastTidalFields struct {
	sync.Mutex
	counts map[string]map[string]int
	tracks int
}

func noteTidalFields(tracks []tidal.Track) {
	counts := map[string]map[string]int{}
	for _, name := range tidal.AudioFields {
		counts[name] = map[string]int{}
	}
	for _, t := range tracks {
		for name, state := range t.Fields {
			if counts[name] != nil {
				counts[name][state]++
			}
		}
	}
	lastTidalFields.Lock()
	lastTidalFields.counts, lastTidalFields.tracks = counts, len(tracks)
	lastTidalFields.Unlock()
}
