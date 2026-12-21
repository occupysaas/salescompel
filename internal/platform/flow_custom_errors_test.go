package platform

import (
	"reflect"
	"strings"
	"testing"

	"salescompel/internal/validation"
)

// gateFilter lets the before-save gate run only for names that start with
// "Blocked".
const gateFilter = "<filters><field>Name</field><operator>StartsWith</operator><value><stringValue>Blocked</stringValue></value></filters>"

// gateError is a Custom Error with a window message and a field message on
// Amount whose text holds characters that are escaped on the wire.
const gateError = "<customErrors><name>Stop</name>" +
	"<customErrorMessages><errorMessage>Deal {!$Record.Name} is blocked</errorMessage><isFieldError>false</isFieldError></customErrorMessages>" +
	"<customErrorMessages><errorMessage>Amount needs &lt;review&gt; &amp; approval</errorMessage><fieldSelection>Amount</fieldSelection><isFieldError>true</isFieldError></customErrorMessages>" +
	"</customErrors>"

// afterGate is an after-save flow: a related Task, then a decision that
// raises a window-only Custom Error for names that start with "Blocked".
const afterGate = "<decisions><name>Check</name><rules><name>IsBlocked</name><conditions><leftValueReference>$Record.Name</leftValueReference><operator>StartsWith</operator><rightValue><stringValue>Blocked</stringValue></rightValue></conditions><connector><targetReference>Stop</targetReference></connector></rules></decisions>" +
	"<customErrors><name>Stop</name><customErrorMessages><errorMessage>Deal {!$Record.Name} is blocked</errorMessage><isFieldError>false</isFieldError></customErrorMessages></customErrors>"

const allOrNoneMessage = "Record rolled back because not all records were valid and the request was using AllOrNone header"

// wantGate is the decoded REST error body of gateError for a record name.
func wantGate(name string) []any {
	return []any{
		map[string]any{"message": "Deal " + name + " is blocked", "errorCode": "FIELD_CUSTOM_VALIDATION_EXCEPTION", "fields": []any{}},
		map[string]any{"message": "Amount needs &lt;review&gt; &amp; approval", "errorCode": "FIELD_CUSTOM_VALIDATION_EXCEPTION", "fields": []any{"Amount"}},
	}
}

// itemErrors restates REST errors in the Collections form (statusCode).
func itemErrors(rest []any) []any {
	var out []any
	for _, e := range rest {
		m := e.(map[string]any)
		out = append(out, map[string]any{"statusCode": m["errorCode"], "message": m["message"], "fields": m["fields"]})
	}
	return out
}

func rolledBackRow() map[string]any {
	return map[string]any{"success": false, "errors": []any{map[string]any{"statusCode": "ALL_OR_NONE_OPERATION_ROLLED_BACK", "message": allOrNoneMessage, "fields": []any{}}}}
}

func installGate(t *testing.T, f readFixture) {
	t.Helper()
	installSaveFlow(t, f, "Opportunity", gateFilter, "Stop", gateError)
}

// allOrNoneRows posts a Collections create with allOrNone true.
func allOrNoneRows(t *testing.T, f readFixture, rows []map[string]any) []any {
	t.Helper()
	code, out := f.do("POST", "composite/sobjects", probeJSON(t, map[string]any{"allOrNone": true, "records": rows}), false)
	results, ok := out.([]any)
	if code != 200 || !ok || len(results) != len(rows) {
		t.Fatalf("all-or-none collection: %d %v", code, out)
	}
	return results
}

func noInterviewFailures(t *testing.T, f readFixture) {
	t.Helper()
	var n int
	if err := f.s.pool.QueryRow(t.Context(), "SELECT count(*) FROM sc_flow.interview_failures WHERE tenant_id=$1", f.tenant).Scan(&n); err != nil || n != 0 {
		t.Fatalf("interview failures = %d, %v", n, err)
	}
}

func oppRows(f readFixture, names ...string) []map[string]any {
	var rows []map[string]any
	for _, name := range names {
		rows = append(rows, f.oppRow(name))
	}
	return rows
}

func noOpportunities(t *testing.T, f readFixture, names ...string) {
	t.Helper()
	q := "SELECT Id FROM Opportunity WHERE Name IN ('" + strings.Join(names, "','") + "')"
	if got := f.rows(q); len(got) != 0 {
		t.Fatalf("%s: %v", q, got)
	}
}

func TestCustomErrorRest(t *testing.T) {
	f := newReadFixture(t)
	installGate(t, f)
	for _, c := range []struct {
		name string
		ui   bool
	}{{"Blocked one", false}, {"Blocked app", true}} {
		code, out := f.do("POST", "sobjects/Opportunity", f.oppBody(c.name), c.ui)
		if code != 400 || !reflect.DeepEqual(out, wantGate(c.name)) {
			t.Fatalf("create %q (ui %v): %d %v", c.name, c.ui, code, out)
		}
	}
	if got := f.rows("SELECT Id FROM Opportunity WHERE Name LIKE 'Blocked%'"); len(got) != 0 {
		t.Fatal(got)
	}
	id := f.created("Opportunity", f.oppBody("P86 open"))
	code, out := f.do("PATCH", "sobjects/Opportunity/"+id, `{"Name":"Blocked two"}`, false)
	if code != 400 || !reflect.DeepEqual(out, wantGate("Blocked two")) {
		t.Fatalf("update: %d %v", code, out)
	}
	if got := f.one("SELECT Name FROM Opportunity WHERE Id = '"+id+"'", "Name"); got != "P86 open" {
		t.Fatalf("stored name = %q", got)
	}
	noInterviewFailures(t, f)
}

// TestCustomErrorBeforeValidation: a before-save Custom Error ends the save
// before the validation rules, so a failing rule adds no error (D86-06).
func TestCustomErrorBeforeValidation(t *testing.T) {
	f := newReadFixture(t)
	rule := validation.Rule{Name: "Always", Formula: "true", Message: "Rule stops", Active: true}
	ruleObservation{Object: "Opportunity", Rules: []validation.Rule{rule}}.install(t, f)
	installGate(t, f)
	code, out := f.do("POST", "sobjects/Opportunity", f.oppBody("Blocked one"), false)
	if code != 400 || !reflect.DeepEqual(out, wantGate("Blocked one")) {
		t.Fatalf("blocked: %d %v", code, out)
	}
	// The rule itself works: a record the flow lets through fails on it.
	code, out = f.do("POST", "sobjects/Opportunity", f.oppBody("P86 open"), false)
	want := []any{map[string]any{"message": "Rule stops", "errorCode": "FIELD_CUSTOM_VALIDATION_EXCEPTION", "fields": []any{}}}
	if code != 400 || !reflect.DeepEqual(out, want) {
		t.Fatalf("open: %d %v", code, out)
	}
}

func TestCustomErrorCollections(t *testing.T) {
	f := newReadFixture(t)
	installGate(t, f)
	rows := oppRows(f, "P86 a", "Blocked b", "P86 c")
	for i, item := range collectionRows(t, f, "POST", rows) {
		row := item.(map[string]any)
		if i == 1 {
			want := map[string]any{"success": false, "errors": itemErrors(wantGate("Blocked b"))}
			if !reflect.DeepEqual(row, want) {
				t.Fatal(row)
			}
			continue
		}
		if row["success"] != true {
			t.Fatal(i, row)
		}
	}
	if got := f.rows("SELECT Id FROM Opportunity WHERE Name IN ('P86 a','P86 c')"); len(got) != 2 {
		t.Fatal(got)
	}
	results := allOrNoneRows(t, f, oppRows(f, "P86 d", "Blocked e", "P86 f"))
	for i, item := range results {
		want := rolledBackRow()
		if i == 1 {
			want = map[string]any{"success": false, "errors": itemErrors(wantGate("Blocked e"))}
		}
		if !reflect.DeepEqual(item, want) {
			t.Fatal(i, item)
		}
	}
	noOpportunities(t, f, "P86 d", "Blocked e", "P86 f")
}

func TestCustomErrorAfterSaveCollections(t *testing.T) {
	f := newReadFixture(t)
	installAfterSaveFlow(t, f, "Opportunity", relatedTask("Check")+afterGate)
	rows := oppRows(f, "P86 a", "Blocked b", "P86 c")
	for i, item := range collectionRows(t, f, "POST", rows) {
		row := item.(map[string]any)
		if i == 1 {
			want := []any{map[string]any{"statusCode": "FIELD_CUSTOM_VALIDATION_EXCEPTION", "message": "Deal Blocked b is blocked", "fields": []any{}}}
			if row["success"] != false || !reflect.DeepEqual(row["errors"], want) {
				t.Fatal(row)
			}
			continue
		}
		if row["success"] != true {
			t.Fatal(i, row)
		}
		wantRelatedTasks(t, f, row["id"].(string), rows[i]["Name"].(string))
	}
	if n := len(f.rows("SELECT Id FROM Task")); n != 2 {
		t.Fatalf("tasks = %d", n)
	}
	noOpportunities(t, f, "Blocked b")
	noInterviewFailures(t, f)
}

// TestCustomErrorAfterSaveAllOrNone pins today's outcome (G86-12): an
// after-save Custom Error fails its row after the row was written, and later
// rows run in the request's shared savepoint. The response does not show it,
// because the whole request rolls back: the other rows report
// ALL_OR_NONE_OPERATION_ROLLED_BACK without an id, and nothing remains.
func TestCustomErrorAfterSaveAllOrNone(t *testing.T) {
	f := newReadFixture(t)
	installAfterSaveFlow(t, f, "Opportunity", relatedTask("Check")+afterGate)
	results := allOrNoneRows(t, f, oppRows(f, "P86 a", "Blocked b", "P86 c"))
	for i, item := range results {
		want := rolledBackRow()
		if i == 1 {
			want = map[string]any{"success": false, "errors": []any{map[string]any{"statusCode": "FIELD_CUSTOM_VALIDATION_EXCEPTION", "message": "Deal Blocked b is blocked", "fields": []any{}}}}
		}
		if !reflect.DeepEqual(item, want) {
			t.Fatal(i, item)
		}
	}
	noOpportunities(t, f, "P86 a", "Blocked b", "P86 c")
	if n := len(f.rows("SELECT Id FROM Task")); n != 0 {
		t.Fatalf("tasks = %d", n)
	}
}

func TestCustomErrorCollectionsUpdate(t *testing.T) {
	f := newReadFixture(t)
	installGate(t, f)
	x := f.created("Opportunity", f.oppBody("P86 x"))
	y := f.created("Opportunity", f.oppBody("P86 y"))
	rows := []map[string]any{
		{"attributes": map[string]string{"type": "Opportunity"}, "Id": x, "Name": "P86 x2"},
		{"attributes": map[string]string{"type": "Opportunity"}, "Id": y, "Name": "Blocked y"},
	}
	results := collectionRows(t, f, "PATCH", rows)
	if row := results[0].(map[string]any); row["success"] != true {
		t.Fatal(row)
	}
	want := map[string]any{"id": y, "success": false, "errors": itemErrors(wantGate("Blocked y"))}
	if !reflect.DeepEqual(results[1], want) {
		t.Fatal(results[1])
	}
	if got := f.one("SELECT Name FROM Opportunity WHERE Id = '"+y+"'", "Name"); got != "P86 y" {
		t.Fatalf("stored name = %q", got)
	}
}

func TestCustomErrorComposite(t *testing.T) {
	f := newReadFixture(t)
	installGate(t, f)
	first := `{"referenceId":"first","method":"POST","url":"/services/data/v65.0/sobjects/Opportunity","body":` + f.oppBody("P86 first") + `}`
	second := `{"referenceId":"second","method":"POST","url":"/services/data/v65.0/sobjects/Opportunity","body":` + f.oppBody("Blocked second") + `}`
	code, out := f.do("POST", "composite", `{"allOrNone":true,"compositeRequest":[`+first+","+second+"]}", false)
	if code != 200 {
		t.Fatal(code, out)
	}
	responses := out.(map[string]any)["compositeResponse"].([]any)
	if len(responses) != 2 {
		t.Fatal(responses)
	}
	row := responses[1].(map[string]any)
	if row["httpStatusCode"] != float64(400) || !reflect.DeepEqual(row["body"], wantGate("Blocked second")) {
		t.Fatal(row)
	}
	noOpportunities(t, f, "P86 first")
}

func TestCustomErrorBulk(t *testing.T) {
	f := newReadFixture(t)
	installGate(t, f)
	csv := "Name,StageName,CloseDate\nP86 a,Prospecting,2027-01-01\nBlocked b,Prospecting,2027-01-01\nP86 c,Prospecting,2027-01-01\n"
	id := f.closedIngest(`{"object":"Opportunity","operation":"insert"}`, csv)
	f.runBulkJob(id)
	job := f.bulkMap(f.bulkJSON("GET", "jobs/ingest/"+id, ""), 200)
	failed := f.bulkJSON("GET", "jobs/ingest/"+id+"/failedResults", "").Body.String()
	if job["state"] != "JobComplete" || job["numberRecordsProcessed"] != float64(3) || job["numberRecordsFailed"] != float64(1) {
		t.Fatalf("job: %v\nfailed: %s", job, failed)
	}
	const want = "FIELD_CUSTOM_VALIDATION_EXCEPTION:Deal Blocked b is blocked:--FIELD_CUSTOM_VALIDATION_EXCEPTION:Amount needs &lt;review&gt; &amp; approval:Amount --"
	if !strings.Contains(failed, want) {
		t.Fatalf("failedResults %q, want it to contain %q", failed, want)
	}
	if got := f.rows("SELECT Id FROM Opportunity WHERE Name IN ('P86 a','P86 c')"); len(got) != 2 {
		t.Fatal(got)
	}
}

// TestCustomErrorCompositeSecondSave pins G86-15: flows skip a record's second
// save in one request (D69-03a), so a Custom Error does not guard it.
func TestCustomErrorCompositeSecondSave(t *testing.T) {
	f := newReadFixture(t)
	installGate(t, f)
	first := `{"referenceId":"first","method":"POST","url":"/services/data/v65.0/sobjects/Opportunity","body":` + f.oppBody("P86 twice") + `}`
	second := `{"referenceId":"second","method":"PATCH","url":"/services/data/v65.0/sobjects/Opportunity/@{first.id}","body":{"Name":"Blocked twice"}}`
	code, out := f.do("POST", "composite", `{"allOrNone":true,"compositeRequest":[`+first+","+second+"]}", false)
	if code != 200 {
		t.Fatal(code, out)
	}
	responses := out.(map[string]any)["compositeResponse"].([]any)
	if len(responses) != 2 || responses[1].(map[string]any)["httpStatusCode"] != float64(204) {
		t.Fatal(responses)
	}
	got := f.rows("SELECT Id FROM Opportunity WHERE Name = 'Blocked twice'")
	if len(got) != 1 {
		t.Fatal(got)
	}
	// In a request of its own the same change is refused.
	id := responses[0].(map[string]any)["body"].(map[string]any)["id"].(string)
	code, out = f.do("PATCH", "sobjects/Opportunity/"+id, `{"Name":"Blocked again"}`, false)
	if code != 400 || !reflect.DeepEqual(out, wantGate("Blocked again")) {
		t.Fatal(code, out)
	}
}
