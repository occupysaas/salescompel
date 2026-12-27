package run

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"salescompel/internal/flow"
	"salescompel/internal/flow/value"
	"salescompel/internal/formula"
)

type evaluation struct {
	*runner
	screenOutput bool // templates rendered for a screen may project fields, never whole records
	members      []*interview
	active       map[string]bool
	cache        map[string][]value.Value
	dependencies map[string]map[string]bool
	related      relatedRows
}

// An automatic output has no declared type until its call stores a value.
func (r *runner) missingOutput(i *interview, ref string) bool {
	if !r.g.Deferred[ref] {
		return false
	}
	_, stored := i.values[ref]
	return !stored
}

func assignmentNull(op string, target value.Type) value.Value {
	switch op {
	case "AssignCount":
		target.Collection = true
	case "RemovePosition":
		target = value.Type{Kind: value.KNumber}
	case "RemoveFirst", "RemoveBeforeFirst", "RemoveAfterFirst":
		target.Collection = false
	case "Add", "Subtract":
		if target.Kind == value.KDate && !target.Collection {
			target.Kind = value.KNumber
		}
	}
	return value.Null(target)
}

func comparisonNull(op string, other value.Type, left bool) value.Value {
	switch op {
	case "In", "NotIn":
		other.Collection = !left
	case "Contains":
		if !left {
			other.Collection = false
		} else if !other.CanCompare("Contains", other) {
			other.Collection = true
		}
	case "IsNull", "IsBlank", "IsEmpty":
		if left {
			other = value.Type{Collection: op == "IsEmpty"}
		} else {
			other = value.Type{Kind: value.KBoolean}
		}
	}
	return value.Null(other)
}

func (r *runner) read(m []*interview, op flow.Operand) []value.Value {
	return r.evaluate(m).operand(op)
}
func (r *runner) evaluate(m []*interview) *evaluation {
	return &evaluation{runner: r, members: m, active: map[string]bool{}, cache: map[string][]value.Value{}, dependencies: map[string]map[string]bool{}, related: relatedRows{}}
}
func (e *evaluation) operand(op flow.Operand) []value.Value {
	if op.Literal == nil {
		return e.ref(op.Ref)
	}
	out := make([]value.Value, len(e.members))
	for j := range out {
		out[j] = *op.Literal
	}
	if s, ok := op.Literal.Param().(string); ok && op.Literal.Type().Kind == value.KString && strings.Contains(s, "{!") {
		var parts []flow.Part
		for len(s) > 0 {
			txt, tail, found := strings.Cut(s, "{!")
			parts = append(parts, flow.Part{Text: txt})
			if !found {
				break
			}
			var ref string
			ref, s, _ = strings.Cut(tail, "}")
			parts = append(parts, flow.Part{Ref: strings.TrimSpace(ref)})
		}
		return e.template(parts)
	}
	return out
}
func (e *evaluation) ref(name string) []value.Value {
	for parent := range e.active {
		if e.dependencies[name] == nil {
			e.dependencies[name] = map[string]bool{}
		}
		e.dependencies[name][parent] = true
	}
	if cached, ok := e.cache[name]; ok {
		return cached
	}
	out := make([]value.Value, len(e.members))
	if e.active[name] {
		for _, i := range e.members {
			i.fail("UNKNOWN_EXCEPTION", "Circular resource reference: "+name)
		}
		return out
	}
	e.active[name] = true
	defer delete(e.active, name)
	res := e.g.Resources[name]
	rel, isRelated := e.g.Related[name]
	apexType, isApex := e.g.ApexRefs[name]
	switch {
	case strings.HasPrefix(name, "$Flow."):
		for j, i := range e.members {
			out[j] = e.global(i, name)
		}
	case e.g.Deferred[name]:
		for j, i := range e.members {
			out[j] = i.values[name]
		}
	case isRelated:
		e.relatedField(rel, out)
	case isApex:
		e.apexField(name, apexType, out)
	case res == nil:
		base, _, _ := strings.Cut(name, ".")
		f, ok := e.g.Fields[name]
		if !ok {
			e.err = fmt.Errorf("missing checked field %s", name)
			return out
		}
		for j, v := range e.ref(base) {
			m, _ := v.Wire(v.Type()).(map[string]any)
			var err error
			out[j], err = value.FromField(f, m[f.Name])
			if err != nil {
				e.members[j].fail("UNKNOWN_EXCEPTION", err.Error())
			}
		}
	case res.Kind == flow.Outcome:
		for j, i := range e.members {
			out[j] = value.Bool(i.values[res.Decision].Param() == name)
		}
	case res.Kind == flow.ScreenInput:
		for j, i := range e.members {
			v, ok := i.values[res.Name]
			if !ok {
				v = value.Null(res.Type)
			}
			out[j] = v
		}
	case res.Formula != nil:
		out = e.formula(res)
	case res.Kind == flow.TextTemplate:
		out = e.template(res.Template)
	default:
		var defaults []value.Value
		for j, i := range e.members {
			if v, ok := i.values[name]; ok {
				out[j] = v
				continue
			}
			v := value.Null(res.Type)
			if res.Type.Collection {
				v = value.List(res.Type, nil)
			}
			if res.Default != nil {
				if defaults == nil {
					defaults = e.operand(*res.Default)
				}
				var err error
				var walked value.ItemsWalked
				v, err = walked.AssignOwned("Assign", v, defaults[j])
				if !e.walk(i, walked) {
					return out
				}
				if err != nil {
					i.fail("UNKNOWN_EXCEPTION", err.Error())
				}
			}
			out[j] = v
		}
	}
	e.cache[name] = out
	return out
}
func (e *evaluation) mergeText(v value.Value) string {
	if e.screenOutput && v.Type().Kind == value.KRecord {
		e.members[0].fail("UNKNOWN_EXCEPTION", "screen text requires a field of the record")
		return ""
	}
	return v.Text(v.Type())
}

func (e *evaluation) template(parts []flow.Part) []value.Value {
	buf := make([]strings.Builder, len(e.members))
	e.ensureBudget()
	built := 0 // Text built for all members counts against the call's cap with what they hold.
	for _, p := range parts {
		var refs []value.Value
		if p.Ref != "" {
			refs = e.ref(p.Ref)
		}
		for j := range buf {
			text := p.Text
			if refs != nil {
				if !e.walk(e.members[j], value.ItemsWalked(refs[j].Len())) {
					return make([]value.Value, len(buf))
				}
				text = e.mergeText(refs[j])
			}
			if len(text) > maxInterviewBytes-buf[j].Len() || len(text) > maxInterviewBytes-e.bytes-built {
				e.limit(e.members[j])
				return make([]value.Value, len(buf))
			}
			built += len(text)
			buf[j].WriteString(text)
		}
	}
	out := make([]value.Value, len(buf))
	for j := range buf {
		if !e.walk(e.members[j], value.ItemsWalked(buf[j].Len())) {
			return make([]value.Value, len(buf))
		}
		out[j] = value.Text(buf[j].String())
	}
	return out
}
func (e *evaluation) formula(res *flow.Resource) []value.Value {
	f := res.Formula
	out := make([]value.Value, len(e.members))
	if e.q == nil || f.Checked == nil {
		e.err = fmt.Errorf("formula %s requires a checked expression and the bound transaction querier", res.Name)
		return out
	}
	rows := make([]map[string]any, len(out))
	for j := range rows {
		rows[j] = map[string]any{}
	}
	for _, ref := range f.Refs {
		for j, v := range e.ref(ref) {
			if ref == "$Record__Prior" {
				// EvalParams checks presence without inspecting the record.
				if !v.IsNull() {
					rows[j][strings.ToLower(ref)] = v
				}
			} else {
				rows[j][strings.ToLower(ref)] = v.Param()
			}
		}
	}
	if e.err != nil {
		return out
	}
	results, err := formula.EvalParams(e.ctx, e.q, f.Checked, formula.Env{Now: e.now, Zone: time.UTC}, rows)
	if err != nil {
		e.err = err
		return out
	}
	for j, x := range results {
		out[j] = value.Null(res.Type)
		if x.Err {
			e.members[j].fail("UNKNOWN_EXCEPTION", "The formula could not be evaluated.")
			continue
		}
		if x.Value == nil {
			continue
		}
		var raw []byte
		if res.Type.Kind == value.KNumber || res.Type.Kind == value.KCurrency {
			raw = []byte(fmt.Sprint(x.Value))
		} else {
			raw, err = json.Marshal(x.Value)
		}
		v, problem := value.FromJSON(res.Type, res.Name, raw)
		if problem != nil {
			e.err = problem
			return out
		}
		out[j] = v
	}
	return out
}

// forget invalidates cached formulas and templates that read a changed assignment target.
func (e *evaluation) forget(target string) {
	base, _, _ := strings.Cut(target, ".")
	for ref := range e.cache {
		if ref == base || strings.HasPrefix(ref, base+".") {
			e.invalidate(ref)
		}
	}
}
func (e *evaluation) invalidate(ref string) {
	if _, ok := e.cache[ref]; !ok {
		return
	}
	delete(e.cache, ref)
	for parent := range e.dependencies[ref] {
		e.invalidate(parent)
	}
}
