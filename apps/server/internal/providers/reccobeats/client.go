// Package reccobeats reads audio features (tempo, key, energy, danceability,
// valence, acousticness and more) from ReccoBeats, a free API that needs no
// key. Tracks are looked up by Spotify track ID or by ISRC.
//
// ReccoBeats' terms allow personal and commercial use, publish no rate
// limits and may block an IP without notice, so requests are paced and a 429
// pauses the client for as long as Retry-After asks.
package reccobeats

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
	"sync"
	"time"
)

const (
	apiOrigin = "https://api.reccobeats.com"
	// MaxIDs is the most Spotify IDs one request accepts.
	MaxIDs = 40
	// MaxISRCs bounds ISRCs per request: one ISRC can return hundreds of
	// releases of the same recording.
	MaxISRCs = 10
	maxBody  = 8 << 20
)

// ErrCoolingDown means ReccoBeats asked us to slow down or is unavailable.
var ErrCoolingDown = errors.New("ReccoBeats is temporarily unavailable")

type Config struct {
	// Origin overrides the API in tests.
	Origin string
	// Gap is the minimum time between requests (default 1 s).
	Gap time.Duration
	// Wait paces requests; nil sleeps.
	Wait func(context.Context, time.Duration) error
}

// Features are one recording's audio features. Ratios are 0–1; Key is a
// pitch class (0 = C … 11 = B) or −1 when unknown; Mode is 1 major, 0 minor.
type Features struct {
	SpotifyID        string
	ISRC             string
	Tempo            float64
	Key              int
	Mode             int
	Energy           float64
	Danceability     float64
	Valence          float64
	Acousticness     float64
	Liveness         float64
	Instrumentalness float64
	Speechiness      float64
	Loudness         float64 // dB, usually −60 … 0
}

type Client struct {
	cfg  Config
	http *http.Client

	mu    sync.Mutex
	last  time.Time
	until time.Time
}

// New makes a client. A nil httpClient uses http.DefaultClient (traced in the app).
func New(cfg Config, httpClient *http.Client) *Client {
	if cfg.Origin == "" {
		cfg.Origin = apiOrigin
	}
	if cfg.Gap == 0 {
		cfg.Gap = time.Second
	}
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 30 * time.Second}
	}
	return &Client{cfg: cfg, http: httpClient}
}

// CoolingUntil is when the last pause ends.
func (c *Client) CoolingUntil() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.until
}

var (
	spotifyID = regexp.MustCompile(`^[0-9A-Za-z]{22}$`)
	isrcCode  = regexp.MustCompile(`^[A-Z]{2}[0-9A-Z]{3}[0-9]{7}$`)
)

// SpotifyID reads the track ID from a spotify:track: URI or open.spotify.com link.
func SpotifyID(uri string) string {
	uri = strings.TrimSpace(uri)
	if rest, ok := strings.CutPrefix(uri, "spotify:track:"); ok && spotifyID.MatchString(rest) {
		return rest
	}
	if u, err := url.Parse(uri); err == nil && strings.HasSuffix(u.Host, "spotify.com") {
		parts := strings.Split(strings.Trim(u.Path, "/"), "/")
		if len(parts) >= 2 && parts[len(parts)-2] == "track" && spotifyID.MatchString(parts[len(parts)-1]) {
			return parts[len(parts)-1]
		}
	}
	return ""
}

// ValidISRC reports whether s is a well-formed ISRC (upper case, no dashes).
func ValidISRC(s string) bool { return isrcCode.MatchString(s) }

// ByIDs reads features for up to MaxIDs Spotify track IDs. Unknown IDs are left out.
func (c *Client) ByIDs(ctx context.Context, ids []string) ([]Features, error) {
	for _, id := range ids {
		if !spotifyID.MatchString(id) {
			return nil, fmt.Errorf("%q isn't a Spotify track ID", id)
		}
	}
	return c.features(ctx, ids, MaxIDs)
}

// ByISRCs reads features for up to MaxISRCs ISRCs, every release found for
// each. Unknown ISRCs are left out.
func (c *Client) ByISRCs(ctx context.Context, isrcs []string) ([]Features, error) {
	for _, code := range isrcs {
		if !isrcCode.MatchString(code) {
			return nil, fmt.Errorf("%q isn't an ISRC", code)
		}
	}
	return c.features(ctx, isrcs, MaxISRCs)
}

type featureRow struct {
	Duration         int      `json:"durationMs"`
	Href             string   `json:"href"`
	ISRC             string   `json:"isrc"`
	Tempo            float64  `json:"tempo"`
	Key              *float64 `json:"key"`
	Mode             *float64 `json:"mode"`
	Energy           float64  `json:"energy"`
	Danceability     float64  `json:"danceability"`
	Valence          float64  `json:"valence"`
	Acousticness     float64  `json:"acousticness"`
	Liveness         float64  `json:"liveness"`
	Instrumentalness float64  `json:"instrumentalness"`
	Speechiness      float64  `json:"speechiness"`
	Loudness         float64  `json:"loudness"`
}

// Durations returns milliseconds for exact Spotify IDs. Missing metadata
// must never be mistaken for a full-length recording.
func (c *Client) Durations(ctx context.Context, ids []string) (map[string]int, error) {
	for _, id := range ids {
		if !spotifyID.MatchString(id) {
			return nil, errors.New("invalid Spotify track ID")
		}
	}
	rows, err := c.rows(ctx, "track", ids, MaxIDs)
	if err != nil {
		return nil, err
	}
	durations := map[string]int{}
	for _, r := range rows {
		if id := SpotifyID(r.Href); id != "" && r.Duration > 0 {
			durations[id] = r.Duration
		}
	}
	return durations, nil
}

func (c *Client) rows(ctx context.Context, resource string, values []string, limit int) ([]featureRow, error) {
	if len(values) == 0 {
		return nil, nil
	}
	if len(values) > limit {
		return nil, fmt.Errorf("at most %d tracks at once", limit)
	}
	if err := c.pace(ctx); err != nil {
		return nil, err
	}
	q := url.Values{"ids": {strings.Join(values, ",")}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.cfg.Origin+"/v1/"+resource+"?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	res, err := c.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("%w: %v", ErrCoolingDown, err)
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, maxBody))
	res.Body.Close()
	if err != nil {
		return nil, err
	}
	switch {
	case res.StatusCode == http.StatusNotFound:
		return nil, nil
	case res.StatusCode == http.StatusTooManyRequests || res.StatusCode >= 500:
		c.coolDown(res.Header.Get("Retry-After"))
		return nil, ErrCoolingDown
	case res.StatusCode >= 300:
		return nil, fmt.Errorf("ReccoBeats answered %d", res.StatusCode)
	}
	var doc struct {
		Content []featureRow `json:"content"`
	}
	if err := json.Unmarshal(body, &doc); err != nil {
		return nil, fmt.Errorf("ReccoBeats sent an unexpected response")
	}
	return doc.Content, nil
}

func (c *Client) features(ctx context.Context, values []string, limit int) ([]Features, error) {
	rows, err := c.rows(ctx, "audio-features", values, limit)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	out := make([]Features, 0, len(rows))
	for _, r := range rows {
		f := Features{SpotifyID: SpotifyID(r.Href), ISRC: strings.ToUpper(strings.TrimSpace(r.ISRC)), Tempo: r.Tempo, Key: -1,
			Energy: unit(r.Energy), Danceability: unit(r.Danceability), Valence: unit(r.Valence), Acousticness: unit(r.Acousticness),
			Liveness: unit(r.Liveness), Instrumentalness: unit(r.Instrumentalness), Speechiness: unit(r.Speechiness), Loudness: r.Loudness}
		if r.Key != nil && *r.Key >= 0 && *r.Key <= 11 {
			f.Key = int(*r.Key)
		}
		if r.Mode != nil && *r.Mode == 1 {
			f.Mode = 1
		}
		if f.Tempo < 0 || f.Tempo > 300 {
			f.Tempo = 0
		}
		out = append(out, f)
	}
	return out, nil
}

func unit(v float64) float64 { return min(1, max(0, v)) }

func (c *Client) coolDown(retryAfter string) {
	wait := time.Minute
	if s, err := strconv.Atoi(strings.TrimSpace(retryAfter)); err == nil && s > 0 {
		wait = time.Duration(min(s, 3600)) * time.Second
	}
	c.mu.Lock()
	c.until = time.Now().Add(wait)
	c.mu.Unlock()
}

func (c *Client) pace(ctx context.Context) error {
	c.mu.Lock()
	if time.Until(c.until) > 0 {
		c.mu.Unlock()
		return ErrCoolingDown
	}
	wait := time.Until(c.last.Add(c.cfg.Gap))
	c.last = time.Now().Add(max(0, wait))
	c.mu.Unlock()
	if wait <= 0 {
		return nil
	}
	if c.cfg.Wait != nil {
		return c.cfg.Wait(ctx, wait)
	}
	t := time.NewTimer(wait)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
