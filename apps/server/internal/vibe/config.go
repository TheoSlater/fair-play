package vibe

import (
	"errors"
	"fmt"
	"math"
	"strings"
)

// ConfigVersion is the current shape of a saved vibe. Older shapes are
// upgraded by Normalise, so a saved vibe keeps working as the engine grows.
const ConfigVersion = 1

// Config is what a listener asks of a vibe: how it should feel, not how the
// engine weighs things. Zero values mean "no preference".
type Config struct {
	Version int `json:"version"`
	// Genres limit the vibe to tracks tagged with any of them (sub-genres included).
	Genres []string `json:"genres"`
	// Moods are tone tags from the catalogue; matching more of them scores higher.
	Moods []string     `json:"moods"`
	Tempo *TempoConfig `json:"tempo,omitempty"`
	// Harmonic is how much key matters between tracks: 0 ignores it, 1 keeps
	// transitions close on the circle of fifths.
	Harmonic float64 `json:"harmonic"`
	// Key, when set, is where the session starts harmonically (e.g. "Am").
	Key         string      `json:"key,omitempty"`
	Progression Progression `json:"progression"`
	// Discovery is the share of music new to the room: 0 library only, 1 discovery only.
	Discovery float64 `json:"discovery"`
	// Variety is how far apart the same artist (and album) come back: 0 lets
	// them repeat soon, 1 keeps them well apart.
	Variety float64 `json:"variety"`
	// Feel sets targets for how the music sounds, from measured audio features.
	Feel Feel `json:"feel"`
	// Words are how someone described the vibe in the studio. The studio
	// reads them into the settings above; the engine never looks at them.
	Words string `json:"words,omitempty"`
}

// Feel targets, each 0–1, nil when the vibe doesn't ask for it.
type Feel struct {
	Energy *float64 `json:"energy,omitempty"`
	// Mood is valence: 0 sombre, 1 upbeat.
	Mood         *float64 `json:"mood,omitempty"`
	Danceability *float64 `json:"danceability,omitempty"`
	Acoustic     *float64 `json:"acoustic,omitempty"`
}

type TempoConfig struct {
	Target    float64 `json:"target"`
	Tolerance float64 `json:"tolerance"`
	// HalfTime accepts tracks at half or double the target.
	HalfTime bool `json:"halfTime"`
}

type Progression struct {
	Kind string `json:"kind"`
	// Minutes is the session's planned length; 0 is open-ended.
	Minutes float64 `json:"minutes,omitempty"`
}

// Limits on what a vibe may ask for.
const (
	maxGenres  = 12
	maxMoods   = 8
	maxMinutes = 8 * 60
	maxWords   = 240
)

// DefaultConfig is a steady, balanced vibe with no other preference.
func DefaultConfig() Config {
	return Config{Version: ConfigVersion, Genres: []string{}, Moods: []string{}, Harmonic: 0.5,
		Progression: Progression{Kind: Steady}, Discovery: 0, Variety: 0.6}
}

// Normalise upgrades an older config, trims and de-duplicates its lists and
// clamps its dials. It returns an error for things it can't repair: an
// unknown progression, or a tempo outside what music plausibly has.
func (c Config) Normalise() (Config, error) {
	if c.Version > ConfigVersion {
		return c, fmt.Errorf("this vibe was made by a newer Fair Play")
	}
	c.Version = ConfigVersion
	c.Genres = cleanList(c.Genres, maxGenres)
	c.Moods = cleanList(c.Moods, maxMoods)
	if c.Tempo != nil {
		if NormaliseTempo(c.Tempo.Target) == 0 {
			return c, errors.New("choose a tempo between 40 and 250 BPM")
		}
		t := *c.Tempo
		t.Target = math.Round(t.Target)
		t.Tolerance = clamp(math.Round(t.Tolerance), 1, 40)
		c.Tempo = &t
	}
	c.Words = strings.Join(strings.Fields(c.Words), " ")
	if r := []rune(c.Words); len(r) > maxWords {
		c.Words = strings.TrimSpace(string(r[:maxWords]))
	}
	c.Key = strings.TrimSpace(c.Key)
	if c.Key != "" {
		if _, ok := ParseKeyName(c.Key); !ok {
			return c, fmt.Errorf("%q isn't a key Fair Play knows", c.Key)
		}
	}
	switch c.Progression.Kind {
	case "":
		c.Progression.Kind = Steady
	case Steady, Build, WindDown, Waves:
	default:
		return c, fmt.Errorf("%q isn't a progression", c.Progression.Kind)
	}
	c.Progression.Minutes = clamp(math.Round(c.Progression.Minutes), 0, maxMinutes)
	c.Harmonic = clamp(c.Harmonic, 0, 1)
	c.Discovery = clamp(c.Discovery, 0, 1)
	c.Variety = clamp(c.Variety, 0, 1)
	for _, target := range []**float64{&c.Feel.Energy, &c.Feel.Mood, &c.Feel.Danceability, &c.Feel.Acoustic} {
		if *target != nil {
			v := math.Round(clamp(**target, 0, 1)*100) / 100
			*target = &v
		}
	}
	return c, nil
}

// ParseKeyName reads a key written as one string: "Am", "F# minor",
// "D dorian", "C", or a Camelot code like "8A".
func ParseKeyName(name string) (Key, bool) {
	name = strings.TrimSpace(name)
	if k, ok := parseCamelot(name); ok {
		return k, true
	}
	if i := strings.IndexByte(name, ' '); i > 0 {
		return ParseKey(name[:i], name[i+1:])
	}
	return ParseKey(name, "")
}

func parseCamelot(code string) (Key, bool) {
	var n int
	var l byte
	if _, err := fmt.Sscanf(strings.ToUpper(code), "%d%c", &n, &l); err != nil || n < 1 || n > 12 || (l != 'A' && l != 'B') {
		return Key{}, false
	}
	// Invert number = (7·pc mod 12 + 7) mod 12 + 1 for the major parent.
	for pc := range 12 {
		if (7*pc%12+7)%12+1 == n {
			major := Key{Tonic: pc, Mode: Major}
			if l == 'A' {
				return major.Relative(), true
			}
			return major, true
		}
	}
	return Key{}, false
}

func cleanList(values []string, limit int) []string {
	out, seen := []string{}, map[string]bool{}
	for _, v := range values {
		v = strings.TrimSpace(v)
		if v == "" || seen[strings.ToLower(v)] || len(v) > 80 {
			continue
		}
		seen[strings.ToLower(v)] = true
		out = append(out, v)
		if len(out) == limit {
			break
		}
	}
	return out
}

func clamp(v, lo, hi float64) float64 {
	if math.IsNaN(v) {
		return lo
	}
	return math.Min(hi, math.Max(lo, v))
}
