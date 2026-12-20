// Package discogs finds release styles through the official Discogs API.
package discogs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const origin = "https://api.discogs.com"

var (
	ErrCoolingDown = errors.New("Discogs is temporarily unavailable")
	artistSuffix   = regexp.MustCompile(` \([1-9][0-9]*\)$`)
	punctuation    = strings.NewReplacer("’", "'", "‘", "'", "–", "-", "—", "-")
)

type Config struct {
	Token   string
	Contact string
	Origin  string        // Override in tests.
	Gap     time.Duration // Minimum time between requests.
	// Wait paces requests; nil sleeps. Tests against a fake service pass one
	// that returns at once, so the pacing is kept but costs no time.
	Wait func(context.Context, time.Duration) error
}

func (c Config) Enabled() bool { return c.Token != "" }

type Quota struct {
	Limit     int `json:"limit"`
	Used      int `json:"used"`
	Remaining int `json:"remaining"`
}

// Activity contains only public request information. Authentication is never reported.
type Activity struct {
	Stage   string
	Request string
	Until   time.Time
	Status  int
	Quota   *Quota
}

type Match struct {
	Genres []string
	Styles []string
	URL    string
}

// Enrichment and discovery share one request slot and quota.
type Client struct {
	slot       chan struct{}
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
	wait := waitFor
	if config.Wait != nil {
		wait = config.Wait
	}
	return &Client{slot: make(chan struct{}, 1), config: config, now: time.Now, wait: wait, http: &http.Client{
		Timeout: 8 * time.Second,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}}
}

type searchResult struct {
	ID       int      `json:"id"`
	MasterID int      `json:"master_id"`
	Title    string   `json:"title"`
	Format   []string `json:"format"`
}

type artistCredit struct {
	Name      string `json:"name"`
	Variation string `json:"anv"`
	Join      string `json:"join"`
}

type release struct {
	Title   string         `json:"title"`
	Artists []artistCredit `json:"artists"`
	Genres  []string       `json:"genres"`
	Styles  []string       `json:"styles"`
	Formats []struct {
		Descriptions []string `json:"descriptions"`
	} `json:"formats"`
	Tracks []struct {
		Title    string         `json:"title"`
		Position string         `json:"position"`
		Type     string         `json:"type_"`
		Artists  []artistCredit `json:"artists"`
	} `json:"tracklist"`
}

// Lookup requires an exact artist and release match plus the requested track
// version in the tracklist. One master may cover many pressings. Separate
// masters or standalone releases with the same title are ambiguous.
func (c *Client) Lookup(ctx context.Context, artist, album, title string, report func(Activity)) (*Match, error) {
	if strings.TrimSpace(artist) == "" || strings.TrimSpace(album) == "" || strings.TrimSpace(title) == "" ||
		matchText(artist) == "various" || matchText(artist) == "various artists" {
		return nil, nil
	}
	query := url.Values{"type": {"release"}, "artist": {artist}, "release_title": {album}, "per_page": {"30"}}
	var found struct {
		Pagination struct {
			Pages int `json:"pages"`
		} `json:"pagination"`
		Results []searchResult `json:"results"`
	}
	if err := c.get(ctx, "/database/search", query, &found, report); err != nil {
		return nil, err
	}
	if found.Pagination.Pages > 1 {
		return nil, nil
	}

	var path string
	for _, item := range found.Results {
		credit, ok := strings.CutSuffix(matchText(item.Title), " - "+matchText(album))
		if !ok || artistSuffix.ReplaceAllString(credit, "") != matchText(artist) || item.ID <= 0 || unsuitable(item.Format) {
			continue
		}
		candidate := "/releases/" + strconv.Itoa(item.ID)
		if item.MasterID > 0 {
			candidate = "/masters/" + strconv.Itoa(item.MasterID)
		}
		if path != "" && candidate != path {
			return nil, nil
		}
		path = candidate
	}
	if path == "" {
		return nil, nil
	}

	var detail release
	if err := c.get(ctx, path, nil, &detail, report); err != nil {
		return nil, err
	}
	for _, format := range detail.Formats {
		if unsuitable(format.Descriptions) {
			return nil, nil
		}
	}
	if matchText(detail.Title) != matchText(album) || !matchesCredit(detail.Artists, artist) {
		return nil, nil
	}
	for _, track := range detail.Tracks {
		if track.Position != "" && (track.Type == "" || track.Type == "track") && matchText(track.Title) == matchText(title) &&
			(len(track.Artists) == 0 || matchesCredit(track.Artists, artist)) {
			publicPath := strings.Replace(strings.Replace(path, "/masters/", "/master/", 1), "/releases/", "/release/", 1)
			return &Match{Genres: detail.Genres, Styles: detail.Styles, URL: "https://www.discogs.com" + publicPath}, nil
		}
	}
	return nil, nil
}

// ArtistStyles lists the styles of an artist's own releases: credited to the
// artist alone, not compilations or mixes, one entry per master. It returns
// nil when Discogs knows no such releases, or when it numbers several artists
// with that name ("K2 (3)"), since their releases cannot be told apart here.
func (c *Client) ArtistStyles(ctx context.Context, artist string, report func(Activity)) ([][]string, error) {
	name := matchText(artist)
	if name == "" || name == "various" || name == "various artists" {
		return nil, nil
	}
	query := url.Values{"type": {"release"}, "artist": {artist}, "per_page": {"100"}}
	var found struct {
		Results []struct {
			ID       int      `json:"id"`
			MasterID int      `json:"master_id"`
			Title    string   `json:"title"`
			Format   []string `json:"format"`
			Style    []string `json:"style"`
			Genre    []string `json:"genre"`
		} `json:"results"`
	}
	if err := c.get(ctx, "/database/search", query, &found, report); err != nil {
		return nil, err
	}
	variants, seen := map[string]bool{}, map[int]bool{}
	releases := [][]string{}
	for _, item := range found.Results {
		credit, _, ok := strings.Cut(item.Title, " - ")
		credit = matchText(credit)
		if !ok || artistSuffix.ReplaceAllString(credit, "") != name {
			continue
		}
		variants[credit] = true
		if unsuitable(item.Format) {
			continue
		}
		key := -item.ID
		if item.MasterID > 0 {
			key = item.MasterID
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		labels := item.Style
		if len(labels) == 0 {
			labels = item.Genre
		}
		releases = append(releases, labels)
	}
	if len(variants) != 1 {
		return nil, nil
	}
	return releases, nil
}

func unsuitable(formats []string) bool {
	for _, format := range formats {
		switch matchText(format) {
		case "compilation", "mixed", "partially mixed", "sampler":
			return true
		}
	}
	return false
}

func matchesCredit(artists []artistCredit, artist string) bool {
	var canonical, variation strings.Builder
	for i, item := range artists {
		if i > 0 {
			join := strings.TrimSpace(artists[i-1].Join)
			if join == "" {
				return false
			}
			if join != "," {
				join = " " + join
			}
			canonical.WriteString(join + " ")
			variation.WriteString(join + " ")
		}
		name := artistSuffix.ReplaceAllString(item.Name, "")
		canonical.WriteString(name)
		if item.Variation != "" {
			name = item.Variation
		}
		variation.WriteString(name)
	}
	return matchText(artist) == matchText(canonical.String()) || matchText(artist) == matchText(variation.String())
}

func matchText(value string) string {
	return strings.ToLower(strings.Join(strings.Fields(punctuation.Replace(value)), " "))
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

func readQuota(headers http.Header) *Quota {
	limit, limitErr := strconv.Atoi(headers.Get("X-Discogs-Ratelimit"))
	used, usedErr := strconv.Atoi(headers.Get("X-Discogs-Ratelimit-Used"))
	remaining, remainingErr := strconv.Atoi(headers.Get("X-Discogs-Ratelimit-Remaining"))
	if limitErr != nil || usedErr != nil || remainingErr != nil || limit < 1 || limit > 1_000_000 || used < 0 || remaining < 0 || remaining > limit {
		return nil
	}
	return &Quota{Limit: limit, Used: used, Remaining: remaining}
}

func (c *Client) updateQuota(headers http.Header, started, received time.Time) {
	quota := readQuota(headers)
	if quota == nil {
		return
	}
	c.quota = quota
	// The headers describe a moving 60-second window with no reset timestamp.
	// Spread the available requests across that window, keeping the configured
	// minimum gap. An exhausted window gets a full minute to replenish.
	if quota.Remaining == 0 {
		c.quotaUntil = received.Add(time.Minute)
		return
	}
	gap := max(c.config.Gap, time.Minute/time.Duration(quota.Limit), time.Minute/time.Duration(quota.Remaining+1))
	c.next = started.Add(gap)
}

func quotaRetry(header string, now time.Time) time.Time {
	if seconds, err := strconv.ParseInt(header, 10, 32); err == nil && seconds >= 0 {
		return now.Add(max(time.Minute, time.Duration(seconds)*time.Second))
	}
	if until, err := http.ParseTime(header); err == nil && until.After(now.Add(time.Minute)) {
		return until
	}
	return now.Add(time.Minute)
}

func (c *Client) get(ctx context.Context, path string, query url.Values, out any, report func(Activity)) error {
	select {
	case c.slot <- struct{}{}:
		defer func() { <-c.slot }()
	case <-ctx.Done():
		return ctx.Err()
	}
	if c.now().Before(c.retry) {
		return ErrCoolingDown
	}
	resource := path
	if len(query) != 0 {
		resource += "?" + query.Encode()
	}
	emit := func(stage string, until time.Time, status int) {
		if report != nil {
			report(Activity{Stage: stage, Request: "GET " + resource, Until: until, Status: status, Quota: c.quota})
		}
	}

	for {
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
		started := c.now()
		c.next = started.Add(c.config.Gap)
		emit("request", time.Time{}, 0)
		status, err := c.request(ctx, resource, out, started)
		emit("response", time.Time{}, status)
		if status != http.StatusTooManyRequests {
			return err
		}
		// Retry this exact request after the quota wait. A 429 is not a miss
		// and must never trigger ListenBrainz fallback.
	}
}

func (c *Client) request(ctx context.Context, resource string, out any, started time.Time) (int, error) {
	endpoint := strings.TrimRight(c.config.Origin, "/") + resource
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return 0, errors.New("could not build Discogs request")
	}
	agent := "FairPlay/1.0"
	if c.config.Contact != "" {
		agent += " (" + c.config.Contact + ")"
	}
	req.Header.Set("User-Agent", agent)
	req.Header.Set("Authorization", "Discogs token="+c.config.Token)
	req.Header.Set("Accept", "application/json")
	response, err := c.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return 0, ctx.Err()
		}
		c.retry = c.now().Add(30 * time.Second)
		return 0, errors.New("could not reach Discogs")
	}
	defer response.Body.Close()
	received := c.now()
	c.updateQuota(response.Header, started, received)
	status := response.StatusCode
	switch {
	case status == http.StatusTooManyRequests:
		c.quotaUntil = quotaRetry(response.Header.Get("Retry-After"), received)
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		c.retry = received.Add(10 * time.Minute)
	case status >= 500:
		c.retry = received.Add(time.Minute)
	case status == http.StatusOK:
		if err := json.NewDecoder(io.LimitReader(response.Body, 2<<20)).Decode(out); err != nil {
			return status, errors.New("Discogs returned invalid catalogue data")
		}
		return status, nil
	}
	return status, fmt.Errorf("Discogs returned HTTP %d", status)
}
