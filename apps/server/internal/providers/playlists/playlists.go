// Package playlists parses provider share links and resolves exact Volumio
// items without fetching pasted URLs. It is a port of playlists.py.
//
// Exported API:
//
//	const MaxInput                       // characters accepted in a pasted link
//	var MaxPages, MaxTracks              // paging limits (vars so tests can lower them)
//	type PlaylistError{Message, Code, Status}
//	type Parsed{Provider, ID, Kind, Album}   // result of ParseURL
//	type Provider interface               // Key/Name/Service/Hosts/Parse/VolumioURI/Label/...
//	type Tidal, YouTubeMusic, Spotify, SoundCloud  // concrete providers
//	var Providers []Provider; ByHost(host), ByKey(key)
//	var ShortLinks, Unsupported map[string]string
//	var HTTPClient *http.Client           // fixed-endpoint fetches; refuses redirects
//	func ParseURL(text any) (Parsed, error)      // never fetches anything
//	func PublicMetadata(provider, id, kind string) map[string]any
//	func YouTubeAlbumURI(id string, search SearchFunc, metadata MetadataFunc) (string, error)
//	func TrackPreview(provider, name string, entry map[string]any, id string) map[string]any
//	func Resolve(parsed Parsed, browse BrowseFunc, trackEntry TrackEntryFunc,
//	             search SearchFunc, metadata MetadataFunc) (map[string]any, error)
//
// Volumio browse JSON, track entries and the resolve/preview results are open
// JSON shapes and use map[string]any; Parsed is a fixed struct.
package playlists

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/nexdynamic/fair-play/internal/providers/internal/pycompat"
)

// MaxInput is the number of characters accepted in a pasted link.
const MaxInput = 2048

var (
	// MaxPages is the number of continuation pages followed per playlist.
	MaxPages = 12
	// MaxTracks is the number of tracks collected per playlist before stopping as partial.
	MaxTracks = 1000
)

// PlaylistError is a problem the person can act on, with a status and a
// stable code for the page.
type PlaylistError struct {
	Message string
	Code    string
	Status  int
}

func (e *PlaylistError) Error() string { return e.Message }

func fail(message string, codeStatus ...any) *PlaylistError {
	e := &PlaylistError{Message: message, Code: "invalid_url", Status: 400}
	if len(codeStatus) > 0 {
		e.Code = codeStatus[0].(string)
	}
	if len(codeStatus) > 1 {
		e.Status = codeStatus[1].(int)
	}
	return e
}

// Parsed is what ParseURL returns. Album is set only for Tidal album/track links.
type Parsed struct {
	Provider string `json:"provider"`
	ID       string `json:"id"`
	Kind     string `json:"kind"`
	Album    string `json:"album,omitempty"`
}

// ---------------------------------------------------------------- providers

// Provider is one music service whose share links Fair Play understands.
type Provider interface {
	Key() string     // stable id used by the page
	Name() string    // what people call the service
	Service() string // Volumio service name its tracks carry
	Hosts() []string
	// Parse returns (collection id, kind, album context) for a share URL.
	Parse(u pycompat.URL) (id, kind, album string, err error)
	VolumioURI(id, kind string) string
	// Label is what the collection is called on screen, e.g. "Tidal playlist".
	Label(kind string) string
	// PagesByOffset is true when Volumio pages this collection through browse offset/limit.
	PagesByOffset(kind string) bool
	// NextPage is the URI of the next page of this playlist, if Volumio offered one.
	NextPage(data map[string]any, uri string) string
	// Total is the track count the service reports, when it reports one.
	Total(info map[string]any) (int, bool)
	Title(info map[string]any) any
	// NotFound is true when Volumio answered but the playlist did not open.
	NotFound(data map[string]any) bool
}

type base struct {
	key, name, service string
	hosts              []string
}

func (b base) Key() string                            { return b.key }
func (b base) Name() string                           { return b.name }
func (b base) Service() string                        { return b.service }
func (b base) Hosts() []string                        { return append([]string(nil), b.hosts...) }
func (b base) Label(kind string) string               { return b.name + " " + kind }
func (b base) PagesByOffset(string) bool              { return false }
func (b base) NextPage(map[string]any, string) string { return "" }
func (b base) Total(map[string]any) (int, bool)       { return 0, false }
func (b base) Title(info map[string]any) any          { return pycompat.Or(info["title"], "") }
func (b base) NotFound(data map[string]any) bool {
	_, hasErr := data["error"]
	_, isMap := data["navigation"].(map[string]any)
	return hasErr || !isMap
}

func nonEmptyParts(path string) []string {
	var parts []string
	for _, p := range strings.Split(path, "/") {
		if p != "" {
			parts = append(parts, p)
		}
	}
	return parts
}

func full(pattern string) *regexp.Regexp { return regexp.MustCompile(`^(?:` + pattern + `)$`) }

var (
	tidalUUID  = full(`[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}`)
	tidalMixID = full(`[0-9a-fA-F]{30}`)
	tidalNum   = full(`[0-9]{1,18}`)
)

// Tidal handles tidal.com playlist, mix, album and track links.
type Tidal struct{ base }

func (Tidal) playlistID(u pycompat.URL) (string, error) {
	parts := nonEmptyParts(u.Path)
	if len(parts) > 0 && parts[0] == "browse" {
		parts = parts[1:]
	}
	if len(parts) == 2 && (parts[0] == "playlist" || parts[0] == "playlists") && tidalUUID.MatchString(parts[1]) {
		return strings.ToLower(parts[1]), nil
	}
	if len(parts) > 0 && (parts[0] == "playlist" || parts[0] == "playlists") {
		return "", fail("That Tidal playlist link is incomplete. Copy the link again from Share.")
	}
	return "", fail("That Tidal link isn’t a playlist or mix. Open it and use Share › Copy link.", "not_playlist")
}

func (t Tidal) Parse(u pycompat.URL) (string, string, string, error) {
	parts := nonEmptyParts(u.Path)
	if len(parts) > 0 && parts[0] == "browse" {
		parts = parts[1:]
	}
	if len(parts) == 4 && parts[0] == "album" && parts[2] == "track" {
		if tidalNum.MatchString(parts[1]) && tidalNum.MatchString(parts[3]) {
			return parts[3], "track", parts[1], nil
		}
	}
	if len(parts) == 2 && (parts[0] == "track" || parts[0] == "album") && tidalNum.MatchString(parts[1]) {
		return parts[1], parts[0], "", nil
	}
	if len(parts) > 0 && parts[0] == "mix" {
		if len(parts) == 2 && tidalMixID.MatchString(parts[1]) {
			return strings.ToLower(parts[1]), "mix", "", nil
		}
		return "", "", "", fail("That Tidal mix link is incomplete. Copy the link again from Share.")
	}
	id, err := t.playlistID(u)
	return id, "playlist", "", err
}

func (Tidal) VolumioURI(id, kind string) string {
	if kind == "mix" {
		return "tidal://mymusic/mixes/" + id
	}
	segment := kind
	if kind == "track" {
		segment = "song"
	}
	return "tidal://" + segment + "/" + id
}

func (t Tidal) Label(kind string) string {
	if kind == "mix" {
		return "Tidal Mix"
	}
	return t.base.Label(kind)
}

func (Tidal) PagesByOffset(kind string) bool { return kind == "mix" }

// Title: the Tidal plugin puts the playlist name in "album".
func (Tidal) Title(info map[string]any) any {
	return pycompat.Or(pycompat.Or(info["title"], info["album"]), "")
}

var (
	ytListID   = full(`[A-Za-z0-9_-]{12,64}`)
	ytAlbum    = full(`/browse/MPRE[A-Za-z0-9_-]{8,40}`)
	ytTrack    = full(`[A-Za-z0-9_-]{11}`)
	ytCount    = regexp.MustCompile(`([0-9,]+)` + pycompat.S + `+(?:tracks|songs|videos)\b`)
	ytBrowseID = full(`MPRE[A-Za-z0-9_-]{8,40}`)
	// Personal or generated lists that belong to whoever is signed in, not a public playlist.
	ytPersonal = map[string]bool{"LL": true, "WL": true, "LM": true, "RDMM": true, "RDAMVM": true, "RDEM": true, "RDTMAK": true}
)

const ytMoreIcon = "fa fa-arrow-circle-right"

// YouTubeMusic handles music.youtube.com / youtube.com / youtu.be links.
type YouTubeMusic struct{ base }

func (YouTubeMusic) playlistID(u pycompat.URL) (string, error) {
	path := strings.TrimRight(u.Path, "/")
	values := pycompat.ParseQS(u.Query)["list"]
	if path != "/playlist" {
		if len(values) > 0 {
			return "", fail("That link plays a video from a playlist. Open the playlist itself and copy its link.", "not_playlist")
		}
		return "", fail("That YouTube link isn’t a playlist. Open the playlist and copy its link.", "not_playlist")
	}
	id := ""
	if len(values) == 1 {
		id = values[0]
	}
	if ytPersonal[id] || (strings.HasPrefix(id, "RD") && !strings.HasPrefix(id, "RDCLAK")) {
		return "", fail("That’s a personal mix, not a public playlist. Choose a playlist you can share.", "not_playlist")
	}
	if !ytListID.MatchString(id) {
		return "", fail("That playlist link is missing its playlist ID. Copy the link again.")
	}
	return id, nil
}

func (y YouTubeMusic) Parse(u pycompat.URL) (string, string, string, error) {
	path := strings.TrimRight(u.Path, "/")
	if ytAlbum.MatchString(path) {
		return path[strings.LastIndex(path, "/")+1:], "album", "", nil
	}
	var track string
	switch {
	case path == "/watch":
		if values := pycompat.ParseQS(u.Query)["v"]; len(values) == 1 {
			track = values[0]
		}
	case u.Hostname() == "youtu.be":
		if len(path) > 0 {
			track = path[1:]
		}
	case strings.HasPrefix(path, "/shorts/") || strings.HasPrefix(path, "/live/"):
		track = path[strings.LastIndex(path, "/")+1:]
	default:
		id, err := y.playlistID(u)
		return id, "playlist", "", err
	}
	if !ytTrack.MatchString(track) {
		return "", "", "", fail("Copy the full YouTube track link again.", "not_playlist")
	}
	return track, "track", "", nil
}

func (y YouTubeMusic) VolumioURI(id, kind string) string { return y.VolumioTrackURI(id, kind, "", "") }

// VolumioTrackURI is volumio_uri(id, kind, title=..., artist=...): the plugin's
// own view encoding (ViewHelper.constructUriSegmentFromView). "watch" carries
// no params, as PlaylistViewHandler removes them to keep playlist order.
func (YouTubeMusic) VolumioTrackURI(id, kind, title, artist string) string {
	if kind == "track" {
		if title == "" {
			title = "YouTube Music track " + id
		}
		track := pycompat.O("type", "video", "title", title, "artist", artist, "album", "", "albumart", "",
			"endpoint", pycompat.O("type", "watch", "payload", pycompat.O("videoId", id)))
		return "ytmusic/video@explodeTrackData:o=" + pycompat.Quote(pycompat.Dumps(track), "")
	}
	endpoints := pycompat.O(
		"browse", pycompat.O("type", "browse", "payload", pycompat.O("browseId", "VL"+id), "pageType", "MUSIC_PAGE_TYPE_PLAYLIST"),
		"watch", pycompat.O("type", "watch", "payload", pycompat.O("playlistId", id)),
	)
	return "ytmusic/playlist@endpoints:o=" + pycompat.Quote(pycompat.Dumps(endpoints), "")
}

func groups(data map[string]any) []any {
	return pycompat.List(pycompat.Get(data["navigation"], "lists", []any{}))
}

func items(group any) []any { return pycompat.List(pycompat.Get(group, "items", []any{})) }

func (YouTubeMusic) NextPage(data map[string]any, uri string) string {
	base, _, _ := strings.Cut(uri, "@continuation:o=")
	for _, group := range groups(data) {
		for _, raw := range items(group) {
			item := pycompat.Map(raw)
			if item == nil {
				continue
			}
			more := pycompat.Str(pycompat.Get(item, "uri", ""))
			if item["icon"] == ytMoreIcon && item["service"] == "ytmusic" && strings.HasPrefix(more, base+"@continuation:o=") {
				return more
			}
		}
	}
	return ""
}

// Total parses e.g. "Playlist • 2026 • 61M views • 169 tracks • 8 hours, 17 minutes".
func (YouTubeMusic) Total(info map[string]any) (int, bool) {
	for _, field := range []string{"duration", "artist", "album"} {
		m := ytCount.FindStringSubmatch(pycompat.Str(pycompat.Or(info[field], "")))
		if m != nil {
			n, err := pycompat.Int(strings.ReplaceAll(m[1], ",", ""))
			if err == nil {
				return int(n), true
			}
		}
	}
	return 0, false
}

func (y YouTubeMusic) NotFound(data map[string]any) bool {
	return y.base.NotFound(data) || !pycompat.Truthy(pycompat.Map(data["navigation"])["info"])
}

var (
	spotifyIDPattern = full(`[A-Za-z0-9]{22}`)
	spotifyIntl      = full(`intl-[a-z]{2}(?:-[A-Za-z]{2})?`)
	spotifyURI       = full(`spotify:(?:user:[^:` + pycompat.SpaceClass + `]{1,64}:)?playlist:([A-Za-z0-9]{22})`)
	spotifyItem      = full(`spotify:(track|album):([A-Za-z0-9]{22})`)
)

// Spotify handles open.spotify.com links and spotify: URIs.
type Spotify struct{ base }

func (Spotify) playlistID(u pycompat.URL) (string, error) {
	parts := nonEmptyParts(u.Path)
	if len(parts) > 0 && spotifyIntl.MatchString(parts[0]) {
		parts = parts[1:]
	}
	if len(parts) > 0 && parts[0] == "embed" {
		parts = parts[1:]
	}
	if len(parts) == 4 && parts[0] == "user" && parts[2] == "playlist" {
		parts = parts[2:]
	}
	if len(parts) == 2 && parts[0] == "playlist" {
		if spotifyIDPattern.MatchString(parts[1]) {
			return parts[1], nil
		}
		return "", fail("That Spotify playlist link is incomplete. Copy the link again from Share.")
	}
	return "", fail("That Spotify link isn’t a playlist. Open the playlist and use Share › Copy link.", "not_playlist")
}

func (s Spotify) Parse(u pycompat.URL) (string, string, string, error) {
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(parts) > 0 && spotifyIntl.MatchString(parts[0]) {
		parts = parts[1:]
	}
	if len(parts) > 0 && parts[0] == "embed" {
		parts = parts[1:]
	}
	if len(parts) == 2 && (parts[0] == "track" || parts[0] == "album") && spotifyIDPattern.MatchString(parts[1]) {
		return parts[1], parts[0], "", nil
	}
	id, err := s.playlistID(u)
	return id, "playlist", "", err
}

// URIID reads Spotify's own share URI: spotify:playlist:<id> (or the older
// spotify:user:<u>:playlist:<id>). It returns "" when text is neither.
func (Spotify) URIID(text string) string {
	if m := spotifyURI.FindStringSubmatch(text); m != nil {
		return m[1]
	}
	return ""
}

func (Spotify) VolumioURI(id, kind string) string { return "spotify:" + kind + ":" + id }

func (s Spotify) NotFound(data map[string]any) bool {
	return s.base.NotFound(data) || !pycompat.Truthy(pycompat.Map(data["navigation"])["lists"])
}

var (
	soundCloudPart = full(`[A-Za-z0-9_-]{1,120}`)
)

// SoundCloud handles soundcloud.com track and set links.
type SoundCloud struct{ base }

func (SoundCloud) Parse(u pycompat.URL) (string, string, string, error) {
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	kind := "track"
	if len(parts) == 3 && parts[1] == "sets" {
		kind = "playlist"
	}
	want := 2
	if kind == "playlist" {
		want = 3
	}
	bad := len(parts) != want
	for _, p := range parts {
		if !soundCloudPart.MatchString(p) {
			bad = true
		}
	}
	if bad {
		return "", "", "", fail("Copy a full SoundCloud track or set link.", "not_playlist")
	}
	return strings.Join(parts, "/"), kind, "", nil
}

// ResolveShare asks SoundCloud's fixed public oEmbed endpoint for the numeric
// id. Only that endpoint is fetched: never the submitted URL, redirects, or the
// iframe returned by SoundCloud.
func (SoundCloud) ResolveShare(path, kind string) (string, map[string]any, error) {
	query := pycompat.URLEncode([2]string{"format", "json"}, [2]string{"url", "https://soundcloud.com/" + path})
	if body, err := fetch("https://soundcloud.com/oembed?"+query, 5*time.Second, 128*1024); err == nil {
		var decoded any
		if json.Unmarshal(body, &decoded) == nil {
			if data, ok := decoded.(map[string]any); ok {
				expected := "playlists"
				if kind == "track" {
					expected = "tracks"
				}
				re := regexp.MustCompile(`https?://api\.soundcloud\.com/` + expected + `/([0-9]+)(?:[^0-9]|$)`)
				if m := re.FindStringSubmatch(pycompat.Unquote(html.UnescapeString(pycompat.Str(pycompat.Get(data, "html", ""))))); m != nil {
					return m[1], data, nil
				}
			}
		}
	}
	return "", nil, fail("SoundCloud couldn’t open that public track or set.", "playlist_not_found", 404)
}

func (SoundCloud) VolumioURI(id, kind string) string {
	if kind == "track" {
		return "soundcloud/track@trackId=" + id
	}
	return "soundcloud/playlists@playlistId=" + id
}

// Providers lists every importable provider.
var Providers = []Provider{
	Tidal{base{"tidal", "Tidal", "tidal", []string{"tidal.com", "www.tidal.com", "listen.tidal.com", "embed.tidal.com"}}},
	YouTubeMusic{base{"ytmusic", "YouTube Music", "ytmusic", []string{"music.youtube.com", "youtube.com", "www.youtube.com", "m.youtube.com", "youtu.be"}}},
	Spotify{base{"spotify", "Spotify", "spop", []string{"open.spotify.com", "play.spotify.com"}}},
	SoundCloud{base{"soundcloud", "SoundCloud", "soundcloud", []string{"soundcloud.com", "www.soundcloud.com", "m.soundcloud.com"}}},
}

var byHost, byKey = func() (map[string]Provider, map[string]Provider) {
	hosts, keys := map[string]Provider{}, map[string]Provider{}
	for _, p := range Providers {
		keys[p.Key()] = p
		for _, h := range p.Hosts() {
			hosts[h] = p
		}
	}
	return hosts, keys
}()

// ByHost is BY_HOST[host]; ok is false for an unknown host.
func ByHost(host string) (Provider, bool) { p, ok := byHost[host]; return p, ok }

// ByKey is BY_KEY[key]; ok is false for an unknown key.
func ByKey(key string) (Provider, bool) { p, ok := byKey[key]; return p, ok }

// ShortLinks are recognised but deliberately not importable: say why instead of "not a link".
var ShortLinks = map[string]string{"spotify.link": "Spotify", "spoti.fi": "Spotify", "link.tidal.com": "Tidal",
	"on.soundcloud.com": "SoundCloud"}

// Unsupported are known services that cannot be imported.
var Unsupported = map[string]string{"music.apple.com": "Apple Music", "deezer.com": "Deezer", "www.deezer.com": "Deezer"}

var (
	pySpace   = regexp.MustCompile(pycompat.S)
	looksHost = regexp.MustCompile(`(?i)^[a-z0-9.-]+\.[a-z]{2,}(?:[/?#]|$)`)
)

// ParseURL turns pasted text into a Parsed link. It never fetches anything.
// text is `any` because the Python accepted any JSON value from the request.
func ParseURL(value any) (Parsed, error) {
	text, ok := value.(string)
	if !ok {
		return Parsed{}, fail("Paste a music link.")
	}
	text = pycompat.Strip(text)
	if text == "" {
		return Parsed{}, fail("Paste a music link.")
	}
	if pycompat.Len(text) > MaxInput {
		return Parsed{}, fail("That music link is too long.")
	}
	lower := strings.ToLower(text)
	if pySpace.MatchString(text) {
		if strings.Contains(text, "://") || strings.HasPrefix(lower, "spotify:") {
			return Parsed{}, fail("Paste one music link on its own.")
		}
		return Parsed{}, fail("That doesn’t look like a link. Paste the playlist’s share link.")
	}
	if strings.HasPrefix(lower, "spotify:") {
		if m := spotifyItem.FindStringSubmatch(text); m != nil {
			return Parsed{Provider: "spotify", ID: m[2], Kind: m[1]}, nil
		}
		id := Spotify{}.URIID(text)
		if id == "" {
			return Parsed{}, fail("That Spotify link isn’t a playlist.", "not_playlist")
		}
		return Parsed{Provider: "spotify", ID: id, Kind: "playlist"}, nil
	}
	if !strings.Contains(text, "://") {
		if !looksHost.MatchString(text) {
			return Parsed{}, fail("That doesn’t look like a link. Paste the playlist’s share link.")
		}
		text = "https://" + text
	}
	invalid := "That link isn’t valid. Copy it again from the app’s Share menu."
	u, err := pycompat.SplitURL(text)
	if err != nil {
		return Parsed{}, fail(invalid)
	}
	port, hasPort, err := u.Port()
	if err != nil {
		return Parsed{}, fail(invalid)
	}
	if u.Scheme != "https" && u.Scheme != "http" {
		return Parsed{}, fail("Paste a web link that starts with https://.")
	}
	host := strings.ToLower(strings.TrimRight(u.Hostname(), "."))
	_, hasUser, _, hasPassword := u.Userinfo()
	if hasUser || hasPassword || (hasPort && port != 80 && port != 443) || host == "" {
		return Parsed{}, fail(invalid)
	}
	if name, ok := ShortLinks[host]; ok {
		return Parsed{}, fail(fmt.Sprintf("Short %s links can’t be opened here. Open it in your browser and paste the full address.", name), "short_link")
	}
	if name, ok := Unsupported[host]; ok {
		return Parsed{}, fail(fmt.Sprintf("%s playlists can’t be imported. Paste a Tidal or YouTube Music playlist.", name), "unsupported_provider")
	}
	provider, ok := byHost[host]
	if !ok {
		return Parsed{}, fail("That link is from a source Fair Play cannot open.", "unsupported_provider")
	}
	id, kind, album, err := provider.Parse(u)
	if err != nil {
		return Parsed{}, err
	}
	result := Parsed{Provider: provider.Key(), ID: id, Kind: kind, Album: album}
	if provider.Key() == "ytmusic" && kind == "playlist" && strings.HasPrefix(id, "OLAK5uy_") {
		result.Kind = "album"
	}
	return result, nil
}

// ---------------------------------------------------------------- fetching

// HTTPClient performs the fixed-endpoint metadata fetches. It refuses
// redirects; tests replace its Transport with a loopback fake.
var HTTPClient = &http.Client{
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

var errFetch = errors.New("playlists: fetch failed")

// fetch is urllib's opener.open(url, timeout).read(limit): any non-2xx answer
// (including an unfollowed redirect) is an error.
func fetch(url string, timeout time.Duration, limit int64) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := HTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, errFetch
	}
	return io.ReadAll(io.LimitReader(resp.Body, limit))
}

var ogTitle = regexp.MustCompile(`<meta property="og:title" content="([^"]{1,500})"`)

// PublicMetadata returns an optional title from provider-owned, fixed HTTPS
// endpoints. It returns an empty map on any failure.
func PublicMetadata(provider, id, kind string) map[string]any {
	var url string
	switch {
	case provider == "ytmusic" && kind == "album":
		url = "https://music.youtube.com/playlist?" + pycompat.URLEncode([2]string{"list", id})
	case provider == "ytmusic":
		watch := "https://www.youtube.com/watch?" + pycompat.URLEncode([2]string{"v", id})
		url = "https://www.youtube.com/oembed?" + pycompat.URLEncode([2]string{"url", watch}, [2]string{"format", "json"})
	case provider == "tidal":
		url = "https://tidal.com/track/" + id
	case provider == "spotify":
		url = "https://open.spotify.com/track/" + id
	default:
		return map[string]any{}
	}
	body, err := fetch(url, 4*time.Second, 512*1024)
	if err != nil {
		return map[string]any{}
	}
	text := strings.ToValidUTF8(string(body), "�")
	if provider == "ytmusic" && kind == "track" {
		var data any
		if json.Unmarshal([]byte(text), &data) != nil {
			return map[string]any{}
		}
		if m, ok := data.(map[string]any); ok {
			return m
		}
		return map[string]any{}
	}
	if m := ogTitle.FindStringSubmatch(text); m != nil {
		return map[string]any{"title": html.UnescapeString(m[1])}
	}
	return map[string]any{}
}

// BrowseFunc returns Volumio's browse JSON for uri. A nil offset is a plain
// browse; otherwise it asks for the page starting there. Errors propagate
// unchanged out of Resolve.
type BrowseFunc func(uri string, offset *int) (any, error)

// TrackEntryFunc turns one Volumio item into a Fair Play track, or nil when it isn't one.
type TrackEntryFunc func(item map[string]any) map[string]any

// SearchFunc searches the provider for a title and returns Volumio browse JSON.
type SearchFunc func(title string) (map[string]any, error)

// MetadataFunc is PublicMetadata's signature.
type MetadataFunc func(provider, id, kind string) map[string]any

// YouTubeAlbumURI turns a YouTube Music album id (MPRE… browse id, or an
// OLAK5uy_ playlist id matched through search) into a Volumio album URI.
func YouTubeAlbumURI(id string, search SearchFunc, metadata MetadataFunc) (string, error) {
	if strings.HasPrefix(id, "MPRE") {
		browse := pycompat.O("type", "browse", "payload", pycompat.O("browseId", id), "pageType", "MUSIC_PAGE_TYPE_ALBUM")
		return "ytmusic/album@endpoints:o=" + pycompat.Quote(pycompat.Dumps(pycompat.O("browse", browse)), ""), nil
	}
	var title any
	if metadata != nil && search != nil {
		title = metadata("ytmusic", id, "album")["title"]
	}
	if t, ok := title.(string); ok && pycompat.Strip(t) != "" {
		data, err := search(pycompat.Trunc(pycompat.Strip(t), 120))
		if err != nil {
			return "", err
		}
		const marker = "album@endpoints:o="
		for _, group := range pycompat.List(pycompat.Get(pycompat.Get(data, "navigation", map[string]any{}), "lists", []any{})) {
			for _, raw := range items(group) {
				row := pycompat.Map(raw)
				uri := pycompat.Str(pycompat.Get(row, "uri", ""))
				if pycompat.Get(row, "service", nil) != "ytmusic" || !strings.Contains(uri, marker) {
					continue
				}
				var endpoints any
				_, encoded, _ := strings.Cut(uri, marker)
				if json.Unmarshal([]byte(pycompat.Unquote(encoded)), &endpoints) != nil {
					continue
				}
				watch, ok1 := pycompat.Get(pycompat.Get(pycompat.Get(endpoints, "watch", nil), "payload", nil), "playlistId", nil).(string)
				browseID, ok2 := pycompat.Get(pycompat.Get(pycompat.Get(endpoints, "browse", nil), "payload", nil), "browseId", nil).(string)
				if ok1 && ok2 && watch == id && ytBrowseID.MatchString(browseID) {
					return YouTubeAlbumURI(browseID, search, metadata)
				}
			}
		}
	}
	return "", fail("YouTube Music couldn’t match that shared album. Try its full browse link or search its title.",
		"playlist_not_found", 404)
}

// ---------------------------------------------------------------- retrieval

// markAvailable sets "available" on a track entry. An entry from a source
// that is switched off (marked unavailable) keeps its details, so it can
// still join the library, but can't be queued.
func markAvailable(track map[string]any) map[string]any {
	if track["unavailable"] == true {
		delete(track, "unavailable")
		track["available"], track["reason"] = false, "Switched off for now."
		return track
	}
	track["available"] = true
	return track
}

// importable counts the tracks that can join the library: every one with a
// URI, playable now or not.
func importable(tracks []map[string]any) int {
	n := 0
	for _, track := range tracks {
		if uri, _ := track["uri"].(string); uri != "" {
			n++
		}
	}
	return n
}

// TrackPreview wraps one track entry as a single-track preview.
func TrackPreview(provider, name string, entry map[string]any, id string) map[string]any {
	track := markAvailable(pycompat.Copy(entry))
	track["position"] = 1
	albumart, ok := entry["albumart"]
	if !ok {
		albumart = ""
	}
	available := 0
	if track["available"] == true {
		available = 1
	}
	return map[string]any{"provider": provider, "providerName": name, "service": entry["service"],
		"kind": "track", "label": name + " track", "id": id,
		"uri": entry["uri"], "title": entry["title"], "albumart": albumart,
		"tracks": []map[string]any{track}, "loaded": 1, "available": available, "importable": 1,
		"total": 1, "pages": 1, "complete": true, "partialReason": nil}
}

// Resolve reads the whole playlist through Volumio, in order. browse and
// trackEntry come from the server so this package stays free of Volumio HTTP
// and storage; search and metadata may be nil.
func Resolve(parsed Parsed, browse BrowseFunc, trackEntry TrackEntryFunc, search SearchFunc, metadata MetadataFunc) (map[string]any, error) {
	provider, ok := byKey[parsed.Provider]
	if !ok {
		return nil, fmt.Errorf("playlists: unknown provider %q", parsed.Provider)
	}
	kind := parsed.Kind
	if kind == "" {
		kind = "playlist"
	}
	noun := kind
	id := parsed.ID
	var details map[string]any
	if sc, ok := provider.(SoundCloud); ok {
		var err error
		if id, details, err = sc.ResolveShare(id, kind); err != nil {
			return nil, err
		}
	}
	var uri string
	if provider.Key() == "ytmusic" && kind == "album" {
		var err error
		if uri, err = YouTubeAlbumURI(id, search, metadata); err != nil {
			return nil, err
		}
	} else {
		uri = provider.VolumioURI(id, kind)
	}
	if kind == "track" {
		var item map[string]any
		if parsed.Album != "" {
			raw, err := browse("tidal://album/"+parsed.Album, nil)
			if err != nil {
				return nil, err
			}
			data := pycompat.Map(raw)
		search:
			for _, group := range pycompat.List(pycompat.Get(pycompat.Get(data, "navigation", map[string]any{}), "lists", []any{})) {
				for _, row := range items(group) {
					if r := pycompat.Map(row); r != nil && r["uri"] == uri {
						item = r
						break search
					}
				}
			}
		}
		if item == nil {
			if len(details) == 0 && metadata != nil {
				details = metadata(provider.Key(), id, kind)
			}
			title := pycompat.Trunc(pycompat.Str(pycompat.Or(details["title"], provider.Name()+" track "+id)), 300)
			artist := pycompat.Trunc(pycompat.Str(pycompat.Or(details["author_name"], "")), 300)
			if yt, ok := provider.(YouTubeMusic); ok {
				uri = yt.VolumioTrackURI(id, kind, title, artist)
			}
			item = map[string]any{"uri": uri, "service": provider.Service(), "title": title,
				"artist": artist, "albumart": details["thumbnail_url"]}
		}
		entry := trackEntry(item)
		if len(entry) == 0 {
			return nil, fail("That track can’t be played on this player.", "provider_unavailable", 502)
		}
		return TrackPreview(provider.Key(), provider.Name(), entry, id), nil
	}
	raw, err := browse(uri, nil)
	if err != nil {
		return nil, err
	}
	first, isMap := raw.(map[string]any)
	if !isMap || (provider.Key() == "spotify" && len(first) == 0) {
		return nil, fail("Spotify collections can’t be opened on this player: Volumio’s Spotify plugin isn’t set up "+
			"for browsing.", "provider_unavailable", 502)
	}
	if provider.NotFound(first) {
		return nil, fail(fmt.Sprintf("%s couldn’t open that %s. It may be private or deleted, or the player may need "+
			"signing in to %s again.", provider.Name(), noun, provider.Name()), "playlist_not_found", 404)
	}
	info := pycompat.Map(first["navigation"].(map[string]any)["info"])
	if info == nil {
		info = map[string]any{}
	}
	tracks := []map[string]any{}
	unavailable, pages, seen := 0, 1, map[string]bool{uri: true}
	var reason any
	pageURI, data := uri, first
	byOffset := provider.PagesByOffset(kind)
	var previousPage []any
	hasPrevious := false
	for {
		var page []map[string]any
		for _, group := range pycompat.List(pycompat.Get(data["navigation"], "lists", []any{})) {
			for _, rawItem := range items(group) {
				item, ok := rawItem.(map[string]any)
				if !ok {
					continue
				}
				switch item["type"] {
				case "song", "track", "video": // not "More" links, headings
					page = append(page, item)
				}
			}
		}
		if byOffset {
			// Paging by offset ends at an empty page. A page identical to the last one means
			// the plugin ignored the offset, so there is nothing further to read.
			pageURIs := make([]any, len(page))
			for i, item := range page {
				pageURIs[i] = item["uri"]
			}
			if len(page) == 0 || (hasPrevious && pycompat.Equal(pageURIs, previousPage)) {
				if pages > 1 {
					pages-- // the closing page added nothing
				}
				break
			}
			previousPage, hasPrevious = pageURIs, true
		}
		for _, item := range page {
			entry := trackEntry(item)
			position := len(tracks) + 1
			if entry == nil {
				unavailable++
				tracks = append(tracks, map[string]any{"position": position, "available": false,
					"title":  pycompat.Trunc(pycompat.Str(pycompat.Or(pycompat.Or(item["title"], item["name"]), "")), 300),
					"reason": "Can’t be played on this player."})
			} else {
				track := markAvailable(pycompat.Copy(entry))
				track["position"] = position
				if track["available"] == false {
					unavailable++
				}
				tracks = append(tracks, track)
			}
			if len(tracks) >= MaxTracks {
				reason = "limit"
				break
			}
		}
		if reason != nil {
			break
		}
		var next any
		if byOffset {
			if pages >= MaxPages {
				reason = "limit"
				break
			}
			offset := len(tracks)
			if next, err = browse(uri, &offset); err != nil {
				return nil, err
			}
		} else {
			nextURI := provider.NextPage(data, pageURI)
			if nextURI == "" {
				break
			}
			if seen[nextURI] {
				reason = "loop"
				break
			}
			if pages >= MaxPages {
				reason = "limit"
				break
			}
			seen[nextURI] = true
			if next, err = browse(nextURI, nil); err != nil {
				return nil, err
			}
			pageURI = nextURI
		}
		nextMap, ok := next.(map[string]any)
		_, hasError := nextMap["error"]
		if _, navOK := nextMap["navigation"].(map[string]any); !ok || hasError || !navOK {
			reason = "page_failed"
			break
		}
		data = nextMap
		pages++
	}
	var total any
	if n, ok := provider.Total(info); ok {
		total = n
		if reason == nil && len(tracks) < n {
			reason = "missing" // the service lists more than it returned, usually unavailable tracks
		}
	}
	albumart := pycompat.Or(info["albumart"], "")
	return map[string]any{"provider": provider.Key(), "providerName": provider.Name(), "service": provider.Service(),
		"kind": kind, "label": provider.Label(kind), "id": parsed.ID, "uri": uri,
		"title":    pycompat.Trunc(pycompat.Str(provider.Title(info)), 300),
		"albumart": albumart, "tracks": tracks, "loaded": len(tracks),
		"available": len(tracks) - unavailable, "importable": importable(tracks), "total": total, "pages": pages,
		"complete": reason == nil, "partialReason": reason}, nil
}
