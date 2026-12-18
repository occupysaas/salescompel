package platform

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	soqlpkg "salescompel/internal/soql"
	"salescompel/internal/validation"
)

// grantStandardRead gives the Standard User profile read access to field of
// object and bumps the permission revision, as a Setup write would.
func grantStandardRead(f readFixture, id, object, field string) {
	f.t.Helper()
	f.sqlAs(`INSERT INTO sc_setup.field_permissions(id,tenant_id,parent_id,sobject_type,field,permissions_read,permissions_edit)
		SELECT $2,p.tenant_id,p.permission_set_id,$3,$4,true,false FROM sc_setup.profiles p WHERE p.tenant_id=$1 AND p.name='Standard User'`,
		f.tenant, id, object, object+"."+field)
	f.sqlAs("UPDATE sc_setup.revisions SET revision=revision+1 WHERE tenant_id=$1", f.tenant)
}

// storedUsername reads the fixture user's username from its setup row, not
// through the API under test.
func storedUsername(f readFixture) string {
	f.t.Helper()
	var name string
	f.sqlScan(&name, "SELECT username FROM sc_setup.users WHERE tenant_id=$1 AND id=$2", f.tenant, f.user)
	return name
}

// readGlobals reads fields of record id over REST and SOQL as f and fails
// unless both paths show want for every field.
func readGlobals(f readFixture, id string, want map[string]any) {
	f.t.Helper()
	code, body := f.do("GET", "sobjects/Account/"+id, "", false)
	rec, _ := body.(map[string]any)
	q := "SELECT Id"
	for field, v := range want {
		q += ", " + field
		if code != 200 || rec[field] != v {
			f.t.Fatalf("GET as %s: %s = %v, want %v (%d %v)", f.user, field, rec[field], v, code, body)
		}
	}
	rows := f.rows(q + " FROM Account WHERE Id = '" + id + "'")
	if len(rows) != 1 {
		f.t.Fatalf("%s as %s: %v", q, f.user, rows)
	}
	row, _ := rows[0].(map[string]any)
	for field, v := range want {
		if row[field] != v {
			f.t.Fatalf("SOQL as %s: %s = %v, want %v (%v)", f.user, field, row[field], v, row)
		}
	}
}

// A formula field that reads $User shows each reader their own value, on
// the record and in a query, though both read the same record.
func TestGlobalFieldPerReader(t *testing.T) {
	f := newWriteFixture(t)
	setOWD(t, f, "Account", "Read")
	f.formulaField("Account", map[string]any{"name": "Reader__c", "label": "Reader", "formula": "$User.Username", "returnType": "Text"})
	grantStandardRead(f.readFixture, "fp-global-reader", "Account", "Reader__c")
	reader := f.newUser("global-reader", "Standard User")
	admin, other := storedUsername(f.readFixture), storedUsername(reader)
	if admin == "" || other == "" || admin == other {
		t.Fatalf("usernames %q and %q", admin, other)
	}
	readGlobals(f.readFixture, f.account, map[string]any{"Reader__c": admin})
	readGlobals(reader, f.account, map[string]any{"Reader__c": other})
	// The first reader's value was not kept for the second, or the reverse.
	readGlobals(f.readFixture, f.account, map[string]any{"Reader__c": admin})
}

// A global reads the reader's own tenant: two tenants with the same fields
// each see their own organization and user, and a user id of tenant A bound
// in tenant B reads blank.
func TestGlobalTenantIsolation(t *testing.T) {
	a, b := newReadFixture(t), newReadFixture(t)
	if a.tenant == b.tenant {
		t.Fatal("one tenant")
	}
	for _, f := range []readFixture{a, b} {
		f.formulaField("Account", map[string]any{"name": "Org__c", "label": "Org", "formula": "$Organization.Name", "returnType": "Text"})
		f.formulaField("Account", map[string]any{"name": "Me__c", "label": "Me", "formula": "$User.Username", "returnType": "Text"})
	}
	for _, f := range []readFixture{a, b} {
		readGlobals(f, f.account, map[string]any{"Org__c": f.tenant, "Me__c": storedUsername(f)})
	}
	if storedUsername(a) == storedUsername(b) {
		t.Fatal("one username in both tenants")
	}

	// A forged running user: tenant B's request, catalog and access, with
	// tenant A's user id bound.
	q := "SELECT Org__c, Me__c FROM Account WHERE Id = '" + b.account + "'"
	var rows []map[string]any
	if e := b.s.within(t.Context(), Principal{Tenant: b.tenant, User: b.user}, func(s *Store, p Principal) error {
		p.User = a.user
		res, e := s.recordTx(p).Query(t.Context(), q, soqlpkg.Options{})
		if e != nil {
			return e
		}
		return json.Unmarshal([]byte(probeJSON(t, res.Records)), &rows)
	}); e != nil {
		t.Fatal(e)
	}
	if len(rows) != 1 || rows[0]["Org__c"] != b.tenant || rows[0]["Me__c"] != nil {
		t.Fatalf("forged user %s in %s: %v", a.user, b.tenant, rows)
	}
}

// A validation rule on $Profile.Name refuses the write of a user on that
// profile only.
func TestGlobalProfileRuleRefusesProfile(t *testing.T) {
	f := newWriteFixture(t)
	const msg = "Standard users can't create accounts here."
	ruleObservation{Object: "Account", Rules: []validation.Rule{{Name: "No_Standard", Formula: `$Profile.Name = "Standard User"`, Message: msg, Active: true}}}.install(t, f.readFixture)
	std := f.newUser("global-profile", "Standard User")

	code, out := std.do("POST", "sobjects/Account", `{"Name":"Profile rule standard"}`, false)
	wantFailure(t, "Standard User create", code, out, 400, "FIELD_CUSTOM_VALIDATION_EXCEPTION")
	wantFields(t, "Standard User create", out)
	if got := failureMessage(out); got != msg {
		t.Fatalf("message %q, want %q", got, msg)
	}
	f.created("Account", `{"Name":"Profile rule admin"}`)
	rows := f.rows("SELECT Name FROM Account WHERE Name LIKE 'Profile rule%'")
	if len(rows) != 1 || rows[0].(map[string]any)["Name"] != "Profile rule admin" {
		t.Fatalf("stored %v", rows)
	}
}

// A REGEX rule matches the whole text and refuses a write on REST, sObject
// Collections and Composite alike.
func TestRegexRuleOnWritePaths(t *testing.T) {
	f := newWriteFixture(t).readFixture
	const msg = "Compat text must be three digits."
	ruleObservation{Object: "Account", Rules: []validation.Rule{{Name: "Three_Digits", Formula: `NOT(REGEX(Compat_Text__c, "[0-9]{3}"))`, Message: msg, Active: true}}}.install(t, f)
	refusal := []any{map[string]any{"statusCode": "FIELD_CUSTOM_VALIDATION_EXCEPTION", "message": msg, "fields": []any{}}}

	// REST: a partial match, a longer text and no digits are all refused.
	for _, bad := range []string{"12", "1234", "x123", "abc"} {
		code, out := f.do("POST", "sobjects/Account", `{"Name":"Regex rest","Compat_Text__c":"`+bad+`"}`, false)
		wantFailure(t, "REST "+bad, code, out, 400, "FIELD_CUSTOM_VALIDATION_EXCEPTION")
		wantFields(t, "REST "+bad, out)
		if got := failureMessage(out); got != msg {
			t.Fatalf("REST %s: message %q", bad, got)
		}
	}
	f.created("Account", `{"Name":"Regex rest","Compat_Text__c":"123"}`)

	// sObject Collections: the refused record fails on its own.
	code, out := f.do("POST", "composite/sobjects", `{"allOrNone":false,"records":[`+
		`{"attributes":{"type":"Account"},"Name":"Regex collections","Compat_Text__c":"1234"},`+
		`{"attributes":{"type":"Account"},"Name":"Regex collections","Compat_Text__c":"123"}]}`, false)
	list, _ := out.([]any)
	if code != 200 || len(list) != 2 {
		t.Fatalf("collections %d %v", code, out)
	}
	refused, _ := list[0].(map[string]any)
	if refused["success"] != false || refused["id"] != nil || !reflect.DeepEqual(refused["errors"], refusal) {
		t.Fatalf("collections refused %v", refused)
	}
	if ok, _ := list[1].(map[string]any); ok["success"] != true || ok["id"] == nil {
		t.Fatalf("collections accepted %v", ok)
	}

	// Composite: the refused subrequest is a 400 with the rule's error.
	sub := func(ref, text string) string {
		return `{"method":"POST","url":"/services/data/v65.0/sobjects/Account","referenceId":"` + ref + `","body":{"Name":"Regex composite","Compat_Text__c":"` + text + `"}}`
	}
	code, out = f.do("POST", "composite", `{"allOrNone":false,"compositeRequest":[`+sub("bad", "12")+`,`+sub("good", "123")+`]}`, false)
	whole, _ := out.(map[string]any)
	responses, _ := whole["compositeResponse"].([]any)
	if code != 200 || len(responses) != 2 {
		t.Fatalf("composite %d %v", code, out)
	}
	bad, _ := responses[0].(map[string]any)
	if bad["referenceId"] != "bad" || bad["httpStatusCode"] != float64(400) {
		t.Fatalf("composite refused %v", bad)
	}
	if code, _ := failure(bad["body"]); code != "FIELD_CUSTOM_VALIDATION_EXCEPTION" || failureMessage(bad["body"]) != msg {
		t.Fatalf("composite refused body %v", bad["body"])
	}
	if good, _ := responses[1].(map[string]any); good["referenceId"] != "good" || good["httpStatusCode"] != float64(201) {
		t.Fatalf("composite accepted %v", good)
	}

	// Only the three matching records were stored.
	rows := f.rows("SELECT Name, Compat_Text__c FROM Account WHERE Name LIKE 'Regex%'")
	if len(rows) != 3 {
		t.Fatalf("stored %v", rows)
	}
	for _, r := range rows {
		if r.(map[string]any)["Compat_Text__c"] != "123" {
			t.Fatalf("stored %v", rows)
		}
	}
}

// The Setup rule test evaluates a $User rule as the caller, and refuses a
// principal whose catalog is another tenant's.
func TestGlobalRuleTestPerCaller(t *testing.T) {
	f := newWriteFixture(t)
	setOWD(t, f, "Account", "Read")
	other := f.newUser("global-rule-test", "Standard User")
	other.created("Account", `{"Name":"Owned by other"}`)
	other.created("Account", `{"Name":"Also owned by other"}`)
	if err := as(t, f, other.user, func(s *Store, p Principal) error {
		c, probs := checkRuleFormula(p, "Account", "OwnerId = $User.Id")
		if len(probs) > 0 {
			t.Fatal(probs)
		}
		result, err := evaluateRule(t.Context(), s.tx, p, c)
		if err != nil {
			return err
		}
		// The admin's account is readable but not the caller's own.
		if result.Total != 3 || result.Failing != 2 {
			t.Fatalf("as other: %+v", result)
		}
		foreign := p
		catalog := *p.Catalog
		catalog.Tenant += "-other"
		foreign.Catalog = &catalog
		if _, err := evaluateRule(t.Context(), s.tx, foreign, c); err == nil || !strings.Contains(err.Error(), "differs from its catalog's") {
			t.Fatal("foreign catalog evaluated", err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
