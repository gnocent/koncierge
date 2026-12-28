package moves

import "slices"

// throttleNotches are the usual throttles, in MiB/s: the notches of the screen (THROTTLES in web/src/lib/actions.ts).
var throttleNotches = []float64{1, 2, 5, 10, 25, 50, 100, 200, 500, 1000, 2000, 5000}

// nextNotch gives the notch above a throttle (bytes per second) that the guardrail (MiB/s, a notch of its own) allows, in bytes
// per second; 0 when the throttle is already there.
func nextNotch(rate int64, maxMiB float64) int64 {
	mib := float64(rate) / (1 << 20)
	if rate <= 0 || mib >= maxMiB {
		return 0
	}
	if i := slices.IndexFunc(throttleNotches, func(n float64) bool { return n > mib }); i >= 0 {
		return int64(min(throttleNotches[i], maxMiB) * (1 << 20))
	}
	return int64(maxMiB * (1 << 20))
}
