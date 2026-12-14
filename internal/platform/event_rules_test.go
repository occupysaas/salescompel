package platform

import (
	"context"
	"testing"
)

func TestEventRules(t *testing.T) {
	f := newWriteFixture(t)
	if code, out := f.do("PATCH", "sobjects/User/"+f.user, `{"TimeZoneSidKey":"America/Los_Angeles"}`, false); code != 204 {
		t.Fatal(code, out)
	}
	code, out := f.do("POST", "sobjects/Event", "{}", false)
	if code != 400 {
		t.Fatal(code, out)
	}
	errs, ok := out.([]any)
	if !ok || len(errs) != 2 {
		t.Fatal(out)
	}
	for i, field := range []string{"DurationInMinutes", "ActivityDateTime"} {
		e := errs[i].(map[string]any)
		if e["message"] != "Required fields are missing: ["+field+"]" || e["errorCode"] != "REQUIRED_FIELD_MISSING" {
			t.Fatal(e)
		}
	}
	id := f.created("Event", `{"StartDateTime":"2027-01-05T02:30:00Z","DurationInMinutes":60,"WhatId":"`+f.account+`"}`)
	check := func(predicate string) {
		t.Helper()
		if f.setupCount("select count(*) from events where tenant_id=$1 and id=$2 and "+predicate, id) != 1 {
			t.Fatal(predicate)
		}
	}
	check("activity_date='2027-01-04' and end_date='2027-01-05' and activity_date_time=start_date_time and end_date_time='2027-01-05T03:30Z' and account_id=what_id and what_count=1 and who_count=0 and show_as='Busy' and event_subtype='Event'")
	patch := func(body string) {
		t.Helper()
		if code, out := f.do("PATCH", "sobjects/Event/"+id, body, false); code != 204 {
			t.Fatal(code, out)
		}
	}
	patch(`{"IsAllDayEvent":true}`)
	check("is_all_day_event and activity_date='2027-01-04' and start_date_time='2027-01-04T00:00Z' and activity_date_time is null and duration_in_minutes=1440 and end_date_time=start_date_time and end_date='2027-01-04'")
	patch(`{"IsAllDayEvent":false}`)
	check("not is_all_day_event and start_date_time='2027-01-04T00:00Z' and activity_date_time=start_date_time and activity_date='2027-01-03' and duration_in_minutes=1440 and end_date_time='2027-01-05T00:00Z' and end_date='2027-01-05'")

	id = f.created("Event", `{"StartDateTime":"2027-01-05T02:30:00Z","DurationInMinutes":60}`)
	patch(`{"DurationInMinutes":90}`)
	check("end_date_time='2027-01-05T04:00Z'")
	patch(`{"EndDateTime":"2027-01-05T04:30:00Z"}`)
	check("duration_in_minutes=120")
	patch(`{"ActivityDateTime":"2027-01-06T02:30:00Z"}`)
	check("start_date_time=activity_date_time and activity_date='2027-01-05' and end_date_time='2027-01-06T04:30Z'")
	id = f.created("Event", `{"ActivityDate":"2027-01-05","IsAllDayEvent":true,"DurationInMinutes":2880}`)
	check("start_date_time='2027-01-05T00:00Z' and end_date_time='2027-01-06T00:00Z' and end_date='2027-01-06' and activity_date_time is null")

	patch(`{"ActivityDateTime":"2027-01-10T02:30:00Z"}`)
	check("start_date_time='2027-01-10T00:00Z' and end_date='2027-01-11' and activity_date_time is null")

	code, out = f.do("POST", "sobjects/Event", `{"IsRecurrence":true}`, false)
	if code != 400 {
		t.Fatal(code, out)
	}
	wantFields(t, "recurrence", out, "IsRecurrence")
	err := as(t, f, f.user, func(s *Store, p Principal) error {
		p.Load = true
		var err error
		id, err = s.recordTx(p).Create(context.Background(), "Event", map[string]any{
			"StartDateTime": "2027-01-05T02:30:00Z", "DurationInMinutes": "60", "IsRecurrence": true, "WhoCount": "3", "EndDate": "2027-01-07",
		})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	check("is_recurrence and who_count=3 and what_count=0 and end_date='2027-01-07'")
}
