package platform

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/dashboards"
	"salescompel/internal/listviews"
	"salescompel/internal/metadata"
	"salescompel/internal/policy"
	soqleng "salescompel/internal/soql"
)

const reportsPath = "candidate/reports"
const dashboardsPath = "candidate/dashboards"

func httpReportInput() map[string]any {
	return map[string]any{"developerName": "HTTPReport", "label": "HTTP report", "definition": map[string]any{"object": "Opportunity", "format": "Summary", "columns": []string{"Name", "Amount"}, "scope": "Everything", "groupings": []any{map[string]any{"path": "StageName", "order": "ASC"}}}}
}

// spec: rpt-01, rpt-02, rpt-06, rpt-08, fld-02
func TestHTTPReportsRoutes(t *testing.T) {
	f := newWriteFixture(t)
	user := f.newUser("http-reports", "Standard User")
	reportBulk(t, f, f.user, 23)
	for _, actor := range []readFixture{f.readFixture, user} {
		input := httpReportInput()
		id := lvRequest(t, actor, "POST", reportsPath, input, 201).(map[string]any)["id"].(string)
		path := reportsPath + "/" + id
		got := lvRequest(t, actor, "GET", path, nil, 200).(map[string]any)
		if got["id"] != id || got["ownedByMe"] != true || got["canEdit"] != true || got["lastRunDate"] != nil || got["definition"].(map[string]any)["showDetails"] != true {
			t.Fatal(got)
		}
		other := f.readFixture
		if actor.user == f.user {
			other = user
		}
		err := lvRequest(t, other, "GET", path, nil, 404).([]any)[0].(map[string]any)
		if err["errorCode"] != "NOT_FOUND" {
			t.Fatal(err)
		}
		list := lvRequest(t, actor, "GET", reportsPath+"?folder=Private&q=HTTP", nil, 200).([]any)
		if len(list) != 1 {
			t.Fatal(list)
		}
		preview := lvRequest(t, actor, "POST", reportsPath+"/run", input["definition"], 200).(map[string]any)
		groups := preview["groups"].([]any)
		if preview["total"].(map[string]any)["count"] != float64(23) || preview["truncated"] != true || len(groups[0].(map[string]any)["rows"].([]any)) != 20 {
			t.Fatal(preview)
		}
		run := lvRequest(t, actor, "POST", path+"/run", nil, 200).(map[string]any)
		if run["total"].(map[string]any)["count"] != float64(23) {
			t.Fatal(run)
		}
		got = lvRequest(t, actor, "GET", path, nil, 200).(map[string]any)
		if got["lastRunDate"] == nil {
			t.Fatal(got)
		}
		lvRequest(t, actor, "PATCH", path, map[string]any{"label": "Renamed"}, 204)
		got = lvRequest(t, actor, "GET", path, nil, 200).(map[string]any)
		if got["label"] != "Renamed" {
			t.Fatal(got)
		}
		lvRequest(t, actor, "DELETE", path, nil, 204)
		lvRequest(t, actor, "GET", path, nil, 404)
	}
	lvRequest(t, f.readFixture, "PUT", reportsPath, nil, 405)
	lvRequest(t, f.readFixture, "GET", reportsPath+"/bad/run/no", nil, 404)
	for _, raw := range []string{`null`, `{} {}`, `{"label":`, strings.Repeat(" ", 1<<20) + `{}`} {
		code, _ := f.do("POST", reportsPath, raw, false)
		if code != 400 {
			t.Fatal(code)
		}
	}
}

// spec: dsh-01, dsh-02, fld-02
func TestHTTPDashboardsRoutes(t *testing.T) {
	f := newWriteFixture(t)
	user := f.newUser("http-dashboards", "Standard User")
	source := saveReport(t, f, savedReport())
	input := map[string]any{"developerName": "HTTPDashboard", "label": "HTTP dashboard", "components": []any{map[string]any{"type": "Metric", "reportId": source}}}
	lvRequest(t, user, "POST", dashboardsPath, input, 403)
	input["folder"] = "Public"
	id := lvRequest(t, f.readFixture, "POST", dashboardsPath, input, 201).(map[string]any)["id"].(string)
	path := dashboardsPath + "/" + id
	for _, actor := range []readFixture{f.readFixture, user} {
		got := lvRequest(t, actor, "GET", path, nil, 200).(map[string]any)
		if got["components"].([]any)[0].(map[string]any)["measure"] != float64(-1) || got["canEdit"] != (actor.user == f.user) {
			t.Fatal(got)
		}
		list := lvRequest(t, actor, "GET", dashboardsPath+"?folder=Public&q=HTTP", nil, 200).([]any)
		if len(list) != 1 {
			t.Fatal(list)
		}
		run := lvRequest(t, actor, "POST", path+"/run", nil, 200).(map[string]any)
		if run["ranAt"] == nil || run["components"].([]any)[0].(map[string]any)["value"] != "0" {
			t.Fatal(run)
		}
	}
	lvRequest(t, user, "PATCH", path, map[string]any{"label": "No"}, 403)
	lvRequest(t, user, "DELETE", path, nil, 403)
	lvRequest(t, f.readFixture, "PATCH", path, map[string]any{"label": "Renamed", "folder": "Private"}, 204)
	lvRequest(t, user, "GET", path, nil, 404)
	lvRequest(t, f.readFixture, "DELETE", path, nil, 204)
	lvRequest(t, f.readFixture, "GET", path, nil, 404)
	lvRequest(t, f.readFixture, "GET", path+"/run", nil, 405)
}

// spec: rpt-02, rpt-03, rpt-07
func TestHTTPReportsFieldsAndRedaction(t *testing.T) {
	f := newWriteFixture(t)
	ctx := context.Background()
	field, e := metadata.CreateField(ctx, f.s.pool, f.tenant, metadata.FieldInput{Object: "Opportunity", Name: "HTTPSecret__c", Label: "HTTP Secret", Type: "Text", Length: 80})
	if e != nil {
		t.Fatal(e)
	}
	user := f.newUser("http-fields", "Standard User")
	r := savedReport()
	r.Definition.Filters = []listviews.Filter{{Field: field.Name, Operation: "equals", Value: "hidden-filter-literal"}}
	id := saveReport(t, f, r)
	if _, e = f.s.pool.Exec(ctx, `UPDATE sc_setup.field_permissions SET permissions_read=false,permissions_edit=false WHERE tenant_id=$1 AND field=$2`, f.tenant, "Opportunity."+field.Name); e != nil {
		t.Fatal(e)
	}
	user.revoke("Standard User", "Account")
	got := lvRequest(t, user, "GET", reportsPath+"/"+id, nil, 200).(map[string]any)
	raw, _ := json.Marshal(got)
	if strings.Contains(string(raw), "hidden-filter-literal") || got["hiddenPaths"] == nil {
		t.Fatal(got)
	}
	rows := lvRequest(t, user, "GET", reportsPath, nil, 200).([]any)
	if len(rows) != 1 || !reflect.DeepEqual(rows[0], got) {
		t.Fatalf("list=%+v get=%+v", rows, got)
	}
	lvRequest(t, user, "POST", reportsPath+"/"+id+"/run", nil, 403)
	for _, actor := range []readFixture{f.readFixture, user} {
		fields := lvRequest(t, actor, "GET", reportsPath+"/fields?object=Opportunity", nil, 200).([]any)
		found, hop, two := false, false, false
		for _, entry := range fields {
			v := entry.(map[string]any)
			path := v["path"].(string)
			if v["aggregatable"] == nil || v["children"] == nil || v["type"] == nil || v["label"] == nil {
				t.Fatal(v)
			}
			found = found || path == field.Name
			hop = hop || path == "Account.Name"
			two = two || path == "Account.Owner.Name"
			if strings.Count(path, ".") > 2 {
				t.Fatal(v)
			}
		}
		if found != (actor.user == f.user) || hop != (actor.user == f.user) || two != (actor.user == f.user) {
			t.Fatal(found, hop, two)
		}
	}
}

// spec: rpt-03, dsh-02
func TestHTTPReportsEngineErrorDoesNotEchoLiteral(t *testing.T) {
	f := newWriteFixture(t)
	r := savedReport()
	// The first literal deliberately collides with the field named in the raw
	// numeric-type diagnostic, proving that the HTTP boundary is fully static.
	const storedLiteral = "Amount"
	r.Definition.Filters = []listviews.Filter{{Field: "Name", Operation: "equals", Value: storedLiteral}, {Field: "Amount", Operation: "equals", Value: "987654321987654321987654321"}}
	id := saveReport(t, f, r)
	rawErr := reportTx(t, f, f.user, func(s *Store, p Principal, snap metadata.Snapshot) error {
		exec, _ := policy.ForAPI(p, "65.0")
		q, e := soqleng.Parse("SELECT COUNT(Id) n FROM Opportunity WHERE Name = 'Amount' AND Amount = 987654321987654321987654321")
		if e != nil {
			return e
		}
		_, e = soqleng.RunAST(context.Background(), s.tx, exec, snap, q, soqleng.Options{})
		return e
	})
	if rawErr == nil || !strings.Contains(rawErr.Error(), storedLiteral) {
		t.Fatalf("expected raw engine diagnostic containing the stored literal: %v", rawErr)
	}
	want, _ := apiCode(rawErr)
	out := lvRequest(t, f.readFixture, "POST", reportsPath+"/"+id+"/run", nil, 400)
	raw, _ := json.Marshal(out)
	if strings.Contains(string(raw), storedLiteral) || out.([]any)[0].(map[string]any)["message"] != "Invalid report query" || out.([]any)[0].(map[string]any)["errorCode"] != want {
		t.Fatal(string(raw))
	}
	d := saveDashboard(t, f, savedDashboard(id))
	got := lvRequest(t, f.readFixture, "POST", dashboardsPath+"/"+d+"/run", nil, 200)
	raw, _ = json.Marshal(got)
	if strings.Contains(string(raw), storedLiteral) {
		t.Fatal(string(raw))
	}
}

// Simulate the READ COMMITTED visibility change immediately before MarkRun.
type reportDeletedAtMark struct {
	pgx.Tx
	loads      int
	tenant, id string
}

func (tx *reportDeletedAtMark) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	if strings.Contains(sql, "FROM sc_ui.reports WHERE") && !strings.Contains(sql, "EXISTS") {
		tx.loads++
		if tx.loads == 2 {
			if _, e := tx.Tx.Exec(ctx, `DELETE FROM sc_ui.reports WHERE tenant_id=$1 AND id=$2`, tx.tenant, tx.id); e != nil {
				panic(e)
			}
		}
	}
	return tx.Tx.QueryRow(ctx, sql, args...)
}

// spec: dsh-02
func TestHTTPDashboardsConcurrentReportDelete(t *testing.T) {
	f := newWriteFixture(t)
	source := saveReport(t, f, savedReport())
	id := saveDashboard(t, f, savedDashboard(source))
	e := reportTx(t, f, f.user, func(s *Store, p Principal, snap metadata.Snapshot) error {
		exec, _ := policy.ForAPI(p, "65.0")
		tx := &reportDeletedAtMark{Tx: s.tx, tenant: p.Tenant, id: source}
		got, e := dashboards.Run(context.Background(), tx, exec, snap, p, id)
		if e == nil && (len(got.Components) != 1 || got.Components[0].Status != "ok") {
			return fmt.Errorf("unexpected result %+v", got)
		}
		return e
	})
	if e != nil {
		t.Fatal(e)
	}
}
