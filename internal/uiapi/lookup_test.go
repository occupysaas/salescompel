package uiapi

import (
	"encoding/json"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"testing"

	"salescompel/internal/records"
	"salescompel/internal/soql"
)

// TestLookupQueryTree (Security 7, D100-40): q reaches the TypeAhead tree
// only as one LIKE literal, its %, _ and backslash escaped in the pattern;
// the tree selects Id and the name field, orders by name then Id and asks
// for one row more than the page. Both trees bind.
func TestLookupQueryTree(t *testing.T) {
	t.Parallel()
	d := testDescriber(nil, nil)
	const q = `a%b_c'd\e`
	paths := LookupPaths("Account", "Name")
	tree := TypeAheadQuery("Account", "name", q, Page{Size: 10, Offset: 20}, paths, d)
	if tree == nil {
		t.Fatal("no tree")
	}
	cmp, ok := tree.Where.(*soql.Compare)
	if !ok || cmp.Op != "LIKE" {
		t.Fatalf("where %#v", tree.Where)
	}
	if left, ok := cmp.Left.(*soql.FieldRef); !ok || !reflect.DeepEqual(left.Path, []string{"Name"}) {
		t.Fatalf("left %#v", cmp.Left)
	}
	if cmp.Right.Kind != soql.LitString || cmp.Right.Text != `a%b_c'd\e%` || cmp.Right.Pattern != `a\%b\_c'd\\e%` {
		t.Fatalf("literal %#v", cmp.Right)
	}
	if tree.Limit == nil || *tree.Limit != 11 || tree.Offset == nil || *tree.Offset != 20 {
		t.Fatal("limit and offset", tree.Limit, tree.Offset)
	}
	order := []string{}
	for _, item := range tree.OrderBy {
		order = append(order, item.Value.(*soql.FieldRef).Path[0])
		if item.Desc {
			t.Fatal("descending", item)
		}
	}
	if !reflect.DeepEqual(order, []string{"Name", "Id"}) {
		t.Fatal("order", order)
	}
	rest := *tree
	rest.Where = nil
	raw, err := json.Marshal(&rest)
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range []string{"a%", "b_c", "c'd", `e%`} {
		if strings.Contains(string(raw), part) {
			t.Fatalf("q outside its literal: %s", raw)
		}
	}
	if got := boundNames(t, tree); !slices.Contains(got, "Id") || !slices.Contains(got, "Name") {
		t.Fatal("bound", got)
	}
	search := SearchQuery("Account", Page{Size: 10, Offset: 20}, paths, d)
	if search == nil || search.Where != nil || *search.Limit != 11 || *search.Offset != 20 {
		t.Fatalf("search tree %#v", search)
	}
	if raw, _ := json.Marshal(search); !strings.Contains(string(raw), `"Name"`) {
		t.Fatalf("search tree selects no name: %s", raw)
	}
	boundNames(t, search)
	if TypeAheadQuery("NoSuch__c", "Name", "abc", Page{Size: 1}, paths, d) != nil || TypeAheadQuery("Account", "NoSuch__c", "abc", Page{Size: 1}, paths, d) != nil {
		t.Fatal("tree for an undescribed object or field")
	}
}

// TestParseLookup checks every parameter and body rule of a lookup
// (D100-39 to D100-44, D100-46, G100-12) before anything is read.
func TestParseLookup(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("é", MaxLookupQuery)
	type want struct {
		code, message string
	}
	illegal := want{codeIllegal, msgIllegal}
	tooLong := want{codeIllegal, msgTooMany}
	invalid := want{codeInput, "Invalid request body"}
	parser := want{"JSON_PARSER_ERROR", "Expected a JSON object"}
	for _, c := range []struct {
		query, body string
		err         want
		check       func(LookupRequest) bool
	}{
		{"", "{}", want{}, func(r LookupRequest) bool {
			return r.Type == LookupRecent && r.Page == Page{Size: 25} && r.Target == "" && r.Q == ""
		}},
		{"page=3&pageSize=10", "{}", want{}, func(r LookupRequest) bool { return r.Page == Page{Size: 10, Offset: 20} }},
		{"page=201&pageSize=10", "{}", want{}, func(r LookupRequest) bool { return r.Page == Page{Size: 10, Offset: 2000} }},
		{"page=1&page=2", "{}", want{}, func(r LookupRequest) bool { return r.Page.Offset == 25 }},
		{"page=0", "{}", illegal, nil},
		{"page=", "{}", illegal, nil},
		{"page=-1", "{}", illegal, nil},
		{"pageSize=201", "{}", illegal, nil},
		{"pageSize=", "{}", illegal, nil},
		{"page=202&pageSize=10", "{}", illegal, nil},
		{"searchType=typeahead&q=Acm", "{}", illegal, nil},
		{"searchType=", "{}", illegal, nil},
		{"searchType=Other", "{}", illegal, nil},
		{"searchType=TypeAhead&q=Ac", "{}", illegal, nil},
		{"searchType=TypeAhead", "{}", illegal, nil},
		{"searchType=TypeAhead&q=Acm", "{}", want{}, func(r LookupRequest) bool { return r.Type == LookupTypeAhead && r.Q == "Acm" }},
		{"searchType=Search&q=A", "{}", illegal, nil},
		{"searchType=Search&q=Ac", "{}", want{}, func(r LookupRequest) bool { return r.Type == LookupSearch && r.Terms.TSQuery() == `'ac':*` }},
		{"searchType=Search&q=Acme+b", "{}", want{}, func(r LookupRequest) bool { return r.Terms.TSQuery() == `'acme':*` }},
		{"searchType=Search&q=a+b", "{}", want{}, func(r LookupRequest) bool { return r.Q == "a b" && r.Terms.TSQuery() == "" }},
		{"searchType=Recent&q=zzz", "{}", want{}, func(r LookupRequest) bool { return r.Type == LookupRecent && r.Q == "zzz" }},
		{"q=" + url.QueryEscape(long), "{}", want{}, func(r LookupRequest) bool { return r.Q == long }},
		{"q=" + url.QueryEscape(long+"é"), "{}", tooLong, nil},
		{"searchType=TypeAhead&q=" + url.QueryEscape(long+"é"), "{}", tooLong, nil},
		{"q=ab%00", "{}", illegal, nil},
		{"searchType=TypeAhead&q=ab%00c", "{}", illegal, nil},
		{"searchType=Search&q=%FF%FF%FF", "{}", illegal, nil},
		{"orderBy=Name", "{}", illegal, nil},
		{"orderBy=Name&orderBy=", "{}", want{}, nil},
		{"orderBy=", "{}", want{}, nil},
		{"targetApiName=", "{}", illegal, nil},
		{"targetApiName=contact", "{}", want{}, func(r LookupRequest) bool { return r.Target == "contact" }},
		{"other=1&where=x", "{}", want{}, nil},
		{"", "", parser, nil},
		{"", "[]", parser, nil},
		{"", "{} {}", parser, nil},
		{"", `{"sourceRecord":null}`, want{}, nil},
		{"", `{"x":1}`, invalid, nil},
		{"", `{"sourceRecord":{}}`, invalid, nil},
		{"", `{"sourceRecord":[]}`, invalid, nil},
		{"", `{"sourceRecord":{"fields":null}}`, invalid, nil},
		{"", `{"sourceRecord":{"fields":{}}}`, invalid, nil},
		{"", `{"sourceRecord":{"fields":{"id":null}}}`, invalid, nil},
		{"", `{"sourceRecord":{"fields":{"Id":"bad"}}}`, invalid, nil},
		{"", `{"sourceRecord":{"fields":{"Id":""}}}`, invalid, nil},
		{"", `{"sourceRecord":{"fields":{"Id":7}}}`, invalid, nil},
		{"", `{"sourceRecord":{"fields":{"Id":null},"other":1}}`, invalid, nil},
		{"", `{"sourceRecord":null,"sourceRecord":null}`, invalid, nil},
		{"", `{"sourceRecord":{"fields":{"Id":null,"Id":null}}}`, invalid, nil},
		{"", `{"sourceRecord":{"fields":{"Id":"001000000000001"}}}`, want{}, nil},
		{"", `{"sourceRecord":{"fields":{"Id":"001000000000001AAA","Name":"x"}}}`, want{}, nil},
		{"", `{"sourceRecord":{"apiName":"Account","allowSaveOnDuplicate":true,"fields":{"Id":null,"Name":"x"}}}`, want{}, nil},
		{"", `{"sourceRecord":{"apiName":7,"allowSaveOnDuplicate":"yes","fields":{"Id":null}}}`, want{}, nil},
	} {
		q, err := ListQuery(c.query)
		if err != nil {
			t.Fatal(c.query, err)
		}
		req, err := ParseLookup(q, strings.NewReader(c.body), LookupPaging)
		if c.err.code != "" {
			wantAPIError(t, err, 400, c.err.code, c.err.message)
			continue
		}
		if err != nil {
			t.Fatalf("%q %s: %v", c.query, c.body, err)
		}
		if c.check != nil && !c.check(req) {
			t.Fatalf("%q %s: %+v", c.query, c.body, req)
		}
	}
	if _, err := ParseLookup(url.Values{}, nil, LookupPaging); err == nil {
		t.Fatal("no body accepted")
	}
}

// TestSearchTerms: q is literal in a Search, and only its last term matches
// as a prefix, the implied trailing wildcard (D100-41).
func TestSearchTerms(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ q, want string }{
		{"Ac", `'ac':*`},
		{"Ac ", `'ac':*`},
		{"acme corp", `('acme' & 'corp':*)`},
		// *, ? and the keyword AND are data: no wildcard, no operator.
		{"ab* cd? AND", `(('ab*' & 'cd?') & 'and':*)`},
		{`ab'c (de) "fg"`, `(('ab''c' & '(de)') & '"fg"':*)`},
		// A word of one character, * aside, is dropped: the search parser
		// refuses it, and "Acme C" is typed on the way to "Acme Corp".
		{"Acme C", `'acme':*`},
		{"a Acme", `'acme':*`},
		{"Smith - Jones", `('smith' & 'jones':*)`},
		{"x* ab ( )", `'ab':*`},
		{"AND b", `'and':*`},
	} {
		terms, err := SearchTerms(c.q)
		if err != nil {
			t.Fatalf("%q: %v", c.q, err)
		}
		if got := terms.TSQuery(); got != c.want {
			t.Fatalf("%q: %s, want %s", c.q, got, c.want)
		}
	}
	// No word of two characters: no terms, the zero value, not a refusal.
	for _, q := range []string{"  ", "a b", "a* *", "- ("} {
		terms, err := SearchTerms(q)
		if err != nil || terms.TSQuery() != "" {
			t.Fatalf("%q: %q %v", q, terms.TSQuery(), err)
		}
	}
}

// TestFieldTargets (D100-38): a visible reference field and the real
// objects it points to that the caller can see; a hidden, a non-reference
// and an unknown field are not found.
func TestFieldTargets(t *testing.T) {
	t.Parallel()
	full := testDescriber(nil, nil)
	noLead := testDescriber([]string{"Lead"}, nil)
	hiddenField := testDescriber(nil, []string{"Contact.AccountId"})
	for _, c := range []struct {
		d             Describer
		object, field string
		name          string
		want          []string
		ok            bool
	}{
		{full, "Contact", "AccountId", "AccountId", []string{"Account"}, true},
		{full, "Contact", "accountid", "AccountId", []string{"Account"}, true},
		{full, "Task", "WhoId", "WhoId", []string{"Contact", "Lead"}, true},
		{noLead, "Task", "WhoId", "WhoId", []string{"Contact"}, true},
		{full, "Account", "ParentId", "ParentId", []string{"Account"}, true},
		{full, "Contact", "LastName", "", nil, false},
		{full, "Contact", "NoSuch", "", nil, false},
		{hiddenField, "Contact", "AccountId", "", nil, false},
	} {
		o, ok := c.d(c.object)
		if !ok {
			t.Fatal("no", c.object)
		}
		f, targets, ok := FieldTargets(o, c.field, c.d)
		if ok != c.ok || f.Name != c.name || !reflect.DeepEqual(targets, c.want) {
			t.Fatalf("%s.%s: %q %v %v", c.object, c.field, f.Name, targets, ok)
		}
	}
	if got, err := NarrowTargets([]string{"Contact", "Lead"}, "lead"); err != nil || !reflect.DeepEqual(got, []string{"Lead"}) {
		t.Fatal(got, err)
	}
	for _, name := range []string{"Name", "Opportunity"} {
		_, err := NarrowTargets([]string{"Contact", "Lead"}, name)
		wantAPIError(t, err, 400, codeIllegal, msgIllegal)
	}
	if name, ok := LookupNameField(mustDescribe(t, "Account")); !ok || name != "Name" {
		t.Fatal(name, ok)
	}
	if _, ok := LookupNameField(describedBy(t, testDescriber(nil, []string{"Account.Name"}), "Account")); ok {
		t.Fatal("name field of a describe without one")
	}
}

// TestLookupCollection: the keys of a lookup page and its page-number tokens
// (Shapes, "Lookup results").
func TestLookupCollection(t *testing.T) {
	t.Parallel()
	keys := []string{"count", "currentPageToken", "currentPageUrl", "fields", "listInfoETag", "listReference", "nextPageToken", "nextPageUrl", "optionalFields", "pageSize", "previousPageToken", "previousPageUrl", "records", "searchTerm", "sortBy", "where"}
	for _, c := range []struct {
		p                       Page
		more                    bool
		current, next, previous any
	}{
		{Page{Size: 10, Offset: 10}, true, "2", "3", "1"},
		{Page{Size: 10, Offset: 10}, false, "2", nil, "1"},
		{Page{Size: 10}, true, "1", "2", nil},
		{Page{Size: 10, Offset: 1990}, true, "200", "201", "199"},
		{Page{Size: 10, Offset: 2000}, true, "201", nil, "200"},
	} {
		recs := []Record{{"id": "x"}}
		out := LookupCollection(c.p, recs, c.more, "Acm")
		if len(out) != len(keys) {
			t.Fatal("keys", out)
		}
		for _, k := range keys {
			if _, ok := out[k]; !ok {
				t.Fatal("missing", k)
			}
		}
		if out["currentPageToken"] != c.current || out["nextPageToken"] != c.next || out["previousPageToken"] != c.previous {
			t.Fatalf("%+v: %v %v %v", c.p, out["currentPageToken"], out["nextPageToken"], out["previousPageToken"])
		}
		if out["count"] != 1 || out["pageSize"] != c.p.Size || out["searchTerm"] != "Acm" || out["sortBy"] != nil || out["listReference"] != nil {
			t.Fatal(out)
		}
	}
	if raw, _ := json.Marshal(LookupCollection(Page{Size: 25}, nil, false, nil)); !strings.Contains(string(raw), `"records":[]`) || !strings.Contains(string(raw), `"searchTerm":null`) || !strings.Contains(string(raw), `"fields":[]`) {
		t.Fatal(string(raw))
	}
}

// describedBy is d's describe of object.
func describedBy(t *testing.T, d Describer, object string) records.Object {
	t.Helper()
	o, ok := d(object)
	if !ok {
		t.Fatal("no", object)
	}
	return o
}
