package platform

import (
	"context"
	"encoding/json"
	"fmt"
	"math/big"
	"strings"
	"testing"

	"salescompel/internal/listviews"
	"salescompel/internal/metadata"
	"salescompel/internal/policy"
	"salescompel/internal/reports"
	soqleng "salescompel/internal/soql"
)

func pipelineReport() reports.Definition {
	return reports.Definition{Object: "Opportunity", Format: "Summary", Columns: []string{"Name", "Amount"}, Scope: "Everything", Groupings: []reports.Grouping{{Path: "StageName", Order: "ASC"}}, Measures: []reports.Measure{{Function: "SUM", Path: "Amount"}}}
}
func runReport(t *testing.T, f writeFixture, user string, d reports.Definition, opt reports.RunOptions) (reports.Result, error) {
	t.Helper()
	var r reports.Result
	e := as(t, f, user, func(s *Store, p Principal) error {
		ctx := context.Background()
		snap, e := metadata.Load(ctx, s.tx, p.Tenant)
		if e != nil {
			return e
		}
		exec, e := policy.ForAPI(p, "65.0")
		if e != nil {
			return e
		}
		r, e = reports.Run(ctx, s.tx, exec, snap, d, opt)
		return e
	})
	return r, e
}
func checkReportTotal(t *testing.T, f writeFixture, user string, d reports.Definition) reports.Result {
	t.Helper()
	r, e := runReport(t, f, user, d, reports.RunOptions{})
	if e != nil {
		t.Fatal(e)
	}
	e = as(t, f, user, func(s *Store, p Principal) error {
		ctx := context.Background()
		snap, e := metadata.Load(ctx, s.tx, p.Tenant)
		if e != nil {
			return e
		}
		exec, _ := policy.ForAPI(p, "65.0")
		q, _ := soqleng.Parse("SELECT COUNT(Id) n, SUM(Amount) total FROM Opportunity")
		direct, e := soqleng.RunAST(ctx, s.tx, exec, snap, q, soqleng.Options{})
		if e != nil {
			return e
		}
		row := direct.Records[0]
		if fmt.Sprint(row["n"]) != fmt.Sprint(r.Total.Count) {
			t.Fatalf("count %+v vs %+v", r.Total, row)
		}
		if row["total"] != nil {
			if _, bad := row["total"].(float64); bad {
				t.Fatalf("BLOCKED: SUM(Amount) returned float64: %T %v", row["total"], row["total"])
			}
			a, ok := new(big.Rat).SetString(fmt.Sprint(row["total"]))
			if !ok || r.Total.Measures[0] == nil {
				t.Fatal(row, r.Total)
			}
			b, ok := new(big.Rat).SetString(*r.Total.Measures[0])
			if !ok || a.Cmp(b) != 0 {
				t.Fatal(row, r.Total)
			}
		}
		return nil
	})
	if e != nil {
		t.Fatal(e)
	}
	return r
}
func reportOpportunity(t *testing.T, f writeFixture, user, name string, amount any, extra map[string]any) string {
	t.Helper()
	data := map[string]any{"Name": name, "StageName": "Qualify", "CloseDate": "2026-12-31", "Amount": amount}
	for k, v := range extra {
		data[k] = v
	}
	return mustCreate(t, f, user, "Opportunity", data)
}

// spec: rpt-03, rpt-04, rpt-09
func TestReportTotalsMatchVisibleRecords(t *testing.T) {
	f := newWriteFixture(t)
	_, mid, rep, peer := hierarchy(t, f)
	setOWD(t, f, "Opportunity", "None")
	for i, user := range []string{mid, rep, peer} {
		reportOpportunity(t, f, user, fmt.Sprint(i), json.Number("0.10"), nil)
	}
	for _, user := range []string{mid, rep, peer, f.user} {
		checkReportTotal(t, f, user, pipelineReport())
	}
}

// spec: rpt-03, rpt-04
func TestReportHiddenParentCountsAsBlank(t *testing.T) {
	f := newWriteFixture(t)
	user := sharingUser(t, f, "report-parent", "Standard User")
	setOWD(t, f, "Account", "None")
	setOWD(t, f, "Opportunity", "Read")
	if e := updateAs(t, f, f.user, "Account", f.account, map[string]any{"Industry": "Banking"}); e != nil {
		t.Fatal(e)
	}
	reportOpportunity(t, f, f.user, "Visible child", json.Number("0.10"), map[string]any{"AccountId": f.account})
	d := pipelineReport()
	d.Groupings = []reports.Grouping{{Path: "Account.Industry", Order: "ASC"}}
	admin := checkReportTotal(t, f, f.user, d)
	if admin.Groups[0].Label[0] != "Banking" {
		t.Fatalf("%+v", admin)
	}
	r := checkReportTotal(t, f, user, d)
	if len(r.Groups) != 1 || r.Groups[0].Label[0] != "(blank)" || r.Total.Count != 1 {
		t.Fatalf("%+v", r)
	}
}

// spec: rpt-04
func TestReportNoVisibleRecords(t *testing.T) {
	f := newWriteFixture(t)
	user := sharingUser(t, f, "report-empty", "Standard User")
	setOWD(t, f, "Opportunity", "None")
	reportOpportunity(t, f, f.user, "Hidden", json.Number("1"), nil)
	d := pipelineReport()
	d.Measures = append(d.Measures, reports.Measure{Function: "AVG", Path: "Amount"}, reports.Measure{Function: "MIN", Path: "Amount"}, reports.Measure{Function: "MAX", Path: "Amount"})
	r := checkReportTotal(t, f, user, d)
	if r.Total.Count != 0 || len(r.Groups) != 0 || *r.Total.Measures[0] != "0" {
		t.Fatal(r)
	}
	for _, m := range r.Total.Measures[1:] {
		if m != nil {
			t.Fatal(r)
		}
	}
}

// spec: rpt-05
func TestReportDateGroupingEdges(t *testing.T) {
	f := newWriteFixture(t)
	reportOpportunity(t, f, f.user, "Boundary", json.Number("1"), nil)
	if _, e := metadata.CreateField(context.Background(), f.s.pool, f.tenant, metadata.FieldInput{Object: "Opportunity", Name: "ReportDate__c", Label: "Report Date", Type: "DateTime"}); e != nil {
		t.Fatal(e)
	}
	reportOpportunity(t, f, f.user, "Blank date", json.Number("2"), nil)
	if e := updateAs(t, f, f.user, "Opportunity", queryAs(t, f, f.user, "SELECT Id FROM Opportunity WHERE Name = 'Boundary'").Records[0]["Id"].(string), map[string]any{"ReportDate__c": "2026-12-31T23:30:00Z"}); e != nil {
		t.Fatal(e)
	}
	for _, order := range []string{"ASC", "DESC"} {
		for gran, label := range map[string]string{"Month": "December 2026", "Quarter": "Q4 2026", "Year": "2026", "Day": "2026-12-31"} {
			d := pipelineReport()
			d.Groupings = []reports.Grouping{{Path: "ReportDate__c", Order: order, DateGranularity: gran}}
			d.ShowDetails = true
			r := checkReportTotal(t, f, f.user, d)
			if len(r.Groups) != 2 || r.Groups[0].Label[0] != label || r.Groups[1].Label[0] != "(blank)" || len(r.Groups[0].Rows) != 1 || len(r.Groups[1].Rows) != 1 {
				t.Fatalf("%s %s %+v", gran, order, r.Groups)
			}
		}
	}
}

// spec: rpt-03, rpt-07
func TestReportFieldAccess(t *testing.T) {
	f := newWriteFixture(t)
	e := as(t, f, f.user, func(s *Store, p Principal) error {
		ctx := context.Background()
		snap, e := metadata.Load(ctx, s.tx, p.Tenant)
		if e != nil {
			return e
		}
		p.Perms = policy.Union(policy.PermissionSet{Objects: map[string]policy.ObjectAccess{"Opportunity": {Read: true}}, Fields: map[string]policy.FieldAccess{"Opportunity.StageName": {Read: true}}})
		exec, _ := policy.ForAPI(p, "65.0")
		d := pipelineReport()
		d.Measures = nil
		r, e := reports.Run(ctx, s.tx, exec, snap, d, reports.RunOptions{})
		if e != nil {
			return e
		}
		if len(r.HiddenColumns) != 1 || r.HiddenColumns[0] != "Amount" {
			t.Fatalf("%+v", r)
		}
		for _, kind := range []string{"measure", "grouping", "sort", "filter", "owner"} {
			d := pipelineReport()
			d.Measures = nil
			switch kind {
			case "measure":
				d.Measures = []reports.Measure{{Function: "SUM", Path: "Amount"}}
			case "grouping":
				d.Groupings = []reports.Grouping{{Path: "Amount", Order: "ASC"}}
			case "sort":
				d.SortPath = "Amount"
				d.SortDirection = "ASC"
			case "filter":
				d.Filters = append(d.Filters, listviews.Filter{Field: "Amount", Operation: "greaterThan", Value: "987654321"})
			case "owner":
				d.Groupings = []reports.Grouping{{Path: "Owner.Name", Order: "ASC"}}
			}
			_, e := reports.Run(ctx, s.tx, exec, snap, d, reports.RunOptions{})
			if e == nil || !strings.Contains(e.Error(), "You can't use the column ") || strings.Contains(e.Error(), "987654321") {
				t.Fatalf("%s: %v", kind, e)
			}
			code, _ := apiCode(e)
			if code != "INSUFFICIENT_ACCESS" {
				t.Fatal(e)
			}
		}
		p.Perms = policy.Union(policy.PermissionSet{System: policy.SystemPerms{APIEnabled: true}, Objects: map[string]policy.ObjectAccess{"Opportunity": {Read: true}}})
		exec, _ = policy.ForAPI(p, "65.0")
		d.Groupings = []reports.Grouping{{Path: "Owner.Name", Order: "ASC"}}
		_, e = reports.Run(ctx, s.tx, exec, snap, d, reports.RunOptions{})
		return e
	})
	if e != nil {
		t.Fatal(e)
	}
}

// spec: rpt-06
func TestReportTruncation(t *testing.T) {
	f := newWriteFixture(t)
	reportBulk(t, f, f.user, 2001)
	d := pipelineReport()
	d.ShowDetails = true
	r := checkReportTotal(t, f, f.user, d)
	n := 0
	for _, g := range r.Groups {
		n += len(g.Rows)
	}
	if got := f.setupCount("SELECT count(*) FROM sc_query.locators WHERE tenant_id=$1"); got != 0 {
		t.Fatalf("report stored %d query locators", got)
	}
	if n != 2000 || !r.Truncated || r.Total.Count != 2001 {
		t.Fatalf("rows=%d truncated=%t total=%+v", n, r.Truncated, r.Total)
	}
}

// spec: rpt-04
func TestReportGroupLimit(t *testing.T) {
	f := newWriteFixture(t)
	reportBulk(t, f, f.user, 2001)
	d := pipelineReport()
	d.Groupings = []reports.Grouping{{Path: "Name", Order: "ASC"}}
	_, e := runReport(t, f, f.user, d, reports.RunOptions{})
	code, _ := apiCode(e)
	if e == nil || e.Error() != "QUERY_TOO_COMPLICATED: This report has more than 2,000 groups. Add filters or change the groupings." {
		t.Fatal(e)
	}
	if code != "QUERY_TOO_COMPLICATED" {
		t.Fatal(e)
	}
}
func reportBulk(t *testing.T, f writeFixture, user string, n int) {
	t.Helper()
	e := as(t, f, f.user, func(s *Store, p Principal) error {
		_, e := s.tx.Exec(context.Background(), `INSERT INTO opportunities(tenant_id,id,name,owner_id,stage_name,close_date,amount) SELECT $1,'006'||lpad(n::text,12,'0')||'AAA','Report '||n,$2,'Qualify','2026-12-31'::date,0.10 FROM generate_series(1,$3::int) n`, p.Tenant, user, n)
		return e
	})
	if e != nil {
		t.Fatal(e)
	}
}

// spec: rpt-05
func TestReportLookupIdentity(t *testing.T) {
	f := newWriteFixture(t)
	for i := 0; i < 2; i++ {
		account := mustCreate(t, f, f.user, "Account", map[string]any{"Name": "Same label"})
		reportOpportunity(t, f, f.user, fmt.Sprint(i), json.Number("0.10"), map[string]any{"AccountId": account})
	}
	d := pipelineReport()
	d.Groupings = []reports.Grouping{{Path: "AccountId", Order: "ASC"}}
	d.ShowDetails = true
	r := checkReportTotal(t, f, f.user, d)
	if len(r.Groups) != 2 || r.Groups[0].Key[0] == r.Groups[1].Key[0] || r.Groups[0].Label[0] != "Same label" || r.Groups[1].Label[0] != "Same label" || len(r.Groups[0].Rows) != 1 || len(r.Groups[1].Rows) != 1 {
		t.Fatalf("%+v", r.Groups)
	}
	user := sharingUser(t, f, "lookup-hidden", "Standard User")
	setOWD(t, f, "Account", "None")
	setOWD(t, f, "Opportunity", "Read")
	r = checkReportTotal(t, f, user, d)
	if len(r.Groups) != 1 || r.Groups[0].Count != 2 || r.Groups[0].Label[0] != "(blank)" {
		t.Fatalf("%+v", r.Groups)
	}
}

// spec: rpt-06, rpt-07
func TestReportPreviewAndMissingPath(t *testing.T) {
	f := newWriteFixture(t)
	reportBulk(t, f, f.user, 21)
	d := pipelineReport()
	d.Format = "Tabular"
	d.Groupings = nil
	r, e := runReport(t, f, f.user, d, reports.RunOptions{DetailLimit: 20})
	if e != nil {
		t.Fatal(e)
	}
	if len(r.Rows) != 20 || !r.Truncated || r.Total.Count != 21 {
		t.Fatal(r)
	}
	d.Measures = []reports.Measure{{Function: "SUM", Path: "Deleted__c"}}
	_, e = runReport(t, f, f.user, d, reports.RunOptions{})
	code, _ := apiCode(e)
	if code != "INVALID_FIELD" || !strings.Contains(e.Error(), "The column Deleted__c is no longer available. Edit the report to remove it.") {
		t.Fatal(e)
	}
}

// spec: rpt-06, rpt-09
func TestReportPreservesTransactionSettings(t *testing.T) {
	f := newWriteFixture(t)
	if e := as(t, f, f.user, func(s *Store, p Principal) error {
		ctx := context.Background()
		snap, e := metadata.Load(ctx, s.tx, p.Tenant)
		if e != nil {
			return e
		}
		exec, _ := policy.ForAPI(p, "65.0")
		for _, setting := range []string{"on", "off"} {
			if _, e = s.tx.Exec(ctx, "SELECT set_config('jit',$1,true)", setting); e != nil {
				return e
			}
			if _, e = reports.Run(ctx, s.tx, exec, snap, pipelineReport(), reports.RunOptions{}); e != nil {
				return e
			}
			var got string
			if e = s.tx.QueryRow(ctx, "SELECT current_setting('jit')").Scan(&got); e != nil {
				return e
			}
			if got != setting {
				t.Fatalf("jit=%s want %s", got, setting)
			}
		}
		return nil
	}); e != nil {
		t.Fatal(e)
	}
}
