// Package run executes checked autolaunched flow interviews.
package run

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"salescompel/internal/flow"
	"salescompel/internal/flow/value"
	"salescompel/internal/formula"
	"salescompel/internal/records"
)

type Result struct {
	OK      bool
	Outputs map[string]any
	Errors  []Error
}
type Error struct{ StatusCode, Message string }

var maxSteps int64 = 1_000_000
var maxInterviewBytes = 215 << 20

const limitMessage = "<b>Limit Exceeded</b><br>You or your organization has exceeded the maximum limit for this feature."

type runner struct {
	ctx     context.Context
	q       formula.Querier
	g       *flow.Graph
	now     time.Time
	members []*interview
	steps   int64
	limited bool
	err     error
}
type group struct {
	node    *flow.Node
	members []*interview
}

func Run(ctx context.Context, tx *records.Tx, g *flow.Graph, inputs []map[string]json.RawMessage, now time.Time) ([]Result, error) {
	var q formula.Querier
	if tx != nil {
		q = tx.FormulaQuerier()
	}
	return execute(ctx, q, g, inputs, now)
}
func execute(ctx context.Context, q formula.Querier, g *flow.Graph, inputs []map[string]json.RawMessage, now time.Time) ([]Result, error) {
	r := runner{ctx: ctx, q: q, g: g, now: now}
	for j := range inputs {
		i := &interview{index: j}
		r.members = append(r.members, i)
	}
	for j, i := range r.members {
		if len(inputs) > 2000 {
			i.fail("UNKNOWN_EXCEPTION", "Cannot specify more than 2000 requests")
			continue
		}
		r.start(i, inputs[j])
		if r.limited {
			break
		}
	}
	r.defaults()
	groups, _ := r.step()
	if r.err != nil {
		return nil, r.err
	}
	// Task 8 dispatches these parked groups and resumes step after record work.
	for _, group := range groups {
		for _, i := range group.members {
			i.fail("UNKNOWN_EXCEPTION", fmt.Sprintf("Record element %q requires the record executor.", group.node.Name))
		}
	}
	out := make([]Result, len(inputs))
	for j, i := range r.members {
		out[j] = i.result
	}
	return out, nil
}
func (r *runner) limit(cause *interview) {
	if r.limited {
		return
	}
	r.limited = true
	for _, i := range r.members {
		if i == cause {
			i.fail("LIMIT_EXCEEDED", limitMessage)
		} else {
			i.fail("UNKNOWN_EXCEPTION", "This interview has been terminated as another interview in the same bulk execution request failed with the following error: "+limitMessage)
		}
		i.limited = true
	}
}
func add(groups *[]group, idx map[string]int, n *flow.Node, i *interview) {
	j, ok := idx[n.Name]
	if !ok {
		j = len(*groups)
		idx[n.Name] = j
		*groups = append(*groups, group{node: n})
	}
	(*groups)[j].members = append((*groups)[j].members, i)
}

// step parks record members until all logic paths reach a record boundary.
// The bool reports whether any groups await execution.
func (r *runner) step() ([]group, bool) {
	for !r.limited && r.err == nil {
		if err := r.ctx.Err(); err != nil {
			r.err = err
			break
		}
		var logic, records []group
		var finished []*interview
		li, ri := map[string]int{}, map[string]int{}
		for _, i := range r.members {
			if i.result.Outputs != nil {
				continue
			}
			if i.next == "" {
				finished = append(finished, i)
				continue
			}
			n := r.g.Nodes[i.next]
			if n.Record != nil {
				add(&records, ri, n, i)
				continue
			}
			add(&logic, li, n, i)
		}
		r.finish(finished)
		if r.err != nil || r.limited {
			return nil, false
		}
		if len(logic) == 0 {
			for _, g := range records {
				for _, i := range g.members {
					if !r.count(i) {
						return nil, false
					}
				}
			}
			return records, len(records) > 0
		}
		for _, g := range logic {
			for _, i := range g.members {
				if !r.count(i) {
					return nil, false
				}
			}
			r.logic(g)
			if r.err != nil || r.limited {
				break
			}
		}
	}
	return nil, false
}
func (r *runner) count(i *interview) bool {
	return r.charge(i, 1)
}

func (r *runner) walk(i *interview, items value.ItemsWalked) bool {
	return r.charge(i, (int64(items)+999)/1000)
}

func (r *runner) charge(i *interview, steps int64) bool {
	if r.limited {
		return false
	}
	r.steps += steps
	if r.steps > maxSteps {
		r.limit(i)
		return false
	}
	return true
}
