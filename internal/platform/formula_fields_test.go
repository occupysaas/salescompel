package platform

import (
	"context"
	"encoding/json"
	"net/url"
	"testing"
	"time"

	"salescompel/internal/metadata"
)

// formulaField stores a formula field definition on object, as the schema
// commands do.
func (f readFixture) formulaField(object string, def map[string]any) {
	f.t.Helper()
	def["type"] = "Formula"
	raw, _ := json.Marshal(def)
	if _, err := metadata.CreateStoredField(context.Background(), f.s.pool, f.tenant, object, raw); err != nil {
		f.t.Fatal(err)
	}
}

func (f readFixture) rows(soql string) []any {
	f.t.Helper()
	code, body := f.do("GET", "query?q="+url.QueryEscape(soql), "", false)
	if code != 200 {
		f.t.Fatalf("%s: %d %v", soql, code, body)
	}
	return body.(map[string]any)["records"].([]any)
}

// TestFormulaFieldsRead covers a calculated value on every read path of the
// REST API: the record, SELECT, WHERE and ORDER BY, and a parent path.
func TestFormulaFieldsRead(t *testing.T) {
	f := newReadFixture(t)
	f.formulaField("Account", map[string]any{"name": "Name_Len__c", "label": "Name length", "formula": "LEN(Name)", "returnType": "Number", "precision": 18, "scale": 0})
	f.formulaField("Account", map[string]any{"name": "Shout__c", "label": "Shout", "formula": `UPPER(Name) & "!"`, "returnType": "Text"})
	f.formulaField("Account", map[string]any{"name": "Long_Name__c", "label": "Long name", "formula": "Name_Len__c > 5", "returnType": "Checkbox"})
	f.formulaField("Account", map[string]any{"name": "Half__c", "label": "Half", "formula": "1 / 8", "returnType": "Number", "precision": 18, "scale": 2})
	f.formulaField("Account", map[string]any{"name": "Broken__c", "label": "Broken", "formula": "1 / (Name_Len__c - Name_Len__c)", "returnType": "Number", "precision": 18, "scale": 2})
	f.formulaField("Contact", map[string]any{"name": "Account_Shout__c", "label": "Account shout", "formula": "Account.Shout__c", "returnType": "Text"})

	code, body := f.do("GET", "sobjects/Account/"+f.account, "", false)
	rec, _ := body.(map[string]any)
	if code != 200 || rec["Name_Len__c"] != float64(12) || rec["Shout__c"] != "READ FIXTURE!" || rec["Long_Name__c"] != true || rec["Half__c"] != 0.13 || rec["Broken__c"] != nil {
		t.Fatalf("record %d %v", code, body)
	}
	if code, body := f.do("POST", "sobjects/Account", `{"Name":"Abc"}`, false); code != 201 {
		t.Fatal(code, body)
	}
	rows := f.rows("SELECT Name, Name_Len__c FROM Account WHERE Name_Len__c < 5 AND Long_Name__c = false")
	if len(rows) != 1 || rows[0].(map[string]any)["Name"] != "Abc" || rows[0].(map[string]any)["Name_Len__c"] != float64(3) {
		t.Fatalf("filter %v", rows)
	}
	rows = f.rows("SELECT Name FROM Account WHERE Name IN ('Abc','Read fixture') ORDER BY Name_Len__c DESC")
	if len(rows) != 2 || rows[0].(map[string]any)["Name"] != "Read fixture" {
		t.Fatalf("order %v", rows)
	}
	if code, body := f.do("POST", "sobjects/Contact", `{"LastName":"Formula","AccountId":"`+f.account+`"}`, false); code != 201 {
		t.Fatal(code, body)
	}
	rows = f.rows("SELECT Account_Shout__c, Account.Shout__c, Account.Name_Len__c FROM Contact WHERE LastName = 'Formula'")
	parent, _ := rows[0].(map[string]any)["Account"].(map[string]any)
	if len(rows) != 1 || rows[0].(map[string]any)["Account_Shout__c"] != "READ FIXTURE!" || parent["Shout__c"] != "READ FIXTURE!" || parent["Name_Len__c"] != float64(12) {
		t.Fatalf("parent %v", rows)
	}
}

// A formula field is described as calculated and read-only, refuses writes,
// and takes its own field permission, not that of the fields it reads.
func TestFormulaFieldDescribeWriteAndSecurity(t *testing.T) {
	f := newReadFixture(t)
	f.formulaField("Account", map[string]any{"name": "Shout__c", "label": "Shout", "formula": `UPPER(Compat_Text__c)`, "returnType": "Text"})
	f.formulaField("Account", map[string]any{"name": "Later__c", "label": "Later", "formula": `$Label.Later`, "returnType": "Text"})

	_, body := f.do("GET", "sobjects/Account/describe", "", false)
	var described map[string]any
	for _, raw := range body.(map[string]any)["fields"].([]any) {
		field := raw.(map[string]any)
		if field["name"] == "Later__c" {
			t.Fatal("a formula the engine refuses is described")
		}
		if field["name"] == "Shout__c" {
			described = field
		}
	}
	if described == nil || described["calculated"] != true || described["calculatedFormula"] != "UPPER(Compat_Text__c)" || described["type"] != "string" ||
		described["createable"] != false || described["updateable"] != false || described["nillable"] != true {
		t.Fatalf("describe %v", described)
	}
	code, body := f.do("GET", "candidate/sobjects/Account/storedFields", "", false)
	stored := body.(map[string]any)["storedFields"].([]any)
	if code != 200 || len(stored) != 1 || stored[0].(map[string]any)["name"] != "Later__c" || stored[0].(map[string]any)["reason"] == nil {
		t.Fatalf("stored %d %v", code, body)
	}
	for _, write := range [][2]string{{"POST", "sobjects/Account"}, {"PATCH", "sobjects/Account/" + f.account}} {
		code, body = f.do(write[0], write[1], `{"Name":"Write","Shout__c":"x"}`, false)
		errs, _ := body.([]any)
		if code != 400 || len(errs) != 1 || errs[0].(map[string]any)["errorCode"] != "INVALID_FIELD_FOR_INSERT_UPDATE" {
			t.Fatalf("%s %d %v", write[0], code, body)
		}
	}

	f.profile("Standard User")
	if code, body = f.query("SELECT Shout__c FROM Account"); code != 400 {
		t.Fatalf("ungranted formula field read: %d %v", code, body)
	}
	// Grant the formula field and take away the field it reads.
	f.sqlAs(`INSERT INTO sc_setup.field_permissions(id,tenant_id,parent_id,sobject_type,field,permissions_read,permissions_edit)
		SELECT 'fp-formula',p.tenant_id,p.permission_set_id,'Account','Account.Shout__c',true,false FROM sc_setup.profiles p WHERE p.tenant_id=$1 AND p.name='Standard User'`, f.tenant)
	f.sqlAs(`UPDATE sc_setup.field_permissions SET permissions_read=false,permissions_edit=false WHERE tenant_id=$1 AND field='Account.Compat_Text__c'`, f.tenant)
	f.sqlAs(`UPDATE sc_setup.revisions SET revision=revision+1 WHERE tenant_id=$1`, f.tenant)
	if code, body = f.query("SELECT Compat_Text__c FROM Account"); code != 400 {
		t.Fatalf("source field still readable: %d %v", code, body)
	}
	rows := f.rows("SELECT Shout__c FROM Account WHERE Id = '" + f.account + "'")
	if len(rows) != 1 || rows[0].(map[string]any)["Shout__c"] != "SECRET" {
		t.Fatalf("granted formula field: %v", rows)
	}
}

// The Setup endpoints check, create, change and delete formula fields.
func TestFormulaFieldEndpoints(t *testing.T) {
	f := newReadFixture(t)
	startRuleWorker(t, f.s, f.tenant)
	const base = "candidate/formulaFields"
	code, body := f.do("POST", base+"/check", `{"object":"Account","formula":"LEN(Name","returnType":"Number"}`, false)
	if check, _ := body.(map[string]any); code != 200 || check["ok"] != false || len(check["problems"].([]any)) != 1 {
		t.Fatalf("check %d %v", code, body)
	}
	code, body = f.do("POST", base, `{"object":"Account","name":"Len__c","label":"Length","formula":"LEN(Nope__c)","returnType":"Number","precision":18,"scale":0}`, false)
	if refused, _ := body.(map[string]any); code != 400 || refused["message"] != "Field Nope__c does not exist. Check spelling." {
		t.Fatalf("bad formula %d %v", code, body)
	}
	code, body = f.do("POST", base, `{"object":"Account","name":"Len__c","label":"Length","formula":"LEN(Name)","returnType":"number","precision":18,"scale":0}`, false)
	created, _ := body.(map[string]any)
	if code != 201 || created["fullName"] != "Account.Len__c" || created["calculated"] != true || created["returnType"] != "Number" || created["blankAsZero"] != true {
		t.Fatalf("create %d %v", code, body)
	}
	if code, body = f.do("POST", base, `{"object":"Account","name":"Len__c","label":"Again","formula":"1","returnType":"Number","precision":18,"scale":0}`, false); code != 400 {
		t.Fatalf("duplicate %d %v", code, body)
	}
	if rows := f.rows("SELECT Len__c FROM Account WHERE Id = '" + f.account + "'"); rows[0].(map[string]any)["Len__c"] != float64(12) {
		t.Fatal(rows)
	}
	code, body = f.do("PATCH", base+"/Account.Len__c", `{"formula":"LEN(Name) * 2","label":"Double length"}`, false)
	if changed, _ := body.(map[string]any); code != 200 || changed["formula"] != "LEN(Name) * 2" || changed["label"] != "Double length" || changed["precision"] != float64(18) {
		t.Fatalf("patch %d %v", code, body)
	}
	if rows := f.rows("SELECT Len__c FROM Account WHERE Id = '" + f.account + "'"); rows[0].(map[string]any)["Len__c"] != float64(24) {
		t.Fatal(rows)
	}
	code, body = f.do("POST", base, `{"object":"Account","name":"Alias__c","label":"Alias","formula":"$Label.Alias","returnType":"Text"}`, false)
	if later, _ := body.(map[string]any); code != 201 || later["calculated"] != false || later["reason"] == "" {
		t.Fatalf("deferred %d %v", code, body)
	}
	code, body = f.do("GET", base+"?object=account", "", false)
	if list, _ := body.([]any); code != 200 || len(list) != 2 {
		t.Fatalf("list %d %v", code, body)
	}
	// An edit that would break a formula field that reads this one is refused.
	if code, body = f.do("POST", base, `{"object":"Account","name":"Half__c","label":"Half","formula":"Len__c / 2","returnType":"Number","precision":18,"scale":1}`, false); code != 201 {
		t.Fatalf("dependent %d %v", code, body)
	}
	for _, edit := range []string{`{"returnType":"Text","formula":"Name"}`, `{"formula":"LEN($Label.Alias)"}`} {
		code, body = f.do("PATCH", base+"/Account.Len__c", edit, false)
		if errs, _ := body.([]any); code != 400 || len(errs) != 1 || errs[0].(map[string]any)["errorCode"] != "FIELD_INTEGRITY_EXCEPTION" {
			t.Fatalf("breaking edit %s: %d %v", edit, code, body)
		}
	}
	if code, body = f.do("POST", base, `{"object":"User","name":"Nope__c","label":"Nope","formula":"1","returnType":"Number","precision":18,"scale":0}`, false); code != 400 {
		t.Fatalf("setup object %d %v", code, body)
	}
	// The flow views are read-only views of the flow tables: no formula fields.
	for _, view := range []string{"FlowDefinitionView", "flowversionview"} {
		code, body = f.do("POST", base, `{"object":"`+view+`","name":"Nope__c","label":"Nope","formula":"1","returnType":"Number","precision":18,"scale":0}`, false)
		if errs, _ := body.([]any); code != 400 || len(errs) != 1 || errs[0].(map[string]any)["errorCode"] != "INVALID_TYPE" {
			t.Fatalf("flow view %s: %d %v", view, code, body)
		}
	}
	if code, body = f.do("DELETE", base+"/Account.Half__c", "", false); code != 204 {
		t.Fatalf("dependent delete %d %v", code, body)
	}
	// A validation rule that reads the formula field keeps it from being deleted.
	if code, body = f.do("POST", "candidate/validationRules", `{"object":"Account","name":"Short","active":true,"formula":"Len__c > 100","errorMessage":"Too long"}`, false); code != 201 {
		t.Fatalf("rule %d %v", code, body)
	}
	if code, body = f.do("POST", "sobjects/Account", `{"Name":"This account name is long enough to break the fifty character rule"}`, false); code != 400 {
		t.Fatalf("rule over a formula field: %d %v", code, body)
	}
	if code, body = f.do("DELETE", base+"/Account.Len__c", "", false); code != 400 {
		t.Fatalf("guarded delete %d %v", code, body)
	}
	if code, body = f.do("DELETE", "candidate/validationRules/Account.Short", "", false); code != 204 {
		t.Fatalf("rule delete %d %v", code, body)
	}
	if code, body = f.do("DELETE", base+"/Account.Len__c", "", false); code != 204 {
		t.Fatalf("delete %d %v", code, body)
	}
	if code, body = f.query("SELECT Len__c FROM Account"); code != 400 {
		t.Fatalf("deleted field still queryable: %d %v", code, body)
	}
	f.profile("Standard User")
	if code, _ = f.do("GET", base, "", false); code != 403 {
		t.Fatal("formula fields open without Modify All Data", code)
	}
}

// Search and Bulk query results carry the calculated value.
func TestFormulaFieldSearchAndBulk(t *testing.T) {
	f := newReadFixture(t)
	f.formulaField("Account", map[string]any{"name": "Shout__c", "label": "Shout", "formula": `UPPER(Name)`, "returnType": "Text"})
	if code, body := f.do("POST", "sobjects/Account", `{"Name":"Formulamarker"}`, false); code != 201 {
		t.Fatal(code, body)
	}
	rows := searchRows(t, f, "search?q="+url.QueryEscape("FIND {formulamarker} RETURNING Account(Name, Shout__c)"))
	if len(rows) != 1 || rows[0].(map[string]any)["Shout__c"] != "FORMULAMARKER" {
		t.Fatalf("search %v", rows)
	}
	id := f.bulkMap(f.bulkJSON("POST", "jobs/query", `{"operation":"query","query":"SELECT Name, Shout__c FROM Account WHERE Shout__c = 'FORMULAMARKER'"}`), 200)["id"].(string)
	f.runBulkQuery(id)
	w := f.bulkReq("GET", "jobs/query/"+id+"/results", "", nil)
	if w.Code != 200 || w.Body.String() != "\"Name\",\"Shout__c\"\n\"Formulamarker\",\"FORMULAMARKER\"\n" {
		t.Fatalf("bulk %d %q", w.Code, w.Body.String())
	}
}

// The Setup page's writes work on the runtime login, which can't take the
// owner role: they go through the metadata worker.
func TestFormulaFieldRuntimeWrites(t *testing.T) {
	f := newReadFixture(t)
	urls := limitedURLs(t)
	runtime, e := OpenRuntime(context.Background(), StoreConfig{urls[0], urls[1]})
	if e != nil {
		t.Fatal(e)
	}
	defer runtime.Close()
	f.h = NewHandler(runtime, "")
	startRuleWorker(t, f.s, f.tenant)
	const base = "candidate/formulaFields"
	code, body := f.do("POST", base, `{"object":"Account","name":"Len__c","label":"Länge der Namen","formula":"LEN(Name)","returnType":"Number","precision":18,"scale":0}`, false)
	if created, _ := body.(map[string]any); code != 201 || created["fullName"] != "Account.Len__c" || created["calculated"] != true || created["label"] != "Länge der Namen" {
		t.Fatalf("create %d %v", code, body)
	}
	if rows := f.rows("SELECT Len__c FROM Account WHERE Id = '" + f.account + "'"); rows[0].(map[string]any)["Len__c"] != float64(12) {
		t.Fatal(rows)
	}
	code, body = f.do("PATCH", base+"/account.len__c", `{"formula":"LEN(Name) + 1","blankAsZero":false}`, false)
	if changed, _ := body.(map[string]any); code != 200 || changed["formula"] != "LEN(Name) + 1" || changed["blankAsZero"] != false || changed["name"] != "Len__c" {
		t.Fatalf("patch %d %v", code, body)
	}
	if rows := f.rows("SELECT Len__c FROM Account WHERE Id = '" + f.account + "'"); rows[0].(map[string]any)["Len__c"] != float64(13) {
		t.Fatal(rows)
	}
	if code, body = f.do("DELETE", base+"/Account.Len__c", "", false); code != 204 {
		t.Fatalf("delete %d %v", code, body)
	}
	if code, body = f.do("GET", base+"/Account.Len__c", "", false); code != 404 {
		t.Fatalf("deleted field %d %v", code, body)
	}
}

// Without a metadata worker the write gives up with a 503 and says why.
func TestFormulaFieldWriteWithoutWorker(t *testing.T) {
	f := newReadFixture(t)
	ruleDeployWait = 300 * time.Millisecond
	t.Cleanup(func() { ruleDeployWait = 30 * time.Second })
	code, out := f.do("POST", "candidate/formulaFields", `{"object":"Account","name":"Len__c","label":"Length","formula":"LEN(Name)","returnType":"Number","precision":18,"scale":0}`, false)
	wantFailure(t, "POST", code, out, 503, "SERVER_UNAVAILABLE")
}
