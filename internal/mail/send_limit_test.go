package mail

import (
	"testing"
	"time"
)

// 25 MiB of files is about 36 MB encoded.
func TestSendLimitGrowsWithSize(t *testing.T) {
	if got := sendLimit(10_000); got != sendDeadline {
		t.Errorf("small message: %s", got)
	}
	if got := sendLimit(36_000_000); got < 4*time.Minute || got >= 6*time.Minute {
		t.Errorf("largest message: %s, want at least 4 and less than the worker's 6 minutes", got)
	}
}
