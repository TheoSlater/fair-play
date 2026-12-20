package vibe

import (
	"fmt"
	"math"
	"math/rand/v2"
	"testing"
)

// library is a synthetic room library: house, jazz and ambient tracks with
// believable tempos and keys, and a share with no musical metadata at all.
func library(n int, seed uint64) []Candidate {
	rng := rand.New(rand.NewPCG(seed, 1))
	styles := []struct {
		genres     []string
		tempo, dev float64
		tones      []string
	}{
		{[]string{"house", "deep house", "electronic"}, 122, 4, []string{"groovy", "uplifting"}},
		{[]string{"jazz", "jazz"}, 100, 25, []string{"relaxed", "melancholic"}},
		{[]string{"ambient", "electronic"}, 80, 15, []string{"dreamy", "relaxed"}},
		{[]string{"drum and bass", "electronic"}, 172, 3, []string{"intense"}},
	}
	out := make([]Candidate, n)
	for i := range out {
		st := styles[rng.IntN(len(styles))]
		c := Candidate{
			Key:        fmt.Sprintf("t%03d", i),
			Title:      fmt.Sprintf("Track %d", i),
			Artist:     fmt.Sprintf("Artist %d", rng.IntN(n/4)),
			Album:      fmt.Sprintf("Album %d", rng.IntN(n/3)),
			Familiar:   rng.Float64() < 0.8,
			Likes:      rng.IntN(4),
			Genres:     map[string]bool{},
			Popularity: -1,
			Confidence: 1,
		}
		for _, g := range st.genres {
			c.Genres[g] = true
		}
		if rng.Float64() < 0.8 { // 20% have no musical profile
			c.Tempo = NormaliseTempo(st.tempo + rng.NormFloat64()*st.dev)
			k := Key{Tonic: rng.IntN(12), Mode: Mode(rng.IntN(2))}
			c.MusicalKey = &k
			c.Tones = []string{st.tones[rng.IntN(len(st.tones))]}
			c.Popularity = rng.Float64()
		}
		out[i] = c
	}
	return out
}

func TestSequenceIsReproducibleWithASeed(t *testing.T) {
	pool := library(200, 7)
	cfg := DefaultConfig()
	a, _ := Sequence(cfg, pool, State{Seed: 42}, 15, 4)
	b, _ := Sequence(cfg, pool, State{Seed: 42}, 15, 4)
	c, _ := Sequence(cfg, pool, State{Seed: 43}, 15, 4)
	same := true
	for i := range a {
		if a[i].Key != b[i].Key {
			t.Fatalf("same seed differs at %d: %s vs %s", i, a[i].Key, b[i].Key)
		}
		if a[i].Key != c[i].Key {
			same = false
		}
	}
	if same {
		t.Error("a different seed gave the same session")
	}
}

func TestSequenceNeverRepeatsATrackOrStacksAnArtist(t *testing.T) {
	pool := library(300, 3)
	cfg := DefaultConfig()
	cfg.Variety = 1
	seq, _ := Sequence(cfg, pool, State{Seed: 1}, 40, 4)
	if len(seq) != 40 {
		t.Fatalf("only %d tracks", len(seq))
	}
	seen := map[string]bool{}
	for i, c := range seq {
		if seen[c.Key] {
			t.Fatalf("%s played twice", c.Key)
		}
		seen[c.Key] = true
		if i > 0 && seq[i-1].Candidate.Artist == c.Candidate.Artist {
			t.Errorf("%s back to back at %d", c.Candidate.Artist, i)
		}
	}
}

func TestGenreAndDiscoveryLimitThePool(t *testing.T) {
	pool := library(300, 5)
	cfg := DefaultConfig()
	cfg.Genres = []string{"House"}
	seq, report := Sequence(cfg, pool, State{Seed: 2}, 20, 4)
	for _, c := range seq {
		if !c.Candidate.Genres["house"] || !c.Candidate.Familiar {
			t.Fatalf("%s is not familiar house: %+v", c.Key, c.Candidate.Genres)
		}
	}
	if report.Rejected["genre"] == 0 || report.Rejected["discovery"] == 0 {
		t.Errorf("rejections not reported: %v", report.Rejected)
	}
	cfg.Discovery = 1
	seq, _ = Sequence(cfg, pool, State{Seed: 2}, 10, 4)
	for _, c := range seq {
		if c.Candidate.Familiar {
			t.Fatalf("discovery only played a familiar track %s", c.Key)
		}
	}
}

func TestMissingMetadataIsNeitherPunishedNorRewarded(t *testing.T) {
	k := key(t, "Am")
	known := func(name string, tempo float64) Candidate {
		return Candidate{Key: name, Artist: name, Tempo: tempo, MusicalKey: &k, Confidence: 1, Popularity: -1, Genres: map[string]bool{}, Familiar: true}
	}
	unknown := Candidate{Key: "bare", Artist: "bare", Confidence: 1, Popularity: -1, Genres: map[string]bool{}, Familiar: true}
	cfg := DefaultConfig()
	cfg.Tempo = &TempoConfig{Target: 120, Tolerance: 4}
	pool := []Candidate{known("match", 120), known("near", 123), known("far1", 150), known("far2", 90), known("far3", 160), unknown}
	ranked, _ := Rank(cfg, pool, State{}, 0)
	pos := map[string]int{}
	for i, c := range ranked {
		pos[c.Key] = i
	}
	if pos["match"] != 0 {
		t.Errorf("the exact match isn't first: %v", pos)
	}
	if pos["bare"] < pos["near"] {
		t.Errorf("an untagged track beat a near match: %v", pos)
	}
	if pos["bare"] > pos["far3"] {
		t.Errorf("an untagged track lost to a clear mismatch: %v", pos)
	}
}

func TestBuildRaisesTheTempoOverTheSession(t *testing.T) {
	pool := library(400, 11)
	cfg := DefaultConfig()
	cfg.Genres = []string{"house"}
	cfg.Tempo = &TempoConfig{Target: 122, Tolerance: 4}
	cfg.Progression = Progression{Kind: Build, Minutes: 60}
	seq, _ := Sequence(cfg, pool, State{Seed: 9}, 15, 4)
	first, last := avgTempo(seq[:4]), avgTempo(seq[len(seq)-4:])
	if last <= first+3 {
		t.Errorf("build went from %.1f to %.1f BPM", first, last)
	}
}

func avgTempo(seq []Choice) float64 {
	sum, n := 0.0, 0.0
	for _, c := range seq {
		if c.Candidate.Tempo > 0 {
			sum += c.Candidate.Tempo
			n++
		}
	}
	return sum / math.Max(n, 1)
}

// metrics measure a whole session: how far the tempo moves between tracks,
// how often keys mix well, and how often an artist comes back within five.
func metrics(seq []Candidate) (tempoStep, harmonic, repeats float64) {
	var steps, pairs, good float64
	for i := 1; i < len(seq); i++ {
		a, b := seq[i-1], seq[i]
		if a.Tempo > 0 && b.Tempo > 0 {
			tempoStep += TempoDistance(a.Tempo, b.Tempo)
			steps++
		}
		if a.MusicalKey != nil && b.MusicalKey != nil {
			pairs++
			if HarmonicScore(*a.MusicalKey, *b.MusicalKey) >= 0.85 {
				good++
			}
		}
		for j := max(0, i-5); j < i; j++ {
			if seq[j].Artist == b.Artist {
				repeats++
				break
			}
		}
	}
	return tempoStep / math.Max(steps, 1), good / math.Max(pairs, 1), repeats
}

// TestEngineIsMoreCoherentThanShuffle compares whole sessions from the same
// genre pool against a plain shuffle of it, over several libraries.
func TestEngineIsMoreCoherentThanShuffle(t *testing.T) {
	var engineStep, shuffleStep, engineHarm, shuffleHarm, engineRep, shuffleRep float64
	const runs, length = 8, 25
	for run := range runs {
		pool := library(500, uint64(100+run))
		cfg := DefaultConfig()
		cfg.Genres = []string{"electronic"}
		cfg.Harmonic = 0.8
		seq, _ := Sequence(cfg, pool, State{Seed: uint64(run)}, length, 4)
		var picked []Candidate
		for _, c := range seq {
			picked = append(picked, c.Candidate)
		}
		var members []Candidate
		for _, c := range pool {
			if c.Genres["electronic"] && c.Familiar {
				members = append(members, c)
			}
		}
		rng := rand.New(rand.NewPCG(uint64(run), 99))
		rng.Shuffle(len(members), func(i, j int) { members[i], members[j] = members[j], members[i] })
		a, b, c := metrics(picked)
		d, e, f := metrics(members[:length])
		engineStep, engineHarm, engineRep = engineStep+a, engineHarm+b, engineRep+c
		shuffleStep, shuffleHarm, shuffleRep = shuffleStep+d, shuffleHarm+e, shuffleRep+f
	}
	t.Logf("tempo step %%: engine %.1f, shuffle %.1f", engineStep/runs, shuffleStep/runs)
	t.Logf("harmonic transitions: engine %.0f%%, shuffle %.0f%%", 100*engineHarm/runs, 100*shuffleHarm/runs)
	t.Logf("artist repeats within 5: engine %.1f, shuffle %.1f", engineRep/runs, shuffleRep/runs)
	if engineStep >= shuffleStep/2 {
		t.Errorf("tempo steps not much smoother than shuffle")
	}
	if engineHarm <= shuffleHarm*1.5 {
		t.Errorf("keys not mixed much better than shuffle")
	}
	if engineRep > shuffleRep {
		t.Errorf("more artist repeats than shuffle")
	}
}

func BenchmarkNext(b *testing.B) {
	pool := library(3000, 1)
	cfg := DefaultConfig()
	cfg.Harmonic = 0.8
	cfg.Tempo = &TempoConfig{Target: 122, Tolerance: 6}
	st := State{Seed: 1}
	for range 20 {
		c, _, _ := Next(cfg, pool, st, 0)
		st = st.Remember(c.Candidate, 0)
	}
	b.ResetTimer()
	for range b.N {
		Next(cfg, pool, st, 80)
	}
}

func TestRepetitionNeverLetsAClashWin(t *testing.T) {
	am, c, fm := key(t, "Am"), key(t, "C"), key(t, "Fm")
	same := func(name string, tempo float64, k *Key) Candidate {
		return Candidate{Key: name, Artist: "One Artist", Album: "One Album", Tempo: tempo, MusicalKey: k, Confidence: 1, Popularity: -1, Familiar: true}
	}
	pool := []Candidate{same("fit", 121, &c), {Key: "clash", Artist: "Other", Tempo: 170, MusicalKey: &fm, Confidence: 1, Popularity: -1, Familiar: true}}
	st := State{}.Remember(same("played", 120, &am), 0)
	cfg := DefaultConfig()
	cfg.Tempo = &TempoConfig{Target: 120, Tolerance: 3}
	ranked, _ := Rank(cfg, pool, st, 4)
	if ranked[0].Key != "fit" {
		t.Fatalf("a 170 BPM clash beat a same-artist fit: %+v", ranked)
	}
}
