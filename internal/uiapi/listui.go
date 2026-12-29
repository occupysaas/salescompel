package uiapi

import "net/url"

// ListUI is the answer of list-ui for one list view (D100-22): its List Info,
// its List Record Collection and eTag, a hash of both.
func ListUI(info, records map[string]any) map[string]any {
	out := map[string]any{"info": info, "records": records}
	out["eTag"] = recordETag(Record(out))
	return out
}

// SummaryParams are the checked parameters of list-ui/{object} (D100-23).
type SummaryParams struct {
	Page       Page
	Query      string // q as given; "" when absent or empty
	RecentOnly bool   // recentListsOnly
}

// ParseSummaryParams reads the query of list-ui/{object} (D100-17, D100-23):
// pageSize and pageToken checked against pg as on a list, q the last value
// as given, and recentListsOnly true or false in any case, the last value
// counting, false when absent. Any other value of these is refused; a
// parameter of another name is ignored (D100-48).
func ParseSummaryParams(q url.Values, pg Paging) (SummaryParams, error) {
	size, err := PageValue(q, "pageSize")
	if err != nil {
		return SummaryParams{}, err
	}
	token, err := PageValue(q, "pageToken")
	if err != nil {
		return SummaryParams{}, err
	}
	page, err := ParsePage(size, token, pg)
	if err != nil {
		return SummaryParams{}, err
	}
	recent, err := parseFlag(q, "recentListsOnly")
	if err != nil {
		return SummaryParams{}, err
	}
	return SummaryParams{Page: page, Query: lastValue(q["q"]), RecentOnly: recent}, nil
}
