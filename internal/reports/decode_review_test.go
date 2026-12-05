package reports

import (
	"errors"
	"salescompel/internal/contract"
	"testing"
)

func TestDefinitionRejectsUnknownAndWrongCaseKeys(t *testing.T) {
	for _, raw := range []string{
		`{"filtres":[]}`,
		`{"filters":[{"field":"Name","operaton":"equals","value":"secret"}]}`,
		`{"Object":"Opportunity"}`,
		`{"filters":[{"Field":"Name"}]}`,
		`{"groupings":[{"Path":"Name"}]}`,
		`{"measures":[{"functon":"SUM"}]}`,
		`{} {}`,
	} {
		t.Run(raw, func(t *testing.T) {
			if _, e := DecodeDefinition([]byte(raw)); e == nil {
				t.Fatal("accepted invalid definition")
			}
		})
	}
}
func TestGroupLimitMessageIsStatic(t *testing.T) {
	for _, tc := range []struct{ input, want string }{
		{"aggregate query exceeds the group limit; narrow the query", "This report has more than 2,000 groups. Add filters or change the groupings."},
		{"WHERE clause is too complicated", "Invalid report query"},
	} {
		var api *contract.APIError
		e := safeQueryError(contract.Invalid("QUERY_TOO_COMPLICATED", tc.input))
		if !errors.As(e, &api) || api.Code != "QUERY_TOO_COMPLICATED" || api.Status != 400 || api.Message != tc.want {
			t.Fatalf("%+v", e)
		}
	}
}
