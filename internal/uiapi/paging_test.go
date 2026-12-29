package uiapi

import (
	"net/http"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

func TestParsePaging(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name     string
		pg       Paging
		def, max int
	}{
		{"list", ListPaging, 50, 2000},
		{"summary", SummaryPaging, 20, 2000},
		{"related", RelatedPaging, 50, 1999},
		{"lookup", LookupPaging, 25, 200},
	} {
		if c.pg.MaxOffset != MaxOffset {
			t.Fatalf("%s: MaxOffset = %d", c.name, c.pg.MaxOffset)
		}
		if got, err := ParsePage("", "", c.pg); err != nil || got != (Page{Size: c.def}) {
			t.Fatalf("%s default: %+v, %v", c.name, got, err)
		}
		if got, err := ParsePage(strconv.Itoa(c.max), "", c.pg); err != nil || got != (Page{Size: c.max}) {
			t.Fatalf("%s max: %+v, %v", c.name, got, err)
		}
		_, err := ParsePage(strconv.Itoa(c.max+1), "", c.pg)
		wantAPIError(t, err, http.StatusBadRequest, codeIllegal, msgIllegal)
	}

	cases := []struct {
		name, size, token string
		pg                Paging
		want              Page
		bad               bool
	}{
		{name: "both", size: "10", token: "20", pg: ListPaging, want: Page{Size: 10, Offset: 20}},
		{name: "leading zero", size: "07", pg: ListPaging, want: Page{Size: 7}},
		{name: "zero", size: "0", pg: ListPaging, bad: true},
		{name: "negative", size: "-1", pg: ListPaging, bad: true},
		{name: "plus sign", size: "+5", pg: ListPaging, bad: true},
		{name: "leading space", size: " 5", pg: ListPaging, bad: true},
		{name: "trailing space", size: "5 ", pg: ListPaging, bad: true},
		{name: "past list max", size: "2001", pg: ListPaging, bad: true},
		{name: "past related max", size: "2000", pg: RelatedPaging, bad: true},
		{name: "letters", size: "abc", pg: ListPaging, bad: true},
		{name: "exponent", size: "1e3", pg: ListPaging, bad: true},
		{name: "hex", size: "0x10", pg: ListPaging, bad: true},
		{name: "decimal point", size: "5.0", pg: ListPaging, bad: true},
		{name: "ten digits", size: "1000000000", pg: ListPaging, bad: true},
		{name: "ten digits zero padded", size: "0000000005", pg: ListPaging, bad: true},
		{name: "huge", size: "99999999999999999999999", pg: ListPaging, bad: true},
		{name: "non-ascii digit", size: "\u0665", pg: ListPaging, bad: true},
		{name: "token at max", token: "2000", pg: ListPaging, want: Page{Size: 50, Offset: 2000}},
		{name: "token zero", token: "0", pg: ListPaging, want: Page{Size: 50}},
		{name: "token past max", token: "2001", pg: ListPaging, bad: true},
		{name: "token negative", token: "-1", pg: ListPaging, bad: true},
		{name: "token letters", token: "abc", pg: ListPaging, bad: true},
		{name: "token ten digits", token: "9999999999", pg: ListPaging, bad: true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			got, err := ParsePage(c.size, c.token, c.pg)
			if c.bad {
				wantAPIError(t, err, http.StatusBadRequest, codeIllegal, msgIllegal)
				return
			}
			if err != nil || got != c.want {
				t.Fatalf("ParsePage(%q, %q) = %+v, %v; want %+v", c.size, c.token, got, err, c.want)
			}
		})
	}

	lookups := []struct {
		page, size string
		want       Page
		bad        bool
	}{
		{page: "", size: "", want: Page{Size: 25}},
		{page: "1", size: "", want: Page{Size: 25}},
		{page: "2", size: "10", want: Page{Size: 10, Offset: 10}},
		{page: "81", size: "25", want: Page{Size: 25, Offset: 2000}},
		{page: "82", size: "25", bad: true},
		{page: "0", bad: true},
		{page: "-1", bad: true},
		{page: "1e3", bad: true},
		{page: "999999999", size: "200", bad: true},
		{page: "1", size: "201", bad: true},
		{page: "1", size: "0", bad: true},
		{page: "286", size: "7", want: Page{Size: 7, Offset: 1995}}, // 7 does not divide 2000
		{page: "287", size: "7", bad: true},
		{page: "14", size: "150", want: Page{Size: 150, Offset: 1950}},
		{page: "15", size: "150", bad: true},
	}
	for _, c := range lookups {
		got, err := ParseLookupPage(c.page, c.size, LookupPaging)
		if c.bad {
			wantAPIError(t, err, http.StatusBadRequest, codeIllegal, msgIllegal)
			continue
		}
		if err != nil || got != c.want {
			t.Fatalf("ParseLookupPage(%q, %q) = %+v, %v; want %+v", c.page, c.size, got, err, c.want)
		}
	}

	rows, err := SplitRows(100, 20)
	if err != nil || len(rows) != 20 {
		t.Fatalf("SplitRows(100, 20) = %v, %v", rows, err)
	}
	sum := 0
	for _, n := range rows {
		if n != 5 {
			t.Fatalf("SplitRows(100, 20) = %v, want twenty 5s", rows)
		}
		sum += n
	}
	if sum != 100 {
		t.Fatalf("SplitRows(100, 20) sums to %d", sum)
	}
	if rows, err := SplitRows(7, 3); err != nil || !reflect.DeepEqual(rows, []int{3, 2, 2}) {
		t.Fatalf("SplitRows(7, 3) = %v, %v", rows, err)
	}
	if rows, err := SplitRows(3, 3); err != nil || !reflect.DeepEqual(rows, []int{1, 1, 1}) {
		t.Fatalf("SplitRows(3, 3) = %v, %v", rows, err)
	}
	_, err = SplitRows(5, 20)
	wantAPIError(t, err, http.StatusBadRequest, codeIllegal, msgIllegal)
	_, err = SplitRows(100, 0)
	wantAPIError(t, err, http.StatusBadRequest, codeIllegal, msgIllegal)
	_, err = SplitRows(100, MaxBatchLists+1)
	wantAPIError(t, err, http.StatusBadRequest, codeIllegal, msgTooMany)
}

// entriesOf returns one ListParams per page size.
func entriesOf(sizes ...int) []ListParams {
	out := make([]ListParams, len(sizes))
	for i, n := range sizes {
		out[i] = ListParams{Page: Page{Size: n}}
	}
	return out
}

func TestListLimits(t *testing.T) {
	t.Parallel()
	for _, pg := range []Paging{ListPaging, SummaryPaging, RelatedPaging, LookupPaging} {
		if _, err := ParsePage(strconv.Itoa(pg.Max), strconv.Itoa(MaxOffset), pg); err != nil {
			t.Fatalf("%+v at its limits: %v", pg, err)
		}
		_, err := ParsePage(strconv.Itoa(pg.Max+1), "", pg)
		wantAPIError(t, err, http.StatusBadRequest, codeIllegal, msgIllegal)
		_, err = ParsePage("", strconv.Itoa(MaxOffset+1), pg)
		wantAPIError(t, err, http.StatusBadRequest, codeIllegal, msgIllegal)
	}

	fieldsQuery := func(optional int) url.Values {
		return url.Values{
			"fields":         {strings.Join(repeated("Name", 600), ",")},
			"optionalFields": {strings.Join(repeated("Account.Name", optional), ",")},
		}
	}
	if lp, err := ParseListParams(fieldsQuery(MaxFieldEntries-600), ListPaging, MaxListSort); err != nil || len(lp.Fields)+len(lp.Optional) != MaxFieldEntries {
		t.Fatalf("%d field entries: %v", MaxFieldEntries, err)
	}
	_, err := ParseListParams(fieldsQuery(MaxFieldEntries-599), ListPaging, MaxListSort)
	wantAPIError(t, err, http.StatusBadRequest, codeIllegal, msgTooMany)

	sorts := url.Values{"sortBy": {strings.Join(repeated("Name", MaxRelatedSort), ",")}}
	if lp, err := ParseListParams(sorts, RelatedPaging, MaxRelatedSort); err != nil || len(lp.SortBy) != MaxRelatedSort {
		t.Fatalf("%d sort keys: %v", MaxRelatedSort, err)
	}
	sorts = url.Values{"sortBy": {strings.Join(repeated("Name", MaxRelatedSort+1), ",")}}
	_, err = ParseListParams(sorts, RelatedPaging, MaxRelatedSort)
	wantAPIError(t, err, http.StatusBadRequest, codeIllegal, msgTooMany)

	if err := CheckBatch(entriesOf(repeatedInt(1, MaxBatchLists)...), MaxRelatedBatchRows, MaxFieldEntries); err != nil {
		t.Fatalf("CheckBatch(%d entries): %v", MaxBatchLists, err)
	}
	err = CheckBatch(entriesOf(repeatedInt(1, MaxBatchLists+1)...), MaxRelatedBatchRows, MaxFieldEntries)
	wantAPIError(t, err, http.StatusBadRequest, codeIllegal, msgTooMany)

	// A GET batch of 20 lists with pageSize=100: 100 rows in all.
	rows, err := SplitRows(100, MaxBatchLists)
	if err != nil {
		t.Fatalf("SplitRows: %v", err)
	}
	if err := CheckBatch(entriesOf(rows...), 100, MaxFieldEntries); err != nil {
		t.Fatalf("GET batch of %d lists: %v", MaxBatchLists, err)
	}

	// POST entries whose page sizes sum to 1,999, then to 2,000.
	sizes := append(repeatedInt(100, 19), 99)
	if err := CheckBatch(entriesOf(sizes...), MaxRelatedBatchRows, MaxFieldEntries); err != nil {
		t.Fatalf("page sizes summing to %d: %v", MaxRelatedBatchRows, err)
	}
	sizes[19] = 100
	err = CheckBatch(entriesOf(sizes...), MaxRelatedBatchRows, MaxFieldEntries)
	wantAPIError(t, err, http.StatusBadRequest, codeIllegal, msgTooMany)

	// Entries whose fields and optionalFields sum to 1,000, then to 1,001.
	entries := []ListParams{
		{Fields: repeated("Name", 500), Page: Page{Size: 1}},
		{Fields: repeated("Name", 300), Optional: repeated("Phone", 200), Page: Page{Size: 1}},
	}
	if err := CheckBatch(entries, MaxRelatedBatchRows, MaxFieldEntries); err != nil {
		t.Fatalf("%d field entries in a batch: %v", MaxFieldEntries, err)
	}
	entries[1].Optional = append(entries[1].Optional, "Phone")
	err = CheckBatch(entries, MaxRelatedBatchRows, MaxFieldEntries)
	wantAPIError(t, err, http.StatusBadRequest, codeIllegal, msgTooMany)

	// The POST body keeps the same limits.
	names := func(name string, n int) string { return `["` + strings.Join(repeated(name, n), `","`) + `"]` }
	for _, c := range []struct {
		name, body string
		pg         Paging
		maxSort    int
		ok         bool
	}{
		{"1,000 field entries", `{"fields":` + names("Name", 600) + `,"optionalFields":` + names("Phone", 400) + `}`, ListPaging, MaxListSort, true},
		{"1,001 field entries", `{"fields":` + names("Name", 600) + `,"optionalFields":` + names("Phone", 401) + `}`, ListPaging, MaxListSort, false},
		{"list sort keys at the limit", `{"sortBy":` + names("Name", MaxListSort) + `}`, ListPaging, MaxListSort, true},
		{"list sort keys past the limit", `{"sortBy":` + names("Name", MaxListSort+1) + `}`, ListPaging, MaxListSort, false},
		{"related sort keys at the limit", `{"sortBy":` + names("Name", MaxRelatedSort) + `}`, RelatedPaging, MaxRelatedSort, true},
		{"related sort keys past the limit", `{"sortBy":` + names("Name", MaxRelatedSort+1) + `}`, RelatedPaging, MaxRelatedSort, false},
		{"related pageSize at the limit", `{"pageSize":1999}`, RelatedPaging, MaxRelatedSort, true},
		{"related pageSize past the limit", `{"pageSize":2000}`, RelatedPaging, MaxRelatedSort, false},
	} {
		_, err := DecodeListBody(strings.NewReader(c.body), c.pg, c.maxSort)
		if !c.ok {
			wantAPIError(t, err, http.StatusBadRequest, codeInput, msgBody)
			continue
		}
		if err != nil {
			t.Fatalf("body %s: %v", c.name, err)
		}
	}

	// A lookup's q counts characters, not bytes: "é" is two bytes.
	if err := CheckLookupQuery(strings.Repeat("é", MaxLookupQuery)); err != nil {
		t.Fatalf("q of %d characters: %v", MaxLookupQuery, err)
	}
	wantAPIError(t, CheckLookupQuery(strings.Repeat("é", MaxLookupQuery+1)), http.StatusBadRequest, codeIllegal, msgTooMany)
	if err := CheckLookupQuery(""); err != nil {
		t.Fatalf("empty q: %v", err)
	}
}

func TestPageValue(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name   string
		values []string // nil: absent
		want   string
		bad    bool
	}{
		{name: "absent", values: nil, want: ""},
		{name: "one value", values: []string{"5"}, want: "5"},
		{name: "last counts", values: []string{"5", "7"}, want: "7"},
		{name: "empty", values: []string{""}, bad: true},
		{name: "last empty", values: []string{"5", ""}, bad: true},
		{name: "empty before the last", values: []string{"", "5"}, want: "5"},
		{name: "not checked as a decimal here", values: []string{"abc"}, want: "abc"},
	} {
		q := url.Values{}
		if c.values != nil {
			q["pageSize"] = c.values
		}
		got, err := PageValue(q, "pageSize")
		if c.bad {
			wantAPIError(t, err, http.StatusBadRequest, codeIllegal, msgIllegal)
			continue
		}
		if err != nil || got != c.want {
			t.Fatalf("%s: PageValue = %q, %v; want %q", c.name, got, err, c.want)
		}
	}
}

// repeatedInt returns n copies of v.
func repeatedInt(v, n int) []int {
	out := make([]int, n)
	for i := range out {
		out[i] = v
	}
	return out
}
