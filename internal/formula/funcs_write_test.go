package formula

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"

	"salescompel/internal/metadata"
)

func validationChecks(t *testing.T, s *metadata.Snapshot, sources ...string) []*Checked {
	t.Helper()
	var checks []*Checked
	for _, source := range sources {
		c, p := Compile(s, probeObject, source, Options{Type: TAny, Context: ContextValidation})
		if len(p) > 0 {
			t.Fatal(source, p)
		}
		checks = append(checks, c)
	}
	return checks
}

func TestWriteFunctionsNeedValidationContext(t *testing.T) {
	data, err := os.ReadFile("../validation/testdata/observed.json")
	if err != nil {
		t.Fatal(err)
	}
	var observations struct {
		Cases []struct {
			ID   string
			Body json.RawMessage
		}
	}
	if err := json.Unmarshal(data, &observations); err != nil {
		t.Fatal(err)
	}
	sources := map[string]string{
		"isnew-in-field":            "ISNEW()",
		"isnew-in-field-ischanged":  "ISCHANGED(Name)",
		"isnew-in-field-priorvalue": "PRIORVALUE(Name)",
	}
	for _, observation := range observations.Cases {
		source, ok := sources[observation.ID]
		if !ok {
			continue
		}
		var body struct {
			ComponentFailures []struct{ Problem string }
		}
		if err := json.Unmarshal(observation.Body, &body); err != nil {
			t.Fatal(observation.ID, err)
		}
		if len(body.ComponentFailures) != 1 || body.ComponentFailures[0].Problem == "" {
			t.Fatal(observation.ID, "missing observed problem")
		}
		want := body.ComponentFailures[0].Problem
		p := Check(probeSnapshot(), probeObject, source, Options{Context: ContextField})
		if len(p) != 1 || p[0].Code != CodeFunctionContext || p[0].Message != want {
			t.Errorf("%s: got %v, want %s: %s", observation.ID, p, CodeFunctionContext, want)
		}
		delete(sources, observation.ID)
	}
	if len(sources) != 0 {
		t.Fatalf("missing observations for %v", sources)
	}
	for source, code := range map[string]string{"ISCHANGED(Account__r.Name)": CodeWrongArgType, "PRIORVALUE(1+2)": CodeWrongArgType, "ISNEW(1)": CodeWrongArgCount, "ISCHANGED()": CodeWrongArgCount, "PRIORVALUE(Pick__c)": CodePicklistUsage} {
		p := Check(probeSnapshot(), "Probe__c", source, Options{Context: ContextValidation, Type: TAny})
		if len(p) != 1 || p[0].Code != code {
			t.Error(source, p)
		}
	}
}

func TestWriteFunctions(t *testing.T) {
	tx, _, s := newProbeTenant(t)
	checks := validationChecks(t, s, "ISNEW()", "ISCHANGED(Num__c)", "ISCHANGED(Text__c)", "PRIORVALUE(Text__c)", "ISCHANGED(Pick__c)", "TEXT(PRIORVALUE(Pick__c))", "ISPICKVAL(PRIORVALUE(Pick__c),'A')")
	type record = map[string]any
	rows := []WriteRow{
		{IsNew: true, New: record{"Num__c": "2", "Text__c": "new", "Pick__c": "A"}},
		{Old: record{"Num__c": "1", "Text__c": "NEW", "Pick__c": "A"}, New: record{"Num__c": "2", "Text__c": "new", "Pick__c": "B"}},
		{Old: record{"Num__c": "1", "Text__c": ""}, New: record{"Num__c": "1"}},
		{}, {New: record{"Num__c": "1"}},
	}
	want := [][]any{{true, false, false, "new", false, "A", true}, {false, true, true, "NEW", true, "A", true}, {false, false, false, nil, false, nil, false}, {false, false, false, nil, false, nil, false}, {false, true, false, nil, false, nil, false}}
	got, err := EvalAll(t.Context(), tx, s, checks, probeObject, Env{}, rows)
	if err != nil || len(got) != len(want) {
		t.Fatal(got, err)
	}
	for i, row := range got {
		var vals []any
		for _, v := range row {
			if v.Err {
				t.Fatal(i, v)
			}
			vals = append(vals, v.Value)
		}
		if !reflect.DeepEqual(vals, want[i]) {
			t.Error(i, vals, want[i])
		}
	}
}

func TestWriteFunctionsRejectFormulaField(t *testing.T) {
	opts := Options{Context: ContextValidation, Type: TAny, Formula: func(object, field string) (Definition, bool) {
		return Definition{Source: "Num__c*2", Type: TNumber}, object == "Probe__c" && field == "F__c"
	}}
	for _, source := range []string{"PRIORVALUE(F__c)", "ISCHANGED(F__c)"} {
		c, problems := Compile(probeSnapshot(), "Probe__c", source, opts)
		if c != nil || len(problems) != 1 || problems[0].Code != CodeWrongArgType {
			t.Errorf("%s: %v", source, problems)
		}
	}
}
