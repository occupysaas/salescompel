package uiapi

import (
	"reflect"
	"salescompel/internal/soql"
	"slices"
	"strings"
	"testing"
)

func TestDecodeRelatedBatchBody(t *testing.T) {
	t.Parallel()
	pg := RelatedPaging
	t.Run("entries", func(t *testing.T) {
		t.Parallel()
		body := `{"relatedListParameters":[
			{"relatedListId":"Contacts","pageSize":1,"fields":["Email"],"sortBy":["-LastName"],"includeColumnLabels":true},
			{"relatedListId":"Opportunities","optionalFields":["Opportunity.Amount"],"pageToken":"2","where":null}
		]}`
		got, err := DecodeRelatedBatchBody(strings.NewReader(body), pg)
		if err != nil {
			t.Fatal(err)
		}
		want := []RelatedBatchEntry{
			{ID: "Contacts", Params: ListParams{Fields: []string{"Email"}, Page: Page{Size: 1}, SortBy: []SortKey{{Field: "LastName", Desc: true}}, ColumnLabels: true, Body: true}},
			{ID: "Opportunities", Params: ListParams{Optional: []string{"Opportunity.Amount"}, Page: Page{Size: 50, Offset: 2}, Body: true}},
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %#v\nwant %#v", got, want)
		}
	})
	t.Run("relatedListId is not a body member", func(t *testing.T) {
		t.Parallel()
		// listBody refuses a member it doesn't know, so this entry is accepted
		// only because relatedListId is taken out before the body is read.
		got, err := DecodeRelatedBatchBody(strings.NewReader(`{"relatedListParameters":[{"relatedListId":"Contacts"}]}`), pg)
		want := []RelatedBatchEntry{{ID: "Contacts", Params: ListParams{Page: Page{Size: 50}, Body: true}}}
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("%#v %v", got, err)
		}
	})
	t.Run("refused", func(t *testing.T) {
		t.Parallel()
		for _, body := range []string{
			`{}`,
			`{"relatedListParameters":[{"relatedListId":"Contacts"}],"pageSize":2}`,
			`{"relatedListParameters":[{"relatedListId":"Contacts"}],"relatedListParameters":[{"relatedListId":"Contacts"}]}`,
			`{"relatedListParameters":null}`,
			`{"relatedListParameters":{"relatedListId":"Contacts"}}`,
			`{"relatedListParameters":"Contacts"}`,
			`{"relatedListParameters":[]}`,
			`{"relatedListParameters":["Contacts"]}`,
			`{"relatedListParameters":[{"relatedListId":"Contacts"},[]]}`,
			`{"relatedListParameters":[{"pageSize":2}]}`,
			`{"relatedListParameters":[{"relatedListId":""}]}`,
			`{"relatedListParameters":[{"relatedListId":null}]}`,
			`{"relatedListParameters":[{"relatedListId":7}]}`,
			`{"relatedListParameters":[{"relatedListId":"Contacts","relatedListId":"Opportunities"}]}`,
			`{"relatedListParameters":[{"relatedListId":"Contacts","limit":2}]}`,
			`{"relatedListParameters":[{"relatedListId":"Contacts","where":"x"}]}`,
			`{"relatedListParameters":[{"relatedListId":"Contacts","searchTerm":"x"}]}`,
			`{"relatedListParameters":[{"relatedListId":"Contacts","pageSize":2000}]}`,
			`{"relatedListParameters":[{"relatedListId":"Contacts","pageSize":"2"}]}`,
			`{"relatedListParameters":[{"relatedListId":"Contacts","sortBy":["A","B","C","D","E","F"]}]}`,
			`{"relatedListParameters":[{"relatedListId":"Contacts","includeColumnLabels":"yes"}]}`,
		} {
			_, err := DecodeRelatedBatchBody(strings.NewReader(body), pg)
			wantAPIError(t, err, 400, codeInput, "Invalid request body")
		}
	})
	t.Run("totals", func(t *testing.T) {
		t.Parallel()
		// D100-47: page sizes summing past 1,999 (1000+1000 = 2000), 1,002
		// fields and optionalFields entries (501+501) and 21 entries are bad
		// members of the body; 1000+999 = 1999 is accepted.
		entry := func(member string) string { return `{"relatedListId":"Contacts"` + member + `}` }
		batch := func(entries ...string) string {
			return `{"relatedListParameters":[` + strings.Join(entries, ",") + `]}`
		}
		names := `["` + strings.Repeat(`Name","`, 500) + `Name"]`
		for _, body := range []string{
			batch(entry(`,"pageSize":1000`), entry(`,"pageSize":1000`)),
			batch(entry(`,"fields":`+names), entry(`,"optionalFields":`+names)),
			batch(slices.Repeat([]string{entry("")}, 21)...),
		} {
			_, err := DecodeRelatedBatchBody(strings.NewReader(body), pg)
			wantAPIError(t, err, 400, codeInput, "Invalid request body")
		}
		got, err := DecodeRelatedBatchBody(strings.NewReader(batch(entry(`,"pageSize":1000`), entry(`,"pageSize":999`))), pg)
		if err != nil || len(got) != 2 {
			t.Fatalf("%#v %v", got, err)
		}
	})
	t.Run("not JSON or not an object", func(t *testing.T) {
		t.Parallel()
		// As DecodeListBody answers a body that is not one JSON object.
		for _, body := range []string{``, `[]`, `"x"`, `{"relatedListParameters":[`, `{} {}`} {
			_, err := DecodeRelatedBatchBody(strings.NewReader(body), pg)
			wantAPIError(t, err, 400, "JSON_PARSER_ERROR", "Expected a JSON object")
		}
		_, err := DecodeRelatedBatchBody(nil, pg)
		wantAPIError(t, err, 400, "JSON_PARSER_ERROR", "Expected a JSON object")
	})
	t.Run("page sizes against pg", func(t *testing.T) {
		t.Parallel()
		small := Paging{Default: 2, Max: 3, MaxOffset: 4}
		got, err := DecodeRelatedBatchBody(strings.NewReader(`{"relatedListParameters":[{"relatedListId":"Contacts"},{"relatedListId":"Contacts","pageSize":3,"pageToken":"4"}]}`), small)
		if err != nil || got[0].Params.Page != (Page{Size: 2}) || got[1].Params.Page != (Page{Size: 3, Offset: 4}) {
			t.Fatalf("%#v %v", got, err)
		}
		for _, entry := range []string{`{"relatedListId":"Contacts","pageSize":4}`, `{"relatedListId":"Contacts","pageToken":"5"}`} {
			_, err := DecodeRelatedBatchBody(strings.NewReader(`{"relatedListParameters":[`+entry+`]}`), small)
			wantAPIError(t, err, 400, codeInput, "Invalid request body")
		}
	})
}

func TestRelatedRecordPaths(t *testing.T) {
	t.Parallel()
	d := testDescriber(nil, []string{"Contact.Phone"})
	rl := mustRelated(t, d, "Contacts")
	info := RelatedListInfo("Account", rl, "", nil, nil, d)
	checked := []Path{{Object: "Contact", Hops: []string{"title"}}, {Object: "Contact", Hops: []string{"Email"}}}
	paths, labels := RelatedRecordPaths("Contact", info, checked)
	got := []string{}
	for _, p := range paths {
		got = append(got, p.String())
	}
	// The visible columns first (Phone is hidden), then the checked names;
	// Contact.title repeats the Title column, case ignored.
	if !slices.Equal(got, []string{"Contact.Name", "Contact.Title", "Contact.Email"}) {
		t.Fatal(got)
	}
	contact, _ := d("Contact")
	want := map[string]string{}
	for _, name := range []string{"Name", "Title"} {
		f, ok := fieldOf(contact, name)
		if !ok {
			t.Fatal("no field", name)
		}
		want[name] = f.Label
	}
	if !reflect.DeepEqual(labels, want) {
		t.Fatal(labels, want)
	}
	// A column behind a lookup keeps its hops.
	paths, _ = RelatedRecordPaths("Contact", map[string]any{"displayColumns": []any{map[string]any{"fieldApiName": "Account.Name", "label": "Account Name"}}}, nil)
	if len(paths) != 1 || !slices.Equal(paths[0].Hops, []string{"Account", "Name"}) {
		t.Fatal(paths)
	}
	if paths, labels := RelatedRecordPaths("Contact", nil, nil); paths != nil || len(labels) != 0 {
		t.Fatal(paths, labels)
	}
}

// TestRelatedQueryNullsLast: every sort key of a related list orders its
// nulls last, ascending and descending, as the app's related-list query does
// (D100-32); the Id tiebreak comes last.
func TestRelatedQueryNullsLast(t *testing.T) {
	t.Parallel()
	full := testDescriber(nil, nil)
	contacts := mustRelated(t, full, "Contacts")
	paths := []Path{{Object: "Contact", Hops: []string{"Name"}}}
	sort := []SortKey{{Field: "Contact.Title"}, {Field: "Contact.Name", Desc: true}}
	q := RelatedQuery(contacts, "001000000000001AAA", paths, sort, Page{Size: 2}, full)
	if q == nil || len(q.OrderBy) != 3 {
		t.Fatalf("%#v", q)
	}
	for i, item := range q.OrderBy[:2] {
		if item.Nulls != soql.NullLast || item.Desc != sort[i].Desc {
			t.Fatalf("key %d: %#v", i, item)
		}
	}
	if id, ok := q.OrderBy[2].Value.(*soql.FieldRef); !ok || len(id.Path) != 1 || id.Path[0] != "Id" {
		t.Fatalf("tiebreak %#v", q.OrderBy[2])
	}
}
