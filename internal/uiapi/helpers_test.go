package uiapi

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"salescompel/internal/contract"
	"salescompel/internal/metadata"
	"salescompel/internal/records"
)

// testDescriber describes the seeded standard objects as a caller would see
// them: objects in hiddenObjects answer false, and the fields named
// "Object.Field" in hiddenFields are left out. Lookups ignore case.
func testDescriber(hiddenObjects []string, hiddenFields []string) Describer {
	byName := map[string]records.Object{}
	for _, o := range metadata.StandardObjects() {
		byName[strings.ToLower(o.Name)] = o
	}
	hiddenObj := map[string]bool{}
	for _, name := range hiddenObjects {
		hiddenObj[strings.ToLower(name)] = true
	}
	hiddenField := map[string]bool{}
	for _, name := range hiddenFields {
		hiddenField[strings.ToLower(name)] = true
	}
	return func(object string) (records.Object, bool) {
		key := strings.ToLower(object)
		o, ok := byName[key]
		if !ok || hiddenObj[key] {
			return records.Object{}, false
		}
		o.Fields = slices.DeleteFunc(slices.Clone(o.Fields), func(f metadata.Field) bool {
			return hiddenField[key+"."+strings.ToLower(f.Name)]
		})
		return o, true
	}
}

// wantAPIError checks that err is an *contract.APIError with the given
// status, code and message, and that it names no field.
func wantAPIError(t *testing.T, err error, status int, code, message string) {
	t.Helper()
	var apiErr *contract.APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("error = %v, want *contract.APIError", err)
	}
	if apiErr.Status != status || apiErr.Code != code || apiErr.Message != message {
		t.Fatalf("error = %d %s %q, want %d %s %q", apiErr.Status, apiErr.Code, apiErr.Message, status, code, message)
	}
	if len(apiErr.Fields) != 0 {
		t.Fatalf("error names fields %v", apiErr.Fields)
	}
}

// repeated returns n copies of s.
func repeated(s string, n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = s
	}
	return out
}

const (
	codeIllegal  = "ILLEGAL_QUERY_PARAMETER_VALUE"
	msgIllegal   = "Invalid query parameter value"
	msgBadID     = "Invalid record ID"
	msgTooMany   = "Too many values in a query parameter"
	codeField    = "INVALID_FIELD"
	msgField     = "Field is unavailable"
	codeInput    = "INVALID_INPUT"
	msgSelection = "Specify fields, optionalFields or layoutTypes"
)
