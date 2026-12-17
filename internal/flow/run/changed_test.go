package run

import (
	"salescompel/internal/flow"
	"salescompel/internal/flow/value"
	"salescompel/internal/metadata"
	"testing"
)

func TestIsChangedOperator(t *testing.T) {
	rt := value.Type{Kind: value.KRecord, Object: "Account"}
	f := metadata.Field{Name: "Name", Type: "string"}
	g := &flow.Graph{Resources: map[string]*flow.Resource{"$Record": {Type: rt}, "$Record__Prior": {Type: rt}}, Fields: map[string]metadata.Field{"$Record.Name": f, "$Record__Prior.Name": f}}
	for _, tc := range []struct {
		prior   string
		changed bool
	}{
		{`{"Name":"before"}`, true}, {`{"Name":"after"}`, false}, {"null", false}, {`{"Name":null}`, true},
	} {
		for _, expected := range []bool{true, false} {
			i := &interview{values: map[string]value.Value{}}
			for name, raw := range map[string]string{"$Record": `{"Name":"after"}`, "$Record__Prior": tc.prior} {
				v, err := value.FromJSON(rt, name, []byte(raw))
				if err != nil {
					t.Fatal(err)
				}
				i.values[name] = v
			}
			b := value.Bool(expected)
			n := &flow.Node{Kind: "decisions", DefaultNext: "no", Rules: []flow.Rule{{Next: "yes", Conditions: []flow.Condition{{Left: "$Record.Name", Operator: "IsChanged", Right: flow.Operand{Literal: &b}}}}}}
			r := runner{g: g}
			r.logic(group{n, []*interview{i}})
			want := "no"
			if tc.changed == expected {
				want = "yes"
			}
			if r.err != nil || len(i.result.Errors) > 0 || i.next != want {
				t.Errorf("prior %s expected %v: next %q errors %v %v", tc.prior, expected, i.next, i.result.Errors, r.err)
			}
		}
	}
}
