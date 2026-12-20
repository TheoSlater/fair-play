// Package listenbrainz resolves recordings and reads their MusicBrainz tags
// through the ListenBrainz metadata API, in batches.
package listenbrainz

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	origin = "https://api.listenbrainz.org"
	// MaxBatch is the most recordings POST /1/metadata/lookup/ accepts at once.
	MaxBatch = 50
	// maxQuery is the longest artist + recording + release text it accepts.
	maxQuery = 250
	// maxRetries bounds how often one request is repeated after HTTP 429.
	maxRetries = 3
)

var (
	// ErrCoolingDown means ListenBrainz is unavailable or rate limited for now.
	// It is never a reason to give up on a track.
	ErrCoolingDown = errors.New("ListenBrainz is temporarily unavailable")
	// ErrUnauthorized means the configured user token was refused.
	ErrUnauthorized = errors.New("ListenBrainz refused the configured token")
)

type Config struct {
	Token   string
	Contact string
	Origin  string        // Override in tests.
	Gap     time.Duration // Minimum time between requests (ListenBrainz asks for at most one a second).
	// Wait paces requests; nil sleeps. Tests against a fake service pass one
	// that returns at once, so the pacing is kept but costs no time.
	Wait func(context.Context, time.Duration) error
}

func (c Config) Enabled() bool { return c.Token != "" }

// Quota is the latest rate-limit window ListenBrainz reported.
type Quota struct {
	Limit     int       `json:"limit"`
	Remaining int       `json:"remaining"`
	ResetAt   time.Time `json:"-"`
}

// Activity contains only public request information. Authentication is never reported.
type Activity struct {
	Stage   string // pace, rate_limit, request, response
	Request string
	Until   time.Time
	Status  int
	Quota   *Quota
}

// Query is one library track to resolve.
type Query struct {
	Artist string
	Title  string
	Album  string
}

// Match is ListenBrainz's answer for one query. It is not yet validated.
type Match struct {
	RecordingMBID string   `json:"recording_mbid"`
	ReleaseMBID   string   `json:"release_mbid"`
	ArtistMBIDs   []string `json:"artist_mbids"`
	RecordingName string   `json:"recording_name"`
	ReleaseName   string   `json:"release_name"`
	ArtistCredit  string   `json:"artist_credit_name"`
	Index         int      `json:"index"`
}

// Tag is one MusicBrainz tag with its vote count.
type Tag struct {
	Name  string
	Count int
}

// Recording holds the tags ListenBrainz knows for one recording.
type Recording struct {
	Recording    []Tag
	ReleaseGroup []Tag
	// Artists maps each credited artist MBID to its tags.
	Artists     map[string][]Tag
	ReleaseName string
}

// Client belongs to the single background enrichment worker.
type Client struct {
	config     Config
	http       *http.Client
	next       time.Time
	retry      time.Time
	quotaUntil time.Time
	quota      *Quota
	now        func() time.Time
	wait       func(context.Context, time.Duration) error
}

func New(config Config) *Client {
	if config.Origin == "" {
		config.Origin = origin
	}
	if config.Gap < time.Second {
		config.Gap = time.Second
	}
	wait := waitFor
	if config.Wait != nil {
		wait = config.Wait
	}
	return &Client{config: config, now: time.Now, wait: wait, http: &http.Client{
		Timeout: 20 * time.Second,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}}
}

// CoolingUntil reports when a refused or unavailable service may be asked again.
func (c *Client) CoolingUntil() time.Time {
	if c.now().Before(c.retry) {
		return c.retry
	}
	return time.Time{}
}

// Lookup resolves up to MaxBatch tracks. The answer is positional: a nil entry
// is a track ListenBrainz could not match. Queries ListenBrainz would reject
// (missing artist or title) are answered nil without being sent.
func (c *Client) Lookup(ctx context.Context, queries []Query, report func(Activity)) ([]*Match, error) {
	if len(queries) > MaxBatch {
		return nil, fmt.Errorf("at most %d recordings can be looked up at once", MaxBatch)
	}
	type item struct {
		Artist  string `json:"artist_name"`
		Title   string `json:"recording_name"`
		Release string `json:"release_name,omitempty"`
	}
	results := make([]*Match, len(queries))
	items, positions := []item{}, []int{}
	for i, query := range queries {
		next := item{Artist: strings.TrimSpace(query.Artist), Title: strings.TrimSpace(query.Title), Release: strings.TrimSpace(query.Album)}
		if next.Artist == "" || next.Title == "" {
			continue
		}
		if len(next.Artist)+len(next.Title)+len(next.Release) > maxQuery {
			next.Release = ""
		}
		if len(next.Artist)+len(next.Title) > maxQuery {
			continue
		}
		items = append(items, next)
		positions = append(positions, i)
	}
	if len(items) == 0 {
		return results, nil
	}
	var found []Match
	label := fmt.Sprintf("POST /1/metadata/lookup/ · %d recordings", len(items))
	if err := c.send(ctx, http.MethodPost, "/1/metadata/lookup/", label, map[string]any{"recordings": items}, &found, report); err != nil {
		return nil, err
	}
	for i := range found {
		match := found[i]
		if match.Index < 0 || match.Index >= len(positions) || match.RecordingMBID == "" {
			continue
		}
		results[positions[match.Index]] = &match
	}
	return results, nil
}

// Search resolves one track with ListenBrainz's single lookup, which still
// falls back to fuzzy matching when names differ (for example a collaboration
// credited to more artists than the track lists). The bulk lookup does not.
// A nil match is a miss.
func (c *Client) Search(ctx context.Context, query Query, report func(Activity)) (*Match, error) {
	artist, title, album := strings.TrimSpace(query.Artist), strings.TrimSpace(query.Title), strings.TrimSpace(query.Album)
	if artist == "" || title == "" || len(artist)+len(title) > maxQuery {
		return nil, nil
	}
	params := url.Values{"artist_name": {artist}, "recording_name": {title}}
	if album != "" && len(artist)+len(title)+len(album) <= maxQuery {
		params.Set("release_name", album)
	}
	var found Match
	if err := c.send(ctx, http.MethodGet, "/1/metadata/lookup/?"+params.Encode(), "GET /1/metadata/lookup/", nil, &found, report); err != nil {
		return nil, err
	}
	if found.RecordingMBID == "" {
		return nil, nil
	}
	return &found, nil
}

type rawTag struct {
	Tag    string `json:"tag"`
	Count  int    `json:"count"`
	Artist string `json:"artist_mbid"`
}

// Recordings reads recording, release-group and artist tags for known recordings.
// Recordings ListenBrainz does not know are left out.
func (c *Client) Recordings(ctx context.Context, mbids []string, report func(Activity)) (map[string]Recording, error) {
	out := map[string]Recording{}
	if len(mbids) == 0 {
		return out, nil
	}
	var found map[string]struct {
		Tag struct {
			Recording    []rawTag `json:"recording"`
			ReleaseGroup []rawTag `json:"release_group"`
			Artist       []rawTag `json:"artist"`
		} `json:"tag"`
		Release struct {
			Name string `json:"name"`
		} `json:"release"`
	}
	label := fmt.Sprintf("POST /1/metadata/recording/ · %d recordings", len(mbids))
	body := map[string]any{"recording_mbids": mbids, "inc": "tag release"}
	if err := c.send(ctx, http.MethodPost, "/1/metadata/recording/", label, body, &found, report); err != nil {
		return nil, err
	}
	for mbid, data := range found {
		recording := Recording{Recording: tags(data.Tag.Recording), ReleaseGroup: tags(data.Tag.ReleaseGroup),
			Artists: map[string][]Tag{}, ReleaseName: data.Release.Name}
		for _, tag := range data.Tag.Artist {
			if tag.Artist != "" && strings.TrimSpace(tag.Tag) != "" {
				recording.Artists[tag.Artist] = append(recording.Artists[tag.Artist], Tag{Name: strings.TrimSpace(tag.Tag), Count: tag.Count})
			}
		}
		out[strings.ToLower(mbid)] = recording
	}
	return out, nil
}

func tags(raw []rawTag) []Tag {
	out := []Tag{}
	for _, tag := range raw {
		if name := strings.TrimSpace(tag.Tag); name != "" {
			out = append(out, Tag{Name: name, Count: tag.Count})
		}
	}
	return out
}

func waitFor(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// readQuota prefers X-RateLimit-Reset-In, which ListenBrainz recommends
// because it does not depend on clock agreement.
func readQuota(headers http.Header, received time.Time) *Quota {
	limit, limitErr := strconv.Atoi(headers.Get("X-RateLimit-Limit"))
	remaining, remainingErr := strconv.Atoi(headers.Get("X-RateLimit-Remaining"))
	if limitErr != nil || remainingErr != nil || limit < 1 || limit > 1_000_000 || remaining < 0 || remaining > limit {
		return nil
	}
	quota := &Quota{Limit: limit, Remaining: remaining}
	if seconds, err := strconv.ParseFloat(headers.Get("X-RateLimit-Reset-In"), 64); err == nil && seconds >= 0 && seconds <= 3600 {
		quota.ResetAt = received.Add(time.Duration(seconds * float64(time.Second)))
	} else if epoch, err := strconv.ParseInt(headers.Get("X-RateLimit-Reset"), 10, 64); err == nil {
		if at := time.Unix(epoch, 0); at.After(received) && at.Before(received.Add(time.Hour)) {
			quota.ResetAt = at
		}
	}
	return quota
}

func (c *Client) updateQuota(headers http.Header, received time.Time) {
	quota := readQuota(headers, received)
	if quota == nil {
		return
	}
	c.quota = quota
	if quota.Remaining == 0 {
		until := quota.ResetAt
		if until.IsZero() {
			until = received.Add(10 * time.Second)
		}
		c.quotaUntil = until
	}
}

func (c *Client) send(ctx context.Context, method, path, label string, body, out any, report func(Activity)) error {
	if c.now().Before(c.retry) {
		return ErrCoolingDown
	}
	var payload []byte
	if body != nil {
		var err error
		if payload, err = json.Marshal(body); err != nil {
			return errors.New("could not build ListenBrainz request")
		}
	}
	emit := func(stage string, until time.Time, status int) {
		if report != nil {
			report(Activity{Stage: stage, Request: label, Until: until, Status: status, Quota: c.quota})
		}
	}
	for attempt := 0; ; attempt++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		until, stage := c.next, "pace"
		if c.quotaUntil.After(until) {
			until, stage = c.quotaUntil, "rate_limit"
		}
		if delay := until.Sub(c.now()); delay > 0 {
			emit(stage, until, 0)
			if err := c.wait(ctx, delay); err != nil {
				return err
			}
		}
		c.next = c.now().Add(c.config.Gap)
		emit("request", time.Time{}, 0)
		status, err := c.request(ctx, method, path, payload, out)
		emit("response", time.Time{}, status)
		if status != http.StatusTooManyRequests {
			return err
		}
		// Repeat this exact request after the window resets. A 429 is not a miss.
		if attempt+1 >= maxRetries {
			c.retry = c.quotaUntil
			return ErrCoolingDown
		}
	}
}

func (c *Client) request(ctx context.Context, method, path string, payload []byte, out any) (int, error) {
	endpoint := strings.TrimRight(c.config.Origin, "/") + path
	var reader io.Reader
	if payload != nil {
		reader = bytes.NewReader(payload)
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, reader)
	if err != nil {
		return 0, errors.New("could not build ListenBrainz request")
	}
	agent := "FairPlay/1.0"
	if c.config.Contact != "" {
		agent += " ( " + c.config.Contact + " )"
	}
	req.Header.Set("User-Agent", agent)
	req.Header.Set("Authorization", "Token "+c.config.Token)
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", "application/json")
	response, err := c.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return 0, ctx.Err()
		}
		c.retry = c.now().Add(30 * time.Second)
		return 0, errors.New("could not reach ListenBrainz")
	}
	defer response.Body.Close()
	received := c.now()
	c.updateQuota(response.Header, received)
	status := response.StatusCode
	switch {
	case status == http.StatusTooManyRequests:
		until := received.Add(10 * time.Second)
		if c.quota != nil && c.quota.ResetAt.After(received) {
			until = c.quota.ResetAt
		}
		c.quotaUntil = until
		return status, ErrCoolingDown
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		c.retry = received.Add(10 * time.Minute)
		return status, ErrUnauthorized
	case status >= 500:
		c.retry = received.Add(time.Minute)
		return status, fmt.Errorf("%w (HTTP %d)", ErrCoolingDown, status)
	case status == http.StatusOK:
		if err := json.NewDecoder(io.LimitReader(response.Body, 8<<20)).Decode(out); err != nil {
			return status, errors.New("ListenBrainz returned invalid metadata")
		}
		return status, nil
	}
	return status, fmt.Errorf("ListenBrainz returned HTTP %d", status)
}
