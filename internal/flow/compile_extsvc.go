package flow

import (
	"strings"

	"salescompel/internal/extsvc"
	"salescompel/internal/flow/value"
	"salescompel/internal/formula"
	"salescompel/internal/metadata"
)

// serviceAction is the actionType of an External Service action; its
// actionName is <Registration>.<operation> (D105-06, assumed).
const serviceAction = "externalService"

// ServiceCall is a compiled External Service action. Registration and
// Operation are spelled as the model spells them, ID and Revision name the
// registration compiled against; a compile without a catalog keeps the
// names as written, with no ID and revision 0. Inputs are by the model's
// flow name, Outputs by the output's name (responseCode, a status, a range
// such as 2XX, or default). NamedCredential, Model and Op are the
// registration's credential, model and operation compiled against; a
// compile without a catalog leaves them empty. Model and Op are shared with
// the snapshot's model cache: read-only.
type ServiceCall struct {
	Registration, Operation string
	ID                      string
	Revision                int64
	NamedCredential         string
	Model                   *extsvc.Model
	Op                      *extsvc.Operation
	Inputs                  []CallParam
	Outputs                 []CallOutput
}

// serviceIndex holds, by element name, the operation of each External
// Service action that stores its outputs automatically; nil when the
// compile has no catalog.
type serviceIndex map[string]*extsvc.Operation

// serviceOperation finds the registration and the active operation action
// names: the registration as its table matches names, the operation
// ignoring case. problem says why the action can't be used.
func (c *compiler) serviceOperation(action string) (svc metadata.ExternalService, op *extsvc.Operation, problem string) {
	reg, name, ok := strings.Cut(action, ".")
	found := false
	if ok && c.snap != nil {
		svc, found = c.snap.ExternalService(reg)
	}
	if !found || svc.Model == nil {
		return svc, nil, "The External Service action " + action + " names no registration"
	}
	for i := range svc.Model.Operations {
		if o := &svc.Model.Operations[i]; strings.EqualFold(o.Name, name) {
			if !o.Active {
				return svc, nil, "The External Service action " + action + " names an inactive operation"
			}
			return svc, o, ""
		}
	}
	return svc, nil, "The External Service action " + action + " names no operation of " + svc.Name
}

// declareService reports an External Service action outside a process, and
// indexes the outputs it stores automatically, so declareCallOutputs
// declares its element name as it does a subflow's, with typed outputs.
func (c *compiler) declareService(e *xmlOption) bool {
	if e.XMLName.Local != "actionCalls" || e.field("actionType") != serviceAction || c.g.IsProcess() {
		return false
	}
	if _, op, problem := c.serviceOperation(e.field("actionName")); (problem == "" || c.snap == nil) && e.field("storeOutputAutomatically") == "true" {
		if c.services == nil {
			c.services = serviceIndex{}
		}
		c.services[e.field("name")] = op
	}
	return true
}

// serviceCall compiles an External Service action. A process can't call
// out, and a before-save flow never reaches here (beforeElement). Without
// a catalog the names are kept and nothing is typed.
func (c *compiler) serviceCall(e *xmlOption, n *Node) {
	a := n.Action
	prefix := n.Name + " (Action) - "
	if c.g.IsProcess() {
		c.reason(e, CodeUnsupportedOption, prefix+"External Service actions aren't supported in processes")
		return
	}
	reg, name, ok := strings.Cut(a.Name, ".")
	if !ok || reg == "" || name == "" {
		c.reason(e.at("actionName"), CodeUnsupportedOption, prefix+"The External Service action "+a.Name+" isn't <Registration>.<operation>")
		return
	}
	sc := &ServiceCall{Registration: reg, Operation: name}
	svc, op, problem := c.serviceOperation(a.Name)
	if c.snap != nil {
		if problem != "" {
			c.reason(e.at("actionName"), CodeUnsupportedOption, prefix+problem)
			return
		}
		sc.Registration, sc.Operation, sc.ID, sc.Revision = svc.Name, op.Name, svc.ID, svc.Revision
		sc.NamedCredential, sc.Model, sc.Op = svc.NamedCredential, svc.Model, op
		c.useService(svc)
		c.serviceClasses(op)
	}
	a.Service = sc
	c.g.Callouts = true
	given := map[string]bool{}
	for _, ch := range e.Children {
		switch ch.XMLName.Local {
		case "inputParameters":
			if p, ok := c.serviceInput(ch, prefix+a.Name, op, given); ok {
				sc.Inputs = append(sc.Inputs, p)
			}
		case "outputParameters":
			if out, ok := c.serviceOutput(ch, prefix+a.Name, op); ok {
				sc.Outputs = append(sc.Outputs, out)
			}
		}
	}
	if op == nil {
		return
	}
	for _, p := range op.Inputs {
		if p.Required && !given[strings.ToLower(p.FlowName)] {
			c.reason(e, CodeUnsupportedOption, prefix+a.Name+" requires the input "+p.FlowName)
		}
	}
}

// serviceInput checks one input: a name the operation lists, ignoring
// case, given once, with a value its type accepts. what names the action.
func (c *compiler) serviceInput(ch *xmlOption, what string, op *extsvc.Operation, given map[string]bool) (CallParam, bool) {
	name := ch.field("name")
	if name == "" {
		c.invalid(ch, "input name")
		return CallParam{}, false
	}
	operand, t := c.requiredOperand(ch, "value")
	if op == nil {
		return CallParam{name, operand}, true
	}
	var p *extsvc.Param
	for i := range op.Inputs {
		if strings.EqualFold(op.Inputs[i].FlowName, name) {
			p = &op.Inputs[i]
			break
		}
	}
	if p == nil {
		c.reason(ch, CodeUnsupportedOption, what+" has no input "+name)
		return CallParam{}, false
	}
	key := strings.ToLower(p.FlowName)
	if given[key] {
		c.reason(ch, CodeUnsupportedOption, what+" sets the input "+p.FlowName+" twice")
		return CallParam{}, false
	}
	given[key] = true
	want, ok := ServiceType(p.Type)
	if !ok {
		c.reason(ch, CodeUnsupportedOption, what+": flows can't hold the type of the input "+p.FlowName)
		return CallParam{}, false
	}
	if t != nil && !want.CanAssign("Assign", *t) {
		c.reason(ch, CodeUnsupportedOption, what+": the value doesn't match the type of the input "+p.FlowName)
		return CallParam{}, false
	}
	return CallParam{p.FlowName, operand}, true
}

// serviceOutput checks one output binding: an output the operation
// declares, ignoring case, whose type the target accepts.
func (c *compiler) serviceOutput(ch *xmlOption, what string, op *extsvc.Operation) (CallOutput, bool) {
	name := ch.field("name")
	if name == "" {
		c.invalid(ch, "output name")
	}
	target := ch.field("assignToReference")
	dst := c.reference(ch.at("assignToReference"), target, true)
	if name == "" {
		return CallOutput{}, false
	}
	if op == nil {
		return CallOutput{name, target}, true
	}
	out := operationOutput(op, name)
	if out == nil {
		c.reason(ch, CodeUnsupportedOption, what+" has no output "+name)
		return CallOutput{}, false
	}
	typ, ok := ServiceType(out.Type)
	if !ok {
		c.reason(ch, CodeUnsupportedOption, what+": flows can't hold the type of the output "+out.Name)
		return CallOutput{}, false
	}
	if dst != nil && !dst.CanAssign("Assign", typ) {
		c.reason(ch, CodeUnsupportedOption, what+": the output "+out.Name+" doesn't match the type of "+target)
		return CallOutput{}, false
	}
	return CallOutput{out.Name, target}, true
}

// operationOutput finds an output of op by name, ignoring case.
func operationOutput(op *extsvc.Operation, name string) *extsvc.Output {
	for i := range op.Outputs {
		if strings.EqualFold(op.Outputs[i].Name, name) {
			return &op.Outputs[i]
		}
	}
	return nil
}

// ServiceType is the flow type of an External Service input or output; false
// for a nested anonymous array (S5) or a type a flow can't hold.
func ServiceType(d extsvc.DataType) (value.Type, bool) {
	if apexNested(d) {
		return value.Type{}, false
	}
	return apexFieldType(d)
}

// serviceClasses records in the graph the class of every Apex-defined type
// reachable from op's inputs and outputs, so the run can read a response into
// them even where the flow declares no variable of that class.
func (c *compiler) serviceClasses(op *extsvc.Operation) {
	seen := map[string]bool{}
	for _, p := range op.Inputs {
		if t, ok := ServiceType(p.Type); ok {
			c.reachClasses(t, seen)
		}
	}
	for _, o := range op.Outputs {
		if t, ok := ServiceType(o.Type); ok {
			c.reachClasses(t, seen)
		}
	}
}

// reachClasses resolves the class of t, then of each of its fields, once
// each: classes can be recursive.
func (c *compiler) reachClasses(t value.Type, seen map[string]bool) {
	if t.Kind != value.KApex || t.Object == "" {
		return
	}
	key := strings.ToLower(t.Object)
	if seen[key] {
		return
	}
	seen[key] = true
	cl, ok := c.apexClass(t.Object)
	if !ok {
		return
	}
	for _, f := range cl.Fields {
		if !f.Map {
			c.reachClasses(f.Type, seen)
		}
	}
}

// serviceOutputRef types ref, an output an External Service action stores
// automatically under its element name. The output is read, never written,
// and not from a variable's or a constant's default. The run stores each
// output under every spelling of it that Deferred holds. Without a catalog
// (op nil) the output is deferred untyped, as a subflow's is.
func (c *compiler) serviceOutputRef(at *xmlOption, ref string, op *extsvc.Operation, write bool) *value.Type {
	if op == nil {
		if write || listed("variables constants", c.element.XMLName.Local) {
			c.unsupported(at, ref)
		} else {
			c.g.Deferred[ref] = true
		}
		return nil
	}
	_, name, _ := strings.Cut(ref, ".")
	out := operationOutput(op, name)
	if out == nil {
		c.invalid(at, ref)
		return nil
	}
	typ, ok := ServiceType(out.Type)
	if write || !ok || listed("variables constants", c.element.XMLName.Local) {
		c.unsupported(at, ref)
		return nil
	}
	c.g.Deferred[ref] = true
	return &typ
}

// declareServiceRef offers a formula the output of node named output, typed
// from the operation. An undeclared output stays unknown to the formula.
func (c *compiler) declareServiceRef(node, output string, op *extsvc.Operation) {
	out := operationOutput(op, output)
	if out == nil {
		return
	}
	env := c.formulaResources()
	key := strings.ToLower(node + "." + output)
	typ, ok := ServiceType(out.Type)
	if !ok {
		env.types[key] = formula.TUnsupported
		return
	}
	env.types[key], env.names[key] = scalarFormulaType(typ), node+"."+output
}
