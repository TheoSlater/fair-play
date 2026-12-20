package jukebox

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"regexp"
	"sort"
	"strings"
	"time"

	"fmt"
	"github.com/nexdynamic/fair-play/internal/devtrace"
	"github.com/nexdynamic/fair-play/internal/settings"
	"github.com/pocketbase/dbx"
	"sync"
)

// Personal music accounts and library tracks that can play from more than one.
//
// A personal source is somebody's own account: an administrator sets a
// service's account to personal (services.<id>.account). Ownership lives in
// source_access.owner, a person id; a person may claim an account nobody owns
// (unless only administrators may, services.<id>.claim) and let theirs go, but
// never take someone else's. Administrators assign owners by id (assignOwner).
// The owners older versions named in source-owners.json were carried over by
// migration 3 (provider_migrations.go).
//
// Library tracks are matched on the other sources in the background
// (track_links), so a track added from one account can still play when that
// account is off. Which version plays:
//   - a vibe (automatic): the original source if it is on, otherwise any other
//     source that is on and has a match;
//   - a person's request from the library: their own account if it has a
//     match, otherwise the original, otherwise any other match;
//   - a request picked from search: exactly the source it was picked from.

const (
	TrackLinks = "track_links"

	// linkPause spaces out background searches so they never crowd people's own.
	linkPause = 4 * time.Second
	// linkIdle is how long the matcher rests once nothing is left to match.
	linkIdle = 5 * time.Minute
	// linkRetry is how long a miss is remembered before the track is searched again.
	linkRetry = 14 * 24 * 60 * 60
	// linkDurationSlack is how far apart two versions' lengths may be, in seconds.
	linkDurationSlack = 4
	ownersSeeded      = "sourceowners01"
)

// ---- Ownership ----

type accountRow struct {
	Source    string  `db:"source"`
	Owner     string  `db:"owner"`
	Enabled   bool    `db:"enabled"`
	Session   string  `db:"session"`
	ChangedBy string  `db:"changedBy"`
	ChangedAt float64 `db:"changedAt"`
	Schedule  string  `db:"schedule"`
	OffAt     string  `db:"offAt"`
	Waiting   string  `db:"waiting"`
	OwnerOnly bool    `db:"ownerOnly"`
}

func (s *Server) accountRows() (map[string]accountRow, error) {
	var rows []accountRow
	if err := s.db().NewQuery(`SELECT source, owner, enabled, session, changedBy, changedAt, schedule, offAt, waiting, ownerOnly FROM source_access`).All(&rows); err != nil {
		return nil, err
	}
	out := map[string]accountRow{}
	for _, row := range rows {
		out[row.Source] = row
	}
	return out, nil
}

func (s *Server) setOwner(source, owner string) error {
	_, err := s.db().NewQuery(`INSERT INTO source_access (source, session, enabled, changedBy, changedAt, owner)
		VALUES ({:source}, '', 0, '', 0, {:owner})
		ON CONFLICT(source) DO UPDATE SET owner = excluded.owner`).
		Bind(dbx.Params{"source": source, "owner": owner}).Execute()
	return err
}

// ClaimMusicAccount makes an unowned account the person's, or lets the
// person's own account go (which also switches it off).
func (s *Server) ClaimMusicAccount(source string, claim any, person string) error {
	take, isBool := claim.(bool)
	if s.Cfg.ReadOnly || !s.personalSource(source) || !isBool || person == "" {
		return userErr("Choose a music account.")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	rows, err := s.accountRows()
	if err != nil {
		return err
	}
	owner := rows[source].Owner
	if take {
		if owner == person {
			return nil
		}
		if owner != "" {
			return userErr("%s already belongs to someone else.", Services[source])
		}
		return s.setOwner(source, person)
	}
	if owner != person {
		return userErr("Only its owner can let %s go.", Services[source])
	}
	_, err = s.db().NewQuery(`UPDATE source_access SET owner = '', enabled = 0, changedBy = {:person}, changedAt = {:at}
		WHERE source = {:source}`).Bind(dbx.Params{"source": source, "person": person, "at": s.Wall()}).Execute()
	return err
}

// ownedSources are the person's own accounts, sorted.
func (s *Server) ownedSources(person string, rows map[string]accountRow) []string {
	var out []string
	for source, row := range rows {
		if person != "" && row.Owner == person && s.personalSource(source) {
			out = append(out, source)
		}
	}
	sort.Strings(out)
	return out
}

// ---- Matching library tracks on other sources ----

type trackLink struct {
	Key     string `db:"trackKey"`
	Service string `db:"service"`
	URI     string `db:"uri"`
	Track   string `db:"track"`
}

// linkSources maps library track keys to the sources they are matched on,
// without reading the matched tracks: enough for available and versions.
func (s *Server) linkSources(keys ...string) (map[string]map[string]M, error) {
	query := `SELECT trackKey, service FROM track_links WHERE matched = 1`
	params := dbx.Params{}
	if len(keys) == 1 {
		query += ` AND trackKey = {:key}`
		params["key"] = keys[0]
	}
	var rows []struct {
		Key     string `db:"trackKey"`
		Service string `db:"service"`
	}
	if err := s.db().NewQuery(query).Bind(params).All(&rows); err != nil {
		return nil, err
	}
	out := map[string]map[string]M{}
	for _, row := range rows {
		if out[row.Key] == nil {
			out[row.Key] = map[string]M{}
		}
		out[row.Key][row.Service] = M{}
	}
	return out, nil
}

// libraryLinks maps library track keys to their matched versions by source.
func (s *Server) libraryLinks(keys ...string) (map[string]map[string]M, error) {
	query := s.db().Select("trackKey", "service", "uri", "track").From("track_links").
		Where(dbx.HashExp{"matched": 1})
	// Keep the parameter list bounded for large imports and libraries.
	if len(keys) > 0 && len(keys) <= 500 {
		ids := make([]any, len(keys))
		for i, key := range keys {
			ids[i] = key
		}
		query.AndWhere(dbx.In("trackKey", ids...))
	}
	var rows []trackLink
	if err := query.All(&rows); err != nil {
		return nil, err
	}
	out := map[string]map[string]M{}
	for _, row := range rows {
		var track M
		if json.Unmarshal([]byte(row.Track), &track) != nil {
			continue
		}
		if out[row.Key] == nil {
			out[row.Key] = map[string]M{}
		}
		out[row.Key][row.Service] = track
	}
	return out, nil
}

// libraryKeyForURI is the library track a matched version stands in for, so a
// like on the version counts for the library track.
func (s *Server) libraryKeyForURI(uri string) string {
	if uri == "" {
		return ""
	}
	var row struct {
		Key string `db:"trackKey"`
	}
	if err := s.db().NewQuery(`SELECT trackKey FROM track_links WHERE uri = {:uri} AND matched = 1 LIMIT 1`).
		Bind(dbx.Params{"uri": uri}).One(&row); err != nil {
		return ""
	}
	return row.Key
}

func (s *Server) runLinking(ctx context.Context) {
	for {
		wait := linkPause
		more, err := s.linkNext(ctx)
		if err != nil && !errors.Is(err, errSourceBusy) {
			s.App.Logger().Warn("track_links", "error", err.Error())
		}
		if !more {
			wait = linkIdle
		}
		select {
		case <-ctx.Done():
			return
		case <-s.linkWake:
		case <-time.After(wait):
		}
	}
}

// yieldLinking stops the matcher's search, if it is running, so its slot
// goes to a person.
func (s *Server) yieldLinking() {
	s.linkMu.Lock()
	defer s.linkMu.Unlock()
	if s.linkCancel != nil {
		s.linkCancel()
		devtrace.Default.Emit(devtrace.Event{Kind: devtrace.KindSearch, From: "matcher", To: "search", Label: "Matcher gave its slots to a person"})
	}
}

// wakeLinking starts matching now rather than after the matcher's rest.
func (s *Server) wakeLinking() {
	select {
	case s.linkWake <- struct{}{}:
	default:
	}
}

// linkWorkers is how many searches the matcher runs at once: two thirds of
// the slots, so a person always finds one free without waiting.
const linkWorkers = searchSlots * 2 / 3

type linkJob struct {
	key, target string
	track       M
}

// peopleSearching is how many search slots people (not the matcher) hold.
func (s *Server) peopleSearching() int {
	return len(s.searching) - int(s.linkHeld.Load())
}

// linkJobs picks up to n tracks to check, each on one source that can be searched and
// that hasn't matched or recently missed it.
func (s *Server) linkJobs(n int) ([]linkJob, error) {
	// Matching only looks things up, so it runs for sources switched off too:
	// a match is ready the moment its account switches on.
	var jobs []linkJob
	for _, target := range s.CatalogueSources() {
		if _, ok := SearchPlugins[target]; !ok || len(jobs) >= n {
			continue
		}
		// spop and spotify are both Spotify: neither needs a Spotify match.
		services := []string{target, target}
		if target == "spotify" {
			services = []string{"spop", "spotify"}
		}
		var rows []struct {
			Key   string `db:"trackKey"`
			Track string `db:"track"`
		}
		err := s.db().NewQuery(`SELECT t.trackKey, t.track FROM library_tracks t
			WHERE t.removed = 0 AND json_extract(t.track, '$.service') NOT IN ({:a}, {:b})
			AND json_extract(t.track, '$.service') IN ('tidal', 'spop', 'spotify', 'ytmusic', 'soundcloud')
			AND NOT EXISTS (SELECT 1 FROM track_links l WHERE l.trackKey = t.trackKey AND l.service = {:target}
				AND (l.matched = 1 OR l.checkedAt > {:since}))
			ORDER BY t.addedAt LIMIT {:limit}`).
			Bind(dbx.Params{"a": services[0], "b": services[1], "target": target, "since": s.Wall() - linkRetry, "limit": n - len(jobs)}).All(&rows)
		if err != nil {
			return nil, err
		}
		for _, row := range rows {
			var track M
			_ = json.Unmarshal([]byte(row.Track), &track) // unreadable: saved as a miss
			jobs = append(jobs, linkJob{key: row.Key, target: target, track: track})
		}
	}
	return jobs, nil
}

// linkNext checks up to linkWorkers library tracks at once, each on a source
// it hasn't been matched to. It searches only while nobody else is, and gives
// its slots up the moment a person needs one (yieldLinking). It reports
// whether there may be more to do.
func (s *Server) linkNext(ctx context.Context) (bool, error) {
	if s.Live == nil || !s.libraryPolicy(settings.LibraryMatchSources) {
		return false, nil
	}
	jobs, err := s.linkJobs(linkWorkers)
	if err != nil || len(jobs) == 0 {
		return false, err
	}
	round, cancel := context.WithCancel(devtrace.With(ctx, devtrace.Origin{From: "matcher", Person: "Matcher"}))
	defer cancel()
	s.linkMu.Lock()
	s.linkCancel = cancel
	s.linkMu.Unlock()
	defer func() {
		s.linkMu.Lock()
		s.linkCancel = nil
		s.linkMu.Unlock()
	}()
	errs := make([]error, len(jobs))
	var wg sync.WaitGroup
	started := 0
	for i, job := range jobs {
		if job.track == nil {
			errs[i] = s.saveLink(job.key, job.target, nil)
			continue
		}
		if s.peopleSearching() > 0 || round.Err() != nil {
			errs[i] = errSourceBusy
			continue
		}
		select {
		case s.searching <- struct{}{}:
		default:
			errs[i] = errSourceBusy
			continue
		}
		s.linkHeld.Add(1)
		started++
		wg.Add(1)
		go func(i int, job linkJob) {
			defer wg.Done()
			defer func() { s.linkHeld.Add(-1); <-s.searching }()
			errs[i] = s.linkOne(ctx, round, job)
		}(i, job)
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			return true, err
		}
	}
	return true, nil
}

// linkOne searches one source for one track and saves what it found.
func (s *Server) linkOne(ctx, round context.Context, job linkJob) error {
	release := devtrace.Default.Hold("Matcher")
	term, start := searchTerm(job.track), time.Now()
	found, err := s.Live.SearchPlugin(round, SearchPlugins[job.target], term)
	release()
	record := devtrace.Search{At: float64(start.UnixMilli()) / 1000, Who: "Matcher", Term: term, Sources: []string{job.target}, Ms: float64(time.Since(start).Milliseconds()), Outcome: "done"}
	if errors.Is(err, context.Canceled) && ctx.Err() == nil {
		record.Outcome = "yielded"
		devtrace.Default.Searched(record)
		return errSourceBusy // gave its slot to a person; try again later
	}
	if err != nil {
		record.Outcome = "failed"
		devtrace.Default.Searched(record)
		return err
	}
	match := bestMatch(job.track, job.target, found)
	record.Results = countResults(found)
	devtrace.Default.Searched(record)
	label := fmt.Sprintf("No match for “%s” on %s", term, Services[job.target])
	if match != nil {
		label = fmt.Sprintf("Matched “%s” on %s", term, Services[job.target])
	}
	devtrace.Default.Emit(devtrace.Event{Kind: devtrace.KindData, From: "matcher", To: "db", Label: label, Detail: M{"source": job.target, "matched": match != nil}})
	return s.saveLink(job.key, job.target, match)
}

func (s *Server) saveLink(key, service string, track M) error {
	raw, uri := "null", ""
	if track != nil {
		encoded, _ := json.Marshal(track)
		raw, uri = string(encoded), Str(track, "uri")
	}
	_, err := s.db().NewQuery(`INSERT INTO track_links (trackKey, service, uri, track, matched, checkedAt)
		VALUES ({:key}, {:service}, {:uri}, {:track}, {:matched}, {:at})
		ON CONFLICT(trackKey, service) DO UPDATE SET uri = excluded.uri, track = excluded.track,
		matched = excluded.matched, checkedAt = excluded.checkedAt`).
		Bind(dbx.Params{"key": key, "service": service, "uri": uri, "track": raw, "matched": track != nil, "at": s.Wall()}).Execute()
	if err == nil && track != nil && s.Stream != nil {
		s.publishLibrarySoon()
	}
	return err
}

func searchTerm(track M) string {
	return strings.TrimSpace(firstArtist(Str(track, "artist")) + " " + coreTitle(Str(track, "title")))
}

var (
	bracketed   = regexp.MustCompile(`\s*[(\[][^)\]]*[)\]]`)
	nonWord     = regexp.MustCompile(`[^\p{L}\p{N}]+`)
	artistSplit = regexp.MustCompile(`(?i)\s*(?:,|&|\band\b|\bfeat\.?|\bft\.?|\bwith\b|\bx\b|;|/)\s*`)
	versionTail = regexp.MustCompile(`(?i)\s+-\s+.*$`)
)

// coreTitle drops what versions of one recording disagree on: bracketed
// credits ("feat. …", "2011 Remaster") and a trailing " - …" edition.
func coreTitle(title string) string {
	return strings.TrimSpace(versionTail.ReplaceAllString(bracketed.ReplaceAllString(title, ""), ""))
}

func firstArtist(artist string) string {
	return strings.TrimSpace(artistSplit.Split(artist, 2)[0])
}

func norm(text string) string {
	return strings.TrimSpace(nonWord.ReplaceAllString(strings.ToLower(text), " "))
}

// differs reports a word one title has that marks a different recording.
func differs(a, b string) bool {
	for _, word := range []string{"live", "remix", "acoustic", "instrumental", "karaoke", "demo", "edit", "cover"} {
		pattern := regexp.MustCompile(`\b` + word + `\b`)
		if pattern.MatchString(a) != pattern.MatchString(b) {
			return true
		}
	}
	return false
}

// bestMatch is the search result that is the same recording on target:
// the same title and lead artist, no marker of a different version, and a
// length within a few seconds when both are known. Nothing else counts.
func bestMatch(track M, target string, found M) M {
	title := norm(coreTitle(Str(track, "title")))
	artist := norm(firstArtist(Str(track, "artist")))
	fullTitle := strings.ToLower(Str(track, "title"))
	length := Num(track, "duration")
	if title == "" || artist == "" {
		return nil
	}
	var best M
	bestGap := math.Inf(1)
	for _, g := range List(Obj(found, "navigation"), "lists") {
		group, _ := g.(M)
		for _, i := range List(group, "items") {
			item, ok := i.(M)
			if !ok || ServiceKey(Str(item, "service")) != target {
				continue
			}
			if kind := Str(item, "type"); kind != "" && kind != "song" {
				continue
			}
			service, uri := Str(item, "service"), Str(item, "uri")
			if prefix, known := trackPrefixes[service]; !known || !strings.HasPrefix(uri, prefix) {
				continue
			}
			if norm(coreTitle(Str(item, "title"))) != title || differs(fullTitle, strings.ToLower(Str(item, "title"))) {
				continue
			}
			other := norm(Str(item, "artist"))
			if other != artist && !strings.Contains(" "+other+" ", " "+artist+" ") {
				continue
			}
			gap := 0.0
			if theirs := ToFloat(item["duration"]); length > 0 && theirs > 0 {
				if gap = math.Abs(theirs - length); gap > linkDurationSlack {
					continue
				}
			}
			if gap < bestGap {
				bestGap = gap
				best = M{"uri": uri, "service": service, "source": Services[service], "title": Clean(item["title"], 300),
					"artist": Clean(item["artist"], 300), "album": Clean(item["album"], 300),
					"duration": math.Max(0, math.Min(86400, math.Trunc(ToFloat(item["duration"]))))}
				if art := Str(item, "albumart"); art != "" {
					best["albumart"] = art
				}
			}
		}
	}
	return best
}

// ---- Choosing which version plays ----

func likeIdentityKey(uri, service string) string {
	key, _ := likeIdentity(uri, service)
	return key
}

func (s *Server) inLibrary(key string) bool {
	if key == "" {
		return false
	}
	var row struct {
		Key string `db:"trackKey"`
	}
	return s.db().NewQuery(`SELECT trackKey FROM library_tracks WHERE trackKey = {:key} AND removed = 0`).
		Bind(dbx.Params{"key": key}).One(&row) == nil
}

// libraryPlayable reports a library track with a version on a source that is on.
func (s *Server) libraryPlayable(key, service string) bool {
	links, err := s.libraryLinks(key)
	if err != nil {
		return false
	}
	_, ok := chooseVersion(M{"service": service}, nil, links[key], enabledSet(s.EnabledSources(nil)))
	return ok
}

// trackLibraryKey is the library key of a track (its like identity).
func trackLibraryKey(track M) string {
	return likeIdentityKey(Str(track, "uri"), Str(track, "service"))
}

// chooseVersion picks the version of track to play: the preferred sources
// first, then the original, then any other matched source that is on.
// links are the track's matched versions (nil for a track not in the library).
func chooseVersion(track M, prefer []string, links map[string]M, enabled map[string]bool) (M, bool) {
	original := ServiceKey(Str(track, "service"))
	order := append(append([]string{}, prefer...), original)
	others := make([]string, 0, len(links))
	for source := range links {
		others = append(others, source)
	}
	sort.Strings(others)
	order = append(order, others...)
	for _, source := range order {
		if !enabled[source] {
			continue
		}
		if source == original {
			return track, true
		}
		if version, ok := links[source]; ok {
			out := Clone(track)
			for _, field := range []string{"uri", "service", "source", "duration", "albumart"} {
				delete(out, field)
				if value, ok := version[field]; ok {
					out[field] = value
				}
			}
			out["versionOf"] = trackLibraryKey(track)
			return out, true
		}
	}
	return nil, false
}

// available reports a library track that can play now from some source.
// It is chooseVersion's answer without building the version.
func available(track M, links map[string]M, enabled map[string]bool) bool {
	if enabled[ServiceKey(Str(track, "service"))] {
		return true
	}
	for source := range links {
		if enabled[source] {
			return true
		}
	}
	return false
}

// versionSources are the other sources a library track has been matched on.
func versionSources(links map[string]M) []string {
	out := make([]string, 0, len(links))
	for source := range links {
		out = append(out, source)
	}
	sort.Strings(out)
	return out
}

func enabledSet(sources []string) map[string]bool {
	out := map[string]bool{}
	for _, source := range sources {
		out[source] = true
	}
	return out
}

// requestVersion is the version a queued request plays now: from the library,
// the requester's own account first; from search, only what was picked.
// links holds every library track's matched versions (libraryLinks()).
func (s *Server) requestVersion(r Request, enabled map[string]bool, rows map[string]accountRow, links map[string]map[string]M) (M, bool) {
	matches := links[trackLibraryKey(r.Track)]
	// While its account is off, a request plays another version only if the
	// owner lets it (waitingPolicy); a request picked from search finds one
	// only when the same track is in the library and has been matched.
	if row, personal := rows[ServiceKey(Str(r.Track, "service"))]; personal && !enabled[ServiceKey(Str(r.Track, "service"))] &&
		waitingPolicy(row) != waitFallback {
		return chooseVersion(r.Track, nil, nil, enabled)
	}
	if !Bool(r.Track, "library") {
		return chooseVersion(r.Track, nil, matches, enabled)
	}
	return chooseVersion(r.Track, s.ownedSources(r.Person, rows), matches, enabled)
}

// versionContext is what choosing a request's version needs, read once.
func (s *Server) versionContext(keys ...string) (map[string]bool, map[string]accountRow, map[string]map[string]M, error) {
	rows, err := s.accountRows()
	if err != nil {
		return nil, nil, nil, err
	}
	links, err := s.libraryLinks(keys...)
	if err != nil {
		return nil, nil, nil, err
	}
	return enabledSet(s.EnabledSources(nil)), rows, links, nil
}
