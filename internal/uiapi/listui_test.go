package uiapi

import (
	"net/http"
	"net/url"
	"reflect"
	"testing"
)

// TestListUI: list-ui's answer holds the info and the records as given and
// an eTag that changes with either (D100-22).
func TestListUI(t *testing.T) {
	t.Parallel()
	info := map[string]any{"eTag": "a", "label": "All"}
	recs := map[string]any{"count": 1, "records": []any{}}
	out := ListUI(info, recs)
	if len(out) != 3 || !reflect.DeepEqual(out["info"], info) || !reflect.DeepEqual(out["records"], recs) {
		t.Fatal(out)
	}
	tag, _ := out["eTag"].(string)
	if tag == "" || ListUI(info, recs)["eTag"] != tag {
		t.Fatal("eTag", out["eTag"])
	}
	if ListUI(map[string]any{"eTag": "b", "label": "All"}, recs)["eTag"] == tag {
		t.Fatal("another info kept the eTag")
	}
	if ListUI(info, map[string]any{"count": 2, "records": []any{}})["eTag"] == tag {
		t.Fatal("other records kept the eTag")
	}
}

func TestParseSummaryParams(t *testing.T) {
	t.Parallel()
	small := Paging{Default: 2, Max: 3, MaxOffset: 4}
	for _, c := range []struct {
		query string
		want  SummaryParams
	}{
		{"", SummaryParams{Page: Page{Size: 2}}},
		{"pageSize=3&pageToken=4", SummaryParams{Page: Page{Size: 3, Offset: 4}}},
		{"pageSize=1&pageSize=3", SummaryParams{Page: Page{Size: 3}}},
		{"q=acc&q=All%20*", SummaryParams{Page: Page{Size: 2}, Query: "All *"}},
		{"q=", SummaryParams{Page: Page{Size: 2}}},
		{"recentListsOnly=TRUE", SummaryParams{Page: Page{Size: 2}, RecentOnly: true}},
		{"recentListsOnly=true&recentListsOnly=false", SummaryParams{Page: Page{Size: 2}}},
		{"bogus=1&fields=Name", SummaryParams{Page: Page{Size: 2}}},
	} {
		q, err := url.ParseQuery(c.query)
		if err != nil {
			t.Fatal(err)
		}
		got, err := ParseSummaryParams(q, small)
		if err != nil || got != c.want {
			t.Fatalf("%q: %+v, %v", c.query, got, err)
		}
	}
	for _, query := range []string{"pageSize=0", "pageSize=4", "pageSize=", "pageSize=a", "pageToken=5", "pageToken=-1", "pageToken=", "recentListsOnly=yes", "recentListsOnly=", "recentListsOnly=true&recentListsOnly=1"} {
		q, err := url.ParseQuery(query)
		if err != nil {
			t.Fatal(err)
		}
		_, err = ParseSummaryParams(q, small)
		wantAPIError(t, err, http.StatusBadRequest, codeIllegal, msgIllegal)
	}
}
