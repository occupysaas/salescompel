package run

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	"salescompel/internal/metadata"
	"salescompel/internal/records"
	"salescompel/internal/soql"
	"salescompel/internal/validation"
)

const afterPrefix = "We can't save this record because the “Label %s” process failed. Give your Salesforce admin these details. CANNOT_EXECUTE_FLOW_TRIGGER: "

// selfUpdate creates a Task, then saves Name on the flow's own record.
func selfUpdate(name string) string {
	return createTask("Step", "Self", "Save") + `<recordUpdates><name>Save</name><inputReference>$Record</inputReference><inputAssignments><field>Name</field><value><stringValue>` + name + `</stringValue></value></inputAssignments></recordUpdates>`
}

func accountRow(t *testing.T, f *recordFixture) map[string]any {
	t.Helper()
	res, err := f.tx.Query(t.Context(), "SELECT Name, Description FROM Account", soql.Options{})
	check(t, err)
	if len(res.Records) != 1 {
		t.Fatal(res.Records)
	}
	return res.Records[0]
}

func TestSelfUpdateRunsOnce(t *testing.T) {
	t.Run("stored once", func(t *testing.T) {
		f := afterProbe(t)
		installBefore(t, f, "B", "CreateAndUpdate", "", "")
		installAfter(t, f, "Self", "Account", "CreateAndUpdate", "", "", selfUpdate("Changed"))
		_, err := f.tx.Create(t.Context(), "Account", map[string]any{"Name": "first", "Description": "x"})
		check(t, err)
		// The second save stores Name; neither flow runs on it (D69-03a).
		if row := accountRow(t, f); row["Name"] != "Changed" || row["Description"] != "xB" {
			t.Fatal(row)
		}
		wantTasks(t, f, "Self")
	})
	t.Run("validated", func(t *testing.T) {
		f := afterProbe(t)
		installAfter(t, f, "Self", "Account", "CreateAndUpdate", "", "", selfUpdate("Changed"))
		_, err := validation.Save(t.Context(), f.db, &f.catalog, f.p.Tenant, f.p.User, validation.Rule{Object: "Account", Name: "NoChanged", Formula: `Name = "Changed"`, Message: "refused", Active: true})
		check(t, err)
		reloadBefore(t, f)
		_, err = f.tx.Create(t.Context(), "Account", map[string]any{"Name": "first"})
		var api *records.APIError
		want := fmt.Sprintf(afterPrefix, "Self") + "This error occurred when the flow tried to update records: FIELD_CUSTOM_VALIDATION_EXCEPTION: refused. You can look up ExceptionCode values in the SOAP API Developer Guide."
		if !errors.As(err, &api) || api.Status != 400 || api.Code != "FIELD_CUSTOM_VALIDATION_EXCEPTION" || api.Message != want || api.Fields == nil || len(api.Fields) != 0 {
			t.Fatalf("save error = %#v", err)
		}
	})
}

func TestUnhandledFaultRollsBack(t *testing.T) {
	f := afterProbe(t)
	body := createTask("Step", "Written", "Bad") + "<recordCreates><name>Bad</name><inputAssignments><field>FirstName</field><value><stringValue>No last name</stringValue></value></inputAssignments><object>Contact</object></recordCreates>"
	installAfter(t, f, "Faulty", "Account", "Create", "", "", body)
	_, err := f.tx.Retry(t.Context(), 1, func(ctx context.Context, attempt *records.Tx, _ map[int]error) error {
		_, err := attempt.Create(ctx, "Account", map[string]any{"Name": "rolled back"})
		return err
	})
	var api *records.APIError
	if !errors.As(err, &api) || api.Status != 400 || api.Code != "REQUIRED_FIELD_MISSING" || api.Message != fmt.Sprintf(afterPrefix, "Faulty")+missingLastName || api.Fields == nil || len(api.Fields) != 0 {
		t.Fatalf("save error = %#v", err)
	}
	for _, object := range []string{"Account", "Task", "Contact"} {
		res, err := f.tx.Query(t.Context(), "SELECT Id FROM "+object, soql.Options{})
		check(t, err)
		if len(res.Records) != 0 {
			t.Fatalf("%s rows remain: %v", object, res.Records)
		}
	}
}

func TestMutualFlowsTerminate(t *testing.T) {
	f := afterProbe(t)
	installAfter(t, f, "FromAccount", "Account", "CreateAndUpdate", "", "", createTask("Step", "A", "Touch")+
		`<recordUpdates><name>Touch</name><object>Contact</object><filters><field>AccountId</field><operator>EqualTo</operator><value><elementReference>$Record.Id</elementReference></value></filters><inputAssignments><field>Description</field><value><stringValue>from account</stringValue></value></inputAssignments></recordUpdates>`)
	installAfter(t, f, "FromContact", "Contact", "CreateAndUpdate", "", "", createTask("Step", "C", "Touch")+
		`<recordUpdates><name>Touch</name><object>Account</object><filters><field>Id</field><operator>EqualTo</operator><value><elementReference>$Record.AccountId</elementReference></value></filters><inputAssignments><field>Description</field><value><stringValue>from contact</stringValue></value></inputAssignments></recordUpdates>`)
	id, err := f.tx.Create(t.Context(), "Account", map[string]any{"Name": "acct"})
	check(t, err)
	_, err = f.tx.Create(t.Context(), "Contact", map[string]any{"LastName": "contact", "AccountId": id})
	check(t, err)
	// Contact create: its flow saves the Account, whose flow saves the
	// Contact again; that second entry runs no flow.
	wantTasks(t, f, "A", "C", "A")
	ctx := records.BeginUnit(t.Context())
	check(t, f.tx.Update(ctx, "Account", id, map[string]any{"Name": "changed"}))
	check(t, f.tx.EndUnit(ctx))
	wantTasks(t, f, "A", "C", "A", "A", "C")
	res, err := f.tx.Query(t.Context(), "SELECT Description FROM Contact", soql.Options{})
	check(t, err)
	if len(res.Records) != 1 || res.Records[0]["Description"] != "from account" {
		t.Fatal(res.Records)
	}
	beforeValue(t, f, "from contact")
}

// rollupPair adds Detail__c (master Account) with Amount__c and Account.Total__c.
func rollupPair(t *testing.T, f *recordFixture, op, field string) {
	t.Helper()
	ctx := t.Context()
	_, err := metadata.CreateObjectTx(ctx, f.db, f.p.Tenant, metadata.ObjectInput{Name: "Detail__c", Label: "Detail", PluralLabel: "Details"})
	check(t, err)
	for _, in := range []metadata.FieldInput{
		{Object: "Detail__c", Name: "Master__c", Label: "Master", Type: "MasterDetail", ReferenceTo: "Account"},
		{Object: "Detail__c", Name: "Amount__c", Label: "Amount", Type: "Number", Precision: 18},
		{Object: "Account", Name: "Total__c", Label: "Total", Type: "RollupSummary", Summary: &metadata.Summary{Detail: "Detail__c", ForeignKey: "Master__c", Operation: op, Field: field}},
	} {
		_, err = metadata.CreateFieldTx(ctx, f.db, f.p.Tenant, in)
		check(t, err)
	}
	reloadBefore(t, f)
}

func rollupTotal(t *testing.T, f *recordFixture) string {
	t.Helper()
	res, err := f.tx.Query(t.Context(), "SELECT Total__c FROM Account", soql.Options{})
	check(t, err)
	return fmt.Sprint(res.Records[0]["Total__c"])
}

func TestSelfUpdateRollsUp(t *testing.T) {
	f := afterProbe(t)
	rollupPair(t, f, "sum", "Amount__c")
	installAfter(t, f, "Raise", "Detail__c", "Create", "", "", `<recordUpdates><name>Step</name><inputReference>$Record</inputReference><inputAssignments><field>Amount__c</field><value><numberValue>60</numberValue></value></inputAssignments></recordUpdates>`)
	id, err := f.tx.Create(t.Context(), "Account", map[string]any{"Name": "master"})
	check(t, err)
	_, err = f.tx.Create(t.Context(), "Detail__c", map[string]any{"Name": "detail", "Master__c": id, "Amount__c": json.Number("50")})
	check(t, err)
	if got := rollupTotal(t, f); got != "60" {
		t.Fatalf("Total__c = %s, want 60", got)
	}
}
