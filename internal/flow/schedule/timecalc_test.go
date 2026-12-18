package schedule

import (
	"testing"
	"time"

	"salescompel/internal/flow"
)

func newYork(t *testing.T) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

func TestDueAtOffsets(t *testing.T) {
	loc := newYork(t)
	trigger := time.Date(2027, 3, 13, 9, 0, 0, 0, loc)
	for _, tc := range []struct {
		name, unit string
		offset     int
		value      any
		want       string
	}{
		{"elapsed minutes", "Minutes", 1440, nil, "2027-03-14T10:00:00-04:00"},
		{"elapsed hours before", "Hours", -24, trigger.Add(24 * time.Hour).UTC(), "2027-03-13T09:00:00-05:00"},
		{"calendar day", "Days", 1, trigger.UTC(), "2027-03-14T09:00:00-04:00"},
		{"calendar week before", "Weeks", -1, "2027-03-15T13:00:00.000+0000", "2027-03-08T09:00:00-05:00"},
		{"calendar month", "Months", 1, "2027-03-13T14:00:00Z", "2027-04-13T09:00:00-04:00"},
		{"date at midnight", "Months", 1, "2027-01-31", "2027-03-03T00:00:00-05:00"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := flow.ScheduledPath{Unit: tc.unit, Offset: tc.offset}
			if tc.value != nil {
				p.Source = "When__c"
			}
			got, ok := DueAt(p, map[string]any{"When__c": tc.value}, trigger, loc)
			if !ok || got.In(loc).Format(time.RFC3339) != tc.want {
				t.Fatalf("got %v, %t; want %s", got, ok, tc.want)
			}
		})
	}
	got, ok := DueAt(flow.ScheduledPath{Async: true}, nil, trigger, loc)
	if !ok || !got.Equal(trigger) {
		t.Fatalf("async got %v, %t; want %v", got, ok, trigger)
	}
}

func TestDueAtEmptySource(t *testing.T) {
	for _, v := range []any{nil, "", "invalid", 123} {
		if got, ok := DueAt(flow.ScheduledPath{Source: "When", Unit: "Days"}, map[string]any{"When": v}, time.Time{}, time.UTC); ok {
			t.Errorf("source %v scheduled at %v", v, got)
		}
	}
}

func checkOccurrence(t *testing.T, frequency, start, clock, after, want string) {
	t.Helper()
	loc := newYork(t)
	parse := func(s string) time.Time {
		v, err := time.ParseInLocation(time.DateTime, s, loc)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	got, ok := NextOccurrence(flow.Schedule{Frequency: frequency, StartDate: start, StartTime: clock}, parse(after), loc)
	if want == "" {
		if ok {
			t.Errorf("unexpected occurrence %v", got)
		}
		return
	}
	if !ok || !got.Equal(parse(want)) {
		t.Errorf("after %s got %v, %t; want %s", after, got, ok, want)
	}
}
func TestNextOccurrenceDaily(t *testing.T) {
	checkOccurrence(t, "Daily", "2027-02-02", "09:12:34", "2027-02-01 10:00:00", "2027-02-02 09:12:34")
	checkOccurrence(t, "Daily", "2027-02-02", "09:12:34", "2027-02-04 09:12:34", "2027-02-05 09:12:34")
}
func TestNextOccurrenceWeekly(t *testing.T) {
	checkOccurrence(t, "Weekly", "2027-03-06", "09:00:00", "2027-03-16 11:00:00", "2027-03-20 09:00:00")
	checkOccurrence(t, "Weekly", "2027-03-06", "09:00:00", "2027-03-20 09:00:00", "2027-03-27 09:00:00")
}
func TestNextOccurrenceOncePassed(t *testing.T) {
	for _, after := range []string{"2027-02-02 09:00:00", "2027-02-03 00:00:00"} {
		checkOccurrence(t, "Once", "2027-02-02", "09:00:00", after, "")
	}
	checkOccurrence(t, "Once", "2027-02-02", "09:00:00", "2027-02-02 08:59:59", "2027-02-02 09:00:00")
}
func TestNextOccurrenceDST(t *testing.T) {
	for _, date := range []string{"2027-03-13", "2027-03-14", "2027-03-15"} {
		checkOccurrence(t, "Daily", "2027-03-13", "09:00:00", date+" 08:59:59", date+" 09:00:00")
	}
	checkOccurrence(t, "Daily", "2027-03-14", "02:30:00", "2027-03-14 00:00:00", "2027-03-14 02:30:00")
	checkOccurrence(t, "Daily", "2027-03-14", "02:30:00", "2027-03-14 12:00:00", "2027-03-15 02:30:00")
}
func TestOrgLocation(t *testing.T) {
	for _, tz := range []string{"", "Unknown/Zone"} {
		if OrgLocation(tz) != time.UTC {
			t.Errorf("%q should use UTC", tz)
		}
	}
	if OrgLocation("America/New_York").String() != "America/New_York" {
		t.Error("lost org zone")
	}
}
