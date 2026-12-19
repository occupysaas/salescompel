package run

import (
	"encoding/json"
	"errors"
	"reflect"
	"testing"
	"time"

	"salescompel/internal/flow"
	"salescompel/internal/flow/value"
	"salescompel/internal/metadata"
	"salescompel/internal/policy"
	"salescompel/internal/records"
)

func triggerGraph(object string) *flow.Graph {
	rt := value.Type{Kind: value.KRecord, Object: object}
	return &flow.Graph{Trigger: &flow.Trigger{Object: object}, Resources: map[string]*flow.Resource{"$Record": {Type: rt}, "$Record__Prior": {Type: rt}}, Fields: map[string]metadata.Field{}, Nodes: map[string]*flow.Node{}}
}
func assignRef(target, ref string) flow.AssignItem {
	return flow.AssignItem{Target: target, Operator: "Assign", Value: flow.Operand{Ref: ref}}
}
func TestRunRecordAssigns(t *testing.T) {
	g := triggerGraph("Account")
	for _, name := range []string{"Rating", "Industry", "AnnualRevenue"} {
		f := metadata.Field{Name: name, Type: "picklist"}
		if name == "AnnualRevenue" {
			f.Type = "currency"
			f.Scale = 2
		}
		g.Fields["$Record."+name] = f
	}
	g.Start = "Set"
	g.Nodes["Set"] = &flow.Node{Name: "Set", Kind: "assignments", Assign: []flow.AssignItem{assignRef("$Record.Rating", "$Record.Industry"), assignRef("$Record.AnnualRevenue", "$Record.AnnualRevenue")}}
	rec := map[string]any{"Industry": "Warm", "Rating": "Hot", "AnnualRevenue": 12}
	changes, err := RunRecord(t.Context(), nil, nil, g, Origin{}, "Rate#1", rec, nil, time.Now())
	check(t, err)
	if !reflect.DeepEqual(changes, map[string]any{"Rating": "Warm"}) || rec["Rating"] != "Hot" {
		t.Fatal(changes, rec)
	}
}
func TestRunRecordNumericChanges(t *testing.T) {
	g := triggerGraph("Account")
	g.Fields["$Record.annualrevenue"] = metadata.Field{Name: "AnnualRevenue", Type: "currency", Scale: 2}
	g.Start = "Round"
	g.Nodes["Round"] = &flow.Node{Name: "Round", Kind: "assignments", Assign: []flow.AssignItem{assignRef("$Record.annualrevenue", "$Record.annualrevenue")}}
	for _, tc := range []struct {
		initial any
		want    map[string]any
	}{
		{12, map[string]any{}},
		{json.Number("12.345"), map[string]any{"AnnualRevenue": json.Number("12.35")}},
	} {
		changes, err := RunRecord(t.Context(), nil, nil, g, Origin{}, "Round#1", map[string]any{"AnnualRevenue": tc.initial}, nil, time.Now())
		check(t, err)
		if !reflect.DeepEqual(changes, tc.want) {
			t.Errorf("initial %v: got %#v, want %#v", tc.initial, changes, tc.want)
		}
	}
}

func TestRunRecordPrior(t *testing.T) {
	g := triggerGraph("Opportunity")
	stage := metadata.Field{Name: "StageName", Type: "picklist"}
	g.Fields["$Record__Prior.StageName"] = stage
	g.Fields["$Record.Description"] = metadata.Field{Name: "Description", Type: "string"}
	open := value.Text("Open")
	g.Start = "Check"
	g.Nodes["Check"] = &flow.Node{Name: "Check", Kind: "decisions", Rules: []flow.Rule{{Next: "Set", Conditions: []flow.Condition{{Left: "$Record__Prior.StageName", Operator: "EqualTo", Right: flow.Operand{Literal: &open}}}}}}
	g.Nodes["Set"] = &flow.Node{Name: "Set", Kind: "assignments", Assign: []flow.AssignItem{assignRef("$Record.Description", "$Record__Prior.StageName")}}
	for _, prior := range []map[string]any{nil, {"StageName": "Open"}} {
		changes, err := RunRecord(t.Context(), nil, nil, g, Origin{}, "Stage#1", map[string]any{"StageName": "Closed"}, prior, time.Now())
		check(t, err)
		if changes["Description"] != prior["StageName"] {
			t.Fatal(changes)
		}
	}
}
func lookupTrigger() *flow.Graph {
	g := triggerGraph("Account")
	g.Start = "Find"
	g.Fields["$Record.Description"] = metadata.Field{Name: "Description", Type: "string"}
	g.Fields["$Record.Name"] = metadata.Field{Name: "Name", Type: "string"}
	g.Nodes["Find"] = &flow.Node{Name: "Find", Record: &flow.RecordOp{Op: "lookup", Object: "Account", First: true, Filters: []flow.Filter{{Field: "Name", Operator: "EqualTo", Value: flow.Operand{Ref: "$Record.Name"}}}, OutputAssignments: []flow.FieldAssign{{Field: "Name", Target: "$Record.Description"}}}}
	return g
}
func TestRunRecordLookupChargedOnce(t *testing.T) {
	f := recordProbe(t)
	for _, name := range []string{"first", "second"} {
		_, err := f.tx.Create(t.Context(), "Account", map[string]any{"Name": name})
		check(t, err)
	}
	f.addUser("005000000000052AAA", policy.Permissions{})
	ctx, a := f.tx.Automation(t.Context())
	g := lookupTrigger()
	for _, name := range []string{"first", "second"} {
		changes, err := RunRecord(ctx, a, f.db, g, Origin{}, "FindAccount#1", map[string]any{"Name": name}, nil, time.Now())
		check(t, err)
		if changes["Description"] != name {
			t.Fatal(changes)
		}
	}
	check(t, a.Reserve(99, 0, 0))
	if a.Reserve(100, 0, 0) == nil {
		t.Fatal("lookup was not charged")
	}
}
func TestRunRecordFault(t *testing.T) {
	f := recordProbe(t)
	ctx, a := f.tx.Automation(t.Context())
	g := lookupTrigger()
	g.Nodes["Find"].Record.Filters[0].Field = "Deleted__c"
	_, err := RunRecord(ctx, a, f.db, g, Origin{}, "FindAccount#1", map[string]any{"Name": "test"}, nil, time.Now())
	var fault *FlowError
	if !errors.As(err, &fault) || fault.Code != "CANNOT_EXECUTE_FLOW_TRIGGER" || fault.Message != "Field is unavailable" {
		t.Fatal(err)
	}
}
func TestRunRecordFaultConnector(t *testing.T) {
	f := recordProbe(t)
	ctx, a := f.tx.Automation(t.Context())
	g := lookupTrigger()
	rec := map[string]any{"Name": "test"}
	// Leave only one charge for Find. Reusing it at the ceiling must succeed.
	for range 99 {
		_, err := a.Query(ctx, records.ModeSystem, "SELECT Id FROM Account LIMIT 1")
		check(t, err)
	}
	for range 2 {
		_, err := RunRecord(ctx, a, f.db, g, Origin{}, "FindAccount#1", rec, nil, time.Now())
		check(t, err)
	}
	g.Nodes["Find"].Fault = "Recover"
	g.Nodes["Recover"] = &flow.Node{Name: "Recover", Kind: "assignments", Assign: []flow.AssignItem{assignRef("$Record.Description", "$Flow.FaultMessage")}}
	changes, err := RunRecord(ctx, a, f.db, g, Origin{}, "FindAccount#2", rec, nil, time.Now())
	check(t, err)
	if changes["Description"] != "Too many SOQL queries: 101" {
		t.Fatal(changes)
	}
	check(t, a.Reserve(0, 0, 0))
	g.Nodes["Find"].Fault = ""
	_, err = RunRecord(ctx, a, f.db, g, Origin{}, "FindAccount#2", rec, nil, time.Now())
	var limit *records.LimitError
	if !errors.As(err, &limit) || limit.Message != limitMessage {
		t.Fatal(err)
	}
}
