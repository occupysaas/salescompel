package run

import (
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"salescompel/internal/flow"
	"salescompel/internal/flow/value"
	"salescompel/internal/formula"
	"salescompel/internal/records"
)

func submission(args ...any) input {
	in := input{}
	for j := 0; j < len(args); j += 2 {
		b, err := json.Marshal(args[j+1])
		if err != nil {
			panic(err)
		}
		in[args[j].(string)] = b
	}
	return in
}
func readScreen(t *testing.T, f *recordFixture, s State, in input, validate bool) (map[string]Answer, []FieldError) {
	t.Helper()
	a, issues, err := ReadAnswers(t.Context(), f.tx, f.g, s, in, validate, screenTime)
	check(t, err)
	return a, issues
}
func TestScreenAnswersValid(t *testing.T) {
	f := screenProbe(t)
	s := screenStart(f, nil)
	f.g.Nodes["S1"].Screen.Fields[2].Rule = nil
	a, issues := readScreen(t, f, s, submission("Txt", "typed", "Num", 12.345, "Check", true, "Day", "2026-12-20", "At", "2026-12-20T10:00:00Z", "Hidden", "shown", "Area", "long", "Pick", "Blue", "Radio", "Red", "Multi", []string{"Red", "Blue"}), true)
	if len(issues) > 0 || a["Num"].Value.Param() != "12.35" || a["Multi"].Value.Param() != "Red value;Blue value" || a["Pick"].Value.Param() != "Blue value" || !slices.Equal(a["Pick"].Chosen, []Chosen{{"Blue", "Blue"}}) {
		t.Fatal(a, issues)
	}
	s = screenNext(f, s, a, "S2")
	content := fieldView(t, describe(t, f, s), "Echo").Content
	b, err := json.Marshal(content)
	check(t, err)
	for _, want := range []string{"December 20, 2026", "pick=Blue radio=Red multi=Red;Blue"} {
		if !strings.Contains(string(b), want) {
			t.Fatal(string(b))
		}
	}
	screenV2(t, f)
	s = screenStart(f, nil)
	id, err := f.tx.Create(t.Context(), "Account", map[string]any{"Name": "P72 target"})
	check(t, err)
	a, issues = readScreen(t, f, s, submission("Txt", "ok", "Look", id, "RecPick", "Accts."+id, "Ind", "Industries.Banking", "Mail", "a@b.co", "Site", "https://example.org", "Tel", "+1 555", "Tog", false), true)
	if len(issues) > 0 || a["Look"].Value.Param() != id || a["RecPick"].Value.Param() != id || a["Ind"].Value.Param() != "Banking" || a["Tog"].Value.Param() != false {
		t.Fatal(a, issues)
	}
	s.answer(f.g, a)
	if look := fieldView(t, describe(t, f, s), "Look"); look.Value != id || look.ValueLabel != "P72 target" {
		t.Fatal(look)
	}
	// The next request must read the set again.
	check(t, f.tx.Update(t.Context(), "Account", id, map[string]any{"Name": "no longer matches"}))
	_, issues = readScreen(t, f, s, submission("Txt", "ok", "RecPick", "Accts."+id), true)
	if !reflect.DeepEqual(issues, []FieldError{{"RecPick", "BAD_CHOICE", ""}}) {
		t.Fatal(issues)
	}
	for _, field := range []flow.ScreenField{{Name: "Currency", Kind: "currency", Type: value.Type{Kind: value.KCurrency, Scale: 2}}, {Name: "Many", Kind: "multiselect", Choices: []string{"Industries"}}} {
		f.g.Nodes["S1"].Screen.Fields = append(f.g.Nodes["S1"].Screen.Fields, field)
	}
	a, issues = readScreen(t, f, s, submission("Txt", "ok", "Currency", -12.345, "Many", []string{"Industries.Banking", "Industries.Other"}), true)
	if len(issues) > 0 || a["Currency"].Value.Param() != "-12.35" || a["Many"].Value.Param() != "Banking;Other" {
		t.Fatal(a, issues)
	}
}
func TestScreenAnswersRefused(t *testing.T) {
	f := screenProbe(t)
	s := screenStart(f, nil)
	_, issues := readScreen(t, f, s, submission("Txt", "", "Num", 50, "Check", true, "Pick", "other", "Area", strings.Repeat("x", 131073), "Day", "yesterday"), true)
	want := []FieldError{{"Txt", "REQUIRED", ""}, {"Num", "RULE", "P72 number must be under 10"}, {"Day", "BAD_VALUE", ""}, {"Hidden", "REQUIRED", ""}, {"Area", "TOO_LONG", ""}, {"Pick", "BAD_CHOICE", ""}}
	if !reflect.DeepEqual(want, issues) {
		t.Fatal(issues)
	}
	_, _, err := ReadAnswers(t.Context(), f.tx, f.g, s, submission("missing", nil), false, screenTime)
	var api *records.APIError
	if !errors.As(err, &api) || api.Code != "INVALID_INPUT" {
		t.Fatal(err)
	}
	screenV2(t, f)
	s = screenStart(f, nil)
	_, issues = readScreen(t, f, s, submission("Txt", strings.Repeat("é", 256), "Look", "001000000000001AAA", "Mail", "bad", "Site", "javascript:bad"), true)
	want = []FieldError{{"Txt", "TOO_LONG", ""}, {"Look", "NO_RECORD", ""}, {"Mail", "BAD_EMAIL", ""}, {"Site", "BAD_URL", ""}}
	if !reflect.DeepEqual(want, issues) {
		t.Fatal(issues)
	}
	_, issues = readScreen(t, f, s, submission("Txt", "ok", "Look", "bad'id"), true)
	if !reflect.DeepEqual(issues, []FieldError{{"Look", "NO_RECORD", ""}}) {
		t.Fatal(issues)
	}

}
func TestScreenAnswersHidden(t *testing.T) {
	f := screenProbe(t)
	s := screenStart(f, nil)
	falseValue := value.Bool(false)
	for _, field := range []struct{ name, depends string }{{"Txt", "Area"}, {"Area", "Hidden"}} {
		for j := range f.g.Nodes["S1"].Screen.Fields {
			fld := &f.g.Nodes["S1"].Screen.Fields[j]
			if fld.Name == field.name {
				fld.Visible = []flow.Condition{{Left: field.depends, Operator: "IsNull", Right: flow.Operand{Literal: &falseValue}}}
			}
		}
	}
	a, issues := readScreen(t, f, s, submission("Check", false, "Hidden", "ignore", "Area", "ignore", "Txt", "ignore", "Num", 2), true)
	if len(issues) > 0 {
		t.Fatal(issues)
	}
	for _, k := range []string{"Hidden", "Area", "Txt"} {
		if !a[k].Value.IsNull() {
			t.Fatal(k, a[k])
		}
	}
}
func TestScreenAnswersUnchecked(t *testing.T) {
	f := screenProbe(t)
	s := screenStart(f, nil)
	a, issues := readScreen(t, f, s, submission("Num", 50, "Txt", "", "Day", true, "Pick", "unknown"), false)
	if len(issues) > 0 || a["Num"].Value.Param() != "50" || a["Txt"].Value.Param() != "" || !a["Day"].Value.IsNull() || !a["Pick"].Value.IsNull() {
		t.Fatal(a, issues)
	}
}
func TestScreenVisibilityShared(t *testing.T) {
	b, err := os.ReadFile("testdata/visibility.json")
	check(t, err)
	var cases []struct {
		Name    string
		View    ScreenView
		Answers map[string]json.RawMessage
		Visible []string
	}
	dec := json.NewDecoder(strings.NewReader(string(b)))
	dec.UseNumber()
	check(t, dec.Decode(&cases))
	if len(cases) == 0 {
		t.Fatal("no visibility examples")
	}
	for _, tc := range cases {
		t.Run(tc.Name, func(t *testing.T) {
			visible := screenVisibility(tc.View, tc.Answers)
			var names []string
			for name, on := range visible {
				if on {
					names = append(names, name)
				}
			}
			slices.Sort(names)
			if !slices.Equal(names, tc.Visible) {
				t.Fatalf("got %v want %v", names, tc.Visible)
			}
		})
	}
}

func TestScreenBlankRules(t *testing.T) {
	f := screenProbe(t)
	s := screenStart(f, nil)
	fields := f.g.Nodes["S1"].Screen.Fields
	num, area := &fields[2], &fields[7]
	for _, rule := range []struct{ expr, ref string }{{"{!Num} < 10 && {!Num} > 0", "Num"}, {"{!Txt} = 'other'", "Txt"}} {
		checked, problems := formula.Compile(&f.catalog, "", rule.expr, formula.Options{Context: formula.ContextFlow, Type: formula.TBool, Params: map[string]formula.Type{"num": formula.TNumber, "txt": formula.TText}})
		if len(problems) > 0 {
			t.Fatal(problems)
		}
		num.Rule = &flow.FormulaRef{Checked: checked, Refs: []string{rule.ref}}
		area.Rule = num.Rule
		for _, blank := range []string{"", "   "} {
			_, issues := readScreen(t, f, s, submission("Txt", "entered", "Num", nil, "Area", blank, "Check", false), true)
			if len(issues) > 0 {
				t.Errorf("rule %q, text %q: %v", rule.expr, blank, issues)
			}
		}
		num.Required = true
		_, issues := readScreen(t, f, s, submission("Txt", "entered", "Check", false), true)
		if !reflect.DeepEqual(issues, []FieldError{{"Num", "REQUIRED", ""}}) {
			t.Errorf("required: %v", issues)
		}
		num.Required = false
	}
}
