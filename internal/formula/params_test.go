package formula

import (
	"reflect"
	"strings"
	"testing"
	"time"
)

func checkFlow(t *testing.T, src string, typ Type, params map[string]Type) *Checked {
	t.Helper()
	c, p := Compile(nil, "", src, Options{Context: ContextFlow, Type: typ, Params: params})
	if len(p) != 0 || c.Type != typ {
		t.Fatal(src, p)
	}
	return c
}
func TestFlowMergeFieldCompiles(t *testing.T) {
	checkFlow(t, "{!inN} * 2", TNumber, map[string]Type{"inn": TNumber})
}
func TestFlowMergeUnknown(t *testing.T) {
	for _, src := range []string{"{!nope}", "nope"} {
		_, p := Compile(nil, "", src, Options{Context: ContextFlow, Params: map[string]Type{"inn": TNumber}})
		if len(p) != 1 || !strings.Contains(p[0].Message, "nope") {
			t.Fatal(src, p)
		}
	}
}
func TestEvalParamsBatch(t *testing.T) {
	c := checkFlow(t, "{! inN } * 2", TNumber, map[string]Type{"inn": TNumber})
	tx, _, _ := newProbeTenant(t)
	q := &countingTx{Tx: tx}
	got, err := EvalParams(t.Context(), q, c, Env{}, []map[string]any{{"inn": "1.234"}, {"inn": "2"}, {"inn": nil}})
	if err != nil || q.queries != 1 || !reflect.DeepEqual(got, []Result{{Value: "2.468"}, {Value: "4"}, {}}) {
		t.Fatal(got, err, q.queries)
	}
}
func TestFlowDateGlobals(t *testing.T) {
	c := checkFlow(t, "{!$Flow.CurrentDate}", TDate, map[string]Type{"$flow.currentdate": TDate})
	tx, _, _ := newProbeTenant(t)
	zone, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	got, err := EvalParams(t.Context(), tx, c, Env{Now: time.Date(2026, 12, 16, 2, 0, 0, 0, time.UTC), Zone: zone}, []map[string]any{{}})
	if err != nil || !reflect.DeepEqual(got, []Result{{Value: "2026-12-15"}}) {
		t.Fatal(got, err)
	}
}
func TestRecordContextUnchanged(t *testing.T) {
	_, p := Compile(probeSnapshot(), probeObject, "{!inN}", Options{Params: map[string]Type{"inn": TNumber}})
	if len(p) != 1 || p[0].Code != CodeSyntax {
		t.Fatal(p)
	}
}

func TestFlowDecimalPrecision(t *testing.T) {
	c := checkFlow(t, "{!n}", TNumber, map[string]Type{"n": TNumber})
	tx, _, _ := newProbeTenant(t)
	decimal := "0." + strings.Repeat("123", 15)
	got, err := EvalParams(t.Context(), tx, c, Env{}, []map[string]any{{"n": decimal}})
	if err != nil || !reflect.DeepEqual(got, []Result{{Value: decimal}}) {
		t.Fatal(got, err)
	}
}

func TestPriorFormulasRefusedOutsideTrigger(t *testing.T) {
	for _, src := range []string{"ISNEW()", "ISCHANGED({!name})", "PRIORVALUE({!name})"} {
		_, p := Compile(nil, "", src, Options{Context: ContextFlow, Params: map[string]Type{"name": TText}})
		if len(p) != 1 || p[0].Code != CodeFunctionContext {
			t.Fatal(src, p)
		}
	}
}
