package formula

import (
	"reflect"
	"salescompel/internal/metadata"
	"testing"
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
	for _, name := range []string{"ISNEW", "ISCHANGED", "PRIORVALUE"} {
		p := Check(probeSnapshot(), "Probe__c", name+"()", Options{Context: ContextField})
		if len(p) != 1 || p[0].Code != CodeUnknownFunction || p[0].Message != "Unknown function "+name+". Check spelling." {
			t.Error(name, p)
		}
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
		{Old: record{"Num__c": "1", "Text__c": "old", "Pick__c": "A"}, New: record{"Num__c": "2", "Text__c": "new", "Pick__c": "B"}},
		{Old: record{"Num__c": "1", "Text__c": ""}, New: record{"Num__c": "1"}},
		{}, {New: record{"Num__c": "1"}},
	}
	want := [][]any{{true, false, false, "new", false, "A", true}, {false, true, true, "old", true, "A", true}, {false, false, false, nil, false, nil, false}, {false, false, false, nil, false, nil, false}, {false, true, false, nil, false, nil, false}}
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
