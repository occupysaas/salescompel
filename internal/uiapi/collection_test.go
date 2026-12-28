package uiapi

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

var (
	listCollectionKeys = []string{
		"count", "currentPageToken", "currentPageUrl", "fields", "listInfoETag", "listReference", "nextPageToken",
		"nextPageUrl", "optionalFields", "pageSize", "previousPageToken", "previousPageUrl", "records", "searchTerm",
		"sortBy", "where",
	}
	relatedCollectionKeys = []string{
		"columnLabels", "count", "currentPageToken", "currentPageUrl", "fields", "listInfoETag", "listReference",
		"nextPageToken", "nextPageUrl", "optionalFields", "pageSize", "previousPageToken", "previousPageUrl", "records",
		"sortBy", "where",
	}
	testListRef    = ListRef{ID: "00B000000000001AAA", APIName: "AllContacts", Object: "Contact", Type: "listView"}
	testRelatedRef = RelatedRef{ParentRecordID: "001000000000001AAA", ParentObject: "Account", RelatedListID: "Contacts", Child: "Contact"}
)

func TestCollection(t *testing.T) {
	t.Parallel()
	recs := []Record{{"id": "003000000000001AAA"}, {"id": "003000000000002AAA"}}
	lp := ListParams{Fields: []string{"Name", "Account.Name"}, Optional: []string{"Phone"}, SortBy: []SortKey{{Field: "Name", Desc: true}}}

	list := ListCollection(testListRef, lp, Page{Size: 2, Offset: 2}, ListPaging, recs, true, "etag-1")
	if got := sortedKeys(list); !reflect.DeepEqual(got, listCollectionKeys) {
		t.Fatalf("list keys = %q, want %q", got, listCollectionKeys)
	}
	base := "/services/data/v65.0/ui-api/list-records/Contact/AllContacts?fields=Name%2CAccount.Name&optionalFields=Phone"
	for key, want := range map[string]any{
		"count":           2,
		"currentPageUrl":  base + "&pageSize=2&pageToken=2&sortBy=-Name",
		"nextPageUrl":     base + "&pageSize=2&pageToken=4&sortBy=-Name",
		"previousPageUrl": base + "&pageSize=2&pageToken=0&sortBy=-Name",
		"fields":          []string{"Name", "Account.Name"},
		"optionalFields":  []string{"Phone"},
		"listInfoETag":    "etag-1",
		"pageSize":        2,
		"searchTerm":      nil,
		"sortBy":          "-Name",
		"where":           nil,
		"listReference": map[string]any{
			"id": "00B000000000001AAA", "listViewApiName": "AllContacts", "objectApiName": "Contact", "type": "listView",
		},
	} {
		if !reflect.DeepEqual(list[key], want) {
			t.Fatalf("list %s = %#v, want %#v", key, list[key], want)
		}
	}
	mru := ListCollection(ListRef{APIName: "__Recent", Object: "Contact", Type: "mru"}, ListParams{}, Page{Size: 2}, ListPaging, nil, false, "")
	if ref := mru["listReference"].(map[string]any); ref["id"] != nil || ref["type"] != "mru" {
		t.Fatalf("mru listReference = %#v", ref)
	}
	if mru["sortBy"] != nil || mru["currentPageUrl"] != "/services/data/v65.0/ui-api/list-records/Contact/__Recent?pageSize=2&pageToken=0" {
		t.Fatalf("mru sortBy %#v, currentPageUrl %#v", mru["sortBy"], mru["currentPageUrl"])
	}

	pages := []struct {
		name           string
		offset         int
		more           bool
		previous, next any
	}{
		{name: "first", offset: 0, more: true, previous: nil, next: "2"},
		{name: "middle", offset: 2, more: true, previous: "0", next: "4"},
		{name: "last", offset: 4, more: false, previous: "2", next: nil},
		{name: "odd offset", offset: 1, more: true, previous: "0", next: "3"},
		{name: "next past MaxOffset", offset: 1999, more: true, previous: "1997", next: nil},
		{name: "next at MaxOffset", offset: 1998, more: true, previous: "1996", next: "2000"},
	}
	for _, c := range pages {
		p := Page{Size: 2, Offset: c.offset}
		for _, out := range []map[string]any{
			ListCollection(testListRef, ListParams{}, p, ListPaging, recs, c.more, ""),
			RelatedCollection(testRelatedRef, ListParams{}, p, RelatedPaging, recs, c.more, nil, ""),
		} {
			if out["previousPageToken"] != c.previous || out["nextPageToken"] != c.next {
				t.Fatalf("%s: previous %#v, next %#v; want %#v, %#v", c.name, out["previousPageToken"], out["nextPageToken"], c.previous, c.next)
			}
			for _, k := range []string{"previous", "next"} {
				token, link := out[k+"PageToken"], out[k+"PageUrl"]
				if (token == nil) != (link == nil) {
					t.Fatalf("%s: %s token %#v, url %#v", c.name, k, token, link)
				}
				if token != nil && !strings.HasSuffix(link.(string), "pageToken="+token.(string)) {
					t.Fatalf("%s: %s url %q does not carry token %q", c.name, k, link, token)
				}
			}
			if !strings.HasSuffix(out["currentPageUrl"].(string), "pageToken="+out["currentPageToken"].(string)) {
				t.Fatalf("%s: currentPageToken %#v, currentPageUrl %#v", c.name, out["currentPageToken"], out["currentPageUrl"])
			}
		}
	}

	related := RelatedCollection(testRelatedRef, ListParams{SortBy: []SortKey{{Field: "Name", Desc: true}, {Field: "Phone"}}}, Page{Size: 2}, RelatedPaging, recs, true, map[string]string{"Name": "Full Name"}, "etag-2")
	if got := sortedKeys(related); !reflect.DeepEqual(got, relatedCollectionKeys) {
		t.Fatalf("related keys = %q, want %q", got, relatedCollectionKeys)
	}
	wantRef := map[string]any{
		"id": nil, "inContextOfRecordId": "001000000000001AAA", "listViewApiName": nil, "objectApiName": "Contact",
		"parentObjectApiName": "Account", "recordTypeId": nil, "relatedListId": "Contacts", "type": "relatedList",
	}
	if !reflect.DeepEqual(related["listReference"], wantRef) {
		t.Fatalf("related listReference = %#v", related["listReference"])
	}
	if related["columnLabels"] != nil || related["where"] != nil || related["listInfoETag"] != "etag-2" {
		t.Fatalf("related columnLabels %#v, where %#v, listInfoETag %#v", related["columnLabels"], related["where"], related["listInfoETag"])
	}
	if !reflect.DeepEqual(related["sortBy"], []string{"-Name", "Phone"}) {
		t.Fatalf("related sortBy = %#v", related["sortBy"])
	}
	if want := "/services/data/v65.0/ui-api/related-list-records/001000000000001AAA/Contacts?pageSize=2&pageToken=0&sortBy=-Name%2CPhone"; related["currentPageUrl"] != want {
		t.Fatalf("related currentPageUrl = %q, want %q", related["currentPageUrl"], want)
	}
	typed := testRelatedRef
	typed.RecordTypeID = "012000000000001AAA"
	labels := map[string]string{"Name": "Full Name"}
	withLabels := RelatedCollection(typed, ListParams{ColumnLabels: true}, Page{Size: 2}, RelatedPaging, nil, false, labels, "")
	if !reflect.DeepEqual(withLabels["columnLabels"], labels) {
		t.Fatalf("columnLabels = %#v, want %#v", withLabels["columnLabels"], labels)
	}
	if withLabels["listReference"].(map[string]any)["recordTypeId"] != "012000000000001AAA" {
		t.Fatalf("recordTypeId = %#v", withLabels["listReference"])
	}
	if !reflect.DeepEqual(withLabels["sortBy"], []string{}) {
		t.Fatalf("related sortBy without keys = %#v, want []", withLabels["sortBy"])
	}
	noLabels := RelatedCollection(testRelatedRef, ListParams{ColumnLabels: true}, Page{Size: 2}, RelatedPaging, nil, false, nil, "")
	if !reflect.DeepEqual(noLabels["columnLabels"], map[string]string{}) {
		t.Fatalf("columnLabels without labels = %#v, want {}", noLabels["columnLabels"])
	}

	empty := ListCollection(testListRef, ListParams{}, Page{Size: 50}, ListPaging, nil, false, "")
	if !reflect.DeepEqual(empty["records"], []Record{}) || empty["count"] != 0 {
		t.Fatalf("empty records %#v, count %#v", empty["records"], empty["count"])
	}
	for name, out := range map[string]map[string]any{"list": empty, "related": noLabels} {
		raw, err := json.Marshal(out)
		if err != nil {
			t.Fatalf("%s: marshal: %v", name, err)
		}
		var back map[string]json.RawMessage
		if err := json.Unmarshal(raw, &back); err != nil {
			t.Fatalf("%s: unmarshal: %v", name, err)
		}
		for key, want := range map[string]string{"fields": "[]", "optionalFields": "[]", "records": "[]", "nextPageToken": "null", "where": "null"} {
			if string(back[key]) != want {
				t.Fatalf("%s: %s = %s, want %s", name, key, back[key], want)
			}
		}
	}
}

// TestCollectionPagingMaxOffset lowers MaxOffset through the Paging seam:
// nextPageToken compares with pg.MaxOffset, not the MaxOffset constant.
func TestCollectionPagingMaxOffset(t *testing.T) {
	t.Parallel()
	pg := Paging{Default: 2, Max: 10, MaxOffset: 4}
	recs := []Record{{"id": "003000000000001AAA"}, {"id": "003000000000002AAA"}}
	for _, c := range []struct {
		offset int
		next   any
	}{
		{offset: 4, next: nil}, // "6" with the constant
		{offset: 2, next: "4"},
	} {
		p := Page{Size: 2, Offset: c.offset}
		for name, out := range map[string]map[string]any{
			"list":    ListCollection(testListRef, ListParams{}, p, pg, recs, true, ""),
			"related": RelatedCollection(testRelatedRef, ListParams{}, p, pg, recs, true, nil, ""),
		} {
			if out["nextPageToken"] != c.next {
				t.Fatalf("%s offset %d: nextPageToken %#v, want %#v", name, c.offset, out["nextPageToken"], c.next)
			}
			if (out["nextPageUrl"] == nil) != (c.next == nil) {
				t.Fatalf("%s offset %d: nextPageUrl %#v", name, c.offset, out["nextPageUrl"])
			}
		}
	}
}
