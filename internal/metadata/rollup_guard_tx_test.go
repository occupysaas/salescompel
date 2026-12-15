package metadata_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/contract"
	"salescompel/internal/fieldtype"
	. "salescompel/internal/metadata"
)

func TestRollupGuardFieldDelete(t *testing.T) {
	const tenant = "rollupguardfield"
	p, _, total := rollupTxSetup(t, tenant)
	ctx := t.Context()
	del := func(object, field string) error {
		return OwnerTx(ctx, p, tenant, func(tx pgx.Tx) error { return DeleteFieldTx(ctx, tx, tenant, object, field) })
	}
	for _, name := range []string{"Master__c", "Amount__c", "Status__c"} {
		err := del("Detail__c", name)
		var api *contract.APIError
		if !errors.As(err, &api) || api.Code != "FIELD_INTEGRITY_EXCEPTION" ||
			api.Message != "Detail__c."+name+" is used by roll-up summary field Master__c.Total__c and can't be deleted" {
			t.Fatalf("delete Detail__c.%s: %v", name, err)
		}
		if _, err := rollupTxField(t, p, tenant, "Detail__c", name); err != nil {
			t.Fatalf("Detail__c.%s after a refused delete: %v", name, err)
		}
	}
	err := OwnerTx(ctx, p, tenant, func(tx pgx.Tx) error {
		_, e := CreateFieldTx(ctx, tx, tenant, FieldInput{Object: "Detail__c", Name: "Other__c", Label: "Other", Type: "Text", Length: 40})
		return e
	})
	if err != nil {
		t.Fatal(err)
	}
	if err = del("Detail__c", "Other__c"); err != nil {
		t.Fatalf("an unused field: %v", err)
	}
	if n := rollupTxJobs(t, p, tenant, total.ID); n < 1 {
		t.Fatalf("%d jobs before the roll-up is deleted", n)
	}
	if err = del("Master__c", "Total__c"); err != nil {
		t.Fatalf("the roll-up itself: %v", err)
	}
	if n := rollupTxJobs(t, p, tenant, ""); n != 0 {
		t.Fatalf("%d jobs after the roll-up is deleted", n)
	}
	if err = del("Detail__c", "Amount__c"); err != nil {
		t.Fatalf("Amount__c without its roll-up: %v", err)
	}
}

func TestRollupGuardObjectDelete(t *testing.T) {
	const tenant = "rollupguardobject"
	p, _, _ := rollupTxSetup(t, tenant)
	ctx := t.Context()
	del := func() error {
		return OwnerTx(ctx, p, tenant, func(tx pgx.Tx) error { return DeleteObjectTx(ctx, tx, tenant, "Detail__c") })
	}
	err := del()
	var api *contract.APIError
	if !errors.As(err, &api) || api.Code != "FIELD_INTEGRITY_EXCEPTION" ||
		!strings.Contains(api.Message, "is the detail object of roll-up summary field Master__c.Total__c") {
		t.Fatalf("delete Detail__c: %v", err)
	}
	if _, err = rollupTxField(t, p, tenant, "Detail__c", "Master__c"); err != nil {
		t.Fatalf("Detail__c after a refused delete: %v", err)
	}
	if err = OwnerTx(ctx, p, tenant, func(tx pgx.Tx) error { return DeleteFieldTx(ctx, tx, tenant, "Master__c", "Total__c") }); err != nil {
		t.Fatal(err)
	}
	if err = del(); err != nil {
		t.Fatalf("Detail__c without the roll-up: %v", err)
	}
	if _, err = rollupTxField(t, p, tenant, "Detail__c", "Master__c"); err == nil {
		t.Fatal("Detail__c still exists")
	}
}

func TestRollupGuardReference(t *testing.T) {
	const want = "would let a price book entry delete the detail rows of roll-up summary field Master__c.Total__c"

	// Without the database: only a reference that cascades can reach the
	// detail, and a refused call leaves the caller's snapshot as it was.
	md := fieldtype.MasterDetail
	total := rollupNumber("Total__c", fieldtype.Number, 18, 0)
	total.Calculated = true
	total.Options.Summary = &Summary{Detail: "Detail__c", ForeignKey: "Master__c", Operation: "count"}
	s := Snapshot{Tenant: "t", Objects: []Object{
		rollupObject("PricebookEntry", true),
		rollupObject("Master__c", false, total),
		rollupObject("Detail__c", false, rollupRef("Master__c", md, "Master__c", "Cascade")),
		rollupObject("Loose__c", false),
	}}
	fields := len(s.Objects[2].Fields)
	for _, f := range []Field{rollupPlain("Note__c", fieldtype.Text), rollupRef("Entry__c", fieldtype.Lookup, "PricebookEntry", "SetNull")} {
		if err := GuardRollupReference(s, "Detail__c", f); err != nil {
			t.Fatalf("%s: %v", f.Name, err)
		}
	}
	for _, f := range []Field{rollupRef("Entry__c", md, "PricebookEntry", "Cascade"), rollupRef("Entry__c", fieldtype.Lookup, "PricebookEntry", "Cascade")} {
		if err := GuardRollupReference(s, "detail__c", f); err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("%s %s: %v", f.Kind(), f.Name, err)
		}
		if err := GuardRollupReference(s, "Loose__c", f); err != nil {
			t.Fatalf("%s %s on Loose__c: %v", f.Kind(), f.Name, err)
		}
	}
	if len(s.Objects[2].Fields) != fields || BinAlongReaches(s, "Detail__c") {
		t.Fatalf("the caller's snapshot changed: %d fields, want %d", len(s.Objects[2].Fields), fields)
	}
	// A new roll-up over a detail reached already is refused as well.
	if err := GuardRollupReference(s, "Master__c", total); err != nil {
		t.Fatalf("a roll-up over an unreached detail: %v", err)
	}
	reached := s
	reached.Objects = []Object{s.Objects[0], s.Objects[1],
		rollupObject("Detail__c", false, rollupRef("Master__c", md, "Master__c", "Cascade"), rollupRef("Entry__c", md, "PricebookEntry", "Cascade"))}
	if err := GuardRollupReference(reached, "Master__c", total); err == nil ||
		!strings.Contains(err.Error(), "roll-up summary field Total__c summarizes Detail__c, whose rows a price book entry delete can remove") {
		t.Fatalf("a roll-up over a reached detail: %v", err)
	}

	// In the catalog: the same master-detail field is refused on the detail
	// and created on an object no roll-up summarizes.
	const tenant = "rollupguardref"
	p, _, _ := rollupTxSetup(t, tenant)
	ctx := t.Context()
	entry := func(object string) error {
		return OwnerTx(ctx, p, tenant, func(tx pgx.Tx) error {
			if strings.EqualFold(object, "Loose__c") {
				if _, e := CreateObjectTx(ctx, tx, tenant, ObjectInput{Name: "Loose__c", Label: "Loose", PluralLabel: "Looses"}); e != nil {
					return e
				}
			}
			_, e := CreateFieldTx(ctx, tx, tenant, FieldInput{Object: object, Name: "Entry__c", Label: "Entry", Type: "MasterDetail", ReferenceTo: "PricebookEntry"})
			return e
		})
	}
	if err := entry("Detail__c"); err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("Detail__c.Entry__c: %v", err)
	}
	if _, err := rollupTxField(t, p, tenant, "Detail__c", "Entry__c"); err == nil {
		t.Fatal("a refused Detail__c.Entry__c exists")
	}
	if err := entry("Loose__c"); err != nil {
		t.Fatalf("Loose__c.Entry__c: %v", err)
	}
	if _, err := rollupTxField(t, p, tenant, "Loose__c", "Entry__c"); err != nil {
		t.Fatal(err)
	}
}
