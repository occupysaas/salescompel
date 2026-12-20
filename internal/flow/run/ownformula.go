package run

import (
	"context"
	"maps"
	"strings"
	"time"

	"salescompel/internal/flow"
	"salescompel/internal/flow/value"
	"salescompel/internal/records"
)

// calculate fills in the formula fields of object that graphs read from the
// triggering record, and those in also, in the record's current and prior
// values. One query serves all the graphs and rows.
func calculate(ctx context.Context, a *records.Automation, object string, graphs []*flow.Graph, also []string, now time.Time, rows ...map[string]any) error {
	o, err := a.Object(object)
	if err != nil {
		return err
	}
	formulas := false
	for _, f := range o.Fields {
		formulas = formulas || f.Formula != nil
	}
	if !formulas {
		return nil
	}
	s := formulaScan{runner: &runner{ctx: ctx, auto: a}, object: object, need: map[string]bool{}, seen: map[*flow.Graph]bool{}}
	for _, name := range also {
		s.need[name] = true
	}
	for _, g := range graphs {
		if err := s.graph(g, false); err != nil {
			return err
		}
	}
	var names []string
	for name := range s.need {
		names = append(names, name)
	}
	return a.CalculateFormulas(ctx, object, names, now, rows)
}

// formulaScan finds the formula fields that a graph, or a flow it passes the
// triggering record to, reads from that record.
type formulaScan struct {
	*runner
	object string
	need   map[string]bool
	seen   map[*flow.Graph]bool
}

func isTrigger(ref string) bool { return ref == "$Record" || ref == "$Record__Prior" }

// graph scans g. With copies, any of its records of the object may be a copy
// of the triggering record, as in a launched flow.
func (s *formulaScan) graph(g *flow.Graph, copies bool) error {
	if g == nil || s.seen[g] {
		return nil
	}
	s.seen[g] = true
	copies = copies || copiesTrigger(g)
	held := func(ref string) bool {
		if isTrigger(ref) {
			return true
		}
		res := g.Resources[ref]
		return copies && res != nil && res.Type.Kind == value.KRecord && strings.EqualFold(res.Type.Object, s.object)
	}
	for ref, f := range g.Fields {
		if base, _, _ := strings.Cut(ref, "."); f.Formula != nil && held(base) {
			s.need[f.Name] = true
		}
	}
	for _, n := range g.Nodes {
		if n.Subflow == nil {
			continue
		}
		for _, p := range n.Subflow.Inputs {
			if !held(p.Value.Ref) {
				continue
			}
			child, err := s.childDefinition(n.Subflow.Flow)
			if err != nil {
				return err
			}
			if err := s.graph(child.graph, true); err != nil {
				return err
			}
			break
		}
	}
	return nil
}

// copiesTrigger reports whether g puts the whole triggering record in another
// resource. A flow it is passed to may hand it back.
func copiesTrigger(g *flow.Graph) bool {
	for _, res := range g.Resources {
		if res.Default != nil && isTrigger(res.Default.Ref) {
			return true
		}
	}
	for _, n := range g.Nodes {
		for _, a := range n.Assign {
			if isTrigger(a.Value.Ref) {
				return true
			}
		}
		if n.Subflow == nil || len(n.Subflow.Outputs) == 0 && !n.Subflow.Auto {
			continue
		}
		for _, p := range n.Subflow.Inputs {
			if isTrigger(p.Value.Ref) {
				return true
			}
		}
	}
	return false
}

// calculateScheduled completes the stored records that the interviews start from.
func (r *runner) calculateScheduled(object string) error {
	var rows []map[string]any
	recs := make([]map[string]any, len(r.scheduled))
	for _, i := range r.members {
		if rec := r.scheduled[i.index]; rec != nil {
			recs[i.index] = maps.Clone(rec) // the caller keeps its own
			rows = append(rows, recs[i.index])
		}
	}
	r.scheduled = recs
	if len(rows) == 0 {
		return nil
	}
	return calculate(r.ctx, r.auto, object, []*flow.Graph{r.g}, nil, r.now, rows...)
}
