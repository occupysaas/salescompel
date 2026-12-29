package uiapi

import (
	"net/url"
	"reflect"
	"slices"
	"strings"
	"testing"

	"salescompel/internal/layout"
	"salescompel/internal/metadata"
	"salescompel/internal/soql"
)

// relatedTestLists are the related lists of the test's Account layout.
var relatedTestLists = []layout.RelatedList{
	{Relationship: "Contacts", Columns: []string{"Name", "Title", "Phone"}, Sort: "Name"},
	{Relationship: "Opportunities", Columns: []string{"Name"}, Sort: "CloseDate", SortDescending: true},
}

// relatedSnapshot is the standard catalog.
func relatedSnapshot() metadata.Snapshot {
	return metadata.Snapshot{Objects: metadata.StandardObjects()}
}

// relatedLayout is the test's Account layout as d sees it.
func relatedLayout(t *testing.T, d Describer) layout.DescribeLayout {
	t.Helper()
	l := layout.Layout{Object: "Account", Body: layout.Body{Related: relatedTestLists}}
	dls := layout.ForCaller(l, relatedSnapshot(), d)
	if len(dls.Layouts) != 1 {
		t.Fatalf("no layout for Account: %#v", dls)
	}
	return dls.Layouts[0]
}

// findRelated is FindRelated on the test's Account layout as d sees it.
func findRelated(t *testing.T, d Describer, id string) (RelatedList, bool) {
	t.Helper()
	return FindRelated("Account", relatedLayout(t, d), relatedTestLists, relatedSnapshot().ChildRelationships("Account"), id, d)
}

// mustRelated is a related list that must be found.
func mustRelated(t *testing.T, d Describer, id string) RelatedList {
	t.Helper()
	rl, ok := findRelated(t, d, id)
	if !ok {
		t.Fatalf("no related list %s", id)
	}
	return rl
}

// relatedOther is the child relationship of Account that the test's layout
// does not place: Quote.AccountId, whose name field is Name.
const relatedOther = "Quotes"

func TestFindRelated(t *testing.T) {
	t.Parallel()
	full := testDescriber(nil, nil)
	if !slices.ContainsFunc(relatedSnapshot().ChildRelationships("Account"), func(r metadata.ChildRelationship) bool {
		return r.RelationshipName == relatedOther && r.ChildSObject == "Quote" && r.Field == "AccountId"
	}) {
		t.Fatalf("Account has no child relationship %s from Quote.AccountId", relatedOther)
	}
	got, ok := findRelated(t, full, "Contacts")
	want := RelatedList{ID: "Contacts", Label: "Contacts", Child: "Contact", Field: "AccountId", Columns: []string{"Name", "Title", "Phone"}, Sort: []SortKey{{Field: "Name"}}, FromLayout: true}
	if !ok || !reflect.DeepEqual(got, want) {
		t.Fatalf("Contacts = %#v %v, want %#v", got, ok, want)
	}
	quote := mustDescribe(t, "Quote")
	got, ok = findRelated(t, full, relatedOther)
	want = RelatedList{ID: relatedOther, Label: quote.PluralLabel, Child: "Quote", Field: "AccountId", Columns: []string{"Name"}}
	if !ok || !reflect.DeepEqual(got, want) {
		t.Fatalf("%s = %#v %v, want %#v", relatedOther, got, ok, want)
	}
	if names := nameFields(quote); !slices.Equal(names, []string{"Name"}) {
		t.Fatalf("Quote name fields %v, want [Name]", names)
	}
	if names := nameFields(mustDescribe(t, "Contact")); !slices.Equal(names, []string{"Name"}) {
		t.Fatalf("Contact name fields %v, want [Name]", names)
	}
	for _, c := range []struct {
		what, id string
		d        Describer
	}{
		{"other case", "contacts", full},
		{"other case, not on the layout", strings.ToLower(relatedOther), full},
		{"unknown", "NoSuch", full},
		{"hidden child", "Contacts", testDescriber([]string{"Contact"}, nil)},
		{"hidden reference field", "Contacts", testDescriber(nil, []string{"Contact.AccountId"})},
		{"every column hidden", "Contacts", testDescriber(nil, []string{"Contact.Name", "Contact.Title", "Contact.Phone"})},
		{"hidden child, not on the layout", relatedOther, testDescriber([]string{"Quote"}, nil)},
		{"hidden reference field, not on the layout", relatedOther, testDescriber(nil, []string{"Quote.AccountId"})},
		{"hidden name field, not on the layout", relatedOther, testDescriber(nil, []string{"Quote.Name"})},
	} {
		if rl, ok := findRelated(t, c.d, c.id); ok {
			t.Fatalf("%s: found %#v", c.what, rl)
		}
	}
	// A deprecated relationship is not served.
	rels := relatedSnapshot().ChildRelationships("Account")
	for i := range rels {
		if rels[i].RelationshipName == relatedOther {
			rels[i].DeprecatedAndHidden = true
		}
	}
	if rl, ok := FindRelated("Account", relatedLayout(t, full), relatedTestLists, rels, relatedOther, full); ok {
		t.Fatalf("deprecated: found %#v", rl)
	}
	// A placed list whose columns are all hidden is left out by ForCaller;
	// it is not served as a child relationship either, though its child's
	// name field is readable (D100-27). Without placed it would be.
	placed := []layout.RelatedList{{Relationship: "Contacts", Columns: []string{"Title", "Phone"}, Sort: "Name"}}
	hidden := testDescriber(nil, []string{"Contact.Title", "Contact.Phone"})
	dls := layout.ForCaller(layout.Layout{Object: "Account", Body: layout.Body{Related: placed}}, relatedSnapshot(), hidden)
	if len(dls.Layouts) != 1 || len(dls.Layouts[0].RelatedLists) != 0 {
		t.Fatalf("ForCaller kept the list: %#v", dls)
	}
	all := relatedSnapshot().ChildRelationships("Account")
	for _, id := range []string{"Contacts"} {
		if rl, ok := FindRelated("Account", dls.Layouts[0], placed, all, id, hidden); ok {
			t.Fatalf("placed list with hidden columns: found %#v", rl)
		}
		if _, ok := FindRelated("Account", dls.Layouts[0], nil, all, id, hidden); !ok {
			t.Fatal("control: an unplaced relationship with a readable name field is served")
		}
	}
	// Placement matches without regard to case, as ForCaller's does.
	if rl, ok := FindRelated("Account", dls.Layouts[0], []layout.RelatedList{{Relationship: "contacts"}}, all, "Contacts", hidden); ok {
		t.Fatalf("placed in other case: found %#v", rl)
	}
}

// relatedInfoKeys are the keys of a Related List Info, written out.
var relatedInfoKeys = []string{"cloneable", "createable", "deletable", "displayColumns", "eTag", "fieldApiName", "fields",
	"filterLogicString", "filterable", "filteredByInfo", "label", "listReference", "objectApiNames", "optionalFields",
	"orderedByInfo", "restrictColumnsToLayout", "updateable", "userPreferences", "visibility", "visibilityEditable"}

// columnNames is the fieldApiName of each displayColumns entry of info.
func columnNames(t *testing.T, info map[string]any) []string {
	t.Helper()
	columns, ok := info["displayColumns"].([]any)
	if !ok {
		t.Fatalf("no displayColumns: %#v", info)
	}
	out := []string{}
	for _, c := range columns {
		out = append(out, c.(map[string]any)["fieldApiName"].(string))
	}
	return out
}

func TestRelatedListInfo(t *testing.T) {
	t.Parallel()
	full := testDescriber(nil, nil)
	contacts := mustRelated(t, full, "Contacts")
	info := RelatedListInfo("Account", contacts, metadata.MasterRecordTypeID, []string{"Contact.Email"}, nil, full)
	if got := sortedKeys(info); !slices.Equal(got, relatedInfoKeys) {
		t.Fatalf("keys %v, want %v", got, relatedInfoKeys)
	}
	if got := columnNames(t, info); !slices.Equal(got, []string{"Name", "Title", "Phone"}) {
		t.Fatalf("columns %v", got)
	}
	contact := mustDescribe(t, "Contact")
	for _, raw := range info["displayColumns"].([]any) {
		c := raw.(map[string]any)
		f, _ := fieldOf(contact, c["fieldApiName"].(string))
		var dataType any
		if dt := DataType(f.Type); dt != "" {
			dataType = dt
		}
		if c["dataType"] != dataType || c["label"] != f.Label || c["sortable"] != f.Sortable || c["filterable"] != false ||
			c["lookupId"] != nil || c["quickFilterOperator"] != nil || !reflect.DeepEqual(c["picklistValues"], []any{}) || len(c) != 8 {
			t.Fatalf("column %#v, field %#v", c, f)
		}
	}
	if phone := info["displayColumns"].([]any)[2].(map[string]any); phone["dataType"] != "Phone" {
		t.Fatalf("Phone column %#v", phone)
	}
	for key, want := range map[string]any{"cloneable": false, "createable": false, "deletable": false, "filterable": false,
		"updateable": false, "visibilityEditable": false, "restrictColumnsToLayout": true, "visibility": nil,
		"filterLogicString": nil, "fieldApiName": "AccountId", "label": "Contacts"} {
		if info[key] != want {
			t.Fatalf("%s = %#v, want %#v", key, info[key], want)
		}
	}
	wantRef := map[string]any{"id": nil, "inContextOfRecordId": nil, "listViewApiName": nil, "objectApiName": "Contact",
		"parentObjectApiName": "Account", "recordTypeId": metadata.MasterRecordTypeID, "relatedListId": "Contacts", "type": "relatedList"}
	wantOrder := []any{map[string]any{"fieldApiName": "Name", "isAscending": true, "label": "Full Name"}}
	wantPrefs := map[string]any{"columnWidths": map[string]any{}, "columnWrap": map[string]any{}}
	for key, want := range map[string]any{"fields": []string{"Contact.Email"}, "optionalFields": []string{}, "filteredByInfo": []any{},
		"objectApiNames": []any{"Contact"}, "listReference": wantRef, "userPreferences": wantPrefs, "orderedByInfo": wantOrder} {
		if !reflect.DeepEqual(info[key], want) {
			t.Fatalf("%s = %#v, want %#v", key, info[key], want)
		}
	}
	etag, _ := info["eTag"].(string)
	if etag == "" {
		t.Fatalf("eTag %#v", info["eTag"])
	}
	if again := RelatedListInfo("Account", contacts, metadata.MasterRecordTypeID, []string{"Contact.Email"}, nil, full); again["eTag"] != etag {
		t.Fatal("eTag differs for equal input")
	}
	relabelled := contacts
	relabelled.Label = "People"
	if other := RelatedListInfo("Account", relabelled, metadata.MasterRecordTypeID, []string{"Contact.Email"}, nil, full); other["eTag"] == etag {
		t.Fatal("eTag equal for another label")
	}

	// A column the describe lacks is left out, also when the list came
	// from a wider describe.
	hidden := RelatedListInfo("Account", contacts, "", nil, nil, testDescriber(nil, []string{"Contact.Title"}))
	if got := columnNames(t, hidden); !slices.Equal(got, []string{"Name", "Phone"}) {
		t.Fatalf("columns with Title hidden %v", got)
	}
	if ref := hidden["listReference"].(map[string]any); ref["recordTypeId"] != nil {
		t.Fatalf("recordTypeId %#v, want null", ref["recordTypeId"])
	}
	if !reflect.DeepEqual(hidden["fields"], []string{}) {
		t.Fatalf("fields %#v, want []", hidden["fields"])
	}

	// One hop through a lookup of the child.
	members := RelatedList{ID: "CampaignMembers", Label: "Campaign History", Child: "CampaignMember", Field: "ContactId", Columns: []string{"Campaign.StartDate", "Status"}, FromLayout: true}
	hop := RelatedListInfo("Contact", members, "", nil, nil, full)
	if got := columnNames(t, hop); !slices.Equal(got, []string{"Campaign.StartDate", "Status"}) {
		t.Fatalf("hop columns %v", got)
	}
	start, _ := fieldOf(mustDescribe(t, "Campaign"), "StartDate")
	if c := hop["displayColumns"].([]any)[0].(map[string]any); c["dataType"] != "Date" || c["label"] != start.Label {
		t.Fatalf("hop column %#v", c)
	}
	for _, d := range []Describer{testDescriber(nil, []string{"Campaign.StartDate"}), testDescriber([]string{"Campaign"}, nil)} {
		if got := columnNames(t, RelatedListInfo("Contact", members, "", nil, nil, d)); !slices.Equal(got, []string{"Status"}) {
			t.Fatalf("hop columns with the hop hidden %v", got)
		}
	}

	// No sort: Id ascending. A descending sort.
	id, _ := fieldOf(contact, "Id")
	unsorted := contacts
	unsorted.Sort = nil
	want := []any{map[string]any{"fieldApiName": "Id", "isAscending": true, "label": id.Label}}
	if got := RelatedListInfo("Account", unsorted, "", nil, nil, full)["orderedByInfo"]; !reflect.DeepEqual(got, want) {
		t.Fatalf("orderedByInfo without a sort %#v", got)
	}
	opportunities := mustRelated(t, full, "Opportunities")
	order := RelatedListInfo("Account", opportunities, "", nil, nil, full)["orderedByInfo"].([]any)
	if len(order) != 1 || order[0].(map[string]any)["fieldApiName"] != "CloseDate" || order[0].(map[string]any)["isAscending"] != false {
		t.Fatalf("orderedByInfo %#v", order)
	}

	// A hidden child object or reference field gives no info.
	for _, d := range []Describer{testDescriber([]string{"Contact"}, nil), testDescriber(nil, []string{"Contact.AccountId"})} {
		if got := RelatedListInfo("Account", contacts, "", nil, nil, d); got != nil {
			t.Fatalf("info for a hidden list %#v", got)
		}
	}
}

func TestRelatedListSummaries(t *testing.T) {
	t.Parallel()
	full := testDescriber(nil, nil)
	lists := append(LayoutRelated(relatedLayout(t, full)), mustRelated(t, full, relatedOther))
	out := RelatedListSummaries("Account", metadata.MasterRecordTypeID, lists, full)
	if got := sortedKeys(out); !slices.Equal(got, []string{"eTag", "parentObjectApiName", "parentRecordTypeId", "relatedLists"}) {
		t.Fatalf("keys %v", got)
	}
	if out["parentObjectApiName"] != "Account" || out["parentRecordTypeId"] != metadata.MasterRecordTypeID {
		t.Fatalf("parent %#v %#v", out["parentObjectApiName"], out["parentRecordTypeId"])
	}
	if etag, _ := out["eTag"].(string); etag == "" {
		t.Fatalf("eTag %#v", out["eTag"])
	}
	entries := out["relatedLists"].([]any)
	ids := []string{}
	for _, e := range entries {
		ids = append(ids, e.(map[string]any)["relatedListId"].(string))
	}
	if !slices.Equal(ids, []string{"Contacts", "Opportunities"}) {
		t.Fatalf("relatedListIds %v", ids)
	}
	want := map[string]any{
		"entityLabel": "Contact", "entityLabelPlural": "Contacts", "fieldApiName": "AccountId", "keyPrefix": "003",
		"label": "Contacts", "objectApiName": "Contact", "parentFieldApiName": "Id", "relatedListId": "Contacts",
		"relatedListInfoUrl": "/services/data/v65.0/ui-api/related-list-info/Account/Contacts", "themeInfo": nil,
	}
	if !reflect.DeepEqual(entries[0], want) {
		t.Fatalf("Contacts entry %#v", entries[0])
	}
	// A child object the describe lacks is left out.
	hidden := RelatedListSummaries("Account", metadata.MasterRecordTypeID, lists, testDescriber([]string{"Contact"}, nil))
	if entries := hidden["relatedLists"].([]any); len(entries) != 1 || entries[0].(map[string]any)["relatedListId"] != "Opportunities" {
		t.Fatalf("entries with Contact hidden %#v", entries)
	}
}

func TestParseRelatedInfoParams(t *testing.T) {
	t.Parallel()
	parse := func(raw string) (RelatedInfoParams, error) {
		q, err := url.ParseQuery(raw)
		if err != nil {
			t.Fatalf("%s: %v", raw, err)
		}
		return ParseRelatedInfoParams(q)
	}
	for _, raw := range []string{"restrictColumnsToLayout=false", "restrictColumnsToLayout=FALSE", "restrictColumnsToLayout=true&restrictColumnsToLayout=false",
		"restrictColumnsToLayout=yes", "restrictColumnsToLayout=", "recordTypeId=a&recordTypeId=b", "fields=Na-me", "optionalFields=a,,b"} {
		_, err := parse(raw)
		wantAPIError(t, err, 400, codeIllegal, msgIllegal)
	}
	for _, raw := range []string{"fields=" + strings.Join(repeated("Name", 1001), ","),
		"fields=" + strings.Join(repeated("Name", 500), ",") + "&optionalFields=" + strings.Join(repeated("Title", 501), ",")} {
		_, err := parse(raw)
		wantAPIError(t, err, 400, codeIllegal, msgTooMany)
	}
	full := RelatedInfoParams{Fields: []string{"Title", "Contact.Email"}, Optional: []string{"Phone"}, RecordTypeID: "012000000000000AAA", HasRecordType: true}
	for _, c := range []struct {
		raw  string
		want RelatedInfoParams
	}{
		{"", RelatedInfoParams{}},
		{"restrictColumnsToLayout=true", RelatedInfoParams{}},
		{"restrictColumnsToLayout=TRUE", RelatedInfoParams{}},
		{"where=x&pageSize=abc&sortBy=", RelatedInfoParams{}},
		{"recordTypeId=", RelatedInfoParams{HasRecordType: true}},
		{"recordTypeId=012000000000000AAA&fields=Title,Contact.Email&optionalFields=Phone", full},
	} {
		got, err := parse(c.raw)
		if err != nil || !reflect.DeepEqual(got, c.want) {
			t.Fatalf("%q = %#v %v, want %#v", c.raw, got, err, c.want)
		}
	}
}

func TestParseRelatedBatchParams(t *testing.T) {
	t.Parallel()
	for _, raw := range []string{"restrictColumnsToLayout=false", "restrictColumnsToLayout=FALSE", "restrictColumnsToLayout=true&restrictColumnsToLayout=false",
		"restrictColumnsToLayout=yes", "restrictColumnsToLayout=", "recordTypeId=a&recordTypeId=b"} {
		q, _ := url.ParseQuery(raw)
		_, _, err := ParseRelatedBatchParams(q)
		wantAPIError(t, err, 400, codeIllegal, msgIllegal)
	}
	for _, raw := range []string{"", "restrictColumnsToLayout=true", "restrictColumnsToLayout=TRUE&fields=Na-me&pageSize=abc", "recordTypeId=", "recordTypeId=012x"} {
		q, _ := url.ParseQuery(raw)
		id, has, err := ParseRelatedBatchParams(q)
		wantID, wantHas := q.Get("recordTypeId"), q.Has("recordTypeId")
		if err != nil || id != wantID || has != wantHas {
			t.Fatalf("%q = %q %v %v", raw, id, has, err)
		}
	}
}

func TestParseRelatedListNames(t *testing.T) {
	t.Parallel()
	for _, raw := range []string{"", "a,,b", ",a", "a,"} {
		_, err := ParseRelatedListNames(raw)
		wantAPIError(t, err, 400, codeIllegal, msgIllegal)
	}
	names := repeated("Contacts", MaxBatchLists)
	if got, err := ParseRelatedListNames(strings.Join(names, ",")); err != nil || !slices.Equal(got, names) {
		t.Fatalf("20 names: %v %v", got, err)
	}
	_, err := ParseRelatedListNames(strings.Join(repeated("Contacts", MaxBatchLists+1), ","))
	wantAPIError(t, err, 400, codeIllegal, msgTooMany)
	if got, err := ParseRelatedListNames("Contacts,contacts,Contacts"); err != nil || !slices.Equal(got, []string{"Contacts", "contacts", "Contacts"}) {
		t.Fatalf("names as given: %v %v", got, err)
	}
}

// orderNames is the ORDER BY of q, each path dotted with "-" in front when
// descending.
func orderNames(q *soql.Query) []string {
	out := []string{}
	for _, item := range q.OrderBy {
		name := strings.Join(item.Value.(*soql.FieldRef).Path, ".")
		if item.Desc {
			name = "-" + name
		}
		out = append(out, name)
	}
	return out
}

func TestRelatedQueryTree(t *testing.T) {
	t.Parallel()
	full := testDescriber(nil, nil)
	contacts := mustRelated(t, full, "Contacts")
	const parentID = "001000000000001AAA"
	paths := []Path{{Object: "Contact", Hops: []string{"Name"}}, {Object: "Contact", Hops: []string{"Title"}}}
	sort := RelatedSort(contacts, nil, full)
	// Five sortBy names at most on a related list (D100-34): six are refused
	// before any query is built.
	if _, err := ParseListParams(url.Values{"sortBy": {"Name,Title,Phone,Email,Department,Fax"}}, RelatedPaging, MaxRelatedSort); err == nil {
		t.Fatal("six sortBy names accepted")
	}
	if _, err := ParseListParams(url.Values{"sortBy": {"Name,Title,Phone,Email,Department"}}, RelatedPaging, MaxRelatedSort); err != nil {
		t.Fatal("five sortBy names refused:", err)
	}
	q := RelatedQuery(contacts, parentID, paths, sort, Page{Size: 2, Offset: 4}, full)
	if got, want := boundNames(t, q), audited("Id", "Name", "Title"); !slices.Equal(got, want) {
		t.Fatalf("columns %v, want %v", got, want)
	}
	where, ok := q.Where.(*soql.Compare)
	if !ok || where.Op != "=" || !reflect.DeepEqual(where.Left, &soql.FieldRef{Path: []string{"AccountId"}}) || where.Right.Kind != soql.LitString || where.Right.Text != parentID {
		t.Fatalf("where %#v", q.Where)
	}
	if got := orderNames(q); !slices.Equal(got, []string{"Name", "Id"}) {
		t.Fatalf("order %v", got)
	}
	if q.Limit == nil || *q.Limit != 3 || q.Offset == nil || *q.Offset != 4 || q.ForView {
		t.Fatalf("limit %v, offset %v, forView %v", q.Limit, q.Offset, q.ForView)
	}

	// An id with quotes stays one string literal.
	const injected = `001' OR Name != '`
	where = RelatedQuery(contacts, injected, nil, nil, Page{Size: 1}, full).Where.(*soql.Compare)
	if where.Right.Kind != soql.LitString || where.Right.Text != injected {
		t.Fatalf("literal %#v", where.Right)
	}
	if text := soql.CanonicalQuery(RelatedQuery(contacts, injected, nil, nil, Page{Size: 1}, full)); !strings.Contains(text, `'001\' OR Name != \''`) {
		t.Fatalf("canonical text %s", text)
	}

	// sortBy: kept when every key is readable and sortable, else dropped
	// whole for the layout's sort.
	if got := RelatedSort(contacts, []SortKey{{Field: "Contact.Title", Desc: true}}, full); !reflect.DeepEqual(got, []SortKey{{Field: "Contact.Title", Desc: true}}) {
		t.Fatalf("valid sortBy %v", got)
	}
	hop := []SortKey{{Field: "Contact.Account.Owner.Email"}}
	if got := RelatedSort(contacts, hop, full); !reflect.DeepEqual(got, hop) {
		t.Fatalf("hop sortBy %v", got)
	}
	if description, _ := fieldOf(mustDescribe(t, "Contact"), "Description"); description.Sortable {
		t.Fatal("Contact.Description is sortable")
	}
	layoutSort := []SortKey{{Field: "Contact.Name"}}
	for _, c := range []struct {
		what  string
		asked []SortKey
		d     Describer
	}{
		{"hidden field", []SortKey{{Field: "Contact.Title", Desc: true}}, testDescriber(nil, []string{"Contact.Title"})},
		{"hidden field behind a hop", hop, testDescriber(nil, []string{"User.Email"})},
		{"unknown field", []SortKey{{Field: "Contact.NoSuch__c"}}, full},
		{"not sortable", []SortKey{{Field: "Contact.Description"}}, full},
		{"one bad key of two", []SortKey{{Field: "Contact.Title"}, {Field: "Contact.NoSuch__c"}}, full},
	} {
		if got := RelatedSort(contacts, c.asked, c.d); !reflect.DeepEqual(got, layoutSort) {
			t.Fatalf("%s: sort %v, want %v", c.what, got, layoutSort)
		}
	}
	sorted := RelatedQuery(contacts, parentID, nil, []SortKey{{Field: "Contact.Title", Desc: true}, {Field: "Contact.Account.Name"}}, Page{Size: 5}, full)
	if got := orderNames(sorted); !slices.Equal(got, []string{"-Title", "Account.Name", "Id"}) {
		t.Fatalf("order %v", got)
	}
	boundNames(t, sorted)
	if got := orderNames(RelatedQuery(contacts, parentID, nil, []SortKey{{Field: "Contact.Title"}, {Field: "Contact.id", Desc: true}}, Page{Size: 5}, full)); !slices.Equal(got, []string{"Title", "-Id"}) {
		t.Fatalf("order ending in Id %v", got)
	}
	// A key that does not walk is never ordered by.
	if got := orderNames(RelatedQuery(contacts, parentID, nil, []SortKey{{Field: "Contact.Na'me"}, {Field: "Contact.NoSuch__c"}}, Page{Size: 5}, full)); !slices.Equal(got, []string{"Id"}) {
		t.Fatalf("order with unchecked keys %v", got)
	}

	// No layout sort and nothing asked: no sort, ordered by Id.
	unsorted := contacts
	unsorted.Sort = nil
	if got := RelatedSort(unsorted, nil, full); got != nil {
		t.Fatalf("sort %v, want nil", got)
	}
	plain := RelatedQuery(unsorted, parentID, nil, nil, Page{Size: 1}, full)
	if got := orderNames(plain); !slices.Equal(got, []string{"Id"}) || *plain.Offset != 0 {
		t.Fatalf("order %v, offset %d", got, *plain.Offset)
	}
	boundNames(t, plain)

	// A hidden child object or reference field gives no query.
	for _, d := range []Describer{testDescriber([]string{"Contact"}, nil), testDescriber(nil, []string{"Contact.AccountId"})} {
		if q := RelatedQuery(contacts, parentID, paths, sort, Page{Size: 1}, d); q != nil {
			t.Fatalf("query %s for a hidden list", soql.CanonicalQuery(q))
		}
	}
}
