package vibe

import "math"

// Tempo is compared as a ratio, not a difference: 5 BPM is a big step at 70
// and a small one at 170. Distances are in percent of the slower tempo's
// scale (the natural log of the ratio, × 100).

const (
	// minTempo and maxTempo bound believable tempo readings.
	minTempo = 40
	maxTempo = 250
	// halfTimeFactor discounts a half- or double-time match: 70 and 140 BPM
	// can share a pulse, but it is a different feel from a true match.
	halfTimeFactor = 0.8
	// smoothStep is the tempo change between consecutive tracks, in percent,
	// that still feels seamless; transitions score 0.5 at about twice it.
	smoothStep = 3.0
)

// NormaliseTempo returns a believable BPM, or 0 when the reading is missing
// or implausible. It never guesses a corrected value.
func NormaliseTempo(bpm float64) float64 {
	if math.IsNaN(bpm) || bpm < minTempo || bpm > maxTempo {
		return 0
	}
	return math.Round(bpm*10) / 10
}

// TempoDistance is the gap between two tempos in percent (0 = the same).
func TempoDistance(a, b float64) float64 {
	if a <= 0 || b <= 0 {
		return math.Inf(1)
	}
	return math.Abs(math.Log(a/b)) * 100
}

// RhythmicTempoDistance is TempoDistance allowing half and double time: it
// reports the smaller gap and whether that came from halving or doubling.
func RhythmicTempoDistance(a, b float64) (float64, bool) {
	straight := TempoDistance(a, b)
	folded := math.Min(TempoDistance(a*2, b), TempoDistance(a, b*2))
	if folded < straight {
		return folded, true
	}
	return straight, false
}

// ScoreTargetTempo is how well bpm fits a target, 1 at the target and 0.5 at
// the tolerance (in BPM), falling smoothly beyond it. With halfTime, a track
// at half or double the target counts, discounted.
func ScoreTargetTempo(bpm, target, tolerance float64, halfTime bool) float64 {
	if bpm <= 0 || target <= 0 {
		return 0
	}
	tolerance = math.Max(tolerance, 1)
	// The tolerance as a percentage of the target sets the curve's width.
	width := TempoDistance(target+tolerance, target)
	gap, folded := TempoDistance(bpm, target), false
	if halfTime {
		gap, folded = RhythmicTempoDistance(bpm, target)
	}
	score := math.Exp2(-(gap / width) * (gap / width))
	if folded {
		score *= halfTimeFactor
	}
	return score
}

// ScoreTempoTransition is how naturally next follows previous: 1 for the same
// tempo, about 0.5 for twice a seamless step, near 0 for a jump. Half and
// double time are allowed, discounted, when halfTime is set.
func ScoreTempoTransition(previous, next float64, halfTime bool) float64 {
	if previous <= 0 || next <= 0 {
		return 0
	}
	gap, folded := TempoDistance(previous, next), false
	if halfTime {
		gap, folded = RhythmicTempoDistance(previous, next)
	}
	width := 2 * smoothStep
	score := math.Exp2(-(gap / width) * (gap / width))
	if folded {
		score *= halfTimeFactor
	}
	return score
}
