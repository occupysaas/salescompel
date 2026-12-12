package records

import (
	"context"
	"maps"
	"strconv"
	"time"

	"salescompel/internal/fieldtype"
)

// Dates use the YYYY-MM-DD representation returned by fieldtype.ParseDate.
type eventTimes struct {
	Start, End, ActivityDateTime *time.Time
	Duration                     *int
	AllDay                       bool
	ActivityDate, EndDate        *string
}

func missingEventField(name string) *APIError {
	return &APIError{Status: 400, Code: "REQUIRED_FIELD_MISSING", Message: "Required fields are missing: [" + name + "]", Fields: []string{name}}
}

func normalizeEventTimes(in eventTimes, zone *time.Location) (eventTimes, error) {
	if in.Start == nil {
		in.Start = in.ActivityDateTime
	}
	if in.AllDay && in.ActivityDate != nil {
		midnight, err := time.Parse(time.DateOnly, *in.ActivityDate)
		if err != nil {
			return in, err
		}
		in.Start = &midnight
	}
	if in.Start == nil {
		if in.AllDay {
			return in, missingEventField("ActivityDate")
		}
		err := missingEventField("DurationInMinutes")
		err.Additional = []*APIError{missingEventField("ActivityDateTime")}
		return in, err
	}
	start := in.Start.UTC()
	if in.AllDay {
		start = start.Truncate(24 * time.Hour)
	}
	in.Start = &start
	const day = 1440
	var minutes int
	switch {
	case in.Duration != nil:
		minutes = *in.Duration
	case in.End != nil:
		minutes = int(in.End.Sub(start) / time.Minute)
		if in.AllDay {
			minutes += day
		}
	case in.AllDay:
		minutes = day
	default:
		return in, missingEventField("DurationInMinutes")
	}
	if minutes < 0 || in.End != nil && in.End.Before(start) {
		return in, fieldProblem("FIELD_INTEGRITY_EXCEPTION", "Event duration cannot be negative", "EndDateTime")
	}
	if minutes > 14*day || in.End != nil && in.End.After(start.Add(14*24*time.Hour)) {
		return in, fieldProblem("FIELD_INTEGRITY_EXCEPTION", "An event can't last longer than 14 days.", "EndDateTime")
	}
	if in.AllDay && (minutes == 0 || minutes%day != 0) {
		return in, fieldProblem("FIELD_INTEGRITY_EXCEPTION", "All-day event duration must be a positive multiple of 1440 minutes.", "DurationInMinutes")
	}
	elapsed := minutes
	if in.AllDay {
		elapsed -= day
	}
	end := start.Add(time.Duration(elapsed) * time.Minute)
	if in.End != nil {
		if (in.Duration != nil || in.AllDay) && !in.End.Equal(end) {
			return in, fieldProblem("INVALID_FIELD_FOR_INSERT_UPDATE", "Duration and EndDateTime must match.", "DurationInMinutes")
		}
		end = in.End.UTC()
	}
	if zone == nil || in.AllDay {
		zone = time.UTC
	}
	first, last := start.In(zone).Format(time.DateOnly), end.UTC().Format(time.DateOnly)
	in.ActivityDate, in.EndDate = &first, &last
	in.Duration, in.End = &minutes, &end
	in.ActivityDateTime = in.Start
	if in.AllDay {
		in.ActivityDateTime = nil
	}
	return in, nil
}

func eventBefore(ctx context.Context, db database, p Principal, op, id string, data, extra map[string]any) error {
	row, err := activityBefore(ctx, db, p, "Event", op, id, data, extra)
	if err != nil {
		return err
	}
	zone := p.Location
	if zone == nil {
		zone = time.UTC
	}
	toAllDay := op == "update" && data["IsAllDayEvent"] == true && row["IsAllDayEvent"] != true
	if op == "update" {
		changed := false
		for _, name := range []string{"StartDateTime", "ActivityDateTime", "DurationInMinutes", "EndDateTime", "ActivityDate", "IsAllDayEvent"} {
			if _, ok := data[name]; ok {
				changed = true
				break
			}
		}
		if !changed {
			return nil
		}
		// A changed endpoint replaces the stored duration. A moved start or a
		// changed duration replaces the stored endpoint.
		_, endSent := data["EndDateTime"]
		_, durationSent := data["DurationInMinutes"]
		if toAllDay && !endSent && !durationSent {
			delete(row, "DurationInMinutes")
		}
		if data["EndDateTime"] != nil {
			delete(row, "DurationInMinutes")
		} else if duration, sent := data["DurationInMinutes"]; !sent || duration != nil {
			delete(row, "EndDateTime")
		}
		if _, ok := data["ActivityDateTime"]; ok {
			delete(row, "ActivityDate")
			delete(row, "StartDateTime")
		}
		if _, ok := data["StartDateTime"]; ok {
			delete(row, "ActivityDateTime")
			delete(row, "ActivityDate")
		}
	}
	maps.Copy(row, data)
	instant := func(name string) *time.Time {
		t, err := fieldtype.ParseDateTime(row[name])
		if err != nil {
			return nil
		}
		return &t
	}
	// Caller values have passed catalog validation; hookRow supplies the same
	// strings and JSON numbers for stored values.
	in := eventTimes{Start: instant("StartDateTime"), End: instant("EndDateTime"), ActivityDateTime: instant("ActivityDateTime"), AllDay: row["IsAllDayEvent"] == true}
	if date, ok := row["ActivityDate"].(string); ok && date != "" {
		in.ActivityDate = &date
	}
	if v := row["DurationInMinutes"]; v != nil && v != "" {
		f, err := p.Catalog.Field("Event", "DurationInMinutes")
		if err != nil {
			return err
		}
		n, _, err := coerce(f, v)
		if err != nil {
			return err
		}
		minutes, err := strconv.Atoi(n.(string))
		if err != nil {
			return err
		}
		in.Duration = &minutes
	}
	if _, dateSent := data["ActivityDate"]; toAllDay && !dateSent && in.Start != nil {
		date := in.Start.In(zone).Format(time.DateOnly)
		in.ActivityDate = &date
	}
	out, err := normalizeEventTimes(in, zone)
	if err != nil {
		return err
	}
	data["StartDateTime"] = fieldtype.FormatDateTime(*out.Start)
	data["EndDateTime"] = fieldtype.FormatDateTime(*out.End)
	data["DurationInMinutes"] = strconv.Itoa(*out.Duration)
	if _, supplied := data["ActivityDate"]; !p.Load || !supplied {
		data["ActivityDate"] = *out.ActivityDate
	}
	if _, supplied := data["ActivityDateTime"]; !p.Load || !supplied {
		data["ActivityDateTime"] = nil
		if out.ActivityDateTime != nil {
			data["ActivityDateTime"] = fieldtype.FormatDateTime(*out.ActivityDateTime)
		}
	}
	setActivityDerived(p, data, extra, "EndDate", "end_date", *out.EndDate)
	return nil
}
