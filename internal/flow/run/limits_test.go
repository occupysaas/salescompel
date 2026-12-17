package run

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"salescompel/internal/flow"
	"salescompel/internal/flow/value"
)

func limitCodes(t *testing.T, r *runner) (limit, other int) {
	t.Helper()
	for _, i := range r.members {
		if len(i.result.Errors) != 1 {
			t.Fatalf("interview %d: %+v", i.index, i.result)
		}
		switch i.result.Errors[0].StatusCode {
		case "LIMIT_EXCEEDED":
			limit++
		case "UNKNOWN_EXCEPTION":
			other++
		}
	}
	return limit, other
}

// Many small interviews together exceed the cap that each stays under.
func TestCallWideInterviewBytes(t *testing.T) {
	old := maxInterviewBytes
	maxInterviewBytes = 1000
	defer func() { maxInterviewBytes = old }()
	text := value.Type{Kind: value.KString}
	g := &flow.Graph{Start: "", Resources: map[string]*flow.Resource{"s": {Type: text, Input: true}}}
	in, _ := json.Marshal(strings.Repeat("x", 100))
	inputs := make([]map[string]json.RawMessage, 20)
	for j := range inputs {
		inputs[j] = input{"s": in}
	}
	r := runner{ctx: t.Context(), g: g, now: time.Now()}
	r.attempt(inputs, make([]string, len(inputs)), nil, make([]Result, len(inputs)))
	if !r.limited || r.err != nil {
		t.Fatal(r.limited, r.err)
	}
	for _, i := range r.members {
		if i.size > maxInterviewBytes/4 {
			t.Fatalf("interview %d holds %d bytes", i.index, i.size)
		}
	}
	if limit, other := limitCodes(t, &r); limit != 1 || other != len(inputs)-1 {
		t.Fatal(limit, other)
	}
}

// Interviews growing in lockstep trip the call-wide cap long before any one reaches its own.
func TestLockstepGrowthTripsCallCap(t *testing.T) {
	old := maxInterviewBytes
	maxInterviewBytes = 4096
	defer func() { maxInterviewBytes = old }()
	text := value.Type{Kind: value.KString}
	g := &flow.Graph{Start: "x", Resources: map[string]*flow.Resource{"t": {Type: text, Input: true}}, Nodes: map[string]*flow.Node{
		"x": {Name: "x", Kind: "assignments", Next: "x", Assign: []flow.AssignItem{{Target: "t", Operator: "Add", Value: flow.Operand{Ref: "t"}}}},
	}}
	inputs := make([]map[string]json.RawMessage, 16)
	for j := range inputs {
		inputs[j] = input{"t": []byte(`"ab"`)}
	}
	r := runner{ctx: t.Context(), g: g, now: time.Now()}
	r.attempt(inputs, make([]string, len(inputs)), nil, make([]Result, len(inputs)))
	if !r.limited || r.err != nil || r.steps >= maxSteps {
		t.Fatal(r.limited, r.err, r.steps)
	}
	for _, i := range r.members {
		if i.size > maxInterviewBytes/4 {
			t.Fatalf("interview %d holds %d bytes", i.index, i.size)
		}
	}
	if limit, other := limitCodes(t, &r); limit != 1 || other != len(inputs)-1 {
		t.Fatal(limit, other)
	}
}

// Text concatenation and template output charge one step per started 1000 characters.
func TestTextGrowthChargesSteps(t *testing.T) {
	text := value.Type{Kind: value.KString}
	s := value.Text(strings.Repeat("x", 2500))
	for _, tc := range []struct {
		name   string
		assign flow.AssignItem
	}{
		{"Add", flow.AssignItem{Target: "t", Operator: "Add", Value: flow.Operand{Ref: "s"}}},
		{"Template", flow.AssignItem{Target: "t", Operator: "Assign", Value: flow.Operand{Ref: "tt"}}},
	} {
		g := &flow.Graph{Start: "x", Resources: map[string]*flow.Resource{
			"s": {Type: text}, "t": {Type: text},
			"tt": {Kind: flow.TextTemplate, Type: text, Template: []flow.Part{{Ref: "s"}}},
		}, Nodes: map[string]*flow.Node{"x": {Name: "x", Kind: "assignments", Assign: []flow.AssignItem{tc.assign}}}}
		i := &interview{}
		r := runner{ctx: t.Context(), g: g, members: []*interview{i}}
		r.start(i, nil)
		r.store(i, "s", s)
		r.step()
		if r.err != nil || r.limited || !i.result.OK || r.steps != 1+3 {
			t.Fatalf("%s: steps %d, result %+v, error %v", tc.name, r.steps, i.result, r.err)
		}
	}
}

// Template text being built for every interview at once counts against the call.
func TestTemplateBuffersCountAgainstCall(t *testing.T) {
	old := maxInterviewBytes
	maxInterviewBytes = 1000
	defer func() { maxInterviewBytes = old }()
	text := value.Type{Kind: value.KString}
	g := &flow.Graph{Start: "x", Resources: map[string]*flow.Resource{
		"tt": {Kind: flow.TextTemplate, Type: text, Template: []flow.Part{{Text: strings.Repeat("x", 100)}}},
		"t":  {Type: text},
	}, Nodes: map[string]*flow.Node{"x": {Name: "x", Kind: "decisions", Rules: []flow.Rule{{Conditions: []flow.Condition{{Left: "t", Operator: "EqualTo", Right: flow.Operand{Ref: "tt"}}}}}}}}
	inputs := make([]map[string]json.RawMessage, 20)
	r := runner{ctx: t.Context(), g: g, now: time.Now()}
	r.attempt(inputs, make([]string, len(inputs)), nil, make([]Result, len(inputs)))
	if !r.limited || r.err != nil {
		t.Fatal(r.limited, r.err)
	}
	if limit, other := limitCodes(t, &r); limit != 1 || other != len(inputs)-1 {
		t.Fatal(limit, other)
	}
}

// Finished interviews leave the scheduler's scan; the rest keep index order.
func TestStepDropsFinishedMembers(t *testing.T) {
	g := &flow.Graph{Nodes: map[string]*flow.Node{"a": {Name: "a", Record: &flow.RecordOp{}}, "jump": {Name: "jump", Kind: "assignments", Next: "a"}}}
	members := []*interview{{index: 0, next: "jump"}, {index: 1}, {index: 2, next: "a"}, {index: 3, next: "jump"}}
	r := runner{ctx: t.Context(), g: g, members: members}
	groups, waiting := r.step()
	if !waiting || len(groups) != 1 || len(groups[0].members) != 3 || !members[1].result.OK {
		t.Fatal(groups, members[1].result)
	}
	if len(r.live) != 3 || r.live[0].index != 0 || r.live[1].index != 2 || r.live[2].index != 3 {
		t.Fatal(r.live)
	}
	members[2].next = ""
	if _, waiting := r.step(); !waiting || len(r.live) != 2 || r.live[0].index != 0 || r.live[1].index != 3 {
		t.Fatal(waiting, r.live)
	}
}
