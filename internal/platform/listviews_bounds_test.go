package platform

import (
	"errors"
	"net/http/httptest"
	"testing"
)

func TestListViewBounds(t *testing.T) {
	for _, tc := range []struct {
		query         string
		limit, offset int
		message       string
	}{
		{"", 25, 0, ""}, {"?limit=0", 0, 0, ""}, {"?limit=2001&offset=2000", 2000, 2000, ""},
		{"?offset=-1", 0, 0, "SOQL offset must be a non-negative value"},
		{"?offset=2001", 0, 0, "Maximum SOQL offset allowed for apiName Account is 2000"},
	} {
		t.Run(tc.query, func(t *testing.T) {
			limit, offset, e := listViewBounds(httptest.NewRequest("GET", "/"+tc.query, nil), "Account")
			if tc.message == "" {
				if e != nil || limit != tc.limit || offset != tc.offset {
					t.Fatal(limit, offset, e)
				}
				return
			}
			var api *APIError
			if !errors.As(e, &api) || api.Status != 400 || api.Code != "NUMBER_OUTSIDE_VALID_RANGE" || api.Message != tc.message {
				t.Fatal(e)
			}
		})
	}
}
