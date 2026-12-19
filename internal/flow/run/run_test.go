package run

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"salescompel/internal/flow"
	"salescompel/internal/flow/value"
	"salescompel/internal/metadata"
	"salescompel/internal/policy"
	"salescompel/internal/records"
)

type input = map[string]json.RawMessage

func probe(t *testing.T) *flow.Graph {
	t.Helper()
	b, e := os.ReadFile("../testdata/run/probe-logic.flow")
	if e != nil {
		t.Fatal(e)
	}
	g, r := flow.Compile(&metadata.Snapshot{}, b)
	if !r.Supported {
		t.Fatal(r)
	}
	return g
}
func TestBasicModeMatchesObservation(t *testing.T) {
	g := probe(t)
	q, e := pgx.Connect(t.Context(), os.Getenv("TEST_DATABASE_URL"))
	if e != nil {
		t.Fatal(e)
	}
	defer q.Close(t.Context())
	var ins []input
	e = json.Unmarshal([]byte(`[{"mode":"basic","inName":"Ann","inN":1.234},{"mode":"basic","inMaybe":"","inName":"Bo","inN":2},{"mode":"basic","inMaybe":"z","inN":3}]`), &ins)
	if e != nil {
		t.Fatal(e)
	}
	tx, err := q.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(t.Context())
	counter := &countQueries{Tx: tx}
	bound := records.Bind(counter, policy.ExecutionContext{}, metadata.Snapshot{})
	got, e := Run(t.Context(), bound, g, Origin{}, ins, time.Now())
	if counter.calls != 1 {
		t.Fatalf("formula queries = %d, want 1", counter.calls)
	}
	if e != nil {
		t.Fatal(e)
	}
	if len(got) != len(ins) {
		t.Fatalf("got %d results for %d inputs", len(got), len(ins))
	}
	for j, r := range got {
		if !r.OK {
			t.Fatalf("input %d: %v", j, r.Errors)
		}
		for k, w := range map[string]string{"outSum": []string{"3.73", "4.5", "5.5"}[j], "outFormula": []string{"2.47", "4", "6"}[j], "outNullAdd": "1", "outTextAdd": "x", "outText": []string{"Hello Ann, n=1.23", "Hello Bo, n=2.00", "Hello , n=3.00"}[j], "outIsNull": fmt.Sprint(j == 0), "outEqualsEmpty": fmt.Sprint(j == 1)} {
			if fmt.Sprint(r.Outputs[k]) != w {
				t.Errorf("%d %s = %v, want %s", j, k, r.Outputs[k], w)
			}
		}
	}
}
func TestInputErrorsPerInterview(t *testing.T) {
	g := probe(t)
	ins := []input{{`un"known`: nil}, {"outText": nil}, {"inN": []byte(`"abc"`)}, {"inN": []byte(`"4.5"`)}, {"inN": []byte("null"), "inMaybe": []byte("null")}, {}}
	got, e := Run(t.Context(), nil, g, Origin{}, ins, time.Now())
	if e != nil {
		t.Fatal(e)
	}
	for j, r := range got {
		if j >= 4 {
			if !r.OK {
				t.Fatal(r)
			}
			continue
		}
		w := `The input parameter "inN" can't accept values of type String.`
		if j < 2 {
			w = fmt.Sprintf("The flow doesn't have a variable with the name \"%s\", or the variable isn't available for input.", []string{`un"known`, "outText"}[j])
		}
		if !reflect.DeepEqual(r.Errors, []Error{{StatusCode: "INVALID_INPUT", Message: w}}) || r.OK || r.Outputs != nil {
			t.Fatal(r)
		}
	}
}
func TestRunawayLoopStops(t *testing.T) {
	old := maxSteps
	maxSteps = 3
	defer func() { maxSteps = old }()
	g := &flow.Graph{Start: "x", Nodes: map[string]*flow.Node{"x": {Name: "x", Kind: "assignments", Next: "x"}}}
	rs, e := Run(t.Context(), nil, g, Origin{}, []input{{}, {}}, time.Now())
	if e != nil {
		t.Fatal(e)
	}
	message := "<b>Limit Exceeded</b><br>You or your organization has exceeded the maximum limit for this feature."
	for j, w := range []Error{{StatusCode: "UNKNOWN_EXCEPTION", Message: "This interview has been terminated as another interview in the same bulk execution request failed with the following error: " + message}, {StatusCode: "LIMIT_EXCEEDED", Message: message}} {
		w.Element, w.ElementKind = "x", "assignments"
		if rs[j].OK || !reflect.DeepEqual(rs[j].Errors, []Error{w}) || !reflect.DeepEqual(rs[j].Outputs, map[string]any{"Flow__InterviewStatus": "Error"}) {
			t.Fatal(rs[j])
		}
	}
}
func TestCustomConditionLogic(t *testing.T) {
	for j := 0; j < 8; j++ {
		a, b, c := j&1 != 0, j&2 != 0, j&4 != 0
		if matches("1 AND (2 OR 3)", []bool{a, b, c}) != (a && (b || c)) {
			t.Fatal(j)
		}
	}
}
func TestLoopOverCollection(t *testing.T) {
	for _, order := range []string{"Asc", "Desc"} {
		g := &flow.Graph{Start: "item", Resources: map[string]*flow.Resource{"items": {Type: value.Type{Collection: true}, Input: true}, "item": {}, "out": {}}, Outputs: []string{"out"}, Nodes: map[string]*flow.Node{"item": {Name: "item", Kind: "loops", Loop: &flow.Loop{CollectionReference: "items", IterationOrder: order, NextValue: "add"}}, "add": {Name: "add", Kind: "assignments", Next: "item", Assign: []flow.AssignItem{{Target: "out", Operator: "Add", Value: flow.Operand{Ref: "item"}}}}}}
		rs, e := Run(t.Context(), nil, g, Origin{}, []input{{"items": []byte(`["a","b","c"]`)}}, time.Now())
		if e != nil || rs[0].Outputs["out"] != map[string]string{"Asc": "abc", "Desc": "cba"}[order] {
			t.Fatal(rs, e)
		}
	}
}
func TestInterviewSizeGuard(t *testing.T) {
	old := maxInterviewBytes
	maxInterviewBytes = 2048
	defer func() { maxInterviewBytes = old }()
	v := value.Text("some text")
	g := &flow.Graph{Start: "x", Resources: map[string]*flow.Resource{"items": {Type: value.Type{Collection: true}}}, Nodes: map[string]*flow.Node{"x": {Name: "x", Kind: "assignments", Next: "x", Assign: []flow.AssignItem{{Target: "items", Operator: "AddItem", Value: flow.Operand{Literal: &v}}}}}}
	r := runner{ctx: t.Context(), g: g, now: time.Now(), members: []*interview{{}, {}}}
	for _, i := range r.members {
		r.start(i, nil)
	}
	r.step()
	if r.err != nil || !r.limited || r.steps >= maxSteps || r.members[0].result.Errors[0].StatusCode != "LIMIT_EXCEEDED" || r.members[1].result.Errors[0].StatusCode != "UNKNOWN_EXCEPTION" {
		t.Fatal(r.steps, r.err, r.members)
	}

}

type countQueries struct {
	pgx.Tx
	calls int
}

func (q *countQueries) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	q.calls++
	return q.Tx.Query(ctx, sql, args...)
}

func TestScaleAppliesOnShowAndOutput(t *testing.T) {
	g := probe(t)
	// Stop before the formula so this check exercises display and output independently of SQL.
	g.Nodes["Calc"].Assign = g.Nodes["Calc"].Assign[:4]
	got, err := Run(t.Context(), nil, g, Origin{}, []input{{"mode": []byte(`"basic"`), "inN": []byte("1.234")}}, time.Now())
	if err != nil || got[0].Outputs["outSum"] != json.Number("3.73") || got[0].Outputs["outText"] != "Hello , n=1.23" {
		t.Fatal(got, err)
	}
}
func TestOutputOnlyInputHasNullOutputs(t *testing.T) {
	g := probe(t)
	got, err := Run(t.Context(), nil, g, Origin{}, []input{{"outSum": []byte("2")}}, time.Now())
	if err != nil || got[0].OK || got[0].Outputs != nil {
		t.Fatal(got, err)
	}
}
func TestRecordGroupsByFirstMember(t *testing.T) {
	g := &flow.Graph{Nodes: map[string]*flow.Node{"a": {Name: "a", Record: &flow.RecordOp{}}, "b": {Name: "b", Record: &flow.RecordOp{}}, "jump": {Name: "jump", Kind: "assignments", Next: "b"}}}
	r := runner{ctx: t.Context(), g: g, members: []*interview{{index: 0, next: "jump"}, {index: 1, next: "a"}, {index: 2, next: "b"}}}
	groups, waiting := r.step()
	if !waiting || len(groups) != 2 || groups[0].node.Name != "b" || len(groups[0].members) != 2 || groups[0].members[1].index != 2 || groups[1].node.Name != "a" || r.steps != 4 {
		t.Fatal(groups, r.steps)
	}
}

func TestGlobalsAndInputCount(t *testing.T) {
	now := time.Date(2026, 12, 16, 10, 30, 0, 0, time.UTC)
	g := &flow.Graph{Start: "assign", Nodes: map[string]*flow.Node{"assign": {Name: "assign", Kind: "assignments"}}, Resources: map[string]*flow.Resource{}}
	for name, kind := range map[string]value.Kind{"InterviewGuid": value.KString, "CurrentDate": value.KDate, "CurrentDateTime": value.KDateTime, "InterviewStartTime": value.KDateTime} {
		g.Resources[name] = &flow.Resource{Type: value.Type{Kind: kind}}
		g.Outputs = append(g.Outputs, name)
		g.Nodes["assign"].Assign = append(g.Nodes["assign"].Assign, flow.AssignItem{Target: name, Operator: "Assign", Value: flow.Operand{Ref: "$Flow." + name}})
	}
	rs, err := Run(t.Context(), nil, g, Origin{}, []input{{}, {}}, now)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rs {
		o := r.Outputs
		if o["InterviewGuid"] != o["Flow__InterviewGuid"] || o["CurrentDate"] != "2026-12-16" || o["CurrentDateTime"] != o["InterviewStartTime"] || o["CurrentDateTime"] != value.DateTime(now).Wire(value.Type{Kind: value.KDateTime}) {
			t.Fatal(o)
		}
	}
	if rs[0].Outputs["InterviewGuid"] == rs[1].Outputs["InterviewGuid"] {
		t.Fatal("reused GUID")
	}
	rs, err = Run(t.Context(), nil, g, Origin{}, make([]input, 2001), now)
	if err != nil || len(rs) != 2001 {
		t.Fatal(len(rs), err)
	}
	for _, r := range rs {
		if !reflect.DeepEqual(r.Errors, []Error{{StatusCode: "UNKNOWN_EXCEPTION", Message: "Cannot specify more than 2000 requests"}}) {
			t.Fatal(r)
		}
	}
	rs, err = Run(t.Context(), nil, g, Origin{}, nil, now)
	if rs == nil || len(rs) != 0 || err != nil {
		t.Fatal(rs, err)
	}
}

func TestBatchedFormulaReadsObserveEarlierAssignments(t *testing.T) {
	g := probe(t)
	g.Start = "Calc"
	num := value.Num("1")
	g.Nodes["Calc"].Next = ""
	g.Nodes["Calc"].Assign = []flow.AssignItem{
		{Target: "outSum", Operator: "Assign", Value: flow.Operand{Ref: "Doubled"}},
		{Target: "outNullAdd", Operator: "Assign", Value: flow.Operand{Ref: "Doubled"}},
		{Target: "inN", Operator: "Add", Value: flow.Operand{Literal: &num}},
		{Target: "outFormula", Operator: "Assign", Value: flow.Operand{Ref: "Doubled"}},
	}
	conn, err := pgx.Connect(t.Context(), os.Getenv("TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(t.Context())
	tx, err := conn.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(t.Context())
	q := &countQueries{Tx: tx}
	rs, err := execute(t.Context(), nil, q, g, Origin{}, []input{{"inN": []byte("1.234")}, {"inN": []byte("2")}}, time.Now())
	if err != nil || q.calls != 2 {
		t.Fatal(err, q.calls)
	}
	for j, r := range rs {
		if r.Outputs["outFormula"] != []json.Number{"4.47", "6"}[j] || r.Outputs["outSum"] != []json.Number{"2.47", "4"}[j] {
			t.Fatal(r)
		}
	}
}

func TestDecisionPreservesTemplateLimit(t *testing.T) {
	old := maxInterviewBytes
	maxInterviewBytes = 4
	defer func() { maxInterviewBytes = old }()
	g := &flow.Graph{Start: "decision", Resources: map[string]*flow.Resource{
		"flag": {Type: value.Type{Kind: value.KBoolean}},
		"rhs":  {Kind: flow.TextTemplate, Template: []flow.Part{{Text: "large"}}},
	}, Nodes: map[string]*flow.Node{"decision": {Name: "decision", Kind: "decisions", Rules: []flow.Rule{{Conditions: []flow.Condition{{Left: "flag", Operator: "IsNull", Right: flow.Operand{Ref: "rhs"}}}}}}}}
	rs, err := Run(t.Context(), nil, g, Origin{}, []input{{}, {}}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{"LIMIT_EXCEEDED", "UNKNOWN_EXCEPTION"} {
		if len(rs[i].Errors) != 1 || rs[i].Errors[0].StatusCode != want || !strings.Contains(rs[i].Errors[0].Message, limitMessage) {
			t.Fatal(rs)
		}
	}
}

func TestAddItemLoopAllocation(t *testing.T) {
	const count = 2048
	old := maxSteps
	maxSteps = count
	defer func() { maxSteps = old }()
	item := value.Rec("Account", map[string]any{"Name": "example"})
	g := &flow.Graph{Start: "add", Resources: map[string]*flow.Resource{
		"items": {Type: value.Type{Kind: value.KRecord, Object: "Account", Collection: true}},
	}, Nodes: map[string]*flow.Node{"add": {Name: "add", Kind: "assignments", Next: "add", Assign: []flow.AssignItem{{Target: "items", Operator: "AddItem", Value: flow.Operand{Literal: &item}}}}}}
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	rs, err := Run(t.Context(), nil, g, Origin{}, []input{{}}, time.Now())
	runtime.ReadMemStats(&after)
	if err != nil || len(rs[0].Errors) != 1 || rs[0].Errors[0].StatusCode != "LIMIT_EXCEEDED" {
		t.Fatal(rs, err)
	}
	// Allow 8 KiB per step for the scheduler and evaluator. Cloning the list
	// at each step copies over two million slots for this interview alone.
	if allocated := after.TotalAlloc - before.TotalAlloc; allocated > count*8192 {
		t.Fatalf("%d AddItems allocated %d bytes", count, allocated)
	}
}

func TestRemoveAllWalkConsumesStepBudget(t *testing.T) {
	const n = 4001
	const scanCharge = (n + 999) / 1000
	const remaining = 10*(1+scanCharge) - 1
	old := maxSteps
	maxSteps = 2*n + 1 + remaining // Build loop, including its final exhaustion check.
	defer func() { maxSteps = old }()

	item, absent, one := value.Text("item"), value.Text("absent"), value.Num("1")
	list := value.Type{Kind: value.KString, Collection: true}
	seed := make([]value.Value, n)
	for j := range seed {
		seed[j] = item
	}
	for _, tc := range []struct {
		op, target string
		completed  int
	}{
		{"RemoveAll", "items", remaining / (1 + scanCharge)},
		{"Assign", "scalar", remaining},
	} {
		t.Run(tc.op, func(t *testing.T) {
			g := &flow.Graph{Start: "build", Resources: map[string]*flow.Resource{
				"seed": {Type: list}, "items": {Type: list}, "scalar": {Type: item.Type()}, "completed": {Type: one.Type()},
			}, Nodes: map[string]*flow.Node{
				"build":  {Name: "build", Kind: "loops", Loop: &flow.Loop{CollectionReference: "seed", NextValue: "append", NoMoreValues: "repeat"}},
				"append": {Name: "append", Kind: "assignments", Next: "build", Assign: []flow.AssignItem{{Target: "items", Operator: "AddItem", Value: flow.Operand{Literal: &item}}}},
				"repeat": {Name: "repeat", Kind: "assignments", Next: "repeat", Assign: []flow.AssignItem{
					{Target: tc.target, Operator: tc.op, Value: flow.Operand{Literal: &absent}},
					{Target: "completed", Operator: "Add", Value: flow.Operand{Literal: &one}},
				}},
			}}
			i := &interview{}
			r := runner{ctx: t.Context(), g: g, members: []*interview{i}}
			r.start(i, nil)
			r.store(i, "seed", value.List(list, seed))
			r.step()
			if r.err != nil || !r.limited || len(i.result.Errors) != 1 || i.result.Errors[0].StatusCode != "LIMIT_EXCEEDED" || r.steps != maxSteps+1 {
				t.Fatalf("steps %d, result %+v, error %v", r.steps, i.result, r.err)
			}
			if got := i.values["completed"].Text(one.Type()); got != strconv.Itoa(tc.completed) || i.values["items"].Len() != n {
				t.Fatalf("completed %s iterations, want %d with %d items", got, tc.completed, n)
			}
		})
	}
}

func TestCollectionMembershipBudget(t *testing.T) {
	const n = 1001
	old := maxSteps
	defer func() { maxSteps = old }()
	for _, item := range []value.Value{value.Text("x"), value.Rec("Account", map[string]any{"Name": "x"})} {
		isRecord := item.Type().Kind == value.KRecord
		target := make([]value.Value, n)
		other := make([]value.Value, n)
		for j := range target {
			target[j] = item
			other[j] = value.Null(item.Type())
		}
		list := value.List(item.Type(), target)
		operand := value.List(item.Type(), other)
		g := &flow.Graph{Start: "filter", Resources: map[string]*flow.Resource{"items": {Type: list.Type()}}, Nodes: map[string]*flow.Node{
			"filter": {Name: "filter", Kind: "assignments", Assign: []flow.AssignItem{{Target: "items", Operator: "RemoveUncommon", Value: flow.Operand{Literal: &operand}}}},
		}}
		maxSteps = 1 + (2*n+999)/1000
		i := &interview{}
		r := runner{ctx: t.Context(), g: g, members: []*interview{i}}
		r.start(i, nil)
		r.store(i, "items", list)
		r.step()
		if isRecord {
			if !r.limited || len(i.result.Errors) != 1 || i.result.Errors[0].StatusCode != "LIMIT_EXCEEDED" || r.steps != 1+(n*n+999)/1000 {
				t.Fatalf("record filter: steps %d result %+v", r.steps, i.result)
			}
			got := i.values["items"]
			if !reflect.DeepEqual(got.Wire(list.Type()), value.List(item.Type(), target).Wire(list.Type())) {
				t.Fatal("rejected record filter mutated the target")
			}
		} else if r.limited || r.steps != maxSteps || len(i.result.Errors) != 0 || i.values["items"].Len() != 0 {
			t.Fatalf("scalar filter: steps %d result %+v", r.steps, i.result)
		}
	}
}
