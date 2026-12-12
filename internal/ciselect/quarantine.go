package ciselect

import (
	"bufio"
	"fmt"
	"io"
	"regexp"
	"strings"
	"time"
)

type Entry struct{ Kind, Package, Name, Issue, ReviewBy string }

var goEntry = regexp.MustCompile(`^go\s+(\S+)\s+(\w+)\s+(#[1-9][0-9]*)\s+(\S+)$`)
var browserEntry = regexp.MustCompile(`^playwright\s+"([^"]+)"\s+(#[1-9][0-9]*)\s+(\S+)$`)

func ParseQuarantine(r io.Reader, today time.Time) ([]Entry, error) {
	var entries []Entry
	sc := bufio.NewScanner(r)
	for line := 1; sc.Scan(); line++ {
		text := strings.TrimSpace(sc.Text())
		if text == "" || strings.HasPrefix(text, "#") {
			continue
		}
		var e Entry
		if m := goEntry.FindStringSubmatch(text); m != nil {
			e = Entry{"go", m[1], m[2], m[3], m[4]}
		} else if m := browserEntry.FindStringSubmatch(text); m != nil {
			e = Entry{"playwright", "", m[1], m[2], m[3]}
		} else {
			return nil, fmt.Errorf("quarantine.txt:%d: invalid entry", line)
		}
		if _, err := time.Parse(time.DateOnly, e.ReviewBy); err != nil {
			return nil, fmt.Errorf("quarantine.txt:%d: %w", line, err)
		}
		if e.ReviewBy < today.Format(time.DateOnly) {
			return nil, fmt.Errorf("quarantine.txt:%d: %s review-by %s has passed", line, e.Name, e.ReviewBy)
		}
		entries = append(entries, e)
	}
	return entries, sc.Err()
}
