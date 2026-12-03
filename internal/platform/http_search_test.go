package platform

import (
	"bytes"
	"context"
	"encoding/json"
	"net/url"
	"salescompel/internal/metadata"
	"strings"
	"testing"
)

func searchRows(t *testing.T, f readFixture, path string) []any {
	t.Helper()
	code, body := f.do("GET", path, "", false)
	if code != 200 {
		t.Fatalf("%s: %d %v", path, code, body)
	}
	rows, ok := body.(map[string]any)["searchRecords"].([]any)
	if !ok {
		t.Fatalf("bad search envelope %v", body)
	}
	return rows
}
func assertSearchError(t *testing.T, f readFixture, path, code, msg, secret string) {
	t.Helper()
	status, body := f.do("GET", path, "", false)
	if status != 400 {
		t.Fatalf("%s: %d %v", path, status, body)
	}
	entry := body.([]any)[0].(map[string]any)
	if entry["errorCode"] != code || entry["message"] != msg || secret != "" && strings.Contains(entry["message"].(string), secret) {
		t.Fatal(body)
	}
}
func TestSearchREST(t *testing.T) {
	f := newWriteFixture(t)
	id := mustCreate(t, f, f.user, "Account", map[string]any{"Name": "Restmarker"})
	rows := searchRows(t, f.readFixture, "search?q="+url.QueryEscape("FIND {restmarker} RETURNING Account(Id,Name)"))
	if len(rows) != 1 {
		t.Fatal(rows)
	}
	row := rows[0].(map[string]any)
	attrs := row["attributes"].(map[string]any)
	if row["Id"] != id || attrs["type"] != "Account" || attrs["url"] != apiBase+"sobjects/Account/"+id {
		t.Fatal(row)
	}
	rows = searchRows(t, f.readFixture, "search?q="+url.QueryEscape("FIND {restmarker} RETURNING Account(Name) WITH SNIPPET WITH HIGHLIGHT"))
	if len(rows) != 1 || len(rows[0].(map[string]any)) != 2 {
		t.Fatal(rows)
	}
	for _, tc := range []struct{ q, code, msg string }{
		{"FIND 'privatephrase'", "MALFORMED_SEARCH", "Malformed search"},
		{"FIND {x}", "INVALID_SEARCH", "search term must be longer than one character"},
		{"FIND {privatephrase} RETURNING Unknown__c", "INVALID_TYPE", "Unsupported object"},
		{"FIND {privatephrase} RETURNING Account(Unknown__c)", "INVALID_FIELD", "Field is unavailable"},
		{"FIND {privatephrase} WITH DIVISION", "MALFORMED_SEARCH", "Unsupported search clause: WITH DIVISION"},
	} {
		assertSearchError(t, f.readFixture, "search?q="+url.QueryEscape(tc.q), tc.code, tc.msg, "privatephrase")
	}
	restricted := f.newUser("search-reader", "Standard User")
	_, e := f.s.pool.Exec(context.Background(), `UPDATE sc_setup.field_permissions SET permissions_read=false,permissions_edit=false WHERE tenant_id=$1 AND field='Contact.Email'`, f.tenant)
	if e == nil {
		_, e = f.s.pool.Exec(context.Background(), `UPDATE sc_setup.revisions SET revision=revision+1 WHERE tenant_id=$1`, f.tenant)
	}
	if e != nil {
		t.Fatal(e)
	}
	assertSearchError(t, restricted, "search?q="+url.QueryEscape("FIND {privatephrase} RETURNING Contact(Email)"), "INVALID_FIELD", "Field is unavailable", "privatephrase")
	for _, path := range []string{"search", "parameterizedSearch"} {
		status, body := f.do("POST", path, `{}`, false)
		if status != 405 || body.([]any)[0].(map[string]any)["errorCode"] != "METHOD_NOT_ALLOWED" {
			t.Fatal(status, body)
		}
	}
}
func TestParameterizedSearchREST(t *testing.T) {
	f := newWriteFixture(t)
	for _, name := range []string{"Parammarker A", "Parammarker B"} {
		mustCreate(t, f, f.user, "Account", map[string]any{"Name": name})
	}
	mustCreate(t, f, f.user, "Contact", map[string]any{"LastName": "Parammarker"})
	params := url.Values{"q": {"parammarker"}, "sobject": {"Account", "Contact"}, "Account.fields": {"Name"}, "Contact.fields": {"Name"}, "Account.limit": {"1"}, "overallLimit": {"2"}}
	rows := searchRows(t, f.readFixture, "parameterizedSearch?"+params.Encode())
	if len(rows) != 2 {
		t.Fatal(rows)
	}
	counts := map[string]int{}
	for _, r := range rows {
		row := r.(map[string]any)
		counts[row["attributes"].(map[string]any)["type"].(string)]++
		if row["Id"] == nil || row["Name"] == nil {
			t.Fatal(row)
		}
	}
	if counts["Account"] != 1 || counts["Contact"] != 1 {
		t.Fatal(counts)
	}
	params.Set("overallLimit", "1")
	if got := searchRows(t, f.readFixture, "parameterizedSearch?"+params.Encode()); len(got) != 1 {
		t.Fatal(got)
	}
	params.Del("overallLimit")
	params.Del("Account.limit")
	params.Set("defaultLimit", "1")
	if got := searchRows(t, f.readFixture, "parameterizedSearch?"+params.Encode()); len(got) != 2 {
		t.Fatal(got)
	}
	for _, raw := range []string{"O'Brien", "a&b", "{acme}", "smith AND", "OR", "NOT now"} {
		id := mustCreate(t, f, f.user, "Account", map[string]any{"Name": raw})
		rows := searchRows(t, f.readFixture, "parameterizedSearch?"+url.Values{"q": {raw}, "sobject": {"Account"}, "in": {"NAME"}}.Encode())
		if len(rows) != 1 || rows[0].(map[string]any)["Id"] != id {
			t.Fatalf("%q: %v", raw, rows)
		}
	}
	assertSearchError(t, f.readFixture, "parameterizedSearch?q=x", "INVALID_SEARCH", "search term must be longer than one character", "")
	assertSearchError(t, f.readFixture, "parameterizedSearch?q=privatephrase&sobject=Nope", "INVALID_TYPE", "Unsupported object", "privatephrase")
	assertSearchError(t, f.readFixture, "parameterizedSearch?q=privatephrase&sobject=Account&Account.fields=Nope", "INVALID_FIELD", "Field is unavailable", "privatephrase")
	for _, p := range []string{"in=SIDEBAR", "overallLimit=-1", "defaultLimit=nope", "sobject=Account&Account.limit=bad", "sobject=Account%29", "sobject=Account&Account.fields=Name%20FROM%20Contact"} {
		assertSearchError(t, f.readFixture, "parameterizedSearch?q=privatephrase&"+p, "MALFORMED_SEARCH", "Malformed search", "privatephrase")
	}
	// Parameterized results rank across objects even when sobject order differs.
	a := mustCreate(t, f, f.user, "Account", map[string]any{"Name": "Other", "Compat_Text__c": "Crossmarker"})
	c := mustCreate(t, f, f.user, "Contact", map[string]any{"LastName": "Crossmarker"})
	rows = searchRows(t, f.readFixture, "parameterizedSearch?q=crossmarker&sobject=Account&sobject=Contact")
	if len(rows) != 2 || rows[0].(map[string]any)["Id"] != c || rows[1].(map[string]any)["Id"] != a {
		t.Fatal(rows)
	}
}

func TestSearchZeroLimits(t *testing.T) {
	f := newWriteFixture(t)
	mustCreate(t, f, f.user, "Account", map[string]any{"Name": "Zeromarker"})
	for _, path := range []string{
		"search?q=" + url.QueryEscape("FIND {zeromarker} LIMIT 0"),
		"parameterizedSearch?q=zeromarker&overallLimit=0",
		"parameterizedSearch?q=zeromarker&defaultLimit=0",
		"parameterizedSearch?q=zeromarker&sobject=Account&Account.limit=0",
	} {
		if got := searchRows(t, f.readFixture, path); len(got) != 0 {
			t.Fatal(path, got)
		}
	}
}

func TestSearchRESTFiltersAndOrdering(t *testing.T) {
	f := newWriteFixture(t)
	for _, name := range []string{"Filtermarker A", "Filtermarker B", "Filtermarker C"} {
		mustCreate(t, f, f.user, "Account", map[string]any{"Name": name, "Industry": "Energy"})
	}
	mustCreate(t, f, f.user, "Account", map[string]any{"Name": "Filtermarker Z", "Industry": "Banking"})
	text := "FIND {filtermarker} IN NAME FIELDS RETURNING Account(Name WHERE Industry='Energy' ORDER BY Name DESC NULLS LAST LIMIT 1 OFFSET 1) LIMIT 10"
	rows := searchRows(t, f.readFixture, "search?q="+url.QueryEscape(text))
	if len(rows) != 1 || rows[0].(map[string]any)["Name"] != "Filtermarker B" {
		t.Fatal(rows)
	}
	id := mustCreate(t, f, f.user, "Contact", map[string]any{"LastName": "Fieldscope", "Email": "emailprobe@example.com", "Phone": "415-555-0199"})
	for _, tc := range []struct {
		q, scope string
		want     int
	}{
		{"emailprobe", "EMAIL", 1}, {"emailprobe", "NAME", 0}, {"5550199", "PHONE", 1}, {"fieldscope", "ALL", 1},
	} {
		path := "parameterizedSearch?" + url.Values{"q": {tc.q}, "in": {tc.scope}, "sobject": {"Contact"}}.Encode()
		rows := searchRows(t, f.readFixture, path)
		if len(rows) != tc.want || len(rows) > 0 && rows[0].(map[string]any)["Id"] != id {
			t.Fatal(path, rows)
		}
	}
	// The same readable Name with a hidden Email cannot match through Email.
	restricted := f.newUser("wire-searcher", "Standard User")
	own := mustCreate(t, f, restricted.user, "Contact", map[string]any{"LastName": "Wirevisible", "Email": "wirehidden@example.com"})
	_, e := f.s.pool.Exec(context.Background(), `UPDATE sc_setup.field_permissions SET permissions_read=false,permissions_edit=false WHERE tenant_id=$1 AND field='Contact.Email'`, f.tenant)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = f.s.pool.Exec(context.Background(), `UPDATE sc_setup.revisions SET revision=revision+1 WHERE tenant_id=$1`, f.tenant); e != nil {
		t.Fatal(e)
	}
	rows = searchRows(t, restricted, "parameterizedSearch?q=wirevisible")
	if len(rows) != 1 || rows[0].(map[string]any)["Id"] != own {
		t.Fatal(rows)
	}
	if rows = searchRows(t, restricted, "parameterizedSearch?q=wirehidden"); len(rows) != 0 {
		t.Fatal(rows)
	}
}

func TestSearchExplicitObjectErrors(t *testing.T) {
	f := newWriteFixture(t)
	o, e := metadata.CreateObject(context.Background(), f.s.pool, f.tenant, metadata.ObjectInput{Name: "Secret__c", Label: "Secret", PluralLabel: "Secrets"})
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { _, _ = f.s.pool.Exec(context.Background(), "DROP TABLE "+o.TableSQL()) })
	mustCreate(t, f, f.user, "Secret__c", map[string]any{"Name": "Existencemarker"})
	restricted := f.newUser("object-searcher", "Standard User")
	for _, route := range []string{"search", "parameterizedSearch"} {
		t.Run(route, func(t *testing.T) {
			path := func(object string) string {
				if route == "search" {
					return apiBase + "search?q=" + url.QueryEscape("FIND {existencemarker} RETURNING "+object)
				}
				return apiBase + "parameterizedSearch?q=existencemarker&sobject=" + object
			}
			missing := bodyValidationRequest(t, f.h, "GET", path("Missing__c"), "", restricted.token)
			hidden := bodyValidationRequest(t, f.h, "GET", path("Secret__c"), "", restricted.token)
			if missing.Code != 400 || hidden.Code != 400 || !bytes.Equal(missing.Body.Bytes(), hidden.Body.Bytes()) {
				t.Fatalf("unknown %d %s; unreadable %d %s", missing.Code, missing.Body, hidden.Code, hidden.Body)
			}
			var problems []map[string]any
			if e := json.Unmarshal(hidden.Body.Bytes(), &problems); e != nil || len(problems) != 1 || problems[0]["errorCode"] != "INVALID_TYPE" || problems[0]["message"] != "Unsupported object" {
				t.Fatal(hidden.Body)
			}
			// An admin can read User through SOQL, but it is outside the Searchable scope.
			unknownAdmin := bodyValidationRequest(t, f.h, "GET", path("Missing__c"), "", f.token)
			notSearchable := bodyValidationRequest(t, f.h, "GET", path("User"), "", f.token)
			if notSearchable.Code != 400 || !bytes.Equal(unknownAdmin.Body.Bytes(), notSearchable.Body.Bytes()) {
				t.Fatalf("unknown %d %s; not searchable %d %s", unknownAdmin.Code, unknownAdmin.Body, notSearchable.Code, notSearchable.Body)
			}
		})
	}
	if code, body := f.query("SELECT Id FROM User LIMIT 1"); code != 200 {
		t.Fatal(code, body)
	}
	for _, route := range []string{"search?q=" + url.QueryEscape("FIND {existencemarker}"), "parameterizedSearch?q=existencemarker"} {
		if rows := searchRows(t, restricted, route); len(rows) != 0 {
			t.Fatal(rows)
		}
	}
}

func TestParameterizedSearchObjectSpelling(t *testing.T) {
	f := newWriteFixture(t)
	for _, name := range []string{"Spellingmarker A", "Spellingmarker B"} {
		mustCreate(t, f, f.user, "Account", map[string]any{"Name": name})
	}
	for _, tc := range []struct{ object, prefix string }{{"account", "Account"}, {"Account", "account"}, {"aCcOuNt", "ACCOUNT"}} {
		t.Run(tc.object+"_"+tc.prefix, func(t *testing.T) {
			values := url.Values{"q": {"spellingmarker"}, "sobject": {tc.object}, tc.prefix + ".fields": {"Name"}, tc.prefix + ".limit": {"1"}}
			rows := searchRows(t, f.readFixture, "parameterizedSearch?"+values.Encode())
			if len(rows) != 1 || rows[0].(map[string]any)["Name"] == nil {
				t.Fatal(rows)
			}
		})
	}
	rows := searchRows(t, f.readFixture, "parameterizedSearch?q=spellingmarker&sobject=Account&sobject=account&Account.fields=Name")
	if len(rows) != 2 || rows[0].(map[string]any)["Id"] == rows[1].(map[string]any)["Id"] {
		t.Fatal("duplicates not deduplicated", rows)
	}
	for _, suffix := range []string{"fields=Name&account.fields=Id", "limit=1&account.limit=2"} {
		assertSearchError(t, f.readFixture, "parameterizedSearch?q=privatephrase&sobject=Account&Account."+suffix, "MALFORMED_SEARCH", "Malformed search", "privatephrase")
	}
	assertSearchError(t, f.readFixture, "search?q="+url.QueryEscape("FIND {privatephrase} RETURNING Account, Account"), "MALFORMED_SEARCH", "Malformed search", "privatephrase")
}
