package flow

import "salescompel/internal/flow/value"

// ScreenInput is a read-only resource whose value is supplied by the interview.
const ScreenInput ResourceKind = "screenInput"

type FieldKind string

type ScreenOp struct {
	Label, PausedText   string
	PausedParts         []Part
	Back, Finish, Pause bool
	Fields              []ScreenField
	Last                bool
}

type ScreenField struct {
	Name                string
	Kind                FieldKind
	Type                value.Type
	Label, Help, Text   []Part
	Required            bool
	Default             *Operand
	Choices             []string
	Rule                *FormulaRef
	RuleMessage         []Part
	VisibleLogic        string
	Visible             []Condition
	Object, LookupField string
}

type Choice struct {
	Name  string
	Label []Part
	Type  value.Type
	Value *Operand
}

type ChoiceSet struct {
	Name, Object, DisplayField, ValueField, SortField, SortOrder, FilterLogic string
	Filters                                                                   []Filter
	Limit                                                                     int
	PicklistObject, PicklistField                                             string
	Type                                                                      value.Type
}

// Walk backwards from every screen. A screen is last unless one of its
// outgoing paths reaches a screen (including itself).
func (g *Graph) markLastScreens() {
	parents := map[string][]*Node{}
	var pending []*Node
	for _, n := range g.Nodes {
		if n.Screen != nil {
			n.Screen.Last = true
			pending = append(pending, n)
		}
	}
	if len(pending) == 0 {
		return
	}
	for _, n := range g.Nodes {
		edge := func(target string) {
			if target != "" {
				parents[target] = append(parents[target], n)
			}
		}
		edge(n.Next)
		edge(n.Fault)
		edge(n.DefaultNext)
		for _, r := range n.Rules {
			edge(r.Next)
		}
		if n.Loop != nil {
			edge(n.Loop.NextValue)
			edge(n.Loop.NoMoreValues)
		}
	}
	seen := map[string]bool{}
	for len(pending) > 0 {
		n := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		if seen[n.Name] {
			continue
		}
		seen[n.Name] = true
		for _, p := range parents[n.Name] {
			if p.Screen != nil {
				p.Screen.Last = false
			}
			pending = append(pending, p)
		}
	}
}
