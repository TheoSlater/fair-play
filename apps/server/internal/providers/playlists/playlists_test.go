package playlists

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/nexdynamic/fair-play/internal/providers/internal/pycompat"
)

const (
	tidalID   = "55b2c563-a238-4ebf-9a45-284fd5fbfa53"
	spotifyID = "37i9dQZF1DXcBWIGoYBM5M"
	ytID      = "PLSr_oFUba1jvgGaKhqcnEajazLQy-qydV"
	mixID     = "0011463b020140a34d9d9db2576815"
)

func tidalSong(n int, service string) map[string]any {
	uri := fmt.Sprintf("tidal://song/%d", n)
	if service != "tidal" {
		uri = fmt.Sprintf("soundcloud/track@trackId=%d", n)
	}
	return map[string]any{"service": service, "type": "song", "title": fmt.Sprintf("Song %d", n), "artist": "Artist", "album": "Album",
		"duration": float64(200 + n), "uri": uri, "albumart": fmt.Sprintf("https://resources.tidal.com/images/%d/640x640.jpg", n)}
}

func ytPage(uri string, start, count, total int, more bool) map[string]any {
	var items []any
	for i := start; i < start+count; i++ {
		items = append(items, map[string]any{"service": "ytmusic", "type": "song", "title": fmt.Sprintf("Track %d", i), "artist": "Artist",
			"uri": "ytmusic/song@explodeTrackData:o=%7B%22n%22%3A" + fmt.Sprint(i) + "%7D"})
	}
	base, _, _ := strings.Cut(uri, "@continuation:o=")
	if more {
		next, _ := json.Marshal(map[string]any{"next": start + count, "u": "https://x/y"})
		items = append(items, map[string]any{"service": "ytmusic", "type": "item-no-menu", "title": "More", "icon": "fa fa-arrow-circle-right",
			"uri": base + "@continuation:o=" + pycompat.Quote(string(next), "")})
	}
	nav := map[string]any{"lists": []any{map[string]any{"title": "Showing results", "items": items}}}
	if start == 0 {
		nav["info"] = map[string]any{"title": "Deep House 2026", "albumart": "https://i.ytimg.com/pl_c/x/studio_square_thumbnail.jpg",
			"duration": fmt.Sprintf("Playlist • 2026 • 61M views • %s tracks • 8 hours", commas(total))}
		nav["lists"] = append(nav["lists"].([]any), map[string]any{"title": "Related playlists", "items": []any{
			map[string]any{"service": "ytmusic", "type": "folder", "title": "Other", "uri": "ytmusic/playlist@x"}}})
	}
	return map[string]any{"navigation": nav}
}

func commas(n int) string {
	s := fmt.Sprint(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

// entry stands in for server.track_entry with every source but SoundCloud switched on.
func entry(item map[string]any) map[string]any {
	sources := map[string]string{"tidal": "Tidal", "ytmusic": "YouTube Music", "spop": "Spotify", "spotify": "Spotify", "merge-conflict": "Merge Conflict"}
	uri, _ := item["uri"].(string)
	service, _ := item["service"].(string)
	if uri == "" || sources[service] == "" {
		return nil
	}
	duration, _ := pycompat.Float(item["duration"])
	out := map[string]any{"uri": uri, "service": service, "source": sources[service],
		"title": pycompat.Str(pycompat.Or(pycompat.Or(item["title"], item["name"]), "")), "artist": pycompat.Str(pycompat.Or(item["artist"], "")),
		"album": pycompat.Str(pycompat.Or(item["album"], "")), "duration": int(duration)}
	if art, ok := item["albumart"].(string); ok && art != "" {
		out["albumart"] = art
		out["art"] = "/api/art?src=" + pycompat.Quote(art, "")
	}
	return out
}

func rejected(t *testing.T, text any, code string) *PlaylistError {
	t.Helper()
	_, err := ParseURL(text)
	var pe *PlaylistError
	if !errors.As(err, &pe) {
		t.Fatalf("%v: expected PlaylistError, got %v", text, err)
	}
	if code != "" && pe.Code != code {
		t.Fatalf("%v: code %q, want %q (%s)", text, pe.Code, code, pe.Message)
	}
	return pe
}

func parsed(t *testing.T, text string) Parsed {
	t.Helper()
	p, err := ParseURL(text)
	if err != nil {
		t.Fatalf("%s: %v", text, err)
	}
	return p
}

func TestPlaylistUrls_test_spotify_formats(t *testing.T) {
	want := Parsed{Provider: "spotify", ID: spotifyID, Kind: "playlist"}
	for _, text := range []string{"https://open.spotify.com/playlist/" + spotifyID,
		"https://open.spotify.com/playlist/" + spotifyID + "?si=abc123&utm_source=copy-link",
		"https://open.spotify.com/intl-de/playlist/" + spotifyID,
		"https://open.spotify.com/embed/playlist/" + spotifyID,
		"https://open.spotify.com/user/someone/playlist/" + spotifyID,
		"open.spotify.com/playlist/" + spotifyID,
		"  spotify:playlist:" + spotifyID + "  ",
		"spotify:user:someone:playlist:" + spotifyID} {
		if got := parsed(t, text); got != want {
			t.Errorf("%s: %+v", text, got)
		}
	}
}

func TestPlaylistUrls_test_tidal_formats(t *testing.T) {
	want := Parsed{Provider: "tidal", ID: tidalID, Kind: "playlist"}
	for _, text := range []string{"https://tidal.com/playlist/" + tidalID,
		"https://tidal.com/browse/playlist/" + tidalID + "?u",
		"https://listen.tidal.com/playlist/" + tidalID + "/",
		"https://embed.tidal.com/playlists/" + tidalID,
		"https://TIDAL.com/playlist/" + strings.ToUpper(tidalID)} {
		if got := parsed(t, text); got != want {
			t.Errorf("%s: %+v", text, got)
		}
	}
}

func TestPlaylistUrls_test_youtube_formats(t *testing.T) {
	for _, text := range []string{"https://music.youtube.com/playlist?list=" + ytID,
		"https://music.youtube.com/playlist?list=" + ytID + "&si=tracking",
		"https://www.youtube.com/playlist?list=" + ytID,
		"https://m.youtube.com/playlist?feature=share&list=" + ytID,
		"https://music.youtube.com/playlist?list=RDCLAK5uy_ln5QrejQxkRjfKqqrWPtxtAOjkGR2w1FI"} {
		if got := parsed(t, text); got.Provider != "ytmusic" {
			t.Errorf("%s: %+v", text, got)
		}
	}
	if got := parsed(t, "https://youtube.com/playlist?list="+ytID); got.ID != ytID {
		t.Errorf("%+v", got)
	}
}

func TestPlaylistUrls_test_malformed_and_unexpected_input(t *testing.T) {
	for _, text := range []any{"", "   ", nil, 42, "not a link", "https://", "https://open.spotify.com:8443/playlist/" + spotifyID,
		"https://user@tidal.com/playlist/" + tidalID, "https://[bad/playlist",
		"https://tidal.com/playlist/" + tidalID + " https://tidal.com/playlist/" + tidalID} {
		rejected(t, text, "")
	}
	rejected(t, "https://tidal.com/playlist/"+strings.Repeat("a", 2100), "")
}

func TestPlaylistUrls_test_unexpected_schemes(t *testing.T) {
	for _, text := range []string{"javascript:alert(1)//tidal.com/playlist/" + tidalID, "ftp://tidal.com/playlist/" + tidalID,
		"file:///etc/passwd", "data:text/html,hi"} {
		rejected(t, text, "")
	}
}

func TestPlaylistUrls_test_unsupported_domains_use_strict_matching(t *testing.T) {
	for _, text := range []string{"https://tidal.com.evil.test/playlist/" + tidalID, "https://eviltidal.com/playlist/" + tidalID,
		"https://evil.test/?u=https://open.spotify.com/playlist/" + spotifyID,
		"https://evil.test/open.spotify.com/playlist/" + spotifyID, "https://music.youtube.com.evil.test/playlist?list=" + ytID} {
		rejected(t, text, "unsupported_provider")
	}
	rejected(t, "https://spotify.link/abc123", "short_link")
	rejected(t, "https://youtu.be/abc?list="+ytID, "not_playlist")
}

func TestPlaylistUrls_test_non_playlist_urls(t *testing.T) {
	for _, text := range []string{"https://tidal.com/artist/123/radio",
		"https://music.youtube.com/watch?v=abc&list=" + ytID, "https://www.youtube.com/watch?v=abc",
		"https://music.youtube.com/playlist?list=LM",
		"https://music.youtube.com/playlist?list=RDMMxyzxyzxyzxyz"} {
		rejected(t, text, "not_playlist")
	}
}

func TestPlaylistUrls_test_invalid_playlist_ids(t *testing.T) {
	for _, text := range []string{"https://open.spotify.com/playlist/short", "https://open.spotify.com/playlist/" + spotifyID[:len(spotifyID)-1] + "!",
		"https://tidal.com/playlist/not-a-uuid", "https://tidal.com/mix/0123abc", "https://tidal.com/mix/" + strings.Repeat("g", 30),
		"https://tidal.com/mix/", "https://music.youtube.com/playlist?list=",
		"https://music.youtube.com/playlist?list=" + ytID + "&list=" + ytID,
		"https://music.youtube.com/playlist?list=bad%20id%20here!!", "https://music.youtube.com/playlist"} {
		rejected(t, text, "")
	}
}

func TestPlaylistUrls_test_volumio_uris(t *testing.T) {
	tidal, _ := ByKey("tidal")
	spotify, _ := ByKey("spotify")
	yt, _ := ByKey("ytmusic")
	if got := tidal.VolumioURI(tidalID, "playlist"); got != "tidal://playlist/"+tidalID {
		t.Error(got)
	}
	if got := spotify.VolumioURI(spotifyID, "playlist"); got != "spotify:playlist:"+spotifyID {
		t.Error(got)
	}
	uri := yt.VolumioURI(ytID, "playlist")
	if !strings.HasPrefix(uri, "ytmusic/playlist@endpoints:o=") {
		t.Fatal(uri)
	}
	_, encoded, _ := strings.Cut(uri, "=")
	var endpoints map[string]map[string]any
	if err := json.Unmarshal([]byte(pycompat.Unquote(encoded)), &endpoints); err != nil {
		t.Fatal(err)
	}
	if got := endpoints["browse"]["payload"].(map[string]any)["browseId"]; got != "VL"+ytID {
		t.Error(got)
	}
	if got := endpoints["watch"]["payload"]; !reflect.DeepEqual(got, map[string]any{"playlistId": ytID}) { // no shuffle params
		t.Error(got)
	}
	if _, rest, _ := strings.Cut(uri, "/"); strings.Contains(rest, "/") { // one plugin view segment
		t.Error(uri)
	}
	// Byte-for-byte the Python encoding (ordered keys, compact separators).
	want := "ytmusic/playlist@endpoints:o=%7B%22browse%22%3A%7B%22type%22%3A%22browse%22%2C%22payload%22%3A%7B%22browseId%22%3A%22VL" + ytID +
		"%22%7D%2C%22pageType%22%3A%22MUSIC_PAGE_TYPE_PLAYLIST%22%7D%2C%22watch%22%3A%7B%22type%22%3A%22watch%22%2C%22payload%22%3A%7B%22playlistId%22%3A%22" + ytID + "%22%7D%7D%7D"
	if uri != want {
		t.Errorf("encoding differs from Python:\n%s\n%s", uri, want)
	}
}

func TestPlaylistUrls_test_every_provider_is_registered_by_host(t *testing.T) {
	for _, provider := range Providers {
		for _, host := range provider.Hosts() {
			if got, _ := ByHost(host); got.Key() != provider.Key() {
				t.Errorf("%s: %v", host, got)
			}
		}
	}
}

// ---------------------------------------------------------------- PlaylistResolve

func resolveLink(t *testing.T, link string, pages func(uri string) any) (map[string]any, []string, error) {
	t.Helper()
	var calls []string
	browse := func(uri string, offset *int) (any, error) {
		calls = append(calls, uri)
		return pages(uri), nil
	}
	p, err := ParseURL(link)
	if err != nil {
		t.Fatal(err)
	}
	result, err := Resolve(p, browse, entry, nil, nil)
	return result, calls, err
}

func static(v any) func(string) any { return func(string) any { return v } }

func mustResolve(t *testing.T, link string, pages func(string) any) (map[string]any, []string) {
	t.Helper()
	result, calls, err := resolveLink(t, link, pages)
	if err != nil {
		t.Fatal(err)
	}
	return result, calls
}

func tracksOf(result map[string]any) []map[string]any { return result["tracks"].([]map[string]any) }

func TestPlaylistResolve_test_track_from_album_resolves_the_exact_tidal_track(t *testing.T) {
	page := map[string]any{"navigation": map[string]any{"lists": []any{map[string]any{"items": []any{tidalSong(3, "tidal"), tidalSong(1, "tidal")}}}}}
	result, calls := mustResolve(t, "https://tidal.com/album/123/track/1?u", static(page))
	if !reflect.DeepEqual(calls, []string{"tidal://album/123"}) {
		t.Error(calls)
	}
	if result["kind"] != "track" {
		t.Error(result["kind"])
	}
	tracks := tracksOf(result)
	if len(tracks) != 1 || tracks[0]["uri"] != "tidal://song/1" || tracks[0]["title"] != "Song 1" {
		t.Error(tracks)
	}
}

func TestPlaylistResolve_test_youtube_watch_link_keeps_its_video_even_when_a_playlist_is_present(t *testing.T) {
	result, calls := mustResolve(t, "https://music.youtube.com/watch?v=abcdefghijk&list="+ytID, static(map[string]any{}))
	if len(calls) != 0 {
		t.Error(calls)
	}
	if result["kind"] != "track" {
		t.Error(result["kind"])
	}
	_, encoded, _ := strings.Cut(result["uri"].(string), "@explodeTrackData:o=")
	var payload map[string]any
	if err := json.Unmarshal([]byte(pycompat.Unquote(encoded)), &payload); err != nil {
		t.Fatal(err)
	}
	if got := payload["endpoint"].(map[string]any)["payload"].(map[string]any)["videoId"]; got != "abcdefghijk" {
		t.Error(got)
	}
}

func TestPlaylistResolve_test_shared_youtube_album_matches_its_playlist_id(t *testing.T) {
	albumID := "OLAK5uy_ExampleAlbum123"
	endpoints, _ := json.Marshal(map[string]any{
		"watch":  map[string]any{"payload": map[string]any{"playlistId": albumID}},
		"browse": map[string]any{"payload": map[string]any{"browseId": "MPREb_AjwAqo5hI0U"}},
	})
	search := map[string]any{"navigation": map[string]any{"lists": []any{map[string]any{"items": []any{
		map[string]any{"service": "ytmusic", "uri": "ytmusic/album@endpoints:o=" + pycompat.Quote(string(endpoints), "/")},
	}}}}}
	searchFn := func(string) (map[string]any, error) { return search, nil }
	metaFn := func(string, string, string) map[string]any { return map[string]any{"title": "Same title"} }
	matched, err := YouTubeAlbumURI(albumID, searchFn, metaFn)
	if err != nil || !strings.Contains(matched, "MPREb_AjwAqo5hI0U") {
		t.Fatal(matched, err)
	}
	var pe *PlaylistError
	if _, err := YouTubeAlbumURI("OLAK5uy_DifferentAlbum", searchFn, metaFn); !errors.As(err, &pe) {
		t.Fatal(err)
	}
}

func TestPlaylistResolve_test_album_and_track_link_types_are_resolved_by_provider(t *testing.T) {
	for _, c := range [][3]string{
		{"https://tidal.com/album/123", "album", "tidal://album/123"},
		{"https://open.spotify.com/album/" + spotifyID, "album", "spotify:album:" + spotifyID},
		{"spotify:track:" + spotifyID, "track", "spotify:track:" + spotifyID},
	} {
		p := parsed(t, c[0])
		if p.Kind != c[1] {
			t.Error(c, p)
		}
		provider, _ := ByKey(p.Provider)
		if got := provider.VolumioURI(p.ID, p.Kind); got != c[2] {
			t.Error(c, got)
		}
	}
}

func TestPlaylistResolve_test_tidal_playlist_in_order_with_metadata(t *testing.T) {
	page := map[string]any{"navigation": map[string]any{"info": map[string]any{"album": "Fresh House", "albumart": "https://resources.tidal.com/images/a/320x320.jpg"},
		"lists": []any{map[string]any{"items": []any{tidalSong(3, "tidal"), tidalSong(1, "tidal"), tidalSong(2, "tidal"), tidalSong(1, "tidal")}}}}}
	result, calls := mustResolve(t, "https://tidal.com/browse/playlist/"+tidalID, static(page))
	if !reflect.DeepEqual(calls, []string{"tidal://playlist/" + tidalID}) {
		t.Error(calls)
	}
	if result["title"] != "Fresh House" {
		t.Error(result["title"])
	}
	var uris []any
	var positions []any
	for _, track := range tracksOf(result) {
		uris = append(uris, track["uri"])
		positions = append(positions, track["position"])
	}
	if !reflect.DeepEqual(uris, []any{"tidal://song/3", "tidal://song/1", "tidal://song/2", "tidal://song/1"}) {
		t.Error(uris)
	}
	if !reflect.DeepEqual(positions, []any{1, 2, 3, 4}) {
		t.Error(positions)
	}
	if tracksOf(result)[0]["duration"] != 203 {
		t.Error(tracksOf(result)[0]["duration"])
	}
	if result["complete"] != true || result["total"] != nil {
		t.Error(result["complete"], result["total"])
	}
}

func TestPlaylistResolve_test_unavailable_tracks_keep_their_place(t *testing.T) {
	page := map[string]any{"navigation": map[string]any{"info": map[string]any{"album": "Mixed"}, "lists": []any{map[string]any{"items": []any{
		tidalSong(1, "tidal"), tidalSong(2, "soundcloud"), map[string]any{"type": "song", "title": "No URI", "service": "tidal"}, tidalSong(3, "tidal")}}}}}
	result, _ := mustResolve(t, "https://tidal.com/playlist/"+tidalID, static(page))
	var available []any
	for _, track := range tracksOf(result) {
		available = append(available, track["available"])
	}
	if !reflect.DeepEqual(available, []any{true, false, false, true}) {
		t.Error(available)
	}
	if result["loaded"] != 4 || result["available"] != 2 {
		t.Error(result["loaded"], result["available"])
	}
	if !pycompat.Truthy(tracksOf(result)[1]["reason"]) {
		t.Error("no reason")
	}
}

func TestPlaylistResolve_test_missing_or_private_playlists(t *testing.T) {
	for _, page := range []any{map[string]any{"error": "No Result"}, map[string]any{"navigation": "nope"}, []any{}} {
		_, _, err := resolveLink(t, "https://tidal.com/playlist/"+tidalID, static(page))
		var pe *PlaylistError
		if !errors.As(err, &pe) || (pe.Code != "playlist_not_found" && pe.Code != "provider_unavailable") {
			t.Error(page, err)
		}
	}
	_, _, err := resolveLink(t, "https://music.youtube.com/playlist?list="+ytID, static(map[string]any{"navigation": map[string]any{"lists": []any{}}}))
	var pe *PlaylistError
	if !errors.As(err, &pe) || pe.Code != "playlist_not_found" || pe.Status != 404 {
		t.Error(err)
	}
}

func TestPlaylistResolve_test_spotify_without_a_browse_source_is_unsupported(t *testing.T) {
	_, _, err := resolveLink(t, "https://open.spotify.com/playlist/"+spotifyID, static(map[string]any{}))
	var pe *PlaylistError
	if !errors.As(err, &pe) || pe.Code != "provider_unavailable" {
		t.Error(err)
	}
}

func TestPlaylistResolve_test_empty_playlist(t *testing.T) {
	result, _ := mustResolve(t, "https://tidal.com/playlist/"+tidalID, static(map[string]any{"navigation": map[string]any{"info": map[string]any{"album": "Empty"}, "lists": []any{map[string]any{"items": []any{}}}}}))
	if len(tracksOf(result)) != 0 || result["loaded"] != 0 || result["complete"] != true {
		t.Error(result)
	}
}

func continuationStart(uri string) int {
	_, encoded, found := strings.Cut(uri, "@continuation:o=")
	if !found {
		return 0
	}
	var v map[string]any
	_ = json.Unmarshal([]byte(pycompat.Unquote(encoded)), &v)
	return int(v["next"].(float64))
}

func TestPlaylistResolve_test_youtube_pages_follow_continuations_in_order(t *testing.T) {
	pages := func(uri string) any {
		start := continuationStart(uri)
		return ytPage(uri, start, min(100, 230-start), 230, start+100 < 230)
	}
	result, calls := mustResolve(t, "https://music.youtube.com/playlist?list="+ytID, pages)
	if len(calls) != 3 || result["loaded"] != 230 {
		t.Fatal(len(calls), result["loaded"])
	}
	var titles []any
	for _, track := range tracksOf(result)[98:102] {
		titles = append(titles, track["title"])
	}
	if !reflect.DeepEqual(titles, []any{"Track 98", "Track 99", "Track 100", "Track 101"}) {
		t.Error(titles)
	}
	if result["total"] != 230 || result["complete"] != true || result["pages"] != 3 || result["title"] != "Deep House 2026" {
		t.Error(result["total"], result["complete"], result["pages"], result["title"])
	}
}

func TestPlaylistResolve_test_youtube_fewer_tracks_than_listed_is_partial(t *testing.T) {
	result, _ := mustResolve(t, "https://music.youtube.com/playlist?list="+ytID, static(ytPage("ytmusic/playlist@x", 0, 40, 1200, false)))
	if result["total"] != 1200 || result["loaded"] != 40 || result["complete"] != false || result["partialReason"] != "missing" {
		t.Error(result["total"], result["loaded"], result["complete"], result["partialReason"])
	}
}

func TestPlaylistResolve_test_repeated_continuation_stops_as_partial(t *testing.T) {
	result, calls := mustResolve(t, "https://music.youtube.com/playlist?list="+ytID, func(uri string) any {
		base, _, _ := strings.Cut(uri, "@continuation")
		return ytPage(base, 0, 10, 50, true)
	})
	if len(calls) != 2 || result["complete"] != false || result["partialReason"] != "loop" {
		t.Error(len(calls), result["complete"], result["partialReason"])
	}
}

func TestPlaylistResolve_test_page_and_track_limits(t *testing.T) {
	defer func(p, tr int) { MaxPages, MaxTracks = p, tr }(MaxPages, MaxTracks)
	n := 0
	endless := func(uri string) any {
		base, _, _ := strings.Cut(uri, "@continuation")
		if n > 0 {
			base += fmt.Sprintf("@continuation:o=%d", n)
		}
		page := ytPage(base, n*10, 10, 99999, true)
		n++
		return page
	}
	MaxPages = 4
	result, calls := mustResolve(t, "https://music.youtube.com/playlist?list="+ytID, endless)
	if len(calls) != 4 || result["partialReason"] != "limit" || result["complete"] != false {
		t.Error(len(calls), result["partialReason"], result["complete"])
	}
	MaxPages = 12
	var songs []any
	for i := 1; i < 30; i++ {
		songs = append(songs, tidalSong(i, "tidal"))
	}
	page := map[string]any{"navigation": map[string]any{"info": map[string]any{"album": "Huge"}, "lists": []any{map[string]any{"items": songs}}}}
	MaxTracks = 25
	result, _ = mustResolve(t, "https://tidal.com/playlist/"+tidalID, static(page))
	if result["loaded"] != 25 || result["partialReason"] != "limit" {
		t.Error(result["loaded"], result["partialReason"])
	}
}

func TestPlaylistResolve_test_failed_later_page_is_partial_not_complete(t *testing.T) {
	result, _ := mustResolve(t, "https://music.youtube.com/playlist?list="+ytID, func(uri string) any {
		if strings.Contains(uri, "@continuation") {
			return map[string]any{"error": "No Result"}
		}
		return ytPage(uri, 0, 100, 150, true)
	})
	if result["loaded"] != 100 || result["complete"] != false || result["partialReason"] != "page_failed" {
		t.Error(result["loaded"], result["complete"], result["partialReason"])
	}
}

func TestPlaylistResolve_browse_errors_propagate(t *testing.T) {
	boom := errors.New("volumio offline")
	p := parsed(t, "https://tidal.com/playlist/"+tidalID)
	_, err := Resolve(p, func(string, *int) (any, error) { return nil, boom }, entry, nil, nil)
	if !errors.Is(err, boom) {
		t.Error(err)
	}
}

// ---------------------------------------------------------------- TidalMixes (resolve-level parts)

func mixPage(start, count int, title string) map[string]any {
	items := []any{}
	for i := start; i < start+count; i++ {
		items = append(items, map[string]any{"album": fmt.Sprintf("Album %d", i), "albumart": fmt.Sprintf("https://resources.tidal.com/images/%d/640x640.jpg", i),
			"artist": fmt.Sprintf("Artist %d", i), "audioQuality": "LOSSLESS", "duration": float64(180 + i), "explicit": false,
			"favourite": false, "service": "tidal", "title": fmt.Sprintf("Track %d", i), "trackNumber": float64(i + 1), "trackType": "tidal",
			"track_number": float64(i + 1), "type": "song", "uri": fmt.Sprintf("tidal://song/%d", 191427534+i)})
	}
	return map[string]any{"navigation": map[string]any{"prev": map[string]any{"uri": "tidal://mymusic/mixes"},
		"info": map[string]any{"album": "", "albumart": "", "artist": "", "service": "tidal", "title": title,
			"type": "song", "uri": "tidal://mymusic/mixes/" + mixID},
		"lists": []any{map[string]any{"availableListViews": []any{"list"}, "kind": "track", "items": items}}}}
}

type call struct {
	uri    string
	offset *int
}

func resolveMix(t *testing.T, pages func(offset int) any) (map[string]any, []call, error) {
	t.Helper()
	var calls []call
	browse := func(uri string, offset *int) (any, error) {
		calls = append(calls, call{uri, offset})
		o := 0
		if offset != nil {
			o = *offset
		}
		return pages(o), nil
	}
	result, err := Resolve(parsed(t, "https://tidal.com/mix/"+mixID), browse, entry, nil, nil)
	return result, calls, err
}

func offsets(calls []call) []any {
	var out []any
	for _, c := range calls {
		if c.offset == nil {
			out = append(out, nil)
		} else {
			out = append(out, *c.offset)
		}
	}
	return out
}

func TestTidalMixes_test_mix_links(t *testing.T) {
	for _, text := range []string{"https://tidal.com/mix/" + mixID, "https://tidal.com/browse/mix/" + mixID + "?u",
		"https://listen.tidal.com/mix/" + mixID + "/", "tidal.com/mix/" + strings.ToUpper(mixID)} {
		if got := parsed(t, text); got != (Parsed{Provider: "tidal", ID: mixID, Kind: "mix"}) {
			t.Error(text, got)
		}
	}
}

func TestTidalMixes_test_mix_uri(t *testing.T) {
	tidal, _ := ByKey("tidal")
	if got := tidal.VolumioURI(mixID, "mix"); got != "tidal://mymusic/mixes/"+mixID {
		t.Error(got)
	}
	if got := tidal.VolumioURI(tidalID, "playlist"); got != "tidal://playlist/"+tidalID {
		t.Error(got)
	}
	if tidal.Label("mix") != "Tidal Mix" || tidal.Label("playlist") != "Tidal playlist" {
		t.Error(tidal.Label("mix"), tidal.Label("playlist"))
	}
}

func TestTidalMixes_test_resolves_a_mix_as_ordinary_tidal_tracks_in_order(t *testing.T) {
	result, calls, err := resolveMix(t, func(offset int) any {
		if offset == 0 {
			return mixPage(0, 100, "")
		}
		return mixPage(100, 0, "")
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(calls) != 2 || calls[0].uri != "tidal://mymusic/mixes/"+mixID || calls[1].uri != calls[0].uri || !reflect.DeepEqual(offsets(calls), []any{nil, 100}) {
		t.Error(calls)
	}
	if result["kind"] != "mix" || result["label"] != "Tidal Mix" || result["loaded"] != 100 || result["complete"] != true || result["pages"] != 1 {
		t.Error(result["kind"], result["label"], result["loaded"], result["complete"], result["pages"])
	}
	if result["title"] != "" { // shared mixes carry no name; none is invented
		t.Error(result["title"])
	}
	tracks := tracksOf(result)
	if tracks[0]["uri"] != "tidal://song/191427534" || tracks[1]["uri"] != "tidal://song/191427535" {
		t.Error(tracks[:2])
	}
	first := tracks[0]
	want := map[string]any{"service": "tidal", "source": "Tidal", "title": "Track 0", "artist": "Artist 0", "album": "Album 0", "duration": 180, "position": 1}
	for k, v := range want {
		if first[k] != v {
			t.Errorf("%s: %v want %v", k, first[k], v)
		}
	}
}

func TestTidalMixes_test_reads_further_pages_by_offset(t *testing.T) {
	result, calls, _ := resolveMix(t, func(offset int) any { return mixPage(offset, max(0, min(100, 230-offset)), "My Mix 1") })
	if !reflect.DeepEqual(offsets(calls), []any{nil, 100, 200, 230}) {
		t.Error(offsets(calls))
	}
	if result["loaded"] != 230 || result["pages"] != 3 || result["complete"] != true || result["title"] != "My Mix 1" {
		t.Error(result["loaded"], result["pages"], result["complete"], result["title"])
	}
	if tracksOf(result)[150]["title"] != "Track 150" {
		t.Error(tracksOf(result)[150])
	}
}

func TestTidalMixes_test_an_ignored_offset_stops_instead_of_repeating(t *testing.T) {
	result, calls, _ := resolveMix(t, func(int) any { return mixPage(0, 100, "") })
	if len(calls) != 2 || result["loaded"] != 100 {
		t.Error(len(calls), result["loaded"])
	}
}

func TestTidalMixes_test_failed_later_page_is_partial(t *testing.T) {
	result, _, _ := resolveMix(t, func(offset int) any {
		if offset == 0 {
			return mixPage(0, 100, "")
		}
		return map[string]any{"error": "No Result"}
	})
	if result["loaded"] != 100 || result["complete"] != false || result["partialReason"] != "page_failed" {
		t.Error(result["loaded"], result["complete"], result["partialReason"])
	}
}

func TestTidalMixes_test_missing_mix_says_mix(t *testing.T) {
	_, _, err := resolveMix(t, func(int) any { return map[string]any{"error": "No Result"} })
	var pe *PlaylistError
	if !errors.As(err, &pe) || pe.Code != "playlist_not_found" || !strings.Contains(pe.Message, "that mix") {
		t.Error(err)
	}
}

func TestTidalMixes_test_page_cap(t *testing.T) {
	defer func(p int) { MaxPages = p }(MaxPages)
	MaxPages = 2
	result, calls, _ := resolveMix(t, func(offset int) any { return mixPage(offset, 100, "") })
	if result["loaded"] != 200 || result["partialReason"] != "limit" || len(calls) != 2 {
		t.Error(result["loaded"], result["partialReason"], len(calls))
	}
}

// ---------------------------------------------------------------- fixed-endpoint fetches (fake transport, never the network)

type fakeTransport struct {
	requests []*http.Request
	respond  func(*http.Request) *http.Response
}

func (f *fakeTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	f.requests = append(f.requests, r)
	resp := f.respond(r)
	resp.Request = r
	return resp, nil
}

func reply(status int, body string, header http.Header) *http.Response {
	if header == nil {
		header = http.Header{}
	}
	return &http.Response{StatusCode: status, Header: header, Body: io.NopCloser(strings.NewReader(body))}
}

func withTransport(t *testing.T, f *fakeTransport) {
	old := HTTPClient
	HTTPClient = &http.Client{Transport: f, CheckRedirect: old.CheckRedirect}
	t.Cleanup(func() { HTTPClient = old })
}

func TestSoundCloudShareUsesOnlyTheFixedEndpointAndRefusesRedirects(t *testing.T) {
	f := &fakeTransport{respond: func(r *http.Request) *http.Response {
		return reply(200, `{"title":"Set","html":"<iframe src=\"https://w.soundcloud.com/player/?url=https%3A%2F%2Fapi.soundcloud.com%2Fplaylists%2F12345&amp;x=1\">"}`, nil)
	}}
	withTransport(t, f)
	id, data, err := SoundCloud{}.ResolveShare("artist/sets/name", "playlist")
	if err != nil || id != "12345" || data["title"] != "Set" {
		t.Fatal(id, data, err)
	}
	if got := f.requests[0].URL.String(); got != "https://soundcloud.com/oembed?format=json&url=https%3A%2F%2Fsoundcloud.com%2Fartist%2Fsets%2Fname" {
		t.Error(got)
	}
	f.respond = func(*http.Request) *http.Response {
		return reply(302, "", http.Header{"Location": {"http://169.254.169.254/"}})
	}
	_, _, err = SoundCloud{}.ResolveShare("artist/track", "track")
	var pe *PlaylistError
	if !errors.As(err, &pe) || pe.Code != "playlist_not_found" || pe.Status != 404 {
		t.Error(err)
	}
	if len(f.requests) != 2 {
		t.Error("redirect was followed", len(f.requests))
	}
}

func TestPublicMetadataReadsOgTitleAndFailsQuietly(t *testing.T) {
	f := &fakeTransport{respond: func(r *http.Request) *http.Response {
		return reply(200, `<meta property="og:title" content="Rock &amp; Roll">`, nil)
	}}
	withTransport(t, f)
	if got := PublicMetadata("tidal", "1", "track"); got["title"] != "Rock & Roll" {
		t.Error(got)
	}
	if f.requests[0].URL.String() != "https://tidal.com/track/1" {
		t.Error(f.requests[0].URL)
	}
	f.respond = func(*http.Request) *http.Response { return reply(500, "", nil) }
	if got := PublicMetadata("spotify", "x", "track"); len(got) != 0 {
		t.Error(got)
	}
	if got := PublicMetadata("soundcloud", "x", "track"); len(got) != 0 {
		t.Error(got)
	}
	f.respond = func(*http.Request) *http.Response { return reply(200, `{"title":"Video","author_name":"Artist"}`, nil) }
	got := PublicMetadata("ytmusic", "abcdefghijk", "track")
	if got["author_name"] != "Artist" {
		t.Error(got)
	}
	if u := f.requests[len(f.requests)-1].URL.String(); u != "https://www.youtube.com/oembed?url=https%3A%2F%2Fwww.youtube.com%2Fwatch%3Fv%3Dabcdefghijk&format=json" {
		t.Error(u)
	}
}

func TestYouTubeTrackURIMatchesPythonEncoding(t *testing.T) {
	// Expected values printed by playlists.py (json.dumps ensure_ascii + quote(safe='')).
	got := YouTubeMusic{}.VolumioTrackURI("abcdefghijk", "track", "Caf\u00e9 \"Live\" \U0001F3B5", "A")
	want := "ytmusic/video@explodeTrackData:o=%7B%22type%22%3A%22video%22%2C%22title%22%3A%22Caf%5Cu00e9%20%5C%22Live%5C%22%20%5Cud83c%5Cudfb5%22%2C%22artist%22%3A%22A%22%2C%22album%22%3A%22%22%2C%22albumart%22%3A%22%22%2C%22endpoint%22%3A%7B%22type%22%3A%22watch%22%2C%22payload%22%3A%7B%22videoId%22%3A%22abcdefghijk%22%7D%7D%7D"
	if got != want {
		t.Errorf("\n%s\n%s", got, want)
	}
	album, _ := YouTubeAlbumURI("MPREb_AjwAqo5hI0U", nil, nil)
	if album != "ytmusic/album@endpoints:o=%7B%22browse%22%3A%7B%22type%22%3A%22browse%22%2C%22payload%22%3A%7B%22browseId%22%3A%22MPREb_AjwAqo5hI0U%22%7D%2C%22pageType%22%3A%22MUSIC_PAGE_TYPE_ALBUM%22%7D%7D" {
		t.Error(album)
	}
}
