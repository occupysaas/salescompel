package uiapi

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
)

const (
	codeParser   = "JSON_PARSER_ERROR"
	msgNotObject = "Expected a JSON object"
	msgBody      = "Invalid request body"
	msgAPIName   = "apiName is required"
	msgNoAPIName = "apiName is not allowed on update"
	msgFields    = "fields must be an object"
)

// writeRequest is a write with the given query and body.
func writeRequest(query, body string) *http.Request {
	return httptest.NewRequest("POST", "/ui-api/records?"+query, strings.NewReader(body))
}

func TestParseWrite(t *testing.T) {
	t.Parallel()
	t.Run("create", func(t *testing.T) {
		t.Parallel()
		w, err := ParseWrite(writeRequest("", `{"apiName":"Account","fields":{"Name":"A"}}`), true)
		if err != nil || w.APIName != "Account" || string(w.Fields) != `{"Name":"A"}` || w.AllowSaveOnDuplicate {
			t.Fatalf("%#v %v", w, err)
		}
	})
	t.Run("update", func(t *testing.T) {
		t.Parallel()
		w, err := ParseWrite(writeRequest("", ` {"fields": {} } `), false)
		if err != nil || w.APIName != "" || string(w.Fields) != `{}` {
			t.Fatalf("%#v %v", w, err)
		}
	})
	t.Run("repeated member keeps the last", func(t *testing.T) {
		t.Parallel()
		w, err := ParseWrite(writeRequest("", `{"fields":[],"fields":{"Name":"B"}}`), false)
		if err != nil || string(w.Fields) != `{"Name":"B"}` {
			t.Fatalf("%#v %v", w, err)
		}
	})
	t.Run("allowSaveOnDuplicate", func(t *testing.T) {
		t.Parallel()
		for _, c := range []struct {
			query, body string
			want        bool
		}{
			{"allowSaveOnDuplicate=false", `{"fields":{},"allowSaveOnDuplicate":true}`, true},
			{"allowSaveOnDuplicate=true", `{"fields":{},"allowSaveOnDuplicate":false}`, true},
			{"", `{"fields":{},"allowSaveOnDuplicate":false}`, false},
			{"", `{"fields":{}}`, false},
		} {
			w, err := ParseWrite(writeRequest(c.query, c.body), false)
			if err != nil || w.AllowSaveOnDuplicate != c.want {
				t.Fatalf("%q %s: %#v %v", c.query, c.body, w, err)
			}
		}
	})
	t.Run("refused", func(t *testing.T) {
		t.Parallel()
		for _, c := range []struct {
			body          string
			create        bool
			code, message string
		}{
			{`{"fields":{}}`, true, codeInput, msgAPIName},
			{`{"apiName":"","fields":{}}`, true, codeInput, msgAPIName},
			{`{"apiName":1,"fields":{}}`, true, codeInput, msgAPIName},
			{`{"apiName":null,"fields":{}}`, true, codeInput, msgAPIName},
			{`{"apiName":"Account","fields":{}}`, false, codeInput, msgNoAPIName},
			{`{"apiName":"","fields":{}}`, false, codeInput, msgNoAPIName},
			{`{"apiName":"Account"}`, true, codeInput, msgFields},
			{`{"apiName":"Account","fields":null}`, true, codeInput, msgFields},
			{`{"apiName":"Account","fields":[]}`, true, codeInput, msgFields},
			{`{"apiName":"Account","fields":"Name"}`, true, codeInput, msgFields},
			{`{}`, false, codeInput, msgFields},
			{`{"apiName":"A","fields":{},"Id":"x"}`, true, codeInput, msgBody},
			{`{"Fields":{}}`, false, codeInput, msgBody},
			{`{"fields":{},"allowSaveOnDuplicate":"yes"}`, false, codeInput, msgBody},
			{`{"fields":{},"allowSaveOnDuplicate":null}`, false, codeInput, msgBody},
			{`[]`, true, codeParser, msgNotObject},
			{`not json`, true, codeParser, msgNotObject},
			{`{} {}`, false, codeParser, msgNotObject},
			{`{"fields":{}`, false, codeParser, msgNotObject},
			{``, false, codeParser, msgNotObject},
			{`"fields"`, false, codeParser, msgNotObject},
		} {
			_, err := ParseWrite(writeRequest("", c.body), c.create)
			if err == nil {
				t.Fatalf("%s (create %v) accepted", c.body, c.create)
			}
			wantAPIError(t, err, 400, c.code, c.message)
		}
	})
	t.Run("a bad option before the body", func(t *testing.T) {
		t.Parallel()
		_, err := ParseWrite(writeRequest("useDefaultRule=yes", `not json`), true)
		wantAPIError(t, err, 400, codeIllegal, msgIllegal)
	})
}

func TestParseWriteOptions(t *testing.T) {
	t.Parallel()
	read := func(t *testing.T, query string) (WriteRequest, error) {
		t.Helper()
		q, err := url.ParseQuery(query)
		if err != nil {
			t.Fatal(err)
		}
		return ParseWriteOptions(q)
	}
	pick := func(w WriteRequest) []bool {
		return []bool{w.AllowSaveOnDuplicate, w.HandleOwnerChange, w.IncludeFieldsInBody, w.UseDefaultRule}
	}
	none := []bool{false, false, false, false}
	if w, err := read(t, "other=1&pageSize=x"); err != nil || !slices.Equal(pick(w), none) {
		t.Fatalf("defaults: %#v %v", w, err)
	}
	for i, name := range []string{"allowSaveOnDuplicate", "handleOwnerChange", "includeFieldsInBody", "useDefaultRule"} {
		w, err := read(t, name+"=TRUE")
		want := slices.Clone(none)
		want[i] = true
		if err != nil || !slices.Equal(pick(w), want) {
			t.Fatalf("%s=TRUE: %#v %v", name, w, err)
		}
		if w, err = read(t, name+"=false"); err != nil || !slices.Equal(pick(w), none) {
			t.Fatalf("%s=false: %#v %v", name, w, err)
		}
		if _, err = read(t, name+"=yes"); err == nil {
			t.Fatalf("%s=yes accepted", name)
		}
		wantAPIError(t, err, 400, codeIllegal, msgIllegal)
	}
	// D99-28: checked, then ignored.
	for _, name := range []string{"triggerUserEmail", "triggerOtherEmail"} {
		for _, v := range []string{"TRUE", "false"} {
			if w, err := read(t, name+"="+v); err != nil || !slices.Equal(pick(w), none) {
				t.Fatalf("%s=%s: %#v %v", name, v, w, err)
			}
		}
		_, err := read(t, name+"=1")
		wantAPIError(t, err, 400, codeIllegal, msgIllegal)
	}
	if w, err := read(t, "handleOwnerChange=true&handleOwnerChange=false"); err != nil || w.HandleOwnerChange {
		t.Fatalf("repeated: %#v %v", w, err)
	}
	if w, err := read(t, "handleOwnerChange=false&handleOwnerChange=True"); err != nil || !w.HandleOwnerChange {
		t.Fatalf("repeated: %#v %v", w, err)
	}
	_, err := read(t, "useDefaultRule=")
	wantAPIError(t, err, 400, codeIllegal, msgIllegal)
}

func TestRefuseWriteHeaders(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"Idempotency-Key", "If-Match", "If-None-Match", "If-Modified-Since", "If-Unmodified-Since"} {
		for _, value := range []string{"x", ""} {
			h := http.Header{}
			h.Set(name, value)
			err := RefuseWriteHeaders(h)
			if err == nil {
				t.Fatalf("%s %q accepted", name, value)
			}
			wantAPIError(t, err, 400, "BAD_HEADER", "Header not supported by this candidate")
		}
	}
	if err := RefuseWriteHeaders(http.Header{}); err != nil {
		t.Fatal(err)
	}
	h := http.Header{}
	h.Set("Sforce-Auto-Assign", "true")
	h.Set("Sforce-Duplicate-Rule-Header", "allowSave=true")
	if err := RefuseWriteHeaders(h); err != nil {
		t.Fatal(err)
	}
}

func TestFieldNames(t *testing.T) {
	t.Parallel()
	data := map[string]any{"Name": "A", "Compat_Text__c": "b", "Bad Name": 1, "Owner.Name": 2, "": 3}
	got := FieldNames("Account", data)
	want := []string{"Account.Compat_Text__c", "Account.Name"}
	if !slices.Equal(got, want) {
		t.Fatal(got)
	}
	if got := FieldNames("Account", nil); got != nil {
		t.Fatal(got)
	}
}

func TestTooMany(t *testing.T) {
	t.Parallel()
	wantAPIError(t, TooMany(), 400, codeIllegal, msgTooMany)
}
