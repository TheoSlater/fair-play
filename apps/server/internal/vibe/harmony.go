// Package vibe is Fair Play's Vibe Engine: it chooses what plays next in a
// vibe so the session keeps (or develops) the feel someone asked for. It
// scores each candidate on its own and against what just played, follows a
// progression over time, and picks among the best with a seeded random
// choice so a session is reproducible.
//
// The package is pure: no database, network or clock. The jukebox builds the
// candidates (library tracks, their genres and musical profiles) and keeps
// the session state between picks.
package vibe

import (
	"fmt"
	"math"
	"strings"
)

// Mode is the scale a key is in. Major and minor are the common cases; the
// church modes are kept as themselves rather than forced into major or minor.
type Mode int

const (
	Major Mode = iota
	Minor
	Dorian
	Phrygian
	Lydian
	Mixolydian
	Locrian
)

var modeNames = map[Mode]string{Major: "major", Minor: "minor", Dorian: "dorian", Phrygian: "phrygian",
	Lydian: "lydian", Mixolydian: "mixolydian", Locrian: "locrian"}

// parentOffset is how far above the key's tonic the major scale with the same
// notes starts (A minor shares C major's notes: 3 semitones up).
var parentOffset = map[Mode]int{Major: 0, Minor: 3, Dorian: 10, Phrygian: 8, Lydian: 7, Mixolydian: 5, Locrian: 1}

// Key is a tonic pitch class (C = 0 … B = 11) and a mode.
type Key struct {
	Tonic int
	Mode  Mode
}

var pitchNames = []string{"C", "D♭", "D", "E♭", "E", "F", "F♯", "G", "A♭", "A", "B♭", "B"}

func (k Key) String() string {
	if k.Mode == Major {
		return pitchNames[k.Tonic]
	}
	if k.Mode == Minor {
		return pitchNames[k.Tonic] + "m"
	}
	return pitchNames[k.Tonic] + " " + modeNames[k.Mode]
}

// Minorish reports whether the mode has a minor third (minor, Dorian,
// Phrygian, Locrian), which decides the Camelot letter for modal keys.
func (k Key) Minorish() bool {
	return k.Mode == Minor || k.Mode == Dorian || k.Mode == Phrygian || k.Mode == Locrian
}

var letters = map[byte]int{'c': 0, 'd': 2, 'e': 4, 'f': 5, 'g': 7, 'a': 9, 'b': 11}

// ParseKey reads a tonic ("A", "Ab", "A♭", "CSharp", "F sharp", "Bbm") and an
// optional scale ("MAJOR", "minor", "Dorian"…). A scale it doesn't know is
// reported as unknown rather than guessed. An "m" suffix on the tonic means
// minor when no scale is given.
func ParseKey(tonic, scale string) (Key, bool) {
	t := strings.ToLower(strings.TrimSpace(tonic))
	t = strings.NewReplacer("♯", "#", "♭", "b", "-", "", "_", "", " ", "").Replace(t)
	if t == "" {
		return Key{}, false
	}
	pc, ok := letters[t[0]]
	if !ok {
		return Key{}, false
	}
	rest := t[1:]
	switch {
	case strings.HasPrefix(rest, "sharp"):
		pc, rest = pc+1, rest[len("sharp"):]
	case strings.HasPrefix(rest, "flat"):
		pc, rest = pc-1, rest[len("flat"):]
	case strings.HasPrefix(rest, "#"):
		pc, rest = pc+1, rest[1:]
	case strings.HasPrefix(rest, "b") && rest != "b":
		pc, rest = pc-1, rest[1:]
	case rest == "b": // "Bb" was handled above; a lone trailing b is a flat ("Eb").
		pc, rest = pc-1, ""
	}
	mode, known := Major, true
	switch strings.ToLower(strings.TrimSpace(scale)) {
	case "", "major", "maj", "ionian":
		if scale == "" && (rest == "m" || rest == "min" || rest == "minor") {
			mode = Minor
		} else if scale == "" && rest != "" && rest != "maj" && rest != "major" {
			known = false
		}
	case "minor", "min", "aeolian", "harmonic_minor", "melodic_minor", "pentatonic_minor":
		// Harmonic, melodic and pentatonic minor centre on the same tonic and
		// minor third; they mix as the minor key. Blues stays unknown.
		mode = Minor
	case "pentatonic_major":
		mode = Major
	case "dorian":
		mode = Dorian
	case "phrygian":
		mode = Phrygian
	case "lydian":
		mode = Lydian
	case "mixolydian":
		mode = Mixolydian
	case "locrian":
		mode = Locrian
	default:
		known = false
	}
	if !known {
		return Key{}, false
	}
	return Key{Tonic: ((pc % 12) + 12) % 12, Mode: mode}, true
}

// Camelot is the key's place on the Camelot wheel: 1–12 (a step of a fifth
// per number) and A for minor-ish keys, B for major-ish ones. C major is 8B,
// A minor 8A. Modal keys take the number of the major scale they share notes
// with, so D Dorian sits with C major and A minor at 8.
func (k Key) Camelot() (int, byte) {
	parent := (k.Tonic + parentOffset[k.Mode]) % 12
	number := (7*parent%12+7)%12 + 1
	if k.Minorish() {
		return number, 'A'
	}
	return number, 'B'
}

// CamelotCode is the wheel position as text, e.g. "8A".
func (k Key) CamelotCode() string {
	n, l := k.Camelot()
	return fmt.Sprintf("%d%c", n, l)
}

// Relative is the major key's relative minor and the reverse. Modal keys
// return themselves: their relative is the parent scale, which shares notes
// but is a different feel, so callers use Neighbours for those.
func (k Key) Relative() Key {
	switch k.Mode {
	case Major:
		return Key{Tonic: (k.Tonic + 9) % 12, Mode: Minor}
	case Minor:
		return Key{Tonic: (k.Tonic + 3) % 12, Mode: Major}
	}
	return k
}

// Neighbours are the keys a harmonic mix moves to most smoothly: the
// relative key and one step either way round the circle of fifths in the
// same mode. A minor gives C major, D minor and E minor.
func (k Key) Neighbours() []Key {
	if k.Mode != Major && k.Mode != Minor {
		parent := Key{Tonic: (k.Tonic + parentOffset[k.Mode]) % 12, Mode: Major}
		return append([]Key{parent}, parent.Neighbours()...)
	}
	return []Key{k.Relative(), {Tonic: (k.Tonic + 7) % 12, Mode: k.Mode}, {Tonic: (k.Tonic + 5) % 12, Mode: k.Mode}}
}

// fifths is how many steps round the circle of fifths separate two Camelot numbers (0–6).
func fifths(a, b int) int {
	d := (a - b + 12) % 12
	return min(d, 12-d)
}

// HarmonicScore says how smoothly key b follows key a, from 1 (the same key)
// to near 0 (a clash). It follows conventional harmonic mixing, softly:
//
//	same key 1 · relative major/minor 0.9 · a fifth away, same mode 0.85 ·
//	a fifth away, changing mode 0.65 · parallel major/minor 0.5 ·
//	two fifths away 0.45 · a semitone up or down 0.3 · further apart less.
//
// Two keys built on the same notes (a mode and its parent scale) count as relative.
func HarmonicScore(a, b Key) float64 {
	if a == b {
		return 1
	}
	na, la := a.Camelot()
	nb, lb := b.Camelot()
	steps := fifths(na, nb)
	switch {
	case steps == 0:
		return 0.9
	case a.Tonic == b.Tonic && la != lb:
		return 0.5
	case steps == 1 && la == lb:
		return 0.85
	case steps == 1:
		return 0.65
	case steps == 2 && la == lb:
		return 0.45
	case steps == 5 && la == lb:
		// Seven Camelot steps is a semitone shift, the "energy boost" a DJ uses sparingly.
		return 0.3
	}
	return math.Max(0.05, 0.4-0.08*float64(steps))
}

// HarmonicDistance is 1 − HarmonicScore: 0 for the same key.
func HarmonicDistance(a, b Key) float64 { return 1 - HarmonicScore(a, b) }
