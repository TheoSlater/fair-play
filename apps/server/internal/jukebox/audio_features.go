package jukebox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/nexdynamic/fair-play/internal/devtrace"
	"github.com/nexdynamic/fair-play/internal/providers/reccobeats"
	"github.com/nexdynamic/fair-play/internal/vibe"
	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
)

// Audio features: tempo, key, energy, danceability, valence, acousticness
// and the rest, from ReccoBeats. They sit beside recording_profiles (TIDAL)
// rather than in it so each source keeps its own row, terms and refresh.
//
// A library track is looked up by, in order: its own Spotify ID; the ISRC
// another source recorded for it (TIDAL gives ISRCs but no audio analysis);
// or its matched Spotify version. YouTube Music tracks with neither stay
// unknown, and the engine falls back on its priors for them.

const (
	AudioFeatures = "audio_features"
	// featuresTTL is how long a reading is kept before it is checked again.
	// Audio analysis doesn't change, so this only catches corrections.
	featuresTTL = 180 * 24 * time.Hour
	// featuresMissWait is how long a recording ReccoBeats doesn't know waits.
	featuresMissWait = 14 * 24 * time.Hour
	// featuresNoIDWait is how long a track with nothing to look it up by
	// waits; an ISRC may arrive from TIDAL in the meantime.
	featuresNoIDWait = 24 * time.Hour
	featuresFailWait = time.Hour
	featuresPause    = 2 * time.Second
)

// ReccoBeatsConfig turns the ReccoBeats lookup on (default) or off.
type ReccoBeatsConfig struct {
	Enabled bool
	Origin  string
}

func reccoBeatsConfig() ReccoBeatsConfig {
	v := strings.ToLower(strings.TrimSpace(os.Getenv("RECCOBEATS_ENABLED")))
	return ReccoBeatsConfig{Enabled: v != "0" && v != "false" && v != "off", Origin: os.Getenv("RECCOBEATS_API_URL")}
}

func audioFeatureFields() []core.Field {
	return []core.Field{
		&core.TextField{Name: "trackKey", Required: true, Max: 64},
		&core.TextField{Name: "source", Max: 16},
		&core.TextField{Name: "sourceId", Max: 64},
		&core.TextField{Name: "isrc", Max: 16},
		&core.TextField{Name: "match", Max: 16}, // uri, isrc, link
		&core.NumberField{Name: "matchConfidence"},
		&core.NumberField{Name: "tempo"},
		&core.NumberField{Name: "pitchClass"}, // 0–11, −1 unknown
		&core.NumberField{Name: "mode"},       // 1 major, 0 minor
		&core.NumberField{Name: "energy"},
		&core.NumberField{Name: "danceability"},
		&core.NumberField{Name: "valence"},
		&core.NumberField{Name: "acousticness"},
		&core.NumberField{Name: "liveness"},
		&core.NumberField{Name: "instrumentalness"},
		&core.NumberField{Name: "speechiness"},
		&core.NumberField{Name: "loudness"},
		&core.TextField{Name: "status", Max: 16}, // ok, none, failed
		&core.NumberField{Name: "checkedAt"},
		&core.NumberField{Name: "expiresAt"},
	}
}

// featureRow is a stored reading.
type featureRow struct {
	Key              string  `db:"trackKey"`
	Source           string  `db:"source"`
	SourceID         string  `db:"sourceId"`
	ISRC             string  `db:"isrc"`
	Match            string  `db:"match"`
	Confidence       float64 `db:"matchConfidence"`
	Tempo            float64 `db:"tempo"`
	PitchClass       float64 `db:"pitchClass"`
	Mode             float64 `db:"mode"`
	Energy           float64 `db:"energy"`
	Danceability     float64 `db:"danceability"`
	Valence          float64 `db:"valence"`
	Acousticness     float64 `db:"acousticness"`
	Liveness         float64 `db:"liveness"`
	Instrumentalness float64 `db:"instrumentalness"`
	Speechiness      float64 `db:"speechiness"`
	Loudness         float64 `db:"loudness"`
	Status           string  `db:"status"`
	CheckedAt        float64 `db:"checkedAt"`
	ExpiresAt        float64 `db:"expiresAt"`
}

func (f featureRow) musicalKey() *vibe.Key {
	if f.PitchClass < 0 || f.PitchClass > 11 {
		return nil
	}
	k := vibe.Key{Tonic: int(f.PitchClass), Mode: vibe.Minor}
	if f.Mode == 1 {
		k.Mode = vibe.Major
	}
	return &k
}

func (f featureRow) audio() *vibe.Audio {
	return &vibe.Audio{Energy: f.Energy, Valence: f.Valence, Danceability: f.Danceability, Acousticness: f.Acousticness,
		Instrumentalness: f.Instrumentalness, Liveness: f.Liveness}
}

// audioFeatures reads the current readings, by trackKey.
func (s *Server) audioFeatures() (map[string]featureRow, error) {
	var rows []featureRow
	err := s.db().NewQuery(`SELECT trackKey, source, sourceId, isrc, match, matchConfidence, tempo, pitchClass, mode, energy,
		danceability, valence, acousticness, liveness, instrumentalness, speechiness, loudness, status, checkedAt, expiresAt
		FROM audio_features WHERE status = 'ok' AND expiresAt > {:now}`).Bind(dbx.Params{"now": s.Wall()}).All(&rows)
	out := make(map[string]featureRow, len(rows))
	for _, r := range rows {
		out[r.Key] = r
	}
	return out, err
}

func (s *Server) saveFeatures(r featureRow) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	collection, err := s.App.FindCollectionByNameOrId(AudioFeatures)
	if err != nil {
		return err
	}
	record, err := s.App.FindFirstRecordByData(collection, "trackKey", r.Key)
	if err != nil {
		record = core.NewRecord(collection)
		record.Set("trackKey", r.Key)
	}
	record.Load(map[string]any{"source": r.Source, "sourceId": r.SourceID, "isrc": r.ISRC, "match": r.Match,
		"matchConfidence": r.Confidence, "tempo": r.Tempo, "pitchClass": r.PitchClass, "mode": r.Mode, "energy": r.Energy,
		"danceability": r.Danceability, "valence": r.Valence, "acousticness": r.Acousticness, "liveness": r.Liveness,
		"instrumentalness": r.Instrumentalness, "speechiness": r.Speechiness, "loudness": r.Loudness, "status": r.Status,
		"checkedAt": r.CheckedAt, "expiresAt": r.ExpiresAt})
	return s.App.Save(record)
}

func (s *Server) startFeatures() {
	if s.Cfg.ReccoBeats.Enabled {
		s.features = reccobeats.New(reccobeats.Config{Origin: s.Cfg.ReccoBeats.Origin}, nil)
	}
}

func (s *Server) wakeFeatures() {
	select {
	case s.featureWake <- struct{}{}:
	default:
	}
}

// runFeatures keeps audio features current for the library.
func (s *Server) runFeatures(ctx context.Context) {
	if s.features == nil {
		return
	}
	ctx = devtrace.With(ctx, devtrace.Origin{From: "features", Person: "Audio features"})
	for {
		more, err := s.featureBatch(ctx)
		if err != nil && !errors.Is(err, reccobeats.ErrCoolingDown) && !errors.Is(err, context.Canceled) {
			s.App.Logger().Warn("audio features", "error", err.Error())
		}
		wait := 10 * time.Minute
		if more {
			wait = featuresPause
		}
		if cool := time.Until(s.features.CoolingUntil()); cool > wait {
			wait = cool
		}
		t := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-s.featureWake:
		case <-t.C:
		}
		t.Stop()
	}
}

type featureJob struct {
	Key   string `db:"trackKey"`
	Track string `db:"track"`
	// ISRC is what another source recorded for the track.
	ISRC string `db:"isrc"`
	// Link is the matched Spotify version's URI.
	Link string `db:"link"`
}

// featureJobs picks library tracks with no current reading, newest first.
func (s *Server) featureJobs(n int) ([]featureJob, error) {
	var jobs []featureJob
	err := s.db().NewQuery(`SELECT t.trackKey, t.track, coalesce(p.isrc, '') AS isrc, coalesce(l.uri, '') AS link
		FROM library_tracks t
		LEFT JOIN recording_profiles p ON p.trackKey = t.trackKey AND p.isrc <> ''
		LEFT JOIN track_links l ON l.trackKey = t.trackKey AND l.service IN ('spotify', 'spop') AND l.matched = 1
		LEFT JOIN audio_features f ON f.trackKey = t.trackKey
		WHERE t.removed = 0 AND (f.id IS NULL OR f.expiresAt <= {:now}
			-- A track that had nothing to look it up by is due as soon as an ISRC arrives.
			OR (f.status = 'none' AND f.match = '' AND p.isrc IS NOT NULL))
		GROUP BY t.trackKey ORDER BY t.addedAt DESC LIMIT {:n}`).Bind(dbx.Params{"now": s.Wall(), "n": n}).All(&jobs)
	return jobs, err
}

type featureLookup struct {
	job        featureJob
	id         string // Spotify ID, or ISRC when match is "isrc"
	match      string
	confidence float64
}

// featureLookups decides how each job is found. Jobs with nothing to look
// them up by come back separately.
func featureLookups(jobs []featureJob) (byID, byISRC []featureLookup, none []featureJob) {
	for _, job := range jobs {
		var track M
		_ = json.Unmarshal([]byte(job.Track), &track)
		switch {
		case ServiceKey(Str(track, "service")) == "spotify" && reccobeats.SpotifyID(Str(track, "uri")) != "":
			byID = append(byID, featureLookup{job, reccobeats.SpotifyID(Str(track, "uri")), "uri", 1})
		case reccobeats.ValidISRC(job.ISRC):
			// An ISRC names the recording itself, across every release of it.
			byISRC = append(byISRC, featureLookup{job, job.ISRC, "isrc", 0.95})
		case reccobeats.SpotifyID(job.Link) != "":
			// The linker matched it by title, artist and length: likely, not certain.
			byID = append(byID, featureLookup{job, reccobeats.SpotifyID(job.Link), "link", 0.9})
		default:
			none = append(none, job)
		}
	}
	return byID, byISRC, none
}

// featureBatch reads up to one request's worth of each kind of lookup. It
// reports whether there may be more to do.
func (s *Server) featureBatch(ctx context.Context) (bool, error) {
	jobs, err := s.featureJobs(4 * reccobeats.MaxIDs)
	if err != nil || len(jobs) == 0 {
		return false, err
	}
	byID, byISRC, none := featureLookups(jobs)
	now := s.Wall()
	for _, job := range none {
		if err := s.saveFeatures(featureRow{Key: job.Key, Status: "none", PitchClass: -1, CheckedAt: now,
			ExpiresAt: now + featuresNoIDWait.Seconds()}); err != nil {
			return false, err
		}
	}
	byID = byID[:min(len(byID), reccobeats.MaxIDs)]
	byISRC = byISRC[:min(len(byISRC), reccobeats.MaxISRCs)]
	found, asked := 0, 0
	for _, batch := range []struct {
		lookups []featureLookup
		read    func(context.Context, []string) ([]reccobeats.Features, error)
		keyOf   func(reccobeats.Features) string
	}{
		{byID, s.features.ByIDs, func(f reccobeats.Features) string { return f.SpotifyID }},
		{byISRC, s.features.ByISRCs, func(f reccobeats.Features) string { return f.ISRC }},
	} {
		if len(batch.lookups) == 0 {
			continue
		}
		values := make([]string, len(batch.lookups))
		for i, l := range batch.lookups {
			values[i] = l.id
		}
		results, err := batch.read(ctx, values)
		if err != nil {
			if errors.Is(err, reccobeats.ErrCoolingDown) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
				return false, err
			}
			for _, l := range batch.lookups {
				_ = s.saveFeatures(featureRow{Key: l.job.Key, Status: "failed", PitchClass: -1, CheckedAt: now,
					ExpiresAt: now + featuresFailWait.Seconds()})
			}
			return false, err
		}
		// The first release of each recording stands for it; an ISRC's
		// releases share one analysis to within rounding.
		first := map[string]reccobeats.Features{}
		for _, f := range results {
			if k := batch.keyOf(f); k != "" {
				if _, seen := first[k]; !seen {
					first[k] = f
				}
			}
		}
		asked += len(batch.lookups)
		for _, l := range batch.lookups {
			f, ok := first[l.id]
			row := featureRow{Key: l.job.Key, Source: "reccobeats", Match: l.match, Confidence: l.confidence, PitchClass: -1,
				CheckedAt: now}
			if !ok {
				row.Status, row.ExpiresAt = "none", now+featuresMissWait.Seconds()
				if l.match != "isrc" {
					row.SourceID = l.id
				} else {
					row.ISRC = l.id
				}
			} else {
				found++
				row.SourceID, row.ISRC, row.Status, row.ExpiresAt = f.SpotifyID, f.ISRC, "ok", now+featuresTTL.Seconds()
				row.Tempo, row.PitchClass, row.Mode = f.Tempo, float64(f.Key), float64(f.Mode)
				row.Energy, row.Danceability, row.Valence, row.Acousticness = f.Energy, f.Danceability, f.Valence, f.Acousticness
				row.Liveness, row.Instrumentalness, row.Speechiness, row.Loudness = f.Liveness, f.Instrumentalness, f.Speechiness, f.Loudness
			}
			if err := s.saveFeatures(row); err != nil {
				return false, err
			}
		}
	}
	if asked > 0 {
		devtrace.Default.Emit(devtrace.Event{Kind: devtrace.KindData, From: "features", To: "db",
			Label:  fmt.Sprintf("Read audio features for %d of %d tracks", found, asked),
			Detail: M{"asked": asked, "found": found, "byId": len(byID), "byIsrc": len(byISRC), "noId": len(none)}})
	}
	return asked > 0 || len(none) > 0, nil
}

// featureStatus is the worker at a glance, for the live system map.
func (s *Server) featureStatus() M {
	out := M{"configured": s.features != nil}
	if s.features == nil {
		return out
	}
	var due int
	_ = s.db().NewQuery(`SELECT count(*) FROM library_tracks t LEFT JOIN audio_features f ON f.trackKey = t.trackKey
		WHERE t.removed = 0 AND (f.trackKey IS NULL OR f.expiresAt <= {:now})`).Bind(dbx.Params{"now": s.Wall()}).Row(&due)
	out["due"] = due
	if until := s.features.CoolingUntil(); time.Until(until) > 0 {
		out["coolingUntil"] = float64(until.Unix())
	}
	return out
}
