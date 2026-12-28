package extsvc

import (
	"fmt"
	"sort"
	"strings"
)

// The codes of a Refusal, one per update rule a new document breaks:
//   - operation-removed: an active operation is gone; a rename counts as a
//     delete (S13).
//   - operation-deactivated: an active operation is still in the document
//     but no longer active (the spec reads S13's "deleting or omitting
//     active operations" as covering this).
//   - parameter-removed: a required input of an active operation is gone
//     (S13).
//   - property-removed: a required property of an active object is gone
//     (S13).
//   - object-removed: an object an input or output of an active operation
//     names is gone (S13).
//   - output-removed: an output of an active operation is gone (assumed: S13
//     is silent on responses; an output is treated as a required item).
//   - type-changed: an input or property required in the old or the new
//     model, or an output, of an active operation or object has another type
//     (S13; "or the new" assumed).
const (
	RefuseOperationRemoved     = "operation-removed"
	RefuseOperationDeactivated = "operation-deactivated"
	RefuseParameterRemoved     = "parameter-removed"
	RefusePropertyRemoved      = "property-removed"
	RefuseObjectRemoved        = "object-removed"
	RefuseOutputRemoved        = "output-removed"
	RefuseTypeChanged          = "type-changed"
)

// Refusal is one update rule a new document breaks. Operation names the
// operation, Object the Apex-defined type and Property the input, output or
// property (its flow name); each is "" when the rule has none.
type Refusal struct {
	Code      string
	Operation string
	Object    string
	Property  string
}

// Error names the code and the names of the refusal, each quoted, and
// nothing else of the document.
func (r Refusal) Error() string {
	var b strings.Builder
	b.WriteString("extsvc: update refused (" + r.Code + ")")
	sep := ": "
	for _, part := range [...][2]string{
		{"operation", r.Operation}, {"object", r.Object}, {"property", r.Property},
	} {
		if part[1] == "" {
			continue
		}
		fmt.Fprintf(&b, "%s%s %q", sep, part[0], part[1])
		sep = ", "
	}
	return b.String()
}

// String is Error.
func (r Refusal) String() string { return r.Error() }

// CheckUpdate returns the refusals of replacing the model old with updated,
// the model of a re-registered document (S13), sorted by operation, object,
// property and code. Names compare ignoring case, so a change of case alone
// is no change; a rename is a delete of the old name. Only what is active in
// old is protected: its active operations, and its active objects (those an
// active operation uses, or an active object's field, the map field
// included, uses: D105-10).
//
// Refused: deleting or deactivating an active operation; deleting a
// required input of an active operation; deleting a required property of an
// active object; deleting an object an input or output of an active
// operation names (a nested object is judged by its parent's field);
// changing the type of an input or property that is required in old or new,
// or of an output, of an active operation or object. Deleting an output of
// an active operation is refused too (assumed: S13 is silent on responses,
// and an output is treated as a required item). An input is matched by its
// place and its wire name, so a move to another place is a delete
// (assumed).
//
// Allowed: everything S13 lists as supported, which takes in adding a
// required input or property (S13 lists adding parameters and properties
// without a condition), changing the type of an optional item, deleting an
// optional item, and every change to an inactive operation or an object no
// active operation uses; descriptions and examples, which the model doesn't
// hold; and the Named Credential, which the model doesn't hold (assumed:
// S13 is silent).
//
// A nil old has nothing to protect; a nil updated counts as an empty model.
func CheckUpdate(old, updated *Model) []Refusal {
	if old == nil {
		return nil
	}
	if updated == nil {
		updated = &Model{}
	}
	c := &updateCheck{old: old, newTypes: make(map[string]*Type, len(updated.Types))}
	for name, ty := range updated.Types {
		c.newTypes[strings.ToLower(name)] = ty
	}
	newOps := make(map[string]*Operation, len(updated.Operations))
	for i := range updated.Operations {
		newOps[strings.ToLower(updated.Operations[i].Name)] = &updated.Operations[i]
	}
	for i := range old.Operations {
		o := &old.Operations[i]
		if !o.Active {
			continue
		}
		switch n := newOps[strings.ToLower(o.Name)]; {
		case n == nil:
			c.refuse(Refusal{Code: RefuseOperationRemoved, Operation: o.Name})
		case !n.Active:
			c.refuse(Refusal{Code: RefuseOperationDeactivated, Operation: o.Name})
		default:
			c.operation(o, n)
		}
		c.references(o)
	}
	for _, name := range c.activeObjects() {
		c.object(name)
	}
	return sortRefusals(c.out)
}

// updateCheck collects the refusals of one CheckUpdate.
type updateCheck struct {
	old      *Model
	newTypes map[string]*Type // by lower-case name
	out      []Refusal
}

// refuse adds a refusal.
func (c *updateCheck) refuse(r Refusal) { c.out = append(c.out, r) }

// operation checks the inputs and outputs of the active operation o against
// n, the same operation in the new model.
func (c *updateCheck) operation(o, n *Operation) {
	inputs := make(map[string]*Param, len(n.Inputs))
	for i := range n.Inputs {
		inputs[paramKey(n.Inputs[i])] = &n.Inputs[i]
	}
	for _, p := range o.Inputs {
		np := inputs[paramKey(p)]
		switch {
		case np == nil:
			if p.Required {
				c.refuse(Refusal{Code: RefuseParameterRemoved, Operation: o.Name, Property: p.FlowName})
			}
		case (p.Required || np.Required) && !equalType(p.Type, np.Type):
			c.refuse(Refusal{Code: RefuseTypeChanged, Operation: o.Name, Property: p.FlowName})
		}
	}
	outputs := make(map[string]*Output, len(n.Outputs))
	for i := range n.Outputs {
		outputs[strings.ToLower(n.Outputs[i].Name)] = &n.Outputs[i]
	}
	for _, out := range o.Outputs {
		switch nout := outputs[strings.ToLower(out.Name)]; {
		case nout == nil:
			c.refuse(Refusal{Code: RefuseOutputRemoved, Operation: o.Name, Property: out.Name})
		case !equalType(out.Type, nout.Type):
			c.refuse(Refusal{Code: RefuseTypeChanged, Operation: o.Name, Property: out.Name})
		}
	}
}

// references refuses each object an input or output of the active operation
// o names that the new model lacks.
func (c *updateCheck) references(o *Operation) {
	seen := make(map[string]bool)
	check := func(d DataType) {
		name := objectOf(d)
		if name == "" || seen[strings.ToLower(name)] {
			return
		}
		seen[strings.ToLower(name)] = true
		if c.newTypes[strings.ToLower(name)] == nil {
			c.refuse(Refusal{Code: RefuseObjectRemoved, Operation: o.Name, Object: name})
		}
	}
	for _, p := range o.Inputs {
		check(p.Type)
	}
	for _, out := range o.Outputs {
		check(out.Type)
	}
}

// activeObjects returns, sorted, the names of the types of the old model
// that an active operation uses, directly or through the fields of another
// active object.
func (c *updateCheck) activeObjects() []string {
	active := make(map[string]bool)
	var queue []string
	visit := func(d DataType) {
		if name := objectOf(d); name != "" && !active[name] {
			active[name] = true
			queue = append(queue, name)
		}
	}
	for _, o := range c.old.Operations {
		if !o.Active {
			continue
		}
		for _, p := range o.Inputs {
			visit(p.Type)
		}
		for _, out := range o.Outputs {
			visit(out.Type)
		}
	}
	for len(queue) > 0 {
		ty := c.old.Types[queue[0]]
		queue = queue[1:]
		if ty == nil {
			continue
		}
		for _, f := range ty.Fields {
			visit(f.Type)
		}
		if ty.Map != nil {
			visit(*ty.Map)
		}
	}
	names := make([]string, 0, len(active))
	for name := range active {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// object checks the properties of the active object name against the type
// of the same name in the new model. An object the new model lacks is left
// to the rule of the operation or the field that names it.
func (c *updateCheck) object(name string) {
	ot := c.old.Types[name]
	nt := c.newTypes[strings.ToLower(name)]
	if ot == nil || nt == nil {
		return
	}
	fields := make(map[string]*Field, len(nt.Fields))
	for i := range nt.Fields {
		fields[strings.ToLower(nt.Fields[i].Name)] = &nt.Fields[i]
	}
	for _, f := range ot.Fields {
		nf := fields[strings.ToLower(f.Name)]
		switch {
		case nf == nil:
			if f.Required {
				c.refuse(Refusal{Code: RefusePropertyRemoved, Object: name, Property: f.FlowName})
			}
		case (f.Required || nf.Required) && !equalType(f.Type, nf.Type):
			c.refuse(Refusal{Code: RefuseTypeChanged, Object: name, Property: f.FlowName})
		}
	}
}

// paramKey identifies an input of an operation: its place and its wire name
// in lower case.
func paramKey(p Param) string { return p.In + "\x00" + strings.ToLower(p.Name) }

// objectOf returns the Apex-defined type name d holds, through any lists,
// or "".
func objectOf(d DataType) string {
	for d.List && d.Elem != nil {
		d = *d.Elem
	}
	if d.Kind == KindObject {
		return d.Object
	}
	return ""
}

// equalType reports whether a and b are the same flow type, type names
// compared ignoring case.
func equalType(a, b DataType) bool {
	if a.Kind != b.Kind || a.Scale != b.Scale || a.List != b.List || a.NestedArray != b.NestedArray ||
		!strings.EqualFold(a.Object, b.Object) {
		return false
	}
	if a.Elem == nil || b.Elem == nil {
		return a.Elem == nil && b.Elem == nil
	}
	return equalType(*a.Elem, *b.Elem)
}

// sortRefusals sorts rs by operation, object, property and code and drops
// repeats.
func sortRefusals(rs []Refusal) []Refusal {
	sort.Slice(rs, func(i, j int) bool { return refusalLess(rs[i], rs[j]) })
	var out []Refusal
	for _, r := range rs {
		if len(out) == 0 || r != out[len(out)-1] {
			out = append(out, r)
		}
	}
	return out
}

// refusalLess orders refusals by operation, object, property and code.
func refusalLess(a, b Refusal) bool {
	switch {
	case a.Operation != b.Operation:
		return a.Operation < b.Operation
	case a.Object != b.Object:
		return a.Object < b.Object
	case a.Property != b.Property:
		return a.Property < b.Property
	}
	return a.Code < b.Code
}
