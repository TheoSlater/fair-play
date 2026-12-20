package vibe

import (
	"math"
	"math/rand/v2"
	"slices"
	"sort"
	"strings"
	"unicode"
)

// Candidate is a track the vibe could play, with what is known about it.
// Unknown readings are zero (Tempo 0, Key nil, no Tones) and count as
// unknown, never as a mismatch.
type Candidate struct {
	Key    string
	Title  string
	Artist string
	Album  string
	// Familiar tracks are the room's own (in the library); the rest are discoveries.
	Familiar bool
	Likes    int
	// Genres are normalised names, each with its parent genres.
	Genres map[string]bool
	// Tempo in BPM, 0 when unknown.
	Tempo float64
	// MusicalKey is nil when unknown.
	MusicalKey *Key
	// Tones are normalised mood/tone tags.
	Tones []string
	// Popularity is 0–1, or −1 when unknown.
	Popularity float64
	// Audio is how the recording sounds, nil when unknown.
	Audio *Audio
	// Confidence (0–1) is how sure the musical readings belong to this
	// recording: 1 when read for this exact track, lower for a matched one.
	Confidence float64
}

// Audio is a recording's measured sound, each 0–1.
type Audio struct {
	Energy           float64
	Valence          float64 // 0 sombre … 1 upbeat
	Danceability     float64
	Acousticness     float64
	Instrumentalness float64
	Liveness         float64
}

// Played is a track the session has already had.
type Played struct {
	Key    string  `json:"key"`
	Artist string  `json:"artist"`
	Album  string  `json:"album,omitempty"`
	Tempo  float64 `json:"tempo,omitempty"`
	MKey   string  `json:"mkey,omitempty"`
	// Energy is nil when the track's energy wasn't known.
	Energy   *float64 `json:"energy,omitempty"`
	Familiar bool     `json:"familiar"`
	Skipped  bool     `json:"skipped,omitempty"`
	// At is minutes since the session started.
	At float64 `json:"at"`
}

// State is a session's memory between picks. The jukebox stores it with the
// vibe; it is small and bounded.
type State struct {
	Seed uint64 `json:"seed"`
	Step uint64 `json:"step"`
	// Base is the tempo a progression is relative to when no target is set:
	// the first played track's.
	Base float64 `json:"base,omitempty"`
	// BaseEnergy is what an energy progression is relative to when the vibe
	// sets no energy: the first played track's.
	BaseEnergy float64  `json:"baseEnergy,omitempty"`
	History    []Played `json:"history"`
}

// historyLimit bounds what a session remembers.
const historyLimit = 60

// Remember adds a played track, keeping the most recent historyLimit.
func (st State) Remember(c Candidate, at float64) State {
	p := Played{Key: c.Key, Artist: c.Artist, Album: c.Album, Tempo: c.Tempo, Familiar: c.Familiar, At: at}
	if c.MusicalKey != nil {
		p.MKey = c.MusicalKey.String()
	}
	if st.Base == 0 && c.Tempo > 0 {
		st.Base = c.Tempo
	}
	if c.Audio != nil {
		e := c.Audio.Energy
		p.Energy = &e
		if st.BaseEnergy == 0 {
			st.BaseEnergy = math.Max(e, 0.01)
		}
	}
	st.History = append(slices.Clone(st.History), p)
	if len(st.History) > historyLimit {
		st.History = st.History[len(st.History)-historyLimit:]
	}
	st.Step++
	return st
}

// Part is one scored dimension of a choice.
type Part struct {
	Name       string  `json:"name"`
	Score      float64 `json:"score"`
	Weight     float64 `json:"weight"`
	Known      bool    `json:"known"`
	Confidence float64 `json:"confidence"`
}

// Penalty scales a candidate's score down, with why.
type Penalty struct {
	Name   string  `json:"name"`
	Factor float64 `json:"factor"`
}

// Choice is a scored candidate with its explanation.
type Choice struct {
	Candidate   Candidate `json:"-"`
	Key         string    `json:"key"`
	Score       float64   `json:"score"`
	Fit         float64   `json:"fit"`
	Lookahead   float64   `json:"lookahead"`
	Parts       []Part    `json:"parts"`
	Penalties   []Penalty `json:"penalties,omitempty"`
	TargetTempo float64   `json:"targetTempo,omitempty"`
	// TargetEnergy is the energy the vibe asked for at this point, 0 when none.
	TargetEnergy float64 `json:"targetEnergy,omitempty"`
}

// Report says how a pick went: how many could play, and why the rest couldn't.
type Report struct {
	Candidates int            `json:"candidates"`
	Eligible   int            `json:"eligible"`
	Rejected   map[string]int `json:"rejected"`
	Top        []Choice       `json:"top"`
}

// Base weights. A dimension counts only when the vibe asks for it (a genre,
// a mood, a tempo) or there is something to relate to (the previous track).
const (
	wGenre      = 2.0
	wMood       = 2.5
	wTempo      = 3.0
	wFlow       = 2.0 // tempo continuity with the previous track
	wHarmony    = 3.0 // scaled by Config.Harmonic
	wLikes      = 0.6
	wPopularity = 0.4
	wFeel       = 2.0 // each feel target (energy, mood, danceability, acoustic)
	wEnergyFlow = 1.5 // energy continuity with the previous track
	// shortlist is how many of the best candidates are looked ahead from and chosen among.
	shortlist = 10
	// choose is how many of the shortlist the random pick considers.
	choose = 5
	// temperature softens the pick among the best: lower is greedier.
	temperature = 0.06
	// lookaheadShare is how much of the final score is the best next step.
	lookaheadShare = 0.15
	// penaltyFloor is the most all penalties together can scale a score down.
	penaltyFloor = 0.3
)

type scored struct {
	c     Candidate
	parts []Part
	pens  []Penalty
}

// Next chooses the session's next track from pool at elapsed minutes into
// the session. It returns false when nothing in the pool can play.
func Next(cfg Config, pool []Candidate, st State, elapsed float64) (Choice, Report, bool) {
	ranked, report := Rank(cfg, pool, st, elapsed)
	if len(ranked) == 0 {
		return Choice{}, report, false
	}
	top := ranked[:min(choose, len(ranked))]
	rng := rand.New(rand.NewPCG(st.Seed, st.Step))
	best := top[0].Score
	weights := make([]float64, len(top))
	total := 0.0
	for i, c := range top {
		weights[i] = math.Exp((c.Score - best) / temperature)
		total += weights[i]
	}
	pick := rng.Float64() * total
	for i, w := range weights {
		if pick -= w; pick < 0 {
			return top[i], report, true
		}
	}
	return top[len(top)-1], report, true
}

// Rank scores every eligible candidate, best first, with the shortlist's
// scores including a look ahead to the best track that could follow each.
func Rank(cfg Config, pool []Candidate, st State, elapsed float64) ([]Choice, Report) {
	report := Report{Candidates: len(pool), Rejected: map[string]int{}}
	var previous *Played
	if n := len(st.History); n > 0 {
		previous = &st.History[n-1]
	}
	base := st.Base
	if cfg.Tempo != nil {
		base = cfg.Tempo.Target
	}
	target := 0.0
	if base > 0 && (cfg.Tempo != nil || cfg.Progression.Kind != Steady) {
		target = TargetTempo(cfg.Progression.Kind, base, elapsed, cfg.Progression.Minutes)
	}
	targetEnergy := 0.0
	energyBase := st.BaseEnergy
	if cfg.Feel.Energy != nil {
		energyBase = *cfg.Feel.Energy
	}
	if energyBase > 0 && (cfg.Feel.Energy != nil || cfg.Progression.Kind != Steady) {
		targetEnergy = TargetEnergy(cfg.Progression.Kind, energyBase, elapsed, cfg.Progression.Minutes)
	}
	var startKey *Key
	if previous == nil && cfg.Key != "" {
		if k, ok := ParseKeyName(cfg.Key); ok {
			startKey = &k
		}
	}
	var prevKey *Key
	if previous != nil && previous.MKey != "" {
		if k, ok := ParseKeyName(previous.MKey); ok {
			prevKey = &k
		}
	}
	if startKey != nil {
		prevKey = startKey
	}
	genres := normSet(cfg.Genres, NormaliseGenre)
	genreSelected := len(cfg.Genres) > 0
	moods := normSet(cfg.Moods, normalise)
	played := map[string]bool{}
	for _, p := range st.History {
		played[p.Key] = true
	}
	artistGap, albumGap := repetitionWindows(cfg.Variety, len(pool))
	recentArtists, recentAlbums, skippedArtists := recentSets(st.History, artistGap, albumGap)
	familiarShare := familiarity(st.History)

	var list []scored
	for _, c := range pool {
		switch {
		case played[c.Key]:
			report.Rejected["played"]++
			continue
		case cfg.Discovery <= 0 && !c.Familiar:
			report.Rejected["discovery"]++
			continue
		case cfg.Discovery >= 1 && c.Familiar:
			report.Rejected["familiar"]++
			continue
		case genreSelected && !anyIn(genres, c.Genres):
			report.Rejected["genre"]++
			continue
		}
		s := scored{c: c}
		conf := clamp(c.Confidence, 0, 1)
		if genreSelected {
			s.parts = append(s.parts, Part{Name: "genre", Weight: wGenre, Known: true, Score: 1, Confidence: 1})
		}
		if len(moods) > 0 {
			p := Part{Name: "mood", Weight: wMood, Known: len(c.Tones) > 0, Confidence: conf}
			if p.Known {
				hits := 0
				for _, t := range c.Tones {
					if moods[normalise(t)] {
						hits++
					}
				}
				p.Score = math.Min(1, float64(hits)/math.Min(float64(len(moods)), 2))
			}
			s.parts = append(s.parts, p)
		}
		halfTime := cfg.Tempo != nil && cfg.Tempo.HalfTime
		if target > 0 {
			tolerance := 8.0
			if cfg.Tempo != nil {
				tolerance = cfg.Tempo.Tolerance
			}
			p := Part{Name: "tempo", Weight: wTempo, Known: c.Tempo > 0, Confidence: conf}
			if p.Known {
				p.Score = ScoreTargetTempo(c.Tempo, target, tolerance, halfTime)
			}
			s.parts = append(s.parts, p)
		}
		if previous != nil && previous.Tempo > 0 {
			p := Part{Name: "flow", Weight: wFlow, Known: c.Tempo > 0, Confidence: conf}
			if p.Known {
				p.Score = ScoreTempoTransition(previous.Tempo, c.Tempo, halfTime)
			}
			s.parts = append(s.parts, p)
		}
		if cfg.Harmonic > 0 && prevKey != nil {
			p := Part{Name: "harmony", Weight: wHarmony * cfg.Harmonic, Known: c.MusicalKey != nil, Confidence: conf}
			if p.Known {
				p.Score = HarmonicScore(*prevKey, *c.MusicalKey)
			}
			s.parts = append(s.parts, p)
		}
		if targetEnergy > 0 {
			s.parts = append(s.parts, feelPart("energy", c, targetEnergy, func(a *Audio) float64 { return a.Energy }, conf))
		}
		for _, f := range []struct {
			name   string
			target *float64
			read   func(*Audio) float64
		}{
			{"mood", cfg.Feel.Mood, func(a *Audio) float64 { return a.Valence }},
			{"danceability", cfg.Feel.Danceability, func(a *Audio) float64 { return a.Danceability }},
			{"acoustic", cfg.Feel.Acoustic, func(a *Audio) float64 { return a.Acousticness }},
		} {
			if f.target != nil {
				s.parts = append(s.parts, feelPart(f.name, c, *f.target, f.read, conf))
			}
		}
		if previous != nil && previous.Energy != nil {
			p := Part{Name: "energy flow", Weight: wEnergyFlow, Known: c.Audio != nil, Confidence: conf}
			if p.Known {
				p.Score = ScoreEnergyTransition(*previous.Energy, c.Audio.Energy)
			}
			s.parts = append(s.parts, p)
		}
		s.parts = append(s.parts, Part{Name: "likes", Weight: wLikes, Known: true, Confidence: 1,
			Score: math.Min(1, math.Log1p(float64(c.Likes))/math.Log1p(5))})
		if c.Popularity >= 0 {
			s.parts = append(s.parts, Part{Name: "popularity", Weight: wPopularity, Known: true, Confidence: 1, Score: c.Popularity})
		}
		if !c.Familiar && (c.Tempo <= 0 || c.Audio == nil) {
			s.pens = append(s.pens, Penalty{"incomplete audio features", 0.8})
		}
		artist, album := normalise(c.Artist), normalise(c.Album)
		if artist != "" && recentArtists[artist] {
			s.pens = append(s.pens, Penalty{"artist repeated", 0.15})
		}
		if album != "" && recentAlbums[artist+"\x00"+album] {
			s.pens = append(s.pens, Penalty{"album repeated", 0.4})
		}
		if artist != "" && skippedArtists[artist] {
			s.pens = append(s.pens, Penalty{"artist skipped", 0.5})
		}
		if cfg.Discovery > 0 && cfg.Discovery < 1 && len(st.History) >= 2 {
			// Lean toward whichever side the session is short of.
			short := familiarShare < 1-cfg.Discovery
			if c.Familiar == short {
				s.pens = append(s.pens, Penalty{"discovery balance", 1.25})
			} else {
				s.pens = append(s.pens, Penalty{"discovery balance", 0.8})
			}
		}
		list = append(list, s)
	}
	report.Eligible = len(list)
	priors := dimensionPriors(list)
	choices := make([]Choice, len(list))
	for i, s := range list {
		choices[i] = Choice{Candidate: s.c, Key: s.c.Key, Parts: s.parts, Penalties: s.pens, TargetTempo: target,
			TargetEnergy: math.Round(targetEnergy*1000) / 1000}
		choices[i].Fit = combine(s.parts, priors)
		factor := 1.0
		for _, p := range s.pens {
			factor *= p.Factor
		}
		// Repetition steers between reasonable choices; it never lets a clash
		// beat a good fit, which a small pool would otherwise force.
		choices[i].Score = choices[i].Fit * clamp(factor, penaltyFloor, 1.25)
	}
	sort.SliceStable(choices, func(i, j int) bool {
		if choices[i].Score != choices[j].Score {
			return choices[i].Score > choices[j].Score
		}
		return choices[i].Key < choices[j].Key
	})
	lookahead(cfg, choices[:min(shortlist, len(choices))], choices[:min(4*shortlist, len(choices))])
	sort.SliceStable(choices[:min(shortlist, len(choices))], func(i, j int) bool {
		if choices[i].Score != choices[j].Score {
			return choices[i].Score > choices[j].Score
		}
		return choices[i].Key < choices[j].Key
	})
	report.Top = choices[:min(shortlist, len(choices))]
	return choices, report
}

// feelPart scores how close a track's measured sound is to a target.
func feelPart(name string, c Candidate, target float64, read func(*Audio) float64, conf float64) Part {
	p := Part{Name: name, Weight: wFeel, Known: c.Audio != nil, Confidence: conf}
	if p.Known {
		p.Score = ScoreFeel(read(c.Audio), target)
	}
	return p
}

// ScoreFeel is 1 at the target, falling to 0 at feelWidth away.
func ScoreFeel(value, target float64) float64 {
	return clamp(1-math.Abs(value-target)/feelWidth, 0, 1)
}

// ScoreEnergyTransition is 1 for a steady change and 0 for a jump of
// energyJump or more, so energy moves in steps the room can follow.
func ScoreEnergyTransition(from, to float64) float64 {
	return clamp(1-math.Abs(to-from)/energyJump, 0, 1)
}

const (
	feelWidth  = 0.35
	energyJump = 0.35
)

// combine is the weighted mean of the parts. An unknown reading, or the
// unsure share of a known one, takes the dimension's prior instead of a
// zero, so a track isn't punished for missing metadata, nor rewarded for it.
func combine(parts []Part, priors map[string]float64) float64 {
	sum, weights := 0.0, 0.0
	for _, p := range parts {
		prior := priors[p.Name]
		value := prior
		if p.Known {
			value = p.Confidence*p.Score + (1-p.Confidence)*prior
		}
		sum += p.Weight * value
		weights += p.Weight
	}
	if weights == 0 {
		return 0.5
	}
	return sum / weights
}

// dimensionPriors is what an unknown reading counts as: a little under the
// median of the known readings in this pool (between 0.2 and 0.6). Under a
// strict tempo most known tracks score low, so the prior sinks with them
// rather than letting untagged tracks win by default.
func dimensionPriors(list []scored) map[string]float64 {
	values := map[string][]float64{}
	for _, s := range list {
		for _, p := range s.parts {
			if p.Known {
				values[p.Name] = append(values[p.Name], p.Score)
			}
		}
	}
	priors := map[string]float64{}
	for name, v := range values {
		sort.Float64s(v)
		priors[name] = clamp(v[len(v)/2]-0.1, 0.2, 0.6)
	}
	for _, s := range list {
		for _, p := range s.parts {
			if _, ok := priors[p.Name]; !ok {
				priors[p.Name] = 0.4
			}
		}
	}
	return priors
}

// lookahead adds to each shortlisted choice how well the best of the
// following candidates could follow it, so a pick doesn't strand the
// session at a tempo or key nothing else fits.
func lookahead(cfg Config, short, following []Choice) {
	halfTime := cfg.Tempo != nil && cfg.Tempo.HalfTime
	for i := range short {
		a := short[i].Candidate
		best := 0.5
		known := false
		for j := range following {
			b := following[j].Candidate
			if b.Key == a.Key || (normalise(b.Artist) == normalise(a.Artist) && a.Artist != "") {
				continue
			}
			score, n := 0.0, 0.0
			if a.Tempo > 0 && b.Tempo > 0 {
				score += ScoreTempoTransition(a.Tempo, b.Tempo, halfTime)
				n++
			}
			if a.Audio != nil && b.Audio != nil {
				score += ScoreEnergyTransition(a.Audio.Energy, b.Audio.Energy)
				n++
			}
			if cfg.Harmonic > 0 && a.MusicalKey != nil && b.MusicalKey != nil {
				score += HarmonicScore(*a.MusicalKey, *b.MusicalKey) * cfg.Harmonic
				n += cfg.Harmonic
			}
			if n == 0 {
				continue
			}
			if !known || score/n > best {
				best, known = score/n, true
			}
		}
		short[i].Lookahead = best
		short[i].Score *= 1 - lookaheadShare + lookaheadShare*best
	}
}

// repetitionWindows turns Variety into how many tracks must pass before an
// artist (or album) comes back, never more than the pool can supply.
func repetitionWindows(variety float64, pool int) (int, int) {
	artist := int(math.Round(2 + 18*variety))
	album := int(math.Round(4 + 26*variety))
	limit := max(1, pool/3)
	return min(artist, limit), min(album, limit)
}

func recentSets(history []Played, artistGap, albumGap int) (map[string]bool, map[string]bool, map[string]bool) {
	artists, albums, skipped := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for i := len(history) - 1; i >= 0; i-- {
		back := len(history) - i
		p := history[i]
		a := normalise(p.Artist)
		if back <= artistGap && a != "" {
			artists[a] = true
		}
		if back <= albumGap && p.Album != "" {
			albums[a+"\x00"+normalise(p.Album)] = true
		}
		if back <= 10 && p.Skipped && a != "" {
			skipped[a] = true
		}
	}
	return artists, albums, skipped
}

// familiarity is the share of the last ten tracks that were the room's own.
func familiarity(history []Played) float64 {
	recent := history[max(0, len(history)-10):]
	if len(recent) == 0 {
		return 0
	}
	n := 0
	for _, p := range recent {
		if p.Familiar {
			n++
		}
	}
	return float64(n) / float64(len(recent))
}

func normalise(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

// NormaliseGenre is the matching form of a genre or tag: lower case, & as "and",
// punctuation as spaces, spaces collapsed.
func NormaliseGenre(text string) string {
	text = strings.ToLower(strings.ReplaceAll(text, "&", " and "))
	text = strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return r
		}
		return ' '
	}, text)
	return strings.Join(strings.Fields(text), " ")
}

func normSet(values []string, normalise func(string) string) map[string]bool {
	out := map[string]bool{}
	for _, v := range values {
		if n := normalise(v); n != "" {
			out[n] = true
		}
	}
	return out
}

func anyIn(want, have map[string]bool) bool {
	for k := range want {
		if have[k] {
			return true
		}
	}
	return false
}

// Sequence plays a session forward n tracks without playing anything: the
// preview and the evaluation use it. Each track is assumed to last minutes.
func Sequence(cfg Config, pool []Candidate, st State, n int, minutes float64) ([]Choice, Report) {
	var out []Choice
	var first Report
	elapsed := 0.0
	if len(st.History) > 0 {
		elapsed = st.History[len(st.History)-1].At + minutes
	}
	for i := range n {
		choice, report, ok := Next(cfg, pool, st, elapsed)
		if i == 0 {
			first = report
		}
		if !ok {
			break
		}
		out = append(out, choice)
		st = st.Remember(choice.Candidate, elapsed)
		elapsed += minutes
	}
	return out, first
}
