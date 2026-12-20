package jukebox

import (
	"context"
	"errors"
	"regexp"
	"time"

	"github.com/nexdynamic/fair-play/internal/providers/discogs"
	"github.com/nexdynamic/fair-play/internal/providers/reccobeats"
)

// Apply only to discoveries, never a person's request or a library pick.
var nonSong = regexp.MustCompile(`(?i)\b(intro|introduction|outro|interlude|skit|audio[ -]?log|locked groove|dj tool|voice memo|spoken word|snippet|teaser|trailer|continuous( play)?( dj)? mix|non[ -]?stop( dj)? mix|full (album|mix)|dj mix|megamix|mixed|commentary|greetings?|merry christmas and a happy new year)\b`)

func discoverySongOK(t M) bool {
	return Num(t, "duration") >= 120 && !nonSong.MatchString(Str(t, "title")) && !nonSong.MatchString(Str(t, "album"))
}

// A hit in Spotify's genre search can be an unrelated clip. Resolve singles
// independently tagged by Discogs, keeping the same artist and recording.
func sameSingle(item M, single discogs.Single) bool {
	if !spotifyTrack.MatchString(Str(item, "uri")) || ServiceKey(Str(item, "service")) != "spotify" || !in(Str(item, "type"), "song", "track") {
		return false
	}
	if norm(Str(item, "artist")) != norm(single.Artist) || nonSong.MatchString(Str(item, "title")) || nonSong.MatchString(Str(item, "album")) {
		return false
	}
	title := norm(Str(item, "title"))
	want := norm(single.Title)
	return title == want || title == want+" radio edit" || title == want+" radio mix" || title == want+" original mix" || title == want+" single version"
}

// Bound work on the Pi. Leave time in the preview budget to verify lengths
// and get audio readings. Only one Studio batch runs at a time.
func (s *Server) verifiedSpotifyBatch(ctx context.Context, genre, window string, current func() bool) ([]discovered, error) {
	singles, err := s.spotifyVibes.singles(ctx, genre, window)
	if err != nil {
		return nil, err
	}
	var items []any
	// Spend the limited Spotify lookups on songs the office hasn't heard.
	seen, err := s.discoveryHistory()
	if err != nil {
		return nil, err
	}
	lookups := 0
	searchCtx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	for _, single := range singles {
		if lookups >= 8 || searchCtx.Err() != nil {
			break
		}
		key := discoveryRecording(single.Artist, single.Title)
		if key == "" || seen[key] || nonSong.MatchString(single.Title) {
			continue
		}
		seen[key] = true
		if lookups > 0 {
			select {
			case <-searchCtx.Done():
			case <-time.After(150 * time.Millisecond):
			}
		}
		if !current() || ctx.Err() != nil {
			return nil, context.Canceled
		}
		if searchCtx.Err() != nil {
			break
		}
		lookups++
		term := `artist:"` + single.Artist + `" track:"` + single.Title + `"`
		found, err := s.SearchSources(searchCtx, term, "spotify")
		if err != nil {
			if len(items) > 0 {
				break
			}
			return nil, err
		}
	groups:
		for _, raw := range List(Obj(found, "navigation"), "lists") {
			group, _ := raw.(M)
			for _, track := range List(group, "items") {
				item, _ := track.(M)
				if sameSingle(item, single) {
					items = append(items, item)
					break groups
				}
			}
		}
	}
	if !current() || ctx.Err() != nil {
		return nil, context.Canceled
	}
	if len(items) == 0 && searchCtx.Err() != nil {
		return nil, searchCtx.Err()
	}
	data := M{"navigation": M{"lists": []any{M{"items": items}}}}
	return s.spotifyGenreTracks(ctx, genre, data)
}

func (s *Server) checkSpotifyLengths(ctx context.Context, items []M) ([]M, error) {
	var ids []string
	for _, t := range items {
		if Num(t, "duration") <= 0 {
			ids = append(ids, reccobeats.SpotifyID(Str(t, "uri")))
		}
	}
	var lengths map[string]int
	if len(ids) > 0 {
		if s.features == nil {
			return nil, errors.New("Spotify track lengths unavailable")
		}
		var err error
		lengths, err = s.features.Durations(ctx, ids)
		if err != nil {
			return nil, err
		}
	}
	valid := items[:0]
	for _, t := range items {
		if Num(t, "duration") <= 0 {
			t["duration"] = float64(lengths[reccobeats.SpotifyID(Str(t, "uri"))] / 1000)
		}
		if discoverySongOK(t) {
			valid = append(valid, t)
		}
	}
	return valid, nil
}
