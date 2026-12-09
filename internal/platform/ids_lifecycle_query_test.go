package platform

import (
	"net/url"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"
)

func TestIDFormsEverywhereQuery(t *testing.T) {
	forEachForm(t, func(t *testing.T, f writeFixture, form func(string) string) {
		acct := f.account
		two := f.created("Account", `{"Name":"Two"}`)
		contact := f.created("Contact", `{"LastName":"Q","AccountId":"`+acct+`"}`)
		check := func(label, q, path string, want ...string) {
			t.Helper()
			code, body := f.do("GET", path+"?q="+url.QueryEscape(q), "", false)
			if code != 200 {
				t.Fatal(label, code, body)
			}
			got := idsOf(t, body)
			if strings.Join(got, ",") != strings.Join(want, ",") {
				t.Fatal(label, got, want)
			}
		}
		for _, path := range []string{"query", "queryAll"} {
			check(path+" Id", "SELECT Id FROM Account WHERE Id='"+form(acct)+"'", path, acct)
			check(path+" IN", "SELECT Id FROM Account WHERE Id IN ('"+form(acct)+"','"+form(two)+"') ORDER BY Name DESC", path, acct, two)
			check(path+" lookup", "SELECT Id FROM Contact WHERE AccountId='"+form(acct)+"'", path, contact)
			check(path+" lookup IN", "SELECT Id FROM Contact WHERE AccountId IN ('"+form(acct)+"')", path, contact)
			check(path+" NOT", "SELECT Id FROM Account WHERE Id!='"+form(acct)+"' AND Id='"+form(two)+"'", path, two)
		}
		// SOSL WHERE Id.
		rows := searchRows(t, f.readFixture, "search?q="+url.QueryEscape("FIND {Two} RETURNING Account(Id WHERE Id='"+form(two)+"')"))
		if len(rows) != 1 || rows[0].(map[string]any)["Id"] != two {
			t.Fatal("sosl", rows)
		}
		// List-view filter values.
		lv := lvRequest(t, f.readFixture, "POST", "candidate/sobjects/Contact/listviews", map[string]any{"developerName": "IdForms", "label": "IdForms", "columns": []string{"LastName"}, "sortField": "LastName", "sortDirection": "ASC", "visibility": "Private", "filterScope": "Everything", "filters": []map[string]string{{"field": "AccountId", "operation": "equals", "value": form(acct)}}}, 201).(map[string]any)["id"].(string)
		res := lvRequest(t, f.readFixture, "GET", "sobjects/Contact/listviews/"+lv+"/results", nil, 200).(map[string]any)
		if recs, _ := res["records"].([]any); len(recs) != 1 || listViewRecordID(recs[0]) != contact {
			t.Fatal("list view", res)
		}
	})
}

func TestIDFormsEverywhereLifecycle(t *testing.T) {
	forEachForm(t, func(t *testing.T, f writeFixture, form func(string) string) {
		f.sqlAs("UPDATE sc_catalog.settings SET created_at=now()-interval '10 days' WHERE tenant_id=$1", f.tenant)
		a := deletedAccount(t, f, "BinA")
		b := deletedAccount(t, f, "BinB")
		// getDeleted reports canonical ids; queryAll finds the bin row by either form.
		code, body := f.do("GET", "sobjects/Account/deleted?start="+url.QueryEscape(time.Now().UTC().Add(-time.Hour).Format("2006-01-02T15:04:05.000Z"))+"&end="+url.QueryEscape(time.Now().UTC().Add(time.Hour).Format("2006-01-02T15:04:05.000Z")), "", false)
		var del []string
		recs, _ := asMap(t, body)["deletedRecords"].([]any)
		for _, r := range recs {
			del = append(del, r.(map[string]any)["id"].(string))
		}
		sort.Strings(del)
		if want := sorted([]string{a, b}); code != 200 || !reflect.DeepEqual(del, want) {
			t.Fatal("getDeleted", code, del, want)
		}
		code, body = f.do("GET", "queryAll?q="+url.QueryEscape("SELECT Id,IsDeleted FROM Account WHERE Id='"+form(a)+"'"), "", false)
		if got := idsOf(t, body); code != 200 || len(got) != 1 || got[0] != a {
			t.Fatal("queryAll", code, body)
		}
		code, text := f.partner(f.token, "undelete", ids(form(a)))
		if code != 200 || !strings.Contains(text, "<id>"+a+"</id><success>true</success>") {
			t.Fatal("undelete", code, text)
		}
		code, text = f.partner(f.token, "emptyRecycleBin", ids(form(b)))
		if code != 200 || !strings.Contains(text, "<id>"+b+"</id><success>true</success>") {
			t.Fatal("emptyRecycleBin", code, text)
		}
	})
}

// listViewRecordID reads the Id of a list-view result row, whose fields are
// either flat or {"columns": [...]}.
func listViewRecordID(row any) string {
	m, _ := row.(map[string]any)
	if id, ok := m["Id"].(string); ok {
		return id
	}
	if cols, ok := m["columns"].([]any); ok {
		for _, c := range cols {
			if cm, _ := c.(map[string]any); cm["fieldNameOrPath"] == "Id" {
				id, _ := cm["value"].(string)
				return id
			}
		}
	}
	return ""
}
