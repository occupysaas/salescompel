package platform

import (
	"context"
	"encoding/json"
	"salescompel/internal/metadata"
	"salescompel/internal/reports"
	"testing"
)

// spec: rpt-03, rpt-04
func TestReportLookupAverageHiddenParent(t *testing.T) {
	f := newWriteFixture(t)
	user := sharingUser(t, f, "report-avg-hidden", "Standard User")
	setOWD(t, f, "Account", "None")
	setOWD(t, f, "Opportunity", "Read")
	if e := updateAs(t, f, f.user, "Account", f.account, map[string]any{"AnnualRevenue": json.Number("123")}); e != nil {
		t.Fatal(e)
	}
	reportOpportunity(t, f, f.user, "Hidden parent average", json.Number("1"), map[string]any{"AccountId": f.account})
	d := pipelineReport()
	d.Measures = []reports.Measure{{Function: "AVG", Path: "Account.AnnualRevenue"}}
	admin, e := runReport(t, f, f.user, d, reports.RunOptions{})
	if e != nil {
		t.Fatal(e)
	}
	if admin.Total.Measures[0] == nil || *admin.Total.Measures[0] != "123" {
		t.Fatal(admin)
	}
	r, e := runReport(t, f, user, d, reports.RunOptions{})
	if e != nil {
		t.Fatal(e)
	}
	if r.Total.Count != 1 || len(r.Groups) != 1 || r.Groups[0].Count != 1 || r.Total.Measures[0] != nil || r.Groups[0].Measures[0] != nil {
		t.Fatalf("%+v", r)
	}
}

// spec: rpt-03, rpt-05, rpt-06
func TestReportDetailCellLabels(t *testing.T) {
	f := newWriteFixture(t)
	user := sharingUser(t, f, "report-cell-hidden", "Standard User")
	if _, e := metadata.CreateField(context.Background(), f.s.pool, f.tenant, metadata.FieldInput{Object: "Opportunity", Name: "ReportStatus__c", Label: "Report Status", Type: "Picklist", Values: []metadata.PicklistValue{{Value: "open", Label: "Open display", Active: true}}}); e != nil {
		t.Fatal(e)
	}
	set := f.created("PermissionSet", `{"Name":"ReportCellLabels","Label":"Report Cell Labels"}`)
	f.created("FieldPermissions", `{"ParentId":"`+set+`","SobjectType":"Opportunity","Field":"Opportunity.ReportStatus__c","PermissionsRead":true}`)
	f.created("PermissionSetAssignment", `{"AssigneeId":"`+user+`","PermissionSetId":"`+set+`"}`)
	reportOpportunity(t, f, f.user, "Mapped cells", json.Number("1"), map[string]any{"AccountId": f.account, "ReportStatus__c": "open"})
	setOWD(t, f, "Account", "None")
	setOWD(t, f, "Opportunity", "Read")
	for _, format := range []reports.Format{"Tabular", "Summary"} {
		d := pipelineReport()
		d.Columns = []string{"ReportStatus__c", "AccountId"}
		d.Format = format
		d.ShowDetails = format == "Summary"
		if format == "Tabular" {
			d.Groupings = nil
		}
		rows := func(r reports.Result) [][]any {
			if format == "Summary" {
				return r.Groups[0].Rows
			}
			return r.Rows
		}
		admin, e := runReport(t, f, f.user, d, reports.RunOptions{})
		if e != nil {
			t.Fatal(e)
		}
		cells := rows(admin)
		if len(cells) != 1 || cells[0][0] != "Open display" {
			t.Fatalf("%s cells: %+v", format, cells)
		}
		lookup, ok := cells[0][1].(map[string]any)
		if !ok || lookup["id"] != f.account || lookup["name"] != "Write fixture" {
			t.Fatalf("%s lookup: %+v", format, cells[0][1])
		}
		hidden, e := runReport(t, f, user, d, reports.RunOptions{})
		if e != nil {
			t.Fatal(e)
		}
		if rows(hidden)[0][1] != nil {
			t.Fatalf("hidden lookup leaked: %+v", rows(hidden))
		}
	}
}
