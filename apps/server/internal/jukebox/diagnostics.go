package jukebox

import (
	"fmt"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
)

const diagnosticLimit = 30

type taggingDiagnostics struct {
	Total     int     `db:"total" json:"total"`
	Discogs   int     `db:"discogs" json:"discogs"`
	Source    string  `db:"-" json:"source"`
	Tagged    int     `db:"tagged" json:"tagged"`
	NoMatch   int     `db:"noMatch" json:"noMatch"`
	Ready     int     `db:"ready" json:"ready"`
	Brainz    int     `db:"brainz" json:"listenBrainzQueued"`
	Resolved  int     `db:"resolved" json:"listenBrainzResolved"`
	Artist    int     `db:"artist" json:"artistQueued"`
	ByArtist  int     `db:"byArtist" json:"artistTagged"`
	Waiting   int     `db:"waiting" json:"waiting"`
	Failed    int     `db:"failed" json:"failed"`
	NextRetry float64 `db:"nextRetry" json:"nextRetry"`
}

type diagnosticFailure struct {
	ID      string  `db:"id" json:"id"`
	Artist  string  `db:"artist" json:"artist"`
	Reason  string  `db:"reason" json:"reason"`
	Status  string  `db:"status" json:"status"`
	Kind    string  `db:"kind" json:"kind"`
	Title   string  `db:"title" json:"title"`
	At      float64 `db:"at" json:"at"`
	RetryAt float64 `db:"retryAt" json:"retryAt"`
}

// diagnostics exposes a bounded, read-only view of the shared jukebox. Raw
// logs remain behind PocketBase superuser authentication.
func (s *Server) diagnostics(_ *core.RequestEvent) (any, error) {
	now := s.Wall()
	tagging, err := s.taggingCounts()
	if err != nil {
		return nil, err
	}

	failures := []diagnosticFailure{}
	err = s.db().NewQuery(`SELECT id, kind, title, artist, at, retryAt, reason, status FROM (
		SELECT id, 'tagging' AS kind, coalesce(json_extract(track, '$.title'), '') AS title,
			coalesce(json_extract(track, '$.artist'), '') AS artist,
			coalesce(json_extract(enrichFailure, '$.at'), 0) AS at, enrichAfter AS retryAt,
			coalesce(json_extract(enrichFailure, '$.reason'), '') AS reason, enrichment AS status, coalesce(json_extract(enrichFailure, '$.at'), addedAt) AS sortAt
		FROM library_tracks WHERE removed = 0 AND (enrichment = 'failed' OR enrichAttempts > 0 OR json_extract(enrichFailure, '$.reason') <> '')
		UNION ALL
		SELECT id, 'playlist sync', title, '', syncedAt, 0, syncError, 'failed', syncedAt
		FROM library_collections WHERE mode = 'synced' AND syncError <> ''
		UNION ALL
		SELECT id, 'playback', coalesce(json_extract(track, '$.title'), ''),
			coalesce(json_extract(track, '$.artist'), ''), 0, 0, error, 'failed', created
		FROM requests WHERE played = -1 AND session = {:session}
	) ORDER BY max(sortAt, retryAt) DESC, id DESC LIMIT {:limit}`).
		Bind(dbx.Params{"session": s.QueueSession(), "limit": diagnosticLimit}).All(&failures)
	if err != nil {
		return nil, fmt.Errorf("read outstanding failures: %w", err)
	}

	events := []core.Log{}
	err = s.App.LogQuery().Select("id", "created", "level", "message").
		Where(dbx.In("message", "enrichment", "library sync", "genres", "play log", "volumio", "publish queue", "unexpected error", "provider_error_journal_unavailable")).
		OrderBy("created DESC", "id DESC").Limit(diagnosticLimit).All(&events)
	if err != nil {
		return nil, fmt.Errorf("read diagnostic events: %w", err)
	}
	recent := make([]M, 0, len(events))
	for _, event := range events {
		recent = append(recent, M{"id": event.Id, "at": event.Created.Time().Unix(), "level": event.Level, "area": event.Message})
	}
	return M{"tagging": tagging, "taggingActivity": s.taggingSnapshot(), "failures": failures, "logs": recent,
		"playbackMode": Str(s.Engine.Snapshot(), "mode"), "serverTime": now}, nil
}

// taggingCounts is where library tagging stands.
func (s *Server) taggingCounts() (taggingDiagnostics, error) {
	now := s.Wall()
	var tagging taggingDiagnostics
	err := s.db().NewQuery(`SELECT
		count(*) AS total,
		count(*) FILTER (WHERE discogsUrl <> '') AS discogs,
		count(*) FILTER (WHERE coalesce(json_array_length(genres), 0) > 0) AS tagged,
		count(*) FILTER (WHERE enrichment = 'none' AND coalesce(json_array_length(genres), 0) = 0) AS noMatch,
		count(*) FILTER (WHERE enrichment IN ('pending', 'retag', 'failed', 'brainz', 'artist') AND enrichAfter <= {:now}) AS ready,
		count(*) FILTER (WHERE enrichment IN ('pending', 'retag', 'failed', 'brainz', 'artist') AND enrichAfter > {:now}) AS waiting,
		count(*) FILTER (WHERE enrichment = 'brainz') AS brainz,
		count(*) FILTER (WHERE recordingMbid <> '') AS resolved,
		count(*) FILTER (WHERE enrichment = 'artist') AS artist,
		count(*) FILTER (WHERE tagRules = {:artistRules} AND genres <> '[]' AND genreEdited = 0) AS byArtist,
		count(*) FILTER (WHERE enrichment = 'failed') AS failed,
		coalesce(min(enrichAfter) FILTER (WHERE enrichment IN ('pending', 'retag', 'failed', 'brainz', 'artist') AND enrichAfter > {:now}), 0) AS nextRetry
		FROM library_tracks WHERE removed = 0`).Bind(dbx.Params{"now": now, "artistRules": artistTagRules}).One(&tagging)
	if err != nil {
		return tagging, fmt.Errorf("read tagging status: %w", err)
	}
	switch {
	case s.discogs != nil && s.brainz != nil:
		tagging.Source = "Discogs → ListenBrainz"
	case s.discogs != nil:
		tagging.Source = "Discogs"
	case s.Cfg.LastFM.Enabled():
		tagging.Source = "Last.fm"
	case s.brainz != nil:
		tagging.Source = "ListenBrainz"
	}
	return tagging, nil
}
