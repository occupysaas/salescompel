package platform

import (
	"context"
	"net/http"
	"net/url"
	"testing"
)

// runtimeHandler serves with the restricted database logins of a real server,
// not with the owner's login that most tests use.
func runtimeHandler(t *testing.T) http.Handler {
	t.Helper()
	urls := limitedURLs(t)
	runtime, e := OpenRuntime(context.Background(), StoreConfig{RecordsURL: urls[0], IdentityURL: urls[1]})
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { runtime.Close() })
	return NewHandler(runtime, "")
}

// TestLeadAppRequests sends the requests of the Leads list, the lead page and
// the convert dialog (web/src/records) as a Standard User of the app. The web
// tests mock the answers; this test shows that the server accepts the requests.
func TestLeadAppRequests(t *testing.T) {
	f := newWriteFixture(t)
	rep := f.newUser("app-rep", "Standard User")
	rep.h = runtimeHandler(t)
	rows := func(q string) []map[string]any {
		t.Helper()
		code, body := rep.do("GET", "query?q="+url.QueryEscape(q), "", true)
		if code != 200 {
			t.Fatal(q, code, body)
		}
		out := []map[string]any{}
		for _, row := range body.(map[string]any)["records"].([]any) {
			out = append(out, row.(map[string]any))
		}
		return out
	}
	name := func(row map[string]any, relationship string) any {
		related, _ := row[relationship].(map[string]any)
		return related["Name"]
	}
	lead := rep.created("Lead", `{"LastName":"Prospect","Company":"Acme"}`)

	const list = "SELECT Id,Name,Owner.Name,Company,Status,Title FROM Lead WHERE IsConverted = false ORDER BY Name ASC NULLS LAST, Id"
	if got := rows(list); len(got) != 1 || got[0]["Id"] != lead || got[0]["Name"] != "Prospect" || got[0]["Company"] != "Acme" || got[0]["Status"] != "Open" || name(got[0], "Owner") == nil {
		t.Fatal("Leads list:", got)
	}
	if got := rows("SELECT ApiName,MasterLabel FROM LeadStatus WHERE IsConverted = true ORDER BY SortOrder"); len(got) != 1 || got[0]["ApiName"] != "Qualified" || got[0]["MasterLabel"] != "Qualified" {
		t.Fatal("converted statuses:", got)
	}
	found := false
	for _, row := range rows("SELECT Id,Name FROM Account ORDER BY Name LIMIT 200") {
		found = found || row["Id"] == f.account && row["Name"] != nil
	}
	if !found {
		t.Fatal("the account lookup misses", f.account)
	}

	code, body := rep.do("POST", convertPath(lead), `{"convertedStatus":"Qualified"}`, true)
	out, _ := body.(map[string]any)
	account, _ := out["accountId"].(string)
	if code != 200 || account == "" {
		t.Fatal(code, body)
	}
	if code, body = rep.do("GET", "sobjects/Account/"+account, "", true); code != 200 {
		t.Fatal("the app opens the new account:", code, body)
	}
	if got := rows("SELECT Id,Name FROM Contact WHERE AccountId = '" + account + "' ORDER BY Name LIMIT 200"); len(got) != 1 || got[0]["Id"] != out["contactId"] || got[0]["Name"] != "Prospect" {
		t.Fatal("contact lookup:", got)
	}
	if got := rows(list); len(got) != 0 {
		t.Fatal("a converted lead is still listed:", got)
	}
	page := rows("SELECT Id,ConvertedAccount.Name,ConvertedContact.Name,ConvertedOpportunity.Name,Owner.Name FROM Lead WHERE Id = '" + lead + "'")
	if len(page) != 1 || name(page[0], "ConvertedAccount") != "Acme" || name(page[0], "ConvertedContact") != "Prospect" || name(page[0], "ConvertedOpportunity") != "Acme" {
		t.Fatal("links on the converted lead:", page)
	}

	// The list filter and the Convert button need these describe facts.
	for _, c := range []struct {
		profile  string
		editable bool
	}{{"Standard User", true}, {"Read Only", false}} {
		rep.profile(c.profile)
		code, body := rep.do("GET", "sobjects/Lead/describe", "", true)
		d, _ := body.(map[string]any)
		if code != 200 || d["name"] != "Lead" || d["updateable"] != c.editable {
			t.Fatal(c.profile, code, d["name"], d["updateable"])
		}
		readable := false
		for _, field := range d["fields"].([]any) {
			readable = readable || field.(map[string]any)["name"] == "IsConverted"
		}
		if !readable {
			t.Error(c.profile, "can't read IsConverted")
		}
	}
}
