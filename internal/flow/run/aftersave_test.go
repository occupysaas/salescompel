package run

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"salescompel/internal/records"
	"salescompel/internal/soql"
)

// installAfter activates an after-save flow; body holds its elements and the
// start connects to the element named Step.
func installAfter(t *testing.T, f *recordFixture, name, object, op, order, entry, body string) {
	t.Helper()
	xml := fmt.Sprintf("<Flow><label>Label %s</label><processType>AutoLaunchedFlow</processType>%s<start><object>%s</object><triggerType>RecordAfterSave</triggerType><recordTriggerType>%s</recordTriggerType>%s<connector><targetReference>Step</targetReference></connector></start>%s</Flow>", name, order, object, op, entry, body)
	activateBefore(t, f, name, xml)
}

// afterProbe is recordProbe whose user also exists as a User record, so the
// Tasks the flows create have a valid owner.
func afterProbe(t *testing.T) *recordFixture {
	t.Helper()
	f := recordProbe(t)
	_, err := f.db.Exec(t.Context(), `INSERT INTO sc_setup.users(id,tenant_id,username,username_canonical,last_name,alias,email,profile_id,time_zone_sid_key,locale_sid_key,language_locale_key,email_encoding_key)
 SELECT $1,$2,$3,$3,'User','std',$3,id,'America/Los_Angeles','en_US','en_US','UTF-8' FROM sc_setup.profiles WHERE tenant_id=$2 AND name='System Administrator'`, f.p.User, f.p.Tenant, f.p.Tenant+"@example.invalid")
	check(t, err)
	return f
}

// createTask is a Create Records element that adds a Task with this Subject.
func createTask(name, subject, next string) string {
	connector := ""
	if next != "" {
		connector = "<connector><targetReference>" + next + "</targetReference></connector>"
	}
	return "<recordCreates><name>" + name + "</name>" + connector + "<inputAssignments><field>Subject</field><value><stringValue>" + subject + "</stringValue></value></inputAssignments><object>Task</object></recordCreates>"
}

func taskSubjects(t *testing.T, f *recordFixture) []string {
	t.Helper()
	res, err := f.tx.Query(t.Context(), "SELECT Subject FROM Task", soql.Options{})
	check(t, err)
	var out []string
	for _, r := range res.Records {
		out = append(out, fmt.Sprint(r["Subject"]))
	}
	slices.Sort(out)
	return out
}

func wantTasks(t *testing.T, f *recordFixture, want ...string) {
	t.Helper()
	slices.Sort(want)
	if got := taskSubjects(t, f); !slices.Equal(got, want) {
		t.Fatalf("tasks = %q, want %q", got, want)
	}
}

func TestAfterSaveRunsOnCreateAndUpdate(t *testing.T) {
	f := afterProbe(t)
	for _, op := range []string{"Create", "CreateAndUpdate", "Update"} {
		installAfter(t, f, op, "Account", op, "", "", createTask("Step", op, ""))
	}
	id, err := f.tx.Create(t.Context(), "Account", map[string]any{"Name": "first"})
	check(t, err)
	wantTasks(t, f, "Create", "CreateAndUpdate")
	check(t, f.tx.Update(t.Context(), "Account", id, map[string]any{"Name": "second"}))
	wantTasks(t, f, "Create", "CreateAndUpdate", "CreateAndUpdate", "Update")
	// Deleting runs no after-save flow.
	check(t, f.tx.Delete(t.Context(), "Account", id))
	wantTasks(t, f, "Create", "CreateAndUpdate", "CreateAndUpdate", "Update")
}

func TestAfterSaveEntryConditions(t *testing.T) {
	for _, tc := range []struct {
		name, entry string
		want        []int // Task count after create, then each update
	}{
		{"every save", nameFilter("pass"), []int{1, 2, 2, 3}},
		{"change required", nameFilter("pass") + "<doesRequireRecordChangedToMeetCriteria>true</doesRequireRecordChangedToMeetCriteria>", []int{1, 1, 1, 2}},
		{"is changed", "<filters><field>Name</field><operator>IsChanged</operator><value><booleanValue>true</booleanValue></value></filters>", []int{0, 0, 1, 2}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := afterProbe(t)
			installAfter(t, f, "Hit", "Account", "CreateAndUpdate", "", tc.entry, createTask("Step", "Hit", ""))
			id, err := f.tx.Create(t.Context(), "Account", map[string]any{"Name": "pass"})
			check(t, err)
			counts := []int{len(taskSubjects(t, f))}
			for _, data := range []map[string]any{{"Description": "same name"}, {"Name": "fail"}, {"Name": "pass"}} {
				check(t, f.tx.Update(t.Context(), "Account", id, data))
				counts = append(counts, len(taskSubjects(t, f)))
			}
			if !slices.Equal(counts, tc.want) {
				t.Fatalf("task counts = %v, want %v", counts, tc.want)
			}
		})
	}
}

// appendSelf reads the record's stored Description and saves it back with
// name appended, so the stored value records the order the flows ran in.
func appendSelf(name string) string {
	return `<recordLookups><name>Step</name><connector><targetReference>Save</targetReference></connector><object>Account</object><getFirstRecordOnly>true</getFirstRecordOnly>
 <filters><field>Id</field><operator>EqualTo</operator><value><elementReference>$Record.Id</elementReference></value></filters>
 <outputAssignments><assignToReference>$Record.Description</assignToReference><field>Description</field></outputAssignments></recordLookups>
 <textTemplates><name>Next</name><text>{!$Record.Description}` + name + `</text></textTemplates>
 <recordUpdates><name>Save</name><inputReference>$Record</inputReference><inputAssignments><field>Description</field><value><elementReference>Next</elementReference></value></inputAssignments></recordUpdates>`
}

func TestAfterSaveOrder(t *testing.T) {
	f := afterProbe(t)
	for _, p := range [][2]string{{"Late", "1500"}, {"B", "2"}, {"Early", "1"}, {"a", "2"}, {"Z", ""}, {"M", ""}} {
		order := ""
		if p[1] != "" {
			order = "<triggerOrder>" + p[1] + "</triggerOrder>"
		}
		installAfter(t, f, p[0], "Account", "Create", order, "", appendSelf(p[0]))
	}
	_, err := f.db.Exec(t.Context(), "UPDATE sc_catalog.flow_versions SET deployed_at=deployed_at - interval '1 day' WHERE label='Label Z' AND tenant_id=$1", f.p.Tenant)
	check(t, err)
	_, err = f.tx.Create(t.Context(), "Account", map[string]any{"Name": "test", "Description": "x"})
	check(t, err)
	beforeValue(t, f, "xEarlyaBZMLate")
}

func TestAfterSaveSeesStoredRecord(t *testing.T) {
	f := afterProbe(t)
	installBefore(t, f, "B", "Create", "", "")
	entry := "<filters><field>CreatedDate</field><operator>IsNull</operator><value><booleanValue>false</booleanValue></value></filters>"
	body := `<textTemplates><name>Seen</name><text>{!$Record.Id}|{!$Record.Description}</text></textTemplates>
 <recordCreates><name>Step</name><inputAssignments><field>Subject</field><value><elementReference>Seen</elementReference></value></inputAssignments><object>Task</object></recordCreates>`
	installAfter(t, f, "Seen", "Account", "Create", "", entry, body)
	id, err := f.tx.Create(t.Context(), "Account", map[string]any{"Name": "test", "Description": "x"})
	check(t, err)
	wantTasks(t, f, id+"|xB")
}

func TestAfterSaveMasterSaveRunsNoFlow(t *testing.T) {
	f := afterProbe(t)
	rollupPair(t, f, "count", "")
	installAfter(t, f, "Hit", "Account", "Update", "", "", createTask("Step", "Hit", ""))
	id, err := f.tx.Create(t.Context(), "Account", map[string]any{"Name": "master"})
	check(t, err)
	// A unit of its own, so the recursive-save skip can't hide the master save.
	ctx := records.BeginUnit(t.Context())
	_, err = f.tx.Create(ctx, "Detail__c", map[string]any{"Name": "detail", "Master__c": id})
	check(t, err)
	check(t, f.tx.EndUnit(ctx))
	wantTasks(t, f)
	if got := rollupTotal(t, f); got != "1" {
		t.Fatal(got)
	}
}

func TestAfterSaveNoFlowsNoCost(t *testing.T) {
	f := afterProbe(t)
	counter := &listingCounter{Tx: f.db}
	f.db = counter
	// A flow on another object lists definitions but costs Account nothing.
	installAfter(t, f, "Other", "Contact", "CreateAndUpdate", "", "", createTask("Step", "Other", ""))
	reloadBefore(t, f)
	var ids []string
	for range 3 {
		id, err := f.tx.Create(t.Context(), "Account", map[string]any{"Name": "test"})
		check(t, err)
		ids = append(ids, id)
	}
	// Updates in a fresh unit, where the recursive-save skip doesn't apply.
	counter.listings = 0
	ctx, a := f.tx.Automation(t.Context())
	for _, id := range ids {
		check(t, f.tx.Update(ctx, "Account", id, map[string]any{"Name": "updated"}))
		check(t, f.tx.Update(t.Context(), "Account", id, map[string]any{"Name": "again"}))
	}
	if counter.listings != 4 {
		t.Fatalf("listed active definitions %d times, want once per unit", counter.listings)
	}
	// No stored-row read either: Account has no after-save flow.
	if counter.rowReads != 0 {
		t.Fatalf("read stored rows %d times", counter.rowReads)
	}
	check(t, a.Reserve(100, 150, 10000))
	wantTasks(t, f)
}

func TestAfterSaveErrorShapes(t *testing.T) {
	prefix := "We can't save this record because the “L” process failed. Give your Salesforce admin these details. CANNOT_EXECUTE_FLOW_TRIGGER: "
	for _, tc := range []struct {
		err           error
		code, message string
	}{
		{&FlowError{Code: "REQUIRED_FIELD_MISSING", Message: missingLastName}, "REQUIRED_FIELD_MISSING", prefix + missingLastName},
		{&FlowError{Code: "CANNOT_EXECUTE_FLOW_TRIGGER", Message: "Division by zero"}, "CANNOT_EXECUTE_FLOW_TRIGGER", prefix + "Division by zero"},
		{&records.APIError{Status: 400, Code: "INVALID_TYPE", Message: "Unsupported object"}, "CANNOT_EXECUTE_FLOW_TRIGGER", prefix + "INVALID_TYPE: Unsupported object"},
	} {
		var api *records.APIError
		if err := afterSaveError("L", tc.err); !errors.As(err, &api) || api.Status != 400 || api.Code != tc.code || api.Message != tc.message || api.Fields == nil || len(api.Fields) != 0 {
			t.Fatalf("%v -> %#v", tc.err, err)
		}
	}
	var limit *records.LimitError
	if err := afterSaveError("L", &records.LimitError{Message: "Too many DML statements: 151"}); !errors.As(err, &limit) || limit.Message != prefix+limitMessage {
		t.Fatal(err)
	}
	infra := &records.APIError{Status: 500, Code: "UNKNOWN_EXCEPTION", Message: "boom"}
	if err := afterSaveError("L", infra); err != infra {
		t.Fatal(err)
	}
	if err := afterSaveError("L", errors.New("conn reset")); err == nil || strings.Contains(err.Error(), "process failed") {
		t.Fatal(err)
	}
}
