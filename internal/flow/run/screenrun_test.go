package run

import (
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"salescompel/internal/flow"
	"salescompel/internal/flow/value"
	"salescompel/internal/formula"
	"salescompel/internal/metadata"
	"salescompel/internal/policy"
	"salescompel/internal/policy/policytest"
	"salescompel/internal/records"
)

var screenTime = time.Date(2026, 12, 19, 12, 0, 1, 123456000, time.UTC)

func screenProbe(t *testing.T) *recordFixture {
	t.Helper()
	if !flow.SupportsType("Flow", "") {
		flow.RegisterType("Flow", "")
		t.Cleanup(func() { flow.UnregisterType("Flow", "") })
	}
	for _, kind := range []string{"screens", "choices", "dynamicChoiceSets"} {
		if !flow.Supports(kind) {
			flow.Register(kind)
			t.Cleanup(func() { flow.Unregister(kind) })
		}
	}
	f := recordProbe(t)
	src, err := os.ReadFile("../testdata/screens/v1/P72_Probe.flow-meta.xml")
	check(t, err)
	g, report := flow.Compile(&f.catalog, src)
	if !report.Supported {
		t.Fatal(report)
	}
	f.g = g
	return f
}

func screenStart(f *recordFixture, in input) State {
	f.t.Helper()
	r, err := StartScreen(f.t.Context(), f.tx, f.g, Origin{}, in, screenTime)
	check(f.t, err)
	if r.Err != nil || r.Finished || r.State.GUID == "" {
		f.t.Fatalf("start: %+v", r)
	}
	return r.State
}

func screenNext(f *recordFixture, s State, answers map[string]Answer, want string) State {
	f.t.Helper()
	r, err := ContinueScreen(f.t.Context(), f.tx, f.g, Origin{}, s, answers, screenTime.Add(24*time.Hour))
	check(f.t, err)
	if r.Err != nil || r.Finished != (want == "") || r.State.Screen != want {
		f.t.Fatalf("from %s: got screen %q, finished %t, error %+v; want %q", s.Screen, r.State.Screen, r.Finished, r.Err, want)
	}
	if !r.Finished && r.State.GUID != s.GUID {
		f.t.Fatalf("interview GUID changed at %s", want)
	}
	return r.State
}

func screenJSON(t *testing.T, s State) State {
	t.Helper()
	raw, err := json.Marshal(s)
	check(t, err)
	var saved State
	check(t, json.Unmarshal(raw, &saved))
	return saved
}

func walkScreenProbe(t *testing.T, persist bool) {
	t.Helper()
	f := screenProbe(t)
	save := func(s State) State {
		if persist {
			return screenJSON(t, s)
		}
		return s
	}
	s := save(screenStart(f, input{"recordId": []byte(`"record"`)}))
	if s.Screen != "S1" || len(s.Path) != 1 || s.Path[0].Screen != "S1" || s.Values["recordId"].Param() != "record" {
		t.Fatal(s)
	}
	f.names(map[string]int{})
	chosen := []Chosen{{ID: "Blue", Label: "Blue"}}
	s = save(screenNext(f, s, map[string]Answer{"Txt": {Value: value.Text("P72 Account")}, "Pick": {Value: value.Text("Blue value"), Chosen: chosen}}, "S2"))
	if s.Values["Make"].Param() == nil || s.Values["Pick"].Param() != "Blue value" || !slices.Equal(s.Answers["S1"]["Pick"].Chosen, chosen) {
		t.Fatal(s)
	}
	f.names(map[string]int{"P72 Account": 1})
	s = save(screenNext(f, s, nil, "S3"))
	screenNext(f, s, nil, "")
}

func TestScreenRunStopsAndContinues(t *testing.T) { walkScreenProbe(t, false) }
func TestScreenStateSurvivesJSON(t *testing.T)    { walkScreenProbe(t, true) }

func TestScreenPreviousKeepsAnswers(t *testing.T) {
	f := screenProbe(t)
	s := screenStart(f, nil)
	if _, ok := PreviousScreen(f.g, s, nil); ok {
		t.Fatal("back from first screen")
	}
	first := map[string]Answer{"Txt": {Value: value.Text("Again")}, "Hidden": {Value: value.Text("old")}, "Check": {Value: value.Bool(true)}}
	s = screenNext(f, s, first, "S2")
	f.g.Nodes["S2"].Screen.Back = false
	if _, ok := PreviousScreen(f.g, s, nil); ok {
		t.Fatal("back disabled on second screen")
	}
	f.g.Nodes["S2"].Screen.Back = true
	s, ok := PreviousScreen(f.g, s, map[string]Answer{"Second": {Value: value.Text("draft")}})
	if !ok || s.Screen != "S1" || s.Answers["S1"]["Txt"].Value.Param() != "Again" {
		t.Fatal(s)
	}
	f.names(map[string]int{"Again": 1})
	s = screenNext(f, s, map[string]Answer{"Txt": first["Txt"], "Check": {Value: value.Bool(false)}}, "S2")
	if hidden, ok := s.Values["Hidden"]; !ok || !hidden.IsNull() || s.Answers["S2"]["Second"].Value.Param() != "draft" {
		t.Fatal(s)
	}
	f.names(map[string]int{"Again": 2})
}

func TestScreenInLoopPrevious(t *testing.T) {
	f := screenProbe(t)
	g := f.g
	oldSteps := maxSteps
	maxSteps = 1 // Each visit requires one execution of the loop element.
	t.Cleanup(func() { maxSteps = oldSteps })
	g.Start = "item"
	g.Resources["items"] = &flow.Resource{Name: "items", Type: value.Type{Collection: true}, Input: true}
	g.Resources["item"] = &flow.Resource{Name: "item"}
	g.Nodes["item"] = &flow.Node{Name: "item", Kind: "loops", Loop: &flow.Loop{CollectionReference: "items", NextValue: "S2"}}
	g.Nodes["S2"].Next = "item"
	s := screenStart(f, input{"items": []byte(`["a","b","c"]`)})
	item := func(want string) {
		t.Helper()
		if s.Screen != "S2" || s.Values["item"].Param() != want {
			t.Fatalf("current item = %v on %s; want %s", s.Values["item"], s.Screen, want)
		}
	}
	item("a")
	s = screenNext(f, s, nil, "S2")
	item("b")
	s = screenNext(f, s, nil, "S2")
	item("c")
	s, ok := PreviousScreen(g, screenJSON(t, s), nil)
	if !ok {
		t.Fatal("missing previous iteration")
	}
	item("b")
	s = screenNext(f, s, nil, "S2")
	item("c")
	screenNext(f, s, nil, "")
}

func TestScreenStepFailure(t *testing.T) {
	f := screenProbe(t)
	// Use the production outcomes sink on a tenant transaction. Roll back its fixture.
	ctx := t.Context()
	pool, err := pgxpool.New(ctx, os.Getenv("TEST_DATABASE_URL"))
	check(t, err)
	defer pool.Close()
	p := policy.Principal{Tenant: f.p.Tenant + "-outcomes", User: "005000000000072AAA", Perms: policytest.Admin()}
	ex, err := policy.ForAPI(p, "65.0")
	check(t, err)
	o := &records.Outcomes{}
	rollback := errors.New("roll back fixture")
	err = records.WithTenantTx(records.WithOutcomes(ctx, o), pool, ex, func(db pgx.Tx) error {
		_, err := db.Exec(ctx, "INSERT INTO tenants(id) VALUES($1)", p.Tenant)
		check(t, err)
		_, err = metadata.SeedTenant(ctx, db, p.Tenant)
		check(t, err)
		_, err = db.Exec(ctx, "INSERT INTO public.users(id,tenant_id,username,username_canonical,password_hash,role) VALUES($1,$2,$3,$3,'','restricted')", p.User, p.Tenant, p.Tenant+"@example.invalid")
		check(t, err)
		c, err := metadata.Load(ctx, db, p.Tenant)
		check(t, err)
		f.tx = records.Bind(db, ex, c)
		invalid, err := StartScreen(ctx, f.tx, f.g, Origin{}, input{"missing": []byte("null")}, screenTime)
		check(t, err)
		if invalid.Err == nil || invalid.Err.StatusCode != "INVALID_INPUT" || len(o.Failures()) != 0 {
			t.Fatal(invalid, o.Failures())
		}
		s := screenStart(f, nil)
		f.g.Nodes["Make"].Next = "Bad"
		bad := &flow.Node{Name: "Bad", Kind: "recordCreates", Record: &flow.RecordOp{Op: "create", Object: "Account"}}
		f.g.Nodes["Bad"] = bad
		answers := map[string]Answer{"Txt": {Value: value.Text("first")}}
		r, err := ContinueScreen(ctx, f.tx, f.g, Origin{}, s, answers, screenTime)
		check(t, err)
		if r.Err == nil || r.Err.Element != "Bad" || r.Err.StatusCode != "REQUIRED_FIELD_MISSING" {
			t.Fatal(r)
		}
		if failures := o.Failures(); len(failures) != 1 || failures[0].Source != "screen" || failures[0].Element != "Bad" || failures[0].InterviewGUID != s.GUID {
			t.Fatal(failures)
		}
		f.names(map[string]int{})
		bad.Fault = "S2"
		s = screenNext(f, s, answers, "S2")
		if !strings.Contains(s.Values["$Flow.FaultMessage"].Text(value.Type{}), "REQUIRED_FIELD_MISSING") || len(o.Failures()) != 1 {
			t.Fatal(s, o.Failures())
		}
		f.names(map[string]int{"first": 1})
		return rollback
	})
	if err != rollback {
		t.Fatal(err)
	}
}

func TestScreenStateTooLarge(t *testing.T) {
	f := screenProbe(t)
	s := screenStart(f, nil)
	second := screenNext(f, s, map[string]Answer{"Txt": {Value: value.Text("earlier step")}}, "S2")
	old := maxScreenStateBytes
	t.Cleanup(func() { maxScreenStateBytes = old })
	maxScreenStateBytes = 4096
	large := value.Text(strings.Repeat("x", maxScreenStateBytes))
	f.g.Nodes["Make"].Next = "Grow"
	f.g.Resources["large"] = &flow.Resource{Name: "large"}
	f.g.Nodes["Grow"] = &flow.Node{Name: "Grow", Kind: "assignments", Next: "S2", Assign: []flow.AssignItem{
		{Target: "large", Operator: "Assign", Value: flow.Operand{Literal: &large}},
	}}
	r, err := ContinueScreen(t.Context(), f.tx, f.g, Origin{}, s, map[string]Answer{
		"Txt": {Value: value.Text("rollback")},
	}, screenTime)
	check(t, err)
	if r.Err == nil || r.Err.StatusCode != "LIMIT_EXCEEDED" || r.Err.Message != limitMessage {
		t.Fatal(r)
	}
	f.names(map[string]int{"earlier step": 1})
	previous, ok := PreviousScreen(f.g, second, map[string]Answer{"Second": {Value: large}})
	if !ok {
		t.Fatal("missing previous screen")
	}
	var limit *records.LimitError
	if _, err := json.Marshal(previous); !errors.As(err, &limit) || limit.Error() != limitMessage {
		t.Fatalf("saving oversized Previous state: %v", err)
	}
}

func TestScreenRunHistory(t *testing.T) {
	f := screenProbe(t)
	g := f.g
	// Both screens offer Blue. Its stored value is also used by another choice.
	g.Nodes["S2"].Screen.Fields[1].Choices = []string{"Red", "Blue", "Accts"}
	wantFalse := value.Bool(false)
	g.Nodes["Visited"].DefaultNext = ""
	g.Nodes["Visited"].Rules[0].Conditions = append(g.Nodes["Visited"].Rules[0].Conditions,
		flow.Condition{Left: "Blue", Operator: "WasSelected", Right: flow.Operand{Literal: &wantFalse}})
	s := screenStart(f, nil)
	s = screenNext(f, s, map[string]Answer{"Txt": {Value: value.Text("A")}, "Pick": {Value: value.Text("same"), Chosen: []Chosen{{"Blue", "old label"}}}}, "S2")
	s = screenNext(f, s, map[string]Answer{"Second": {Value: value.Text("same"), Chosen: []Chosen{{"Red", "other label"}, {"Accts.001", "Account label"}}}}, "S3")
	// Back twice and take a branch that bypasses S2. WasVisited remembers S2,
	// while the choice now comes from S1, the most recently shown offering it.
	s, _ = PreviousScreen(g, s, nil)
	s, _ = PreviousScreen(g, s, s.Answers["S2"])
	s = screenJSON(t, s)
	if !s.wasSelected(g, "Accts.001") || s.wasSelected(g, "Accts.other") {
		t.Fatal("lost the selected set member after leaving its screen")
	}
	g.Nodes["S1"].Next = "Visited"
	wantTrue := value.Bool(true)
	g.Nodes["Visited"].Rules[0].Conditions[1].Right = flow.Operand{Literal: &wantTrue}
	screenNext(f, screenJSON(t, s), s.Answers["S1"], "S3")
}

func TestScreenResourceReads(t *testing.T) {
	f := screenProbe(t)
	g := f.g
	g.Resources["Txt.value"] = g.Resources["Txt"]
	checked, problems := formula.Compile(&f.catalog, "", "{!Txt.value}", formula.Options{
		Context: formula.ContextFlow, Type: formula.TText, Params: map[string]formula.Type{"txt.value": formula.TText},
	})
	if len(problems) > 0 {
		t.Fatal(problems)
	}
	g.Resources["EchoFormula"] = &flow.Resource{Name: "EchoFormula", Kind: flow.Formula,
		Formula: &flow.FormulaRef{Checked: checked, Refs: []string{"Txt.value"}}}
	g.Resources["Blue"].Default = &flow.Operand{Ref: "EchoFormula"}
	g.Nodes["S1"].Next = "Read"
	g.Nodes["Read"] = &flow.Node{Name: "Read", Kind: "assignments", Next: "S2"}
	for _, read := range []struct {
		name, ref string
		kind      value.Kind
	}{{"choice", "Blue", value.KString}, {"started", "$Flow.InterviewStartTime", value.KDateTime}, {"now", "$Flow.CurrentDateTime", value.KDateTime}, {"day", "$Flow.CurrentDate", value.KDate}} {
		name, ref := read.name, read.ref
		g.Resources[name] = &flow.Resource{Name: name, Type: value.Type{Kind: read.kind}}
		g.Nodes["Read"].Assign = append(g.Nodes["Read"].Assign, flow.AssignItem{Target: name, Operator: "Assign", Value: flow.Operand{Ref: ref}})
	}
	s := screenStart(f, nil)
	s = screenNext(f, screenJSON(t, s), map[string]Answer{"Txt": {Value: value.Text("typed {!Txt}")}}, "S2")
	if s.Values["choice"].Param() != "typed {!Txt}" || s.Values["started"].Param() != screenTime || s.Values["now"].Param() != screenTime.Add(24*time.Hour) || s.Values["day"].Param() != "2026-12-20" {
		t.Fatal(s)
	}
}

func TestScreenStepBudgets(t *testing.T) {
	f := screenProbe(t)
	next := "S1"
	for j := range 51 {
		name := "Find" + strconv.Itoa(j)
		f.g.Nodes[name] = &flow.Node{Name: name, Kind: "recordLookups", Next: next,
			Record: &flow.RecordOp{Op: "lookup", Object: "Account", First: true}}
		next = name
	}
	f.g.Start = next
	f.g.Nodes["S1"].Next = next
	ctx := records.BeginCompositeUnit(t.Context())
	first, err := StartScreen(ctx, f.tx, f.g, Origin{}, nil, screenTime)
	check(t, err)
	if first.Err != nil || first.State.Screen != "S1" {
		t.Fatal(first)
	}
	second, err := ContinueScreen(ctx, f.tx, f.g, Origin{}, first.State, nil, screenTime)
	check(t, err)
	if second.Err != nil || second.State.Screen != "S1" {
		t.Fatalf("second step with 51 queries: screen %q, error %+v", second.State.Screen, second.Err)
	}
}
