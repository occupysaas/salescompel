package run

import (
	"errors"
	"testing"
	"time"

	"salescompel/internal/flow"
	"salescompel/internal/flow/value"
	"salescompel/internal/metadata"
	"salescompel/internal/policy"
	"salescompel/internal/soql"
)

func afterGraph(object string, op *flow.RecordOp) *flow.Graph {
	g := triggerGraph(object)
	g.Trigger.AfterSave = true
	g.Start = "Write"
	g.Nodes[g.Start] = &flow.Node{Name: g.Start, Record: op}
	return g
}
func (f *recordFixture) after(g *flow.Graph, rec map[string]any) error {
	ctx, a := f.tx.Automation(f.t.Context())
	return RunAfterSave(ctx, a, f.db, g, Origin{}, "Example#1", rec, nil, time.Now())
}
func afterText(field, text string) flow.FieldAssign {
	v := value.Text(text)
	return flow.FieldAssign{Field: field, Value: flow.Operand{Literal: &v}}
}
func TestRunAfterSaveCreatesRelated(t *testing.T) {
	f := recordProbe(t)
	id, err := f.tx.Create(t.Context(), "Account", map[string]any{"Name": "Parent"})
	check(t, err)
	admin := f.tx
	f.addUser("005000000000052AAA", policy.Permissions{})
	g := afterGraph("Account", &flow.RecordOp{Op: "create", Object: "Task", Assignments: []flow.FieldAssign{{Field: "WhatId", Value: flow.Operand{Ref: "$Record.Id"}}, afterText("Subject", "Follow up")}})
	g.Fields["$Record.Id"] = metadata.Field{Name: "Id", Type: "id"}
	check(t, f.after(g, map[string]any{"Id": id}))
	res, err := admin.Query(t.Context(), "SELECT WhatId FROM Task", soql.Options{})
	check(t, err)
	if len(res.Records) != 1 || res.Records[0]["WhatId"] != id {
		t.Fatal(res)
	}
}
func TestRunAfterSaveUpdatesFiltered(t *testing.T) {
	f := recordProbe(t)
	id, err := f.tx.Create(t.Context(), "Account", map[string]any{"Name": "Parent"})
	check(t, err)
	_, err = f.tx.Create(t.Context(), "Account", map[string]any{"Name": "Other"})
	check(t, err)
	g := afterGraph("Contact", &flow.RecordOp{Op: "update", Object: "Account", Filters: []flow.Filter{{Field: "Id", Operator: "EqualTo", Value: flow.Operand{Ref: "$Record.AccountId"}}}, Assignments: []flow.FieldAssign{afterText("Name", "Updated")}})
	g.Fields["$Record.AccountId"] = metadata.Field{Name: "AccountId", Type: "reference"}
	check(t, f.after(g, map[string]any{"AccountId": id}))
	f.names(map[string]int{"Updated": 1, "Other": 1})
}
func TestRunAfterSaveChargedOnce(t *testing.T) {
	f := recordProbe(t)
	ctx, a := f.tx.Automation(t.Context())
	g := afterGraph("Account", &flow.RecordOp{Op: "create", Object: "Account", Assignments: []flow.FieldAssign{afterText("Name", "Child")}})
	for range 2 {
		check(t, RunAfterSave(ctx, a, f.db, g, Origin{}, "Example#1", map[string]any{}, nil, time.Now()))
	}
	check(t, a.Reserve(0, 149, 9998))
	if a.Reserve(0, 150, 0) == nil || a.Reserve(0, 0, 9999) == nil {
		t.Fatal("expected one statement and two rows")
	}
}

const missingLastName = "This error occurred when the flow tried to create records: REQUIRED_FIELD_MISSING: Required fields are missing: [LastName]. You can look up ExceptionCode values in the SOAP API Developer Guide."

func TestRunAfterSaveRowFault(t *testing.T) {
	f := recordProbe(t)
	g := afterGraph("Account", &flow.RecordOp{Op: "create", Object: "Contact"})
	err := f.after(g, map[string]any{})
	var fault *FlowError
	if !errors.As(err, &fault) || fault.Code != "REQUIRED_FIELD_MISSING" || fault.Message != missingLastName {
		t.Fatal(err)
	}
}
func TestRunAfterSaveFaultConnector(t *testing.T) {
	f := recordProbe(t)
	g := afterGraph("Account", &flow.RecordOp{Op: "create", Object: "Contact"})
	g.Nodes["Write"].Fault = "Recover"
	g.Nodes["Recover"] = &flow.Node{Name: "Recover", Record: &flow.RecordOp{Op: "create", Object: "Account", Assignments: []flow.FieldAssign{afterText("Name", "Recovered"), {Field: "Description", Value: flow.Operand{Ref: "$Flow.FaultMessage"}}}}}
	check(t, f.after(g, map[string]any{}))
	res, err := f.tx.Query(t.Context(), "SELECT Description FROM Account", soql.Options{})
	check(t, err)
	const want = "This error occurred when the flow tried to create records: REQUIRED_FIELD_MISSING: Required fields are missing: [LastName]. You can look up ExceptionCode values in the <a href='https://developer.salesforce.com/docs/atlas.en-us.api.meta/api/sforce_api_calls_concepts_core_data_objects.htm#'>SOAP API Developer Guide</a>."
	if len(res.Records) != 1 || res.Records[0]["Description"] != want {
		t.Fatal(res)
	}
}

func TestRunAfterSaveSelfUpdate(t *testing.T) {
	for _, explicit := range []bool{false, true} {
		name := "changed fields"
		if explicit {
			name = "explicit assignments"
		}
		t.Run(name, func(t *testing.T) {
			f := recordProbe(t)
			id, err := f.tx.Create(t.Context(), "Account", map[string]any{"Name": "Stored"})
			check(t, err)
			// An earlier element has already changed Name in storage.
			rec := map[string]any{"Id": id, "Name": "At interview start", "Description": "Old"}
			op := &flow.RecordOp{Op: "update", Object: "Account", Input: "$Record"}
			if explicit {
				op.Assignments = []flow.FieldAssign{afterText("Name", "Explicit")}
			}
			g := afterGraph("Account", op)
			g.Start = "Set"
			g.Fields["$Record.Description"] = metadata.Field{Name: "Description", Type: "string"}
			g.Fields["$Record__Prior.Name"] = metadata.Field{Name: "Name", Type: "string"}
			g.Nodes["Set"] = &flow.Node{Name: "Set", Kind: "assignments", Next: "Write", Assign: []flow.AssignItem{assignRef("$Record.Description", "$Record__Prior.Name")}}
			ctx, a := f.tx.Automation(t.Context())
			check(t, RunAfterSave(ctx, a, f.db, g, Origin{}, "Self#1", rec, map[string]any{"Name": "From prior"}, time.Now()))
			res, err := f.tx.Query(t.Context(), "SELECT Name,Description FROM Account", soql.Options{})
			check(t, err)
			wantName := "Stored"
			var wantDescription any = "From prior"
			if explicit {
				wantName = "Explicit"
				wantDescription = nil
			}
			if len(res.Records) != 1 || res.Records[0]["Name"] != wantName || res.Records[0]["Description"] != wantDescription || rec["Description"] != "Old" {
				t.Fatal(res, rec)
			}
		})
	}
}

func TestRunAfterSaveSelfUpdateNoChangeCharges(t *testing.T) {
	f := recordProbe(t)
	id, err := f.tx.Create(t.Context(), "Account", map[string]any{"Name": "Stored"})
	check(t, err)
	g := afterGraph("Account", &flow.RecordOp{Op: "update", Object: "Account", Input: "$Record"})
	ctx, a := f.tx.Automation(t.Context())
	check(t, RunAfterSave(ctx, a, f.db, g, Origin{}, "NoChange#1", map[string]any{"Id": id, "Name": "Stored"}, nil, time.Now()))
	// The whole DML budget (150 statements, 10000 rows) is still free.
	check(t, a.Reserve(0, 150, 10000))
}
