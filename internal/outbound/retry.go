package outbound

import "time"

// MaxBackoff is the longest wait between two attempts.
const MaxBackoff = 2 * time.Hour

// Backoff is the wait after a delivery's attempts so far, all of them failed:
// a minute, then twice as long each time up to MaxBackoff.
func Backoff(attempts int) time.Duration {
	wait := time.Minute
	for i := 1; i < attempts && wait < MaxBackoff; i++ {
		wait *= 2
	}
	return min(wait, MaxBackoff)
}
