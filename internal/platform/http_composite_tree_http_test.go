package platform

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

const duplicateTreeBody = `{"records":[{"attributes":{"type":"Account","referenceId":"a"},"Name":"One"},{"attributes":{"type":"Account","referenceId":"a"},"Name":"Two"}]}`

func TestTreeHTTP(t *testing.T) {
	f := newReadFixture(t)
	const account = "composite/tree/Account"
	const nested = `{"records":[{"attributes":{"type":"Account","referenceId":"a"},"Name":"Tree","Contacts":{"records":[{"attributes":{"type":"Contact","referenceId":"c"},"LastName":"Child"}]}}]}`
	t.Run("nested success on decoded object", func(t *testing.T) {
		code, limit, raw := compositeRaw(f, "POST", "composite/tree/Acc%6Funt", nested)
		var body struct {
			HasErrors *bool               `json:"hasErrors"`
			Results   []map[string]string `json:"results"`
		}
		if code != 201 || limit == "" || json.Unmarshal([]byte(raw), &body) != nil || body.HasErrors == nil || *body.HasErrors || len(body.Results) != 2 {
			t.Fatalf("status %d, limit %q, body %s", code, limit, raw)
		}
		for i, ref := range []string{"a", "c"} {
			row := body.Results[i]
			if len(row) != 2 || row["referenceId"] != ref || row["id"] == "" {
				t.Fatal(row)
			}
		}
	})
	t.Run("duplicate referenceId", func(t *testing.T) {
		code, _, raw := compositeRaw(f, "POST", account, duplicateTreeBody)
		var body CompositeTreeResponse
		if code != 400 || json.Unmarshal([]byte(raw), &body) != nil || !body.HasErrors || len(body.Results) != 2 {
			t.Fatalf("%d %s", code, raw)
		}
		for i := range body.Results {
			treeAssertFailure(t, body.Results[i:i+1], "a", "DUPLICATE_VALUE")
		}
	})
	t.Run("record failure", func(t *testing.T) {
		code, _, raw := compositeRaw(f, "POST", account, strings.Replace(nested, `,"LastName":"Child"`, "", 1))
		var body CompositeTreeResponse
		if code != 400 || json.Unmarshal([]byte(raw), &body) != nil || !body.HasErrors {
			t.Fatalf("%d %s", code, raw)
		}
		treeAssertFailure(t, body.Results, "c", "REQUIRED_FIELD_MISSING", "LastName")
	})
	for _, tt := range []struct {
		path, body string
		status     int
		code       string
	}{
		{"composite/tree/Contact", nested, 400, "INVALID_INPUT"},
		{"composite/tree", nested, 404, "NOT_FOUND"},
		{"composite/tree/Unknown__c", nested, 404, "NOT_FOUND"},
		{account, "<records/>", 400, "JSON_PARSER_ERROR"},
	} {
		code, body := f.do("POST", tt.path, tt.body, false)
		wantFailure(t, tt.path, code, body, tt.status, tt.code)
	}
	t.Run("method", func(t *testing.T) {
		r := httptest.NewRequest("GET", apiBase+account, nil)
		r.Header.Set("Authorization", "Bearer "+f.token)
		w := httptest.NewRecorder()
		f.h.ServeHTTP(w, r)
		if w.Code != 405 || w.Header().Get("Allow") != "POST" {
			t.Fatalf("status %d, Allow %q", w.Code, w.Header().Get("Allow"))
		}
	})
}
