package platform

import (
	"context"
	"encoding/json"
	"maps"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"

	"salescompel/internal/uiapi"
)

// uiRelRecords sends method ui-api/related-list-records/<path> as f.
func uiRelRecords(f readFixture, method, path, body string) (int, any) {
	f.t.Helper()
	return f.do(method, "ui-api/related-list-records/"+path, body, false)
}

// uiRelRecordsSend sends method ui-api/related-list-records/<path> as f and
// returns the recorder, for the headers and the body as sent.
func uiRelRecordsSend(f readFixture, method, path, body string) *httptest.ResponseRecorder {
	f.t.Helper()
	r := httptest.NewRequest(method, apiBase+"ui-api/related-list-records/"+path, strings.NewReader(body))
	r.Header.Set("Authorization", "Bearer "+f.token)
	w := httptest.NewRecorder()
	f.h.ServeHTTP(w, r)
	return w
}

// uiRelContacts creates one Contact of account per last name as user and
// returns their ids in the order given.
func uiRelContacts(t *testing.T, f writeFixture, user, account string, lastNames ...string) []string {
	t.Helper()
	ids := []string{}
	for _, name := range lastNames {
		ids = append(ids, mustCreate(t, f, user, "Contact", map[string]any{"AccountId": account, "LastName": name}))
	}
	return ids
}

// uiRelUnknown is a well-formed id of the object of id that names no record.
func uiRelUnknown(id string) string {
	base := id[:3] + "000000000001"
	return base + idChecksum(base)
}

// uiRelFieldNames is the sorted field names of each record of a collection.
func uiRelFieldNames(t *testing.T, m map[string]any) [][]string {
	t.Helper()
	out := [][]string{}
	for _, raw := range m["records"].([]any) {
		out = append(out, slices.Sorted(maps.Keys(uiFields(t, raw))))
	}
	return out
}

// uiRelJSON is the JSON object of a body as sent.
func uiRelJSON(t *testing.T, raw string) map[string]any {
	t.Helper()
	var m map[string]any
	if e := json.Unmarshal([]byte(raw), &m); e != nil {
		t.Fatal(raw, e)
	}
	return m
}

var uiRelTooMany = []any{map[string]any{"errorCode": "ILLEGAL_QUERY_PARAMETER_VALUE", "message": "Too many values in a query parameter"}}

func TestUIRelatedRecords(t *testing.T) {
	f := newWriteFixture(t)
	a := f.readFixture
	// The layout sorts Contacts by Name ascending; a Contact without a first
	// name is named by its last name.
	contacts := uiRelContacts(t, f, f.user, f.account, "Alpha", "Bravo", "Charlie")
	reversed := slices.Clone(contacts)
	slices.Reverse(reversed)
	base := f.account + "/Contacts"
	code, raw := uiRelated(a, "Account/Contacts")
	info := uiRelatedBody(t, "info", code, raw)
	code, raw = uiRecord(a, f.account, "fields=Account.Name")
	parent := uiRelatedBody(t, "parent record", code, raw)
	t.Run("collection", func(t *testing.T) {
		code, body := uiRelRecords(a, "GET", base+"?fields=Email,Contact.LastName", "")
		m := uiListBody(t, "GET", code, body)
		want := []string{"columnLabels", "count", "currentPageToken", "currentPageUrl", "fields", "listInfoETag", "listReference", "nextPageToken", "nextPageUrl", "optionalFields", "pageSize", "previousPageToken", "previousPageUrl", "records", "sortBy", "where"}
		if keys := slices.Sorted(maps.Keys(m)); !reflect.DeepEqual(keys, want) {
			t.Fatal(keys)
		}
		ref := map[string]any{"id": nil, "inContextOfRecordId": f.account, "listViewApiName": nil, "objectApiName": "Contact", "parentObjectApiName": "Account", "recordTypeId": parent["recordTypeId"], "relatedListId": "Contacts", "type": "relatedList"}
		if !reflect.DeepEqual(m["listReference"], ref) {
			t.Fatal(m["listReference"], ref)
		}
		if m["listInfoETag"] == nil || m["listInfoETag"] != info["eTag"] {
			t.Fatal("listInfoETag", m["listInfoETag"], info["eTag"])
		}
		// D100-11: a bare and a qualified name, echoed with the child in front.
		if !reflect.DeepEqual(m["fields"], []any{"Contact.Email", "Contact.LastName"}) || !reflect.DeepEqual(m["optionalFields"], []any{}) {
			t.Fatal(m["fields"], m["optionalFields"])
		}
		if m["count"] != float64(3) || m["pageSize"] != float64(50) || m["currentPageToken"] != "0" || m["nextPageToken"] != nil || m["previousPageToken"] != nil || m["where"] != nil || m["columnLabels"] != nil {
			t.Fatal(m)
		}
		// D100-34: no sortBy is the layout's sort, which the answer names.
		if !reflect.DeepEqual(m["sortBy"], []any{"Contact.Name"}) || !reflect.DeepEqual(uiListIDs(t, m), contacts) {
			t.Fatal(m["sortBy"], uiListIDs(t, m), contacts)
		}
		// D100-33: the layout's columns, then fields.
		columns := []string{"Email", "LastName", "Name", "Phone", "Title"}
		for _, names := range uiRelFieldNames(t, m) {
			if !slices.Equal(names, columns) {
				t.Fatal(names)
			}
		}
		rec := m["records"].([]any)[0].(map[string]any)
		if rec["apiName"] != "Contact" || uiFields(t, rec)["LastName"].(map[string]any)["value"] != "Alpha" {
			t.Fatal(rec)
		}
		code, body = uiRelRecords(a, "GET", base+"?fields=NoSuch__c", "")
		wantUIBody(t, "unknown field", code, body, 400, uiFieldRefused)
		code, body = uiRelRecords(a, "GET", base+"?optionalFields=NoSuch__c", "")
		uiListBody(t, "unknown optional field", code, body)
	})
	t.Run("sortBy", func(t *testing.T) {
		for _, c := range []struct {
			query string
			echo  []any
			want  []string
		}{
			{"sortBy=-LastName", []any{"-Contact.LastName"}, reversed},
			{"sortBy=-Contact.LastName,Title", []any{"-Contact.LastName", "Contact.Title"}, reversed},
			// One unknown name drops the whole sortBy: the layout's sort applies.
			{"sortBy=NoSuch__c", []any{"Contact.Name"}, contacts},
			{"sortBy=-LastName,NoSuch__c", []any{"Contact.Name"}, contacts},
		} {
			code, body := uiRelRecords(a, "GET", base+"?"+c.query, "")
			m := uiListBody(t, c.query, code, body)
			if ids := uiListIDs(t, m); !reflect.DeepEqual(ids, c.want) || !reflect.DeepEqual(m["sortBy"], c.echo) {
				t.Fatal(c.query, ids, m["sortBy"])
			}
		}
	})
	t.Run("paging", func(t *testing.T) {
		code, body := uiRelRecords(a, "GET", base+"?pageSize=2", "")
		m := uiListBody(t, "page 1", code, body)
		if m["count"] != float64(2) || m["nextPageToken"] != "2" || m["previousPageToken"] != nil || !reflect.DeepEqual(uiListIDs(t, m), contacts[:2]) {
			t.Fatal(m)
		}
		next, _ := m["nextPageUrl"].(string)
		if !strings.HasPrefix(next, apiBase+"ui-api/related-list-records/"+f.account+"/Contacts?") {
			t.Fatal(next)
		}
		code, body = uiRelRecords(a, "GET", base+"?pageSize=2&pageToken=2", "")
		m = uiListBody(t, "page 2", code, body)
		if m["count"] != float64(1) || m["nextPageToken"] != nil || m["previousPageToken"] != "0" || !reflect.DeepEqual(uiListIDs(t, m), contacts[2:]) {
			t.Fatal(m)
		}
	})
	t.Run("seam", func(t *testing.T) {
		// A smaller Paging through uiRelatedPage (D100-16): at offset 1 a row
		// follows, but the next page would start past MaxOffset 1.
		for _, c := range []struct {
			pg   uiapi.Paging
			next any
		}{{uiapi.Paging{Default: 1, Max: 1, MaxOffset: 1}, nil}, {uiapi.Paging{Default: 1, Max: 1, MaxOffset: 2}, "2"}} {
			var coll map[string]any
			err := as(t, f, f.user, func(s *Store, p Principal) error {
				ctx := context.Background()
				d := uiRelatedDescriber(p)
				parent, e := s.uiRelatedParentTx(ctx, p, d, f.account)
				if e != nil {
					return e
				}
				coll, e = s.uiRelatedPage(ctx, p, d, parent, "Contacts", uiapi.ListParams{Page: uiapi.Page{Size: 1, Offset: 1}}, c.pg)
				return e
			})
			if err != nil {
				t.Fatal(err)
			}
			m := jsonMap(t, coll)
			if m["count"] != float64(1) || m["nextPageToken"] != c.next || m["previousPageToken"] != "0" || !reflect.DeepEqual(uiListIDs(t, m), contacts[1:2]) {
				t.Fatal(c.pg, m)
			}
			if c.next == nil && m["nextPageUrl"] != nil {
				t.Fatal("next URL without a token", m)
			}
		}
	})
	t.Run("POST and columnLabels", func(t *testing.T) {
		labels := map[string]any{}
		for _, raw := range info["displayColumns"].([]any) {
			column := raw.(map[string]any)
			labels[column["fieldApiName"].(string)] = column["label"]
		}
		if len(labels) != 4 {
			t.Fatal("columns", labels)
		}
		w := uiRelRecordsSend(a, "POST", base, `{"includeColumnLabels":true,"fields":["LastName"]}`)
		if w.Code != 200 || w.Header().Get("ETag") != "" {
			t.Fatal(w.Code, w.Header(), w.Body.String())
		}
		m := uiRelJSON(t, w.Body.String())
		if !reflect.DeepEqual(m["columnLabels"], labels) || !reflect.DeepEqual(uiListIDs(t, m), contacts) || !reflect.DeepEqual(m["fields"], []any{"Contact.LastName"}) {
			t.Fatal(m["columnLabels"], labels, m["fields"])
		}
		// D100-35: includeColumnLabels is read from a POST body only.
		code, body := uiRelRecords(a, "GET", base+"?includeColumnLabels=true", "")
		if m := uiListBody(t, "GET labels", code, body); m["columnLabels"] != nil {
			t.Fatal(m["columnLabels"])
		}
		code, body = uiRelRecords(a, "POST", base, `{"sortBy":["-LastName"],"pageSize":1}`)
		if m := uiListBody(t, "POST sort", code, body); !reflect.DeepEqual(uiListIDs(t, m), reversed[:1]) || m["nextPageToken"] != "1" {
			t.Fatal(m)
		}
	})
	t.Run("child relationship not on the layout", func(t *testing.T) {
		// Quote.AccountId is set from the opportunity's account.
		d := opportunityData()
		d["AccountId"] = f.account
		opp := mustCreate(t, f, f.user, "Opportunity", d)
		quote := mustCreate(t, f, f.user, "Quote", map[string]any{"Name": "Proposal", "OpportunityId": opp})
		code, body := uiRelRecords(a, "GET", f.account+"/Quotes", "")
		m := uiListBody(t, "Quotes", code, body)
		if !reflect.DeepEqual(uiListIDs(t, m), []string{quote}) || !reflect.DeepEqual(uiRelFieldNames(t, m), [][]string{{"Name"}}) {
			t.Fatal(m)
		}
	})
	t.Run("etag and routes", func(t *testing.T) {
		uiETag(t, a, "related-list-records/"+base)
		for _, method := range []string{"PATCH", "DELETE", "PUT"} {
			code, body := uiRelRecords(a, method, base, "{}")
			wantFailure(t, method, code, body, 405, "METHOD_NOT_ALLOWED")
		}
		// D100-04: a malformed parent id answers Plan 99's 400, never echoed.
		malformed := []any{map[string]any{"errorCode": "ILLEGAL_QUERY_PARAMETER_VALUE", "message": "Invalid record ID"}}
		for _, raw := range []string{"001xyz", f.account + "," + f.account} {
			code, body := uiRelRecords(a, "GET", raw+"/Contacts", "")
			wantUIBody(t, raw, code, body, 400, malformed)
		}
		code, body := uiRelRecords(a, "GET", uiRelUnknown(f.account)+"/Contacts", "")
		wantUIBody(t, "unknown parent", code, body, 404, uiNotFound)
	})
	// D100-15: listReference.recordTypeId is the parent record's own record
	// type, also one other than the caller's default.
	t.Run("parent record type", func(t *testing.T) {
		rt := rtFixture(t, a, "Account", true, true, false)
		typed := mustCreate(t, f, f.user, "Account", map[string]any{"Name": "Typed parent", "RecordTypeId": rt})
		code, raw := uiRecord(a, typed, "fields=Account.Name")
		if got := uiRelatedBody(t, "typed record", code, raw)["recordTypeId"]; got != rt {
			t.Fatal("records/{id}", got, rt)
		}
		code, body := uiRelRecords(a, "GET", typed+"/Contacts", "")
		if ref := uiMap(uiListBody(t, "typed parent", code, body)["listReference"]); ref["recordTypeId"] != rt {
			t.Fatal(ref, rt)
		}
	})
	// A relative name of seven segments passes the grammar but is one hop
	// too many once Contact is in front (D100-11): it is refused after the
	// parent read and fails a batch whole (GET 400, POST INVALID_INPUT).
	t.Run("one hop too many", func(t *testing.T) {
		const deep = "A.B.C.D.E.F.G"
		for _, q := range []string{"fields=" + deep, "sortBy=" + deep} {
			code, body := uiRelRecords(a, "GET", base+"?"+q, "")
			wantUIBody(t, "GET "+q, code, body, 400, uiRelTooMany)
			code, body = uiRelRecords(a, "GET", "batch/"+f.account+"/Contacts,Contacts?"+q, "")
			wantUIBody(t, "GET batch "+q, code, body, 400, uiRelTooMany)
		}
		// The limit is met once a list is found: unknown lists answer 404 entries.
		code, body := uiRelRecords(a, "GET", "batch/"+f.account+"/NoSuch,NoSuch?fields="+deep, "")
		if statuses, _ := uiRelatedStatuses(t, uiRelatedBody(t, "unknown lists", code, body)); !slices.Equal(statuses, []int{404, 404}) {
			t.Fatal(statuses)
		}
		code, body = uiRelRecords(a, "GET", "batch/"+f.account+"/NoSuch,Contacts?fields="+deep, "")
		wantUIBody(t, "unknown, then found", code, body, 400, uiRelTooMany)
		// A name starting with Contact is taken as it is for Contacts (seven
		// segments, a field refusal of its entry alone) and is one hop too
		// many for Opportunities, where Opportunity goes in front.
		const contactDeep = "Contact.A.B.C.D.E.F"
		code, body = uiRelRecords(a, "GET", "batch/"+f.account+"/Contacts,NoSuch?fields="+contactDeep, "")
		statuses, results := uiRelatedStatuses(t, uiRelatedBody(t, "within the limit for Contacts", code, body))
		if !slices.Equal(statuses, []int{400, 404}) || !reflect.DeepEqual(uiMap(results[0])["result"], uiFieldRefused) {
			t.Fatal(statuses, results)
		}
		code, body = uiRelRecords(a, "GET", "batch/"+f.account+"/Contacts,Opportunities?fields="+contactDeep, "")
		wantUIBody(t, "too many for Opportunities", code, body, 400, uiRelTooMany)
		code, body = uiRelRecords(a, "POST", "batch/"+f.account, `{"relatedListParameters":[{"relatedListId":"NoSuch","fields":["`+deep+`"]}]}`)
		if statuses, _ := uiRelatedStatuses(t, uiRelatedBody(t, "POST unknown list", code, body)); !slices.Equal(statuses, []int{404}) {
			t.Fatal(statuses)
		}
		code, body = uiRelRecords(a, "POST", base, `{"fields":["`+deep+`"]}`)
		wantFailure(t, "POST", code, body, 400, "INVALID_INPUT")
		code, body = uiRelRecords(a, "POST", "batch/"+f.account, `{"relatedListParameters":[{"relatedListId":"Contacts","fields":["`+deep+`"]}]}`)
		wantFailure(t, "POST batch", code, body, 400, "INVALID_INPUT")
	})
	// Last, since it hides a field for the tenant: a layout column the caller
	// can't read is absent from every record, the other columns stay
	// (Security 5).
	// Read as a Standard User, whom field-level security binds (as Task 9's
	// hidden-column test reads).
	t.Run("hidden column", func(t *testing.T) {
		user := f.newUser("ui-related-hidden-column", "Standard User")
		phone := func(what string) bool {
			t.Helper()
			code, body := uiRelRecords(user, "GET", base, "")
			recs, _ := uiListBody(t, what, code, body)["records"].([]any)
			if len(recs) != len(contacts) {
				t.Fatal(what, recs)
			}
			seen := false
			for _, raw := range recs {
				fields := uiMap(uiMap(raw)["fields"])
				if fields["Name"] == nil {
					t.Fatalf("%s: fields %v", what, fields)
				}
				_, has := fields["Phone"]
				seen = seen || has
			}
			return seen
		}
		if !phone("before") {
			t.Fatal("Phone is not a column before it is hidden")
		}
		uiHideField(t, a, "Contact.Phone")
		if phone("after") {
			t.Fatal("hidden Phone in the records")
		}
	})
}

func TestUIRelatedRecordsBatch(t *testing.T) {
	f := newWriteFixture(t)
	a := f.readFixture
	contacts := uiRelContacts(t, f, f.user, f.account, "Alpha", "Bravo", "Charlie")
	unknown := uiRelUnknown(f.account)
	illegal := []any{map[string]any{"errorCode": "ILLEGAL_QUERY_PARAMETER_VALUE", "message": "Invalid query parameter value"}}
	t.Run("GET", func(t *testing.T) {
		code, body := uiRelRecords(a, "GET", "batch/"+f.account+"/Contacts,Opportunities", "")
		statuses, results := uiRelatedStatuses(t, uiRelatedBody(t, "batch", code, body))
		if !slices.Equal(statuses, []int{200, 200}) {
			t.Fatal(statuses)
		}
		// pageSize is the total, 50 by default, shared out in request order;
		// the first entry is the one-list answer with its share.
		code, one := uiRelRecords(a, "GET", f.account+"/Contacts?pageSize=25", "")
		if first := uiMap(results[0])["result"]; code != 200 || !reflect.DeepEqual(first, one) || !reflect.DeepEqual(uiListIDs(t, uiMap(first)), contacts) {
			t.Fatal(first, one)
		}
		if ref := uiMap(uiMap(uiMap(results[1])["result"])["listReference"]); ref["objectApiName"] != "Opportunity" || ref["relatedListId"] != "Opportunities" {
			t.Fatal(ref)
		}
		code, body = uiRelRecords(a, "GET", "batch/"+f.account+"/Contacts,Opportunities?pageSize=3", "")
		_, results = uiRelatedStatuses(t, uiRelatedBody(t, "pageSize=3", code, body))
		if uiMap(uiMap(results[0])["result"])["pageSize"] != float64(2) || uiMap(uiMap(results[1])["result"])["pageSize"] != float64(1) {
			t.Fatal(results)
		}
		// pageToken is checked but not used on a batch: every list starts at
		// its first row.
		code, body = uiRelRecords(a, "GET", "batch/"+f.account+"/Contacts?pageToken=2&pageSize=1", "")
		_, results = uiRelatedStatuses(t, uiRelatedBody(t, "pageToken", code, body))
		if m := uiMap(uiMap(results[0])["result"]); m["currentPageToken"] != "0" || !reflect.DeepEqual(uiListIDs(t, m), contacts[:1]) {
			t.Fatal(m)
		}
		// pageSize=3 over three lists is 1 row each (3/3, remainder 0), so the
		// repeated Contacts asks the same twice; the default 50 would give 17,
		// 17 and 16.
		code, body = uiRelRecords(a, "GET", "batch/"+f.account+"/Contacts,NoSuch,Contacts?pageSize=3", "")
		statuses, results = uiRelatedStatuses(t, uiRelatedBody(t, "one unknown", code, body))
		if !slices.Equal(statuses, []int{200, 404, 200}) || !reflect.DeepEqual(uiMap(results[1])["result"], uiNotFound) || !reflect.DeepEqual(results[0], results[2]) {
			t.Fatal(statuses, results)
		}
		// A field refusal fails its entry alone: Opportunity has no Email.
		code, body = uiRelRecords(a, "GET", "batch/"+f.account+"/Contacts,Opportunities?fields=Email", "")
		statuses, results = uiRelatedStatuses(t, uiRelatedBody(t, "field refusal", code, body))
		if !slices.Equal(statuses, []int{200, 400}) || !reflect.DeepEqual(uiMap(results[1])["result"], uiFieldRefused) {
			t.Fatal(statuses, results)
		}
		// Refused before anything is read: the unknown parent would answer 404.
		for _, c := range []struct {
			path string
			want []any
		}{
			{"Contacts,Opportunities?pageSize=1", illegal},
			{strings.Repeat("Contacts,", 20) + "Contacts", uiRelTooMany},
			{"Contacts?where=x", illegal},
			{"Contacts?pageToken=abc", illegal},
			// 501 names shared by two lists are 1,002 entries over the batch.
			{"Contacts,Opportunities?fields=" + strings.Repeat("Name,", 500) + "Name", uiRelTooMany},
			{"Contacts,,Opportunities", illegal},
		} {
			code, body = uiRelRecords(a, "GET", "batch/"+unknown+"/"+c.path, "")
			wantUIBody(t, c.path, code, body, 400, c.want)
		}
		code, body = uiRelRecords(a, "GET", "batch/"+unknown+"/Contacts", "")
		wantUIBody(t, "unknown parent", code, body, 404, uiNotFound)
		uiETag(t, a, "related-list-records/batch/"+f.account+"/Contacts,Opportunities")
		code, body = uiRelRecords(a, "POST", "batch/"+f.account+"/Contacts", "{}")
		wantFailure(t, "POST on the GET batch", code, body, 405, "METHOD_NOT_ALLOWED")
	})
	t.Run("POST", func(t *testing.T) {
		body := `{"relatedListParameters":[{"relatedListId":"Contacts","pageSize":1},{"relatedListId":"NoSuch"},{"relatedListId":"Opportunities","fields":["Name"]}]}`
		w := uiRelRecordsSend(a, "POST", "batch/"+f.account, body)
		if w.Code != 200 || w.Header().Get("ETag") != "" {
			t.Fatal(w.Code, w.Header(), w.Body.String())
		}
		statuses, results := uiRelatedStatuses(t, uiRelJSON(t, w.Body.String()))
		if !slices.Equal(statuses, []int{200, 404, 200}) || !reflect.DeepEqual(uiMap(results[1])["result"], uiNotFound) {
			t.Fatal(statuses, results)
		}
		first, third := uiMap(uiMap(results[0])["result"]), uiMap(uiMap(results[2])["result"])
		if first["pageSize"] != float64(1) || !reflect.DeepEqual(uiListIDs(t, first), contacts[:1]) || third["pageSize"] != float64(50) || !reflect.DeepEqual(third["fields"], []any{"Opportunity.Name"}) {
			t.Fatal(first, third)
		}
		entry := func(member string) string { return `{"relatedListId":"Contacts"` + member + `}` }
		batch := func(entries ...string) string {
			return `{"relatedListParameters":[` + strings.Join(entries, ",") + `]}`
		}
		code, out := uiRelRecords(a, "POST", "batch/"+unknown, batch(entry("")))
		wantUIBody(t, "unknown parent", code, out, 404, uiNotFound)
		// A refused name in fields fails its entry alone; in optionalFields it is left out.
		code, out = uiRelRecords(a, "POST", "batch/"+f.account, batch(entry(`,"fields":["NoSuch__c"]`), entry(`,"optionalFields":["NoSuch__c"]`)))
		statuses, results = uiRelatedStatuses(t, uiRelatedBody(t, "field refusal", code, out))
		if !slices.Equal(statuses, []int{400, 200}) || !reflect.DeepEqual(uiMap(results[0])["result"], uiFieldRefused) {
			t.Fatal(statuses, results)
		}
		names := `["` + strings.Join(slices.Repeat([]string{"Name"}, 501), `","`) + `"]`
		// D100-47: the totals, checked before anything is read.
		for what, b := range map[string]string{
			"2000 rows":  batch(entry(`,"pageSize":1000`), entry(`,"pageSize":1000`)),
			"1002 names": batch(entry(`,"fields":`+names), entry(`,"optionalFields":`+names)),
			"21 entries": batch(slices.Repeat([]string{entry("")}, 21)...),
		} {
			code, out := uiRelRecords(a, "POST", "batch/"+unknown, b)
			wantFailure(t, what, code, out, 400, "INVALID_INPUT")
		}
		code, out = uiRelRecords(a, "POST", "batch/"+f.account, batch(entry(`,"pageSize":1000`), entry(`,"pageSize":999`)))
		if statuses, _ := uiRelatedStatuses(t, uiRelatedBody(t, "1999 rows", code, out)); !slices.Equal(statuses, []int{200, 200}) {
			t.Fatal(statuses)
		}
		code, out = uiRelRecords(a, "GET", "batch/"+f.account, "")
		wantFailure(t, "GET on the POST batch", code, out, 405, "METHOD_NOT_ALLOWED")
	})
}

// TestUIListRefusedOptionsRelated: where, searchTerm and too many sortBy
// names answer 400 on every related-list-records form (D100-46, D100-47).
func TestUIListRefusedOptionsRelated(t *testing.T) {
	f := newReadFixture(t)
	one := f.account + "/Contacts"
	// A malformed pageToken is refused on a batch too, which does not use it.
	for _, q := range []string{"where=x", "where=", "searchTerm=x", "sortBy=A,B,C,D,E,F", "pageSize=2000", "pageSize=0", "pageToken=2001", "pageToken=abc", "pageToken=-1", "%zz"} {
		code, body := uiRelRecords(f, "GET", one+"?"+q, "")
		wantFailure(t, "GET ?"+q, code, body, 400, "ILLEGAL_QUERY_PARAMETER_VALUE")
		code, body = uiRelRecords(f, "GET", "batch/"+one+"?"+q, "")
		wantFailure(t, "GET batch ?"+q, code, body, 400, "ILLEGAL_QUERY_PARAMETER_VALUE")
	}
	// The related lists' page size: up to 1,999 (D100-17).
	code, body := uiRelRecords(f, "GET", one+"?pageSize=1999&sortBy=A,B,C,D,E", "")
	uiListBody(t, "pageSize=1999, five sortBy names", code, body)
	for _, b := range []string{`{"where":"x"}`, `{"searchTerm":"x"}`, `{"sortBy":["A","B","C","D","E","F"]}`, `{"pageSize":2000}`, `{"relatedListId":"Contacts"}`} {
		code, body := uiRelRecords(f, "POST", one, b)
		wantFailure(t, "POST "+b, code, body, 400, "INVALID_INPUT")
	}
	for _, q := range []string{"where=x", "searchTerm=x", "where=a;b"} {
		code, body := uiRelRecords(f, "POST", one+"?"+q, "{}")
		wantFailure(t, "POST ?"+q, code, body, 400, "ILLEGAL_QUERY_PARAMETER_VALUE")
		code, body = uiRelRecords(f, "POST", "batch/"+f.account+"?"+q, `{"relatedListParameters":[{"relatedListId":"Contacts"}]}`)
		wantFailure(t, "POST batch ?"+q, code, body, 400, "ILLEGAL_QUERY_PARAMETER_VALUE")
	}
	code, body = uiRelRecords(f, "POST", "batch/"+f.account, `{"relatedListParameters":[{"relatedListId":"Contacts","where":"x"}]}`)
	wantFailure(t, "POST batch where", code, body, 400, "INVALID_INPUT")
	code, body = uiRelRecords(f, "POST", one, `{"fields":`)
	wantFailure(t, "malformed JSON", code, body, 400, "JSON_PARSER_ERROR")
}
