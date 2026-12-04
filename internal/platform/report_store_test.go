package platform

import (
	"context"
	"encoding/json"
	"reflect"
	"salescompel/internal/listviews"
	"salescompel/internal/metadata"
	"salescompel/internal/policy"
	"salescompel/internal/reports"
	"slices"
	"strings"
	"testing"
)

func savedReport() reports.Report {
	return reports.Report{DeveloperName: "Saved", Label: "Saved report", Folder: "Public", Definition: pipelineReport()}
}
func reportTx(t *testing.T, f writeFixture, user string, fn func(*Store, Principal, metadata.Snapshot) error) error {
	t.Helper()
	return as(t, f, user, func(s *Store, p Principal) error {
		snap, e := metadata.Load(context.Background(), s.tx, p.Tenant)
		if e != nil {
			return e
		}
		return fn(s, p, snap)
	})
}
func saveReport(t *testing.T, f writeFixture, r reports.Report) string {
	t.Helper()
	var id string
	e := reportTx(t, f, f.user, func(s *Store, p Principal, snap metadata.Snapshot) error {
		var e error
		id, e = reports.Create(context.Background(), s.tx, p, snap, r)
		return e
	})
	if e != nil {
		t.Fatal(e)
	}
	return id
}
func reportError(t *testing.T, e error, code string) {
	t.Helper()
	if e == nil || !strings.Contains(e.Error(), code) {
		t.Fatalf("want %s got %v", code, e)
	}
}

// spec: fld-03, rpt-08
func TestReportStoreTenantIsolation(t *testing.T) {
	f := newWriteFixture(t)
	other := newWriteFixture(t)
	id := saveReport(t, f, savedReport())
	reportError(t, reportTx(t, other, other.user, func(s *Store, p Principal, snap metadata.Snapshot) error {
		_, e := reports.Get(context.Background(), s.tx, p, snap, id)
		return e
	}), "NOT_FOUND")
	if e := reportTx(t, f, f.user, func(s *Store, p Principal, snap metadata.Snapshot) error {
		ctx := context.Background()
		rows, e := reports.List(ctx, s.tx, p, "Public", "report")
		if e != nil {
			return e
		}
		if len(rows) != 1 || !rows[0].OwnedByMe || !rows[0].CanEdit {
			t.Fatal(rows)
		}
		if e = reports.MarkRun(ctx, s.tx, p, id); e != nil {
			return e
		}
		r, e := reports.Get(ctx, s.tx, p, snap, id[:15])
		if e != nil {
			return e
		}
		if r.LastRunDate == nil {
			t.Fatal("missing last run")
		}
		var n int
		if e = s.tx.QueryRow(ctx, "SELECT count(*) FROM sc_ui.report_objects WHERE tenant_id=$1 AND report_id=$2", p.Tenant, id).Scan(&n); e != nil {
			return e
		}
		if n != 1 {
			t.Fatal(n)
		}
		if e = reports.Delete(ctx, s.tx, p, id); e != nil {
			return e
		}
		if e = s.tx.QueryRow(ctx, "SELECT count(*) FROM sc_ui.report_objects WHERE tenant_id=$1 AND report_id=$2", p.Tenant, id).Scan(&n); e != nil {
			return e
		}
		if n != 0 {
			t.Fatalf("orphan report_objects rows: %d", n)
		}
		return nil
	}); e != nil {
		t.Fatal(e)
	}
}

// spec: fld-02, rpt-08
func TestReportStoreNotFoundVsDenied(t *testing.T) {
	f := newWriteFixture(t)
	user := sharingUser(t, f, "report-reader", "Read Only")
	r := savedReport()
	r.Folder = "Private"
	private := saveReport(t, f, r)
	r.DeveloperName = "Public"
	r.Folder = "Public"
	public := saveReport(t, f, r)
	for _, id := range []string{private, "invalid"} {
		reportError(t, reportTx(t, f, user, func(s *Store, p Principal, snap metadata.Snapshot) error {
			return reports.Delete(context.Background(), s.tx, p, id)
		}), "NOT_FOUND")
	}
	reportError(t, reportTx(t, f, user, func(s *Store, p Principal, snap metadata.Snapshot) error {
		return reports.Delete(context.Background(), s.tx, p, public)
	}), "INSUFFICIENT_ACCESS")
}

// spec: rpt-07, fld-02
func TestReportUpdateKeepsHiddenParts(t *testing.T) {
	f := newWriteFixture(t)
	r := savedReport()
	r.Definition.Columns = []string{"Name", "Account.Industry", "Amount"}
	r.Definition.Filters = []listviews.Filter{{Field: "Account.Industry", Operation: "equals", Value: "Banking"}}
	r.Definition.Groupings = []reports.Grouping{{Path: "Account.Industry", Order: "DESC"}}
	r.Definition.SortPath = "Amount"
	r.Definition.SortDirection = "DESC"
	id := saveReport(t, f, r)
	if e := reportTx(t, f, f.user, func(s *Store, p Principal, snap metadata.Snapshot) error {
		admin := p
		p.Perms = policy.Union(policy.PermissionSet{System: policy.SystemPerms{RunReports: true, CreateCustomizeReports: true, ManageReportsInPubFolders: true}, Objects: map[string]policy.ObjectAccess{"Opportunity": {Read: true}}})
		submitted, e := reports.Get(context.Background(), s.tx, p, snap, id)
		if e != nil {
			return e
		}
		raw, e := json.Marshal(submitted)
		if e != nil {
			return e
		}
		var visible struct {
			HiddenPaths []string `json:"hiddenPaths"`
		}
		if e = json.Unmarshal(raw, &visible); e != nil {
			return e
		}
		if strings.Contains(string(raw), "Banking") || submitted.Definition.Filters[0].Value != "" {
			t.Fatal("Get leaked hidden filter value")
		}
		for _, path := range []string{"Account.Industry", "Amount"} {
			if !slices.Contains(visible.HiddenPaths, path) {
				t.Fatalf("missing hidden marker for %s: %s", path, raw)
			}
		}
		submitted.Label = "Renamed"
		submitted.Definition.Filters[0].Value = "tampered"
		if e = reports.Update(context.Background(), s.tx, p, snap, id, submitted); e != nil {
			return e
		}
		got, e := reports.Get(context.Background(), s.tx, admin, snap, id)
		if e != nil {
			return e
		}
		if !reflect.DeepEqual(got.Definition.Filters, r.Definition.Filters) || !reflect.DeepEqual(got.Definition.Groupings, r.Definition.Groupings) || !reflect.DeepEqual(got.Definition.Measures, r.Definition.Measures) || !reflect.DeepEqual(got.Definition.Columns, r.Definition.Columns) || got.Definition.SortPath != "Amount" || got.Definition.SortDirection != "DESC" || got.Label != "Renamed" {
			t.Fatalf("hidden definition changed: %+v", got)
		}
		return nil
	}); e != nil {
		t.Fatal(e)
	}
}

// spec: rpt-02, fld-02
func TestReportUpdateRequiresReadOnChangedObject(t *testing.T) {
	f := newWriteFixture(t)
	r := savedReport()
	r.Definition = reports.Definition{Object: "Opportunity", Format: "Tabular", Columns: []string{"Name"}, Scope: "Everything"}
	id := saveReport(t, f, r)
	reportError(t, reportTx(t, f, f.user, func(s *Store, p Principal, snap metadata.Snapshot) error {
		p.Perms = policy.Union(policy.PermissionSet{System: policy.SystemPerms{RunReports: true, CreateCustomizeReports: true, ManageReportsInPubFolders: true}, Objects: map[string]policy.ObjectAccess{"Opportunity": {Read: true}}})
		r.Definition.Object = "Account"
		return reports.Update(context.Background(), s.tx, p, snap, id, r)
	}), "INSUFFICIENT_ACCESS")
}
