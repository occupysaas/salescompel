package platform

import (
	"context"
	"encoding/json"
	"net/url"
	"testing"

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
