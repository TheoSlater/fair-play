package jukebox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/nexdynamic/fair-play/internal/devtrace"
	"io"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
)

// After Volumio fails to answer, fail fast for a moment instead of making every
// poll wait out a full timeout (which also ties up browser connections).
const volumioCooldown = 3 * time.Second

// errNoPlayer answers player calls before an administrator has set the
// Volumio address (a fresh install connects to nothing by default).
var errNoPlayer = volumioErr("No player is set up.", "", "player.volumioUrl is empty")

// FetchVolumio calls Volumio's REST API (getState goes to the live transport when there is one).

func (s *Server) FetchVolumio(path string, params url.Values, ttl time.Duration) (M, error) {
	if path == "getState" && s.Live != nil {
		var state M
		var err error
		if ttl == 0 {
			state, err = s.Live.Fresh()
		} else {
			state, err = s.Live.Snapshot()
		}
		if err != nil {
			return nil, volumioErr(err.Error(), "", "")
		}
		return state, nil
	}
	if s.Cfg.Volumio == "" {
		return nil, errNoPlayer
	}
	target := s.Cfg.Volumio + "/api/v1/" + path
	if len(params) > 0 {
		target += "?" + pyEncode(params)
	}
	s.mu.RLock()
	hit, ok := s.cache[target]
	down := time.Now().Before(s.volumioOff)
	s.mu.RUnlock()
	if ok && time.Since(hit.at) < ttl {
		return hit.data, nil
	}
	if down {
		return nil, volumioErr("Volumio isn’t answering.", "", "still in cooldown after a failed request")
	}
	timeout := 25 * time.Second
	if path == "getState" {
		timeout = 6 * time.Second
	} else if strings.HasPrefix(path, "commands") {
		timeout = 10 * time.Second
	}
	client := &http.Client{Timeout: timeout}
	resp, err := client.Get(target)
	if err != nil {
		s.mu.Lock()
		s.volumioOff = time.Now().Add(volumioCooldown)
		s.mu.Unlock()
		return nil, volumioErr("Volumio isn’t answering.", "", err.Error())
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil, volumioErr("Volumio answered with an error.", "volumio_error", fmt.Sprintf("HTTP %d for %s", resp.StatusCode, path))
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8_000_000))
	if err != nil {
		s.mu.Lock()
		s.volumioOff = time.Now().Add(volumioCooldown)
		s.mu.Unlock()
		return nil, volumioErr("Volumio isn’t answering.", "", err.Error())
	}
	var data M
	if err := json.Unmarshal(raw, &data); err != nil {
		return nil, volumioErr("Volumio isn’t answering.", "", "bad JSON: "+err.Error())
	}
	s.mu.Lock()
	s.volumioOff = time.Time{}
	if len(s.cache) > 60 {
		s.cache = map[string]cached{}
	}
	s.cache[target] = cached{at: time.Now(), data: data}
	s.mu.Unlock()
	return data, nil
}

// pyEncode is urlencode(): keys in insertion order are not kept by url.Values,
// so keys are sorted; values are quote_plus'd like Python.
func pyEncode(params url.Values) string { return params.Encode() }

// ForgetPlayerState drops the cached getState so the next poll reflects a command at once.
func (s *Server) ForgetPlayerState() {
	s.mu.Lock()
	delete(s.cache, s.Cfg.Volumio+"/api/v1/getState")
	s.mu.Unlock()
}

// VolumioCommand sends a playback command through the live transport (or REST without one).
func (s *Server) VolumioCommand(command string, params M) (M, error) {
	if s.Cfg.ReadOnly {
		return nil, playerErr("Playback is disabled in this read-only instance.", 0, "")
	}
	if s.Live != nil {
		result, err := s.Live.Command(command, params)
		if err != nil {
			if errors.Is(err, ErrTransport) {
				return nil, volumioErr(err.Error(), "", "")
			}
			return nil, err
		}
		return result, nil
	}
	values := url.Values{"cmd": {command}}
	for k, v := range params {
		values.Set(k, AnyStr(v))
		if b, ok := v.(bool); ok && !b {
			values.Set(k, "False")
		}
	}
	return s.FetchVolumio("commands/", values, 0)
}

var collectionPatterns = []struct {
	re    *regexp.Regexp
	label string
}{
	{regexp.MustCompile(`(?:/|:)(?:albums?|album@)`), "Album"},
	{regexp.MustCompile(`(?:/|:)(?:playlists?|playlist@)`), "Playlist"},
	{regexp.MustCompile(`(?:/|:)(?:artists?|users?|artist@|user@)`), "Artist"},
}

func collectionKind(item, group M) string {
	uri := strings.ToLower(AnyStr(item["uri"]))
	hint := strings.ToLower(AnyStr(group["kind"]) + " " + AnyStr(group["title"]))
	subtitle := strings.ToLower(Clean(item["artist"], 300))
	for _, p := range collectionPatterns {
		if p.re.MatchString(uri) || strings.HasPrefix(subtitle, strings.ToLower(p.label)+" •") {
			return p.label
		}
	}
	for _, w := range []struct{ word, label string }{{"album", "Album"}, {"playlist", "Playlist"}, {"artist", "Artist"}, {"user", "Artist"}} {
		if strings.Contains(hint, w.word) {
			return w.label
		}
	}
	return "Collection"
}

// TrackEntry is one Volumio list item as a Fair Play result, or nil when it
// can't be offered. A result from a source that is switched off is marked
// unavailable: it can be browsed, liked and added to the library, not played.
func (s *Server) TrackEntry(item M) M {
	uri, _ := item["uri"].(string)
	service, _ := item["service"].(string)
	if uri == "" || !s.ServiceSearchable(service) {
		return nil
	}
	duration := math.Max(0, math.Trunc(ToFloat(item["duration"])))
	title := item["title"]
	if !Truthy(title) {
		title = item["name"]
	}
	entry := M{"uri": uri, "service": service, "source": Services[service], "title": Clean(title, 300),
		"artist": Clean(item["artist"], 300), "album": Clean(item["album"], 300), "duration": duration}
	source := s.ArtSource(item["albumart"])
	if source != "" {
		entry["albumart"] = source
	}
	entry["art"] = ArtURL(source)
	if genres := trackGenres(item["genre"], item["genres"]); len(genres) > 0 {
		entry["genres"] = genres
	}
	if item["explicit"] == true {
		entry["explicit"] = true
	}
	if !s.ServiceEnabled(service) {
		entry["unavailable"] = true
	}
	return entry
}

// Normalise turns a Volumio browse/search answer into tracks and folders.
func (s *Server) Normalise(data M) M {
	tracks, folders := []any{}, []any{}
	seen := map[string]bool{}
	for _, g := range List(Obj(data, "navigation"), "lists") {
		group, _ := g.(M)
		for _, i := range List(group, "items") {
			item, _ := i.(M)
			if item == nil {
				continue
			}
			kind := Str(item, "type")
			entry := s.TrackEntry(item)
			if entry == nil {
				continue
			}
			key := Str(entry, "service") + "\x00" + Str(entry, "uri")
			if seen[key] {
				continue
			}
			seen[key] = true
			if kind == "song" || kind == "track" {
				entry["kind"] = "Track"
				tracks = append(tracks, entry)
			} else if strings.HasPrefix(kind, "folder") {
				entry["kind"] = collectionKind(item, group)
				folders = append(folders, entry)
			}
		}
	}
	if len(tracks) > 200 {
		tracks = tracks[:200]
	}
	if len(folders) > 100 {
		folders = folders[:100]
	}
	return M{"tracks": tracks, "folders": folders}
}

// SearchSources searches each enabled source's plugin in parallel.
const (
	// searchSlots is how many searches run at once (the matcher's included);
	// each searches every source in parallel on its own connections. Measured
	// on the office Pi 3B+: 6 at once all answer in about 1.2s; at 8, YouTube
	// Music stops answering.
	searchSlots = 6
	// searchWait is how long a search waits for a slot before it is busy.
	searchWait = 5 * time.Second
)

// waitForSearchSlot takes a search slot, waiting a moment for one to free.
func (s *Server) waitForSearchSlot(ctx context.Context) error {
	wait := time.NewTimer(searchWait)
	defer wait.Stop()
	select {
	case s.searching <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	case <-wait.C:
		return playerErr("Search is busy. Try again in a moment.", 429, "busy")
	}
}

// SearchSources searches the sources that are on. It waits a moment for a
// free slot, and stops (freeing the slot) once ctx ends, so a search the
// browser has moved on from never holds up anyone else's.
func (s *Server) SearchSources(ctx context.Context, term, selected string) (M, error) {
	origin := devtrace.From(ctx)
	if origin.Person == "" {
		origin.Person = "Someone"
	}
	origin.From = "search"
	ctx = devtrace.With(ctx, origin)
	start := time.Now()
	var waited time.Duration
	data, err := s.searchSources(ctx, term, selected, start, &waited)
	record := devtrace.Search{At: float64(start.UnixMilli()) / 1000, Who: origin.Person, Term: term, Sources: []string{selected},
		Waited: float64(waited.Milliseconds()), Ms: float64(time.Since(start).Milliseconds()), Results: countResults(data), Outcome: "done"}
	var busy *PlayerError
	switch {
	case err == nil:
	case errors.As(err, &busy) && busy.Code == "busy":
		record.Outcome = "busy"
	case ctx.Err() != nil:
		record.Outcome = "cancelled"
	default:
		record.Outcome = "failed"
	}
	devtrace.Default.Searched(record)
	return data, err
}

func (s *Server) searchSources(ctx context.Context, term, selected string, start time.Time, waited *time.Duration) (M, error) {
	origin := devtrace.From(ctx)
	if _, ok := SearchPlugins[selected]; selected != "all" && !ok {
		return nil, userErr("Choose a music source.")
	}
	var sources []string
	for _, source := range s.CatalogueSources() {
		if _, ok := SearchPlugins[source]; ok && (selected == "all" || selected == source) {
			sources = append(sources, source)
		}
	}
	if len(sources) == 0 {
		return M{"navigation": M{"lists": []any{}}}, nil
	}
	select {
	case s.searching <- struct{}{}:
	default:
		// Full: the matcher's search makes way, then wait for a slot.
		s.yieldLinking()
		if err := s.waitForSearchSlot(ctx); err != nil {
			return nil, err
		}
	}
	defer func() { <-s.searching }()
	*waited = time.Since(start)
	defer devtrace.Default.Hold(origin.Person)()
	devtrace.Default.Emit(devtrace.Event{Kind: devtrace.KindSearch, From: "api", To: "search", Trace: origin.Trace, Person: origin.Person,
		Label: fmt.Sprintf("%s took slot %d of %d", origin.Person, len(s.searching), searchSlots), Detail: M{"term": term, "sources": sources}})
	var data M
	if s.Live == nil { // The in-process HTTP test harness has no Socket.IO transport.
		var err error
		if data, err = s.FetchVolumio("search", url.Values{"query": {term}}, 30*time.Second); err != nil {
			return nil, err
		}
	} else {
		results := make([]M, len(sources))
		errs := make([]error, len(sources))
		var wg sync.WaitGroup
		for i, source := range sources {
			wg.Add(1)
			go func(i int, plugin string) {
				defer wg.Done()
				results[i], errs[i] = s.Live.SearchPlugin(ctx, plugin, term)
			}(i, SearchPlugins[source])
		}
		wg.Wait()
		groups, answers := []any{}, 0
		for i := range sources {
			if errs[i] != nil {
				if errors.Is(errs[i], ErrTransport) {
					continue
				}
				return nil, errs[i]
			}
			if len(List(Obj(results[i], "navigation"), "lists")) > 0 {
				s.observeService(sources[i])
			}
			groups = append(groups, List(Obj(results[i], "navigation"), "lists")...)
			answers++
		}
		if answers == 0 {
			return nil, volumioErr("The selected music sources did not answer.", "", "")
		}
		data = M{"navigation": M{"lists": groups}}
	}
	// Filter before applying result limits and recheck the sources after the searches.
	allowed := map[string]bool{}
	now := map[string]bool{}
	for _, source := range s.CatalogueSources() {
		now[source] = true
	}
	for _, source := range sources {
		if now[source] {
			allowed[source] = true
		}
	}
	groups := []any{}
	for _, g := range List(Obj(data, "navigation"), "lists") {
		group, _ := g.(M)
		items := []any{}
		for _, i := range List(group, "items") {
			if item, ok := i.(M); ok && allowed[ServiceKey(Str(item, "service"))] {
				items = append(items, item)
			}
		}
		groups = append(groups, With(group, "items", items))
	}
	return M{"navigation": M{"lists": groups}}, nil
}

// PageSize is how many items a paged browse asks for.
const PageSize = 100

// BrowseExact browses a URI that must reach the plugin byte for byte.
//
// Volumio's REST browse runs decodeURIComponent on a value Express has already
// decoded, so a URI holding %-escapes (YouTube Music continuations do) arrives
// mangled unless it is encoded twice. Verified against the installed player.
func (s *Server) BrowseExact(uri string, offset *int) (M, error) {
	params := url.Values{"uri": {pyQuote(uri)}}
	if offset != nil {
		// Passed through by Volumio's REST browse as filters.offset/limit (Tidal mixes honour them).
		params.Set("offset", fmt.Sprint(*offset))
		params.Set("limit", fmt.Sprint(PageSize))
	}
	return s.FetchVolumio("browse", params, 60*time.Second)
}

// pyQuote is urllib.parse.quote(value, safe=”).
func pyQuote(value string) string {
	var b strings.Builder
	for _, c := range []byte(value) {
		if (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '_' || c == '.' || c == '-' || c == '~' {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}
