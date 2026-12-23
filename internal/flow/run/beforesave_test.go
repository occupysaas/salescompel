package run

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/flow"
	"salescompel/internal/metadata"
	"salescompel/internal/policy"
	"salescompel/internal/records"
	"salescompel/internal/soql"
)

func installBefore(t *testing.T, f *recordFixture, name, op, order, entry string) {
	t.Helper()
	xml := fmt.Sprintf("<Flow><label>Label %s</label><processType>AutoLaunchedFlow</processType>%s<start><object>Account</object><triggerType>RecordBeforeSave</triggerType><recordTriggerType>%s</recordTriggerType>%s<connector><targetReference>Mark</targetReference></connector></start><assignments><name>Mark</name><assignmentItems><assignToReference>$Record.Description</assignToReference><operator>Add</operator><value><stringValue>%s</stringValue></value></assignmentItems></assignments></Flow>", name, order, op, entry, name)
	activateBefore(t, f, name, xml)
}

func activateBefore(t *testing.T, f *recordFixture, name, xml string) {
	t.Helper()
	_, _, err := flow.AddVersion(t.Context(), f.db, name, []byte(xml), f.p.User)
	check(t, err)
	report, err := flow.Activate(t.Context(), f.db, name, 1)
	check(t, err)
	if !report.Supported {
		t.Fatal(report)
	}
}

func beforeValue(t *testing.T, f *recordFixture, want string) {
	t.Helper()
	res, err := f.tx.Query(t.Context(), "SELECT Description FROM Account", soql.Options{})
	check(t, err)
	if got := res.Records[0]["Description"]; got != want {
		t.Fatalf("Description = %v, want %q", got, want)
	}
}

func TestBeforeSaveRunsOnCreateAndUpdate(t *testing.T) {
	f := recordProbe(t)
	for _, op := range []string{"Create", "CreateAndUpdate", "Update"} {
		installBefore(t, f, op, op, "", "")
	}
	id, err := f.tx.Create(t.Context(), "Account", map[string]any{"Name": "first", "Description": "x"})
	check(t, err)
	beforeValue(t, f, "xCreateCreateAndUpdate")
	check(t, f.tx.Update(t.Context(), "Account", id, map[string]any{"Name": "second"}))
	beforeValue(t, f, "xCreateCreateAndUpdateCreateAndUpdateUpdate")
}

func nameFilter(name string) string {
	return "<filters><field>Name</field><operator>EqualTo</operator><value><stringValue>" + name + "</stringValue></value></filters>"
}

func TestEntryConditions(t *testing.T) {
	for _, tc := range []struct{ logic, want string }{{"and", "x"}, {"or", "xHit"}, {"1 AND (2 OR 3)", "xHit"}, {"formula", "xHit"}} {
		t.Run(tc.logic, func(t *testing.T) {
			f := recordProbe(t)
			entry := "<filterLogic>" + tc.logic + "</filterLogic>" + nameFilter("pass") + nameFilter("fail") + nameFilter("pass")
			if tc.logic == "formula" {
				entry = "<filterFormula>{!$Record.Name} = &quot;pass&quot;</filterFormula>"
			}
			installBefore(t, f, "Hit", "CreateAndUpdate", "", entry)
			_, err := f.tx.Create(t.Context(), "Account", map[string]any{"Name": "pass", "Description": "x"})
			check(t, err)
			beforeValue(t, f, tc.want)
		})
	}
}

func TestRequireChangeToMeet(t *testing.T) {
	f := recordProbe(t)
	installBefore(t, f, "Hit", "CreateAndUpdate", "", nameFilter("pass")+"<doesRequireRecordChangedToMeetCriteria>true</doesRequireRecordChangedToMeetCriteria>")
	id, err := f.tx.Create(t.Context(), "Account", map[string]any{"Name": "pass", "Description": "x"})
	check(t, err)
	beforeValue(t, f, "xHit")
	for _, step := range [][2]string{{"pass", "xHit"}, {"fail", "xHit"}, {"pass", "xHitHit"}} {
		check(t, f.tx.Update(t.Context(), "Account", id, map[string]any{"Name": step[0]}))
		beforeValue(t, f, step[1])
	}
}

func TestFlowOrder(t *testing.T) {
	f := recordProbe(t)
	for _, p := range [][2]string{{"Late", "1500"}, {"B", "2"}, {"Early", "1"}, {"a", "2"}, {"Z", ""}, {"M", ""}} {
		order := ""
		if p[1] != "" {
			order = "<triggerOrder>" + p[1] + "</triggerOrder>"
		}
		installBefore(t, f, p[0], "Create", order, "")
	}
	_, err := f.db.Exec(t.Context(), "UPDATE sc_catalog.flow_versions SET deployed_at=deployed_at - interval '1 day' WHERE label='Label Z' AND tenant_id=$1", f.p.Tenant)
	check(t, err)
	_, err = f.tx.Create(t.Context(), "Account", map[string]any{"Name": "test", "Description": "x"})
	check(t, err)
	beforeValue(t, f, "xEarlyaBZMLate")
}

func TestFlowsSeeEarlierChanges(t *testing.T) {
	f := recordProbe(t)
	installBefore(t, f, "A", "Create", "<triggerOrder>1</triggerOrder>", "")
	installBefore(t, f, "B", "Create", "<triggerOrder>2</triggerOrder>", strings.Replace(nameFilter("xA"), "Name", "Description", 1))
	_, err := f.tx.Create(t.Context(), "Account", map[string]any{"Name": "test", "Description": "x"})
	check(t, err)
	beforeValue(t, f, "xAB")
}

func TestDeletedFieldFailsSave(t *testing.T) {
	f := recordProbe(t)
	ctx := t.Context()
	_, e := metadata.CreateFieldTx(ctx, f.db, f.p.Tenant, metadata.FieldInput{Object: "Account", Name: "Temporary__c", Label: "Temporary", Type: "Text", Length: 40})
	check(t, e)
	installBefore(t, f, "Gone", "Create", "", strings.Replace(nameFilter("yes"), "Name", "Temporary__c", 1))
	check(t, metadata.DeleteFieldTx(ctx, f.db, f.p.Tenant, "Account", "Temporary__c"))
	reloadBefore(t, f)
	_, err := f.tx.Create(t.Context(), "Account", map[string]any{"Name": "test"})
	var api *records.APIError
	if !errors.As(err, &api) || api.Code != "CANNOT_EXECUTE_FLOW_TRIGGER" || api.Message != "We can't save this record because the “Label Gone” process failed. Give your Salesforce admin these details. The flow can't run: Invalid flow reference: $Record.Temporary__c" || len(api.Fields) != 0 {
		t.Fatalf("save error: %v", err)
	}
	_, err = f.tx.Create(ctx, "Contact", map[string]any{"LastName": "Unaffected"})
	check(t, err)
}

func TestNoFlowsNoCost(t *testing.T) {
	f := recordProbe(t)
	counter := &listingCounter{Tx: f.db}
	f.db = counter
	reloadBefore(t, f)
	ctx, a := f.tx.Automation(t.Context())
	for range 3 {
		id, err := f.tx.Create(ctx, "Account", map[string]any{"Name": "test"})
		check(t, err)
		check(t, f.tx.Update(ctx, "Account", id, map[string]any{"Name": "updated"}))
	}
	if counter.listings != 1 {
		t.Fatalf("listed active definitions %d times", counter.listings)
	}
	check(t, a.Reserve(100, 0, 0))
}

func reloadBefore(t *testing.T, f *recordFixture) {
	var err error
	f.catalog, err = metadata.Load(t.Context(), f.db, f.p.Tenant)
	check(t, err)
	ex, err := policy.ForAPI(f.p, "65.0")
	check(t, err)
	f.tx = records.Bind(f.db, ex, f.catalog)
}

// Observation 7 (#156): a roll-up change runs the master's before-save flows
// with the new total and keeps what they set.
func TestMasterSaveRunsBeforeSaveFlow(t *testing.T) {
	f := recordProbe(t)
	unit := func(fn func(context.Context) error) {
		t.Helper()
		ctx := records.BeginUnit(t.Context())
		check(t, fn(ctx))
		check(t, f.tx.EndUnit(ctx))
	}
	_, err := metadata.CreateObjectTx(t.Context(), f.db, f.p.Tenant, metadata.ObjectInput{Name: "Detail__c", Label: "Detail", PluralLabel: "Details"})
	check(t, err)
	for _, in := range []metadata.FieldInput{
		{Object: "Detail__c", Name: "Master__c", Label: "Master", Type: "MasterDetail", ReferenceTo: "Account"},
		{Object: "Account", Name: "Total__c", Label: "Total", Type: "RollupSummary", Summary: &metadata.Summary{Detail: "Detail__c", ForeignKey: "Master__c", Operation: "count"}},
	} {
		_, err = metadata.CreateFieldTx(t.Context(), f.db, f.p.Tenant, in)
		check(t, err)
	}
	reloadBefore(t, f)
	activateBefore(t, f, "Total", `<Flow><label>Total</label><processType>AutoLaunchedFlow</processType><formulas><name>Text</name><dataType>String</dataType><expression>"flow:" &amp; TEXT({!$Record.Total__c}) &amp; "/" &amp; TEXT(PRIORVALUE({!$Record.Total__c}))</expression></formulas><start><object>Account</object><triggerType>RecordBeforeSave</triggerType><recordTriggerType>Update</recordTriggerType><connector><targetReference>Mark</targetReference></connector></start><assignments><name>Mark</name><assignmentItems><assignToReference>$Record.Description</assignToReference><operator>Assign</operator><value><elementReference>Text</elementReference></value></assignmentItems></assignments></Flow>`)
	var id, detail string
	unit(func(ctx context.Context) (err error) {
		id, err = f.tx.Create(ctx, "Account", map[string]any{"Name": "master", "Description": "x"})
		return err
	})
	beforeValue(t, f, "x")
	for _, want := range []string{"flow:1/0", "flow:2/1"} {
		unit(func(ctx context.Context) (err error) {
			detail, err = f.tx.Create(ctx, "Detail__c", map[string]any{"Name": "detail", "Master__c": id})
			return err
		})
		beforeValue(t, f, want)
	}
	// A detail save that changes no roll-up runs nothing on the master.
	_, err = f.db.Exec(t.Context(), "UPDATE accounts SET description='kept' WHERE tenant_id=$1 AND id=$2", f.p.Tenant, id)
	check(t, err)
	unit(func(ctx context.Context) error {
		return f.tx.Update(ctx, "Detail__c", detail, map[string]any{"Name": "renamed"})
	})
	beforeValue(t, f, "kept")
}

type listingCounter struct {
	pgx.Tx
	listings, rowReads int
}

// QueryRow counts whole-row reads (records' stored-row snapshot).
func (c *listingCounter) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	if strings.Contains(sql, "to_jsonb(r)") {
		c.rowReads++
	}
	return c.Tx.QueryRow(ctx, sql, args...)
}

func (c *listingCounter) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	if strings.Contains(sql, "sc_catalog.flow_definitions") {
		c.listings++
	}
	return c.Tx.Query(ctx, sql, args...)
}

func TestBeforeSaveLimitFailsUnit(t *testing.T) {
	f := recordProbe(t)
	xml := `<Flow><label>Lookup label</label><processType>AutoLaunchedFlow</processType>
 <start><object>Account</object><triggerType>RecordBeforeSave</triggerType><recordTriggerType>Create</recordTriggerType>
 <connector><targetReference>Find</targetReference></connector></start>
 <recordLookups><name>Find</name><object>Account</object><getFirstRecordOnly>true</getFirstRecordOnly>
 <outputAssignments><assignToReference>$Record.Description</assignToReference><field>Name</field></outputAssignments></recordLookups></Flow>`
	activateBefore(t, f, "Lookup", xml)
	ctx, a := f.tx.Automation(t.Context())
	for range 100 {
		_, err := a.Query(ctx, records.ModeSystem, "SELECT Id FROM Account LIMIT 1")
		check(t, err)
	}
	_, err := f.tx.Create(ctx, "Account", map[string]any{"Name": "test"})
	var limit *records.LimitError
	if !errors.As(err, &limit) || limit.Message != "We can't save this record because the “Lookup label” process failed. Give your Salesforce admin these details. CANNOT_EXECUTE_FLOW_TRIGGER: "+limitMessage || a.Reserve(0, 0, 0) != limit {
		t.Fatalf("unit limit = %v, save error = %v", a.Reserve(0, 0, 0), err)
	}
}

func TestEntryConditionsChanged(t *testing.T) {
	for name, entry := range map[string]string{
		"filter":  "<filters><field>Name</field><operator>IsChanged</operator><value><booleanValue>true</booleanValue></value></filters>",
		"formula": "<filterFormula>ISCHANGED({!$Record.Name})</filterFormula>",
	} {
		t.Run(name, func(t *testing.T) {
			f := recordProbe(t)
			installBefore(t, f, "Hit", "CreateAndUpdate", "", entry)
			id, err := f.tx.Create(t.Context(), "Account", map[string]any{"Name": "first", "Description": "x"})
			check(t, err)
			beforeValue(t, f, "x")
			for _, name := range []string{"second", "second"} {
				check(t, f.tx.Update(t.Context(), "Account", id, map[string]any{"Name": name}))
				beforeValue(t, f, "xHit")
			}
		})
	}
}

func TestBeforeSaveEntryTemplateLimitFailsUnit(t *testing.T) {
	f := recordProbe(t)
	template := "<textTemplates><name>Criterion</name><text>threshold</text></textTemplates>"
	entry := "<filters><field>Name</field><operator>EqualTo</operator><value><elementReference>Criterion</elementReference></value></filters>"
	installBefore(t, f, "EntryLimit", "Create", template, entry)

	old := maxInterviewBytes
	maxInterviewBytes = 4
	defer func() { maxInterviewBytes = old }()
	ctx, a := f.tx.Automation(t.Context())
	_, err := f.tx.Create(ctx, "Account", map[string]any{"Name": "other"})
	var limit *records.LimitError
	want := "We can't save this record because the “Label EntryLimit” process failed. Give your Salesforce admin these details. CANNOT_EXECUTE_FLOW_TRIGGER: " + limitMessage
	if !errors.As(err, &limit) || limit.Message != want {
		t.Fatalf("save error = %v, want LimitError %q", err, want)
	}
	if got := a.Reserve(0, 0, 0); got != limit {
		t.Fatalf("unit error = %v, want save limit %v", got, limit)
	}
}

func TestBeforeSavePropagatesCancellation(t *testing.T) {
	err := beforeSaveError("Lookup label", context.Canceled)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("save error = %v, want context.Canceled", err)
	}
}
