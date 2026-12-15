package metadata_test

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/jackc/pgx/v5"
	. "salescompel/internal/metadata"
)

func TestRollupJobQueuedOnCreate(t *testing.T) {
	p := catalogPool(t)
	ctx := t.Context()
	const tenant = "rollupjobqueue"
	seed(t, p, tenant)
	var count Field
	err := OwnerTx(ctx, p, tenant, func(tx pgx.Tx) error {
		for _, name := range []string{"Master__c", "Detail__c"} {
			label := name[:len(name)-3]
			if _, e := CreateObjectTx(ctx, tx, tenant, ObjectInput{Name: name, Label: label, PluralLabel: label + "s"}); e != nil {
				return e
			}
		}
		if _, e := CreateFieldTx(ctx, tx, tenant, FieldInput{Object: "Detail__c", Name: "Master__c", Label: "Master", Type: "MasterDetail", ReferenceTo: "Master__c"}); e != nil {
			return e
		}
		var e error
		count, e = CreateFieldTx(ctx, tx, tenant, FieldInput{Object: "Master__c", Name: "Count__c", Label: "Count", Type: "RollupSummary",
			Summary: &Summary{Detail: "Detail__c", ForeignKey: "Master__c", Operation: "count"}})
		return e
	})
	if err != nil {
		t.Fatal(err)
	}
	type job struct {
		fieldID, status string
		definition      []byte
		lastID          *string
	}
	jobs := func() []job {
		t.Helper()
		rows, e := p.Query(ctx, "SELECT field_id,status,definition,last_id FROM sc_setup.rollup_jobs WHERE tenant_id=$1 ORDER BY created_at,id", tenant)
		if e != nil {
			t.Fatal(e)
		}
		out, e := pgx.CollectRows(rows, func(r pgx.CollectableRow) (job, error) {
			var j job
			return j, r.Scan(&j.fieldID, &j.status, &j.definition, &j.lastID)
		})
		if e != nil {
			t.Fatal(e)
		}
		return out
	}
	got := jobs()
	if len(got) != 1 {
		t.Fatalf("%d jobs after creating a roll-up, want 1", len(got))
	}
	j := got[0]
	if j.fieldID != count.ID || j.status != "Pending" || j.lastID != nil {
		t.Fatalf("job field %q (want %q), status %q, last id %v", j.fieldID, count.ID, j.status, j.lastID)
	}
	var queued Summary
	if e := json.Unmarshal(j.definition, &queued); e != nil {
		t.Fatal(e)
	}
	if count.Options.Summary == nil || !reflect.DeepEqual(queued, *count.Options.Summary) {
		t.Fatalf("queued definition %#v, field's %#v", queued, count.Options.Summary)
	}
	err = OwnerTx(ctx, p, tenant, func(tx pgx.Tx) error {
		_, e := CreateFieldTx(ctx, tx, tenant, FieldInput{Object: "Master__c", Name: "Amount__c", Label: "Amount", Type: "Number", Precision: 18})
		return e
	})
	if err != nil {
		t.Fatal(err)
	}
	if n := len(jobs()); n != 1 {
		t.Fatalf("%d jobs after creating a Number field, want 1", n)
	}
}
