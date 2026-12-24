package platform

import (
	"net/url"
	"reflect"
	"testing"

	"salescompel/internal/duplicates"
)

// uiBadHeader is the fixed body of a write header the candidate refuses
// (D99-29, D99-30).
var uiBadHeader = []any{map[string]any{"errorCode": "BAD_HEADER", "message": "Header not supported by this candidate"}}

// uiBadID is the fixed body of a malformed record id (D99-07).
var uiBadID = []any{map[string]any{"errorCode": "ILLEGAL_QUERY_PARAMETER_VALUE", "message": "Invalid record ID"}}

// uiTotal is the totalSize of a SOQL query f sends, which must succeed.
func uiTotal(t *testing.T, f readFixture, q string) int {
	t.Helper()
	code, body := f.query(q)
	m, _ := body.(map[string]any)
	n, ok := m["totalSize"].(float64)
	if code != 200 || !ok {
		t.Fatalf("%s: %d %v", q, code, body)
	}
	return int(n)
}

// uiCreated posts body to ui-api/records as f and returns the new id.
func uiCreated(t *testing.T, f readFixture, query, body string) string {
	t.Helper()
	code, out := f.call("POST", "ui-api/records"+query, body, nil)
	rec, _ := out.(map[string]any)
	id, _ := rec["id"].(string)
	if code != 201 || id == "" {
		t.Fatalf("create %s: %d %v", body, code, out)
	}
	return id
}

// uiAccountName is the Name of account as f reads it through REST.
func uiAccountName(t *testing.T, f readFixture, account string) any {
	t.Helper()
	code, body := f.do("GET", "sobjects/Account/"+account+"?fields=Name", "", false)
	m, _ := body.(map[string]any)
	if code != 200 {
		t.Fatalf("read %s: %d %v", account, code, body)
	}
	return m["Name"]
}

func TestUIWrites(t *testing.T) {
	f := newReadFixture(t)
	code, created := f.call("POST", "ui-api/records", `{"apiName":"Account","fields":{"Name":"UI created"}}`, nil)
	rec, _ := created.(map[string]any)
	id, _ := rec["id"].(string)
	if code != 201 || rec["apiName"] != "Account" || id == "" {
		t.Fatal(code, created)
	}
	t.Run("create", func(t *testing.T) {
		// The default Account layout places Name (TestDescribeLayoutsShape).
		if name, _ := uiFields(t, created)["Name"].(map[string]any); name["value"] != "UI created" {
			t.Fatal(created)
		}
		if name := uiAccountName(t, f, id); name != "UI created" {
			t.Fatal(name)
		}
	})
	t.Run("includeFieldsInBody", func(t *testing.T) {
		// Department is a Contact field outside the default Contact layout.
		post := func(query, last string) map[string]any {
			t.Helper()
			code, body := f.call("POST", "ui-api/records"+query, `{"apiName":"Contact","fields":{"LastName":"`+last+`","Department":"Sales"}}`, nil)
			if code != 201 {
				t.Fatal(code, body)
			}
			return uiFields(t, body)
		}
		if fields := post("", "UI without body fields"); fields["Name"] == nil || fields["Department"] != nil {
			t.Fatal("body fields without includeFieldsInBody", fields)
		}
		fields := post("?includeFieldsInBody=true", "UI with body fields")
		dept, _ := fields["Department"].(map[string]any)
		last, _ := fields["LastName"].(map[string]any)
		if dept["value"] != "Sales" || last["value"] != "UI with body fields" {
			t.Fatal(fields)
		}
	})
	t.Run("update", func(t *testing.T) {
		code, body := f.call("PATCH", "ui-api/records/"+id, `{"fields":{"Name":"UI renamed"}}`, nil)
		rec, _ := body.(map[string]any)
		if name, _ := uiFields(t, body)["Name"].(map[string]any); code != 200 || rec["id"] != id || name["value"] != "UI renamed" {
			t.Fatal(code, body)
		}
		if name := uiAccountName(t, f, id); name != "UI renamed" {
			t.Fatal(name)
		}
	})
	t.Run("delete", func(t *testing.T) {
		if w := f.send("DELETE", "ui-api/records/"+id, "", nil); w.Code != 204 || w.Body.Len() != 0 {
			t.Fatal(w.Code, w.Body.String())
		}
		code, body := uiRecord(f, id, "fields=Account.Name")
		wantUIBody(t, "read after delete", code, body, 404, uiNotFound)
	})
	t.Run("routes", func(t *testing.T) {
		// G99-04: batch writes keep the answer of an unserved path.
		code, body := f.call("POST", "ui-api/records/batch", `{"records":[]}`, nil)
		wantUIBody(t, "POST records/batch", code, body, 404, uiNotServed)
		code, body = f.call("PUT", "ui-api/records/"+f.account, `{"fields":{}}`, nil)
		wantFailure(t, "PUT", code, body, 405, "METHOD_NOT_ALLOWED")
	})
}

// TestUIWritesUseWritePath: a UI API write goes through the write path, so
// its effects and refusals equal REST's for the same write (D99-24).
func TestUIWritesUseWritePath(t *testing.T) {
	f := newWriteFixture(t)
	t.Run("history", func(t *testing.T) {
		deal := `"Name":"UI deal","StageName":"Qualify","CloseDate":"2030-12-31"`
		before := historyCount(f)
		ui := uiCreated(t, f.readFixture, "", `{"apiName":"Opportunity","fields":{`+deal+`}}`)
		afterUI := historyCount(f)
		rest := f.created("Opportunity", `{`+deal+`}`)
		if afterREST := historyCount(f); afterUI-before != 1 || afterREST-afterUI != 1 {
			t.Fatal("create history", before, afterUI, afterREST)
		}
		before = historyCount(f)
		if code, body := f.call("PATCH", "ui-api/records/"+ui, `{"fields":{"Amount":125}}`, nil); code != 200 {
			t.Fatal(code, body)
		}
		afterUI = historyCount(f)
		if code, body := f.do("PATCH", "sobjects/Opportunity/"+rest, `{"Amount":125}`, false); code != 204 {
			t.Fatal(code, body)
		}
		if afterREST := historyCount(f); afterUI-before != 1 || afterREST-afterUI != 1 {
			t.Fatal("update history", before, afterUI, afterREST)
		}
	})
	t.Run("recycle bin", func(t *testing.T) {
		ui := f.created("Account", `{"Name":"UI binned"}`)
		rest := f.created("Account", `{"Name":"REST binned"}`)
		if w := f.send("DELETE", "ui-api/records/"+ui, "", nil); w.Code != 204 {
			t.Fatal(w.Code, w.Body.String())
		}
		if code, body := f.do("DELETE", "sobjects/Account/"+rest, "", false); code != 204 {
			t.Fatal(code, body)
		}
		for _, id := range []string{ui, rest} {
			_, m := queryAllGet(f, "queryAll?q="+url.QueryEscape("SELECT Id, IsDeleted FROM Account WHERE Id = '"+id+"'"))
			list, _ := m["records"].([]any)
			if len(list) != 1 || list[0].(map[string]any)["IsDeleted"] != true {
				t.Fatal(id, m)
			}
		}
	})
	t.Run("read-only field", func(t *testing.T) {
		audit := `"CreatedDate":"2020-01-01T00:00:00.000+0000"`
		restCode, restBody := f.do("PATCH", "sobjects/Account/"+f.account, `{`+audit+`}`, false)
		code, body := f.call("PATCH", "ui-api/records/"+f.account, `{"fields":{`+audit+`}}`, nil)
		if restCode < 400 || code != restCode || !reflect.DeepEqual(body, restBody) {
			t.Fatal("update", code, body, restCode, restBody)
		}
		restCode, restBody = f.do("POST", "sobjects/Account", `{"Name":"UI audit",`+audit+`}`, false)
		code, body = f.call("POST", "ui-api/records", `{"apiName":"Account","fields":{"Name":"UI audit",`+audit+`}}`, nil)
		if restCode < 400 || code != restCode || !reflect.DeepEqual(body, restBody) {
			t.Fatal("create", code, body, restCode, restBody)
		}
		if n := uiTotal(t, f.readFixture, "SELECT Id FROM Account WHERE Name = 'UI audit'"); n != 0 {
			t.Fatal("stored", n)
		}
	})
	t.Run("no create permission", func(t *testing.T) {
		ro := f.newUser("ui-write-ro", "Read Only")
		restCode, restBody := ro.do("POST", "sobjects/Contact", `{"LastName":"UI refused"}`, false)
		code, body := ro.call("POST", "ui-api/records", `{"apiName":"Contact","fields":{"LastName":"UI refused"}}`, nil)
		if restCode != 403 || code != restCode || !reflect.DeepEqual(body, restBody) {
			t.Fatal(code, body, restCode, restBody)
		}
		if n := uiTotal(t, f.readFixture, "SELECT Id FROM Contact WHERE LastName = 'UI refused'"); n != 0 {
			t.Fatal("stored", n)
		}
	})
	t.Run("flow view", func(t *testing.T) {
		// Create finds the object by describe, where a flow view is listed,
		// so its write is refused as on REST; update and delete find no
		// object for an id of one, which has no key prefix (D99-47).
		def, versions := deployFlowVersions(t, f.readFixture, "UI_Flow_View", "One")
		before := flowViewCounts(f.readFixture)
		restCode, restBody := f.do("POST", "sobjects/FlowVersionView", `{"Label":"UI view"}`, false)
		code, body := f.call("POST", "ui-api/records", `{"apiName":"FlowVersionView","fields":{"Label":"UI view"}}`, nil)
		if restCode != 403 || code != restCode || !reflect.DeepEqual(body, restBody) {
			t.Fatal(code, body, restCode, restBody)
		}
		for _, id := range []string{def, versions[0]} {
			code, body = f.call("PATCH", "ui-api/records/"+id, `{"fields":{"Label":"UI view"}}`, nil)
			wantUIBody(t, "PATCH "+id, code, body, 404, uiNotFound)
			code, body = f.call("DELETE", "ui-api/records/"+id, "", nil)
			wantUIBody(t, "DELETE "+id, code, body, 404, uiNotFound)
		}
		if after := flowViewCounts(f.readFixture); after != before {
			t.Fatal("flow rows changed", before, after)
		}
	})
	t.Run("sharing", func(t *testing.T) {
		// A record the caller reads but may not edit is refused as on REST.
		setOWD(t, f, "Account", "Read")
		std := f.newUser("ui-write-std", "Standard User")
		restCode, restBody := std.do("PATCH", "sobjects/Account/"+f.account, `{"Name":"Taken"}`, false)
		code, body := std.call("PATCH", "ui-api/records/"+f.account, `{"fields":{"Name":"Taken"}}`, nil)
		if restCode != 403 || code != restCode || !reflect.DeepEqual(body, restBody) {
			t.Fatal("update", code, body, restCode, restBody)
		}
		restCode, restBody = std.do("DELETE", "sobjects/Account/"+f.account, "", false)
		code, body = std.call("DELETE", "ui-api/records/"+f.account, "", nil)
		if restCode != 403 || code != restCode || !reflect.DeepEqual(body, restBody) {
			t.Fatal("delete", code, body, restCode, restBody)
		}
		if name := uiAccountName(t, f.readFixture, f.account); name != "Write fixture" {
			t.Fatal(name)
		}
	})
}

// TestUIHiddenLooksMissingWrites: a hidden object, a record hidden by sharing
// and an unknown one answer a write alike, and nothing is written (D99-05).
func TestUIHiddenLooksMissingWrites(t *testing.T) {
	f := newWriteFixture(t)
	contact := f.created("Contact", `{"LastName":"Hidden object"}`)
	setOWD(t, f, "Account", "None")
	other := f.newUser("ui-hidden-writes", "Standard User")
	f.revoke("Standard User", "Contact")
	unknownPrefix := "zZz000000000001" + idChecksum("zZz000000000001")
	unknownAccount := "001000000000001" + idChecksum("001000000000001")
	t.Run("create", func(t *testing.T) {
		for _, name := range []string{"Contact", "No_Such__c"} {
			code, body := other.call("POST", "ui-api/records", `{"apiName":"`+name+`","fields":{"LastName":"UI hidden create"}}`, nil)
			wantUIBody(t, "POST "+name, code, body, 404, uiNotFound)
		}
		if n := uiTotal(t, f.readFixture, "SELECT Id FROM Contact WHERE LastName = 'UI hidden create'"); n != 0 {
			t.Fatal("stored", n)
		}
	})
	t.Run("update and delete", func(t *testing.T) {
		for _, c := range []struct{ what, id string }{
			{"record hidden by sharing", f.account},
			{"unknown id", unknownAccount},
			{"hidden object", contact},
			{"unknown prefix", unknownPrefix},
		} {
			code, body := other.call("PATCH", "ui-api/records/"+c.id, `{"fields":{"Name":"Taken"}}`, nil)
			wantUIBody(t, "PATCH "+c.what, code, body, 404, uiNotFound)
			code, body = other.call("DELETE", "ui-api/records/"+c.id, "", nil)
			wantUIBody(t, "DELETE "+c.what, code, body, 404, uiNotFound)
		}
		if name := uiAccountName(t, f.readFixture, f.account); name != "Write fixture" {
			t.Fatal("hidden record changed", name)
		}
		if n := uiTotal(t, f.readFixture, "SELECT Id FROM Contact WHERE Id = '"+contact+"'"); n != 1 {
			t.Fatal("hidden object's record deleted", n)
		}
	})
	t.Run("hidden field", func(t *testing.T) {
		// Compat_Text__c is hidden from Standard User. The write path's
		// refusal keeps REST's status and body (D99-04), which differ for a
		// hidden and an unknown field (G99-15).
		mine := uiCreated(t, other, "", `{"apiName":"Account","fields":{"Name":"UI hidden field"}}`)
		messages := map[string]string{
			"Compat_Text__c": "No such column 'Compat_Text__c' on sobject of type Account",
			"NoSuch__c":      "Field is unavailable",
		}
		for field, message := range messages {
			fields := `"Name":"UI hidden field 2","` + field + `":"x"`
			restCode, restBody := other.do("POST", "sobjects/Account", `{`+fields+`}`, false)
			code, body := other.call("POST", "ui-api/records", `{"apiName":"Account","fields":{`+fields+`}}`, nil)
			if restCode != 400 || code != restCode || !reflect.DeepEqual(body, restBody) {
				t.Fatal("POST", field, code, body, restCode, restBody)
			}
			want := []any{map[string]any{"errorCode": "INVALID_FIELD", "fields": []any{field}, "message": message}}
			if !reflect.DeepEqual(body, want) {
				t.Fatal("POST", field, body)
			}
			restCode, restBody = other.do("PATCH", "sobjects/Account/"+mine, `{`+fields+`}`, false)
			code, body = other.call("PATCH", "ui-api/records/"+mine, `{"fields":{`+fields+`}}`, nil)
			if restCode != 400 || code != restCode || !reflect.DeepEqual(body, restBody) {
				t.Fatal("PATCH", field, code, body, restCode, restBody)
			}
		}
		if n := uiTotal(t, f.readFixture, "SELECT Id FROM Account WHERE Name = 'UI hidden field 2'"); n != 0 {
			t.Fatal("stored", n)
		}
	})
	t.Run("malformed id", func(t *testing.T) {
		code, body := other.call("PATCH", "ui-api/records/001xyz", `{"fields":{}}`, nil)
		wantUIBody(t, "PATCH", code, body, 400, uiBadID)
		code, body = other.call("DELETE", "ui-api/records/001xyz", "", nil)
		wantUIBody(t, "DELETE", code, body, 400, uiBadID)
	})
}

func TestUITenantIsolationWrites(t *testing.T) {
	f, g := newReadFixture(t), newReadFixture(t)
	if f.tenant == g.tenant {
		t.Fatal("one tenant", f.tenant)
	}
	code, body := f.call("PATCH", "ui-api/records/"+g.account, `{"fields":{"Name":"Taken"}}`, nil)
	wantUIBody(t, "PATCH another tenant's id", code, body, 404, uiNotFound)
	code, body = f.call("DELETE", "ui-api/records/"+g.account, "", nil)
	wantUIBody(t, "DELETE another tenant's id", code, body, 404, uiNotFound)
	if name := uiAccountName(t, g, g.account); name != "Read fixture" {
		t.Fatal(name)
	}
}

// TestUIWriteOptions: only useDefaultRule and allowSaveOnDuplicate change a
// UI API save; Sforce-Auto-Assign and Sforce-Duplicate-Rule-Header don't
// (D99-27).
func TestUIWriteOptions(t *testing.T) {
	t.Run("assignment", func(t *testing.T) {
		f := newAssignHTTP(t)
		post := func(company, query string, headers map[string]string) {
			t.Helper()
			code, body := f.call("POST", "ui-api/records"+query, `{"apiName":"Lead","fields":{`+leadFields(company, "Web")+`}}`, headers)
			if code != 201 {
				t.Fatal(company, code, body)
			}
		}
		// REST would run the active rule here (TestRESTCreateLeadAssigns).
		post("UI assign none", "", nil)
		f.wantLeadOwner("without useDefaultRule", "UI assign none", f.user)
		post("UI assign header", "", map[string]string{"Sforce-Auto-Assign": "true"})
		f.wantLeadOwner("header alone", "UI assign header", f.user)
		post("UI assign rule", "?useDefaultRule=true", nil)
		f.wantLeadOwner("useDefaultRule", "UI assign rule", f.ua.user)
		post("UI assign rule over header", "?useDefaultRule=true", map[string]string{"Sforce-Auto-Assign": "FALSE"})
		f.wantLeadOwner("useDefaultRule over the header", "UI assign rule over header", f.ua.user)
		// Updates: REST would reassign on a PATCH without the header
		// (TestRESTPatchLeadReassigns).
		patch := func(company, query string, headers map[string]string) {
			t.Helper()
			id := f.postLead(company, "Other", hdr("FALSE"))
			code, body := f.call("PATCH", "ui-api/records/"+id+query, `{"fields":{"LeadSource":"Web"}}`, headers)
			if code != 200 {
				t.Fatal(company, code, body)
			}
		}
		patch("UI patch none", "", nil)
		f.wantLeadOwner("update without useDefaultRule", "UI patch none", f.user)
		patch("UI patch header", "", map[string]string{"Sforce-Auto-Assign": "true"})
		f.wantLeadOwner("update, header alone", "UI patch header", f.user)
		patch("UI patch rule", "?useDefaultRule=true", nil)
		f.wantLeadOwner("update with useDefaultRule", "UI patch rule", f.ua.user)
		// Deletes: a before-delete flow that creates a Web Lead runs the
		// rule as the request chose (D76-19); a UI API delete chooses none,
		// with or without the header.
		installDeleteFlow(t, f.readFixture, "UIDeleteLead", "Opportunity", "", "<recordCreates><name>Step</name><object>Lead</object>"+
			"<inputAssignments><field>LastName</field><value><stringValue>Assign</stringValue></value></inputAssignments>"+
			"<inputAssignments><field>Company</field><value><elementReference>$Record.Name</elementReference></value></inputAssignments>"+
			"<inputAssignments><field>LeadSource</field><value><stringValue>Web</stringValue></value></inputAssignments></recordCreates>")
		del := func(company string, headers map[string]string) {
			t.Helper()
			id := f.created("Opportunity", f.oppBody(company))
			if code, body := f.call("DELETE", "ui-api/records/"+id, "", headers); code != 204 {
				t.Fatal(company, code, body)
			}
		}
		// Control: a REST delete runs the active rule on the flow's Lead.
		rest := f.created("Opportunity", f.oppBody("REST delete"))
		if code, body := f.do("DELETE", "sobjects/Opportunity/"+rest, "", false); code != 204 {
			t.Fatal(code, body)
		}
		f.wantLeadOwner("REST delete", "REST delete", f.ua.user)
		del("UI delete none", nil)
		f.wantLeadOwner("delete without header", "UI delete none", f.user)
		del("UI delete header", map[string]string{"Sforce-Auto-Assign": "true"})
		f.wantLeadOwner("delete, header alone", "UI delete header", f.user)
	})
	t.Run("duplicates", func(t *testing.T) {
		f := newReadFixture(t) // the fixture account has Compat_Text__c "secret"
		f.deployRules(map[string]string{"matchingRules/Account.matchingRule": textMatching, "duplicateRules/Account.Text.duplicateRule": textRule("Allow", "Allow", "EnforceSharingRules")})
		account := func(name, extra string) string {
			return `{"apiName":"Account","fields":{"Name":"` + name + `","Compat_Text__c":"secret"}` + extra + `}`
		}
		stored := func(name string) int {
			return uiTotal(t, f, "SELECT Id FROM Account WHERE Name = '"+name+"'")
		}
		code, body := f.call("POST", "ui-api/records", account("UI dup none", ""), nil)
		duplicate(t, code, body)
		code, body = f.call("POST", "ui-api/records", account("UI dup header", ""), allowSave)
		duplicate(t, code, body)
		if n := stored("UI dup none") + stored("UI dup header"); n != 0 {
			t.Fatal("stored", n)
		}
		uiCreated(t, f, "?allowSaveOnDuplicate=true", account("UI dup query", ""))
		uiCreated(t, f, "", account("UI dup body", `,"allowSaveOnDuplicate":true`))
		if stored("UI dup query") != 1 || stored("UI dup body") != 1 {
			t.Fatal("not stored")
		}
		// Updates: the header alone doesn't save a duplicate either.
		id := uiCreated(t, f, "", `{"apiName":"Account","fields":{"Name":"UI dup patch","Compat_Text__c":"unique"}}`)
		dup := `{"fields":{"Compat_Text__c":"secret"}}`
		code, body = f.call("PATCH", "ui-api/records/"+id, dup, nil)
		duplicate(t, code, body)
		code, body = f.call("PATCH", "ui-api/records/"+id, dup, allowSave)
		duplicate(t, code, body)
		if n := uiTotal(t, f, "SELECT Id FROM Account WHERE Name = 'UI dup patch' AND Compat_Text__c = 'secret'"); n != 0 {
			t.Fatal("updated", n)
		}
		if code, body = f.call("PATCH", "ui-api/records/"+id+"?allowSaveOnDuplicate=true", dup, nil); code != 200 {
			t.Fatal("allowSaveOnDuplicate update", code, body)
		}
		if n := uiTotal(t, f, "SELECT Id FROM Account WHERE Name = 'UI dup patch' AND Compat_Text__c = 'secret'"); n != 1 {
			t.Fatal("not updated", n)
		}
		// Deletes: a before-delete flow that creates a duplicate saves it
		// with the header on REST, never on a UI API delete.
		installDeleteFlow(t, f, "UIDeleteDup", "Opportunity", "", "<recordCreates><name>Step</name><object>Account</object>"+
			"<inputAssignments><field>Name</field><value><elementReference>$Record.Name</elementReference></value></inputAssignments>"+
			"<inputAssignments><field>Compat_Text__c</field><value><stringValue>secret</stringValue></value></inputAssignments></recordCreates>")
		for _, c := range []struct {
			name, path string
			headers    map[string]string
			saved      bool
		}{
			{"REST dup delete", "sobjects/Opportunity/", nil, false},
			{"REST dup delete header", "sobjects/Opportunity/", allowSave, true},
			{"UI dup delete header", "ui-api/records/", allowSave, false},
		} {
			opp := f.created("Opportunity", f.oppBody(c.name))
			code, body := f.call("DELETE", c.path+opp, "", c.headers)
			if (code == 204) != c.saved || stored(c.name) != map[bool]int{false: 0, true: 1}[c.saved] || f.stored("Opportunity", opp) == c.saved {
				t.Fatal(c.name, code, body, stored(c.name))
			}
			if list, _ := body.([]any); !c.saved && (len(list) == 0 || list[0].(map[string]any)["errorCode"] != duplicates.Code) {
				t.Fatal(c.name, body)
			}
		}
	})
}

// TestUIOwnerChange: after an owner change the caller can't read the record;
// handleOwnerChange=true answers 204, false 404, and the write is kept either
// way (D99-26).
func TestUIOwnerChange(t *testing.T) {
	f := newWriteFixture(t)
	setOWD(t, f, "Account", "None")
	a := f.newUser("ui-owner-a", "Standard User")
	b := f.newUser("ui-owner-b", "Standard User")
	first := a.created("Account", `{"Name":"UI owner one"}`)
	second := a.created("Account", `{"Name":"UI owner two"}`)
	transfer := `{"fields":{"OwnerId":"` + b.user + `"}}`
	if w := a.send("PATCH", "ui-api/records/"+first+"?handleOwnerChange=true", transfer, nil); w.Code != 204 || w.Body.Len() != 0 {
		t.Fatal(w.Code, w.Body.String())
	}
	code, body := a.call("PATCH", "ui-api/records/"+second+"?handleOwnerChange=false", transfer, nil)
	wantUIBody(t, "handleOwnerChange=false", code, body, 404, uiNotFound)
	for _, id := range []string{first, second} {
		if owner := ownerOf(t, f, "Account", id); owner != b.user {
			t.Fatal(id, owner)
		}
	}
}

// TestUIRefusedWriteOptions: a write with a header that would make it
// idempotent or conditional answers 400 and writes nothing (D99-29, D99-30).
func TestUIRefusedWriteOptions(t *testing.T) {
	f := newReadFixture(t)
	for _, h := range []map[string]string{
		{"Idempotency-Key": "ui-key-1"},
		{"If-Match": `"0000000000000000"`},
		{"If-None-Match": "*"},
		{"If-Modified-Since": "Mon, 01 Jan 2024 00:00:00 GMT"},
		{"If-Unmodified-Since": "Mon, 01 Jan 2024 00:00:00 GMT"},
	} {
		code, body := f.call("POST", "ui-api/records", `{"apiName":"Account","fields":{"Name":"UI refused header"}}`, h)
		wantUIBody(t, "POST", code, body, 400, uiBadHeader)
		code, body = f.call("PATCH", "ui-api/records/"+f.account, `{"fields":{"Name":"UI changed"}}`, h)
		wantUIBody(t, "PATCH", code, body, 400, uiBadHeader)
		code, body = f.call("DELETE", "ui-api/records/"+f.account, "", h)
		wantUIBody(t, "DELETE", code, body, 400, uiBadHeader)
	}
	if n := uiTotal(t, f, "SELECT Id FROM Account WHERE Name = 'UI refused header'"); n != 0 {
		t.Fatal("created", n)
	}
	if name := uiAccountName(t, f, f.account); name != "Read fixture" {
		t.Fatal("changed or deleted", name)
	}
}
