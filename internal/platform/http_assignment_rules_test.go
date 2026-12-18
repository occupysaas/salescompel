package platform

import (
	"bytes"
	"context"
	"encoding/json"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/assignment"
	"salescompel/internal/layout"
	"salescompel/internal/metadata"
	"salescompel/internal/recordid"
)

// candidate/assignmentRules, Setup's Lead assignment rules (Plan 76, Task 8).

const assignmentRulesPath = "candidate/assignmentRules"

// newAssignRulesHTTP is a tenant with Standard Users A and B, who read
// Leads, and three Lead rules: R1, active, [catch-all -> A]; R2, inactive,
// [LeadSource equals Web -> B]; R3, inactive, [a queue], which can't run.
func newAssignRulesHTTP(t *testing.T) assignHTTP {
	t.Helper()
	w := newWriteFixture(t)
	f := assignHTTP{writeFixture: w}
	f.ua = w.newUser("rules-a", "Standard User")
	f.ub = w.newUser("rules-b", "Standard User")
	queue := assignment.Entry{AssignedTo: "Synthetic_Queue", AssignedToType: "Queue"}
	f.rules = installLeadRules(w.readFixture, "R1",
		leadRule("R1", leadEntry(f.ua.user)),
		leadRule("R2", leadEntry(f.ub.user, assignment.Criterion{Field: "Lead.LeadSource", Operation: "equals", Value: "Web"})),
		leadRule("R3", queue))
	return f
}

func assignmentRequest(t *testing.T, f readFixture, method, path string, status int) any {
	t.Helper()
	code, out := f.do(method, assignmentRulesPath+path, "", false)
	if code != status {
		t.Fatalf("%s %s: got %d %v, want %d", method, path, code, out, status)
	}
	return out
}

// ruleStates lists the Lead rules as name:active, from the list endpoint.
func (f assignHTTP) ruleStates() string {
	f.t.Helper()
	out := ""
	for _, x := range assignmentRequest(f.t, f.readFixture, "GET", "", 200).([]any) {
		m := x.(map[string]any)
		if out != "" {
			out += " "
		}
		out += m["name"].(string) + ":" + map[bool]string{true: "true", false: "false"}[m["active"].(bool)]
	}
	return out
}

// soqlActive reads AssignmentRule.Active of rule name through SOQL.
func (f assignHTTP) soqlActive(name string) any {
	f.t.Helper()
	rows := assignmentRows(f.readFixture, "SELECT Active FROM AssignmentRule WHERE Name = '"+name+"'")
	if len(rows) != 1 {
		f.t.Fatalf("AssignmentRule %s: %v", name, rows)
	}
	return rows[0]["Active"]
}

// setRuleActive turns a rule on or off as the worker would, outside HTTP.
func setRuleActive(f readFixture, id string, on bool) {
	f.t.Helper()
	ctx := context.Background()
	if e := metadata.OwnerTx(ctx, f.s.pool, f.tenant, func(tx pgx.Tx) error { return assignment.SetActive(ctx, tx, id, on) }); e != nil {
		f.t.Fatal(e)
	}
}

func TestCandidateAssignmentRulesList(t *testing.T) {
	f := newAssignRulesHTTP(t)
	list := assignmentRequest(t, f.readFixture, "GET", "", 200).([]any)
	if len(list) != 3 {
		t.Fatal(list)
	}
	for i, name := range []string{"R1", "R2", "R3"} {
		m := list[i].(map[string]any)
		want := map[string]any{"id": f.rules[name], "object": "Lead", "name": name, "active": name == "R1", "declaredActive": false, "entries": float64(1)}
		if !reflect.DeepEqual(m, want) {
			t.Fatalf("%s: %v, want %v", name, m, want)
		}
	}
}

func TestCandidateAssignmentRuleDetail(t *testing.T) {
	f := newAssignRulesHTTP(t)
	d := assignmentRequest(t, f.readFixture, "GET", "/"+f.rules["R2"], 200).(map[string]any)
	if d["id"] != f.rules["R2"] || d["object"] != "Lead" || d["name"] != "R2" || d["active"] != false || d["declaredActive"] != false {
		t.Fatal(d)
	}
	entries := d["entries"].([]any)
	if len(entries) != 1 {
		t.Fatal(entries)
	}
	name := f.one("SELECT Name FROM User WHERE Id = '"+f.ub.user+"'", "Name")
	if name == "" {
		t.Fatal("user B has no Name")
	}
	criteria := []any{map[string]any{"field": "Lead.LeadSource", "operation": "equals", "value": "Web", "valueField": ""}}
	want := map[string]any{"order": float64(1), "assignedTo": f.ub.user, "assignedToName": name, "assignedToType": "User", "criteria": criteria, "booleanFilter": "", "formula": "", "template": ""}
	if e := entries[0].(map[string]any); !reflect.DeepEqual(e, want) {
		t.Fatalf("entry: %v, want %v", e, want)
	}
	report := d["report"].(map[string]any)
	if !reflect.DeepEqual(report, map[string]any{"runs": true, "reasons": []any{}, "warnings": []any{}}) {
		t.Fatalf("report: %v", report)
	}
	// A queue entry has no assignee name, and the check says why it can't run.
	d = assignmentRequest(t, f.readFixture, "GET", "/"+f.rules["R3"], 200).(map[string]any)
	e := d["entries"].([]any)[0].(map[string]any)
	reasons := d["report"].(map[string]any)["reasons"].([]any)
	if e["assignedToName"] != "" || e["assignedToType"] != "Queue" || !reflect.DeepEqual(e["criteria"], []any{}) || len(reasons) != 1 ||
		reasons[0].(map[string]any)["code"] != "queue-unsupported" || d["report"].(map[string]any)["runs"] != false {
		t.Fatal(d)
	}
}

func TestCandidateAssignmentRuleActivateRefused(t *testing.T) {
	f := newAssignRulesHTTP(t)
	startRuleWorker(t, f.s, f.tenant)
	out := assignmentRequest(t, f.readFixture, "POST", "/"+f.rules["R3"]+"/activate", 409).(map[string]any)
	report, _ := out["report"].(map[string]any)
	reasons, _ := report["reasons"].([]any)
	if out["errorCode"] != "ASSIGNMENT_RULE_NOT_SUPPORTED" || out["message"] != "This assignment rule can't be activated" ||
		report["runs"] != false || len(reasons) != 1 {
		t.Fatal(out)
	}
	if r := reasons[0].(map[string]any); r["code"] != "queue-unsupported" || r["entry"] != float64(1) || r["rule"] != "R3" {
		t.Fatalf("reason: %v", r)
	}
	if got := f.ruleStates(); got != "R1:true R2:false R3:false" {
		t.Fatalf("a refused activation changed the rules: %s", got)
	}
	if f.soqlActive("R3") != false || f.soqlActive("R1") != true {
		t.Fatal("SOQL disagrees")
	}
}

func TestCandidateAssignmentRuleActivateSwitches(t *testing.T) {
	f := newAssignRulesHTTP(t)
	startRuleWorker(t, f.s, f.tenant)
	out := assignmentRequest(t, f.readFixture, "POST", "/"+f.rules["R2"]+"/activate", 200).(map[string]any)
	if out["id"] != f.rules["R2"] || out["active"] != true || len(out["entries"].([]any)) != 1 || out["report"].(map[string]any)["runs"] != true {
		t.Fatal(out)
	}
	if got := f.ruleStates(); got != "R1:false R2:true R3:false" {
		t.Fatalf("rules: %s", got)
	}
	if f.soqlActive("R1") != false || f.soqlActive("R2") != true {
		t.Fatal("SOQL disagrees")
	}
	// R2 now runs for a REST create without the header: Web goes to B.
	f.postLead("Rules Switch Web", "Web", nil)
	f.wantLeadOwner("after activating R2", "Rules Switch Web", f.ub.user)
}

func TestCandidateAssignmentRuleDeactivate(t *testing.T) {
	f := newAssignRulesHTTP(t)
	startRuleWorker(t, f.s, f.tenant)
	f.postLead("Rules Before Off", "Other", nil)
	f.wantLeadOwner("R1 active", "Rules Before Off", f.ua.user)
	out := assignmentRequest(t, f.readFixture, "POST", "/"+f.rules["R1"]+"/deactivate", 200).(map[string]any)
	if out["id"] != f.rules["R1"] || out["active"] != false {
		t.Fatal(out)
	}
	if got := f.ruleStates(); got != "R1:false R2:false R3:false" || f.soqlActive("R1") != false {
		t.Fatalf("rules: %s", got)
	}
	f.postLead("Rules After Off", "Other", nil)
	f.wantLeadOwner("no rule active", "Rules After Off", f.user)
	// Deactivating an inactive rule changes nothing and succeeds.
	if out = assignmentRequest(t, f.readFixture, "POST", "/"+f.rules["R1"]+"/deactivate", 200).(map[string]any); out["active"] != false {
		t.Fatal(out)
	}
}

func TestCandidateAssignmentRulesNeedModifyAll(t *testing.T) {
	f := newAssignRulesHTTP(t)
	startRuleWorker(t, f.s, f.tenant)
	viewAll := flowViewUser(f.writeFixture, "rules-view-all", "Rules_View_All", "PermissionsViewAllData")
	for _, x := range [][2]string{{"GET", ""}, {"GET", "/" + f.rules["R1"]}, {"POST", "/" + f.rules["R2"] + "/activate"},
		{"POST", "/" + f.rules["R1"] + "/deactivate"}, {"GET", "/x/y/z"}, {"GET", "/" + f.rules["R1"] + "/activate"}} {
		code, out := viewAll.do(x[0], assignmentRulesPath+x[1], "", false)
		wantFailure(t, x[0]+" "+x[1], code, out, 403, "INSUFFICIENT_ACCESS")
		if got := failureMessage(out); got != "Modify All Data is required" {
			t.Fatalf("%s %s: message %q", x[0], x[1], got)
		}
	}
	if got := f.ruleStates(); got != "R1:true R2:false R3:false" {
		t.Fatalf("refused writes changed the rules: %s", got)
	}
	// The checkbox needs only Lead create or edit: a Standard User sees it,
	// unchecked, under the active R1 and a layout without the flags.
	if out := assignmentRequest(t, viewAll, "GET", "/checkbox", 200); !reflect.DeepEqual(out, map[string]any{"show": true, "default": false}) {
		t.Fatalf("checkbox: %v", out)
	}
}

// TestCandidateAssignmentRulesOtherTenant: another tenant's rule ID is a 404
// on every route, its rule never shows in the list, and it stays as it was.
func TestCandidateAssignmentRulesOtherTenant(t *testing.T) {
	f := newAssignRulesHTTP(t)
	startRuleWorker(t, f.s, f.tenant)
	other := newWriteFixture(t)
	if other.tenant == f.tenant {
		t.Fatal("one tenant")
	}
	theirs := installLeadRules(other.readFixture, "T2", leadRule("T2", leadEntry(other.user)))["T2"]
	for _, x := range [][2]string{{"GET", "/" + theirs}, {"POST", "/" + theirs + "/activate"}, {"POST", "/" + theirs + "/deactivate"}} {
		code, out := f.do(x[0], assignmentRulesPath+x[1], "", false)
		wantFailure(t, x[0]+" "+x[1], code, out, 404, "NOT_FOUND")
		if got := failureMessage(out); got != "Assignment rule not found" {
			t.Fatalf("%s %s: message %q", x[0], x[1], got)
		}
	}
	if got := f.ruleStates(); got != "R1:true R2:false R3:false" {
		t.Fatalf("own rules: %s", got)
	}
	list := assignmentRequest(t, other.readFixture, "GET", "", 200).([]any)
	if len(list) != 1 || list[0].(map[string]any)["name"] != "T2" || list[0].(map[string]any)["active"] != true {
		t.Fatalf("other tenant's rules: %v", list)
	}
}

func TestCandidateAssignmentRuleUnknown(t *testing.T) {
	f := newAssignRulesHTTP(t)
	unknown, e := recordid.New("01Q")
	if e != nil {
		t.Fatal(e)
	}
	for _, x := range [][3]string{
		{"GET", "/" + unknown, "Assignment rule not found"},
		{"POST", "/" + unknown + "/activate", "Assignment rule not found"},
		{"POST", "/" + unknown + "/deactivate", "Assignment rule not found"},
		{"GET", "/x/y/z", "The requested resource does not exist"},
		{"GET", "/" + f.rules["R1"] + "/other", "The requested resource does not exist"},
	} {
		code, out := f.do(x[0], assignmentRulesPath+x[1], "", false)
		wantFailure(t, x[0]+" "+x[1], code, out, 404, "NOT_FOUND")
		if got := failureMessage(out); got != x[2] {
			t.Fatalf("%s %s: message %q, want %q", x[0], x[1], got, x[2])
		}
	}
	for _, x := range [][2]string{{"GET", "/" + f.rules["R1"] + "/activate"}, {"POST", ""}, {"POST", "/checkbox"}} {
		code, out := f.do(x[0], assignmentRulesPath+x[1], "", false)
		wantFailure(t, x[0]+" "+x[1], code, out, 405, "METHOD_NOT_ALLOWED")
	}
	if got := f.ruleStates(); got != "R1:true R2:false R3:false" {
		t.Fatalf("rules: %s", got)
	}
}

func TestCandidateAssignmentCheckbox(t *testing.T) {
	f := newAssignRulesHTTP(t)
	ctx := context.Background()
	check := func(what string, u readFixture, show, def bool) {
		t.Helper()
		out := assignmentRequest(t, u, "GET", "/checkbox", 200)
		if want := map[string]any{"show": show, "default": def}; !reflect.DeepEqual(out, want) {
			t.Fatalf("%s: %v, want %v", what, out, want)
		}
	}
	setLeadLayout := func(box *layout.AssignmentCheckbox) {
		t.Helper()
		b := layout.Body{Version: 1, Detail: []layout.Section{{Heading: "Lead Information", UseHeading: true, Columns: 1, Rows: [][]string{{"LastName"}, {"Company"}}}},
			Edit: []layout.Section{}, Related: []layout.RelatedList{}, AssignmentCheckbox: box}
		raw, e := json.Marshal(b)
		if e != nil {
			t.Fatal(e)
		}
		if _, e = f.s.SetLayout(ctx, f.tenant, "Lead", "Lead Layout", raw); e != nil {
			t.Fatal(e)
		}
	}
	setRuleActive(f.readFixture, f.rules["R1"], false)
	check("no active rule", f.readFixture, false, false)
	setRuleActive(f.readFixture, f.rules["R1"], true)
	check("active rule, layout without flags", f.readFixture, true, false)
	setLeadLayout(&layout.AssignmentCheckbox{Show: false, Default: true})
	check("layout hides the box, default on", f.readFixture, false, true)
	setLeadLayout(&layout.AssignmentCheckbox{Show: false, Default: false})
	check("layout hides the box, default off", f.readFixture, false, false)
	setLeadLayout(&layout.AssignmentCheckbox{Show: true, Default: true})
	check("layout shows it checked", f.readFixture, true, true)
	check("Standard User", f.ua, true, true)
	check("no Lead create or edit", f.newUser("rules-read-only", "Read Only"), false, false)
	setLeadLayout(nil)
	check("layout flags removed", f.readFixture, true, false)
}

// TestOpenAPIDescribesAssignmentRules sends every candidate/assignmentRules
// route through the candidate OpenAPI traffic validator.
func TestOpenAPIDescribesAssignmentRules(t *testing.T) {
	nodeDir, e := filepath.Abs("../../compat/clients/node")
	if e != nil {
		t.Fatal(e)
	}
	f := newAssignRulesHTTP(t)
	startRuleWorker(t, f.s, f.tenant)
	other := flowViewUser(f.writeFixture, "rules-openapi-view-all", "Rules_OpenAPI_View_All", "PermissionsViewAllData")
	unknown, e := recordid.New("01Q")
	if e != nil {
		t.Fatal(e)
	}
	var exchanges []map[string]any
	exchange := func(fx readFixture, verb, path string, status int) {
		t.Helper()
		w := bodyValidationRequest(t, fx.h, verb, apiBase+assignmentRulesPath+path, "", fx.token)
		if w.Code != status {
			t.Fatalf("%s %s: %d %s", verb, path, w.Code, w.Body.String())
		}
		exchanges = append(exchanges, map[string]any{"method": verb, "path": apiBase + assignmentRulesPath + path, "request": map[string]any{"contentType": nil}, "response": map[string]any{"status": w.Code, "contentType": w.Header().Get("Content-Type"), "body": w.Body.String()}})
	}
	a := f.readFixture
	exchange(a, "GET", "", 200)
	exchange(a, "GET", "/"+f.rules["R2"], 200)
	exchange(a, "GET", "/"+f.rules["R3"], 200)
	exchange(a, "GET", "/"+unknown, 404)
	exchange(a, "GET", "/checkbox", 200)
	exchange(a, "POST", "/"+f.rules["R3"]+"/activate", 409)
	exchange(a, "POST", "/"+f.rules["R2"]+"/activate", 200)
	exchange(a, "POST", "/"+f.rules["R2"]+"/deactivate", 200)
	exchange(other, "GET", "", 403)
	b, e := json.Marshal(exchanges)
	if e != nil {
		t.Fatal(e)
	}
	script := `import {readFileSync} from 'node:fs';
import {loadCandidateOpenAPI} from './src/candidate-openapi-contract.ts';
import {createCandidateTrafficValidator} from './src/candidate-openapi-traffic.ts';
const validator=await createCandidateTrafficValidator(await loadCandidateOpenAPI());
let n=0;
for (const exchange of JSON.parse(readFileSync(0,'utf8'))) {
 exchange.response.body=new TextEncoder().encode(exchange.response.body);
 const result=validator.validate(exchange);
 if (result.requestIssues.length || result.responseIssues.length) throw new Error(JSON.stringify({method:exchange.method,path:exchange.path,...result,body:new TextDecoder().decode(exchange.response.body)}));
 n++;
}
console.log(n+' assignment rule exchanges validated');`
	cmd := exec.Command("node", "--import", "tsx", "--input-type=module", "-e", script)
	cmd.Dir = nodeDir
	cmd.Stdin = bytes.NewReader(b)
	out, e := cmd.CombinedOutput()
	if e != nil {
		t.Fatalf("traffic validation (needs npm ci in compat/clients/node): %v\n%s", e, out)
	}
	t.Log(string(out))
}
