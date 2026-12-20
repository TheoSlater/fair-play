package vibe

import (
	"fmt"
	"math"
	"strings"
	"testing"
)

func key(t *testing.T, name string) Key {
	t.Helper()
	k, ok := ParseKeyName(name)
	if !ok {
		t.Fatalf("ParseKeyName(%q) failed", name)
	}
	return k
}

func TestParseKeyReadsTidalAndWrittenForms(t *testing.T) {
	cases := []struct {
		tonic, scale, want string
	}{
		{"A", "MINOR", "Am"}, {"CSharp", "MAJOR", "D♭"}, {"Eb", "MINOR", "E♭m"}, {"FSharp", "MINOR", "F♯m"},
		{"Bb", "", "B♭"}, {"Bbm", "", "B♭m"}, {"B", "", "B"}, {"D", "DORIAN", "D dorian"},
		{"G", "HARMONIC_MINOR", "Gm"}, {"C", "PENTATONIC_MAJOR", "C"}, {"F♯", "minor", "F♯m"}, {"Ab", "Lydian", "A♭ lydian"},
	}
	for _, c := range cases {
		k, ok := ParseKey(c.tonic, c.scale)
		if !ok || k.String() != c.want {
			t.Errorf("ParseKey(%q, %q) = %v %v, want %s", c.tonic, c.scale, k, ok, c.want)
		}
	}
	for _, bad := range [][2]string{{"UNKNOWN", "MAJOR"}, {"A", "BLUES"}, {"A", "UNKNOWN"}, {"", ""}, {"H", ""}} {
		if k, ok := ParseKey(bad[0], bad[1]); ok {
			t.Errorf("ParseKey(%q, %q) = %v, want unknown", bad[0], bad[1], k)
		}
	}
}

func TestEnharmonicSpellingsAreTheSameKey(t *testing.T) {
	for _, pair := range [][2]string{{"C#", "Db"}, {"F# minor", "Gb minor"}, {"A#m", "Bbm"}, {"E#", "F"}, {"Cb", "B"}} {
		if a, b := key(t, pair[0]), key(t, pair[1]); a != b {
			t.Errorf("%s = %v but %s = %v", pair[0], a, pair[1], b)
		}
	}
}

func TestCamelotPositions(t *testing.T) {
	cases := map[string]string{"C": "8B", "Am": "8A", "G": "9B", "Em": "9A", "F": "7B", "Dm": "7A",
		"B": "1B", "G#m": "1A", "E": "12B", "C#m": "12A", "D dorian": "8A", "G mixolydian": "8B", "F lydian": "8B"}
	for name, want := range cases {
		if got := key(t, name).CamelotCode(); got != want {
			t.Errorf("%s is %s, want %s", name, got, want)
		}
	}
	for n := 1; n <= 12; n++ {
		for _, l := range "AB" {
			code := fmt.Sprintf("%d%c", n, l)
			if got := key(t, code).CamelotCode(); got != code {
				t.Errorf("Camelot %s round-trips to %s", code, got)
			}
		}
	}
}

func TestRelativeKeysAndNeighbours(t *testing.T) {
	if got := key(t, "Am").Relative(); got != key(t, "C") {
		t.Errorf("relative of Am = %v", got)
	}
	if got := key(t, "E♭").Relative(); got != key(t, "Cm") {
		t.Errorf("relative of E♭ = %v", got)
	}
	want := map[Key]bool{key(t, "C"): true, key(t, "Dm"): true, key(t, "Em"): true}
	for _, n := range key(t, "Am").Neighbours() {
		if !want[n] {
			t.Errorf("unexpected neighbour of Am: %v", n)
		}
		delete(want, n)
	}
	if len(want) != 0 {
		t.Errorf("missing neighbours of Am: %v", want)
	}
}

func TestHarmonicScoreFollowsTheWheel(t *testing.T) {
	am := key(t, "Am")
	order := []string{"Am", "C", "Em", "G", "A", "Bm", "F#m"}
	prev := 2.0
	for _, name := range order {
		s := HarmonicScore(am, key(t, name))
		if s > prev {
			t.Errorf("Am→%s scores %.2f, more than the closer key before it (%.2f)", name, s, prev)
		}
		prev = s
	}
	// The wheel wraps: 12A and 1A are neighbours.
	if s := HarmonicScore(key(t, "12A"), key(t, "1A")); s != 0.85 {
		t.Errorf("12A→1A = %.2f, want 0.85", s)
	}
	// Symmetric.
	for _, a := range []string{"Am", "F#", "D dorian"} {
		for _, b := range []string{"C", "Bbm", "E"} {
			if HarmonicScore(key(t, a), key(t, b)) != HarmonicScore(key(t, b), key(t, a)) {
				t.Errorf("%s/%s not symmetric", a, b)
			}
		}
	}
	// A mode and its parent scale share notes.
	if s := HarmonicScore(key(t, "D dorian"), key(t, "C")); s != 0.9 {
		t.Errorf("D dorian→C = %.2f", s)
	}
}

func TestTempoRatiosAndHalfTime(t *testing.T) {
	if d := TempoDistance(120, 120); d != 0 {
		t.Fatal(d)
	}
	if a, b := TempoDistance(70, 75), TempoDistance(170, 175); a <= b {
		t.Errorf("5 BPM should matter more at 70 (%.2f) than at 170 (%.2f)", a, b)
	}
	if d, folded := RhythmicTempoDistance(70, 140); d > 0.001 || !folded {
		t.Errorf("70/140 = %.2f %v", d, folded)
	}
	if d, folded := RhythmicTempoDistance(118, 122); folded || d > 4 {
		t.Errorf("118/122 = %.2f %v", d, folded)
	}
	if s := ScoreTargetTempo(70, 140, 6, false); s > 0.01 {
		t.Errorf("half time without halfTime scored %.2f", s)
	}
	if s := ScoreTargetTempo(70, 140, 6, true); math.Abs(s-halfTimeFactor) > 0.001 {
		t.Errorf("half time with halfTime scored %.2f", s)
	}
	if s := ScoreTargetTempo(126, 120, 6, false); math.Abs(s-0.5) > 0.03 {
		t.Errorf("at the tolerance %.2f, want about 0.5", s)
	}
	smooth, jump := ScoreTempoTransition(120, 122, false), ScoreTempoTransition(120, 150, false)
	if smooth < 0.9 || jump > 0.05 {
		t.Errorf("transition smooth=%.2f jump=%.2f", smooth, jump)
	}
	if NormaliseTempo(0) != 0 || NormaliseTempo(400) != 0 || NormaliseTempo(127.94) != 127.9 {
		t.Error("NormaliseTempo")
	}
}

func TestProgressionCurves(t *testing.T) {
	if Level(Steady, 30, 60) != 0 {
		t.Error("steady moves")
	}
	if Level(Build, 0, 60) != -1 || Level(Build, 60, 60) != 1 || Level(Build, 600, 60) != 1 {
		t.Error("build should rise from −1 to 1 and hold")
	}
	if Level(WindDown, 0, 60) != 1 || Level(WindDown, 120, 60) != -1 {
		t.Error("wind down should fall and hold")
	}
	// An open-ended build holds at its peak instead of rising forever.
	if TargetTempo(Build, 120, 600, 0) != TargetTempo(Build, 120, 60, 0) {
		t.Error("open-ended build keeps rising")
	}
	if w0, w := Level(Waves, 0, 0), Level(Waves, wavePeriod/2, 0); w0 != -1 || math.Abs(w-1) > 1e-9 {
		t.Errorf("waves trough %.2f peak %.2f", w0, w)
	}
	prev := -2.0
	for _, p := range Curve(Build, 60, 13) {
		if p[1] < prev {
			t.Fatal("build curve not monotonic")
		}
		prev = p[1]
	}
}

func TestConfigNormalise(t *testing.T) {
	c, err := Config{Genres: []string{" House ", "house", ""}, Harmonic: 3, Discovery: -1,
		Tempo: &TempoConfig{Target: 122.4, Tolerance: 90}, Progression: Progression{Kind: ""},
		Words: "  groovy,\n  fairly   chilled " + strings.Repeat("é", 300)}.Normalise()
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Genres) != 1 || c.Harmonic != 1 || c.Discovery != 0 || c.Tempo.Target != 122 || c.Tempo.Tolerance != 40 ||
		c.Progression.Kind != Steady || c.Version != ConfigVersion {
		t.Fatalf("%+v %+v", c, c.Tempo)
	}
	if !strings.HasPrefix(c.Words, "groovy, fairly chilled é") || len([]rune(c.Words)) != maxWords {
		t.Fatalf("words %q", c.Words)
	}
	for _, bad := range []Config{{Tempo: &TempoConfig{Target: 10}}, {Progression: Progression{Kind: "spiral"}},
		{Key: "H minor"}, {Version: ConfigVersion + 1}} {
		if _, err := bad.Normalise(); err == nil {
			t.Errorf("%+v accepted", bad)
		}
	}
}
