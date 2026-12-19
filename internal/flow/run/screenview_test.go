package run

import (
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"salescompel/internal/flow"
	"salescompel/internal/flow/richtext"
	"salescompel/internal/flow/value"
	"salescompel/internal/formula"
	"salescompel/internal/metadata"
)

func screenV2(t *testing.T, f *recordFixture) {
	t.Helper()
	b, err := os.ReadFile("../testdata/screens/v2/P72_Probe.flow-meta.xml")
	check(t, err)
	src := regexp.MustCompile("<fields><name>(Secret|Who)</name>.*?</fields>").ReplaceAllString(string(b), "")
	g, r := flow.Compile(&f.catalog, []byte(strings.Replace(src, " who={!Who.firstName}", "", 1)))
	if !r.Supported {
		t.Fatal(r)
	}
	f.g = g
}
func describe(t *testing.T, f *recordFixture, s State) ScreenView {
	t.Helper()
	before, err := json.Marshal(s)
	check(t, err)
	v, err := DescribeScreen(t.Context(), f.tx, f.g, s, screenTime)
	check(t, err)
	after, err := json.Marshal(s)
	check(t, err)
	if string(before) != string(after) {
		t.Fatal("description mutated saved state")
	}
	return v
}
func fieldView(t *testing.T, v ScreenView, name string) FieldView {
	t.Helper()
	for _, f := range v.Fields {
		if f.Name == name {
			return f
		}
	}
	t.Fatalf("missing field %s", name)
	return FieldView{}
}
func TestDescribeScreenProbes(t *testing.T) {
	f := screenProbe(t)
	s := screenStart(f, input{"recordId": []byte(`"shown"`)})
	s.Values["private"] = value.Text("not for the browser")
	views := []ScreenView{describe(t, f, s)}
	s = screenNext(f, s, map[string]Answer{"Txt": {Value: value.Text("P72 probe")}}, "S2")
	createdID := s.Values["Make"].Param().(string)
	views = append(views, describe(t, f, s))
	screenV2(t, f)
	s = screenStart(f, nil)
	views = append(views, describe(t, f, s))
	raw, err := json.Marshal(views)
	check(t, err)
	want, err := os.ReadFile("testdata/screen-probes.json")
	check(t, err)
	var actual, expected any
	check(t, json.Unmarshal(raw, &actual))
	check(t, json.Unmarshal([]byte(strings.ReplaceAll(string(want), "$createdId", createdID)), &expected))
	if !reflect.DeepEqual(actual, expected) {
		t.Fatalf("screen descriptions differ: %s", raw)
	}
}
func TestScreenMergedTextIsLiteral(t *testing.T) {
	const typed = "P72 <b>bold</b> &amp; {!$Flow.InterviewGuid}"
	f := screenProbe(t)
	s := screenStart(f, nil)
	s = screenNext(f, s, map[string]Answer{"Txt": {Value: value.Text(typed)}}, "S2")
	f.g.Nodes["S2"].Screen.Fields[0].Text = []flow.Part{{Text: "<p>"}, {Ref: "Txt"}, {Text: "</p>"}}
	content := fieldView(t, describe(t, f, s), "Echo").Content
	if !reflect.DeepEqual(content, []richtext.Node{{Tag: "p", Children: []richtext.Node{{Text: typed}}}}) {
		t.Fatal(content)
	}
	screenV2(t, f)
	s = screenStart(f, nil)
	choices := fieldView(t, describe(t, f, s), "RecPick").Choices
	if len(choices) != 1 || choices[0].Label != typed {
		t.Fatal(choices)
	}
}

// A condition with an outside left operand is frozen, even when its right
// operand is a local field. Compare its result with the two draft conditions.
func TestScreenViewOperands(t *testing.T) {
	f := screenProbe(t)
	s := screenStart(f, submission("recordId", "saved"))
	s.Values["Txt"] = value.Text("saved")
	f.g.Resources["Txt.value"] = f.g.Resources["Txt"]
	f.g.Resources["Pick.value"] = f.g.Resources["Pick"]
	target := &f.g.Nodes["S1"].Screen.Fields[6]
	yes := value.Bool(true)
	target.Visible = []flow.Condition{
		{Left: "recordId", Operator: "EqualTo", Right: flow.Operand{Ref: "Txt.value"}},
		{Left: "Pick.value", Operator: "EqualTo", Right: flow.Operand{Ref: "Txt.value"}},
		{Left: "Blue", Operator: "WasSelected", Right: flow.Operand{Ref: "Check"}},
		{Left: "S1", Operator: "WasVisited", Right: flow.Operand{Literal: &yes}},
	}
	v := describe(t, f, s)
	conditions := fieldView(t, v, "Hidden").Visible.Conditions
	if conditions[0].Result == nil || !*conditions[0].Result || conditions[0].Field != "" || conditions[0].ValueField != "" ||
		conditions[1].Field != "Pick" || conditions[1].ValueField != "Txt" || conditions[1].Value != nil ||
		conditions[2].ValueField != "Check" || conditions[3].Result == nil || !*conditions[3].Result {
		t.Fatal(conditions)
	}
	if fieldView(t, v, "Pick").Choices[1].Value != "Blue value" || fieldView(t, v, "Radio").Choices[1].Value != nil {
		t.Fatal(v)
	}
	in := submission("Txt", "Blue value", "Pick", "Blue", "Check", true, "Num", 2)
	_, issues := readScreen(t, f, s, in, true)
	if !reflect.DeepEqual(issues, []FieldError{{"Hidden", "REQUIRED", ""}}) {
		t.Fatal(issues)
	}
	in["Pick"] = json.RawMessage(`"Red"`)
	_, issues = readScreen(t, f, s, in, true)
	if len(issues) > 0 {
		t.Fatal(issues)
	}
}

func TestScreenViewDefaults(t *testing.T) {
	f := screenProbe(t)
	s := screenStart(f, submission("recordId", "value <b>&amp;</b> {!Txt}"))
	// Both choices store the same evaluated formula value. Only an explicit
	// default choice ID distinguishes Blue from the first equal-valued offer.
	checked, problems := formula.Compile(&f.catalog, "", "{!recordId}", formula.Options{Context: formula.ContextFlow, Type: formula.TText, Params: map[string]formula.Type{"recordid": formula.TText}})
	if len(problems) > 0 {
		t.Fatal(problems)
	}
	f.g.Resources["F"] = &flow.Resource{Name: "F", Kind: flow.Formula, Formula: &flow.FormulaRef{Checked: checked, Refs: []string{"recordId"}}}
	operand := &flow.Operand{Ref: "F"}
	fields := f.g.Nodes["S1"].Screen.Fields
	fields[1].Default = operand
	fields[8].Default = &flow.Operand{Ref: "Blue"}
	fields[9].Default = operand
	for _, name := range []string{"Red", "Blue"} {
		ch := f.g.Choices[name]
		ch.Value = operand
		f.g.Resources[name].Default = operand
		ch.Label = []flow.Part{{Text: "<b>"}, {Ref: "F"}, {Text: "</b>"}}
	}
	fields[1].Label = fields[8].Label
	fields[1].Help = f.g.Choices["Blue"].Label
	v := describe(t, f, s)
	want := s.Values["recordId"].Param()
	if txt := fieldView(t, v, "Txt"); txt.Value != want || txt.Help != want {
		t.Fatal(txt)
	}
	if pick := fieldView(t, v, "Pick"); pick.Value != "Blue" || pick.Choices[0].Label != want {
		t.Fatal(pick)
	}
	if radio := fieldView(t, v, "Radio"); radio.Value != "Red" {
		t.Fatal(radio)
	}
	s.answer(f.g, map[string]Answer{"Pick": {Value: value.Text("stored value"), Chosen: []Chosen{{"Red", "remembered label"}}}})
	fields[0].Text = []flow.Part{{Ref: "Pick"}}
	fields[1].Label = []flow.Part{{Text: "<i>"}, {Ref: "Pick"}, {Text: "</i>"}}
	v = describe(t, f, s)
	if txt := fieldView(t, v, "Txt"); txt.Value != nil || txt.Label != "stored value" {
		t.Fatal(txt)
	}
	if fieldView(t, v, "Pick").Value != "Red" || fieldView(t, v, "Intro").Content[0].Text != "remembered label" {
		t.Fatal(v)
	}
}

func TestScreenRecordProjection(t *testing.T) {
	f := screenProbe(t)
	s := screenStart(f, nil)
	s.Values["account"] = value.Rec("Account", map[string]any{"Name": "shown", "Phone": "private"})
	f.g.Resources["account"] = &flow.Resource{Name: "account", Type: s.Values["account"].Type()}
	intro := &f.g.Nodes["S1"].Screen.Fields[0]
	f.g.Fields = map[string]metadata.Field{"account.Name": {Name: "Name", Type: "string"}}
	intro.Text = []flow.Part{{Ref: "account.Name"}}
	if got := fieldView(t, describe(t, f, s), "Intro").Content; !reflect.DeepEqual(got, []richtext.Node{{Text: "shown"}}) {
		t.Fatal(got)
	}

	f.g.Resources["message"] = &flow.Resource{Name: "message", Kind: flow.TextTemplate, Template: []flow.Part{{Ref: "account"}}}
	assertScreenFault := func() {
		t.Helper()
		_, err := DescribeScreen(t.Context(), f.tx, f.g, s, screenTime)
		var fe *FlowError
		if !errors.As(err, &fe) || fe.Code != "UNKNOWN_EXCEPTION" || fe.Element != "S1" || fe.ElementKind != "screens" {
			t.Errorf("want S1 flow error, got %T: %v", err, err)
		}
	}
	for _, ref := range []string{"account", "message"} {
		intro.Text = []flow.Part{{Ref: ref}}
		assertScreenFault()
	}
	intro.Text = nil
	// Automatic subflow outputs are typed at runtime.
	s.Values["Call.out"] = s.Values["account"]
	f.g.Deferred = map[string]bool{"Call.out": true}
	op := flow.Operand{Ref: "Call.out"}
	fields := f.g.Nodes["S1"].Screen.Fields
	fields[1].Default = &op
	assertScreenFault()
	fields[1].Default = nil
	fields[6].Visible = []flow.Condition{{Left: "Txt", Operator: "EqualTo", Right: op}}
	assertScreenFault()
	// A deferred record can also reach a condition evaluated on the server.
	fields[6].Visible = []flow.Condition{{Left: "recordId", Operator: "StartsWith", Right: op}}
	assertScreenFault()
	fields[6].Visible = nil
	f.g.Choices["Blue"].Value = &op
	assertScreenFault()
}

func TestScreenPlainBlocks(t *testing.T) {
	f := screenProbe(t)
	s := screenStart(f, nil)
	f.g.Nodes["S1"].Screen.Fields[1].Help = []flow.Part{{Text: "<p>One <strong>word</strong></p><p>Two</p><ul><li>Three</li><li>Four</li></ul>"}}
	if got := fieldView(t, describe(t, f, s), "Txt").Help; got != "One word\nTwo\nThree\nFour" {
		t.Fatalf("help = %q", got)
	}
}
