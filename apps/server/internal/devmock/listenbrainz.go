package devmock

import (
	"encoding/json"
	"hash/fnv"
	"net/http"
	"strings"
	"sync"
)

// brainzGenres are made-up MusicBrainz tags, picked per artist: the release
// group carries the specific ones, the artist the broad ones, and noise is
// mixed in the way MusicBrainz users add it.
var brainzGenres = []struct{ group, artist, noise []string }{
	{[]string{"deep house"}, []string{"house", "electronic"}, []string{"british"}},
	{[]string{"jazz house", "nu jazz"}, []string{"jazz"}, []string{"chill"}},
	{nil, []string{"psychedelic rock", "rock"}, []string{"60s"}},
	{[]string{"neo soul"}, []string{"soul", "contemporary r&b"}, []string{"female vocalists"}},
	{[]string{"liquid funk"}, []string{"drum and bass"}, []string{"uk"}},
	{nil, []string{"ambient", "downtempo"}, nil},
	{[]string{"indie rock"}, []string{"indie", "alternative rock"}, []string{"guitar"}},
}

func brainzPick(artist string) int {
	h := fnv.New32a()
	_, _ = h.Write([]byte(strings.ToLower(artist)))
	return int(h.Sum32()) % len(brainzGenres)
}

// brainzID makes a stable, UUID-shaped identifier.
func brainzID(kind, name string) string {
	h := fnv.New64a()
	_, _ = h.Write([]byte(kind + "\x00" + strings.ToLower(name)))
	sum := h.Sum64()
	const hex = "0123456789abcdef"
	out := make([]byte, 32)
	for i := range out {
		out[i] = hex[(sum>>(uint(i%16)*4))&0xf]
	}
	return string(out[:8]) + "-" + string(out[8:12]) + "-" + string(out[12:16]) + "-" + string(out[16:20]) + "-" + string(out[20:])
}

// ListenBrainz is a stand-in for ListenBrainz's metadata API: batch lookup and
// recording metadata with tags. Titles or artists containing "unknown" are not
// found. It requires a token and reports a generous rate-limit window.
type ListenBrainz struct {
	mu         sync.Mutex
	recordings map[string]map[string]any
	Requests   int
}

func (l *ListenBrainz) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.Requests++
	if l.recordings == nil {
		l.recordings = map[string]map[string]any{}
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-RateLimit-Limit", "30")
	w.Header().Set("X-RateLimit-Remaining", "29")
	w.Header().Set("X-RateLimit-Reset-In", "10")
	if !strings.HasPrefix(r.Header.Get("Authorization"), "Token ") {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"code":401,"error":"You need to provide an Authorization header."}`))
		return
	}
	path := r.URL.Path[strings.Index(r.URL.Path, "/1/metadata/"):]
	switch {
	case path == "/1/metadata/lookup/" && r.Method == http.MethodGet:
		// The single lookup's fuzzy matching finds nothing more in the stand-in.
		_, _ = w.Write([]byte(`{}`))
	case path == "/1/metadata/lookup/" && r.Method == http.MethodPost:
		var body struct {
			Recordings []struct {
				Artist  string `json:"artist_name"`
				Title   string `json:"recording_name"`
				Release string `json:"release_name"`
			} `json:"recordings"`
		}
		if json.NewDecoder(r.Body).Decode(&body) != nil || len(body.Recordings) == 0 || len(body.Recordings) > 50 {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		out := []map[string]any{}
		for i, item := range body.Recordings {
			result := map[string]any{"index": i, "artist_name_arg": item.Artist, "recording_name_arg": item.Title, "release_name_arg": item.Release}
			if !strings.Contains(strings.ToLower(item.Artist+item.Title), "unknown") {
				recording, artist := brainzID("recording", item.Artist+"\x00"+item.Title), brainzID("artist", item.Artist)
				pick := brainzGenres[brainzPick(item.Artist)]
				tags := func(names []string, base int, extra map[string]any) []map[string]any {
					list := []map[string]any{}
					for n, name := range names {
						tag := map[string]any{"tag": name, "count": base - n}
						for k, v := range extra {
							tag[k] = v
						}
						list = append(list, tag)
					}
					return list
				}
				release := item.Release
				if release == "" {
					release = item.Title
				}
				l.recordings[recording] = map[string]any{
					"recording": map[string]any{"rels": []any{}},
					"release":   map[string]any{"name": release, "mbid": brainzID("release", release)},
					"tag": map[string]any{
						"recording":     tags(pick.noise, 1, nil),
						"release_group": tags(pick.group, 5, nil),
						"artist":        tags(pick.artist, 9, map[string]any{"artist_mbid": artist}),
					},
				}
				result["recording_mbid"], result["recording_name"], result["artist_credit_name"] = recording, item.Title, item.Artist
				result["artist_mbids"], result["release_name"], result["release_mbid"] = []string{artist}, release, brainzID("release", release)
			}
			out = append(out, result)
		}
		_ = json.NewEncoder(w).Encode(out)
	case path == "/1/metadata/recording/" && r.Method == http.MethodPost:
		var body struct {
			MBIDs []string `json:"recording_mbids"`
		}
		if json.NewDecoder(r.Body).Decode(&body) != nil || len(body.MBIDs) == 0 {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		out := map[string]any{}
		for _, mbid := range body.MBIDs {
			if data, ok := l.recordings[mbid]; ok {
				out[mbid] = data
			}
		}
		_ = json.NewEncoder(w).Encode(out)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}
