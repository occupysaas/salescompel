package uiapi

import (
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"testing"
)

func TestParseListParams(t *testing.T) {
	t.Parallel()
	page := Page{Size: 50}
	cases := []struct {
		name    string
		q       url.Values
		maxSort int
		want    ListParams
		message string // empty: success; else an ILLEGAL_QUERY_PARAMETER_VALUE message
	}{
		{name: "nothing", q: url.Values{}, maxSort: MaxListSort, want: ListParams{Page: page}},
		{
			name: "fields and optionalFields in order", q: url.Values{"fields": {"Name,Account.Name"}, "optionalFields": {"Phone"}}, maxSort: MaxListSort,
			want: ListParams{Fields: []string{"Name", "Account.Name"}, Optional: []string{"Phone"}, Page: page},
		},
		{name: "repeated fields combined", q: url.Values{"fields": {"Name", "", "Phone"}}, maxSort: MaxListSort, want: ListParams{Fields: []string{"Name", "Phone"}, Page: page}},
		{name: "repeated pageSize last counts", q: url.Values{"pageSize": {"5", "7"}}, maxSort: MaxListSort, want: ListParams{Page: Page{Size: 7}}},
		{name: "repeated pageToken last counts", q: url.Values{"pageToken": {"2", "4"}}, maxSort: MaxListSort, want: ListParams{Page: Page{Size: 50, Offset: 4}}},
		{name: "bad pageSize refused", q: url.Values{"pageSize": {"0"}}, maxSort: MaxListSort, message: msgIllegal},
		{name: "bad pageToken refused", q: url.Values{"pageToken": {"2001"}}, maxSort: MaxListSort, message: msgIllegal},
		{name: "empty pageSize refused", q: url.Values{"pageSize": {""}}, maxSort: MaxListSort, message: msgIllegal},
		{name: "empty pageToken refused", q: url.Values{"pageToken": {""}}, maxSort: MaxListSort, message: msgIllegal},
		{name: "last pageSize empty refused", q: url.Values{"pageSize": {"5", ""}}, maxSort: MaxListSort, message: msgIllegal},
		{name: "empty pageSize before the last ignored", q: url.Values{"pageSize": {"", "5"}}, maxSort: MaxListSort, want: ListParams{Page: Page{Size: 5}}},
		{
			name: "sortBy two keys", q: url.Values{"sortBy": {"-CreatedDate,Name"}}, maxSort: MaxRelatedSort,
			want: ListParams{Page: page, SortBy: []SortKey{{Field: "CreatedDate", Desc: true}, {Field: "Name"}}},
		},
		{name: "sortBy one key on a list", q: url.Values{"sortBy": {"-Name"}}, maxSort: MaxListSort, want: ListParams{Page: page, SortBy: []SortKey{{Field: "Name", Desc: true}}}},
		{name: "sortBy two keys on a list refused", q: url.Values{"sortBy": {"-CreatedDate,Name"}}, maxSort: MaxListSort, message: msgTooMany},
		{name: "sortBy repeated values counted together", q: url.Values{"sortBy": {"Name", "Phone"}}, maxSort: MaxListSort, message: msgTooMany},
		{name: "five sort keys", q: url.Values{"sortBy": {"A,B,C", "D,E"}}, maxSort: MaxRelatedSort, want: ListParams{Page: page, SortBy: []SortKey{{Field: "A"}, {Field: "B"}, {Field: "C"}, {Field: "D"}, {Field: "E"}}}},
		{name: "six sort keys refused", q: url.Values{"sortBy": {"A,B,C", "D,E,F"}}, maxSort: MaxRelatedSort, message: msgTooMany},
		{name: "empty sortBy adds nothing", q: url.Values{"sortBy": {""}}, maxSort: MaxListSort, want: ListParams{Page: page}},
		{name: "sortBy dash alone refused", q: url.Values{"sortBy": {"-"}}, maxSort: MaxRelatedSort, message: msgIllegal},
		{name: "sortBy double dash refused", q: url.Values{"sortBy": {"--Name"}}, maxSort: MaxRelatedSort, message: msgIllegal},
		{name: "sortBy trailing comma refused", q: url.Values{"sortBy": {"Name,"}}, maxSort: MaxRelatedSort, message: msgIllegal},
		{name: "sortBy bad name refused", q: url.Values{"sortBy": {"Name DESC"}}, maxSort: MaxRelatedSort, message: msgIllegal},
		{name: "empty where refused", q: url.Values{"where": {""}}, maxSort: MaxListSort, message: msgIllegal},
		{name: "where refused", q: url.Values{"where": {`{"Name":{"eq":"x"}}`}}, maxSort: MaxListSort, message: msgIllegal},
		{name: "searchTerm refused", q: url.Values{"searchTerm": {"x"}}, maxSort: MaxListSort, message: msgIllegal},
		{name: "name starting with a digit refused", q: url.Values{"fields": {"1abc"}}, maxSort: MaxListSort, message: msgIllegal},
		{name: "empty segment refused", q: url.Values{"fields": {"a..b"}}, maxSort: MaxListSort, message: msgIllegal},
		{name: "space refused", q: url.Values{"optionalFields": {"a b"}}, maxSort: MaxListSort, message: msgIllegal},
		{name: "quote refused", q: url.Values{"fields": {"Name'"}}, maxSort: MaxListSort, message: msgIllegal},
		{name: "empty element refused", q: url.Values{"fields": {"Name,,Phone"}}, maxSort: MaxListSort, message: msgIllegal},
		{name: "seven segments accepted by the parse, Qualify checks again", q: url.Values{"fields": {"A.B.C.D.E.F.G"}}, maxSort: MaxListSort, want: ListParams{Fields: []string{"A.B.C.D.E.F.G"}, Page: page}},
		{name: "eight segments refused", q: url.Values{"fields": {"A.B.C.D.E.F.G.H"}}, maxSort: MaxListSort, message: msgTooMany},
		{name: "unknown and query includeColumnLabels ignored", q: url.Values{"bogus": {"x"}, "includeColumnLabels": {"true"}}, maxSort: MaxListSort, want: ListParams{Page: page}},
		{name: "1,000 entries", q: url.Values{"fields": {strings.Join(repeated("Name", MaxFieldEntries), ",")}}, maxSort: MaxListSort, want: ListParams{Fields: repeated("Name", MaxFieldEntries), Page: page}},
		{name: "1,001 entries refused", q: url.Values{"fields": {strings.Join(repeated("Name", MaxFieldEntries+1), ",")}}, maxSort: MaxListSort, message: msgTooMany},
		{name: "1,001 entries across lists refused", q: url.Values{"fields": repeated("Name", 500), "optionalFields": repeated("Phone", 501)}, maxSort: MaxListSort, message: msgTooMany},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			got, err := ParseListParams(c.q, ListPaging, c.maxSort)
			if c.message != "" {
				wantAPIError(t, err, http.StatusBadRequest, codeIllegal, c.message)
				return
			}
			if err != nil {
				t.Fatalf("ParseListParams: %v", err)
			}
			if !reflect.DeepEqual(got, c.want) {
				t.Fatalf("ParseListParams = %+v, want %+v", got, c.want)
			}
		})
	}

	every := `{"fields":["Name"],"optionalFields":["Account.Name"],"sortBy":["-Name","Phone"],"pageSize":10,` +
		`"pageToken":"20","includeColumnLabels":true,"where":null,"searchTerm":null}`
	nulls := `{"fields":null,"optionalFields":null,"sortBy":null,"pageSize":null,"pageToken":null,` +
		`"includeColumnLabels":null,"where":null,"searchTerm":null}`
	tooManyFields := `{"fields":["` + strings.Join(repeated("Name", 600), `","`) + `"],"optionalFields":["` +
		strings.Join(repeated("Phone", 401), `","`) + `"]}`
	bodies := []struct {
		name, body string
		want       ListParams
		code       string // empty: success
	}{
		{
			name: "every member", body: every,
			want: ListParams{
				Fields: []string{"Name"}, Optional: []string{"Account.Name"}, Page: Page{Size: 10, Offset: 20},
				SortBy: []SortKey{{Field: "Name", Desc: true}, {Field: "Phone"}}, ColumnLabels: true,
			},
		},
		{name: "null members absent", body: nulls, want: ListParams{Page: Page{Size: ListPaging.Default}}},
		{name: "empty object", body: ` {} `, want: ListParams{Page: page}},
		{name: "empty arrays", body: `{"fields":[],"sortBy":[]}`, want: ListParams{Page: page}},
		{name: "includeColumnLabels false", body: `{"includeColumnLabels":false}`, want: ListParams{Page: page}},
		{name: "repeated member refused", body: `{"pageSize":5,"pageSize":7}`, code: codeInput},
		{name: "repeated where with null last refused", body: `{"where":"x","where":null}`, code: codeInput},
		{name: "repeated searchTerm with null last refused", body: `{"searchTerm":"x","searchTerm":null}`, code: codeInput},
		{name: "repeated searchTerm with null first refused", body: `{"searchTerm":null,"searchTerm":"x"}`, code: codeInput},
		{name: "repeated fields refused", body: `{"fields":["Name"],"fields":null}`, code: codeInput},
		{name: "where null accepted", body: `{"where":null}`, want: ListParams{Page: page}},
		{name: "where string refused", body: `{"where":"x"}`, code: codeInput},
		{name: "where empty string refused", body: `{"where":""}`, code: codeInput},
		{name: "where object refused", body: `{"where":{}}`, code: codeInput},
		{name: "searchTerm refused", body: `{"searchTerm":"x"}`, code: codeInput},
		{name: "unknown member refused", body: `{"bogus":1}`, code: codeInput},
		{name: "member case differs refused", body: `{"Fields":["Name"]}`, code: codeInput},
		{name: "pageSize string refused", body: `{"pageSize":"5"}`, code: codeInput},
		{name: "pageSize fraction refused", body: `{"pageSize":1.5}`, code: codeInput},
		{name: "pageSize exponent refused", body: `{"pageSize":1e3}`, code: codeInput},
		{name: "pageSize negative refused", body: `{"pageSize":-1}`, code: codeInput},
		{name: "pageSize zero refused", body: `{"pageSize":0}`, code: codeInput},
		{name: "pageSize past max refused", body: `{"pageSize":2001}`, code: codeInput},
		{name: "pageToken number refused", body: `{"pageToken":5}`, code: codeInput},
		{name: "pageToken past max refused", body: `{"pageToken":"2001"}`, code: codeInput},
		{name: "pageToken empty refused", body: `{"pageToken":""}`, code: codeInput},
		{name: "pageSize empty string refused", body: `{"pageSize":""}`, code: codeInput},
		{name: "fields string refused", body: `{"fields":"Name"}`, code: codeInput},
		{name: "fields number element refused", body: `{"fields":[1]}`, code: codeInput},
		{name: "fields null element refused", body: `{"fields":[null]}`, code: codeInput},
		{name: "fields bad name refused", body: `{"optionalFields":["a b"]}`, code: codeInput},
		{name: "fields comma list refused", body: `{"fields":["Name,Phone"]}`, code: codeInput},
		{name: "fields past the entry limit refused", body: tooManyFields, code: codeInput},
		{name: "sortBy dash refused", body: `{"sortBy":["-"]}`, code: codeInput},
		{name: "sortBy past maxSort refused", body: `{"sortBy":["A","B","C","D","E","F"]}`, code: codeInput},
		{name: "includeColumnLabels string refused", body: `{"includeColumnLabels":"true"}`, code: codeInput},
		{name: "malformed JSON", body: `{"fields":`, code: codeParser},
		{name: "two objects", body: `{}{}`, code: codeParser},
		{name: "array", body: `[]`, code: codeParser},
		{name: "empty body", body: ``, code: codeParser},
	}
	for _, c := range bodies {
		t.Run("body "+c.name, func(t *testing.T) {
			t.Parallel()
			got, err := DecodeListBody(strings.NewReader(c.body), ListPaging, MaxRelatedSort)
			switch c.code {
			case codeInput:
				wantAPIError(t, err, http.StatusBadRequest, codeInput, msgBody)
				return
			case codeParser:
				wantAPIError(t, err, http.StatusBadRequest, codeParser, msgNotObject)
				return
			}
			if err != nil {
				t.Fatalf("DecodeListBody: %v", err)
			}
			want := c.want
			want.Body = true // read from a body (QualifyList)
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("DecodeListBody = %+v, want %+v", got, want)
			}
		})
	}
	_, err := DecodeListBody(nil, ListPaging, MaxRelatedSort)
	wantAPIError(t, err, http.StatusBadRequest, codeParser, msgNotObject)
}

func TestQualify(t *testing.T) {
	t.Parallel()
	got, err := Qualify("Contact", []string{"Name", "Contact.Name", "Account.Name", "contact.Name", "Contact"})
	want := []string{"Contact.Name", "Contact.Name", "Contact.Account.Name", "contact.Name", "Contact.Contact"}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("Qualify = %q, %v; want %q", got, err, want)
	}
	if got, err := Qualify("Contact", nil); got != nil || err != nil {
		t.Fatalf("Qualify(nil) = %q, %v; want nil", got, err)
	}
	in := []string{"Contact.Name"}
	out, err := Qualify("Contact", in)
	if err != nil {
		t.Fatalf("Qualify: %v", err)
	}
	out[0] = "changed"
	if in[0] != "Contact.Name" {
		t.Fatalf("Qualify returned its input slice: %q", in)
	}
	keys, err := QualifySort("Contact", []SortKey{{Field: "Name", Desc: true}, {Field: "Contact.Email"}, {Field: "Account.Name", Desc: true}})
	wantSort := []SortKey{{Field: "Contact.Name", Desc: true}, {Field: "Contact.Email"}, {Field: "Contact.Account.Name", Desc: true}}
	if err != nil || !reflect.DeepEqual(keys, wantSort) {
		t.Fatalf("QualifySort = %+v, %v; want %+v", keys, err, wantSort)
	}
	if got, err := QualifySort("Contact", nil); got != nil || err != nil {
		t.Fatalf("QualifySort(nil) = %+v, %v; want nil", got, err)
	}

	// Seven segments pass the parse; relative, they are eight once Contact
	// is in front (six hops), qualified they stay seven.
	relative, qualified := "A.B.C.D.E.F.G", "Contact.A.B.C.D.E.F"
	_, err = Qualify("Contact", []string{"Name", relative})
	wantAPIError(t, err, http.StatusBadRequest, codeIllegal, msgTooMany)
	if got, err := Qualify("Contact", []string{qualified}); err != nil || !reflect.DeepEqual(got, []string{qualified}) {
		t.Fatalf("Qualify(%q) = %q, %v; want it unchanged", qualified, got, err)
	}
	_, err = QualifySort("Contact", []SortKey{{Field: "Name"}, {Field: relative, Desc: true}})
	wantAPIError(t, err, http.StatusBadRequest, codeIllegal, msgTooMany)
	if got, err := QualifySort("Contact", []SortKey{{Field: qualified, Desc: true}}); err != nil || !reflect.DeepEqual(got, []SortKey{{Field: qualified, Desc: true}}) {
		t.Fatalf("QualifySort(%q) = %+v, %v; want it unchanged", qualified, got, err)
	}
	t.Run("QualifyList", func(t *testing.T) {
		t.Parallel()
		lp := ListParams{Fields: []string{"Name"}, Optional: []string{"Contact.Email"}, SortBy: []SortKey{{Field: "Name", Desc: true}}, Page: Page{Size: 3, Offset: 6}, ColumnLabels: true}
		want := ListParams{Fields: []string{"Contact.Name"}, Optional: []string{"Contact.Email"}, SortBy: []SortKey{{Field: "Contact.Name", Desc: true}}, Page: Page{Size: 3, Offset: 6}, ColumnLabels: true}
		got, err := QualifyList("Contact", lp)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("QualifyList = %+v, %v; want %+v", got, err, want)
		}
		// Qualifying again changes nothing.
		if again, err := QualifyList("Contact", got); err != nil || !reflect.DeepEqual(again, want) {
			t.Fatalf("QualifyList twice = %+v, %v", again, err)
		}
		// One hop too many: the query's refusal, or the body's (D100-02),
		// in each of the three lists.
		for _, bad := range []ListParams{{Fields: []string{relative}}, {Optional: []string{relative}}, {SortBy: []SortKey{{Field: relative}}}} {
			_, err := QualifyList("Contact", bad)
			wantAPIError(t, err, http.StatusBadRequest, codeIllegal, msgTooMany)
			bad.Body = true
			_, err = QualifyList("Contact", bad)
			wantAPIError(t, err, http.StatusBadRequest, codeInput, msgBody)
		}
	})
	if s := (SortKey{Field: "Name", Desc: true}).String(); s != "-Name" {
		t.Fatalf("SortKey.String = %q", s)
	}
}

// TestListQuery: a query url.URL.Query would cut short is refused, so a
// where, searchTerm or sortBy in it never goes unseen (D100-46).
func TestListQuery(t *testing.T) {
	t.Parallel()
	for _, raw := range []string{"where=a;b", "searchTerm=100%", "sortBy=%zz", "fields=Name;sortBy=Phone", "pageSize=2&where=%"} {
		_, err := ListQuery(raw)
		wantAPIError(t, err, http.StatusBadRequest, codeIllegal, msgIllegal)
	}
	q, err := ListQuery("fields=Name&fields=Phone&sortBy=-Name&pageSize=")
	want := url.Values{"fields": {"Name", "Phone"}, "sortBy": {"-Name"}, "pageSize": {""}}
	if err != nil || !reflect.DeepEqual(q, want) {
		t.Fatalf("ListQuery = %v, %v; want %v", q, err, want)
	}
}

func FuzzParseListParams(f *testing.F) {
	for _, seed := range []string{
		"fields=Name,Account.Name&optionalFields=Phone&pageSize=5&pageToken=10&sortBy=-Name",
		"fields=Name'%20OR%20'1'='1&sortBy=Name",
		"sortBy=Name%25&pageSize=%2A",
		`fields=Name\&sortBy=-*`,
		"fields=SELECT+Id+FROM+Contact&sortBy=Name%27DROP",
		"sortBy=A,B,C,D,E,F&pageSize=2001",
		"pageToken=-1&pageSize=1e3",
		"fields=a..b,_x,%C3%A9",
		"where=a;b&sortBy=Name",
		"searchTerm=100%",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, s string) {
		// The raw query as the handler reads it: one that doesn't parse is
		// refused before ParseListParams, never read in part.
		q, err := ListQuery(s)
		if err != nil {
			if _, perr := url.ParseQuery(s); perr == nil {
				t.Fatalf("ListQuery refused %q, which parses", s)
			}
			return
		}
		lp, err := ParseListParams(q, ListPaging, MaxRelatedSort)
		if err != nil {
			return
		}
		if lp.Page.Size < 1 || lp.Page.Size > ListPaging.Max || lp.Page.Offset < 0 || lp.Page.Offset > MaxOffset {
			t.Fatalf("page %+v out of range", lp.Page)
		}
		if len(lp.SortBy) > MaxRelatedSort {
			t.Fatalf("%d sort keys", len(lp.SortBy))
		}
		if len(lp.Fields)+len(lp.Optional) > MaxFieldEntries {
			t.Fatalf("%d field entries", len(lp.Fields)+len(lp.Optional))
		}
		names := append(append([]string{}, lp.Fields...), lp.Optional...)
		for _, k := range lp.SortBy {
			names = append(names, k.Field)
		}
		for _, name := range names {
			if checkListName(name) != nil || strings.ContainsAny(name, " '\"%*\\,;-") {
				t.Fatalf("name %q passed the check", name)
			}
		}
	})
}
