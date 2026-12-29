// Package run executes checked autolaunched flow interviews.
package run

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"salescompel/internal/callout"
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
type Error struct{ StatusCode, Message, Element, ElementKind string }

var maxSteps int64 = 1_000_000
var maxInterviewBytes = 215 << 20

// MaxRequests is how many inputs one call may carry.
const MaxRequests = 2000

// TooManyRequests refuses each input of a call with more than MaxRequests.
// It is the caller's mistake, so it isn't logged as a failed flow.
var TooManyRequests = Error{StatusCode: "UNKNOWN_EXCEPTION", Message: "Cannot specify more than 2000 requests"}

const limitMessage = "<b>Limit Exceeded</b><br>You or your organization has exceeded the maximum limit for this feature."

type runner struct {
	origin          Origin
	ctx             context.Context
	q               formula.Querier
	g               *flow.Graph
	now             time.Time
	members         []*interview
	auto            *records.Automation
	mode            records.SaveMode
	triggerKey      string
	scheduled       []map[string]any
	scheduledLimits bool
	*budget
	// callouts is the interview's callout budget, which its subflows share.
	callouts *callout.Budget
	depth    int
	path     string
	live     []*interview
	limited  bool
	err      error
}
type group struct {
	node    *flow.Node
	members []*interview
}

func Run(ctx context.Context, tx *records.Tx, g *flow.Graph, o Origin, inputs []map[string]json.RawMessage, now time.Time) ([]Result, error) {
	var q formula.Querier
	if tx != nil {
		q = tx.FormulaQuerier()
	}
	// Reading related records needs the record transaction too.
	if len(g.Related) > 0 && tx != nil {
		return runBatch(ctx, tx, g, o, inputs, nil, now)
	}
	// Pure logic has no writes that need rollback.
	for _, n := range g.Nodes {
		if n.Boundary() && tx != nil {
			return runBatch(ctx, tx, g, o, inputs, nil, now)
		}
	}
	return execute(ctx, tx, q, g, o, inputs, now)
}
func execute(ctx context.Context, tx *records.Tx, q formula.Querier, g *flow.Graph, o Origin, inputs []map[string]json.RawMessage, now time.Time) ([]Result, error) {
	r := runner{origin: o, ctx: ctx, q: q, g: g, now: now, callouts: callout.NewBudget()}
	out := make([]Result, len(inputs))
	guids := make([]string, len(inputs))
	r.attempt(inputs, guids, nil, out)
	if r.err == nil {
		o.report(tx, out, guids, now)
	}
	return out, r.err
}
func (r *runner) attempt(inputs []map[string]json.RawMessage, guids []string, failed map[int]error, out []Result) {
	for j := range inputs {
		if _, skip := failed[j]; skip {
			continue
		}
		r.members = append(r.members, &interview{index: j, guid: guids[j]})
	}
	var object string
	if r.scheduled != nil {
		switch { // a scheduled flow without an object has no records
		case r.g.Schedule != nil:
			object = r.g.Schedule.Object
		case r.g.Trigger != nil:
			object = r.g.Trigger.Object
		}
		if r.err = r.calculateScheduled(object); r.err != nil {
			return
		}
	}
	for _, i := range r.members {
		if len(inputs) > MaxRequests {
			i.fail(TooManyRequests.StatusCode, TooManyRequests.Message)
			continue
		}
		r.start(i, inputs[i.index])
		if r.scheduled != nil && r.scheduled[i.index] != nil {
			r.store(i, "$Record", value.Rec(object, r.scheduled[i.index]))
		}
		guids[i.index] = i.guid
		if r.limited {
			break
		}
	}
	r.drive()
	for _, i := range r.members {
		out[i.index] = i.result
	}
}

func (r *runner) drive() {
	r.defaults()
	r.runElements()
}

func (r *runner) runElements() {
	for {
		groups, ok := r.step()
		if !ok {
			break
		}
		if r.auto == nil {
			r.err = errors.New("record execution requires a bound transaction")
			break
		}
		for _, g := range groups {
			r.element(g, nil)
			if r.err != nil || r.limited {
				break
			}
		}
	}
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
			i.fail("UNKNOWN_EXCEPTION", terminatedMessage)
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
	// Live members keep index order; finished interviews leave the scan for good.
	if r.live == nil {
		r.live = slices.Clone(r.members)
	}
	for !r.limited && r.err == nil {
		if err := r.ctx.Err(); err != nil {
			r.err = err
			break
		}
		var logic, records []group
		var finished []*interview
		li, ri := map[string]int{}, map[string]int{}
		live := r.live[:0]
		for _, i := range r.live {
			if i.done() {
				continue
			}
			if i.next == "" {
				finished = append(finished, i)
				continue
			}
			n := r.g.Nodes[i.next]
			i.element, i.elementKind = r.path+n.Name, n.Kind
			if n.Screen != nil {
				continue
			}
			live = append(live, i)
			if n.Boundary() {
				add(&records, ri, n, i)
				continue
			}
			add(&logic, li, n, i)
		}
		r.live = live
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
	r.ensureBudget()
	r.steps += steps
	if r.steps > maxSteps {
		r.limit(i)
		return false
	}
	return true
}
