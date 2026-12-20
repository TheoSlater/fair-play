package jukebox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/nexdynamic/fair-play/internal/providers/listenbrainz"
	"github.com/pocketbase/dbx"
)

// ListenBrainz is the fallback genre source after Discogs. Tracks Discogs
// cannot tag wait as 'brainz' and are resolved in batches: one lookup request
// finds recording MBIDs, one metadata request reads their MusicBrainz tags.
// Resolved MBIDs are saved so later passes skip the lookup.

// loneVotes is how many genres an entity may have on one vote each and still
// be believed. Past that it is one listener's opinion, not a consensus.
const loneVotes = 3

// brainzWaiting is the enrichment status of a track waiting for a ListenBrainz batch.
const brainzWaiting = "brainz"

// errSourceBusy is a genre source turning requests away for now. Waiting for
// it costs a track no attempt.
var errSourceBusy = errors.New("busy")

// sourceBackoff defers lookups until a busy source is ready again, instead of
// sleeping on the worker shared with Discogs.
type sourceBackoff struct {
	until  time.Time
	reason string
}

func (e sourceBackoff) Error() string { return e.reason }
func (e sourceBackoff) Unwrap() error { return errSourceBusy }

type tagVote struct {
	Name  string
	Count int
}

// mergeVotes merges tag lists into one, most votes first. Each name keeps its
// highest count.
func mergeVotes(lists ...[]listenbrainz.Tag) []tagVote {
	out, at := []tagVote{}, map[string]int{}
	for _, list := range lists {
		for _, tag := range list {
			name := strings.TrimSpace(tag.Name)
			if name == "" || tag.Count < 1 {
				continue
			}
			key := strings.ToLower(name)
			if i, ok := at[key]; ok {
				out[i].Count = max(out[i].Count, tag.Count)
				continue
			}
			at[key] = len(out)
			out = append(out, tagVote{Name: name, Count: tag.Count})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Count > out[j].Count })
	return out
}

// trustedGenres maps votes onto the genre vocabulary, keeping only genres
// enough listeners agree on: those near the top vote, and none at all when
// the only votes are a long list of single ones.
func (s *Server) trustedGenres(votes []tagVote) []string {
	type vote struct {
		name  string
		count int
	}
	var known []vote
	at := map[string]int{}
	top := 0
	for _, tag := range votes {
		name, ok := s.genres.lookup(tag.Name)
		if !ok {
			continue
		}
		if i, seen := at[name]; seen {
			known[i].count = max(known[i].count, tag.Count)
		} else {
			at[name] = len(known)
			known = append(known, vote{name, tag.Count})
		}
		top = max(top, tag.Count)
	}
	if top <= 1 && len(known) > loneVotes {
		return []string{}
	}
	floor := 1
	if top >= 2 {
		floor = max(2, (top+2)/3)
	}
	sort.SliceStable(known, func(i, j int) bool { return known[i].count > known[j].count })
	out := []string{}
	for _, v := range known {
		if v.count >= floor && len(out) < tagGenres {
			out = append(out, v.name)
		}
	}
	return out
}

// startListenBrainz starts the client when a token is configured. Without one,
// tracks left waiting for a batch go back through the normal lookup.
func (s *Server) startListenBrainz() {
	defer s.queueArtistStyles()
	if !s.Cfg.ListenBrainz.Enabled() {
		_, err := s.db().NewQuery(`UPDATE library_tracks SET enrichment = 'pending', enrichAfter = 0
			WHERE enrichment = 'brainz'`).Execute()
		if err != nil {
			s.App.Logger().Warn("genres", "error", "Could not release tracks waiting for ListenBrainz", "detail", err.Error())
		}
		return
	}
	s.brainz = listenbrainz.New(s.Cfg.ListenBrainz)
	if s.discogs != nil {
		// Tracks Discogs gave up on while ListenBrainz was off get one batch lookup.
		_, err := s.db().NewQuery(`UPDATE library_tracks SET enrichment = 'brainz', enrichAttempts = 0, enrichAfter = 0
			WHERE removed = 0 AND genreEdited = 0 AND enrichment = 'none' AND genres = '[]' AND tagRules = {:rules}`).
			Bind(dbx.Params{"rules": discogsTagRules}).Execute()
		if err != nil {
			s.App.Logger().Warn("genres", "error", "Could not queue Discogs misses for ListenBrainz", "detail", err.Error())
		}
	}
	s.tagging.mu.Lock()
	s.tagging.activity.ListenBrainz = &brainzActivity{Stage: "idle"}
	s.tagging.mu.Unlock()
}

// brainzStatuses are the tracks a ListenBrainz batch takes. Without Discogs,
// ListenBrainz is the first lookup for every track.
func (s *Server) brainzStatuses() []any {
	if s.discogs == nil {
		return []any{"pending", "failed", "retag", brainzWaiting}
	}
	return []any{brainzWaiting}
}

// usesListenBrainz reports whether ListenBrainz tags tracks on this installation.
// The legacy Last.fm key still wins on installations without Discogs.
func (s *Server) usesListenBrainz() bool {
	return s.brainz != nil && (s.discogs != nil || !s.Cfg.LastFM.Enabled())
}

// brainzDue reports whether a batch should run now: a full batch is waiting,
// or nothing else is.
func (s *Server) brainzDue() bool {
	if !s.usesListenBrainz() {
		return false
	}
	var counts struct {
		Ready int `db:"ready"`
		Other int `db:"other"`
	}
	err := s.db().NewQuery(`SELECT
			count(*) FILTER (WHERE enrichment IN ({:a},{:b},{:c},{:d})) AS ready,
			count(*) FILTER (WHERE enrichment IN ('pending', 'failed', 'retag', 'artist')) AS other
		FROM library_tracks WHERE removed = 0 AND enrichAfter <= {:now}`).
		Bind(statusParams(s.brainzStatuses())).Bind(dbx.Params{"now": s.Wall()}).One(&counts)
	if err != nil || counts.Ready == 0 {
		return false
	}
	return s.discogs == nil || counts.Ready >= listenbrainz.MaxBatch || counts.Other == 0
}

// statusParams fills four placeholders, repeating the last status.
func statusParams(statuses []any) dbx.Params {
	params := dbx.Params{}
	for i, key := range []string{"a", "b", "c", "d"} {
		params[key] = statuses[min(i, len(statuses)-1)]
	}
	return params
}

type brainzRow struct {
	Key        string  `db:"trackKey"`
	Track      string  `db:"track"`
	Attempts   float64 `db:"enrichAttempts"`
	Status     string  `db:"enrichment"`
	Recording  string  `db:"recordingMbid"`
	ArtistMBID string  `db:"artistMbid"`
	track      M
}

// brainzError turns a client error into a retry the worker understands.
func (s *Server) brainzError(err error) error {
	switch {
	case errors.Is(err, listenbrainz.ErrUnauthorized):
		return sourceBackoff{until: later(s.brainz.CoolingUntil(), time.Now().Add(10*time.Minute)), reason: err.Error() + "."}
	case errors.Is(err, listenbrainz.ErrCoolingDown):
		return sourceBackoff{until: later(s.brainz.CoolingUntil(), time.Now().Add(enrichBusyWait*time.Second)), reason: err.Error() + "."}
	}
	return err
}

func later(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

// enrichBatch resolves and tags up to one batch of waiting tracks.
func (s *Server) enrichBatch(ctx context.Context) (bool, error) {
	rows := []brainzRow{}
	err := s.db().NewQuery(`SELECT trackKey, track, enrichAttempts, enrichment, recordingMbid, artistMbid FROM library_tracks
		WHERE removed = 0 AND enrichment IN ({:a},{:b},{:c},{:d}) AND enrichAfter <= {:now}
		ORDER BY enrichAfter, addedAt, trackKey LIMIT {:limit}`).
		Bind(statusParams(s.brainzStatuses())).Bind(dbx.Params{"now": s.Wall(), "limit": listenbrainz.MaxBatch}).All(&rows)
	if err != nil || len(rows) == 0 {
		return false, err
	}
	batch := &brainzBatch{StartedAt: s.Wall()}
	batch.Size = len(rows)
	s.startBrainzBatch(batch)

	queries, asked := []listenbrainz.Query{}, []int{}
	for i := range rows {
		_ = json.Unmarshal([]byte(rows[i].Track), &rows[i].track)
		if rows[i].Recording != "" {
			batch.Reused++
			continue
		}
		queries = append(queries, listenbrainz.Query{Artist: Str(rows[i].track, "artist"),
			Title: Str(rows[i].track, "title"), Album: Str(rows[i].track, "album")})
		asked = append(asked, i)
	}
	if len(queries) > 0 {
		matches, err := s.brainz.Lookup(ctx, queries, s.showBrainz)
		if err != nil {
			return s.failBrainzBatch(ctx, rows, batch, err)
		}
		for n, i := range asked {
			match := matches[n]
			if match == nil {
				// The bulk lookup matches names exactly. The single lookup
				// can still find a recording credited to more artists.
				batch.Searched++
				if match, err = s.brainz.Search(ctx, queries[n], s.showBrainz); err != nil {
					return s.failBrainzBatch(ctx, rows, batch, err)
				}
			}
			switch {
			case match == nil:
				batch.Unmatched++
			case listenbrainz.Judge(queries[n], match) == listenbrainz.Rejected:
				batch.Rejected++
				if len(batch.Rejections) < 5 {
					batch.Rejections = append(batch.Rejections, brainzRejection{Title: queries[n].Title, Artist: queries[n].Artist,
						Found: strings.TrimSpace(match.ArtistCredit + " – " + match.RecordingName)})
				}
			default:
				batch.Matched++
				rows[i].Recording = strings.ToLower(match.RecordingMBID)
				if len(match.ArtistMBIDs) > 0 {
					rows[i].ArtistMBID = strings.ToLower(match.ArtistMBIDs[0])
				}
			}
		}
	}

	mbids, seen := []string{}, map[string]bool{}
	for _, row := range rows {
		if row.Recording != "" && !seen[row.Recording] {
			seen[row.Recording] = true
			mbids = append(mbids, row.Recording)
		}
	}
	recordings, err := s.brainz.Recordings(ctx, mbids, s.showBrainz)
	if err != nil {
		return s.failBrainzBatch(ctx, rows, batch, err)
	}

	rules := tagRules
	if s.discogs != nil {
		rules = brainzTagRules
	}
	changed := false
	var saveErr error
	for _, row := range rows {
		tags, genres := s.brainzGenres(row, recordings[row.Recording], batch)
		found := len(genres) > 0
		if found {
			batch.Tagged++
		}
		result, err := s.db().NewQuery(`UPDATE library_tracks SET
				enrichment = CASE WHEN {:found} OR genres <> '[]' THEN 'done'
					WHEN {:artist} AND genreEdited = 0 THEN 'artist' ELSE 'none' END,
				enrichAttempts = 0, enrichAfter = 0, enrichFailure = NULL, tagRules = {:rules},
				recordingMbid = {:mbid}, artistMbid = {:artistMbid},
				tags = CASE WHEN {:found} OR tags = '[]' OR tags = '' THEN {:tags} ELSE tags END,
				genres = CASE WHEN genreEdited = 0 AND {:found} AND (genres = '[]' OR enrichment = 'retag')
					THEN {:genres} ELSE genres END
			WHERE trackKey = {:key} AND enrichment IN ({:a},{:b},{:c},{:d})`).
			Bind(statusParams(s.brainzStatuses())).Bind(dbx.Params{"key": row.Key, "found": found, "rules": rules,
			"mbid": row.Recording, "artistMbid": row.ArtistMBID, "artist": s.discogs != nil, "tags": jsonText(tags), "genres": jsonText(genres)}).Execute()
		if err != nil {
			saveErr = err
			continue
		}
		if n, _ := result.RowsAffected(); n > 0 && (found || row.Status == "retag") {
			changed = true
		}
	}
	batch.FinishedAt = s.Wall()
	summary := batch.summary()
	switch {
	case saveErr != nil:
		s.finishBrainzBatch(batch, "error", "Could not save the lookup")
	case batch.Tagged > 0:
		s.finishBrainzBatch(batch, "tagged", summary)
	default:
		s.finishBrainzBatch(batch, "no_match", summary)
	}
	if changed {
		s.publishLibrarySoon()
	}
	return true, saveErr
}

// brainzGenres picks the most specific evidence: the recording's own tags,
// then its release group's when the album agrees, then the lead artist's.
func (s *Server) brainzGenres(row brainzRow, recording listenbrainz.Recording, batch *brainzBatch) ([]string, []string) {
	if row.Recording == "" {
		return []string{}, []string{}
	}
	collected := []string{}
	try := func(votes []tagVote) []string {
		for _, vote := range votes {
			collected = append(collected, vote.Name)
		}
		return s.trustedGenres(votes)
	}
	finish := func(genres []string) ([]string, []string) {
		if len(collected) > 30 {
			collected = collected[:30]
		}
		return collected, genres
	}
	if genres := try(mergeVotes(recording.Recording)); len(genres) > 0 {
		batch.Recording++
		return finish(genres)
	}
	album := Str(row.track, "album")
	if strings.TrimSpace(album) == "" || listenbrainz.SameAlbum(album, recording.ReleaseName) {
		if genres := try(mergeVotes(recording.ReleaseGroup)); len(genres) > 0 {
			batch.ReleaseGroup++
			return finish(genres)
		}
	}
	if row.ArtistMBID != "" {
		if genres := try(mergeVotes(recording.Artists[row.ArtistMBID])); len(genres) > 0 {
			batch.Artist++
			return finish(genres)
		}
	}
	return finish([]string{})
}

// failBrainzBatch schedules every track in a failed batch for a retry.
func (s *Server) failBrainzBatch(ctx context.Context, rows []brainzRow, batch *brainzBatch, err error) (bool, error) {
	if ctx.Err() != nil {
		s.finishBrainzBatch(batch, "cancelled", "Worker stopped")
		return false, nil
	}
	err = s.brainzError(err)
	for _, row := range rows {
		// Keep the identities already found so the retry skips their lookup.
		if row.Recording != "" {
			_, _ = s.db().Update("library_tracks", dbx.Params{"recordingMbid": row.Recording, "artistMbid": row.ArtistMBID},
				dbx.HashExp{"trackKey": row.Key}).Execute()
		}
		if dbErr := s.scheduleRetry(row.Key, row.Attempts, row.Status, err); dbErr != nil {
			s.finishBrainzBatch(batch, "error", "Could not save the retry")
			return false, dbErr
		}
	}
	batch.FinishedAt = s.Wall()
	s.finishBrainzBatch(batch, "retry", s.enrichmentError(err))
	return true, err
}

func (b *brainzBatch) summary() string {
	parts := []string{}
	for _, part := range []struct {
		count int
		label string
	}{{b.Tagged, "tagged"}, {b.Matched + b.Reused, "matched"}, {b.Rejected, "rejected"}, {b.Unmatched, "no match"}} {
		if part.count > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", part.count, part.label))
		}
	}
	if len(parts) == 0 {
		return "No usable genres found"
	}
	return strings.Join(parts, " · ")
}
