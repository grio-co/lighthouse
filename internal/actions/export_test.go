package actions

import "time"

// ShortenProbes makes probes fast enough for tests. It returns a function that
// undoes that.
func ShortenProbes() func() {
	interval, settle := probeInterval, probeSettle
	probeInterval, probeSettle = time.Millisecond, 10*time.Millisecond
	return func() { probeInterval, probeSettle = interval, settle }
}
