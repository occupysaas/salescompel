package formula

import (
	"reflect"
	"testing"
)

func TestEvalAllOneQuery(t *testing.T) {
	tx, _, s := newProbeTenant(t)
	q := &countingTx{Tx: tx}
	checks := validationChecks(t, s, "ISNEW()", "PRIORVALUE(Text__c)", "1 / Num__c")
	rows := []WriteRow{{IsNew: true, New: map[string]any{"Text__c": "one", "Num__c": "1"}}, {Old: map[string]any{"Text__c": "two"}}}
	got, err := EvalAll(t.Context(), q, s, checks, probeObject, Env{}, rows)
	want := [][]Result{{{Value: true}, {Value: "one"}, {Value: "1"}}, {{Value: false}, {Value: "two"}, {Err: true}}}
	if err != nil || q.queries != 1 || !reflect.DeepEqual(got, want) {
		t.Fatal(got, q.queries, err)
	}
}
func TestEvalAllSavepointTx(t *testing.T) {
	tx, _, s := newProbeTenant(t)
	sub, err := tx.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	got, err := EvalAll(t.Context(), sub, s, validationChecks(t, s, "ISNEW()"), probeObject, Env{}, []WriteRow{{IsNew: true}})
	if err != nil || !reflect.DeepEqual(got, [][]Result{{{Value: true}}}) {
		t.Fatal(got, err)
	}
	if err = sub.Rollback(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func TestEvalAllRejectsTooManyParameters(t *testing.T) {
	s := probeSnapshot()
	check := checkedFor(t, s, "Probe__c", "Num__c + 1", TNumber)
	// Each check binds one literal. The field array and three fixed binds
	// bring the total to 65536.
	checks := make([]*Checked, 65532)
	for i := range checks {
		checks[i] = check
	}
	_, err := EvalAll(t.Context(), nil, s, checks, "Probe__c", Env{}, []WriteRow{{}})
	if err == nil || err.Error() != "formula batch has too many parameters" {
		t.Fatal(err)
	}
}
