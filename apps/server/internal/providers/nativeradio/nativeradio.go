// Package nativeradio holds the verified provider contracts for native radio.
// Recommendations are generated only by Volumio plugins. It is a port of
// native_radio.py.
//
// Exported API:
//
//	type Capability{Supported, Message, Conditional, Kind}
//	var Capabilities map[string]Capability
//	func CapabilityFor(service string) Capability
//	type Transport interface{ NativeQueue; YouTubeSettings; SetYouTubeSettings }
//	func Prepare(t Transport, seed map[string]any) (map[string]any, error)
//	func Enable(t Transport, session map[string]any) error
//	func Restore(t Transport, session map[string]any) error
//	func Matches(state, track map[string]any) bool
//
// Seeds, tracks, Volumio states and radio sessions are open JSON shapes
// (the engine persists and extends sessions), so they are map[string]any.
package nativeradio

import (
	"reflect"

	"github.com/nexdynamic/fair-play/internal/providers/internal/pycompat"
)

// Capability says whether a service has a verified native radio integration.
// Conditional and Kind are not set here; the server adds them for Spotify.
type Capability struct {
	Supported   bool   `json:"supported"`
	Message     string `json:"message,omitempty"`
	Conditional bool   `json:"conditional,omitempty"`
	Kind        string `json:"kind,omitempty"`
}

const spotifyMessage = "Spotify native autoplay runs inside its Connect player. The installed plugin does not expose a safe recommendation queue to Fair Play."

// Capabilities is CAPABILITIES.
var Capabilities = map[string]Capability{
	"tidal":   {Supported: false, Message: "No verified TIDAL track-radio interface is available in the installed integration. Mixes are available in discovery. Volumio Infinity Playback can switch sources, so Fair Play does not enable it."},
	"ytmusic": {Supported: true, Message: "YouTube Music generates and continues its native radio queue."},
	"spop":    {Supported: false, Message: spotifyMessage},
	"spotify": {Supported: false, Message: spotifyMessage},
}

// CapabilityFor is capability(service).
func CapabilityFor(service string) Capability {
	if c, ok := Capabilities[service]; ok {
		return c
	}
	return Capability{Supported: false, Message: "This source has no verified native radio integration."}
}

// Transport is the part of the Volumio client native radio needs.
type Transport interface {
	// NativeQueue returns Volumio's current queue items.
	NativeQueue() ([]map[string]any, error)
	// YouTubeSettings returns the YouTube Music plugin's playback settings.
	YouTubeSettings() (map[string]any, error)
	// SetYouTubeSettings saves them and confirms the plugin applied them.
	SetYouTubeSettings(settings map[string]any) error
}

func wanted(original map[string]any) map[string]any {
	out := pycompat.Copy(original)
	out["autoplay"], out["autoplayClearQueue"] = true, false
	return out
}

// Prepare builds the radio session for seed without changing any settings.
// The caller persists the returned recovery record BEFORE calling Enable.
func Prepare(t Transport, seed map[string]any) (map[string]any, error) {
	service, _ := seed["service"].(string)
	info := CapabilityFor(service)
	result := map[string]any{"status": "unavailable", "service": seed["service"], "seed": seed, "current": nil,
		"tracks": []any{}, "message": info.Message, "baseline": []any{}, "original": nil, "changed": false}
	if !info.Supported {
		return result, nil
	}
	baseline, err := t.NativeQueue()
	if err != nil {
		return nil, err
	}
	original, err := t.YouTubeSettings()
	if err != nil {
		return nil, err
	}
	uris := make([]any, len(baseline))
	for i, item := range baseline {
		uris[i] = item["uri"]
	}
	result["status"], result["baseline"], result["original"] = "armed", uris, original
	result["changed"] = !pycompat.Equal(wanted(original), original)
	return result, nil
}

// Enable turns on YouTube Music autoplay for an armed session that needs it.
func Enable(t Transport, session map[string]any) error {
	if session["status"] == "armed" && pycompat.Truthy(session["changed"]) {
		return t.SetYouTubeSettings(wanted(asMap(session["original"])))
	}
	return nil
}

// Restore puts back the settings Fair Play changed, unless they were changed
// externally since Fair Play acquired them.
func Restore(t Transport, session map[string]any) error {
	if !pycompat.Truthy(session) || !pycompat.Truthy(session["changed"]) || !pycompat.Truthy(session["original"]) {
		return nil
	}
	original := asMap(session["original"])
	current, err := t.YouTubeSettings()
	if err != nil {
		return err
	}
	if pycompat.Equal(current, wanted(original)) {
		return t.SetYouTubeSettings(deepCopy(original))
	}
	return nil
}

// Matches reports whether state is playing track. Queue items carry the full
// playable provider URI; equal titles do not prove ownership, particularly for
// different radio contexts of one song.
func Matches(state, track map[string]any) bool {
	uri := state["uri"]
	return pycompat.Truthy(uri) && reflect.DeepEqual(uri, track["uri"])
}

func asMap(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

func deepCopy(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = deepValue(v)
	}
	return out
}

func deepValue(v any) any {
	switch x := v.(type) {
	case map[string]any:
		return deepCopy(x)
	case []any:
		out := make([]any, len(x))
		for i, item := range x {
			out[i] = deepValue(item)
		}
		return out
	}
	return v
}
