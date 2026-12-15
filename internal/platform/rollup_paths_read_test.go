package platform

import (
	"slices"
	"testing"

	"salescompel/internal/fieldtype"
)

func TestRollupPathsRead(t *testing.T) {
	f := newRollupHTTP(t)
	m1, m2, m3 := f.master("Read one"), f.master("Read two"), f.master("Read three")
	for _, row := range []struct{ master, amount, stage string }{
		{m1, "20", "Won"}, {m1, "10", "Won"}, {m1, "99", "Open"},
		{m2, "10", "Won"},
		{m3, "50", "Open"},
	} {
		f.created("Rd__c", detailJSON(row.master, row.amount, row.stage))
	}
	f.want("m1", m1, "30", "3")
	f.want("m2", m2, "10", "1")
	f.want("m3", m3, "0", "1")

	// Describe: both carry their result kind's type and are calculated,
	// read-only and nillable (G63-05). Sum of a Number and a count are both
	// Number.
	code, body := f.do("GET", "sobjects/Rm__c/describe", "", false)
	if code != 200 {
		t.Fatalf("describe: %d %v", code, body)
	}
	described := map[string]map[string]any{}
	for _, raw := range body.(map[string]any)["fields"].([]any) {
		field := raw.(map[string]any)
		described[field["name"].(string)] = field
	}
	for _, name := range []string{"Total__c", "Lines__c"} {
		d := described[name]
		if d == nil || d["type"] != fieldtype.Number.DescribeType() || d["calculated"] != true || d["createable"] != false ||
			d["updateable"] != false || d["nillable"] != true {
			t.Fatalf("describe %s: %v", name, d)
		}
	}

	// SOQL selects, filters and sorts on the roll-up.
	code, body = f.query("SELECT Id, Total__c FROM Rm__c WHERE Total__c > 0 ORDER BY Total__c DESC")
	list, _ := body.(map[string]any)["records"].([]any)
	var ids, totals []string
	for _, r := range list {
		ids = append(ids, r.(map[string]any)["Id"].(string))
		totals = append(totals, numText(r.(map[string]any)["Total__c"]))
	}
	if code != 200 || !slices.Equal(ids, []string{m1, m2}) || !slices.Equal(totals, []string{"30", "10"}) {
		t.Fatalf("SOQL: %d %v", code, body)
	}

	// A candidate list view filters on it.
	view := lvCreate(t, f.readFixture, "Rm__c", "Private")
	lvRequest(t, f.readFixture, "PATCH", "candidate/sobjects/Rm__c/listviews/"+view,
		map[string]any{"filters": []map[string]string{{"field": "Total__c", "operation": "greaterThan", "value": "15"}}}, 204)
	results := lvRequest(t, f.readFixture, "GET", "sobjects/Rm__c/listviews/"+view+"/results", nil, 200).(map[string]any)
	if got := listViewIDs(results); !slices.Equal(got, []string{m1}) {
		t.Fatalf("list view: %v", results)
	}

	// A report groups the masters by Name and shows it.
	run := lvRequest(t, f.readFixture, "POST", reportsPath+"/run", map[string]any{"object": "Rm__c", "format": "Summary",
		"columns": []string{"Name", "Total__c"}, "scope": "Everything", "groupings": []any{map[string]any{"path": "Name", "order": "ASC"}}}, 200).(map[string]any)
	shown := map[string]string{}
	for _, g := range run["groups"].([]any) {
		group := g.(map[string]any)
		// A Name group's key holds the master's name; each detail row lists
		// the columns in order, Total__c as a JSON number.
		key, _ := group["key"].([]any)
		rows, _ := group["rows"].([]any)
		if len(key) != 1 || len(rows) != 1 {
			t.Fatalf("report group: %v", group)
		}
		cells := rows[0].([]any)
		shown[key[0].(string)] = numText(cells[1])
	}
	if shown["Read one"] != "30" || shown["Read two"] != "10" || shown["Read three"] != "0" || len(shown) != 3 {
		t.Fatalf("report: %v (%v)", shown, run)
	}

	// A REST GET of the master returns it.
	code, body = f.do("GET", "sobjects/Rm__c/"+m1, "", false)
	if record, _ := body.(map[string]any); code != 200 || numText(record["Total__c"]) != "30" || numText(record["Lines__c"]) != "3" {
		t.Fatalf("REST GET: %d %v", code, body)
	}
}
