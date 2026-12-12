package records

import (
	"errors"
	"testing"
	"time"
)

func TestEventTimes(t *testing.T) {
	zone, err := time.LoadLocation("America/Los_Angeles")
	if err != nil {
		t.Fatal(err)
	}
	start := time.Date(2027, 1, 5, 2, 30, 0, 0, time.UTC)
	end := start.Add(time.Hour)
	before := start.Add(-time.Second)
	hour, twoDays, tooLong := 60, 2880, 20161
	date := "2027-01-05"
	for _, tc := range []struct {
		name        string
		in          eventTimes
		minutes     int
		first, last string
	}{
		{"duration", eventTimes{Start: &start, Duration: &hour}, 60, "2027-01-04", date},
		{"alias and end", eventTimes{ActivityDateTime: &start, End: &end}, 60, "2027-01-04", date},
		{"consistent", eventTimes{Start: &start, End: &end, Duration: &hour}, 60, "2027-01-04", date},
		{"one day", eventTimes{AllDay: true, ActivityDate: &date}, 1440, date, date},
		{"two days", eventTimes{AllDay: true, ActivityDate: &date, Duration: &twoDays}, 2880, date, "2027-01-06"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := normalizeEventTimes(tc.in, zone)
			if err != nil {
				t.Fatal(err)
			}
			if *got.Duration != tc.minutes || *got.ActivityDate != tc.first || *got.EndDate != tc.last {
				t.Fatalf("%+v", got)
			}
			if tc.in.AllDay {
				if got.ActivityDateTime != nil || got.Start.Format(time.RFC3339) != date+"T00:00:00Z" || got.End.Format(time.RFC3339) != tc.last+"T00:00:00Z" {
					t.Fatal(got)
				}
			} else if !got.Start.Equal(start) || !got.ActivityDateTime.Equal(start) || !got.End.Equal(end) {
				t.Fatal(got)
			}
		})
	}
	for _, tc := range []struct {
		name             string
		in               eventTimes
		code, msg, field string
		count            int
	}{
		{"missing", eventTimes{}, "REQUIRED_FIELD_MISSING", "Required fields are missing: [DurationInMinutes]", "DurationInMinutes", 2},
		{"missing duration", eventTimes{ActivityDateTime: &start}, "REQUIRED_FIELD_MISSING", "Required fields are missing: [DurationInMinutes]", "DurationInMinutes", 1},
		{"mismatch", eventTimes{Start: &start, End: &end, Duration: &twoDays}, "INVALID_FIELD_FOR_INSERT_UPDATE", "Duration and EndDateTime must match.", "DurationInMinutes", 1},
		{"negative", eventTimes{Start: &start, End: &before}, "FIELD_INTEGRITY_EXCEPTION", "Event duration cannot be negative", "EndDateTime", 1},
		{"long", eventTimes{Start: &start, Duration: &tooLong}, "FIELD_INTEGRITY_EXCEPTION", "An event can't last longer than 14 days.", "EndDateTime", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := normalizeEventTimes(tc.in, zone)
			var api *APIError
			if !errors.As(err, &api) || api.Code != tc.code || api.Message != tc.msg || api.Fields[0] != tc.field || len(api.List()) != tc.count {
				t.Fatal(err)
			}
			if tc.count == 2 {
				second := api.List()[1]
				if second.Code != "REQUIRED_FIELD_MISSING" || second.Message != "Required fields are missing: [ActivityDateTime]" || second.Fields[0] != "ActivityDateTime" {
					t.Fatal(second)
				}
			}
		})
	}
	if _, err := normalizeEventTimes(eventTimes{AllDay: true, ActivityDate: &date, Duration: &hour}, zone); err == nil {
		t.Fatal("accepted partial all-day duration")
	}
}
