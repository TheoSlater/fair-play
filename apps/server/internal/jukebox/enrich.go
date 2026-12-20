package jukebox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/nexdynamic/fair-play/internal/providers/discogs"
	"github.com/nexdynamic/fair-play/internal/settings"
	"github.com/pocketbase/dbx"
)

// Enrichment maps catalogue styles and crowd tags onto the genre vocabulary.
// A person's edit always wins.

const (
	enrichPause    = 300 * time.Millisecond // Last.fm allows 5 requests a second
	enrichAttempts = 4
	// tagRules is the version of the rules that turn tags into genres. Raising
	// it looks up again every track tagged under older rules.
	tagRules        = 2
	discogsTagRules = 4
	// brainzTagRules marks tracks ListenBrainz has checked after Discogs.
	brainzTagRules = 5
	// enrichRetry is how long a failed lookup waits before it is tried again:
	// a source that was down or busy is usually back by then.
	enrichRetry = 24 * 60 * 60
	// enrichBusyWait is how long a track waits after its source said it was busy.
	enrichBusyWait = 60
	tagMinCount    = 10 // Last.fm tag weights run 0-100 relative to the top tag
	tagGenres      = 5
)

// LastFMConfig points at Last.fm's API (or the dev stand-in).
type LastFMConfig struct {
	APIKey string
	URL    string
}

func (c LastFMConfig) Enabled() bool { return c.APIKey != "" }

func (s *Server) wakeEnrichment() {
	select {
	case s.enrichWake <- struct{}{}:
	default:
	}
}

// runEnrichment works through pending tracks until done is closed.
func (s *Server) runEnrichment(ctx context.Context) {
	if s.discogs == nil && !s.Cfg.LastFM.Enabled() && s.brainz == nil {
		return
	}
	for {
		for {
			select {
			case <-ctx.Done():
				return
			default:
			}
			more, err := s.enrichNext(ctx)
			if err != nil && !errors.Is(err, errSourceBusy) {
				s.App.Logger().Warn("enrichment", "error", s.enrichmentError(err))
			}
			if !more {
				break
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(enrichPause):
			}
		}
		retry := time.NewTimer(s.enrichmentDelay())
		select {
		case <-ctx.Done():
			retry.Stop()
			return
		case <-s.enrichWake:
		case <-retry.C:
		}
		retry.Stop()
	}
}

// Wake at the earliest scheduled retry, with a periodic check as a fallback.
func (s *Server) enrichmentDelay() time.Duration {
	const maxWait = 10 * time.Minute
	var next float64
	err := s.db().NewQuery(`SELECT coalesce(min(enrichAfter), 0) FROM library_tracks
		WHERE removed = 0 AND enrichment IN ('pending', 'failed', 'retag', 'brainz', 'artist')`).Row(&next)
	if err != nil || next <= 0 {
		return maxWait
	}
	return min(maxWait, max(enrichPause, time.Duration((next-s.Wall())*float64(time.Second))))
}

type tagLookup func(method string, params url.Values) ([]string, error)

// errDeferred hands a track Discogs could not tag to the next ListenBrainz batch.
var errDeferred = errors.New("waiting for ListenBrainz")

// enrichNext looks up one pending track, or one ListenBrainz batch when it is
// due. It reports whether there may be more.
func (s *Server) enrichNext(ctx context.Context) (bool, error) {
	if !s.libraryPolicy(settings.LibraryAutoTag) {
		return false, nil // paused: tracks keep their place in line
	}
	if s.brainzDue() {
		return s.enrichBatch(ctx)
	}
	var row struct {
		Key      string  `db:"trackKey"`
		Track    string  `db:"track"`
		Attempts float64 `db:"enrichAttempts"`
		Status   string  `db:"enrichment"`
		Genres   string  `db:"genres"`
		Source   string  `db:"discogsUrl"`
	}
	err := s.db().NewQuery(`SELECT trackKey, track, enrichAttempts, enrichment, genres, discogsUrl FROM library_tracks
		WHERE removed = 0 AND enrichment IN ('pending', 'failed', 'retag', 'artist') AND enrichAfter <= {:now} ORDER BY enrichAfter, addedAt, trackKey LIMIT 1`).
		Bind(dbx.Params{"now": s.Wall()}).One(&row)
	if err != nil {
		return false, nil // nothing due
	}
	var track M
	_ = json.Unmarshal([]byte(row.Track), &track)
	s.startTagging(track)
	if row.Status == artistWaiting {
		return s.enrichArtist(ctx, row.Key, row.Attempts, track)
	}
	// A track with existing genres only needs a fresh Discogs match. It can
	// keep those genres if Discogs has no better answer.
	hasGenres := s.discogs != nil && row.Source == "" && len(jsonList(row.Genres)) > 0
	tags, genres, discogsURL, err := s.findGenres(ctx, track, hasGenres)
	if ctx.Err() != nil {
		s.finishTagging("cancelled", "Worker stopped")
		return false, nil
	}
	if errors.Is(err, errDeferred) || errors.Is(err, errArtistDeferred) {
		next, message := brainzWaiting, "Waiting for ListenBrainz"
		if errors.Is(err, errArtistDeferred) {
			next, message = artistWaiting, "Waiting for artist styles"
		}
		_, err = s.db().Update("library_tracks", dbx.Params{"enrichment": next, "enrichAttempts": 0,
			"enrichAfter": 0, "enrichFailure": nil}, dbx.HashExp{"trackKey": row.Key}).Execute()
		if err != nil {
			s.finishTagging("error", "Could not save the lookup")
			return false, err
		}
		s.finishTagging("deferred", message)
		return true, nil
	}
	if err != nil {
		if dbErr := s.scheduleRetry(row.Key, row.Attempts, row.Status, err); dbErr != nil {
			s.finishTagging("error", "Could not save the retry")
			return false, dbErr
		}
		s.finishTagging("retry", s.enrichmentError(err))
		return true, err
	}
	rules := tagRules
	if s.discogs != nil {
		rules = discogsTagRules
	}
	preserve := hasGenres && discogsURL == ""
	status := "done"
	if len(genres) == 0 && !preserve {
		status = "none"
	}
	// A strong Discogs match may replace previous automatic genres, including
	// after a retry. Check the manual-edit flag again when writing.
	_, err = s.db().NewQuery(`UPDATE library_tracks
		SET enrichment = {:status}, enrichAttempts = 0, enrichAfter = 0,
			tagRules = {:rules}, enrichFailure = NULL,
			tags = CASE WHEN {:preserve} THEN tags ELSE {:tags} END,
			discogsUrl = CASE WHEN genreEdited = 0 AND NOT {:preserve}
				AND (genres = '[]' OR enrichment = 'retag' OR ({:discogsUrl} <> '' AND discogsUrl = ''))
				THEN {:discogsUrl} ELSE discogsUrl END,
			genres = CASE WHEN genreEdited = 0 AND NOT {:preserve}
				AND (genres = '[]' OR enrichment = 'retag' OR ({:discogsUrl} <> '' AND discogsUrl = ''))
				THEN {:genres} ELSE genres END
		WHERE trackKey = {:key}`).Bind(dbx.Params{"key": row.Key, "tags": jsonText(tags),
		"status": status, "genres": jsonText(genres), "rules": rules, "discogsUrl": discogsURL, "preserve": preserve}).Execute()
	switch {
	case err != nil:
		s.finishTagging("error", "Could not save the lookup")
	case preserve:
		s.finishTagging("no_match", "No confident Discogs match. Kept existing genres.")
	case len(genres) == 0:
		s.finishTagging("no_match", "No usable genres found")
	default:
		s.finishTagging("tagged", strings.Join(genres, " · "))
	}
	if err == nil && (len(genres) > 0 || row.Status == "retag") {
		s.publishLibrarySoon()
	}
	return true, err
}

// scheduleRetry records a failed lookup. A busy source isn't the track's
// fault, so it costs no attempt. A track that runs out of attempts is failed,
// and tried again a day later.
func (s *Server) scheduleRetry(key string, attempts float64, status string, err error) error {
	failedAt := s.Wall()
	if status != "retag" && status != brainzWaiting && status != artistWaiting {
		status = "pending"
	}
	after := float64(enrichBusyWait)
	var backoff sourceBackoff
	switch {
	case errors.As(err, &backoff):
		after = max(after, time.Until(backoff.until).Seconds())
	case !errors.Is(err, errSourceBusy):
		attempts++
		after = 60 * attempts * attempts
	}
	if attempts >= enrichAttempts {
		attempts, status, after = 0, "failed", enrichRetry
	}
	_, dbErr := s.db().Update("library_tracks", dbx.Params{"enrichAttempts": attempts, "enrichment": status,
		"enrichAfter": failedAt + after, "enrichFailure": jsonText(M{
			"at": failedAt, "reason": s.enrichmentError(err),
		})}, dbx.HashExp{"trackKey": key}).Execute()
	return dbErr
}

// enrichmentError removes request URLs, which can contain provider credentials.
func (s *Server) enrichmentError(err error) string {
	var request *url.Error
	var network net.Error
	switch {
	case errors.As(err, &network) && network.Timeout():
		return "The genre provider did not respond in time."
	case errors.As(err, &request):
		return "Could not reach the genre provider."
	}
	message := err.Error()
	if key := s.Cfg.LastFM.APIKey; key != "" {
		message = strings.ReplaceAll(message, key, "[redacted]")
		message = strings.ReplaceAll(message, url.QueryEscape(key), "[redacted]")
	}
	characters := []rune(message)
	return string(characters[:min(len(characters), 500)])
}

// findGenres prefers a confirmed Discogs release. Tracks it cannot tag wait
// for a ListenBrainz batch, or without ListenBrainz for the artist-style fallback. The legacy Last.fm setting still applies on
// installations without Discogs configured.
func (s *Server) findGenres(ctx context.Context, track M, keepExisting bool) (tags, genres []string, discogsURL string, err error) {
	artist, title := Str(track, "artist"), Str(track, "title")
	if s.discogs != nil {
		fallback := s.brainz != nil && !keepExisting
		match, lookupErr := s.discogs.Lookup(ctx, artist, Str(track, "album"), title, s.showDiscogs)
		if ctx.Err() != nil {
			return nil, nil, "", ctx.Err()
		}
		if lookupErr != nil {
			if !fallback {
				if errors.Is(lookupErr, discogs.ErrCoolingDown) {
					return nil, nil, "", errSourceBusy
				}
				return nil, nil, "", lookupErr
			}
			if !errors.Is(lookupErr, discogs.ErrCoolingDown) {
				s.App.Logger().Warn("genres", "error", lookupErr.Error(), "fallback", "ListenBrainz")
			}
		}
		if match != nil {
			labels := match.Styles
			if len(labels) == 0 {
				labels = match.Genres
			}
			if genres := s.mapTags(labels, tagGenres); len(genres) > 0 {
				// Retain Fair Play's mapped labels and the source link, not the API payload.
				return []string{}, genres, match.URL, nil
			}
		}
		if fallback {
			return nil, nil, "", errDeferred
		}
		if !keepExisting {
			return nil, nil, "", errArtistDeferred
		}
		return []string{}, []string{}, "", nil
	}
	if s.Cfg.LastFM.Enabled() {
		tags, genres, err := s.lookupGenres(artist, title, s.lastFM)
		return tags, genres, "", err
	}
	if s.brainz != nil {
		return nil, nil, "", errDeferred
	}
	return nil, nil, "", fmt.Errorf("no genre source configured")
}

// lookupGenres asks Last.fm for the track's tags, falling back to the artist's.
func (s *Server) lookupGenres(artist, title string, lookup tagLookup) ([]string, []string, error) {
	artist = primaryArtist(artist)
	if artist == "" {
		return []string{}, []string{}, nil
	}
	tags := []string{}
	if title != "" {
		found, err := lookup("track.getTopTags", url.Values{"artist": {artist}, "track": {title}})
		if err != nil {
			return nil, nil, err
		}
		tags = found
	}
	genres := s.mapTags(tags, tagGenres)
	if len(genres) == 0 {
		found, err := lookup("artist.getTopTags", url.Values{"artist": {artist}})
		if err != nil {
			return nil, nil, err
		}
		tags = append(tags, found...)
		genres = s.mapTags(found, tagGenres)
	}
	if len(tags) > 30 {
		tags = tags[:30]
	}
	return tags, genres, nil
}

// primaryArtist is the first credited artist ("A & B", "A, B", "A feat. B" -> "A").
func primaryArtist(artist string) string {
	lower := strings.ToLower(artist)
	cut := len(artist)
	for _, sep := range []string{" feat. ", " feat ", " ft. ", " featuring ", ", ", " & ", " x ", " / "} {
		if i := strings.Index(lower, sep); i > 0 && i < cut {
			cut = i
		}
	}
	return strings.TrimSpace(artist[:cut])
}

// lastFM calls one Last.fm tag method. "Not found" is no tags, not an error.
func (s *Server) lastFM(method string, params url.Values) ([]string, error) {
	params.Set("method", method)
	params.Set("api_key", s.Cfg.LastFM.APIKey)
	params.Set("autocorrect", "1")
	params.Set("format", "json")
	base := s.Cfg.LastFM.URL
	if base == "" {
		base = "https://ws.audioscrobbler.com/2.0/"
	}
	client := &http.Client{Timeout: 10 * time.Second}
	req, err := http.NewRequest(http.MethodGet, base+"?"+params.Encode(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "FairPlay/1.0")
	s.showTagging(taggingStep{Stage: "request", Provider: "Last.fm", Request: "GET " + method})
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	s.showTagging(taggingStep{Stage: "response", Provider: "Last.fm", Request: "GET " + method, Status: resp.StatusCode})
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	var body struct {
		Error   int    `json:"error"`
		Message string `json:"message"`
		TopTags struct {
			Tag json.RawMessage `json:"tag"`
		} `json:"toptags"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		return nil, fmt.Errorf("last.fm %s: HTTP %d", method, resp.StatusCode)
	}
	if body.Error == 6 { // not found
		return []string{}, nil
	}
	if body.Error != 0 {
		return nil, fmt.Errorf("last.fm %s: %s", method, body.Message)
	}
	// One tag comes back as an object, several as an array.
	type tag struct {
		Name  string `json:"name"`
		Count int    `json:"count"`
	}
	var list []tag
	if err := json.Unmarshal(body.TopTags.Tag, &list); err != nil {
		var one tag
		if json.Unmarshal(body.TopTags.Tag, &one) == nil && one.Name != "" {
			list = []tag{one}
		}
	}
	names := []string{}
	for _, t := range list {
		if t.Count >= tagMinCount && strings.TrimSpace(t.Name) != "" {
			names = append(names, strings.TrimSpace(t.Name))
		}
	}
	return names, nil
}
