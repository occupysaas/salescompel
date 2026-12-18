// Package schedule computes run times for scheduled flows and paths.
package schedule

import (
	"time"

	"salescompel/internal/fieldtype"
	"salescompel/internal/flow"
)

// OrgLocation resolves an org's time zone, defaulting to UTC.
func OrgLocation(tz string) *time.Location {
	loc, err := time.LoadLocation(tz)
	if err != nil {
		return time.UTC
	}
	return loc
}

// DueAt computes a path's due time from the triggering event or record field.
func DueAt(p flow.ScheduledPath, rec map[string]any, trigger time.Time, loc *time.Location) (time.Time, bool) {
	if p.Async {
		return trigger, true
	}
	base := trigger
	if p.Source != "" {
		switch v := rec[p.Source].(type) {
		case time.Time:
			base = v
		case string:
			var err error
			base, err = time.ParseInLocation(time.DateOnly, v, loc)
			if err != nil {
				base, err = time.Parse(time.RFC3339Nano, v)
				if err != nil {
					base, err = fieldtype.ParseDateTime(v)
				}
				if err != nil {
					return time.Time{}, false
				}
			}
		default:
			return time.Time{}, false
		}
	}
	base = base.In(loc)
	if p.Offset == 0 {
		return base, true
	}
	switch p.Unit {
	case "Minutes":
		return time.Unix(base.Unix()+int64(p.Offset)*60, int64(base.Nanosecond())).In(loc), true
	case "Hours":
		return time.Unix(base.Unix()+int64(p.Offset)*3600, int64(base.Nanosecond())).In(loc), true
	case "Days":
		return base.AddDate(0, 0, p.Offset), true
	case "Weeks":
		return base.AddDate(0, 0, 7*p.Offset), true
	case "Months":
		return base.AddDate(0, p.Offset, 0), true
	default:
		return time.Time{}, false
	}
}

// NextOccurrence returns the first scheduled wall-clock time strictly after after.
func NextOccurrence(s flow.Schedule, after time.Time, loc *time.Location) (time.Time, bool) {
	start, err := time.Parse(time.DateOnly, s.StartDate)
	if err != nil {
		return time.Time{}, false
	}
	clock, err := time.Parse(time.TimeOnly, s.StartTime)
	if err != nil {
		return time.Time{}, false
	}
	at := func(date time.Time, days int) time.Time {
		return time.Date(date.Year(), date.Month(), date.Day()+days, clock.Hour(), clock.Minute(), clock.Second(), 0, loc)
	}
	first := at(start, 0)
	if s.Frequency == "Once" {
		if first.After(after) {
			return first, true
		}
		return time.Time{}, false
	}
	step := 1
	switch s.Frequency {
	case "Daily":
	case "Weekly":
		step = 7
	default:
		return time.Time{}, false
	}
	if first.After(after) {
		return first, true
	}
	today := after.In(loc)
	days := 0
	if step == 7 {
		days = (int(start.Weekday()) - int(today.Weekday()) + 7) % 7
	}
	candidate := at(today, days)
	if candidate.After(after) {
		return candidate, true
	}
	return at(today, days+step), true
}
