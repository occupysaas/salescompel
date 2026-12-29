package platform

import (
	"bytes"
	"context"
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	"salescompel/internal/layout"
	"salescompel/internal/metadata"
	"salescompel/internal/records"
)

// uiRelated reads ui-api/related-list-info/<path> as f.
func uiRelated(f readFixture, path string) (int, any) {
	f.t.Helper()
	return f.do("GET", "ui-api/related-list-info/"+path, "", false)
}

// uiRelatedRaw reads ui-api/related-list-info/<path> as f and returns the
// status and the body as sent, to compare answers byte for byte.
func uiRelatedRaw(f readFixture, path string) (int, string) {
	f.t.Helper()
	w := uiGet(f, "related-list-info/"+path)
	return w.Code, w.Body.String()
}

// uiRelatedBody is the body of an answer that must be 200.
func uiRelatedBody(t *testing.T, what string, code int, body any) map[string]any {
	t.Helper()
	m, ok := body.(map[string]any)
	if code != 200 || !ok {
		t.Fatalf("%s: %d %v", what, code, body)
	}
	return m
}

// uiRelatedIDs is the relatedListId of each entry of a summary collection.
func uiRelatedIDs(t *testing.T, m map[string]any) []string {
	t.Helper()
	lists, ok := m["relatedLists"].([]any)
	if !ok {
		t.Fatalf("no relatedLists: %v", m)
	}
	ids := []string{}
	for _, l := range lists {
		id, _ := uiMap(l)["relatedListId"].(string)
		ids = append(ids, id)
	}
	return ids
}

// uiRelatedColumns is the fieldApiName of each displayColumns entry.
func uiRelatedColumns(t *testing.T, m map[string]any) []string {
	t.Helper()
	columns, ok := m["displayColumns"].([]any)
	if !ok {
		t.Fatalf("no displayColumns: %v", m)
	}
	names := []string{}
	for _, c := range columns {
		name, _ := uiMap(c)["fieldApiName"].(string)
		names = append(names, name)
	}
	return names
}

// uiRelatedStatuses is the statusCode of each entry of a batch answer.
func uiRelatedStatuses(t *testing.T, m map[string]any) ([]int, []any) {
	t.Helper()
	results, ok := m["results"].([]any)
	if !ok {
		t.Fatalf("no results: %v", m)
	}
	statuses := []int{}
	for _, r := range results {
		code, _ := uiMap(r)["statusCode"].(float64)
		statuses = append(statuses, int(code))
	}
	return statuses, results
}

// uiHideField takes the read of field ("Object.Field") from every profile
// of f's tenant and bumps the permission revision, as a setup write would.
func uiHideField(t *testing.T, f readFixture, field string) {
	t.Helper()
	ctx := context.Background()
	tag, e := f.s.pool.Exec(ctx, `UPDATE sc_setup.field_permissions SET permissions_read=false,permissions_edit=false WHERE tenant_id=$1 AND field=$2`, f.tenant, field)
	if e != nil || tag.RowsAffected() == 0 {
		t.Fatalf("hide %s: %v, %d rows", field, e, tag.RowsAffected())
	}
	if _, e = f.s.pool.Exec(ctx, `UPDATE sc_setup.revisions SET revision=revision+1 WHERE tenant_id=$1`, f.tenant); e != nil {
		t.Fatal(e)
	}
}

// uiETag checks that GET ui-api/<path> as f sends an ETag and answers 304 to
// a matching If-None-Match.
func uiETag(t *testing.T, f readFixture, path string) {
	t.Helper()
	w := uiGet(f, path)
	tag := w.Header().Get("ETag")
	if w.Code != 200 || tag == "" {
		t.Fatal(path, w.Code, w.Header())
	}
	if again := uiGet(f, path, "If-None-Match", tag); again.Code != 304 || again.Body.Len() != 0 {
		t.Fatal(path, again.Code, again.Body.String())
	}
}

func TestUIRelatedListInfo(t *testing.T) {
	f := newWriteFixture(t)
	a := f.readFixture
	malformed := []any{map[string]any{"errorCode": "ILLEGAL_QUERY_PARAMETER_VALUE", "message": "Invalid record ID"}}
	illegal := []any{map[string]any{"errorCode": "ILLEGAL_QUERY_PARAMETER_VALUE", "message": "Invalid query parameter value"}}
	tooMany := []any{map[string]any{"errorCode": "ILLEGAL_QUERY_PARAMETER_VALUE", "message": "Too many values in a query parameter"}}
	t.Run("summary", func(t *testing.T) {
		code, body := uiRelated(a, "Account")
		m := uiRelatedBody(t, "summary", code, body)
		code, describe := a.do("GET", "sobjects/Account/describe/layouts", "", false)
		layouts, _ := uiMap(describe)["layouts"].([]any)
		if code != 200 || len(layouts) == 0 {
			t.Fatal("describe layouts", code, describe)
		}
		want := []string{}
		lists, _ := uiMap(layouts[0])["relatedLists"].([]any)
		for _, l := range lists {
			name, _ := uiMap(l)["name"].(string)
			want = append(want, name)
		}
		ids := uiRelatedIDs(t, m)
		if len(want) == 0 || !slices.Equal(ids, want) {
			t.Fatalf("relatedListIds %v, describe layouts %v", ids, want)
		}
		if m["parentObjectApiName"] != "Account" || m["parentRecordTypeId"] != metadata.MasterRecordTypeID {
			t.Fatal(m["parentObjectApiName"], m["parentRecordTypeId"])
		}
		// D100-48: the summary lists no columns, so it ignores
		// restrictColumnsToLayout, also a value that is not a flag.
		_, plain := uiRelatedRaw(a, "Account")
		for _, q := range []string{"restrictColumnsToLayout=false", "restrictColumnsToLayout=yes"} {
			if code, got := uiRelatedRaw(a, "Account?"+q); code != 200 || got != plain {
				t.Fatalf("%s: %d %s, want %s", q, code, got, plain)
			}
		}
		// The seeded Account layout stores its own label for ChildAccounts
		// (layout.DefaultBody); the entry must be there and carry it.
		labels := map[string]any{}
		for _, l := range m["relatedLists"].([]any) {
			entry := uiMap(l)
			labels[entry["relatedListId"].(string)] = entry["label"]
		}
		if got, ok := labels["ChildAccounts"]; !ok || got != "Child Accounts" {
			t.Fatal("ChildAccounts label", got, ok, labels)
		}
		rt := rtFixture(t, a, "Account", true, true, false)
		for _, id := range []string{rt, rt[:15]} {
			code, body := uiRelated(a, "Account?recordTypeId="+id)
			if m := uiRelatedBody(t, id, code, body); m["parentRecordTypeId"] != rt {
				t.Fatal(id, m["parentRecordTypeId"])
			}
		}
		unknown := "012000000000001" + idChecksum("012000000000001")
		code, body = uiRelated(a, "Account?recordTypeId="+unknown)
		wantUIBody(t, "unknown record type", code, body, 404, uiNotFound)
		for _, q := range []string{"recordTypeId=012abc", "recordTypeId="} {
			code, body = uiRelated(a, "Account?"+q)
			wantUIBody(t, q, code, body, 400, malformed)
		}
		for _, q := range []string{"recordTypeId=" + rt + "&recordTypeId=" + rt, "%zz"} {
			code, body = uiRelated(a, "Account?"+q)
			wantUIBody(t, q, code, body, 400, illegal)
		}
		code, body = uiRelated(a, "NoSuch__c")
		wantUIBody(t, "unknown object", code, body, 404, uiNotFound)
		uiETag(t, a, "related-list-info/Account")
		if code, _ := a.do("POST", "ui-api/related-list-info/Account", "{}", false); code != 405 {
			t.Fatal("POST", code)
		}
	})
	t.Run("one", func(t *testing.T) {
		code, body := uiRelated(a, "Account/Contacts")
		m := uiRelatedBody(t, "Account/Contacts", code, body)
		if got := uiRelatedColumns(t, m); !slices.Equal(got, []string{"Name", "Title", "Email", "Phone"}) {
			t.Fatal("columns", got)
		}
		order, _ := m["orderedByInfo"].([]any)
		if len(order) != 1 || uiMap(order[0])["fieldApiName"] != "Name" || uiMap(order[0])["isAscending"] != true {
			t.Fatal("orderedByInfo", order)
		}
		code, body = uiRelated(a, "Opportunity/OpportunityHistories")
		order, _ = uiRelatedBody(t, "OpportunityHistories", code, body)["orderedByInfo"].([]any)
		if len(order) != 1 || uiMap(order[0])["fieldApiName"] != "CreatedDate" || uiMap(order[0])["isAscending"] != false {
			t.Fatal("orderedByInfo", order)
		}
		code, body = uiRelated(a, "Account/Contacts?fields=Title,Contact.Email")
		if m := uiRelatedBody(t, "fields", code, body); !reflect.DeepEqual(m["fields"], []any{"Contact.Title", "Contact.Email"}) {
			t.Fatal("fields", m["fields"])
		}
		code, body = uiRelated(a, "Account/Contacts?fields=NoSuch__c")
		wantUIBody(t, "unknown field", code, body, 400, uiFieldRefused)
		for _, q := range []string{"optionalFields=NoSuch__c", "restrictColumnsToLayout=true", "pageSize=abc"} {
			code, body = uiRelated(a, "Account/Contacts?"+q)
			uiRelatedBody(t, q, code, body)
		}
		for _, q := range []string{"restrictColumnsToLayout=false", "%zz"} {
			code, body = uiRelated(a, "Account/Contacts?"+q)
			wantUIBody(t, q, code, body, 400, illegal)
		}
		for _, path := range []string{"Account/contacts", "Account/NoSuch", "NoSuch__c/Contacts"} {
			code, body = uiRelated(a, path)
			wantUIBody(t, path, code, body, 404, uiNotFound)
		}
		// A child relationship not on the layout: its name field is its only
		// column, and the summary does not list it (D100-28).
		code, body = uiRelated(a, "Account/Quotes")
		if got := uiRelatedColumns(t, uiRelatedBody(t, "Quotes", code, body)); !slices.Equal(got, []string{"Name"}) {
			t.Fatal("Quotes columns", got)
		}
		code, body = uiRelated(a, "Account")
		if ids := uiRelatedIDs(t, uiRelatedBody(t, "summary", code, body)); slices.Contains(ids, "Quotes") {
			t.Fatal("summary lists Quotes", ids)
		}
		uiETag(t, a, "related-list-info/Account/Contacts")
		for _, method := range []string{"PATCH", "POST"} {
			if code, _ := a.do(method, "ui-api/related-list-info/Account/Contacts", "{}", false); code != 405 {
				t.Fatal(method, code)
			}
		}
	})
	t.Run("batch", func(t *testing.T) {
		code, body := uiRelated(a, "batch/Account/Contacts,NoSuch,Opportunities,Contacts")
		statuses, results := uiRelatedStatuses(t, uiRelatedBody(t, "batch", code, body))
		if !slices.Equal(statuses, []int{200, 404, 200, 200}) {
			t.Fatal("statuses", statuses)
		}
		_, one := uiRelated(a, "Account/Contacts")
		if !reflect.DeepEqual(uiMap(results[0])["result"], one) || !reflect.DeepEqual(uiMap(results[3])["result"], one) {
			t.Fatal("entry differs from the one-list answer", results[0], one)
		}
		if !reflect.DeepEqual(uiMap(results[1])["result"], uiNotFound) {
			t.Fatal("not-found entry", results[1])
		}
		code, body = uiRelated(a, "batch/Account/"+strings.Repeat("Contacts,", 20)+"Contacts")
		wantUIBody(t, "21 names", code, body, 400, tooMany)
		// The router drops a trailing slash, so batch/Account/ is the
		// unserved batch/Account, which keeps REST's 404.
		for _, path := range []string{"batch/Account/", "batch/Account"} {
			code, body = uiRelated(a, path)
			if code != 404 || !strings.Contains(stringJSON(body), "Resource not implemented") {
				t.Fatal(path, code, body)
			}
		}
		code, body = uiRelated(a, "batch/Account/Contacts?restrictColumnsToLayout=true")
		uiRelatedBody(t, "restrictColumnsToLayout=true", code, body)
		for _, path := range []string{"batch/Account/Contacts,,Opportunities", "batch/Account/,Contacts", "batch/Account/Contacts?recordTypeId=", "batch/Account/Contacts?%zz",
			"batch/Account/Contacts?restrictColumnsToLayout=false", "batch/Account/Contacts?restrictColumnsToLayout=yes"} {
			code, body = uiRelated(a, path)
			if path == "batch/Account/Contacts?recordTypeId=" {
				wantUIBody(t, path, code, body, 400, malformed)
				continue
			}
			wantUIBody(t, path, code, body, 400, illegal)
		}
		code, body = uiRelated(a, "batch/NoSuch__c/Contacts")
		wantUIBody(t, "unknown parent", code, body, 404, uiNotFound)
		uiETag(t, a, "related-list-info/batch/Account/Contacts,Opportunities")
		if code, _ := a.do("POST", "ui-api/related-list-info/batch/Account/Contacts", "{}", false); code != 405 {
			t.Fatal("POST", code)
		}
	})
}

// TestUIRelatedHiddenLooksMissing: a related list the caller can't see
// answers byte for byte as one that doesn't exist (D100-03, D100-27).
func TestUIRelatedHiddenLooksMissing(t *testing.T) {
	f := newWriteFixture(t)
	other := f.newUser("ui-related-hidden", "Standard User")
	for _, path := range []string{"Account/Contacts", "Account/Opportunities"} {
		code, body := uiRelated(other, path)
		if got := uiRelatedColumns(t, uiRelatedBody(t, "baseline "+path, code, body)); !slices.Contains(got, "Name") {
			t.Fatal("baseline columns", path, got)
		}
	}
	code, unknown := uiRelatedRaw(other, "Account/NoSuch")
	if code != 404 {
		t.Fatal("unknown list", code, unknown)
	}
	missing := func(t *testing.T, path string) {
		t.Helper()
		if code, raw := uiRelatedRaw(other, path); code != 404 || raw != unknown {
			t.Fatalf("%s: %d %s, want 404 %s", path, code, raw, unknown)
		}
	}
	summary := func(t *testing.T) []string {
		t.Helper()
		code, body := uiRelated(other, "Account")
		return uiRelatedIDs(t, uiRelatedBody(t, "summary", code, body))
	}
	// batchOf is the statuses of a batch; every 404 entry must be, byte for
	// byte, the entry an unknown list gets.
	batchOf := func(t *testing.T, names string) []int {
		t.Helper()
		entries := func(names string) []json.RawMessage {
			t.Helper()
			code, raw := uiRelatedRaw(other, "batch/Account/"+names)
			var m struct {
				Results []json.RawMessage `json:"results"`
			}
			if e := json.Unmarshal([]byte(raw), &m); code != 200 || e != nil {
				t.Fatalf("%s: %d %s %v", names, code, raw, e)
			}
			return m.Results
		}
		unknown := entries("NoSuch")[0]
		var statuses []int
		for _, entry := range entries(names) {
			var head struct {
				StatusCode int `json:"statusCode"`
			}
			if e := json.Unmarshal(entry, &head); e != nil {
				t.Fatal(e)
			}
			if head.StatusCode == 404 && !bytes.Equal(entry, unknown) {
				t.Fatalf("%s: entry %s, want %s", names, entry, unknown)
			}
			statuses = append(statuses, head.StatusCode)
		}
		return statuses
	}
	t.Run("hidden column", func(t *testing.T) {
		uiHideField(t, f.readFixture, "Contact.Phone")
		code, body := uiRelated(other, "Account/Contacts")
		if got := uiRelatedColumns(t, uiRelatedBody(t, "Phone hidden", code, body)); slices.Contains(got, "Phone") || !slices.Contains(got, "Name") {
			t.Fatal("columns", got)
		}
	})
	t.Run("placed list, every column hidden", func(t *testing.T) {
		// The Account layout places Contacts with Email as its only column.
		// With Email hidden ForCaller leaves the list out; though Contact's
		// Name is readable, it is not served as a child relationship either
		// (D100-27): it answers as an unknown one. The default layout comes
		// back at the end for the subtests after this one.
		setAccountLayout := func(body layout.Body) {
			t.Helper()
			raw, e := json.Marshal(body)
			if e != nil {
				t.Fatal(e)
			}
			if _, e := f.s.SetLayout(context.Background(), f.tenant, "Account", "Account Layout", raw); e != nil {
				t.Fatal(e)
			}
		}
		body := layout.DefaultBody("Account")
		for i := range body.Related {
			if body.Related[i].Relationship == "Contacts" {
				body.Related[i].Columns, body.Related[i].Sort = []string{"Email"}, "Email"
			}
		}
		setAccountLayout(body)
		defer setAccountLayout(layout.DefaultBody("Account"))
		code, raw := uiRelated(other, "Account/Contacts")
		if got := uiRelatedColumns(t, uiRelatedBody(t, "Email only", code, raw)); !slices.Equal(got, []string{"Email"}) {
			t.Fatal("columns", got)
		}
		uiHideField(t, f.readFixture, "Contact.Email")
		missing(t, "Account/Contacts")
		if ids := summary(t); slices.Contains(ids, "Contacts") {
			t.Fatal("summary", ids)
		}
		if got := batchOf(t, "Contacts,NoSuch"); !slices.Equal(got, []int{404, 404}) {
			t.Fatal("batch", got)
		}
	})
	t.Run("hidden reference field", func(t *testing.T) {
		uiHideField(t, f.readFixture, "Opportunity.AccountId")
		missing(t, "Account/Opportunities")
		if ids := summary(t); slices.Contains(ids, "Opportunities") || !slices.Contains(ids, "Contacts") {
			t.Fatal("summary", ids)
		}
		if got := batchOf(t, "Opportunities,NoSuch,Contacts"); !slices.Equal(got, []int{404, 404, 200}) {
			t.Fatal("batch", got)
		}
	})
	t.Run("hidden child object", func(t *testing.T) {
		f.revoke("Standard User", "Contact")
		missing(t, "Account/Contacts")
		if ids := summary(t); slices.Contains(ids, "Contacts") {
			t.Fatal("summary", ids)
		}
		if got := batchOf(t, "Contacts,NoSuch"); !slices.Equal(got, []int{404, 404}) {
			t.Fatal("batch", got)
		}
	})
	t.Run("hidden parent", func(t *testing.T) {
		f.revoke("Standard User", "Account")
		// The parent is checked before the record type (D100-04): a hidden
		// parent answers 404 whatever recordTypeId is, as an unknown one.
		var pairs [][2]string
		for _, q := range []string{"", "?recordTypeId=012abc", "?recordTypeId="} {
			pairs = append(pairs, [2]string{"Account" + q, "NoSuch__c" + q}, [2]string{"Account/Contacts" + q, "NoSuch__c/Contacts" + q}, [2]string{"batch/Account/Contacts" + q, "batch/NoSuch__c/Contacts" + q})
		}
		for _, pair := range pairs {
			hiddenCode, hidden := uiRelatedRaw(other, pair[0])
			unknownCode, unknownBody := uiRelatedRaw(other, pair[1])
			if hiddenCode != 404 || unknownCode != 404 || hidden != unknownBody {
				t.Fatalf("%s: %d %s; %s: %d %s", pair[0], hiddenCode, hidden, pair[1], unknownCode, unknownBody)
			}
			code, body := uiRelated(other, pair[0])
			wantUIBody(t, pair[0], code, body, 404, uiNotFound)
		}
	})
}

// TestUIRelatedNotRetrievable: a parent object that REST's retrieve check
// refuses (the flow views are queryable but not retrievable) answers on all
// three routes exactly as an unknown object does (D100-27).
func TestUIRelatedNotRetrievable(t *testing.T) {
	f := newReadFixture(t)
	for _, pair := range [][2]string{{"FlowDefinitionView", "NoSuch__c"}, {"FlowDefinitionView/Contacts", "NoSuch__c/Contacts"}, {"batch/FlowDefinitionView/Contacts", "batch/NoSuch__c/Contacts"}} {
		code, body := uiRelatedRaw(f, pair[0])
		unknownCode, unknown := uiRelatedRaw(f, pair[1])
		if code != 404 || unknownCode != 404 || body != unknown {
			t.Fatalf("%s: %d %s; %s: %d %s", pair[0], code, body, pair[1], unknownCode, unknown)
		}
	}
}

// TestUIRelatedTenantIsolation: another tenant's record type id answers not
// found (D100-29).
func TestUIRelatedTenantIsolation(t *testing.T) {
	f, g := newReadFixture(t), newReadFixture(t)
	if f.tenant == g.tenant {
		t.Fatal("one tenant", f.tenant)
	}
	rt := rtFixture(t, g, "Account", true, true, false)
	for _, path := range []string{"Account?recordTypeId=" + rt, "Account/Contacts?recordTypeId=" + rt, "batch/Account/Contacts?recordTypeId=" + rt} {
		if code, body := uiRelated(g, path); code != 200 {
			t.Fatal("own tenant", path, code, body)
		}
		code, body := uiRelated(f, path)
		wantUIBody(t, "other tenant "+path, code, body, 404, uiNotFound)
	}
}

// TestUIRetrievableDescriber: an object whose describe says retrieveable
// false describes as hidden, whatever the wrapped describe says (D100-27).
func TestUIRetrievableDescriber(t *testing.T) {
	t.Parallel()
	no, yes := false, true
	p := Principal{Catalog: &metadata.Snapshot{Objects: []metadata.Object{
		{Name: "Flowish__c", Retrieveable: &no},
		{Name: "Plain__c"},
		{Name: "Marked__c", Retrieveable: &yes},
	}}}
	all := func(name string) (records.Object, bool) { return records.Object{Name: name}, true }
	d := uiRetrievable(p, all)
	for _, name := range []string{"Flowish__c", "flowish__c"} {
		if o, ok := d(name); ok {
			t.Fatalf("%s described: %#v", name, o)
		}
	}
	for _, name := range []string{"Plain__c", "Marked__c", "Unknown__c"} {
		if o, ok := d(name); !ok || o.Name != name {
			t.Fatalf("%s: %#v %v", name, o, ok)
		}
	}
	none := uiRetrievable(p, func(string) (records.Object, bool) { return records.Object{}, false })
	if _, ok := none("Plain__c"); ok {
		t.Fatal("a hidden object described")
	}
	if _, ok := uiRetrievable(Principal{}, all)("Flowish__c"); !ok {
		t.Fatal("no catalog: the wrapped describe decides")
	}
}
