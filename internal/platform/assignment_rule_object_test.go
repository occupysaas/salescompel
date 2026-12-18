package platform

import (
	"fmt"
	"testing"
)

// TestAssignmentRuleObjectReadOnly: AssignmentRule is a read-only setup
// object (Plan 76, D76-17, D76-18). Modify All Data, View All Data and
// Manage Users read it; a standard user doesn't see it; no REST-family
// write changes it, even with Modify All Data; another tenant's rules never
// show.
func TestAssignmentRuleObjectReadOnly(t *testing.T) {
	f := newAssignHTTP(t)
	r1 := f.rules["R1"]

	code, body := f.do("GET", "sobjects/AssignmentRule/describe", "", false)
	d, _ := body.(map[string]any)
	if code != 200 || d["queryable"] != true || d["createable"] != false || d["updateable"] != false || d["deletable"] != false {
		t.Fatalf("describe: %d %v", code, body)
	}

	viewAll := flowViewUser(f.writeFixture, "assign-view-all", "Assign_View_All", "PermissionsViewAllData")
	manageUsers := flowViewUser(f.writeFixture, "assign-manage-users", "Assign_Manage_Users", "PermissionsManageUsers")
	const q = "SELECT Id, Name, Active, SobjectType FROM AssignmentRule ORDER BY Name"
	for who, u := range map[string]readFixture{"Modify All Data": f.readFixture, "View All Data": viewAll, "Manage Users": manageUsers} {
		rows := assignmentRows(u, q)
		if len(rows) != 2 ||
			rows[0]["Id"] != r1 || rows[0]["Name"] != "R1" || rows[0]["Active"] != true || rows[0]["SobjectType"] != "Lead" ||
			rows[1]["Id"] != f.rules["R2"] || rows[1]["Name"] != "R2" || rows[1]["Active"] != false || rows[1]["SobjectType"] != "Lead" {
			t.Fatalf("%s: %v", who, rows)
		}
	}
	code, body = f.ua.query(q)
	wantFailure(t, "Standard User", code, body, 400, "INVALID_TYPE")
	// Describe and retrieve have the same readers as SOQL (D76-17).
	for who, u := range map[string]readFixture{"View All Data": viewAll, "Manage Users": manageUsers} {
		if code, body = u.do("GET", "sobjects/AssignmentRule/describe", "", false); code != 200 {
			t.Fatalf("%s describe: %d %v", who, code, body)
		}
		if code, body = u.do("GET", "sobjects/AssignmentRule/"+r1, "", false); code != 200 || body.(map[string]any)["Name"] != "R1" {
			t.Fatalf("%s retrieve: %d %v", who, code, body)
		}
	}
	for _, path := range []string{"sobjects/AssignmentRule/describe", "sobjects/AssignmentRule/" + r1} {
		code, body = f.ua.do("GET", path, "", false)
		wantFailure(t, "Standard User GET "+path, code, body, 404, "NOT_FOUND")
	}

	code, body = f.do("GET", "sobjects/AssignmentRule/"+r1, "", false)
	if m, _ := body.(map[string]any); code != 200 || m["Name"] != "R1" {
		t.Fatalf("retrieve R1: %d %v", code, body)
	}

	// Writes are refused for the administrator on every path, as on every
	// read-only setup object.
	const refused = "INSUFFICIENT_ACCESS_OR_READONLY"
	for _, w := range []struct{ method, path, body string }{
		{"POST", "sobjects/AssignmentRule", `{"Name":"Assign New","Active":false,"SobjectType":"Lead"}`},
		{"PATCH", "sobjects/AssignmentRule/" + r1, `{"Name":"Assign Changed","Active":false}`},
		{"DELETE", "sobjects/AssignmentRule/" + r1, ""},
	} {
		code, body = f.do(w.method, w.path, w.body, false)
		wantFailure(t, w.method+" "+w.path, code, body, 403, refused)
	}
	composite := `{"allOrNone":false,"compositeRequest":[` +
		`{"method":"POST","url":"/services/data/v65.0/sobjects/AssignmentRule","referenceId":"create","body":{"Name":"Assign Composite","SobjectType":"Lead"}},` +
		`{"method":"PATCH","url":"/services/data/v65.0/sobjects/AssignmentRule/` + r1 + `","referenceId":"update","body":{"Active":false}},` +
		`{"method":"DELETE","url":"/services/data/v65.0/sobjects/AssignmentRule/` + r1 + `","referenceId":"remove"}]}`
	code, body = f.do("POST", "composite", composite, false)
	m, _ := body.(map[string]any)
	subs, _ := m["compositeResponse"].([]any)
	if code != 200 || len(subs) != 3 {
		t.Fatalf("composite: %d %v", code, body)
	}
	for _, s := range subs {
		sub, _ := s.(map[string]any)
		status, _ := sub["httpStatusCode"].(float64)
		wantFailure(t, "composite "+fmt.Sprint(sub["referenceId"]), int(status), sub["body"], 403, refused)
	}
	collections := []struct{ method, path, body string }{
		{"POST", "composite/sobjects", `{"allOrNone":false,"records":[{"attributes":{"type":"AssignmentRule"},"Name":"Assign Collections","SobjectType":"Lead"}]}`},
		{"PATCH", "composite/sobjects", `{"allOrNone":false,"records":[{"attributes":{"type":"AssignmentRule"},"id":"` + r1 + `","Active":false}]}`},
		{"DELETE", "composite/sobjects?allOrNone=false&ids=" + r1, ""},
	}
	for _, c := range collections {
		code, body = f.do(c.method, c.path, c.body, false)
		items, _ := body.([]any)
		if code != 200 || len(items) != 1 {
			t.Fatalf("collections %s: %d %v", c.method, code, body)
		}
		item, _ := items[0].(map[string]any)
		errs, _ := item["errors"].([]any)
		if item["success"] != false || len(errs) != 1 || errs[0].(map[string]any)["statusCode"] != refused {
			t.Fatalf("collections %s: %v, want one %s", c.method, item, refused)
		}
	}

	rows := assignmentRows(f.readFixture, q)
	if len(rows) != 2 || rows[0]["Id"] != r1 || rows[0]["Name"] != "R1" || rows[0]["Active"] != true || rows[1]["Name"] != "R2" {
		t.Fatalf("rules changed by a refused write: %v", rows)
	}

	// Another tenant's rules never show in this tenant.
	other := newWriteFixture(t)
	theirs := installLeadRules(other.readFixture, "T2", leadRule("T2", leadEntry(other.user)))["T2"]
	if rows = assignmentRows(f.readFixture, q); len(rows) != 2 || rows[0]["Name"] != "R1" || rows[1]["Name"] != "R2" {
		t.Fatalf("tenant one sees %v", rows)
	}
	if rows = assignmentRows(f.readFixture, "SELECT Id FROM AssignmentRule WHERE Id = '"+theirs+"'"); len(rows) != 0 {
		t.Fatalf("tenant one reads tenant two's rule: %v", rows)
	}
	if code, body = f.do("GET", "sobjects/AssignmentRule/"+theirs, "", false); code != 404 {
		t.Fatalf("retrieve of tenant two's rule: %d %v", code, body)
	}
	if rows = assignmentRows(other.readFixture, "SELECT Name FROM AssignmentRule"); len(rows) != 1 || rows[0]["Name"] != "T2" {
		t.Fatalf("tenant two sees %v", rows)
	}
}
