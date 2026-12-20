package vibe

import (
	"fmt"
	"math"
	"testing"
)

func f(v float64) *float64 { return &v }

// feelPool is tracks spread evenly over energy and mood, all familiar and
// by different artists, so only the feel decides.
func feelPool() []Candidate {
	var pool []Candidate
	for i := range 11 {
		for j := range 11 {
			pool = append(pool, Candidate{Key: fmt.Sprintf("e%02dm%02d", i, j), Artist: fmt.Sprintf("A%d-%d", i, j), Familiar: true,
				Popularity: -1, Confidence: 1, Audio: &Audio{Energy: float64(i) / 10, Valence: float64(j) / 10}})
		}
	}
	return pool
}

func TestFeelTargetsPickTheClosestSound(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Feel = Feel{Energy: f(0.8), Mood: f(0.2)}
	ranked, _ := Rank(cfg, feelPool(), State{}, 0)
	top := ranked[0].Candidate.Audio
	if math.Abs(top.Energy-0.8) > 0.11 || math.Abs(top.Valence-0.2) > 0.11 {
		t.Fatalf("top = %+v", top)
	}
	if ranked[0].TargetEnergy != 0.8 {
		t.Fatalf("target energy = %v", ranked[0].TargetEnergy)
	}
}

func TestUnknownSoundIsNeitherPunishedNorRewarded(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Feel = Feel{Energy: f(0.5)}
	pool := append(feelPool(), Candidate{Key: "unknown", Artist: "U", Familiar: true, Popularity: -1, Confidence: 1})
	ranked, _ := Rank(cfg, pool, State{}, 0)
	pos := -1
	for i, c := range ranked {
		if c.Key == "unknown" {
			pos = i
		}
	}
	// Better than the far-off tracks, worse than the ones at the target.
	if pos < 11 || pos > len(ranked)-12 {
		t.Fatalf("unknown ranked %d of %d", pos, len(ranked))
	}
}

func TestBuildRaisesEnergyOverTheSession(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Progression = Progression{Kind: Build, Minutes: 60}
	cfg.Feel = Feel{Energy: f(0.5)}
	start := TargetEnergy(cfg.Progression.Kind, 0.5, 0, 60)
	end := TargetEnergy(cfg.Progression.Kind, 0.5, 60, 60)
	if start >= 0.5 || end <= 0.5 || math.Abs(end-start-2*energySpan) > 1e-9 {
		t.Fatalf("build %v → %v", start, end)
	}
	seq, _ := Sequence(cfg, feelPool(), State{Seed: 7}, 16, 4)
	first, last := seq[0].Candidate.Audio.Energy, seq[len(seq)-1].Candidate.Audio.Energy
	if last-first < 0.25 {
		t.Fatalf("energy went %v → %v", first, last)
	}
}

func TestEnergyMovesInSteps(t *testing.T) {
	cfg := DefaultConfig()
	pool := feelPool()
	st := State{}.Remember(Candidate{Key: "x", Artist: "X", Audio: &Audio{Energy: 0.3}}, 0)
	if st.BaseEnergy != 0.3 || st.History[0].Energy == nil {
		t.Fatalf("state = %+v", st)
	}
	ranked, _ := Rank(cfg, pool, st, 4)
	if got := ranked[0].Candidate.Audio.Energy; math.Abs(got-0.3) > 0.11 {
		t.Fatalf("after 0.3 the engine chose %v", got)
	}
	if ScoreEnergyTransition(0.3, 0.9) != 0 || ScoreEnergyTransition(0.5, 0.5) != 1 {
		t.Fatal("transition scores")
	}
}

func TestFeelIsClampedAndRounded(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Feel = Feel{Energy: f(1.7), Acoustic: f(0.333)}
	n, err := cfg.Normalise()
	if err != nil || *n.Feel.Energy != 1 || *n.Feel.Acoustic != 0.33 || n.Feel.Mood != nil {
		t.Fatalf("normalised %+v %v", n.Feel, err)
	}
}
