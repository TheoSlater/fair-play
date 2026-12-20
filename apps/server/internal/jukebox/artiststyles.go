package jukebox

import (
	"context"
	"errors"
	"sort"
	"strings"

	"github.com/nexdynamic/fair-play/internal/providers/discogs"
	"github.com/pocketbase/dbx"
)

// The artist-style fallback tags a track no source could match from the
// styles of its artist's own Discogs releases. Only styles most of those
// releases share are used, so one-off detours don't count.

const (
	// artistWaiting is the enrichment status of a track waiting for the
	// artist-style fallback.
	artistWaiting = "artist"
	// artistTagRules marks tracks the artist-style fallback has checked.
	artistTagRules = 6
	// artistMinReleases is how many of the artist's releases must share a style.
	artistMinReleases = 2
	artistGenres      = 3
	artistCacheSize   = 500
)

// errArtistDeferred hands a track Discogs could not match to the artist-style fallback.
var errArtistDeferred = errors.New("waiting for artist styles")

// queueArtistStyles runs after both catalogue clients start. Tracks that
// every lookup missed get one artist-style check. Without Discogs, tracks
// left waiting go back through the normal lookup.
func (s *Server) queueArtistStyles() {
	if s.discogs == nil {
		_, err := s.db().NewQuery(`UPDATE library_tracks SET enrichment = 'pending', enrichAfter = 0
			WHERE enrichment = 'artist'`).Execute()
		if err != nil {
			s.App.Logger().Warn("genres", "error", "Could not release tracks waiting for artist styles", "detail", err.Error())
		}
		return
	}
	checked := discogsTagRules
	if s.brainz != nil {
		checked = brainzTagRules
	}
	_, err := s.db().NewQuery(`UPDATE library_tracks SET enrichment = 'artist', enrichAttempts = 0, enrichAfter = 0
		WHERE removed = 0 AND genreEdited = 0 AND enrichment = 'none' AND genres = '[]' AND tagRules = {:rules}`).
		Bind(dbx.Params{"rules": checked}).Execute()
	if err != nil {
		s.App.Logger().Warn("genres", "error", "Could not queue tracks for artist styles", "detail", err.Error())
	}
}

// artistGenres returns the genres most of an artist's own releases share.
func (s *Server) artistGenres(ctx context.Context, artist string) ([]string, error) {
	key := strings.ToLower(strings.TrimSpace(artist))
	if genres, ok := s.artistCache[key]; ok {
		return genres, nil
	}
	releases, err := s.discogs.ArtistStyles(ctx, artist, s.showDiscogs)
	if err == nil && len(releases) == 0 {
		if lead := primaryArtist(artist); lead != "" && !strings.EqualFold(lead, strings.TrimSpace(artist)) {
			releases, err = s.discogs.ArtistStyles(ctx, lead, s.showDiscogs)
		}
	}
	if err != nil {
		return nil, err
	}
	counts := map[string]int{}
	for _, labels := range releases {
		for _, genre := range s.mapTags(labels, 10) {
			counts[genre]++
		}
	}
	genres := []string{}
	for genre, count := range counts {
		if count >= artistMinReleases && count*2 >= len(releases) {
			genres = append(genres, genre)
		}
	}
	sort.Slice(genres, func(i, j int) bool {
		if counts[genres[i]] != counts[genres[j]] {
			return counts[genres[i]] > counts[genres[j]]
		}
		return genres[i] < genres[j]
	})
	if len(genres) > artistGenres {
		genres = genres[:artistGenres]
	}
	if s.artistCache == nil || len(s.artistCache) >= artistCacheSize {
		s.artistCache = map[string][]string{}
	}
	s.artistCache[key] = genres
	return genres, nil
}

// enrichArtist tags one waiting track from its artist's release styles.
func (s *Server) enrichArtist(ctx context.Context, key string, attempts float64, track M) (bool, error) {
	if s.discogs == nil {
		return true, s.scheduleRetry(key, attempts, "pending", errors.New("discogs is not configured"))
	}
	genres, err := s.artistGenres(ctx, Str(track, "artist"))
	if ctx.Err() != nil {
		s.finishTagging("cancelled", "Worker stopped")
		return false, nil
	}
	if err != nil {
		if errors.Is(err, discogs.ErrCoolingDown) {
			err = errSourceBusy
		}
		if dbErr := s.scheduleRetry(key, attempts, artistWaiting, err); dbErr != nil {
			s.finishTagging("error", "Could not save the retry")
			return false, dbErr
		}
		s.finishTagging("retry", s.enrichmentError(err))
		return true, err
	}
	found := len(genres) > 0
	result, err := s.db().NewQuery(`UPDATE library_tracks SET
			enrichment = CASE WHEN {:found} OR genres <> '[]' THEN 'done' ELSE 'none' END,
			enrichAttempts = 0, enrichAfter = 0, enrichFailure = NULL, tagRules = {:rules},
			genres = CASE WHEN genreEdited = 0 AND {:found} AND genres = '[]' THEN {:genres} ELSE genres END
		WHERE trackKey = {:key} AND enrichment = 'artist'`).Bind(dbx.Params{"key": key, "found": found,
		"rules": artistTagRules, "genres": jsonText(genres)}).Execute()
	switch {
	case err != nil:
		s.finishTagging("error", "Could not save the lookup")
		return false, err
	case !found:
		s.finishTagging("no_match", "No shared artist styles")
	default:
		s.finishTagging("tagged", strings.Join(genres, " · "))
		if n, _ := result.RowsAffected(); n > 0 {
			s.publishLibrarySoon()
		}
	}
	return true, nil
}
