package platform

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"salescompel/internal/bulk"
)

func taskAccount(t *testing.T, f writeFixture) string {
	return mustCreate(t, f, f.user, "Account", map[string]any{"Name": "Parent"})
}

func taskLead(t *testing.T, f writeFixture) string {
	return mustCreate(t, f, f.user, "Lead", map[string]any{"Company": "Company", "LastName": "Lead"})
}

func taskContact(t *testing.T, f writeFixture, a string) string {
	return mustCreate(t, f, f.user, "Contact", map[string]any{"AccountId": a, "LastName": "Contact"})
}

func taskError(t *testing.T, f writeFixture, data map[string]any, msg string, fields ...string) {
	t.Helper()
	_, err := createAs(t, f, f.user, "Task", data)
	var api *APIError
	if !errors.As(err, &api) || api.Code != "FIELD_INTEGRITY_EXCEPTION" || api.Message != msg || !slices.Equal(api.Fields, fields) {
		t.Fatalf("got %+v, want %s %v", err, msg, fields)
	}
}

func TestTaskLeadWithWhatRefused(t *testing.T) {
	f := newWriteFixture(t)
	taskError(t, f, map[string]any{"WhoId": taskLead(t, f), "WhatId": taskAccount(t, f)}, "field integrity exception: WhoId, WhatId (cannot specify whatID with lead whoID: 1)", "WhoId", "WhatId")
}

func TestTaskWhatWrongType(t *testing.T) {
	f := newWriteFixture(t)
	id := taskLead(t, f)[:15]
	taskError(t, f, map[string]any{"WhatId": id}, "Related To ID: id value of incorrect type: "+id, "WhatId")
}

func TestTaskWhoWrongType(t *testing.T) {
	f := newWriteFixture(t)
	id := taskAccount(t, f)
	taskError(t, f, map[string]any{"WhoId": id}, "Name ID: id value of incorrect type: "+id, "WhoId")
}

func TestTaskMissingWhatRecord(t *testing.T) {
	f := newWriteFixture(t)
	id := taskAccount(t, f)
	if err := deleteAs(t, f, f.user, "Account", id); err != nil {
		t.Fatal(err)
	}
	_, err := createAs(t, f, f.user, "Task", map[string]any{"WhatId": id})
	wantCode(t, "deleted account", err, "ENTITY_IS_DELETED")
}

func checkTask(t *testing.T, f writeFixture, data, want map[string]any) string {
	t.Helper()
	id := mustCreate(t, f, f.user, "Task", data)
	var fields []string
	for k := range want {
		fields = append(fields, k)
	}
	row := queryAs(t, f, f.user, "SELECT "+strings.Join(fields, ",")+" FROM Task WHERE Id='"+id+"'").Records[0]
	for k, v := range want {
		if fmt.Sprint(row[k]) != fmt.Sprint(v) {
			t.Errorf("%s = %v, want %v", k, row[k], v)
		}
	}
	return id
}

func TestTaskFifteenCharIDs(t *testing.T) {
	f := newWriteFixture(t)
	a := taskAccount(t, f)
	c := taskContact(t, f, a)
	checkTask(t, f, map[string]any{"WhatId": a[:15], "WhoId": c[:15]}, map[string]any{"WhoId": c, "WhatId": a, "AccountId": a, "WhoCount": 1, "WhatCount": 1})
}

func TestTaskAccountFromWhatOpp(t *testing.T) {
	f := newWriteFixture(t)
	a := taskAccount(t, f)
	d := opportunityData()
	d["AccountId"] = a
	opp := mustCreate(t, f, f.user, "Opportunity", d)
	checkTask(t, f, map[string]any{"WhatId": opp}, map[string]any{"AccountId": a})
}

func TestTaskAccountWhatBeatsWho(t *testing.T) {
	f := newWriteFixture(t)
	a := taskAccount(t, f)
	checkTask(t, f, map[string]any{"WhatId": a, "WhoId": taskContact(t, f, taskAccount(t, f))}, map[string]any{"AccountId": a})
}

func TestTaskAccountFromWhoContact(t *testing.T) {
	f := newWriteFixture(t)
	a := taskAccount(t, f)
	checkTask(t, f, map[string]any{"WhoId": taskContact(t, f, a)}, map[string]any{"AccountId": a})
}

func TestTaskLeadNoAccount(t *testing.T) {
	f := newWriteFixture(t)
	checkTask(t, f, map[string]any{"WhoId": taskLead(t, f)}, map[string]any{"AccountId": nil, "WhoCount": 1, "WhatCount": 0})
}

func TestTaskCompletedSetsClosed(t *testing.T) {
	f := newWriteFixture(t)
	id := checkTask(t, f, map[string]any{"Status": "Completed", "Priority": "High"}, map[string]any{"IsClosed": true, "IsHighPriority": true})
	if f.setupCount("SELECT count(*) FROM public.tasks WHERE tenant_id=$1 AND id=$2 AND completed_date_time=created_date", id) != 1 {
		t.Fatal("completion timestamp differs from audit timestamp")
	}
	if err := updateAs(t, f, f.user, "Task", id, map[string]any{"Status": "Completed", "Priority": "Normal"}); err != nil {
		t.Fatal(err)
	}
	if f.setupCount("SELECT count(*) FROM public.tasks WHERE tenant_id=$1 AND id=$2 AND completed_date_time=created_date AND NOT is_high_priority", id) != 1 {
		t.Fatal("repeated close changed completion time or failed to reset priority")
	}
}

func TestTaskReopenClearsCompleted(t *testing.T) {
	f := newWriteFixture(t)
	id := mustCreate(t, f, f.user, "Task", map[string]any{"Status": "Completed"})
	if err := updateAs(t, f, f.user, "Task", id, map[string]any{"Status": "In Progress"}); err != nil {
		t.Fatal(err)
	}
	if f.setupCount("SELECT count(*) FROM public.tasks WHERE tenant_id=$1 AND id=$2 AND NOT is_closed AND completed_date_time IS NULL", id) != 1 {
		t.Fatal("task did not reopen")
	}
}

func TestTaskUnknownStatusOpen(t *testing.T) {
	f := newWriteFixture(t)
	checkTask(t, f, map[string]any{"Status": "Other"}, map[string]any{"Status": "Other", "IsClosed": false})
}

func TestTaskNoSubjectAccepted(t *testing.T) {
	f := newWriteFixture(t)
	checkTask(t, f, map[string]any{}, map[string]any{"TaskSubtype": "Task", "WhoCount": 0, "WhatCount": 0})
}

func TestTaskRecurrenceRefused(t *testing.T) {
	f := newWriteFixture(t)
	taskError(t, f, map[string]any{"IsRecurrence": true}, "Recurring activities aren't supported yet.", "IsRecurrence")
}

func TestTaskLoadKeepsRecurrence(t *testing.T) {
	f := newWriteFixture(t)
	var id string
	err := as(t, f, f.user, func(s *Store, p Principal) error {
		p.Load = true
		var e error
		id, e = s.recordTx(p).Create(context.Background(), "Task", map[string]any{"IsRecurrence": true, "Status": "Completed", "IsClosed": false, "WhoCount": "3"})
		return e
	})
	if err != nil {
		t.Fatal(err)
	}
	if f.setupCount("SELECT count(*) FROM public.tasks WHERE tenant_id=$1 AND id=$2 AND is_recurrence AND NOT is_closed AND who_count=3 AND what_count=0", id) != 1 {
		t.Fatal("load lost source values or defaults")
	}
}

func TestTaskBulkMixedRows(t *testing.T) {
	f := newWriteFixture(t)
	p := bulkAs(t, f, f.user)
	j := bulkRun(t, f, p, bulk.JobSpec{Object: "Task", Operation: "insert"}, "Subject,WhoId,WhatId\nBefore,,\nInvalid,"+taskLead(t, f)+","+taskAccount(t, f)+"\nAfter,,\n")
	failed := bulkFile(t, f, p, j.ID, bulk.ResultFailed)
	if j.RecordsFailed != 1 || !strings.Contains(failed, "FIELD_INTEGRITY_EXCEPTION") || f.setupCount("SELECT count(*) FROM public.tasks WHERE tenant_id=$1 AND subject IN ('Before','After')") != 2 {
		t.Fatalf("%+v %s", j, failed)
	}
}

func TestTaskPatchWhatWithStoredLeadRefused(t *testing.T) {
	f := newWriteFixture(t)
	id := mustCreate(t, f, f.user, "Task", map[string]any{"WhoId": taskLead(t, f)})
	err := updateAs(t, f, f.user, "Task", id, map[string]any{"WhatId": taskAccount(t, f)})
	var api *APIError
	if !errors.As(err, &api) || api.Code != "FIELD_INTEGRITY_EXCEPTION" || api.Message != "field integrity exception: WhoId, WhatId (cannot specify whatID with lead whoID: 1)" || !slices.Equal(api.Fields, []string{"WhoId", "WhatId"}) {
		t.Fatalf("unexpected patch result: %v", err)
	}
}

func TestTaskPatchWhoUsesStoredWhat(t *testing.T) {
	f := newWriteFixture(t)
	a := taskAccount(t, f)
	id := mustCreate(t, f, f.user, "Task", map[string]any{"WhatId": a})
	who := taskContact(t, f, taskAccount(t, f))
	if err := updateAs(t, f, f.user, "Task", id, map[string]any{"WhoId": who}); err != nil {
		t.Fatal(err)
	}
	if f.setupCount("SELECT count(*) FROM public.tasks WHERE tenant_id=$1 AND id=$2 AND who_id=$3 AND what_id=$4 AND account_id=$4 AND who_count=1", id, who, a) != 1 {
		t.Fatal("patched WhoId did not preserve the stored WhatId and its account")
	}
}

func TestTaskClearWhatRederivesAccount(t *testing.T) {
	f := newWriteFixture(t)
	a := taskAccount(t, f)
	id := mustCreate(t, f, f.user, "Task", map[string]any{"WhoId": taskContact(t, f, a), "WhatId": taskAccount(t, f)})
	if err := updateAs(t, f, f.user, "Task", id, map[string]any{"WhatId": nil}); err != nil {
		t.Fatal(err)
	}
	if f.setupCount("SELECT count(*) FROM public.tasks WHERE tenant_id=$1 AND id=$2 AND what_id IS NULL AND what_count=0 AND account_id=$3", id, a) != 1 {
		t.Fatal("clearing WhatId did not restore the stored contact's account")
	}
}
