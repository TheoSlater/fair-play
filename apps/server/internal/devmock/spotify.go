package devmock

import (
	"encoding/json"
	"net/http"
	"reflect"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
)

// Spotify mock (go-librespot status/events); no credentials or audio.
var (
	SpotifySeed  = "spotify:track:" + strings.Repeat("a", 22)
	SpotifyRadio = []string{"spotify:track:" + strings.Repeat("b", 22), "spotify:track:" + strings.Repeat("c", 22)}

	spotifyMu      sync.Mutex
	spotifyContext string
)

// SpotifySetSeed records the context a replaceAndPlay started.
func SpotifySetSeed(uri string) {
	spotifyMu.Lock()
	defer spotifyMu.Unlock()
	if strings.HasPrefix(uri, "spotify:track:") {
		spotifyContext = uri
	} else {
		spotifyContext = ""
	}
}

// SpotifyAdvance moves a Spotify track on to the next radio recommendation.
func SpotifyAdvance() {
	Lock.Lock()
	defer Lock.Unlock()
	current := State.Track
	if current == nil || !strings.HasPrefix(current.URI, "spotify:track:") {
		return
	}
	uri := SpotifyRadio[0]
	if current.URI == SpotifyRadio[0] {
		uri = SpotifyRadio[1]
	}
	spotifyMu.Lock()
	spotifyContext = "spotify:station:mock-native-radio"
	spotifyMu.Unlock()
	track := MustTrack(uri)
	setTrackLocked(&track, "play")
}

// SpotifyStatus is go-librespot's GET /status for the mock player.
func SpotifyStatus() map[string]any {
	state := GetState()
	spotifyMu.Lock()
	context := spotifyContext
	spotifyMu.Unlock()
	duration, _ := toFloat(state["duration"])
	return map[string]any{"play_origin": "go-librespot", "stopped": state["status"] == "stop", "paused": state["status"] == "pause",
		"track": map[string]any{"uri": state["uri"], "name": state["title"], "artist_names": []any{state["artist"]}, "album_name": state["album"],
			"album_cover_url": state["albumart"], "duration": duration * 1000, "position": state["seek"]},
		"context_uri": context, "status": state["status"]}
}

func toFloat(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case int:
		return float64(x), true
	}
	return 0, false
}

// RegisterSpotifyTracks adds the seed and radio tracks to the catalogue.
func RegisterSpotifyTracks() {
	for i, uri := range append([]string{SpotifySeed}, SpotifyRadio...) {
		title := "Spotify seed"
		if i > 0 {
			title = "Spotify recommendation " + string(rune('0'+i))
		}
		RegisterTrack(Track{uri, title, "Mock Spotify", "Native station", "fern-static", 180}, true)
	}
}

// StartSpotify serves GET /status and the /events WebSocket (playing/paused
// events every change, polled at 50ms) on addr.
func StartSpotify(addr string) (*Server, error) {
	RegisterSpotifyTracks()
	srv := newServer()
	mux := http.NewServeMux()
	mux.HandleFunc("/status", func(w http.ResponseWriter, r *http.Request) {
		body, _ := json.Marshal(SpotifyStatus())
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(body)
	})
	mux.HandleFunc("/events", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Sec-WebSocket-Key") == "" {
			http.Error(w, "Not Found", 404)
			return
		}
		conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
		if err != nil {
			return
		}
		defer conn.CloseNow()
		ctx := conn.CloseRead(r.Context())
		previous := SpotifyStatus()
		ticker := time.NewTicker(50 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-srv.closed:
				return
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
			state := GetState()
			seek, _ := toFloat(state["seek"])
			duration, _ := toFloat(state["duration"])
			if state["service"] == "spop" && state["status"] == "stop" && duration != 0 && seek/1000 >= duration {
				SpotifyAdvance()
			}
			value := SpotifyStatus()
			if reflect.DeepEqual(value, previous) {
				continue
			}
			previous = value
			status := value["status"]
			if status != "play" && status != "pause" {
				continue
			}
			kind := "playing"
			if status == "pause" {
				kind = "paused"
			}
			track := value["track"].(map[string]any)
			data, _ := json.Marshal(map[string]any{"type": kind, "data": map[string]any{"uri": track["uri"], "context_uri": value["context_uri"], "play_origin": value["play_origin"]}})
			if conn.Write(ctx, websocket.MessageText, data) != nil {
				return
			}
		}
	})
	return srv.listen(addr, mux)
}
