// Package tidal reads track metadata (tempo, key, tone tags, popularity,
// ISRC) from TIDAL's developer API with client credentials.
//
// TIDAL's Developer Terms allow only temporary caching of its metadata and
// restrict combining it with other services' content without TIDAL's written
// approval. This package only fetches; the jukebox decides what it may keep
// and for how long (see recording_profiles in the jukebox package).
package tidal

import (
	"context"
	"encoding/base64"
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
	apiOrigin  = "https://openapi.tidal.com/v2"
	authOrigin = "https://auth.tidal.com/v1/oauth2/token"
	// MaxBatch is the most IDs or ISRCs GET /tracks accepts at once.
	MaxBatch = 20
	// renewEarly renews the token this long before it expires.
	renewEarly = 5 * time.Minute
	maxBody    = 4 << 20
)

var (
	// ErrCoolingDown means TIDAL asked us to slow down or is unavailable.
	ErrCoolingDown = errors.New("TIDAL is temporarily unavailable")
	// ErrUnauthorized means TIDAL refused the configured client credentials.
	ErrUnauthorized = errors.New("TIDAL refused the configured client credentials")
)

type Config struct {
	ClientID     string
	ClientSecret string
	// Country is the ISO 3166-1 country whose catalogue is read (default US).
	Country string
	// Origin and AuthURL override TIDAL's endpoints in tests.
	Origin  string
	AuthURL string
	// Gap is the minimum time between requests.
	Gap time.Duration
	// Wait paces requests; nil sleeps.
	Wait func(context.Context, time.Duration) error
}

func (c Config) Enabled() bool { return c.ClientID != "" && c.ClientSecret != "" }

// Track is what Fair Play reads from a TIDAL track. Zero values are missing.
type Track struct {
	ID         string
	Title      string
	Version    string
	ISRC       string
	Artists    []string
	Duration   float64 // seconds
	Explicit   bool
	Popularity float64 // 0–1, −1 when missing
	BPM        float64
	Key        string // TIDAL's spelling: C, CSharp, Eb… ("" when UNKNOWN)
	KeyScale   string // MAJOR, MINOR, DORIAN… ("" when UNKNOWN)
	Tones      []string
	// Fields says how TIDAL sent each audio field (bpm, key, keyScale,
	// toneTags): FieldAbsent when it left the field out (TIDAL redacts
	// fields a caller may not read), FieldEmpty when it sent null, 0,
	// UNKNOWN or an empty list, FieldSet when it sent a value.
	Fields map[string]string
}

// AudioFields are the attributes the Vibe Engine needs from TIDAL.
var AudioFields = []string{"bpm", "key", "keyScale", "toneTags"}

const (
	FieldAbsent = "absent"
	FieldEmpty  = "empty"
	FieldSet    = "set"
)

// fieldStates classifies each audio field in a track's raw attributes.
func fieldStates(raw json.RawMessage) map[string]string {
	var attrs map[string]json.RawMessage
	_ = json.Unmarshal(raw, &attrs)
	out := make(map[string]string, len(AudioFields))
	for _, name := range AudioFields {
		v, ok := attrs[name]
		switch text := strings.TrimSpace(string(v)); {
		case !ok:
			out[name] = FieldAbsent
		case text == "null", text == "0", text == "0.0", text == `""`, text == `"UNKNOWN"`, text == "[]":
			out[name] = FieldEmpty
		default:
			out[name] = FieldSet
		}
	}
	return out
}

type Client struct {
	cfg  Config
	http *http.Client

	mu      sync.Mutex
	token   string
	tier    string // the token's access tier ("at" claim), e.g. THIRD_PARTY
	expires time.Time
	last    time.Time
	// Until is when the last cool-down ends.
	until time.Time
}

func New(cfg Config, client *http.Client) *Client {
	if cfg.Origin == "" {
		cfg.Origin = apiOrigin
	}
	if cfg.AuthURL == "" {
		cfg.AuthURL = authOrigin
	}
	if cfg.Country == "" {
		cfg.Country = "US"
	}
	if cfg.Gap == 0 {
		cfg.Gap = 250 * time.Millisecond
	}
	if client == nil {
		client = &http.Client{Timeout: 20 * time.Second}
	}
	return &Client{cfg: cfg, http: client}
}

// CoolingUntil is when TIDAL may be asked again after a 429 or outage.
func (c *Client) CoolingUntil() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.until
}

// Tracks reads up to MaxBatch tracks by TIDAL ID. Unknown IDs are left out.
func (c *Client) Tracks(ctx context.Context, ids []string) ([]Track, error) {
	return c.tracks(ctx, "filter[id]", ids)
}

// TracksByISRC reads up to MaxBatch tracks by ISRC, one per ISRC found.
func (c *Client) TracksByISRC(ctx context.Context, isrcs []string) ([]Track, error) {
	return c.tracks(ctx, "filter[isrc]", isrcs)
}

func (c *Client) tracks(ctx context.Context, filter string, values []string) ([]Track, error) {
	if len(values) == 0 {
		return nil, nil
	}
	if len(values) > MaxBatch {
		return nil, fmt.Errorf("at most %d tracks at once", MaxBatch)
	}
	q := url.Values{"countryCode": {c.cfg.Country}, "include": {"artists"}}
	for _, v := range values {
		q.Add(filter, v)
	}
	var doc document
	if err := c.get(ctx, "/tracks?"+q.Encode(), &doc); err != nil {
		return nil, err
	}
	return doc.tracks(), nil
}

// Search finds tracks for a free-text query (artist and title), best first.
func (c *Client) Search(ctx context.Context, query string) ([]Track, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, nil
	}
	if len(query) > 256 {
		query = query[:256]
	}
	q := url.Values{"countryCode": {c.cfg.Country}, "include": {"tracks,tracks.artists"}, "filter[query]": {query}}
	var doc document
	if err := c.get(ctx, "/searchResults?"+q.Encode(), &doc); err != nil {
		if errors.Is(err, errNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return doc.tracks(), nil
}

// Similar lists the first page of TIDAL's similar tracks for a track, as IDs.
func (c *Client) Similar(ctx context.Context, id string) ([]string, error) {
	q := url.Values{"countryCode": {c.cfg.Country}}
	var doc struct {
		Data []resource `json:"data"`
	}
	if err := c.get(ctx, "/tracks/"+url.PathEscape(id)+"/relationships/similarTracks?"+q.Encode(), &doc); err != nil {
		return nil, err
	}
	var ids []string
	for _, r := range doc.Data {
		if r.Type == "tracks" && r.ID != "" {
			ids = append(ids, r.ID)
		}
	}
	return ids, nil
}

var errNotFound = errors.New("not found")

func (c *Client) get(ctx context.Context, path string, out any) error {
	for attempt := 0; ; attempt++ {
		token, err := c.bearer(ctx, attempt > 0)
		if err != nil {
			return err
		}
		if err := c.pace(ctx); err != nil {
			return err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.cfg.Origin+path, nil)
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Accept", "application/vnd.api+json")
		res, err := c.http.Do(req)
		if err != nil {
			return fmt.Errorf("%w: %v", ErrCoolingDown, err)
		}
		body, err := io.ReadAll(io.LimitReader(res.Body, maxBody))
		res.Body.Close()
		if err != nil {
			return err
		}
		switch {
		case res.StatusCode == http.StatusUnauthorized && attempt == 0:
			continue // The token may have been revoked early; renew once.
		case res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden:
			return ErrUnauthorized
		case res.StatusCode == http.StatusNotFound:
			return errNotFound
		case res.StatusCode == http.StatusTooManyRequests || res.StatusCode >= 500:
			c.coolDown(res.Header.Get("Retry-After"))
			return ErrCoolingDown
		case res.StatusCode >= 300:
			return fmt.Errorf("TIDAL answered %d", res.StatusCode)
		}
		return json.Unmarshal(body, out)
	}
}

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
	wait := time.Until(c.last.Add(c.cfg.Gap))
	if cool := time.Until(c.until); cool > 0 {
		c.mu.Unlock()
		return ErrCoolingDown
	}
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

// bearer returns a cached access token, renewing it near expiry or when forced.
func (c *Client) bearer(ctx context.Context, force bool) (string, error) {
	c.mu.Lock()
	if !force && c.token != "" && time.Until(c.expires) > renewEarly {
		token := c.token
		c.mu.Unlock()
		return token, nil
	}
	c.mu.Unlock()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.cfg.AuthURL,
		strings.NewReader(url.Values{"grant_type": {"client_credentials"}}.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(c.cfg.ClientID+":"+c.cfg.ClientSecret)))
	res, err := c.http.Do(req)
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrCoolingDown, err)
	}
	defer res.Body.Close()
	switch {
	case res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusBadRequest || res.StatusCode == http.StatusForbidden:
		return "", ErrUnauthorized
	case res.StatusCode >= 300:
		c.coolDown(res.Header.Get("Retry-After"))
		return "", ErrCoolingDown
	}
	var body struct {
		Token   string  `json:"access_token"`
		Expires float64 `json:"expires_in"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<16)).Decode(&body); err != nil || body.Token == "" {
		return "", fmt.Errorf("TIDAL sent an unexpected token response")
	}
	c.mu.Lock()
	c.token, c.expires, c.tier = body.Token, time.Now().Add(time.Duration(body.Expires)*time.Second), accessTier(body.Token)
	c.mu.Unlock()
	return body.Token, nil
}

type resource struct {
	ID         string          `json:"id"`
	Type       string          `json:"type"`
	Attributes json.RawMessage `json:"attributes"`
	// Relationships hold linkage only: {"artists": {"data": [{"id","type"}]}}.
	Relationships map[string]struct {
		Data json.RawMessage `json:"data"`
	} `json:"relationships"`
}

type document struct {
	Data     json.RawMessage `json:"data"`
	Included []resource      `json:"included"`
}

type trackAttributes struct {
	Title      string   `json:"title"`
	Version    string   `json:"version"`
	ISRC       string   `json:"isrc"`
	Duration   string   `json:"duration"`
	Explicit   bool     `json:"explicit"`
	Popularity *float64 `json:"popularity"`
	BPM        float64  `json:"bpm"`
	Key        string   `json:"key"`
	KeyScale   string   `json:"keyScale"`
	ToneTags   []string `json:"toneTags"`
}

// tracks reads the document's tracks: the primary data when it is tracks,
// otherwise the included tracks (a search result), in the order given.
func (d document) tracks() []Track {
	var primary []resource
	if len(d.Data) > 0 && d.Data[0] == '[' {
		_ = json.Unmarshal(d.Data, &primary)
	} else if len(d.Data) > 0 {
		var one resource
		if json.Unmarshal(d.Data, &one) == nil {
			primary = []resource{one}
		}
	}
	artists := map[string]string{}
	var included []resource
	for _, r := range d.Included {
		switch r.Type {
		case "artists":
			var a struct {
				Name string `json:"name"`
			}
			_ = json.Unmarshal(r.Attributes, &a)
			artists[r.ID] = a.Name
		case "tracks":
			included = append(included, r)
		}
	}
	source := primary
	order := []string(nil)
	if len(primary) > 0 && primary[0].Type != "tracks" {
		// A search result: its tracks relationship gives the ranking.
		if rel, ok := primary[0].Relationships["tracks"]; ok {
			var links []resource
			_ = json.Unmarshal(rel.Data, &links)
			for _, l := range links {
				order = append(order, l.ID)
			}
		}
		source = included
	}
	byID := map[string]Track{}
	var out []Track
	for _, r := range source {
		if r.Type != "tracks" {
			continue
		}
		var a trackAttributes
		if json.Unmarshal(r.Attributes, &a) != nil {
			continue
		}
		t := Track{ID: r.ID, Title: a.Title, Version: a.Version, ISRC: strings.ToUpper(strings.TrimSpace(a.ISRC)),
			Duration: isoSeconds(a.Duration), Explicit: a.Explicit, Popularity: -1, BPM: a.BPM, Tones: a.ToneTags,
			Fields: fieldStates(r.Attributes)}
		if a.Popularity != nil {
			t.Popularity = *a.Popularity
		}
		if a.Key != "UNKNOWN" {
			t.Key = a.Key
		}
		if a.KeyScale != "UNKNOWN" {
			t.KeyScale = a.KeyScale
		}
		if rel, ok := r.Relationships["artists"]; ok {
			var links []resource
			_ = json.Unmarshal(rel.Data, &links)
			for _, l := range links {
				if name := artists[l.ID]; name != "" {
					t.Artists = append(t.Artists, name)
				}
			}
		}
		byID[t.ID] = t
		if order == nil {
			out = append(out, t)
		}
	}
	for _, id := range order {
		if t, ok := byID[id]; ok {
			out = append(out, t)
		}
	}
	return out
}

var isoDuration = regexp.MustCompile(`^PT(?:(\d+)H)?(?:(\d+)M)?(?:(\d+(?:\.\d+)?)S)?$`)

// isoSeconds reads an ISO 8601 duration like PT3M58S.
func isoSeconds(s string) float64 {
	m := isoDuration.FindStringSubmatch(s)
	if m == nil {
		return 0
	}
	h, _ := strconv.ParseFloat(m[1], 64)
	min, _ := strconv.ParseFloat(m[2], 64)
	sec, _ := strconv.ParseFloat(m[3], 64)
	return h*3600 + min*60 + sec
}

// IDFromURI reads the TIDAL track ID from a Volumio TIDAL URI such as
// tidal://song/77246844, or "" when it isn't one.
func IDFromURI(uri string) string {
	for _, prefix := range []string{"tidal://song/", "tidal://track/"} {
		if rest, ok := strings.CutPrefix(uri, prefix); ok {
			if _, err := strconv.ParseUint(rest, 10, 64); err == nil {
				return rest
			}
		}
	}
	return ""
}

// Tier is the access tier TIDAL granted the app's last token: THIRD_PARTY
// for ordinary developer apps. TIDAL leaves out (redacts) attributes a tier
// may not read, which is why tempo and key can be missing.
func (c *Client) Tier() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.tier
}

// accessTier reads the "at" claim from a JWT access token's payload. Only
// that claim is kept; the token itself is never logged.
func accessTier(token string) string {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return ""
	}
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(parts[1], "="))
	if err != nil {
		return ""
	}
	var claims struct {
		Tier string `json:"at"`
	}
	if json.Unmarshal(raw, &claims) != nil {
		return ""
	}
	return claims.Tier
}
