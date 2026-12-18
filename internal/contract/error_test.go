package contract

import (
	"encoding/json"
	"testing"
)

func TestAPIErrorListJSON(t *testing.T) {
	first := &APIError{Status: 400, Code: "FIRST", Message: "first"}
	second := &APIError{Status: 400, Code: "SECOND", Message: "second", Fields: []string{"Name"}}
	for _, tc := range []struct {
		name       string
		additional []*APIError
		want       string
	}{
		{"single", nil, `[{"errorCode":"FIRST","message":"first"}]`},
		{"multiple", []*APIError{second}, `[{"errorCode":"FIRST","message":"first"},{"errorCode":"SECOND","message":"second","fields":["Name"]}]`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			first.Additional = tc.additional
			b, err := json.Marshal(first.List())
			if err != nil || string(b) != tc.want {
				t.Fatalf("marshal = %s, %v", b, err)
			}
		})
	}
}

func TestBeforeSaveFaultJSON(t *testing.T) {
	e := APIError{Status: 400, Code: "CANNOT_EXECUTE_FLOW_TRIGGER", Message: "flow fault", Fields: []string{}}
	b, err := json.Marshal(e)
	if err != nil || string(b) != `{"errorCode":"CANNOT_EXECUTE_FLOW_TRIGGER","message":"flow fault","fields":[]}` {
		t.Fatalf("marshal = %s, %v", b, err)
	}
}
