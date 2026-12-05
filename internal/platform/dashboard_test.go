package platform

import (
	"context"
	"encoding/json"
	"fmt"
	"salescompel/internal/dashboards"
	"salescompel/internal/listviews"
	"salescompel/internal/metadata"
	"salescompel/internal/policy"
	"salescompel/internal/reports"
	"strings"
	"testing"
)

func savedDashboard(ids ...string) dashboards.Dashboard {
	d := dashboards.Dashboard{DeveloperName: "Dashboard", Label: "Pipeline dashboard", Folder: "Public"}
	for _, id := range ids {
		d.Components = append(d.Components, dashboards.Component{Type: "Metric", ReportID: id, Measure: 0})
	}
	return d
}
func saveDashboard(t *testing.T, f writeFixture, d dashboards.Dashboard) string {
	t.Helper()
	var id string
	e := reportTx(t, f, f.user, func(s *Store, p Principal, snap metadata.Snapshot) error {
		var e error
		id, e = dashboards.Create(context.Background(), s.tx, p, snap, d)
		return e
	})
	if e != nil {
		t.Fatal(e)
	}
	return id
}
func runDashboard(t *testing.T, f writeFixture, user, id string) dashboards.RunResult {
	t.Helper()
	var r dashboards.RunResult
	e := reportTx(t, f, user, func(s *Store, p Principal, snap metadata.Snapshot) error {
		exec, e := policy.ForAPI(p, "65.0")
		if e != nil {
			return e
		}
		r, e = dashboards.Run(context.Background(), s.tx, exec, snap, p, id)
		return e
	})
	if e != nil {
		t.Fatal(e)
	}
	return r
}

// spec: dsh-01, dsh-02
func TestDashboardRunAsViewer(t *testing.T) {
	f := newWriteFixture(t)
	user := sharingUser(t, f, "dashboard-viewer", "Standard User")
	setOWD(t, f, "Opportunity", "None")
	reportOpportunity(t, f, f.user, "Hidden", json.Number("10.25"), nil)
	reportOpportunity(t, f, user, "Visible", json.Number("2.50"), nil)
	source := saveReport(t, f, savedReport())
	d := savedDashboard(source)
	d.Components = append(d.Components, dashboards.Component{Type: "BarChart", ReportID: source, Measure: 0}, dashboards.Component{Type: "Metric", ReportID: source, Measure: -1})
	id := saveDashboard(t, f, d)
	for _, u := range []string{f.user, user} {
		want, e := runReport(t, f, u, pipelineReport(), reports.RunOptions{})
		if e != nil {
			t.Fatal(e)
		}
		got := runDashboard(t, f, u, id)
		if got.RanAt.IsZero() || len(got.Components) != 3 {
			t.Fatal(got)
		}
		for _, c := range got.Components {
			if c.Status != "ok" || c.Error != nil {
				t.Fatal(c)
			}
		}
		if *got.Components[0].Value != *want.Total.Measures[0] || *got.Components[2].Value != fmt.Sprint(want.Total.Count) || len(got.Components[1].Rows) != 1 || *got.Components[1].Rows[0].Value != *want.Groups[0].Measures[0] {
			t.Fatalf("%+v want %+v", got, want)
		}
	}
}

// spec: dsh-02, rpt-03
func TestDashboardComponentIsolation(t *testing.T) {
	f := newWriteFixture(t)
	healthy := savedReport()
	healthy.Definition.Measures = nil
	good := saveReport(t, f, healthy)
	r := savedReport()
	r.DeveloperName = "HiddenFilter"
	r.Definition.Filters = []listviews.Filter{{Field: "Amount", Operation: "greaterThan", Value: "12345"}}
	bad := saveReport(t, f, r)
	d := savedDashboard(bad, good)
	d.Components[1].Measure = -1
	id := saveDashboard(t, f, d)
	e := reportTx(t, f, f.user, func(s *Store, p Principal, snap metadata.Snapshot) error {
		p.Perms = policy.Union(policy.PermissionSet{System: policy.SystemPerms{RunReports: true, APIEnabled: true}, Objects: map[string]policy.ObjectAccess{"Opportunity": {Read: true}}, Fields: map[string]policy.FieldAccess{"Opportunity.StageName": {Read: true}}})
		// Both columns and filter values are hidden. The loader must retain the stored value.
		display, e := reports.Get(context.Background(), s.tx, p, snap, bad)
		if e != nil {
			return e
		}
		if display.Definition.Filters[0].Value != "" {
			t.Fatal(display)
		}
		stored, e := reports.LoadForRun(context.Background(), s.tx, p, bad)
		if e != nil {
			return e
		}
		if stored.Definition.Filters[0].Value != "12345" {
			t.Fatal("redacted execution definition")
		}
		exec, _ := policy.ForAPI(p, "65.0")
		got, e := dashboards.Run(context.Background(), s.tx, exec, snap, p, id)
		if e != nil {
			return e
		}
		if got.Components[0].Status != "error" || got.Components[0].Error == nil || got.Components[0].Error.Code != "INSUFFICIENT_ACCESS" || strings.Contains(got.Components[0].Error.Message, "12345") || got.Components[1].Status != "ok" {
			t.Fatalf("%+v", got.Components)
		}
		return nil
	})
	if e != nil {
		t.Fatal(e)
	}
}

// spec: dsh-02
func TestReportDeleteUsedByDashboard(t *testing.T) {
	f := newWriteFixture(t)
	owner := sharingUser(t, f, "dashboard-report-owner", "System Administrator")
	var ids []string
	for _, name := range []string{"Deleted", "Moved"} {
		e := reportTx(t, f, owner, func(s *Store, p Principal, snap metadata.Snapshot) error {
			r := savedReport()
			r.DeveloperName = name
			id, e := reports.Create(context.Background(), s.tx, p, snap, r)
			ids = append(ids, id)
			return e
		})
		if e != nil {
			t.Fatal(e)
		}
	}
	d := savedDashboard(ids...)
	d.Folder = "Private"
	id := saveDashboard(t, f, d)
	if e := reportTx(t, f, owner, func(s *Store, p Principal, snap metadata.Snapshot) error {
		return reports.Delete(context.Background(), s.tx, p, ids[0])
	}); e != nil {
		t.Fatal(e)
	}
	if e := reportTx(t, f, owner, func(s *Store, p Principal, snap metadata.Snapshot) error {
		r, e := reports.Get(context.Background(), s.tx, p, snap, ids[1])
		if e != nil {
			return e
		}
		r.Folder = "Private"
		return reports.Update(context.Background(), s.tx, p, snap, ids[1], r)
	}); e != nil {
		t.Fatal(e)
	}
	got := runDashboard(t, f, f.user, id)
	if got.Components[0].Status != "deleted" || got.Components[1].Status != "noAccess" {
		t.Fatal(got)
	}
}

// spec: fld-02, fld-03, dsh-01
func TestDashboardStore(t *testing.T) {
	f := newWriteFixture(t)
	other := newWriteFixture(t)
	viewer := sharingUser(t, f, "dashboard-reader", "Read Only")
	source := saveReport(t, f, savedReport())
	replacement := savedReport()
	replacement.DeveloperName = "Replacement"
	second := saveReport(t, f, replacement)
	id := saveDashboard(t, f, savedDashboard(source, source))
	reportError(t, reportTx(t, other, other.user, func(s *Store, p Principal, snap metadata.Snapshot) error {
		_, e := dashboards.Get(context.Background(), s.tx, p, snap, id)
		return e
	}), "NOT_FOUND")
	reportError(t, reportTx(t, f, viewer, func(s *Store, p Principal, snap metadata.Snapshot) error {
		return dashboards.Delete(context.Background(), s.tx, p, id)
	}), "INSUFFICIENT_ACCESS")
	if e := reportTx(t, f, f.user, func(s *Store, p Principal, snap metadata.Snapshot) error {
		ctx := context.Background()
		rows, e := dashboards.List(ctx, s.tx, p, "Public", "pipeline")
		if e != nil {
			return e
		}
		if len(rows) != 1 || !rows[0].CanEdit || !rows[0].OwnedByMe {
			t.Fatal(rows)
		}
		d, e := dashboards.Get(ctx, s.tx, p, snap, id[:15])
		if e != nil {
			return e
		}
		if len(d.Components) != 2 || d.Components[0].SortDir != "DESC" {
			t.Fatal(d)
		}
		var n int
		count := func() error {
			return s.tx.QueryRow(ctx, "SELECT count(*) FROM sc_ui.dashboard_reports WHERE tenant_id=$1 AND dashboard_id=$2", p.Tenant, id).Scan(&n)
		}
		if e = count(); e != nil {
			return e
		}
		if n != 1 {
			t.Fatal(n)
		}
		d.Label = "Renamed"
		d.Components = d.Components[:1]
		d.Components[0].ReportID = second
		if e = dashboards.Update(ctx, s.tx, p, snap, id, d); e != nil {
			return e
		}
		var indexed string
		if e = s.tx.QueryRow(ctx, "SELECT report_id FROM sc_ui.dashboard_reports WHERE tenant_id=$1 AND dashboard_id=$2", p.Tenant, id).Scan(&indexed); e != nil {
			return e
		}
		if indexed != second {
			t.Fatal("stale source index", indexed)
		}
		updated, e := dashboards.Get(ctx, s.tx, p, snap, id)
		if e != nil {
			return e
		}
		if updated.Label != "Renamed" || len(updated.Components) != 1 || updated.Components[0].ReportID != second {
			t.Fatal(updated)
		}
		if e = dashboards.Delete(ctx, s.tx, p, id); e != nil {
			return e
		}
		if e = count(); e != nil {
			return e
		}
		if n != 0 {
			t.Fatal("orphan dashboard references")
		}
		return nil
	}); e != nil {
		t.Fatal(e)
	}
	d := savedDashboard(source)
	d.Folder = "Private"
	id = saveDashboard(t, f, d)
	reportError(t, reportTx(t, f, viewer, func(s *Store, p Principal, snap metadata.Snapshot) error {
		_, e := dashboards.Get(context.Background(), s.tx, p, snap, id)
		return e
	}), "NOT_FOUND")
}

// spec: dsh-01
func TestDashboardTextMeasureOrder(t *testing.T) {
	f := newWriteFixture(t)
	reportOpportunity(t, f, f.user, "10", nil, nil)
	reportOpportunity(t, f, f.user, "2", nil, map[string]any{"StageName": "Propose"})
	r := savedReport()
	r.Definition.Measures = []reports.Measure{{Function: "MIN", Path: "Name"}}
	source := saveReport(t, f, r)
	d := savedDashboard(source)
	d.Components[0].Type = "Table"
	d.Components[0].SortDir = "ASC"
	got := runDashboard(t, f, f.user, saveDashboard(t, f, d))
	if got.Components[0].Status != "ok" || len(got.Components[0].Rows) != 2 || *got.Components[0].Rows[0].Value != "10" {
		t.Fatalf("text MIN must sort as text: %+v", got.Components)
	}
}
