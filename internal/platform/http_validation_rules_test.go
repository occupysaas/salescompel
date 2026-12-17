package platform

import (
	"context"
	"net/http"
	"net/http/httptest"
	"salescompel/internal/policy"
	"strings"
	"testing"
	"time"
)

const rulesPath = "candidate/validationRules"
const ruleBody = `{"object":"Account","name":"Verify","formula":"TRUE","active":false,"errorMessage":"raw <message>"}`

func ruleRequest(t *testing.T, f readFixture, method, path, body string, status int) any {
	t.Helper()
	code, out := f.do(method, rulesPath+path, body, false)
	if code != status {
		t.Fatalf("%s %s: got %d %v, want %d", method, path, code, out, status)
	}
	return out
}

func ruleIDs(records []any) map[string]string {
	ids := map[string]string{}
	for _, r := range records {
		m := r.(map[string]any)
		ids[m["id"].(string)] = m["name"].(string)
	}
	return ids
}

func failureMessage(out any) string {
	list, _ := out.([]any)
	if len(list) == 0 {
		return ""
	}
	m, _ := list[0].(map[string]any)["message"].(string)
	return m
}

func TestRulesAPIRequiresModifyAllData(t *testing.T) {
	f := newWriteFixture(t)
	startRuleWorker(t, f.s, f.tenant)
	ruleRequest(t, f.readFixture, "POST", "", ruleBody, 201)
	other := f.newUser("other", "Standard User")
	expr := `{"object":"Account","formula":"TRUE"}`
	for _, x := range [][3]string{{"GET", "", ""}, {"GET", "?object=Account", ""}, {"POST", "", strings.Replace(ruleBody, "Verify", "Mine", 1)}, {"GET", "/Account.Verify", ""}, {"PATCH", "/Account.Verify", `{"active":true}`}, {"DELETE", "/Account.Verify", ""}, {"POST", "/test", expr}, {"POST", "/check", expr}} {
		code, out := other.do(x[0], rulesPath+x[1], x[2], false)
		wantFailure(t, x[0]+" "+x[1], code, out, 403, "INSUFFICIENT_ACCESS")
	}
	// The refused writes changed nothing.
	if out := ruleRequest(t, f.readFixture, "GET", "/Account.Verify", "", 200).(map[string]any); out["active"] != false {
		t.Fatal(out)
	}
	ruleRequest(t, f.readFixture, "GET", "/Account.Mine", "", 404)
}

func TestRulesAPICRUD(t *testing.T) {
	f := newReadFixture(t)
	startRuleWorker(t, f.s, f.tenant)
	created := ruleRequest(t, f, "POST", "", ruleBody, 201).(map[string]any)
	if created["fullName"] != "Account.Verify" || created["accepted"] != true || created["problem"] != "" || created["modifiedBy"] != f.user || created["modifiedAt"] == "" {
		t.Fatal(created)
	}
	if out := ruleRequest(t, f, "POST", "", ruleBody, 400); !strings.Contains(failureMessage(out), "already exists") {
		t.Fatal(out)
	}
	ruleRequest(t, f, "PATCH", "/Account.Nope", `{"active":true}`, 404)
	// PATCH keeps the fields it doesn't name.
	patched := ruleRequest(t, f, "PATCH", "/Account.Verify", `{"active":true,"description":"d"}`, 200).(map[string]any)
	if patched["active"] != true || patched["description"] != "d" || patched["formula"] != "TRUE" || patched["errorMessage"] != "raw <message>" {
		t.Fatal(patched)
	}
	// A new name renames the rule.
	ruleRequest(t, f, "PATCH", "/Account.Verify", `{"name":"Renamed"}`, 200)
	ruleRequest(t, f, "GET", "/Account.Verify", "", 404)
	out := ruleRequest(t, f, "GET", "/Account.Renamed", "", 200).(map[string]any)
	if out["fullName"] != "Account.Renamed" || out["accepted"] != true || out["active"] != true || out["description"] != "d" || out["errorMessage"] != "raw <message>" {
		t.Fatal(out)
	}
	// Renaming onto another rule's name is refused and changes nothing.
	ruleRequest(t, f, "POST", "", strings.Replace(ruleBody, "Verify", "Other", 1), 201)
	ruleRequest(t, f, "PATCH", "/Account.Renamed", `{"name":"other"}`, 400)
	ruleRequest(t, f, "GET", "/Account.Renamed", "", 200)
	// A rule refused only for a later-plan feature is stored but not accepted.
	later := ruleRequest(t, f, "POST", "", `{"object":"Account","name":"Later","formula":"$Label.Later <> null","errorMessage":"m"}`, 201).(map[string]any)
	if later["accepted"] != false || later["problem"] == "" {
		t.Fatal(later)
	}
	if got := ruleRequest(t, f, "GET", "/Account.Later", "", 200).(map[string]any); got["accepted"] != false || got["problem"] != later["problem"] {
		t.Fatal(got)
	}
	if list := ruleRequest(t, f, "GET", "?object=Account", "", 200).([]any); len(list) != 3 {
		t.Fatal(list)
	}
	if list := ruleRequest(t, f, "GET", "?object=Contact", "", 200).([]any); len(list) != 0 {
		t.Fatal(list)
	}
	ruleRequest(t, f, "POST", "", `{"object":"Account","name":"Bad","formula":"TRUE","errorMessage":"m","errorDisplayField":"NoSuchField__c"}`, 400)
	ruleRequest(t, f, "GET", "/Account.Bad", "", 404)
	code, unknown := f.do("POST", rulesPath, `{"object":"Nope__c","name":"X","formula":"TRUE","errorMessage":"m"}`, false)
	wantFailure(t, "unknown object", code, unknown, 400, "INVALID_TYPE")
	ruleRequest(t, f, "DELETE", "/Account.Renamed", "", 204)
	ruleRequest(t, f, "DELETE", "/Account.Renamed", "", 404)
	ruleRequest(t, f, "GET", "/Account.Renamed", "", 404)
}

func TestRulesAPISyntaxProblems(t *testing.T) {
	f := newReadFixture(t)
	startRuleWorker(t, f.s, f.tenant)
	out := ruleRequest(t, f, "POST", "", strings.Replace(ruleBody, "TRUE", "Name =", 1), 400).(map[string]any)
	p := out["problems"].([]any)[0].(map[string]any)
	if p["line"] != float64(1) || p["col"].(float64) < 1 || p["message"] == "" || out["message"] != p["message"] {
		t.Fatal(out)
	}
	ruleRequest(t, f, "GET", "/Account.Verify", "", 404)
	// A PATCH with a bad formula leaves the stored rule as it was.
	ruleRequest(t, f, "POST", "", ruleBody, 201)
	bad := ruleRequest(t, f, "PATCH", "/Account.Verify", `{"formula":"TRUE &&\n NoSuchField__c > 0"}`, 400).(map[string]any)
	if p := bad["problems"].([]any)[0].(map[string]any); p["line"] != float64(2) || !strings.Contains(p["message"].(string), "NoSuchField__c") {
		t.Fatal(bad)
	}
	if got := ruleRequest(t, f, "GET", "/Account.Verify", "", 200).(map[string]any); got["formula"] != "TRUE" {
		t.Fatal(got)
	}
}

func TestRulesAPICheck(t *testing.T) {
	f := newReadFixture(t)
	ok := ruleRequest(t, f, "POST", "/check", `{"object":"Account","formula":"TRUE"}`, 200).(map[string]any)
	if ok["ok"] != true || len(ok["problems"].([]any)) != 0 {
		t.Fatal(ok)
	}
	bad := ruleRequest(t, f, "POST", "/check", `{"object":"Account","formula":"TRUE &&\n NoSuchField__c > 0"}`, 200).(map[string]any)
	ps := bad["problems"].([]any)
	if bad["ok"] != false || len(ps) != 1 || ps[0].(map[string]any)["line"] != float64(2) || ps[0].(map[string]any)["col"] != float64(2) {
		t.Fatal(bad)
	}
	if list := ruleRequest(t, f, "GET", "", "", 200).([]any); len(list) != 0 {
		t.Fatal("check saved a rule", list)
	}
}

func TestRulesAPITestRefusesChangeFunctions(t *testing.T) {
	f := newReadFixture(t)
	for _, expr := range []string{"ISCHANGED(Name)", "Name = PRIORVALUE(Name)"} {
		out := ruleRequest(t, f, "POST", "/test", `{"object":"Account","formula":"`+expr+`"}`, 400)
		if !strings.Contains(failureMessage(out), "ISCHANGED") {
			t.Fatal(out)
		}
	}
}

func TestRulesAPITestCountsVisibleOnly(t *testing.T) {
	f := newWriteFixture(t)
	setOWD(t, f, "Account", "None")
	hidden := f.account // the admin's, private to the other user
	other := f.newUser("other", "Standard User")
	mine := other.created("Account", `{"Name":"Mine"}`)
	other.created("Account", `{"Name":"Pass"}`)
	// Without view-all, the evaluation itself drops rows the caller can't read.
	if err := as(t, f, other.user, func(s *Store, p Principal) error {
		if sys := p.Perms.System(); sys.ModifyAllData || sys.ViewAllData {
			t.Fatal("principal can view all records")
		}
		c, probs := checkRuleFormula(p, "Account", `Name <> "Pass"`)
		if len(probs) > 0 {
			t.Fatal(probs)
		}
		result, err := evaluateRule(t.Context(), s.tx, p, c)
		if err != nil {
			return err
		}
		if result.Total != 2 || result.Failing != 1 || len(result.Records) != 1 || result.Records[0] != (ruleRecord{mine, "Mine"}) {
			t.Fatal(result)
		}
		// Without read access to the object, nothing is evaluated.
		denied := p
		denied.Perms = policy.Permissions{}
		if _, err := evaluateRule(t.Context(), s.tx, denied, c); err == nil || !strings.Contains(err.Error(), "INSUFFICIENT_ACCESS") {
			t.Fatal("unreadable object evaluated", err)
		}
		var timeout string
		if err = s.tx.QueryRow(t.Context(), "SHOW statement_timeout").Scan(&timeout); err != nil || timeout != "30s" {
			t.Fatal(timeout, err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	// With Modify All Data the caller reads, and counts, every record.
	set := f.created("PermissionSet", `{"Name":"MAD","Label":"MAD","PermissionsModifyAllData":true}`)
	f.created("PermissionSetAssignment", `{"AssigneeId":"`+other.user+`","PermissionSetId":"`+set+`"}`)
	out := ruleRequest(t, other, "POST", "/test", `{"object":"Account","formula":"Name <> \"Pass\""}`, 200).(map[string]any)
	ids := ruleIDs(out["records"].([]any))
	if out["total"] != float64(3) || out["failing"] != float64(2) || len(ids) != 2 || ids[hidden] != "Write fixture" || ids[mine] != "Mine" {
		t.Fatal(out)
	}
}

func TestRulesAPITestPagesAndCountsErrors(t *testing.T) {
	f := newWriteFixture(t)
	if err := as(t, f, f.user, func(s *Store, p Principal) error {
		_, e := s.tx.Exec(context.Background(), `INSERT INTO accounts(tenant_id,id,name,owner_id) SELECT $1,'001'||lpad(n::text,12,'0')||'BLK','Bulk '||lpad(n::text,4,'0'),$2 FROM generate_series(1,1001) n`, p.Tenant, f.user)
		return e
	}); err != nil {
		t.Fatal(err)
	}
	// Every bulk row divides by zero; a runtime error fails the rule, as on save.
	expr := `IF(BEGINS(Name, \"Bulk\"), 1 / (LEN(Name) - 9) > 0, FALSE)`
	out := ruleRequest(t, f.readFixture, "POST", "/test", `{"object":"Account","formula":"`+expr+`"}`, 200).(map[string]any)
	records := out["records"].([]any)
	if out["total"] != float64(1002) || out["failing"] != float64(1001) || len(records) != 20 {
		t.Fatal(out["total"], out["failing"], len(records))
	}
	if first := records[0].(map[string]any); first["id"] != "001000000000001BLK" || first["name"] != "Bulk 0001" {
		t.Fatal(first)
	}
}

func TestRulesAPITestTimeout(t *testing.T) {
	f := newWriteFixture(t)
	ruleTestTimeout = "200ms"
	t.Cleanup(func() { ruleTestTimeout = "30s" })
	// The held lock stalls the evaluation until its statement timeout ends it.
	lockAccounts(t, f)
	code, out := f.do("POST", rulesPath+"/test", `{"object":"Account","formula":"TRUE"}`, false)
	wantFailure(t, "test", code, out, 503, "REQUEST_RUNNING_TOO_LONG")
}

func TestRulesAPIRenameCaseAndObject(t *testing.T) {
	f := newReadFixture(t)
	startRuleWorker(t, f.s, f.tenant)
	ruleRequest(t, f, "POST", "", ruleBody, 201)
	// A case-only rename keeps one rule under the new spelling.
	out := ruleRequest(t, f, "PATCH", "/Account.Verify", `{"name":"VERIFY"}`, 200).(map[string]any)
	if out["fullName"] != "Account.VERIFY" || out["name"] != "VERIFY" {
		t.Fatal(out)
	}
	if list := ruleRequest(t, f, "GET", "", "", 200).([]any); len(list) != 1 || list[0].(map[string]any)["name"] != "VERIFY" {
		t.Fatal(list)
	}
	// Changing the object moves the rule.
	moved := ruleRequest(t, f, "PATCH", "/Account.VERIFY", `{"object":"Contact"}`, 200).(map[string]any)
	if moved["fullName"] != "Contact.VERIFY" || moved["object"] != "Contact" || moved["accepted"] != true || moved["errorMessage"] != "raw <message>" {
		t.Fatal(moved)
	}
	ruleRequest(t, f, "GET", "/Account.VERIFY", "", 404)
	ruleRequest(t, f, "GET", "/Contact.VERIFY", "", 200)
	if list := ruleRequest(t, f, "GET", "", "", 200).([]any); len(list) != 1 {
		t.Fatal(list)
	}
}

// lockAccounts holds an exclusive lock on the accounts table until the test
// ends, so a rule test over Account waits until its deadline ends it.
func lockAccounts(t *testing.T, f writeFixture) {
	t.Helper()
	lock, err := f.s.pool.Begin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = lock.Rollback(context.Background()) })
	if _, err = lock.Exec(context.Background(), "LOCK TABLE accounts IN ACCESS EXCLUSIVE MODE"); err != nil {
		t.Fatal(err)
	}
}

func TestRulesAPITestRunDeadline(t *testing.T) {
	f := newWriteFixture(t)
	// The request's own bound ends as soon as the run starts; the run keeps
	// its deadline, and running out of it is a 503.
	var endBound context.CancelFunc
	oldBound := boundRequest
	boundRequest = func(ctx context.Context) (context.Context, context.CancelFunc) {
		ctx, endBound = context.WithCancel(ctx)
		return ctx, endBound
	}
	testHookRuleTest = func() { endBound() }
	ruleTestLimit = 300 * time.Millisecond
	t.Cleanup(func() { boundRequest, testHookRuleTest, ruleTestLimit = oldBound, nil, 30*time.Second })
	lockAccounts(t, f)
	code, out := f.do("POST", rulesPath+"/test", `{"object":"Account","formula":"TRUE"}`, false)
	wantFailure(t, "test", code, out, 503, "REQUEST_RUNNING_TOO_LONG")
}

func TestRulesAPITestClientCancel(t *testing.T) {
	f := newWriteFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	testHookRuleTest = cancel
	t.Cleanup(func() { testHookRuleTest = nil })
	lockAccounts(t, f)
	r := httptest.NewRequestWithContext(ctx, "POST", apiBase+rulesPath+"/test", strings.NewReader(`{"object":"Account","formula":"TRUE"}`))
	r.Header.Set("Authorization", "Bearer "+f.token)
	w := httptest.NewRecorder()
	f.h.ServeHTTP(w, r)
	// A client that went away gets no timeout answer.
	if w.Code == http.StatusServiceUnavailable || strings.Contains(w.Body.String(), "REQUEST_RUNNING_TOO_LONG") {
		t.Fatal(w.Code, w.Body.String())
	}
}

func TestRulesAPISetupObjectNotAccepted(t *testing.T) {
	f := newReadFixture(t)
	startRuleWorker(t, f.s, f.tenant)
	const msg = "Validation rules on setup objects aren't enforced yet."
	out := ruleRequest(t, f, "POST", "", `{"object":"User","name":"Always","formula":"TRUE","active":true,"errorMessage":"m"}`, 201).(map[string]any)
	if out["fullName"] != "User.Always" || out["accepted"] != false || out["problem"] != msg {
		t.Fatal(out)
	}
	if got := ruleRequest(t, f, "GET", "/User.Always", "", 200).(map[string]any); got["accepted"] != false || got["problem"] != msg {
		t.Fatal(got)
	}
}
