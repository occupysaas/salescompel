package uiapi

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	"salescompel/internal/fieldtype"
	"salescompel/internal/listviews"
	"salescompel/internal/metadata"
	"salescompel/internal/records"
)

var (
	listInfoKeys = []string{
		"cloneable", "createable", "deletable", "displayColumns", "eTag", "filterLogicString", "filteredByInfo",
		"hasMassActions", "id", "inlineEditDetails", "label", "listReference", "listShares", "listViewApiName",
		"objectApiNames", "orderedByInfo", "scope", "searchable", "updateable", "userPreferences", "visibility",
		"visibilityEditable",
	}
	listSummaryKeys = []string{
		"count", "currentPageToken", "currentPageUrl", "eTag", "lists", "nextPageToken", "nextPageUrl",
		"objectApiName", "pageSize", "previousPageToken", "previousPageUrl", "queryString", "recentListsOnly",
	}
	filterOperations = []string{
		"equals", "notEqual", "lessThan", "greaterThan", "lessOrEqual", "greaterOrEqual", "contains", "notContain",
		"startsWith", "includes", "excludes",
	}
)

// listTestView is a public Account view: columns name (written in lower
// case) and Phone, a contains filter on Name, sorted by Name descending.
func listTestView() listviews.View {
	return listviews.View{
		ID:            "00B000000000001AAA",
		Object:        "Account",
		DeveloperName: "Big_Accounts",
		Label:         "Big accounts",
		Visibility:    "Everyone",
		FilterScope:   "Everything",
		Filters:       []listviews.Filter{{Field: "Name", Operation: "contains", Value: "Ac,me"}},
		Columns:       []string{"name", "Phone"},
		SortField:     "name",
		SortDirection: "DESC",
	}
}

func listTestAccount(t *testing.T, d Describer) records.Object {
	t.Helper()
	o, ok := d("Account")
	if !ok {
		t.Fatal("Account not described")
	}
	return o
}

// asJSON is v as the client receives it.
func asJSON(t *testing.T, v any) string {
	t.Helper()
	body, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return string(body)
}

func TestListInfo(t *testing.T) {
	t.Parallel()
	d := testDescriber(nil, nil)
	account := listTestAccount(t, d)
	name, _ := fieldOf(account, "Name")
	phone, _ := fieldOf(account, "Phone")
	if phone.Label == "" {
		t.Fatal("the seeded Phone field has no label to compare")
	}

	info := ListInfo(account, listTestView(), d)
	if got := sortedKeys(info); !reflect.DeepEqual(got, listInfoKeys) {
		t.Fatalf("keys = %q, want %q", got, listInfoKeys)
	}
	for key, want := range map[string]any{
		"cloneable":          false,
		"createable":         false,
		"deletable":          false,
		"hasMassActions":     false,
		"searchable":         false,
		"updateable":         false,
		"visibilityEditable": false,
		"filterLogicString":  nil,
		"scope":              nil,
		"id":                 "00B000000000001AAA",
		"label":              "Big accounts",
		"listViewApiName":    "Big_Accounts",
		"visibility":         "Public",
		"listShares":         []any{},
		"objectApiNames":     []any{"Account"},
		"inlineEditDetails":  map[string]any{"message": nil, "state": "Disabled"},
		"userPreferences":    map[string]any{"columnWidths": map[string]any{}, "columnWrap": map[string]any{}},
		"listReference": map[string]any{
			"id": "00B000000000001AAA", "listViewApiName": "Big_Accounts", "objectApiName": "Account", "type": "listView",
		},
		"displayColumns": []any{
			map[string]any{"fieldApiName": "Name", "inlineEditAttributes": map[string]any{}, "label": name.Label, "lookupId": nil, "searchable": false, "sortable": name.Sortable},
			map[string]any{"fieldApiName": "Phone", "inlineEditAttributes": map[string]any{}, "label": phone.Label, "lookupId": nil, "searchable": false, "sortable": phone.Sortable},
		},
		"filteredByInfo": []any{
			map[string]any{"fieldApiName": "Name", "label": name.Label, "operandLabels": []any{"Ac,me"}, "operator": "Contains"},
		},
		"orderedByInfo": []any{map[string]any{"fieldApiName": "Name", "isAscending": false, "label": name.Label}},
	} {
		if !reflect.DeepEqual(info[key], want) {
			t.Fatalf("%s = %#v, want %#v", key, info[key], want)
		}
	}

	t.Run("visibility and scope", func(t *testing.T) {
		t.Parallel()
		v := listTestView()
		v.Visibility, v.FilterScope, v.SortDirection = "Private", "Mine", "ASC"
		info := ListInfo(account, v, d)
		if info["visibility"] != "Private" {
			t.Fatalf("visibility = %#v", info["visibility"])
		}
		want := map[string]any{"apiName": "mine", "entity": nil, "label": nil, "relatedEntity": nil}
		if !reflect.DeepEqual(info["scope"], want) {
			t.Fatalf("scope = %#v", info["scope"])
		}
		if order := info["orderedByInfo"].([]any)[0].(map[string]any); order["isAscending"] != true {
			t.Fatalf("orderedByInfo = %#v", order)
		}
	})

	t.Run("recent built-in", func(t *testing.T) {
		t.Parallel()
		v := listTestView()
		v.Builtin, v.DeveloperName = "Recent", "RecentlyViewedAccounts"
		info := ListInfo(account, v, d)
		if info["listViewApiName"] != "__Recent" {
			t.Fatalf("listViewApiName = %#v", info["listViewApiName"])
		}
		ref := info["listReference"].(map[string]any)
		if ref["listViewApiName"] != "__Recent" || ref["type"] != "mru" {
			t.Fatalf("listReference = %#v", ref)
		}
		if got := ListReference(v, "Account"); got != (ListRef{ID: v.ID, APIName: "__Recent", Object: "Account", Type: "mru"}) {
			t.Fatalf("ListReference = %#v", got)
		}
		if _, ok := fieldOf(account, v.SortField); !ok {
			t.Fatalf("the sort field %q is not described", v.SortField)
		}
		if order := info["orderedByInfo"]; !reflect.DeepEqual(order, []any{}) {
			t.Fatalf("Recent orderedByInfo = %#v, want [] (recency order, D100-19)", order)
		}
		v.ID = ""
		if ref := ListInfo(account, v, d)["listReference"].(map[string]any); ref["id"] != nil {
			t.Fatalf("listReference id = %#v, want nil", ref["id"])
		}
	})

	t.Run("operators", func(t *testing.T) {
		t.Parallel()
		for _, op := range filterOperations {
			v := listTestView()
			v.Filters = []listviews.Filter{{Field: "Name", Operation: op, Value: "x"}, {Field: "Name", Operation: "like", Value: "y"}}
			filters := ListInfo(account, v, d)["filteredByInfo"].([]any)
			if len(filters) != 1 {
				t.Fatalf("%s: filteredByInfo = %#v, want one entry", op, filters)
			}
			want := strings.ToUpper(op[:1]) + op[1:]
			if got := filters[0].(map[string]any)["operator"]; got != want {
				t.Fatalf("%s: operator = %#v, want %s", op, got, want)
			}
		}
	})

	t.Run("operand labels", func(t *testing.T) {
		t.Parallel()
		// Account with a multi-select picklist field, which no standard
		// object has.
		tags := metadata.Complete(metadata.Field{Name: "Tags__c", Label: "Tags", Nillable: true, Options: metadata.Options{Kind: fieldtype.MultiselectPicklist}})
		tagged := account
		tagged.Fields = append(slices.Clone(account.Fields), tags)
		dTagged := func(object string) (records.Object, bool) {
			if strings.EqualFold(object, "Account") {
				return tagged, true
			}
			return d(object)
		}
		for _, c := range []struct {
			name, field, value string
			want               []any
		}{
			{name: "picklist split and trimmed", field: "Industry", value: "A, B", want: []any{"A", "B"}},
			{name: "picklist empty", field: "Industry", value: "", want: []any{""}},
			{name: "text kept whole", field: "Name", value: "a,b", want: []any{"a,b"}},
			{name: "text empty", field: "Name", value: "", want: []any{""}},
			{name: "multi-select split and trimmed", field: "Tags__c", value: "A ,B,  C", want: []any{"A", "B", "C"}},
			{name: "multi-select empty", field: "Tags__c", value: "", want: []any{""}},
		} {
			v := listTestView()
			v.Filters = []listviews.Filter{{Field: c.field, Operation: "equals", Value: c.value}}
			entry := ListInfo(tagged, v, dTagged)["filteredByInfo"].([]any)[0].(map[string]any)
			if !reflect.DeepEqual(entry["operandLabels"], c.want) {
				t.Fatalf("%s: operandLabels = %#v, want %#v", c.name, entry["operandLabels"], c.want)
			}
		}
	})

	t.Run("hidden fields never appear", func(t *testing.T) {
		t.Parallel()
		hidden := testDescriber(nil, []string{"Account.Phone", "Account.Website", "Account.Industry"})
		v := listTestView()
		v.Filters = []listviews.Filter{{Field: "Website", Operation: "contains", Value: "x"}, {Field: "Name", Operation: "equals", Value: "y"}}
		v.SortField, v.SortDirection = "Industry", "ASC"
		info := ListInfo(account, v, hidden)
		if cols := info["displayColumns"].([]any); len(cols) != 1 || cols[0].(map[string]any)["fieldApiName"] != "Name" {
			t.Fatalf("displayColumns = %#v", cols)
		}
		if filters := info["filteredByInfo"].([]any); len(filters) != 1 || filters[0].(map[string]any)["fieldApiName"] != "Name" {
			t.Fatalf("filteredByInfo = %#v", filters)
		}
		body := asJSON(t, info)
		for _, name := range []string{"Phone", "Website", "Industry"} {
			if strings.Contains(body, name) {
				t.Fatalf("info names hidden %s: %s", name, body)
			}
		}
		if !strings.Contains(body, `"orderedByInfo":[]`) {
			t.Fatalf("orderedByInfo for a hidden sort field: %s", body)
		}
	})

	t.Run("hidden object", func(t *testing.T) {
		t.Parallel()
		if info := ListInfo(account, listTestView(), testDescriber([]string{"Account"}, nil)); info != nil {
			t.Fatalf("ListInfo of an object the describe lacks = %#v, want nil", info)
		}
	})

	t.Run("eTag", func(t *testing.T) {
		t.Parallel()
		first, second := ListInfo(account, listTestView(), d), ListInfo(account, listTestView(), d)
		tag, ok := first["eTag"].(string)
		if !ok || tag == "" || tag != second["eTag"] {
			t.Fatalf("eTags = %#v, %#v", first["eTag"], second["eTag"])
		}
		v := listTestView()
		v.Label = "Other label"
		if ListInfo(account, v, d)["eTag"] == tag {
			t.Fatal("a changed label kept the eTag")
		}
	})
}

// summaryViews are five views in the order the platform gives them.
func summaryViews() []listviews.View {
	return []listviews.View{
		{ID: "00B000000000001AAA", DeveloperName: "AllAccounts", Label: "All Accounts", Builtin: "All"},
		{ID: "00B000000000002AAA", DeveloperName: "RecentlyViewedAccounts", Label: "Recently Viewed", Builtin: "Recent"},
		{ID: "00B000000000003AAA", DeveloperName: "Big_Accounts", Label: "Big accounts"},
		{ID: "00B000000000004AAA", DeveloperName: "Star_Accounts", Label: "Star * accounts"},
		{ID: "00B000000000005AAA", DeveloperName: "Partners", Label: "Partners"},
	}
}

// summaryIDs are the ids of the lists of a summary collection, in order.
func summaryIDs(t *testing.T, out map[string]any) []string {
	t.Helper()
	ids := []string{}
	for _, entry := range out["lists"].([]any) {
		ids = append(ids, entry.(map[string]any)["id"].(string))
	}
	return ids
}

func TestListSummaries(t *testing.T) {
	t.Parallel()
	views := summaryViews()
	base := "/services/data/v65.0/ui-api/list-ui/Account?"

	first := ListSummaries("Account", views, Page{Size: 2}, SummaryPaging, "", false)
	if got := sortedKeys(first); !reflect.DeepEqual(got, listSummaryKeys) {
		t.Fatalf("keys = %q, want %q", got, listSummaryKeys)
	}
	wantLists := []any{
		map[string]any{"apiName": "AllAccounts", "id": "00B000000000001AAA", "label": "All Accounts", "listUiUrl": "/services/data/v65.0/ui-api/list-ui/00B000000000001AAA"},
		map[string]any{"apiName": "__Recent", "id": "00B000000000002AAA", "label": "Recently Viewed", "listUiUrl": "/services/data/v65.0/ui-api/list-ui/00B000000000002AAA"},
	}
	if !reflect.DeepEqual(first["lists"], wantLists) {
		t.Fatalf("lists = %#v", first["lists"])
	}
	if first["queryString"] != nil || first["recentListsOnly"] != false || first["objectApiName"] != "Account" {
		t.Fatalf("queryString %#v, recentListsOnly %#v, objectApiName %#v", first["queryString"], first["recentListsOnly"], first["objectApiName"])
	}

	// wantURL is the URL of the page a token names, nil for no token.
	wantURL := func(token any) any {
		if token == nil {
			return nil
		}
		return base + "pageSize=2&pageToken=" + token.(string)
	}
	tokenKeys := []string{"currentPageToken", "nextPageToken", "previousPageToken"}
	urlKeys := []string{"currentPageUrl", "nextPageUrl", "previousPageUrl"}
	for _, tc := range []struct {
		offset int
		ids    []string
		tokens [3]any
	}{
		{0, []string{"00B000000000001AAA", "00B000000000002AAA"}, [3]any{"0", "2", nil}},
		{2, []string{"00B000000000003AAA", "00B000000000004AAA"}, [3]any{"2", "4", "0"}},
		{4, []string{"00B000000000005AAA"}, [3]any{"4", nil, "2"}},
	} {
		out := ListSummaries("Account", views, Page{Size: 2, Offset: tc.offset}, SummaryPaging, "", false)
		if got := summaryIDs(t, out); !reflect.DeepEqual(got, tc.ids) {
			t.Fatalf("offset %d: ids = %q, want %q", tc.offset, got, tc.ids)
		}
		if out["count"] != len(tc.ids) || out["pageSize"] != 2 {
			t.Fatalf("offset %d: count %#v, pageSize %#v", tc.offset, out["count"], out["pageSize"])
		}
		for i, token := range tc.tokens {
			if out[tokenKeys[i]] != token || out[urlKeys[i]] != wantURL(token) {
				t.Fatalf("offset %d: %s %#v, %s %#v, want %#v", tc.offset, tokenKeys[i], out[tokenKeys[i]], urlKeys[i], out[urlKeys[i]], token)
			}
		}
	}

	t.Run("q", func(t *testing.T) {
		t.Parallel()
		out := ListSummaries("Account", views, Page{Size: 20}, SummaryPaging, "ACCOUNTS", false)
		want := []string{"00B000000000001AAA", "00B000000000003AAA", "00B000000000004AAA"}
		if got := summaryIDs(t, out); !reflect.DeepEqual(got, want) {
			t.Fatalf("ids = %q, want %q", got, want)
		}
		if out["queryString"] != "ACCOUNTS" || out["currentPageUrl"] != base+"pageSize=20&pageToken=0&q=ACCOUNTS" {
			t.Fatalf("queryString %#v, currentPageUrl %#v", out["queryString"], out["currentPageUrl"])
		}
		star := ListSummaries("Account", views, Page{Size: 20}, SummaryPaging, "*", false)
		if got := summaryIDs(t, star); !reflect.DeepEqual(got, []string{"00B000000000004AAA"}) {
			t.Fatalf("q=* ids = %q", got)
		}
		none := ListSummaries("Account", views, Page{Size: 20}, SummaryPaging, "%", false)
		if asJSON(t, none["lists"]) != "[]" || none["count"] != 0 {
			t.Fatalf("q=%% lists = %#v", none["lists"])
		}
	})

	t.Run("recent lists only", func(t *testing.T) {
		t.Parallel()
		recent := []listviews.View{views[4], views[2], views[0]}
		out := ListSummaries("Account", recent, Page{Size: 2}, SummaryPaging, "", true)
		if got := summaryIDs(t, out); !reflect.DeepEqual(got, []string{"00B000000000005AAA", "00B000000000003AAA"}) {
			t.Fatalf("ids = %q", got)
		}
		if out["recentListsOnly"] != true || out["nextPageUrl"] != base+"pageSize=2&pageToken=2&recentListsOnly=true" {
			t.Fatalf("recentListsOnly %#v, nextPageUrl %#v", out["recentListsOnly"], out["nextPageUrl"])
		}
	})

	t.Run("pages of the kept views", func(t *testing.T) {
		t.Parallel()
		// q keeps 3 of the 5 views; nextPageToken compares with the 3.
		for _, c := range []struct {
			offset         int
			count          int
			next, previous any
		}{
			{offset: 0, count: 2, next: "2", previous: nil},
			{offset: 2, count: 1, next: nil, previous: "0"},
			{offset: 10, count: 0, next: nil, previous: "8"},
		} {
			out := ListSummaries("Account", views, Page{Size: 2, Offset: c.offset}, SummaryPaging, "accounts", false)
			if out["count"] != c.count || len(out["lists"].([]any)) != c.count {
				t.Fatalf("offset %d: count %#v, lists %#v", c.offset, out["count"], out["lists"])
			}
			if out["nextPageToken"] != c.next || out["previousPageToken"] != c.previous {
				t.Fatalf("offset %d: next %#v, previous %#v; want %#v, %#v", c.offset, out["nextPageToken"], out["previousPageToken"], c.next, c.previous)
			}
		}
		if past := ListSummaries("Account", views, Page{Size: 2, Offset: 10}, SummaryPaging, "accounts", false); asJSON(t, past["lists"]) != "[]" {
			t.Fatalf("lists past the end = %s, want []", asJSON(t, past["lists"]))
		}
	})

	t.Run("MaxOffset of the paging", func(t *testing.T) {
		t.Parallel()
		many := append(summaryViews(), summaryViews()...) // ten views
		pg := Paging{Default: 2, Max: 10, MaxOffset: 4}
		if out := ListSummaries("Account", many, Page{Size: 2, Offset: 4}, pg, "", false); out["nextPageToken"] != nil || out["nextPageUrl"] != nil {
			t.Fatalf("offset 4: nextPageToken %#v, nextPageUrl %#v, want nil", out["nextPageToken"], out["nextPageUrl"])
		}
		if out := ListSummaries("Account", many, Page{Size: 2, Offset: 2}, pg, "", false); out["nextPageToken"] != "4" {
			t.Fatalf("offset 2: nextPageToken %#v, want \"4\"", out["nextPageToken"])
		}
	})

	t.Run("eTag", func(t *testing.T) {
		t.Parallel()
		a, b := ListSummaries("Account", views, Page{Size: 2}, SummaryPaging, "", false), ListSummaries("Account", views, Page{Size: 2}, SummaryPaging, "", false)
		tag, ok := a["eTag"].(string)
		if !ok || tag == "" || tag != b["eTag"] {
			t.Fatalf("eTags = %#v, %#v", a["eTag"], b["eTag"])
		}
		if ListSummaries("Account", views, Page{Size: 2, Offset: 2}, SummaryPaging, "", false)["eTag"] == tag {
			t.Fatal("another page kept the eTag")
		}
	})
}
