package platform

import (
	"context"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/flow"
	"salescompel/internal/metadata"
)

// flowViewXML is a flow file whose version label is label.
func flowViewXML(label string) []byte {
	return []byte(`<Flow xmlns="http://soap.sforce.com/2006/04/metadata"><apiVersion>62.0</apiVersion><label>` + label +
		`</label><processType>AutoLaunchedFlow</processType><start><connector><targetReference>U</targetReference></connector></start><recordUpdates><name>U</name><object>Account</object><inputAssignments><field>Description</field><value><stringValue>updated</stringValue></value></inputAssignments></recordUpdates></Flow>`)
}

// deployFlowVersions stores one version per label of flow name in f's tenant,
// as a deploy does, and returns the definition ID and the version IDs in
// number order.
func deployFlowVersions(t *testing.T, f readFixture, name string, labels ...string) (string, []string) {
	t.Helper()
	ctx := context.Background()
	var definition string
	var versions []string
	if e := metadata.OwnerTx(ctx, f.s.pool, f.tenant, func(tx pgx.Tx) error {
		for _, label := range labels {
			if _, _, e := flow.AddVersion(ctx, tx, name, flowViewXML(label), f.user); e != nil {
				return e
			}
		}
		d, vs, found, e := flow.Get(ctx, tx, name)
		if e != nil || !found {
			return fmt.Errorf("flow %s: found %v, %v", name, found, e)
		}
		definition, versions = d.ID, nil
		for _, v := range vs {
			versions = append(versions, v.ID)
		}
		return nil
	}); e != nil {
		t.Fatal(e)
	}
	if len(versions) != len(labels) {
		t.Fatalf("flow %s has %d versions", name, len(versions))
	}
	return definition, versions
}

// setActiveFlowVersion sets the running version directly: only flow.Activate
// sets it, and no runtime can run a flow yet. n nil deactivates.
func setActiveFlowVersion(f readFixture, definition string, n any) {
	f.t.Helper()
	f.sqlAs("UPDATE sc_catalog.flow_definitions SET active_version=$3 WHERE tenant_id=$1 AND id=$2", f.tenant, definition, n)
}

// flowRows runs a query that must succeed and returns its records.
func flowRows(f readFixture, q string) []map[string]any {
	f.t.Helper()
	code, body := f.query(q)
	m, _ := body.(map[string]any)
	list, ok := m["records"].([]any)
	if code != 200 || !ok {
		f.t.Fatalf("%s: %d %v", q, code, body)
	}
	out := []map[string]any{}
	for _, r := range list {
		out = append(out, r.(map[string]any))
	}
	return out
}

// TestFlowViewValues reads the active, latest and out-of-date values of a
// flow with two versions as its running version changes (G5, G8).
func TestFlowViewValues(t *testing.T) {
	f := newWriteFixture(t)
	def, v := deployFlowVersions(t, f.readFixture, "Flow_View_X", "One", "Two")
	definition := func() map[string]any {
		t.Helper()
		rows := flowRows(f.readFixture, "SELECT Id, DurableId, ApiName, Label, ActiveVersionId, LatestVersionId, IsActive, IsOutOfDate, ProcessType, VersionNumber, ApiVersion FROM FlowDefinitionView WHERE ApiName = 'Flow_View_X'")
		if len(rows) != 1 {
			t.Fatalf("definitions %v", rows)
		}
		return rows[0]
	}
	statuses := func() map[string]any {
		t.Helper()
		out := map[string]any{}
		for _, r := range flowRows(f.readFixture, "SELECT DurableId, Status, VersionNumber, Label FROM FlowVersionView WHERE FlowDefinitionViewId = '"+def+"' ORDER BY VersionNumber") {
			out[r["DurableId"].(string)] = r["Status"]
		}
		return out
	}
	d := definition()
	if d["Id"] != def || d["DurableId"] != def || d["ApiName"] != "Flow_View_X" || d["Label"] != "Two" || d["ProcessType"] != "AutoLaunchedFlow" || d["ApiVersion"] != "62.0" {
		t.Fatalf("definition %v", d)
	}
	if d["ActiveVersionId"] != nil || d["LatestVersionId"] != v[1] || d["VersionNumber"] != float64(2) || d["IsActive"] != false || d["IsOutOfDate"] != false {
		t.Fatalf("none active: %v", d)
	}
	if s := statuses(); len(s) != 2 || s[v[0]] != "Draft" || s[v[1]] != "Draft" {
		t.Fatalf("none active: statuses %v", s)
	}

	setActiveFlowVersion(f.readFixture, def, 1)
	if d = definition(); d["ActiveVersionId"] != v[0] || d["LatestVersionId"] != v[1] || d["IsActive"] != false || d["IsOutOfDate"] != true {
		t.Fatalf("version 1 active: %v", d)
	}
	if s := statuses(); s[v[0]] != "Active" || s[v[1]] != "Draft" {
		t.Fatalf("version 1 active: statuses %v", s)
	}

	setActiveFlowVersion(f.readFixture, def, 2)
	if d = definition(); d["ActiveVersionId"] != v[1] || d["IsActive"] != true || d["IsOutOfDate"] != false {
		t.Fatalf("version 2 active: %v", d)
	}
	if s := statuses(); s[v[0]] != "Draft" || s[v[1]] != "Active" {
		t.Fatalf("version 2 active: statuses %v", s)
	}

	// The reified filters find the versions by their own IDs, also inside a
	// semi-join, and COUNT() counts them.
	rows := flowRows(f.readFixture, "SELECT VersionNumber FROM FlowVersionView WHERE DurableId IN ('"+v[0]+"','"+v[1]+"') ORDER BY VersionNumber")
	if len(rows) != 2 || rows[0]["VersionNumber"] != float64(1) || rows[1]["VersionNumber"] != float64(2) {
		t.Fatalf("by DurableId: %v", rows)
	}
	rows = flowRows(f.readFixture, "SELECT ApiName FROM FlowDefinitionView WHERE Id IN (SELECT FlowDefinitionViewId FROM FlowVersionView WHERE DurableId = '"+v[0]+"')")
	if len(rows) != 1 || rows[0]["ApiName"] != "Flow_View_X" {
		t.Fatalf("semi-join: %v", rows)
	}
	code, body := f.query("SELECT COUNT() FROM FlowVersionView WHERE FlowDefinitionViewId = '" + def + "'")
	if code != 200 || body.(map[string]any)["totalSize"] != float64(2) {
		t.Fatal(code, body)
	}
	// Without the filter the query is refused.
	code, body = f.query("SELECT Id FROM FlowVersionView")
	wantFailure(t, "unfiltered FlowVersionView", code, body, 400, "MALFORMED_QUERY")
}

// flowViewUser is a Standard User with one more permission set, setName,
// that turns on the system permission field.
func flowViewUser(f writeFixture, name, setName, field string) readFixture {
	f.t.Helper()
	u := f.newUser(name, "Standard User")
	set := f.created("PermissionSet", `{"Name":"`+setName+`","Label":"`+setName+`","`+field+`":true}`)
	f.created("PermissionSetAssignment", `{"AssigneeId":"`+u.user+`","PermissionSetId":"`+set+`"}`)
	return u
}

// TestFlowViewsReaders: Modify All Data and View All Data read the views;
// Manage Users alone and a standard user get INVALID_TYPE, as for a hidden
// object (G4, D33-09).
func TestFlowViewsReaders(t *testing.T) {
	f := newWriteFixture(t)
	def, _ := deployFlowVersions(t, f.readFixture, "Flow_View_Readers", "One")
	viewAll := flowViewUser(f, "flow-view-all", "Flow_View_All", "PermissionsViewAllData")
	manageUsers := flowViewUser(f, "flow-manage-users", "Flow_Manage_Users", "PermissionsManageUsers")
	standard := f.newUser("flow-standard", "Standard User")
	queries := []string{
		"SELECT Id, ApiName FROM FlowDefinitionView",
		"SELECT Id, Status FROM FlowVersionView WHERE FlowDefinitionViewId = '" + def + "'",
	}
	for who, u := range map[string]readFixture{"Modify All Data": f.readFixture, "View All Data": viewAll} {
		for _, q := range queries {
			if rows := flowRows(u, q); len(rows) != 1 {
				t.Fatalf("%s %s: %v", who, q, rows)
			}
		}
		code, body := u.do("GET", "sobjects", "", false)
		if objects := describedObjects(body); code != 200 || !objects["FlowDefinitionView"] || !objects["FlowVersionView"] {
			t.Fatalf("%s global describe: %d", who, code)
		}
	}
	for who, u := range map[string]readFixture{"Manage Users": manageUsers, "Standard User": standard} {
		for _, q := range queries {
			code, body := u.query(q)
			wantFailure(t, who+" "+q, code, body, 400, "INVALID_TYPE")
		}
		code, body := u.do("GET", "sobjects", "", false)
		if objects := describedObjects(body); code != 200 || objects["FlowDefinitionView"] || objects["FlowVersionView"] {
			t.Fatalf("%s global describe lists a flow view", who)
		}
		code, body = u.do("GET", "sobjects/FlowDefinitionView/describe", "", false)
		wantFailure(t, who+" describe", code, body, 404, "NOT_FOUND")
	}
}

// TestFlowViewsTenantIsolation: another tenant's flows never show.
func TestFlowViewsTenantIsolation(t *testing.T) {
	one, two := newWriteFixture(t), newWriteFixture(t)
	if one.tenant == two.tenant {
		t.Fatal("one tenant")
	}
	mine, _ := deployFlowVersions(t, one.readFixture, "Flow_View_Mine", "Mine")
	theirs, versions := deployFlowVersions(t, two.readFixture, "Flow_View_Theirs", "A", "B")
	setActiveFlowVersion(two.readFixture, theirs, 1)
	rows := flowRows(one.readFixture, "SELECT Id, ApiName FROM FlowDefinitionView")
	if len(rows) != 1 || rows[0]["Id"] != mine {
		t.Fatalf("tenant one sees %v", rows)
	}
	for _, q := range []string{
		"SELECT Id FROM FlowDefinitionView WHERE Id = '" + theirs + "'",
		"SELECT Id FROM FlowDefinitionView WHERE ApiName = 'Flow_View_Theirs'",
		"SELECT Id FROM FlowVersionView WHERE FlowDefinitionViewId = '" + theirs + "'",
		"SELECT Id FROM FlowVersionView WHERE DurableId IN ('" + versions[0] + "','" + versions[1] + "')",
	} {
		if rows = flowRows(one.readFixture, q); len(rows) != 0 {
			t.Fatalf("tenant one: %s: %v", q, rows)
		}
	}
	if rows = flowRows(two.readFixture, "SELECT Id FROM FlowVersionView WHERE FlowDefinitionViewId = '"+theirs+"'"); len(rows) != 2 {
		t.Fatalf("tenant two: %v", rows)
	}
}
