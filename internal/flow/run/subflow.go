package run

import (
	"fmt"
	"strings"

	"salescompel/internal/flow"
	"salescompel/internal/flow/value"
)

type childDefinition struct {
	graph     *flow.Graph
	invocable bool
	version   int
	inactive  bool
	problem   string
}

func (r *runner) element(g group, original map[string]any) {
	switch {
	case g.node.Record != nil:
		r.record(g, original)
	case g.node.Subflow != nil:
		r.subflow(g)
	case g.node.Action != nil && g.node.Action.Service != nil:
		r.service(g)
	case g.node.Action != nil && g.node.Action.Message != nil:
		r.message(g, original)
	default:
		r.action(g)
	}
}

func (r *runner) childDefinition(name string) (childDefinition, error) {
	list, err := activeFlows(r.ctx, r.auto)
	if err != nil {
		return childDefinition{}, err
	}
	key := strings.ToLower(name)
	if d, ok := list.children[key]; ok {
		return d, nil
	}
	v, active, err := flow.Active(r.ctx, r.auto.FlowTx(), name)
	if err != nil {
		return childDefinition{}, err
	}
	found := active
	if !active {
		v, found, err = flow.Latest(r.ctx, r.auto.FlowTx(), name)
		if err != nil {
			return childDefinition{}, err
		}
	}
	d := childDefinition{invocable: v.ProcessType == "InvocableProcess", version: v.Number, inactive: found && !active}
	switch {
	case !found:
		d.problem = fmt.Sprintf("The flow %s doesn't exist.", name)
	case v.TriggerType != "" || v.RecordTriggerType != "" || (v.ProcessType != "AutoLaunchedFlow" && v.ProcessType != "InvocableProcess"):
		d.problem = fmt.Sprintf("The flow %s can't be called as a subflow.", name)
	default:
		var report flow.Report
		d.graph, report = flow.Compile(list.catalog, v.Content)
		if !report.Supported {
			d.problem = "The flow can't run: " + report.Reasons[0].Message
		}
	}
	list.children[key] = d
	return d, nil
}
func (r *runner) subflow(g group) {
	n := g.node
	op := n.Subflow
	if r.depth >= 25 {
		r.limit(g.members[0])
		return
	}
	d, err := r.childDefinition(op.Flow)
	if err != nil {
		r.err = err
		return
	}
	problem := d.problem
	if d.version == 0 {
		problem = n.Name + " (Subflow) - " + problem
	}
	if d.invocable && !op.Launch {
		problem = fmt.Sprintf("The flow %s can't be called as a subflow.", op.Flow)
	}
	if d.inactive && (op.Launch || !r.auto.RunningUserModifyAllData()) {
		problem = fmt.Sprintf("The flow %s has no active version.", op.Flow)
	}
	if problem != "" {
		for _, i := range g.members {
			i.fail("UNKNOWN_EXCEPTION", problem)
		}
		return
	}
	// A subflow is part of the interview: it shares its callout budget.
	child := runner{origin: r.origin, ctx: r.ctx, q: r.q, g: d.graph, auto: r.auto, now: r.now, budget: r.budget, callouts: r.calloutBudget(), depth: r.depth + 1, path: r.path + n.Name + " > "}
	child.scheduledLimits = r.scheduledLimits
	child.mode = runMode(d.graph, r.mode)
	if r.triggerKey != "" {
		child.triggerKey = fmt.Sprintf("%s#%s/%s#%d", r.triggerKey, n.Name, op.Flow, d.version)
	}
	for j := range g.members {
		i := &interview{index: g.members[j].index, element: g.members[j].element, elementKind: g.members[j].elementKind}
		child.members = append(child.members, i)
		child.start(i, nil)
	}
	r.bindInputs(&child, g)
	if r.err == nil && !r.limited && !child.limited {
		child.drive()
	}
	// The child frame has ended. Only outputs retained by the parent count from here.
	for _, i := range child.members {
		r.bytes -= i.size
	}
	if r.err != nil || r.limited {
		return
	}
	if child.err != nil {
		r.err = child.err
		return
	}
	if child.limited {
		for j, i := range child.members {
			if len(i.result.Errors) > 0 && i.result.Errors[0].StatusCode == "LIMIT_EXCEEDED" {
				r.limit(g.members[j])
				g.members[j].result = i.result
				return
			}
		}
		r.limit(g.members[0])
		return
	}
	for j, i := range child.members {
		parent := g.members[j]
		if !i.result.OK {
			parent.result = i.result
			continue
		}
		for _, name := range child.g.Outputs {
			v := i.values[name]
			if op.Auto {
				r.store(parent, n.Name+"."+name, v)
			}
			if r.limited {
				return
			}
		}
		for _, o := range op.Outputs {
			res := child.g.Resources[o.Name]
			if res == nil || !res.Output {
				continue
			}
			r.assignOutput(parent, o.Target, i.values[o.Name])
			if r.limited {
				return
			}
			if parent.done() {
				break
			}
		}
		if !parent.done() {
			parent.next = n.Next
		}
	}
}

func (r *runner) assignOutput(i *interview, target string, v value.Value) {
	typ := value.FieldType(r.g.Fields[target])
	if res := r.g.Resources[target]; res != nil {
		typ = res.Type
	} else if apex, ok := r.g.ApexRefs[target]; ok {
		typ = apex
	}
	if !typ.CanAssign("Assign", v.Type()) {
		i.fail("UNKNOWN_EXCEPTION", "Incompatible output type for "+target)
		return
	}
	var work value.ItemsWalked
	out, err := work.AssignOwned("Assign", value.Null(typ), v)
	if err != nil {
		i.fail("UNKNOWN_EXCEPTION", err.Error())
		return
	}
	if r.walk(i, work) {
		r.set(i, target, out)
	}
}

func (r *runner) bindInputs(child *runner, g group) {
	n := g.node
	op := n.Subflow
	eval := r.evaluate(g.members)
	for _, p := range op.Inputs {
		res := child.g.Resources[p.Name]
		if res == nil || !res.Input {
			continue
		}
		for j, v := range eval.operand(p.Value) {
			parent, i := g.members[j], child.members[j]
			if r.err != nil || r.limited {
				return
			}
			if parent.done() {
				i.result = parent.result
				continue
			}
			if i.done() {
				continue
			}
			typ := res.Type
			if r.missingOutput(parent, p.Value.Ref) {
				v = value.Null(typ)
			}
			if !typ.CanAssign("Assign", v.Type()) {
				parent.fail("INVALID_INPUT", fmt.Sprintf("%s (Subflow) - The type for the input parameter %q doesn't match the type for the assigned value.", n.Name, p.Name))
				i.result = parent.result
				continue
			}
			if v.IsNull() && !typ.Collection && (typ.Kind == value.KString || typ.Kind == value.KPicklist || typ.Kind == value.KMultipicklist) {
				v = value.Text("")
			}
			var work value.ItemsWalked
			v, err := work.AssignOwned("Assign", value.Null(typ), v)
			if err != nil {
				parent.fail("INVALID_INPUT", err.Error())
				i.result = parent.result
				continue
			}
			if child.walk(i, work) {
				child.store(i, p.Name, v)
			}
			if child.limited {
				break
			}
		}
		if child.limited {
			break
		}
	}
}
