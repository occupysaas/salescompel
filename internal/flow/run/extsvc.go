package run

import (
	"errors"
	"maps"
	"slices"
	"strings"

	"salescompel/internal/callout"
	"salescompel/internal/extsvc"
	"salescompel/internal/flow"
	"salescompel/internal/flow/value"
	"salescompel/internal/records"
)

// The fault codes of an External Service callout that the records layer
// decides (D105-04); extsvc holds those of the request and the response.
const (
	codeCalloutNotAvailable   = "CALLOUT_NOT_AVAILABLE_HERE"
	codeCalloutUncommitted    = "CALLOUT_UNCOMMITTED_WORK"
	codeCalloutCatalogChanged = "CALLOUT_CATALOG_CHANGED"
)

// calloutBudget returns the interview's callout budget, made on first use.
// Subflows share it (spec "Budget and limits").
func (r *runner) calloutBudget() *callout.Budget {
	if r.callouts == nil {
		r.callouts = callout.NewBudget()
	}
	return r.callouts
}

// service runs an External Service action (spec "Running an action"): for
// each interview of the group in turn, never two at once, it builds the
// request from the model, calls out through the automation, which ends the
// segment first, and maps the response into the action's outputs. Faults
// follow D105-04; no fault message holds a value, a header or a body.
func (r *runner) service(g group) {
	sc := g.node.Action.Service
	inputs := make([]map[string]any, len(g.members))
	for j := range inputs {
		inputs[j] = map[string]any{}
	}
	eval := r.evaluate(g.members)
	for _, p := range sc.Inputs {
		name, typ := p.Name, (*value.Type)(nil)
		if sc.Op != nil {
			for k := range sc.Op.Inputs {
				if strings.EqualFold(sc.Op.Inputs[k].FlowName, p.Name) {
					name = sc.Op.Inputs[k].FlowName
					if t, ok := flow.ServiceType(sc.Op.Inputs[k].Type); ok {
						typ = &t
					}
					break
				}
			}
		}
		for j, v := range eval.operand(p.Value) {
			if r.err != nil || r.limited {
				return
			}
			if v.IsNull() {
				continue // not sent
			}
			if typ != nil {
				// To the declared type, as an assignment converts it. The
				// compiler checked that the type accepts the value's.
				var err error
				if v, err = value.Assign("Assign", value.Null(*typ), v); err != nil {
					r.err = err
					return
				}
			}
			inputs[j][name] = v.Wire(v.Type())
		}
	}
	for j, i := range g.members {
		if i.done() {
			continue
		}
		if !r.serviceCall(g, sc, i, inputs[j]) || r.err != nil || r.limited {
			return
		}
	}
}

// serviceCall runs the callout of one interview. false ends the group: the
// run failed (r.err), hit a limit, or the catalog changed.
func (r *runner) serviceCall(g group, sc *flow.ServiceCall, i *interview, in map[string]any) bool {
	req, err := extsvc.BuildRequest(sc.Model, sc.Op, in)
	if err != nil {
		return r.serviceFault(g.node, i, err)
	}
	// A spent budget faults here, with the error the runtime would give:
	// nothing is sent and the segment does not end. A zero timeout would
	// otherwise become the runtime's default (D105-17).
	limits := callout.DefaultLimits()
	budget := r.calloutBudget()
	left := budget.Left(limits)
	if budget.Count() >= limits.MaxCallouts || left < limits.MinTimeout {
		spent := &callout.Error{Credential: sc.NamedCredential, Method: req.Method, Kind: callout.KindLimit}
		r.fault(g.node, i, extsvc.CodeFailed, spent.Error())
		return true
	}
	tenant, user := r.auto.CalloutPrincipal()
	resp, err := r.auto.Callout(r.ctx, callout.Call{
		Tenant: tenant, User: user, Credential: sc.NamedCredential,
		Method: req.Method, Path: req.Path, Header: req.Header, Body: req.Body,
		Budget: budget, Timeout: min(limits.MaxTimeout, left), Verbatim: true,
	})
	// The response holds an in-flight slot until it is released, on every
	// path below (D105-12). Release is safe on nil.
	defer resp.Release()
	if err != nil {
		return r.calloutFault(g, i, err)
	}
	out, err := extsvc.MapResponse(sc.Model, sc.Op, resp.Status, resp.Header, resp.Body)
	if err != nil {
		return r.serviceFault(g.node, i, err)
	}
	return r.serviceOutputs(g, sc, i, out)
}

// calloutFault maps an error of Automation.Callout to its fault. A changed
// catalog fails every interview of the runner that is still running, without
// a fault connector, and stops the group: the graph they run on may no
// longer hold, so nothing more of it runs and nothing more is sent. Any
// other error, such as a database error, ends the run as a record error does.
func (r *runner) calloutFault(g group, i *interview, err error) bool {
	switch {
	case errors.Is(err, records.ErrCatalogChanged):
		i.fail(codeCalloutCatalogChanged, records.ErrCatalogChanged.Error())
		for _, m := range r.members {
			if !m.done() {
				m.fail(codeCalloutCatalogChanged, records.ErrCatalogChanged.Error())
			}
		}
		return false
	case errors.Is(err, records.ErrCalloutNotAvailableHere):
		r.fault(g.node, i, codeCalloutNotAvailable, records.ErrCalloutNotAvailableHere.Error())
	case errors.Is(err, records.ErrCalloutUncommittedWork):
		r.fault(g.node, i, codeCalloutUncommitted, records.ErrCalloutUncommittedWork.Error())
	case errors.Is(err, records.ErrCalloutsOff):
		r.fault(g.node, i, extsvc.CodeFailed, records.ErrCalloutsOff.Error())
	default:
		// Only the runtime's own error, unwrapped, is a fault of the flow: one
		// joined with a failure to begin the next segment ends the run.
		if ce, ok := err.(*callout.Error); ok {
			r.fault(g.node, i, extsvc.CodeFailed, ce.Error())
			return true
		}
		r.recordError(group{g.node, []*interview{i}}, err)
		return false
	}
	return true
}

// serviceFault faults the interview with an error of BuildRequest or
// MapResponse, which never holds a value.
func (r *runner) serviceFault(n *flow.Node, i *interview, err error) bool {
	var param *extsvc.ParamError
	var call *extsvc.CallError
	switch {
	case errors.As(err, &param):
		r.fault(n, i, param.Code(), param.Error())
	case errors.As(err, &call):
		r.fault(n, i, call.Code, call.Message)
	default:
		r.err = err
		return false
	}
	return true
}

// serviceOutputs reads each output of the response into its flow type, then
// assigns it to the action's output parameters and stores it under every
// spelling of it that the flow reads automatically (Graph.Deferred). An
// output the response did not select is left as it was. A body that doesn't
// fit its type faults before any output is set.
func (r *runner) serviceOutputs(g group, sc *flow.ServiceCall, i *interview, out map[string]any) bool {
	prefix := g.node.Name + "."
	type result struct {
		v       value.Value
		targets []string
		stored  []string
	}
	var results []result
	for _, k := range slices.Sorted(maps.Keys(out)) {
		var res result
		for _, o := range sc.Outputs {
			if strings.EqualFold(o.Name, k) {
				res.targets = append(res.targets, o.Target)
			}
		}
		for d := range r.g.Deferred {
			if rest, ok := strings.CutPrefix(d, prefix); ok && strings.EqualFold(rest, k) {
				res.stored = append(res.stored, d)
			}
		}
		if len(res.targets) == 0 && len(res.stored) == 0 {
			continue
		}
		o := serviceOutput(sc.Op, k)
		if o == nil {
			continue
		}
		typ, ok := flow.ServiceType(o.Type)
		if !ok {
			continue
		}
		r.ensureBudget()
		v, err := value.FromWireWithin(typ, r.g.ApexClasses(), out[k], maxInterviewBytes-max(r.bytes, i.size))
		if errors.Is(err, value.ErrWireLimit) {
			r.limit(i)
			return false
		}
		if err != nil {
			var wire *value.WireError
			if errors.As(err, &wire) {
				r.fault(g.node, i, extsvc.CodeInvalidResponse, "The response of the operation "+sc.Op.Name+" doesn't fit its type: "+wire.Error()+".")
				return true
			}
			r.err = err
			return false
		}
		res.v = v
		results = append(results, res)
	}
	for _, res := range results {
		for _, target := range res.targets {
			r.assignOutput(i, target, res.v)
			if r.limited {
				return false
			}
			if i.done() {
				return true
			}
		}
		slices.Sort(res.stored)
		for _, name := range res.stored {
			r.store(i, name, res.v)
			if r.limited {
				return false
			}
		}
	}
	i.next = g.node.Next
	return true
}

// serviceOutput finds an output of op by name, ignoring case; nil without op.
func serviceOutput(op *extsvc.Operation, name string) *extsvc.Output {
	if op == nil {
		return nil
	}
	for k := range op.Outputs {
		if strings.EqualFold(op.Outputs[k].Name, name) {
			return &op.Outputs[k]
		}
	}
	return nil
}
