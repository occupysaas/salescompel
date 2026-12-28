package flow

import (
	"strings"

	"salescompel/internal/flow/value"
	"salescompel/internal/formula"
)

func scalarFormulaType(t value.Type) formula.Type {
	if t.Collection {
		return formula.TUnsupported
	}
	switch t.Kind {
	case value.KNumber, value.KCurrency:
		return formula.TNumber
	case value.KString, value.KPicklist, value.KMultipicklist:
		return formula.TText
	case value.KBoolean:
		return formula.TBool
	case value.KDate:
		return formula.TDate
	case value.KDateTime:
		return formula.TDateTime
	default:
		return formula.TUnsupported
	}
}

type formulaEnv struct {
	types map[string]formula.Type
	names map[string]string
}

func (env *formulaEnv) add(name string, typ formula.Type) {
	key := strings.ToLower(name)
	if _, exists := env.types[key]; exists {
		typ = formula.TUnsupported
	}
	env.types[key] = typ
	env.names[key] = name
}

func (c *compiler) formulaResources() *formulaEnv {
	if c.formulaEnv != nil {
		return c.formulaEnv
	}
	env := &formulaEnv{map[string]formula.Type{}, map[string]string{}}
	for name, r := range c.g.Resources {
		env.add(name, scalarFormulaType(r.Type))
		if r.Type.Kind != value.KRecord || r.Type.Collection {
			continue
		}
		obj, err := c.snap.Object(r.Type.Object)
		if err != nil {
			continue
		}
		for _, field := range obj.Fields {
			env.add(r.Name+"."+field.Name, scalarFormulaType(value.FieldType(field)))
		}
	}
	for name, k := range globals {
		env.add("$Flow."+name, scalarFormulaType(value.Type{Kind: k}))
	}
	c.formulaEnv = env
	return env
}
func (c *compiler) checkFormula(at *xmlOption, f *FormulaRef) {
	typ := scalarFormulaType(f.Type)
	if typ == formula.TUnsupported {
		c.unsupported(at, "non-scalar formula result")
		return
	}
	env := c.formulaResources()
	refused := c.declareApexRefs(f.Source, c.declareRelatedRefs(f.Source))
	opts := formula.Options{Context: formula.ContextFlow, TriggeredFlow: c.g.Trigger != nil, Params: env.types, Type: typ, Blanks: formula.BlankAsBlank}
	if c.g.ProcessType == "Workflow" {
		opts.DisplayParam = c.sourceRef
	}
	checked, problems := formula.Compile(c.snap, "", f.Source, opts)
	for _, p := range problems {
		// Report a refused path as it is reported outside formulas.
		if ref := refused[p.Message]; ref != "" {
			c.reference(at, ref, false)
			continue
		}
		code := CodeUnsupportedOption
		if p.Code == formula.CodeUnknownField {
			ref := strings.TrimPrefix(p.Message, "Unknown flow reference ")
			base, _, _ := strings.Cut(ref, ".")
			if c.refusedFields[base] {
				continue
			}
			code = CodeInvalidReference
		}
		c.reason(at, code, p.Message)
	}
	if checked != nil {
		f.Checked = checked
		for _, key := range formula.ParamNames(checked) {
			f.Refs = append(f.Refs, env.names[key])
			c.reference(at, env.names[key], false)
		}
	}
}

// A strongly connected component is one cycle diagnostic, located at its earliest declaration.
func (c *compiler) formulaCycles(doc *xmlOption) {
	elements := map[string]*xmlOption{}
	for _, e := range doc.Children {
		if resourceKind(e.XMLName.Local) {
			elements[e.field("name")] = e
		}
	}
	indices, low := map[string]int{}, map[string]int{}
	stacked := map[string]bool{}
	var stack []string
	var visit func(string)
	visit = func(name string) {
		indices[name] = len(indices) + 1
		low[name] = indices[name]
		stack = append(stack, name)
		stacked[name] = true
		self := false
		for _, ref := range c.resourceRefs[name] {
			if elements[ref] == nil {
				continue
			}
			if ref == name {
				self = true
			}
			if indices[ref] == 0 {
				visit(ref)
				low[name] = min(low[name], low[ref])
			} else if stacked[ref] {
				low[name] = min(low[name], indices[ref])
			}
		}
		if indices[name] != low[name] {
			return
		}
		first := elements[name]
		cyclic := self
		for {
			last := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			stacked[last] = false
			if elements[last].order < first.order {
				first = elements[last]
			}
			if last == name {
				break
			}
			cyclic = true
		}
		if cyclic {
			c.element = first
			c.reason(first, CodeInvalidReference, "The formula refers to itself")
		}
	}
	for _, e := range doc.Children {
		n := e.field("name")
		if resourceKind(e.XMLName.Local) && indices[n] == 0 {
			visit(n)
		}
	}
}
