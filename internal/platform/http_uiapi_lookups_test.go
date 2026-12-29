package platform

import (
	"maps"
	"net/http/httptest"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"testing"

	"salescompel/internal/uiapi"
)

// uiLookupSend sends method ui-api/lookups/<path> as f with body and returns
// the recorder, for the headers and the body as sent.
func uiLookupSend(f readFixture, method, path, body string) *httptest.ResponseRecorder {
	f.t.Helper()
	r := httptest.NewRequest(method, apiBase+"ui-api/lookups/"+path, strings.NewReader(body))
	r.Header.Set("Authorization", "Bearer "+f.token)
	w := httptest.NewRecorder()
	f.h.ServeHTTP(w, r)
	return w
}

// uiLookup is the answer of POST ui-api/lookups/<path> with the body {} as
// f, which must be 200.
func uiLookup(t *testing.T, f readFixture, path string) map[string]any {
	t.Helper()
	code, body := f.do("POST", "ui-api/lookups/"+path, "{}", false)
	return uiListBody(t, path, code, body)
}

// uiLookupResults is target's collection in a lookup answer m.
func uiLookupResults(t *testing.T, m map[string]any, target string) map[string]any {
	t.Helper()
	results, _ := m["lookupResults"].(map[string]any)
	coll, ok := results[target].(map[string]any)
	if !ok {
		t.Fatalf("no results for %s: %v", target, m)
	}
	return coll
}

// uiLookupIDs is the record ids of target's results of POST
// ui-api/lookups/<path> as f.
func uiLookupIDs(t *testing.T, f readFixture, path, target string) []string {
	t.Helper()
	return uiListIDs(t, uiLookupResults(t, uiLookup(t, f, path), target))
}

// uiLookupRequest is the checked lookup of the URL query raw with the body
// {}, for the tests that call the transaction-bound functions.
func uiLookupRequest(t *testing.T, raw string) uiapi.LookupRequest {
	t.Helper()
	q, err := url.ParseQuery(raw)
	if err != nil {
		t.Fatal(err)
	}
	req, err := uiapi.ParseLookup(q, strings.NewReader("{}"), uiapi.LookupPaging)
	if err != nil {
		t.Fatal(raw, err)
	}
	return req
}

// TestUILookup: the three search types, paging, targetApiName and the shape
// of a lookup answer (D100-38 to D100-44, Shapes "Lookup results"). Its
// subtests share one tenant.
func TestUILookup(t *testing.T) {
	f := newWriteFixture(t)
	a := f.readFixture
	// Created through REST, as the search tests create what they find.
	acme := a.created("Account", `{"Name":"Acme"}`)
	acme2 := a.created("Account", `{"Name":"Acme 2"}`)
	bolt := a.created("Account", `{"Name":"Zenith Bolt"}`)
	forgetViews(t, a)
	for _, id := range []string{acme, acme2, bolt} {
		if code, body := uiRecord(a, id, "fields=Account.Name&updateMru=true"); code != 200 {
			t.Fatal(code, body)
		}
	}
	newest := []string{bolt, acme2, acme}
	t.Run("recent", func(t *testing.T) {
		// D100-39: newest first; q is ignored.
		for _, q := range []string{"", "?q=zzz", "?searchType=Recent&q=zzz"} {
			coll := uiLookupResults(t, uiLookup(t, a, "Contact/AccountId"+q), "Account")
			if got := uiListIDs(t, coll); !reflect.DeepEqual(got, newest) || coll["searchTerm"] != nil || coll["currentPageToken"] != "1" {
				t.Fatal(q, got, coll)
			}
		}
		coll := uiLookupResults(t, uiLookup(t, a, "Contact/AccountId?pageSize=2"), "Account")
		if got := uiListIDs(t, coll); !reflect.DeepEqual(got, newest[:2]) || coll["nextPageToken"] != "2" || coll["previousPageToken"] != nil {
			t.Fatal(got, coll)
		}
		coll = uiLookupResults(t, uiLookup(t, a, "Contact/AccountId?pageSize=2&page=2"), "Account")
		if got := uiListIDs(t, coll); !reflect.DeepEqual(got, newest[2:]) || coll["nextPageToken"] != nil || coll["previousPageToken"] != "1" {
			t.Fatal(got, coll)
		}
	})
	t.Run("type ahead", func(t *testing.T) {
		// D100-40: the name starts with q, in name order.
		coll := uiLookupResults(t, uiLookup(t, a, "Contact/AccountId?searchType=TypeAhead&q=Acm"), "Account")
		if got := uiListIDs(t, coll); !reflect.DeepEqual(got, []string{acme, acme2}) || coll["searchTerm"] != "Acm" {
			t.Fatal(got, coll)
		}
		coll = uiLookupResults(t, uiLookup(t, a, "Contact/AccountId?searchType=TypeAhead&q=Acm&pageSize=1"), "Account")
		if got := uiListIDs(t, coll); !reflect.DeepEqual(got, []string{acme}) || coll["nextPageToken"] != "2" {
			t.Fatal(got, coll)
		}
		coll = uiLookupResults(t, uiLookup(t, a, "Contact/AccountId?searchType=TypeAhead&q=Acm&pageSize=1&page=2"), "Account")
		if got := uiListIDs(t, coll); !reflect.DeepEqual(got, []string{acme2}) || coll["nextPageToken"] != nil || coll["previousPageToken"] != "1" {
			t.Fatal(got, coll)
		}
		// % and _ are matched literally: unescaped, A_m and A%e would match
		// Acme. LIKE ignores case, as in SOQL.
		for _, c := range []struct {
			q    string
			want []string
		}{{"A_m", []string{}}, {"A%25e", []string{}}, {"ACM", []string{acme, acme2}}} {
			if got := uiLookupIDs(t, a, "Contact/AccountId?searchType=TypeAhead&q="+c.q, "Account"); !reflect.DeepEqual(got, c.want) {
				t.Fatal(c.q, got)
			}
		}
	})
	t.Run("search", func(t *testing.T) {
		// The search index sees records created through REST within the
		// test, as TestFormulaFieldSearchAndBulk relies on.
		got := uiLookupIDs(t, a, "Contact/AccountId?searchType=Search&q=Ac", "Account")
		if !slices.Contains(got, acme) || !slices.Contains(got, acme2) || slices.Contains(got, bolt) {
			t.Fatal("implied wildcard", got)
		}
		// A word of one character is dropped, not refused (D100-41): "Acme b"
		// searches as "Acme"; a q of such words only finds nothing.
		got = uiLookupIDs(t, a, "Contact/AccountId?searchType=Search&q=Acme+b", "Account")
		if !slices.Contains(got, acme) || !slices.Contains(got, acme2) || slices.Contains(got, bolt) {
			t.Fatal("short word", got)
		}
		coll0 := uiLookupResults(t, uiLookup(t, a, "Contact/AccountId?searchType=Search&q=a+b"), "Account")
		if got := uiListIDs(t, coll0); len(got) != 0 || coll0["searchTerm"] != "a b" || coll0["nextPageToken"] != nil {
			t.Fatal("no word", coll0)
		}
		if got := uiLookupIDs(t, a, "Contact/AccountId?searchType=Search&q=Bolt", "Account"); !reflect.DeepEqual(got, []string{bolt}) {
			t.Fatal("name word", got)
		}
		coll := uiLookupResults(t, uiLookup(t, a, "Contact/AccountId?searchType=Search&q=Ac&pageSize=1"), "Account")
		first := uiListIDs(t, coll)
		if len(first) != 1 || coll["nextPageToken"] != "2" || coll["searchTerm"] != "Ac" {
			t.Fatal(coll)
		}
		// Page 2 skips page 1's row: Acme and Acme 2 are the only matches.
		coll = uiLookupResults(t, uiLookup(t, a, "Contact/AccountId?searchType=Search&q=Ac&pageSize=1&page=2"), "Account")
		second := uiListIDs(t, coll)
		if len(second) != 1 || second[0] == first[0] || coll["previousPageToken"] != "1" || coll["nextPageToken"] != nil {
			t.Fatal("page 2", first, coll)
		}
		if got := []string{first[0], second[0]}; !slices.Contains(got, acme) || !slices.Contains(got, acme2) {
			t.Fatal("pages", got)
		}
	})
	t.Run("not indexed", func(t *testing.T) {
		// D100-41: User is not searchable, so Search reads the name prefix;
		// search itself would refuse the object.
		code, res := a.query("SELECT Name FROM User WHERE Id = '" + a.user + "'")
		if code != 200 {
			t.Fatal(code, res)
		}
		rows := res.(map[string]any)["records"].([]any)
		name, _ := rows[0].(map[string]any)["Name"].(string)
		runes := []rune(name)
		if len(runes) < 2 {
			t.Fatal("user name", name)
		}
		q := url.QueryEscape(string(runes[:min(3, len(runes))]))
		if got := uiLookupIDs(t, a, "Account/OwnerId?searchType=Search&q="+q, "User"); !slices.Contains(got, a.user) {
			t.Fatal(name, got)
		}
		// There q is the name prefix as given, so a q of one-character words
		// is no refusal either.
		short := string(runes[:1]) + " " + string(runes[1:2])
		coll := uiLookupResults(t, uiLookup(t, a, "Account/OwnerId?searchType=Search&q="+url.QueryEscape(short)), "User")
		if coll["searchTerm"] != short {
			t.Fatal(short, coll)
		}
		if slices.Contains(uiListIDs(t, coll), a.user) != strings.HasPrefix(strings.ToLower(name), strings.ToLower(short)) {
			t.Fatal("name prefix as given", name, coll)
		}
	})
	t.Run("targets", func(t *testing.T) {
		// Both targets' name fields take LIKE and ORDER BY, so a TypeAhead
		// and a Search over the two-target field answer each target.
		for _, q := range []string{"", "?searchType=TypeAhead&q=Zzq", "?searchType=Search&q=Zzq"} {
			m := uiLookup(t, a, "Task/WhoId"+q)
			if got := slices.Sorted(maps.Keys(m["lookupResults"].(map[string]any))); !reflect.DeepEqual(got, []string{"Contact", "Lead"}) {
				t.Fatal(q, got)
			}
		}
		for _, name := range []string{"Contact", "contact"} {
			m := uiLookup(t, a, "Task/WhoId?targetApiName="+name)
			info := m["metadata"].(map[string]any)["WhoId"].(map[string]any)["targetInfo"].(map[string]any)
			if got := slices.Sorted(maps.Keys(m["lookupResults"].(map[string]any))); !reflect.DeepEqual(got, []string{"Contact"}) || len(info) != 1 || info["Contact"] == nil {
				t.Fatal(name, m)
			}
		}
		// D100-38: never the generic Name object, nor an object the field
		// doesn't point to.
		for _, name := range []string{"Name", "Opportunity", "NoSuch__c"} {
			code, body := a.do("POST", "ui-api/lookups/Task/WhoId?targetApiName="+name, "{}", false)
			wantFailure(t, name, code, body, 400, "ILLEGAL_QUERY_PARAMETER_VALUE")
		}
		// Account.ParentId points to Account itself.
		if got := uiLookupIDs(t, a, "Account/ParentId", "Account"); !reflect.DeepEqual(got, newest) {
			t.Fatal("ParentId", got)
		}
	})
	t.Run("shape", func(t *testing.T) {
		w := uiLookupSend(a, "POST", "contact/accountid", `{"sourceRecord":{"apiName":"Contact","fields":{"Id":null,"LastName":"x"}}}`)
		if w.Code != 200 || w.Header().Get("ETag") != "" {
			t.Fatal(w.Code, w.Header(), w.Body.String())
		}
		m := uiRelJSON(t, w.Body.String())
		want := map[string]any{"AccountId": map[string]any{
			"fieldApiName": "AccountId", "objectApiName": "Contact", "secondaryField": nil,
			"targetInfo": map[string]any{"Account": map[string]any{"advancedLookupInfo": nil, "errorMessages": []any{}, "fullSearchInfo": nil, "objectApiName": "Account", "suggestionsInfo": nil}},
		}}
		if !reflect.DeepEqual(m["metadata"], want) || len(m) != 2 {
			t.Fatal(m["metadata"], len(m))
		}
		coll := uiLookupResults(t, m, "Account")
		keys := []string{"count", "currentPageToken", "currentPageUrl", "fields", "listInfoETag", "listReference", "nextPageToken", "nextPageUrl", "optionalFields", "pageSize", "previousPageToken", "previousPageUrl", "records", "searchTerm", "sortBy", "where"}
		if got := slices.Sorted(maps.Keys(coll)); !reflect.DeepEqual(got, keys) || coll["count"] != float64(3) || coll["pageSize"] != float64(25) {
			t.Fatal(got, coll)
		}
		for _, names := range uiRelFieldNames(t, coll) {
			if !reflect.DeepEqual(names, []string{"Id", "Name"}) {
				t.Fatal("record fields", names)
			}
		}
	})
	t.Run("methods", func(t *testing.T) {
		// G100-06: no GET form.
		for _, method := range []string{"GET", "PATCH", "DELETE"} {
			code, body := a.do(method, "ui-api/lookups/Contact/AccountId", "", false)
			wantFailure(t, method, code, body, 405, "METHOD_NOT_ALLOWED")
		}
	})
	t.Run("refused", func(t *testing.T) {
		for _, c := range []struct{ query, body, code string }{
			{"?orderBy=Name", "{}", "ILLEGAL_QUERY_PARAMETER_VALUE"},
			{"?page=0", "{}", "ILLEGAL_QUERY_PARAMETER_VALUE"},
			{"?searchType=TypeAhead&q=Ac", "{}", "ILLEGAL_QUERY_PARAMETER_VALUE"},
			{"?bad=%zz", "{}", "ILLEGAL_QUERY_PARAMETER_VALUE"},
			{"", "", "JSON_PARSER_ERROR"},
			{"", `{"sourceRecord":{"fields":{}}}`, "INVALID_INPUT"},
		} {
			code, body := a.do("POST", "ui-api/lookups/Contact/AccountId"+c.query, c.body, false)
			wantFailure(t, c.query+" "+c.body, code, body, 400, c.code)
		}
	})
}
