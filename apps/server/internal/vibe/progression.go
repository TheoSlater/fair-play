package vibe

import "math"

// A progression shapes a session over time. Each curve gives a level from
// −1 to 1 at a point in the session. It moves the target tempo (the base
// scaled by up to ±span) and, where tracks have measured energy, the target
// energy (the base shifted by up to ±energySpan).

// Progression kinds.
const (
	Steady   = "steady"
	Build    = "build"
	WindDown = "windDown"
	Waves    = "waves"
)

const (
	// defaultMinutes is how long a build or wind-down takes when the session
	// has no set length; it then holds at its end level instead of running away.
	defaultMinutes = 60
	// wavePeriod is the minutes from one peak of Waves to the next.
	wavePeriod = 24
	// span is how far a progression moves the tempo from its base (±12%).
	span = 0.12
	// energySpan is how far a progression moves the energy from its base.
	energySpan = 0.25
)

// Level is the curve's value (−1 … 1) after elapsed minutes of a session
// planned to last minutes (0 = open-ended).
func Level(kind string, elapsed, minutes float64) float64 {
	length := minutes
	if length <= 0 {
		length = defaultMinutes
	}
	progress := math.Min(1, math.Max(0, elapsed/length))
	switch kind {
	case Build:
		return 2*smooth(progress) - 1
	case WindDown:
		return 1 - 2*smooth(progress)
	case Waves:
		// Starts at the trough so the first wave builds.
		return -math.Cos(2 * math.Pi * math.Max(0, elapsed) / wavePeriod)
	}
	return 0
}

// smooth eases 0→1 without a jolt at either end.
func smooth(x float64) float64 { return x * x * (3 - 2*x) }

// TargetTempo is the tempo the progression asks for at a point in the
// session, from the base tempo (the configured target, or the first track's).
func TargetTempo(kind string, base, elapsed, minutes float64) float64 {
	if base <= 0 {
		return 0
	}
	// Build starts below the base and ends above it; the others centre on it.
	return base * (1 + span*Level(kind, elapsed, minutes))
}

// TargetEnergy is the energy (0–1) the progression asks for at a point in
// the session, from the base energy (the vibe's, or the first track's).
func TargetEnergy(kind string, base, elapsed, minutes float64) float64 {
	if base <= 0 {
		return 0
	}
	return clamp(base+energySpan*Level(kind, elapsed, minutes), 0.02, 0.98)
}

// Curve samples a progression for drawing: points (0–1 progress, level).
func Curve(kind string, minutes float64, points int) [][2]float64 {
	length := minutes
	if length <= 0 {
		length = defaultMinutes
	}
	out := make([][2]float64, points)
	for i := range out {
		x := float64(i) / float64(max(1, points-1))
		out[i] = [2]float64{x, Level(kind, x*length, minutes)}
	}
	return out
}
