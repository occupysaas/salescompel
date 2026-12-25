package uiapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"salescompel/internal/contract"
	"salescompel/internal/recordid"
)

func TestParseIDs(t *testing.T) {
	t.Parallel()
	base1, base2 := "003000000000001", "003Ab00000Zz002"
	id1, id2 := base1+recordid.Checksum(base1), base2+recordid.Checksum(base2)
	wrongSuffix := "ZZZ"
	if recordid.Checksum(base2) == wrongSuffix {
		wrongSuffix = "AAA"
	}

	t.Run("valid", func(t *testing.T) {
		t.Parallel()
		cases := []struct {
			raw  string
			want []string
		}{
			{base1, []string{id1}},
			{id1, []string{id1}},
			{base2, []string{id2}},
			{base2 + strings.ToLower(recordid.Checksum(base2)), []string{id2}},
			{id2 + "," + base1 + "," + id2, []string{id2, id1, id2}},
		}
		for _, c := range cases {
			got, err := ParseIDs(c.raw, MaxRecordIDs)
			if err != nil || !reflect.DeepEqual(got, c.want) {
				t.Errorf("ParseIDs(%q) = %q, %v; want %q", c.raw, got, err, c.want)
			}
		}
	})

	t.Run("malformed", func(t *testing.T) {
		t.Parallel()
		for _, raw := range []string{
			"",
			",",
			base1 + ",",
			"," + base1,
			base1 + ",," + base1,
			base1[:14],
			base1 + "A",
			id1 + "A",
			"003-00000000001",
			"003000000000001AA-",
			base2 + wrongSuffix,
			id1 + "," + base2 + wrongSuffix,
		} {
			got, err := ParseIDs(raw, MaxRecordIDs)
			if got != nil {
				t.Errorf("ParseIDs(%q) returned ids %q", raw, got)
			}
			wantAPIError(t, err, http.StatusBadRequest, codeIllegal, msgBadID)
			var apiErr *contract.APIError
			if !errors.As(err, &apiErr) {
				t.Fatalf("ParseIDs(%q) error %v", raw, err)
			}
			body, jerr := json.Marshal(apiErr)
			if jerr != nil {
				t.Fatal(jerr)
			}
			if want := `{"errorCode":"ILLEGAL_QUERY_PARAMETER_VALUE","message":"Invalid record ID"}`; string(body) != want {
				t.Errorf("ParseIDs(%q) body %s, want %s", raw, body, want)
			}
			for _, part := range strings.Split(raw, ",") {
				if len(part) > 3 && bytes.Contains(body, []byte(part)) {
					t.Errorf("body %s repeats input %q", body, part)
				}
			}
		}
	})

	t.Run("list on a single-id resource", func(t *testing.T) {
		t.Parallel()
		// A comma in the one id of a record path is a malformed id, not too
		// many values.
		for _, raw := range []string{id1 + "," + id2, id1 + ",", ","} {
			got, err := ParseIDs(raw, 1)
			if got != nil {
				t.Errorf("ParseIDs(%q, 1) returned ids %q", raw, got)
			}
			wantAPIError(t, err, http.StatusBadRequest, codeIllegal, msgBadID)
		}
	})
}
