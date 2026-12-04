package platform

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/dashboards"
	"salescompel/internal/metadata"
	"salescompel/internal/policy"
	"salescompel/internal/reports"
)

func TestHTTPAnalyticsStrictDefinitionKeys(t *testing.T) {
	f := newWriteFixture(t)
	id := saveReport(t, f, savedReport())
	for _, change := range []func(map[string]any){
		func(d map[string]any) { d["filtres"] = []any{} },
		func(d map[string]any) {
			d["filters"] = []any{map[string]any{"field": "Name", "operaton": "equals", "value": "secret"}}
		},
		func(d map[string]any) { d["Object"] = d["object"]; delete(d, "object") },
	} {
		t.Run("definition", func(t *testing.T) {
			input := httpReportInput()
			d := input["definition"].(map[string]any)
			change(d)
			for _, req := range []struct {
				method, path, code string
				body               any
			}{
				{"POST", reportsPath + "/run", "JSON_PARSER_ERROR", d},
				{"POST", reportsPath, "FIELD_INTEGRITY_EXCEPTION", input},
				{"PATCH", reportsPath + "/" + id, "FIELD_INTEGRITY_EXCEPTION", map[string]any{"definition": d}},
			} {
				got := lvRequest(t, f.readFixture, req.method, req.path, req.body, 400).([]any)[0].(map[string]any)
				if got["errorCode"] != req.code || got["message"] != "Invalid report definition" {
					t.Fatal(got)
				}
			}
		})
	}
	did := saveDashboard(t, f, savedDashboard(id))
	for _, key := range []string{"mesure", "Measure"} {
		input := map[string]any{"developerName": "Bad", "label": "Bad", "components": []any{map[string]any{"type": "Metric", "reportId": id, key: 0}}}
		for _, req := range []struct{ method, path string }{{"POST", dashboardsPath}, {"PATCH", dashboardsPath + "/" + did}} {
			got := lvRequest(t, f.readFixture, req.method, req.path, input, 400).([]any)[0].(map[string]any)
			if got["errorCode"] != "FIELD_INTEGRITY_EXCEPTION" || got["message"] != "Invalid dashboard property" {
				t.Fatal(got)
			}
		}
	}
}

type detailQueryCounter struct {
	pgx.Tx
	details *int
}

func (tx *detailQueryCounter) Begin(ctx context.Context) (pgx.Tx, error) {
	sub, e := tx.Tx.Begin(ctx)
	return &detailQueryCounter{Tx: sub, details: tx.details}, e
}
func (tx *detailQueryCounter) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	if strings.Contains(sql, "__offset_total") {
		*tx.details++
	}
	return tx.Tx.QueryRow(ctx, sql, args...)
}
func TestDashboardOmitsSourceDetails(t *testing.T) {
	f := newWriteFixture(t)
	reportBulk(t, f, f.user, 2)
	for _, format := range []reports.Format{"Tabular", "Summary"} {
		t.Run(string(format), func(t *testing.T) {
			r := savedReport()
			r.DeveloperName = string(format)
			r.Definition.Format = format
			r.Definition.ShowDetails = true
			if format == "Tabular" {
				r.Definition.Groupings = nil
				r.Definition.ShowDetails = false
			}
			id := saveReport(t, f, r)
			d := savedDashboard(id)
			d.DeveloperName = string(format)
			did := saveDashboard(t, f, d)
			details := 0
			e := reportTx(t, f, f.user, func(s *Store, p Principal, snap metadata.Snapshot) error {
				exec, _ := policy.ForAPI(p, "65.0")
				got, e := dashboards.Run(context.Background(), &detailQueryCounter{Tx: s.tx, details: &details}, exec, snap, p, did)
				if e == nil && (got.Components[0].Status != "ok" || *got.Components[0].Value != "0.2") {
					t.Fatalf("%+v", got)
				}
				return e
			})
			if e != nil {
				t.Fatal(e)
			}
			if details != 0 {
				t.Fatalf("issued %d detail queries", details)
			}
		})
	}
}

// Stored JSON remains forwards tolerant despite strict submitted definitions.
func TestAnalyticsStoredRowsRemainLenient(t *testing.T) {
	f := newWriteFixture(t)
	id := saveReport(t, f, savedReport())
	did := saveDashboard(t, f, savedDashboard(id))
	_, e := f.s.pool.Exec(context.Background(), `UPDATE sc_ui.reports SET definition=definition || '{"future":true}'::jsonb WHERE tenant_id=$1 AND id=$2`, f.tenant, id)
	if e != nil {
		t.Fatal(e)
	}
	_, e = f.s.pool.Exec(context.Background(), `UPDATE sc_ui.dashboards SET components=jsonb_set(components,'{0,future}','true') WHERE tenant_id=$1 AND id=$2`, f.tenant, did)
	if e != nil {
		t.Fatal(e)
	}
	lvRequest(t, f.readFixture, "GET", reportsPath+"/"+id, nil, 200)
	lvRequest(t, f.readFixture, "GET", dashboardsPath+"/"+did, nil, 200)
}

func TestReportTotalsOnlyOmitsAllRows(t *testing.T) {
	f := newWriteFixture(t)
	reportBulk(t, f, f.user, 2)
	for _, format := range []reports.Format{"Tabular", "Summary"} {
		d := pipelineReport()
		d.Format = format
		d.ShowDetails = format == "Summary"
		if format == "Tabular" {
			d.Groupings = nil
		}
		opt := reports.RunOptions{TotalsOnly: true, DetailLimit: 1}
		got, e := runReport(t, f, f.user, d, opt)
		if e != nil {
			t.Fatal(e)
		}
		if len(got.Rows) != 0 || got.Truncated || got.Total.Count != 2 {
			t.Fatalf("%+v", got)
		}
		for _, g := range got.Groups {
			if len(g.Rows) != 0 {
				t.Fatal(g)
			}
		}
	}
}

func TestReportRedactListMatchesGet(t *testing.T) {
	// The HTTP hidden-field fixture also checks equality on the actual list route.
	f := newWriteFixture(t)
	id := saveReport(t, f, savedReport())
	got := lvRequest(t, f.readFixture, "GET", reportsPath+"/"+id, nil, 200)
	rows := lvRequest(t, f.readFixture, "GET", reportsPath, nil, 200).([]any)
	if len(rows) != 1 || !reflect.DeepEqual(rows[0], got) {
		t.Fatalf("list=%+v get=%+v", rows, got)
	}
}
