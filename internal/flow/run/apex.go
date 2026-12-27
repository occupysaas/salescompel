package run

import (
	"fmt"
	"strings"

	"salescompel/internal/flow/value"
)

// apexField reads name, a field path from an Apex-defined resource that the
// compiler typed as typ. A null value anywhere on the path reads as null.
func (e *evaluation) apexField(name string, typ value.Type, out []value.Value) {
	base, path, _ := strings.Cut(name, ".")
	steps := strings.Split(path, ".")
	for j, v := range e.ref(base) {
		for _, step := range steps {
			if v.IsNull() {
				break
			}
			field, ok := v.Member(step)
			if !ok {
				e.members[j].fail("UNKNOWN_EXCEPTION", "The value of "+base+" has no field "+step)
				break
			}
			v = field
		}
		if v.IsNull() {
			v = value.Null(typ)
		}
		out[j] = v
	}
}

// setApex assigns v to target, a field path from the Apex-defined resource
// base, and stores the changed copy of base. A null value on the way is first
// made a value of its class with every field null (assumed: Flow creates an
// Apex-defined variable when a flow first sets one of its fields).
func (r *runner) setApex(i *interview, base, target string, v value.Value) {
	_, path, _ := strings.Cut(target, ".")
	root, ok := i.values[base]
	if !ok {
		root = value.Null(r.g.Resources[base].Type)
	}
	root, err := withApexPath(r.g.ApexClasses(), root, strings.Split(path, "."), v)
	if err != nil {
		i.fail("UNKNOWN_EXCEPTION", err.Error())
		return
	}
	r.store(i, base, root)
}

// withApexPath returns a copy of cur whose field path steps holds v.
func withApexPath(classes value.Classes, cur value.Value, steps []string, v value.Value) (value.Value, error) {
	if cur.IsNull() {
		class, ok := classes(cur.Type().Object)
		if !ok {
			return cur, fmt.Errorf("the Apex-defined type %q isn't known to this flow", cur.Type().Object)
		}
		made, err := value.NewApex(class)
		if err != nil {
			return cur, err
		}
		cur = made
	}
	if len(steps) == 1 {
		return cur.WithMember(steps[0], v)
	}
	child, ok := cur.Member(steps[0])
	if !ok {
		return cur, fmt.Errorf("the Apex-defined type %q has no field %q", cur.Type().Object, steps[0])
	}
	child, err := withApexPath(classes, child, steps[1:], v)
	if err != nil {
		return cur, err
	}
	return cur.WithMember(steps[0], child)
}
