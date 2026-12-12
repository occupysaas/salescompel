package ciselect

import (
	"strings"
	"testing"
	"time"
)

func TestQuarantine(t *testing.T) {
	today := time.Date(2027, 1, 15, 12, 0, 0, 0, time.UTC)
	entries, err := ParseQuarantine(strings.NewReader("go internal/platform TestA #123 2027-01-15\ngo internal/platform TestB #123 2027-01-15\nplaywright \"record page > logs a call\" #124 2027-01-15"), today)
	if err != nil || len(entries) != 3 {
		t.Fatalf("%+v %v", entries, err)
	}
	s, err := Select(nil, nil, Inputs{Quarantine: entries})
	if err != nil || s.SkipGo != "^(TestA|TestB)$" || !strings.Contains(s.SkipPlaywright, "record page > logs a call") {
		t.Fatalf("%+v %v", s, err)
	}
	for _, line := range []string{"go internal/platform TestFoo #123 2026-12-01", "go internal/platform TestFoo 2027-01-15", "other TestFoo #123 2027-01-15"} {
		_, err := ParseQuarantine(strings.NewReader("# header\n\n"+line), today)
		if err == nil || !strings.HasPrefix(err.Error(), "quarantine.txt:3:") {
			t.Errorf("%s: %v", line, err)
		} else if strings.HasSuffix(line, "12-01") && err.Error() != "quarantine.txt:3: TestFoo review-by 2026-12-01 has passed" {
			t.Error(err)
		}
	}
}
