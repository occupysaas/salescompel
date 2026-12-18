package run

import (
	"testing"
	"time"
)

func scheduledProbe(t *testing.T) (*recordFixture, string) {
	t.Helper()
	f := afterProbe(t)
	xml := "<Flow><label>Queue</label><processType>AutoLaunchedFlow</processType><start><object>Opportunity</object><triggerType>RecordAfterSave</triggerType><recordTriggerType>CreateAndUpdate</recordTriggerType>" + nameFilter("pass") + "<doesRequireRecordChangedToMeetCriteria>true</doesRequireRecordChangedToMeetCriteria>"
	const connector = "<connector><targetReference>Step</targetReference></connector>"
	for _, body := range []string{
		"<name>Before</name><timeSource>RecordTriggerEvent</timeSource><offsetNumber>-1</offsetNumber><offsetUnit>Minutes</offsetUnit>",
		"<name>Close</name><timeSource>RecordField</timeSource><recordField>CloseDate</recordField><offsetNumber>0</offsetNumber><offsetUnit>Days</offsetUnit>",
		"<pathType>AsyncAfterCommit</pathType>",
	} {
		xml += "<scheduledPaths>" + connector + body + "</scheduledPaths>"
	}
	activateBefore(t, f, "Queue", xml+"</start>"+createTask("Step", "later", "")+"</Flow>")
	_, err := f.db.Exec(t.Context(), "UPDATE sc_catalog.settings SET time_zone_sid_key='America/Los_Angeles' WHERE tenant_id=$1", f.p.Tenant)
	check(t, err)
	id, err := f.tx.Create(t.Context(), "Opportunity", map[string]any{"Name": "pass", "CloseDate": "2099-01-01", "StageName": "Prospecting"})
	check(t, err)
	return f, id
}

func pendingTimes(t *testing.T, f *recordFixture, id string) map[string]time.Time {
	t.Helper()
	rows, err := f.db.Query(t.Context(), `SELECT path_name,due_at FROM sc_flow.scheduled_items WHERE tenant_id=$1 AND record_id=$2 AND state='pending'`, f.p.Tenant, id)
	check(t, err)
	defer rows.Close()
	out := map[string]time.Time{}
	for rows.Next() {
		var path string
		var due time.Time
		check(t, rows.Scan(&path, &due))
		if _, ok := out[path]; ok {
			t.Fatal("duplicate", path)
		}
		out[path] = due
	}
	check(t, rows.Err())
	return out
}

func TestAfterSaveQueuesPaths(t *testing.T) {
	f, id := scheduledProbe(t)
	p := pendingTimes(t, f, id)
	if len(p) != 3 || p["AsyncAfterCommit"].Sub(p["Before"]) != time.Minute || p["Close"].UTC().Format(time.RFC3339) != "2099-01-01T08:00:00Z" {
		t.Fatal(p)
	}
	wantTasks(t, f)
}

func TestAfterSaveCancelsWhenNoLongerMatching(t *testing.T) {
	f, id := scheduledProbe(t)
	check(t, f.tx.Update(t.Context(), "Opportunity", id, map[string]any{"Name": "fail"}))
	if p := pendingTimes(t, f, id); len(p) != 0 {
		t.Fatal(p)
	}
	// Changing the source and re-entering in one save produces one pending field path.
	check(t, f.tx.Update(t.Context(), "Opportunity", id, map[string]any{"Name": "pass", "CloseDate": "2099-02-01"}))
	if p := pendingTimes(t, f, id); len(p) != 3 || p["Close"].UTC().Format(time.RFC3339) != "2099-02-01T08:00:00Z" {
		t.Fatal(p)
	}

}

func TestAfterSaveRetimesOnSourceChange(t *testing.T) {
	f, id := scheduledProbe(t)
	for _, date := range []string{"2099-01-02", "2000-01-01", "2099-01-03"} {
		check(t, f.tx.Update(t.Context(), "Opportunity", id, map[string]any{"CloseDate": date}))
		p := pendingTimes(t, f, id)
		if date == "2000-01-01" {
			if len(p) != 2 {
				t.Fatal(p)
			}
		} else if len(p) != 3 || p["Close"].UTC().Format(time.RFC3339) != date+"T08:00:00Z" {
			t.Fatal(p)
		}
	}
}

func TestDeleteRemovesPendingItems(t *testing.T) {
	f, id := scheduledProbe(t)
	_, err := f.db.Exec(t.Context(), "UPDATE sc_flow.scheduled_items SET state='running' WHERE tenant_id=$1 AND path_name='Close'", f.p.Tenant)
	check(t, err)
	check(t, f.tx.Delete(t.Context(), "Opportunity", id))
	var states []string
	check(t, f.db.QueryRow(t.Context(), "SELECT array_agg(state) FROM sc_flow.scheduled_items WHERE tenant_id=$1 AND record_id=$2", f.p.Tenant, id).Scan(&states))
	if len(states) != 1 || states[0] != "running" {
		t.Fatal(states)
	}
}
