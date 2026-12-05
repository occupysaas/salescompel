package platform

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"reflect"
	"salescompel/internal/listviews"
	"salescompel/internal/metadata"
	"salescompel/internal/policy"
	"salescompel/internal/reports"
	"testing"
)

// spec: rpt-07
func TestReportRepairField(t *testing.T) {
	f := newWriteFixture(t)
	ctx := context.Background()
	if _, e := metadata.CreateField(ctx, f.s.pool, f.tenant, metadata.FieldInput{Object: "Account", Name: "Custom__c", Label: "Custom", Type: "Text", Length: 80}); e != nil {
		t.Fatal(e)
	}
	r := savedReport()
	r.Definition.Columns = []string{"Name", "Account.Custom__c"}
	r.Definition.Filters = []listviews.Filter{{Field: "Account.Custom__c", Operation: "equals", Value: "restricted"}}
	id := saveReport(t, f, r)
	if e := metadata.DeleteField(ctx, f.s.pool, f.tenant, "Account", "Custom__c"); e != nil {
		t.Fatal(e)
	}
	if e := reportTx(t, f, f.user, func(s *Store, p Principal, snap metadata.Snapshot) error {
		got, e := reports.Get(ctx, s.tx, p, snap, id)
		if e != nil {
			return e
		}
		if !reflect.DeepEqual(got.Definition.Columns, []string{"Name"}) || !reflect.DeepEqual(got.Definition.Filters, r.Definition.Filters) {
			t.Fatal(got)
		}
		exec, _ := policy.ForAPI(p, "65.0")
		_, e = reports.Run(ctx, s.tx, exec, snap, got.Definition, reports.RunOptions{})
		reportError(t, e, "INVALID_FIELD")
		reportError(t, e, "Account.Custom__c")
		return nil
	}); e != nil {
		t.Fatal(e)
	}
}

// spec: rpt-07
func TestReportRepairObject(t *testing.T) {
	f := newWriteFixture(t)
	ctx := context.Background()
	o, e := metadata.CreateObject(ctx, f.s.pool, f.tenant, metadata.ObjectInput{Name: "ReportBase__c", Label: "Report base", PluralLabel: "Report bases"})
	if e != nil {
		t.Fatal(e)
	}
	if _, e = metadata.CreateField(ctx, f.s.pool, f.tenant, metadata.FieldInput{Object: "Account", Name: "ReportTarget__c", Label: "Report target", Type: "Lookup", ReferenceTo: o.Name}); e != nil {
		t.Fatal(e)
	}
	r := savedReport()
	r.Definition = reports.Definition{Object: o.Name, Format: "Tabular", Columns: []string{"Name"}, Scope: "Everything"}
	id := saveReport(t, f, r)
	traversing := savedReport()
	traversing.DeveloperName = "Traversing"
	traversing.Definition = reports.Definition{Object: "Account", Format: "Tabular", Columns: []string{"Name", "ReportTarget__r.Name"}, Filters: []listviews.Filter{{Field: "ReportTarget__r.Name", Operation: "equals", Value: "target"}}, Scope: "Everything"}
	through := saveReport(t, f, traversing)
	// The physical FK refuses the object drop. Report repair must roll back
	// in the same transaction as the failed schema change.
	if e = metadata.DeleteObject(ctx, f.s.pool, f.tenant, o.Name); e == nil {
		t.Fatal("expected lookup dependency to refuse object deletion")
	}
	if e = reportTx(t, f, f.user, func(s *Store, p Principal, snap metadata.Snapshot) error {
		_, e := reports.Get(ctx, s.tx, p, snap, id)
		if e != nil {
			return e
		}
		var count int
		e = s.tx.QueryRow(ctx, "SELECT count(*) FROM sc_ui.report_objects WHERE tenant_id=$1 AND report_id=$2", p.Tenant, id).Scan(&count)
		if count != 1 {
			t.Fatalf("index rollback: %d", count)
		}
		return e
	}); e != nil {
		t.Fatal(e)
	}
	// Removing the lookup permits object deletion; the traversing report's
	// semantic path remains, and must still fail rather than widen results.
	if e = metadata.DeleteField(ctx, f.s.pool, f.tenant, "Account", "ReportTarget__c"); e != nil {
		t.Fatal(e)
	}
	if e = metadata.DeleteObject(ctx, f.s.pool, f.tenant, o.Name); e != nil {
		t.Fatal(e)
	}
	reportError(t, reportTx(t, f, f.user, func(s *Store, p Principal, snap metadata.Snapshot) error {
		_, e := reports.Get(ctx, s.tx, p, snap, id)
		return e
	}), "NOT_FOUND")
	if e = reportTx(t, f, f.user, func(s *Store, p Principal, snap metadata.Snapshot) error {
		got, e := reports.Get(ctx, s.tx, p, snap, through)
		if e != nil {
			return e
		}
		if !reflect.DeepEqual(got.Definition.Columns, []string{"Name"}) || !reflect.DeepEqual(got.Definition.Filters, traversing.Definition.Filters) {
			t.Fatal(got)
		}
		exec, _ := policy.ForAPI(p, "65.0")
		_, e = reports.Run(ctx, s.tx, exec, snap, got.Definition, reports.RunOptions{})
		reportError(t, e, "INVALID_FIELD")
		var count int
		e = s.tx.QueryRow(ctx, "SELECT count(*) FROM sc_ui.report_objects WHERE tenant_id=$1 AND report_id=$2", p.Tenant, id).Scan(&count)
		if count != 0 {
			t.Fatalf("orphan index: %d", count)
		}
		return e
	}); e != nil {
		t.Fatal(e)
	}
}

// spec: rpt-07
func TestReportDeleteObjectHoldsRevisionLock(t *testing.T) {
	f := newWriteFixture(t)
	ctx := context.Background()
	o, e := metadata.CreateObject(ctx, f.s.pool, f.tenant, metadata.ObjectInput{Name: "ReportLock__c", Label: "Report lock", PluralLabel: "Report locks"})
	if e != nil {
		t.Fatal(e)
	}
	original := metadata.ReportRepairObject
	t.Cleanup(func() { metadata.ReportRepairObject = original })
	called := false
	metadata.ReportRepairObject = func(ctx context.Context, tx pgx.Tx, tenant string, object metadata.Object) error {
		called = true
		if object.ID != o.ID {
			t.Fatal("hook did not receive validated object")
		}
		inspector, e := f.s.pool.Begin(ctx)
		if e != nil {
			return e
		}
		defer inspector.Rollback(ctx)
		if _, e = inspector.Exec(ctx, "SELECT set_config('salescompel.tenant_id',$1,true)", tenant); e != nil {
			return e
		}
		var revision int64
		e = inspector.QueryRow(ctx, "SELECT revision FROM sc_catalog.revisions WHERE tenant_id=$1 FOR UPDATE NOWAIT", tenant).Scan(&revision)
		var pg *pgconn.PgError
		if !errors.As(e, &pg) || pg.Code != "55P03" {
			t.Fatalf("report hook ran before revision lock: %v", e)
		}
		return original(ctx, tx, tenant, object)
	}
	if e = metadata.DeleteObject(ctx, f.s.pool, f.tenant, o.Name); e != nil {
		t.Fatal(e)
	}
	if !called {
		t.Fatal("object repair hook not called")
	}
}

// spec: rpt-07 — future stored properties must not abort schema deletion.
func TestReportRepairFieldWithFutureDefinitionKey(t *testing.T) {
	f := newWriteFixture(t)
	ctx := context.Background()
	const field = "FutureRepair__c"
	if _, e := metadata.CreateField(ctx, f.s.pool, f.tenant, metadata.FieldInput{Object: "Account", Name: field, Label: "Future repair", Type: "Text", Length: 80}); e != nil {
		t.Fatal(e)
	}
	r := savedReport()
	r.Definition.Columns = []string{"Name", "Account." + field}
	r.Definition.Filters = []listviews.Filter{{Field: "Account." + field, Operation: "equals", Value: "restricted"}}
	id := saveReport(t, f, r)
	if _, e := f.s.pool.Exec(ctx, `UPDATE sc_ui.reports SET definition=definition || '{"future":true}'::jsonb WHERE tenant_id=$1 AND id=$2`, f.tenant, id); e != nil {
		t.Fatal(e)
	}
	if e := metadata.DeleteField(ctx, f.s.pool, f.tenant, "Account", field); e != nil {
		t.Fatalf("field deletion with a future stored property: %v", e)
	}
	if e := reportTx(t, f, f.user, func(s *Store, p Principal, snap metadata.Snapshot) error {
		object, e := snap.Object("Account")
		if e != nil {
			return e
		}
		for _, remaining := range object.Fields {
			if remaining.Name == field {
				t.Fatal("deleted field remains in the catalog")
			}
		}
		got, e := reports.Get(ctx, s.tx, p, snap, id)
		if e != nil {
			return e
		}
		if !reflect.DeepEqual(got.Definition.Columns, []string{"Name"}) || !reflect.DeepEqual(got.Definition.Filters, r.Definition.Filters) {
			t.Fatalf("report was not repaired safely: %+v", got)
		}
		var future string
		if e := s.tx.QueryRow(ctx, `SELECT definition->>'future' FROM sc_ui.reports WHERE tenant_id=$1 AND id=$2`, p.Tenant, id).Scan(&future); e != nil {
			return e
		}
		if future != "true" {
			t.Fatalf("repair changed the future property: %q", future)
		}
		return nil
	}); e != nil {
		t.Fatal(e)
	}
}
