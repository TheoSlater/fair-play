package volumio

import "time"

var (
	monoStart = time.Now()
	monoBase  = monotonicBase()
)

// Monotonic returns monotonic seconds, comparable with Python's
// time.monotonic(). On Linux it is CLOCK_MONOTONIC, the clock systemd's
// __MONOTONIC_TIMESTAMP uses, so journal times can be passed straight to
// ProviderFailure. Elsewhere it counts from an arbitrary non-zero base.
func Monotonic() float64 {
	return monoBase + time.Since(monoStart).Seconds()
}
