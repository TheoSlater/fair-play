package devmock

import (
	"encoding/json"
	"hash/fnv"
	"net/http"
	"strings"
)

// lastFMTags are made-up crowd tags, picked per artist, the way Last.fm mixes
// genres with noise ("seen live", decades).
var lastFMTags = [][]string{
	{"deep house", "house", "electronic", "seen live"},
	{"jazz", "nu jazz", "jazz house", "chill"},
	{"psychedelic rock", "psych", "rock", "60s"},
	{"soul", "neo-soul", "rnb", "female vocalists"},
	{"drum and bass", "dnb", "liquid funk", "electronic"},
	{"ambient", "downtempo", "electronic"},
	{"indie", "indie rock", "alternative"},
}

// LastFMHandler answers track.getTopTags and artist.getTopTags like Last.fm's
// JSON API. Titles containing "unknown" are not found.
func LastFMHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		w.Header().Set("Content-Type", "application/json")
		if q.Get("api_key") == "" {
			_ = json.NewEncoder(w).Encode(map[string]any{"error": 10, "message": "Invalid API key"})
			return
		}
		method := strings.ToLower(q.Get("method"))
		if (method != "track.gettoptags" && method != "artist.gettoptags") || strings.Contains(strings.ToLower(q.Get("track")), "unknown") {
			_ = json.NewEncoder(w).Encode(map[string]any{"error": 6, "message": "Track not found"})
			return
		}
		h := fnv.New32a()
		_, _ = h.Write([]byte(strings.ToLower(q.Get("artist"))))
		names := lastFMTags[int(h.Sum32())%len(lastFMTags)]
		tags := []map[string]any{}
		for i, name := range names {
			tags = append(tags, map[string]any{"name": name, "count": 100 - i*20})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"toptags": map[string]any{"tag": tags}})
	})
}
